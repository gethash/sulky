package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/gethash/sulky/internal/store"
)

// MaxBlobChunk is the most bytes one blob read returns.
const MaxBlobChunk = 4 << 20

// UploadsDir is where files the person uploads to a workspace's agent
// land, relative to the workspace's directory (the agent's cwd). It lies
// outside the repos of a workspace with several, and may not exist yet.
const UploadsDir = ".sulky/uploads"

// hashCacheCap bounds HashCache: a few downloads at a time are the norm.
const hashCacheCap = 64

// HashCache remembers the SHA-256 of whole files for chunked reads, so a
// download of many chunks hashes the file once. A key names the content:
// a live file's path with its size and modification time (a changed file
// is a new key), a snapshot's blob id. The zero value is ready; it keeps
// at most hashCacheCap entries, the oldest going first.
type HashCache struct {
	mu    sync.Mutex
	m     map[string]string
	order []string
}

// Get returns the hash stored under key.
func (c *HashCache) Get(key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	h, ok := c.m[key]
	return h, ok
}

// Put stores a hash under key.
func (c *HashCache) Put(key, hash string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]string{}
	}
	if _, ok := c.m[key]; !ok {
		if len(c.order) >= hashCacheCap {
			delete(c.m, c.order[0])
			c.order = c.order[1:]
		}
		c.order = append(c.order, key)
	}
	c.m[key] = hash
}

// Blob is a regular file opened for chunked reads: Repo and Path as
// workspace.file names them (Repo "" and a Path under UploadsDir for an
// upload outside the repos), its size and modification time (unix ms) as
// the open file has them. Close it.
type Blob struct {
	*os.File
	Repo  string
	Path  string
	Size  int64
	MTime int64
	key   string
}

