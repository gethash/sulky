package workspace

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/gethash/sulky/internal/store"
)

// MaxFileEntries caps one directory level of Files.
const MaxFileEntries = 5000

// FileEntry is one entry of a directory level in a repo.
type FileEntry struct {
	Name string `json:"name"`
	Path string `json:"path"` // relative to the repo, "/"-separated
	Dir  bool   `json:"dir,omitempty"`
	Size int64  `json:"size,omitempty"` // files only, from lstat (a symlink's own size)
	// Status is git's state against HEAD: M(odified), A(dded), D(eleted),
	// R(enamed), C(opied), T(ype changed), U(nmerged), ? (untracked),
	// ! (ignored, only when asked for); empty when unchanged. A directory
	// shows M when something below it changed, ? or ! when it is untracked
	// or ignored as a whole.
	Status string `json:"status,omitempty"`
	// Ignored: git ignores it (listed only when asked for). An ignored
	// directory is one row whose Count says how many files lie below it
	// (at most MaxIgnoredCount); its contents are listed only when it is
	// asked for as dir.
	Ignored bool `json:"ignored,omitempty"`
	Count   int  `json:"count,omitempty"`

	// Set by a search (workspace.files with query or limit), which spans
	// the workspace's repos: Repo is the repo's short name, Score the rank
	// (higher first), Why what lifted it: changed (in the workspace's
	// diff), read (the agent read or edited it this session) or recent
	// (modified within RecentWindow).
	Repo  string `json:"repo,omitempty"`
	Score int    `json:"score,omitempty"`
	Why   string `json:"why,omitempty"`
	// Added and Deleted count the lines a changed file adds and deletes
	// in the workspace's diff (a search only; 0 for a binary file): the
	// "+6 −4" of a row.
	Added   int `json:"added,omitempty"`
	Deleted int `json:"deleted,omitempty"`
	// ReadTurn is the turn (the seq that ended it; 0 while it runs) in
	// which the workspace's newest session last read or edited the file,
	// Read that it did; Stale that the file changed since, ChangedAt when
	// (its modification time, unix ms) and ChangedBy the sulky session
	// whose edit left it so (nil: sulky cannot tell, as for a terminal or
	// the person). Set by the daemon in searches and listings.
	Read      bool              `json:"read,omitempty"`
	ReadTurn  int64             `json:"read_turn,omitempty"`
	Stale     bool              `json:"stale,omitempty"`
	ChangedAt int64             `json:"changed_at,omitempty"`
	ChangedBy *store.FileWriter `json:"changed_by,omitempty"`
}

// plainFiles is Files for a folder without git: one directory level as
// the file system has it, sorted, without status; hidden entries such as
// .DS_Store stay (there is no .gitignore to say otherwise).
func plainFiles(r store.WorkspaceRepo, dir string, out FileList) (FileList, error) {
	abs := filepath.Join(r.Path, filepath.FromSlash(dir))
	if dir != "" && !within(r.Path, abs) {
		return out, fmt.Errorf("%s leaves the folder", dir)
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		return out, err
	}
	prefix := ""
	if dir != "" {
		prefix = dir + "/"
	}
	out.Entries = []FileEntry{}
	for _, e := range entries {
		fe := FileEntry{Name: e.Name(), Path: prefix + e.Name(), Dir: e.IsDir()}
		if !fe.Dir {
			if fi, err := e.Info(); err == nil {
				fe.Size = fi.Size()
			}
		}
		if len(out.Entries) == MaxFileEntries {
			out.Truncated = true
			break
		}
		out.Entries = append(out.Entries, fe)
	}
	sort.Slice(out.Entries, func(i, j int) bool {
		a, b := out.Entries[i], out.Entries[j]
		if a.Dir != b.Dir {
			return a.Dir
		}
		return a.Name < b.Name
	})
	return out, nil
}

// isGitDir reports whether path is the top of a git repo or worktree.
func isGitDir(path string) bool {
	_, err := os.Lstat(filepath.Join(path, ".git"))
	return err == nil
}

// FileList is one directory level of a repo of a workspace.
type FileList struct {
	Repo      string      `json:"repo"`
	Dir       string      `json:"dir"` // "" for the repo's top
	Entries   []FileEntry `json:"entries"`
	Truncated bool        `json:"truncated,omitempty"` // over MaxFileEntries
}

// ResolveRepo finds a repo of w by its id ("project/repo") or short name;
// an empty name means the only repo.
func ResolveRepo(w store.Workspace, name string) (store.WorkspaceRepo, error) {
	if name == "" {
		if len(w.Repos) == 1 {
			return w.Repos[0], nil
		}
		return store.WorkspaceRepo{}, fmt.Errorf("%s has %d repos: name one", w.Ref(), len(w.Repos))
	}
	for _, r := range w.Repos {
		if r.RepoID == name || strings.TrimPrefix(r.RepoID, w.ProjectID+"/") == name {
			return r, nil
		}
	}
	return store.WorkspaceRepo{}, fmt.Errorf("no repo %q in %s", name, w.Ref())
}

// CleanRel checks a path relative to a repo and returns it cleaned and
// "/"-separated ("" for the top). It refuses absolute paths and any path
// that leaves the repo.
func CleanRel(p string) (string, error) {
	if p == "" {
		return "", nil
	}
	if filepath.IsAbs(p) {
		return "", fmt.Errorf("path %s must be relative to the repo", p)
	}
	c := filepath.ToSlash(filepath.Clean(p))
	if c == "." {
		return "", nil
	}
	if c == ".." || strings.HasPrefix(c, "../") {
		return "", fmt.Errorf("path %s leaves the repo", p)
	}
	return c, nil
}

// FilePath resolves a file of a workspace for opening it: a path relative
// to the named repo, or an absolute path (as agents name files in tool
// calls) that lies in one of the workspace's repos once symlinks in its
// directory and in the repo roots are resolved; it is returned under the
// repo's path as the workspace knows it. The file must exist.
func FilePath(w store.Workspace, repo, path string) (string, error) {
	if filepath.IsAbs(path) {
		return absFilePath(w, path)
	}
	r, err := ResolveRepo(w, repo)
	if err != nil {
		return "", err
	}
	rel, err := CleanRel(path)
	if err != nil {
		return "", err
	}
	abs := filepath.Join(r.Path, filepath.FromSlash(rel))
	if _, err := os.Lstat(abs); err != nil {
		return "", fmt.Errorf("%s: %v", path, errors.Unwrap(err))
	}
	return abs, nil
}

func absFilePath(w store.Workspace, path string) (string, error) {
	path = filepath.Clean(path)
	dir, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", fmt.Errorf("%s: %v", path, errors.Unwrap(err))
	}
	real := filepath.Join(dir, filepath.Base(path))
	for _, r := range w.Repos {
		root, err := filepath.EvalSymlinks(r.Path)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(root, real)
		if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
			continue
		}
		abs := filepath.Join(r.Path, rel)
		if _, err := os.Lstat(abs); err != nil {
			return "", fmt.Errorf("%s: %v", path, errors.Unwrap(err))
		}
		return abs, nil
	}
	return "", fmt.Errorf("%s is not in a repo of %s", path, w.Ref())
}

// Files lists one directory level of a repo as git sees it: tracked files
// and untracked ones that are not ignored (ignored ones only with
// ignored), each with its status. Like the diff, it reads through
// filtersOff (no filter drivers, no index refresh, no descent into
// submodules) and treats paths literally; untracked and ignored
// directories stay one entry. Tracked entries come from HEAD one level at
// a time (ls-tree), so a big repo is not listed whole for every folder;
// what the index or worktree adds or removes comes from status.
func Files(r store.WorkspaceRepo, dir string, ignored bool) (FileList, error) {
	dir, err := CleanRel(dir)
	if err != nil {
		return FileList{}, err
	}
	out := FileList{Repo: r.RepoID, Dir: dir}
	if !r.HasGit() && !isGitDir(r.Path) {
		return plainFiles(r, dir, out)
	}
	env, err := filtersOff(r.Path)
	if err != nil {
		return out, err
	}
	// check-ignore takes paths, not pathspecs (no literal magic).
	if ignored && dir != "" {
		// Inside an ignored directory git lists nothing one level at a
		// time (ls-files --directory refuses the pathspec): its contents
		// come from the directory itself, all of them ignored.
		if _, _, err := gitExec(r.Path, "", env, "check-ignore", "-q", "--", dir+"/"); err == nil {
			return ignoredDir(r, dir, out)
		}
	}
	env = append(env, "GIT_LITERAL_PATHSPECS=1") // a directory named "*" is just that
	spec := "."
	prefix := ""
	if dir != "" {
		spec, prefix = dir+"/", dir+"/"
	}
	tracked, err := listTrackedFiles(r, env, spec)
	if err != nil {
		return out, err
	}
	ign, err := listIgnoredFiles(r, env, spec, ignored)
	if err != nil {
		return out, err
	}
	read := func(args ...string) (string, error) {
		o, e, err := gitExec(r.Path, "", env, append(args, "--", spec)...)
		if err != nil {
			return "", fmt.Errorf("git %s: %v: %s", args[0], err, strings.TrimSpace(e))
		}
		return o, nil
	}
	st, err := read("status", "--porcelain", "-z", "--untracked-files=normal", "--ignore-submodules=dirty")
	if err != nil {
		return out, err
	}
	entries := parseStatusEntries(st)
	return buildFileList(r, out, prefix, tracked, ign, entries)
}