// OpenBlob opens a file of a workspace for download under the rules of
// ReadFile (a path relative to the repo or absolute; inside a repo of the
// workspace or its UploadsDir; nothing of git's own directory; no
// directory on the way leading out; no FIFO), and stricter where the
// content leaves: a link is refused instead of shown, and so is a file
// with other names (a hard link may reach outside the repo).
func OpenBlob(w store.Workspace, repo, path string) (*Blob, error) {
	l, err := locate(w, repo, path)
	rel := ""
	if err != nil {
		var uerr error
		if l, uerr = locateUpload(w, repo, path); uerr != nil {
			return nil, err
		}
	} else {
		rel = strings.TrimPrefix(l.repo.RepoID, w.ProjectID+"/")
	}
	fi, err := os.Lstat(l.abs)
	if err != nil {
		return nil, fmt.Errorf("%s: %v", path, unwrapPathError(err))
	}
	switch {
	case fi.Mode()&os.ModeSymlink != 0:
		return nil, fmt.Errorf("%s is a link: not downloaded", path)
	case fi.IsDir():
		return nil, fmt.Errorf("%s is a directory (workspace.files lists it)", path)
	case !fi.Mode().IsRegular():
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && st.Nlink > 1 {
		return nil, fmt.Errorf("%s has other names (a hard link), maybe outside the repo: not downloaded", path)
	}
	f, err := openRegular(l, fi)
	if err != nil {
		return nil, err
	}
	ofi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	return &Blob{File: f, Repo: rel, Path: l.rel, Size: ofi.Size(), MTime: ofi.ModTime().UnixMilli(),
		key: fmt.Sprintf("file\x00%s\x00%d\x00%d", l.abs, ofi.Size(), ofi.ModTime().UnixNano())}, nil
}

func unwrapPathError(err error) error {
	if pe, ok := err.(*os.PathError); ok {
		return pe.Err
	}
	return err
}

// locateUpload resolves path to a file under the workspace's UploadsDir:
// absolute, or (with no repo named) relative to the workspace's
// directory. The uploads folder and the workspace's directory are
// resolved first, so neither may link elsewhere, and what lies between
// them and the file may not either.
func locateUpload(w store.Workspace, repo, path string) (located, error) {
	if w.Path == "" {
		return located{}, fmt.Errorf("no workspace directory")
	}
	p := filepath.Clean(path)
	if !filepath.IsAbs(p) {
		if repo != "" {
			return located{}, fmt.Errorf("%s: not an upload", path)
		}
		rel, err := CleanRel(path)
		if err != nil {
			return located{}, err
		}
		p = filepath.Join(w.Path, filepath.FromSlash(rel))
	}
	root, err := filepath.EvalSymlinks(w.Path)
	if err != nil {
		return located{}, err
	}
	base, err := filepath.EvalSymlinks(filepath.Join(w.Path, filepath.FromSlash(UploadsDir)))
	if err != nil {
		return located{}, fmt.Errorf("%s: not an upload", path)
	}
	if !under(root, base) {
		return located{}, fmt.Errorf("%s: the uploads folder links out of the workspace", path)
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(p))
	if err != nil {
		return located{}, fmt.Errorf("%s: %v", path, unwrapPathError(err))
	}
	abs := filepath.Join(dir, filepath.Base(p))
	if abs == base || !under(base, abs) {
		return located{}, fmt.Errorf("%s: not an upload", path)
	}
	rel, _ := filepath.Rel(root, abs)
	rel = filepath.ToSlash(rel)
	if slices.ContainsFunc(strings.Split(rel, "/"), func(seg string) bool { return strings.EqualFold(seg, ".git") }) {
		return located{}, fmt.Errorf("%s: not a file of the repo", path)
	}
	return located{abs: abs, rel: rel, dir: dir}, nil
}

// under reports whether p is root or lies below it (both resolved).
func under(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

// ReadBlob returns up to n bytes of the blob from offset off and the
// SHA-256 of the whole file (hex), computed once per file state through
// cache. off beyond the end is an error; at the end, no bytes.
func ReadBlob(b *Blob, off int64, n int, cache *HashCache) ([]byte, string, error) {
	if off < 0 || off > b.Size {
		return nil, "", fmt.Errorf("offset %d is outside the file (%d bytes)", off, b.Size)
	}
	sum, ok := cache.Get(b.key)
	if !ok {
		h := sha256.New()
		got, err := io.Copy(h, io.NewSectionReader(b.File, 0, b.Size))
		if err != nil {
			return nil, "", err
		}
		if got != b.Size {
			return nil, "", fmt.Errorf("%s changed while it was read", b.Path)
		}
		sum = hex.EncodeToString(h.Sum(nil))
		cache.Put(b.key, sum)
	}
	n = int(min(int64(n), b.Size-off))
	buf := make([]byte, n)
	if _, err := b.ReadAt(buf, off); err != nil && !(err == io.EOF && n == 0) {
		return nil, "", err
	}
	return buf, sum, nil
}

// SnapshotBlob reads up to n bytes from offset off of a regular file in
// the tree of commit (a snapshot or any commit of the repo), as git
// stores it: no filter, no text conversion, no repo code. It returns the
// file's size and the SHA-256 of the whole file; the hash is cached by
// blob id, so only the first chunk of a file hashes it. A link, a
// directory and a submodule are refused.
func SnapshotBlob(ctx context.Context, repo store.WorkspaceRepo, commit, rel string, off int64, n int, cache *HashCache) (data []byte, size int64, sum string, err error) {
	var ls strings.Builder
	if err = snapshotGit(ctx, &ls, repo, "ls-tree", "-z", "-l", commit, "--", rel); err != nil {
		return nil, 0, "", err
	}
	mode, oid := "", ""
	for entry := range strings.SplitSeq(ls.String(), "\x00") {
		head, path, ok := strings.Cut(entry, "\t")
		fields := strings.Fields(head)
		if !ok || path != rel || len(fields) < 4 {
			continue
		}
		mode, oid = fields[0], fields[2]
		size, _ = strconv.ParseInt(fields[3], 10, 64)
		if fields[1] != "blob" {
			mode = "" // a submodule
		}
	}
	switch mode {
	case "":
		return nil, 0, "", fmt.Errorf("%s is not in the snapshot", rel)
	case "100644", "100755":
	case "040000":
		return nil, 0, "", fmt.Errorf("%s is a directory (workspace.files lists it)", rel)
	default:
		return nil, 0, "", fmt.Errorf("%s is a link: not downloaded", rel)
	}
	if off < 0 || off > size {
		return nil, 0, "", fmt.Errorf("offset %d is outside the file (%d bytes)", off, size)
	}
	key := "git\x00" + oid
	cached, haveSum := cache.Get(key)
	w := &blobWindow{off: off, end: off + int64(min(int64(n), size-off))}
	if !haveSum {
		w.hash = sha256.New()
	}
	if err = snapshotGit(ctx, w, repo, "cat-file", "blob", oid); err != nil {
		return nil, 0, "", err
	}
	if w.hash != nil {
		cached = hex.EncodeToString(w.hash.Sum(nil))
		cache.Put(key, cached)
	}
	return w.buf, size, cached, nil
}

// blobWindow keeps the bytes of [off, end) of what is written to it, and
// hashes all of it when hash is set.
type blobWindow struct {
	off, end, pos int64
	buf           []byte
	hash          hash.Hash
}

func (w *blobWindow) Write(p []byte) (int, error) {
	if w.hash != nil {
		w.hash.Write(p)
	}
	if lo, hi := max(w.pos, w.off), min(w.pos+int64(len(p)), w.end); lo < hi {
		w.buf = append(w.buf, p[lo-w.pos:hi-w.pos]...)
	}
	w.pos += int64(len(p))
	return len(p), nil
}