// listTrackedFiles returns the tracked files of a repo at dir, from HEAD's
// tree or, when there is no commit, from the index.
func listTrackedFiles(r store.WorkspaceRepo, env []string, spec string) ([]string, error) {
	read := func(args ...string) (string, error) {
		o, e, err := gitExec(r.Path, "", env, append(args, "--", spec)...)
		if err != nil {
			return "", fmt.Errorf("git %s: %v: %s", args[0], err, strings.TrimSpace(e))
		}
		return o, nil
	}
	var tracked []string // "name" for files, "name/" for directories and submodules
	if o, err := read("ls-tree", "-z", "HEAD"); err == nil {
		for _, rec := range zlines(o) {
			// <mode> SP <type> SP <object> TAB <path>
			meta, path, ok := strings.Cut(rec, "\t")
			if !ok {
				continue
			}
			if f := strings.Fields(meta); len(f) == 3 && (f[1] == "tree" || f[1] == "commit") {
				path += "/"
			}
			tracked = append(tracked, path)
		}
	} else {
		// No commit yet: the index is all there is (listed whole, but a
		// repo without a commit is small).
		o, err := read("ls-files", "-z", "--cached")
		if err != nil {
			return nil, err
		}
		tracked = zlines(o)
	}
	return tracked, nil
}

// listIgnoredFiles returns the ignored files of a repo at dir, or nil when
// ignored is false.
func listIgnoredFiles(r store.WorkspaceRepo, env []string, spec string, ignored bool) ([]string, error) {
	if !ignored {
		return nil, nil
	}
	read := func(args ...string) (string, error) {
		o, e, err := gitExec(r.Path, "", env, append(args, "--", spec)...)
		if err != nil {
			return "", fmt.Errorf("git %s: %v: %s", args[0], err, strings.TrimSpace(e))
		}
		return o, nil
	}
	o, err := read("ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory")
	if err != nil {
		return nil, err
	}
	return zlines(o), nil
}

// buildFileList returns the file list for a repo at dir, with entries for
// the tracked, ignored and status entries, sorted and capped.
func buildFileList(r store.WorkspaceRepo, out FileList, prefix string, tracked, ign []string, entries []statusEntry) (FileList, error) {
	status := map[string]string{}
	for _, s := range entries {
		status[strings.TrimSuffix(s.path, "/")] = s.letter()
		if s.old != "" && s.xy[0] == 'R' {
			status[s.old] = "D" // moved away: still in HEAD's tree, gone here
		}
	}
	byName := map[string]*FileEntry{}
	add := func(p, untracked string) {
		rest, ok := strings.CutPrefix(p, prefix)
		if !ok || rest == "" {
			return
		}
		name, below, isDir := strings.Cut(rest, "/")
		whole := isDir && strings.TrimSuffix(below, "/") == "" // "dir/" from --directory
		// Something below a directory changed: an untracked or changed path,
		// not an ignored one (a build dir inside src/ changes nothing).
		changed := untracked == "?" || status[strings.TrimSuffix(p, "/")] != ""
		if e, ok := byName[name]; ok {
			if isDir && !whole && e.Status == "" && changed {
				e.Status = "M"
			}
			return
		}
		if len(byName) >= MaxFileEntries {
			out.Truncated = true
			return
		}
		e := &FileEntry{Name: name, Path: prefix + name, Dir: isDir}
		switch {
		case whole:
			e.Status = untracked
		case isDir:
			if changed {
				e.Status = "M"
			}
		default:
			e.Status = untracked
			if s := status[p]; s != "" {
				e.Status = s
			}
			if fi, err := os.Lstat(filepath.Join(r.Path, filepath.FromSlash(p))); err == nil {
				e.Size = fi.Size()
				if fi.IsDir() { // a submodule: listed, never entered
					e.Dir = true
				}
			}
		}
		byName[name] = e
	}
	for _, p := range tracked {
		add(p, "")
	}
	for _, e := range entries {
		if e.xy == "??" {
			add(e.path, "?")
		} else {
			add(e.path, "")
		}
	}
	for _, p := range ign {
		add(p, "!")
	}
	for _, e := range byName {
		if e.Status == "!" {
			e.Ignored = true
			if e.Dir {
				e.Count = countFiles(filepath.Join(r.Path, filepath.FromSlash(e.Path)))
			}
		}
		out.Entries = append(out.Entries, *e)
	}
	sort.Slice(out.Entries, func(i, j int) bool {
		a, b := out.Entries[i], out.Entries[j]
		if a.Dir != b.Dir {
			return a.Dir
		}
		return a.Name < b.Name
	})
	return out, nil
}

// MaxIgnoredCount caps the files counted below an ignored directory.
const MaxIgnoredCount = 100_000

// ignoredCounts keeps countFiles' results for ignoredCountTTL: a listing
// that shows node_modules must not walk it every time.
var (
	ignoredCountTTL = 30 * time.Second
	ignoredCounts   sync.Map // abs path → countEntry
)

type countEntry struct {
	n  int
	at time.Time
}

// countFiles counts what lies below dir that is not a directory (links
// not followed), up to MaxIgnoredCount.
func countFiles(dir string) int {
	if c, ok := ignoredCounts.Load(dir); ok && time.Since(c.(countEntry).at) < ignoredCountTTL {
		return c.(countEntry).n
	}
	n := 0
	errStop := errors.New("enough")
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable: counts as empty
		}
		if !d.IsDir() {
			if n++; n >= MaxIgnoredCount {
				return errStop
			}
		}
		return nil
	})
	ignoredCounts.Store(dir, countEntry{n: n, at: time.Now()})
	return n
}

// ignoredDir lists one level of a directory git ignores as a whole, from
// the directory itself: every entry ignored, directories without a count
// (each would be another walk).
func ignoredDir(r store.WorkspaceRepo, dir string, out FileList) (FileList, error) {
	abs := filepath.Join(r.Path, filepath.FromSlash(dir))
	// Never through a link out of the repo.
	root, err := filepath.EvalSymlinks(r.Path)
	if err != nil {
		return out, err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return out, err
	}
	if rel, err := filepath.Rel(root, real); err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
		return out, fmt.Errorf("%s links out of the repo", dir)
	}
	des, err := os.ReadDir(abs)
	if err != nil {
		return out, err
	}
	for _, de := range des {
		if len(out.Entries) >= MaxFileEntries {
			out.Truncated = true
			break
		}
		e := FileEntry{Name: de.Name(), Path: dir + "/" + de.Name(), Dir: de.IsDir(), Status: "!", Ignored: true}
		if !e.Dir {
			if fi, err := de.Info(); err == nil {
				e.Size = fi.Size()
			}
		}
		out.Entries = append(out.Entries, e)
	}
	sort.Slice(out.Entries, func(i, j int) bool {
		a, b := out.Entries[i], out.Entries[j]
		if a.Dir != b.Dir {
			return a.Dir
		}
		return a.Name < b.Name
	})
	return out, nil
}

// statusEntry is one record of `git status --porcelain -z`.
type statusEntry struct {
	xy, path string
	old      string // the source of a rename or copy
}

// letter is the one letter a file tree shows: an add, rename or copy in
// the index (it says more than a later edit), else the worktree's change,
// else the index's.
func (s statusEntry) letter() string {
	switch {
	case s.xy == "??":
		return "?"
	case s.xy == "!!":
		return "!"
	case strings.ContainsRune(s.xy, 'U') || s.xy == "AA" || s.xy == "DD":
		return "U"
	case strings.ContainsRune("ARC", rune(s.xy[0])):
		return s.xy[:1]
	case s.xy[1] != ' ':
		return s.xy[1:]
	default:
		return s.xy[:1]
	}
}

// parseStatus returns the paths of `git status --porcelain -z`.
func parseStatus(s string) []string {
	var out []string
	for _, e := range parseStatusEntries(s) {
		out = append(out, e.path)
	}
	return out
}

// parseStatusEntries reads `git status --porcelain -z`: "XY path\0", for a
// rename or copy "XY new\0old\0".
func parseStatusEntries(s string) []statusEntry {
	var out []statusEntry
	tok := strings.Split(s, "\x00")
	for i := 0; i < len(tok); i++ {
		t := tok[i]
		if len(t) < 4 {
			continue
		}
		e := statusEntry{xy: t[:2], path: t[3:]}
		if strings.ContainsAny(t[:2], "RC") && i+1 < len(tok) {
			i++
			e.old = tok[i]
		}
		out = append(out, e)
	}
	return out
}

// File preview limits (workspace.file).
const (
	DefaultFileBytes = 256 << 10
	MaxFileBytes     = 1 << 20
)

// FileContent is a read-only preview of a file in a workspace.
type FileContent struct {
	Repo string `json:"repo"`
	Path string `json:"path"` // relative to the repo, "/"-separated
	Size int64  `json:"size"`
	// Text is the start of the file, up to the limit asked for (cut at a
	// character, Truncated set); empty for a binary file or a link.
	Text      string `json:"text,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	Binary    bool   `json:"binary,omitempty"` // not UTF-8 text (or a NUL byte in it)
	// Link is where a symbolic link points; it is never followed.
	Link string `json:"link,omitempty"`
	// Turns, only when asked for (workspace.file with turns), says which
	// turn last wrote each range of lines of the whole file, from blame
	// over the workspace's turn snapshots; lines no finished turn wrote
	// are left out.
	Turns []LineTurns `json:"turns,omitempty"`
}

// located is a file of a workspace found the way ReadFile and HashFile
// need it: its repo, absolute path, path relative to the repo, and the
// real directory it lies in.
type located struct {
	repo store.WorkspaceRepo
	abs  string
	rel  string
	dir  string
}

// locate resolves path (relative to repo, or absolute as with FilePath)
// to a file inside one of w's repos: not git's own directory, and no
// directory on the way linking out of the repo.
func locate(w store.Workspace, repo, path string) (located, error) {
	abs, err := FilePath(w, repo, path)
	if err != nil {
		return located{}, err
	}
	var r store.WorkspaceRepo
	for _, x := range w.Repos {
		if rel, err := filepath.Rel(x.Path, abs); err == nil && rel != ".." && !strings.HasPrefix(rel, "../") && (r.Path == "" || len(x.Path) > len(r.Path)) {
			r = x
		}
	}
	if r.Path == "" {
		return located{}, fmt.Errorf("%s is not in a repo of %s", path, w.Ref())
	}
	rel, _ := filepath.Rel(r.Path, abs)
	rel = filepath.ToSlash(rel)
	// .git in any case: macOS file systems usually ignore it, so .GIT/config
	// is the same file.
	if rel == "." || slices.ContainsFunc(strings.Split(rel, "/"), func(seg string) bool { return strings.EqualFold(seg, ".git") }) {
		return located{}, fmt.Errorf("%s: not a file of the repo", path)
	}
	root, err := filepath.EvalSymlinks(r.Path)
	if err != nil {
		return located{}, err
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err != nil {
		return located{}, err
	}
	if d, err := filepath.Rel(root, dir); err != nil || d == ".." || strings.HasPrefix(d, "../") {
		return located{}, fmt.Errorf("%s: a directory on the way links out of the repo", path)
	}
	return located{repo: r, abs: abs, rel: rel, dir: dir}, nil
}

// openRegular opens a located regular file without following a link and
// without blocking (a FIFO put there since the check), and checks that it
// is the file fi describes, in a directory still inside the repo.
func openRegular(l located, fi os.FileInfo) (*os.File, error) {
	f, err := os.OpenFile(l.abs, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	ofi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if !ofi.Mode().IsRegular() || !os.SameFile(fi, ofi) {
		f.Close()
		return nil, fmt.Errorf("%s changed while it was opened", l.rel)
	}
	if again, err := filepath.EvalSymlinks(filepath.Dir(l.abs)); err != nil || again != l.dir {
		f.Close()
		return nil, fmt.Errorf("%s: a directory on the way changed while it was opened", l.rel)
	}
	return f, nil
}

// ReadFile reads the start of a file of a workspace for a preview, at most
// max bytes (DefaultFileBytes if 0, never more than MaxFileBytes). The
// path is relative to the repo or absolute as with FilePath, and nothing
// on the way may lead out of the repo: neither the file nor a directory
// above it may be a link to elsewhere, and a link itself is shown, not
// followed. Git's own directory stays out. Only regular files are read
// (a FIFO would block).
func ReadFile(w store.Workspace, repo, path string, max int) (FileContent, error) {
	if max <= 0 {
		max = DefaultFileBytes
	}
	max = min(max, MaxFileBytes)
	l, err := locate(w, repo, path)
	if err != nil {
		return FileContent{}, err
	}
	out := FileContent{Repo: strings.TrimPrefix(l.repo.RepoID, w.ProjectID+"/"), Path: l.rel}
	fi, err := os.Lstat(l.abs)
	if err != nil {
		return out, err
	}
	out.Size = fi.Size()
	switch {
	case fi.Mode()&os.ModeSymlink != 0:
		out.Link, err = os.Readlink(l.abs)
		return out, err
	case fi.IsDir():
		return out, fmt.Errorf("%s is a directory (workspace.files lists it)", path)
	case !fi.Mode().IsRegular():
		return out, fmt.Errorf("%s is not a regular file", path)
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && st.Nlink > 1 {
		return out, fmt.Errorf("%s has other names (a hard link), maybe outside the repo: not shown", path)
	}
	f, err := openRegular(l, fi)
	if err != nil {
		return out, err
	}
	defer f.Close()
	buf := make([]byte, max+1)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return out, err
	}
	return filePreview(out, buf[:n], max), nil
}

func filePreview(out FileContent, b []byte, max int) FileContent {
	if len(b) > max {
		b, out.Truncated = b[:max], true
		// a character cut at the limit goes: back to its first byte
		for i := len(b) - 1; i >= 0 && i >= len(b)-utf8.UTFMax; i-- {
			if utf8.RuneStart(b[i]) {
				if !utf8.FullRune(b[i:]) {
					b = b[:i]
				}
				break
			}
		}
	}
	if bytes.IndexByte(b, 0) >= 0 || !utf8.Valid(b) {
		out.Binary = true
		return out
	}
	out.Text = string(b)
	return out
}

// MaxHashBytes: a file larger than this gets no content hash (HashFile).
const MaxHashBytes = 8 << 20

// FileHash is what HashFile found: the file's repo id and path relative
// to it, its size and modification time (unix ms), and the sha256 of its
// content in hex ("" for a file over MaxHashBytes, a link or a
// directory).
type FileHash struct {
	RepoID string
	Rel    string
	Size   int64
	MTime  int64
	Hash   string
}

// HashFile hashes a file of a workspace named as with ReadFile, under the
// same rules: nothing on the way may lead out of the repo, a link is not
// followed. The content is never shown, so a hard link is hashed too.
func HashFile(w store.Workspace, path string) (FileHash, error) {
	l, err := locate(w, "", path)
	if err != nil {
		return FileHash{}, err
	}
	out := FileHash{RepoID: l.repo.RepoID, Rel: l.rel}
	fi, err := os.Lstat(l.abs)
	if err != nil {
		return out, err
	}
	out.Size, out.MTime = fi.Size(), fi.ModTime().UnixMilli()
	if !fi.Mode().IsRegular() || fi.Size() > MaxHashBytes {
		return out, nil
	}
	f, err := openRegular(l, fi)
	if err != nil {
		return out, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, io.LimitReader(f, MaxHashBytes+1)); err != nil {
		return out, err
	}
	out.Hash = hex.EncodeToString(h.Sum(nil))
	return out, nil
}
