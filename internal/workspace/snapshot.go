package workspace

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	pathpkg "path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/gethash/sulky/internal/store"
)

// SnapshotRef is the ref that keeps a workspace's snapshots in each of its
// repos (worktrees share refs with their main checkout, so the workspace
// id tells them apart). Its commits form a chain, each the working tree at
// a turn's start or end, so git keeps them, diffs between them are plain
// tree diffs, and blame over the chain says which turn wrote a line.
func SnapshotRef(wsID string) string { return "refs/sulky/snapshots/" + wsID }

// MaxSnapshotFile: untracked files larger than this stay out of a snapshot
// (a dump or build artefact .gitignore misses must not fill the object
// store at every turn); a diff then shows them as unchanged.
const MaxSnapshotFile = 5 << 20

// snapshotIdent is who the snapshot commits are by: never the person, and
// independent of their git config.
var snapshotIdent = []string{
	"GIT_AUTHOR_NAME=sulky", "GIT_AUTHOR_EMAIL=sulky@localhost",
	"GIT_COMMITTER_NAME=sulky", "GIT_COMMITTER_EMAIL=sulky@localhost",
}

// Snapshot records the working tree of each git repo of w (tracked and
// untracked files, not ignored ones, not those of copy_files) as a commit
// on SnapshotRef, whose parent is the previous snapshot, or for the first
// one the merge-base with the repo's base (HEAD in a main workspace). An
// unchanged tree reuses the previous commit. It returns the commit per repo
// id; a repo that failed is left out and named in the error.
//
// Like the diff it never runs repo code: filters are off, the real index is
// not touched (a copy of it is the temporary index, so its stat cache keeps
// `add` fast), no hooks run, commits are not signed.
func Snapshot(w store.Workspace, message string, copyFiles []string) (map[string]string, error) {
	out := map[string]string{}
	var errs []string
	for _, r := range w.Repos {
		if _, err := gitOut(r.Path, "rev-parse", "--git-dir"); err != nil {
			continue // plain folder
		}
		c, err := snapshotRepo(w.ID, r, message, copyFiles)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", filepath.Base(r.Path), err))
			continue
		}
		out[r.RepoID] = c
	}
	if len(errs) > 0 {
		return out, fmt.Errorf("snapshot: %s", strings.Join(errs, "; "))
	}
	return out, nil
}

func snapshotRepo(wsID string, r store.WorkspaceRepo, message string, copyFiles []string) (string, error) {
	env, err := filtersOff(r.Path)
	if err != nil {
		return "", err
	}
	// Hooks off for every call: `add` into the temporary index runs
	// post-index-change, update-ref reference-transaction.
	run := func(extra []string, args ...string) (string, error) {
		o, e, err := gitExec(r.Path, "", append(append([]string{}, env...), extra...), append(slices.Clip(hooksOff), args...)...)
		if err != nil && !(args[0] == "add" && onlyIgnored(err, e)) {
			return "", fmt.Errorf("git %s: %v: %s", args[0], err, strings.TrimSpace(e))
		}
		return strings.TrimSpace(o), nil
	}
	// A path for the temporary index, not a file: git refuses an empty one.
	dir, err := os.MkdirTemp("", "sulky-snap-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	idx := filepath.Join(dir, "index")
	if real, err := run(nil, "rev-parse", "--path-format=absolute", "--git-path", "index"); err == nil {
		_ = copyFile(real, idx, 0o600)
	}
	withIdx := []string{"GIT_INDEX_FILE=" + idx}

	specs := []string{"."}
	specs = append(specs, copySpecs(copyFiles, true)...)
	// Submodules stay as the index has them: adding one makes git look
	// inside it, under the submodule's own config (fsmonitor, filters).
	// The same holds for a repo nested in the worktree, untracked
	// ("dir/" in the listing below).
	staged, _ := run(withIdx, "ls-files", "-s", "-z")
	for _, e := range zlines(staged) {
		if meta, path, ok := strings.Cut(e, "\t"); ok && strings.HasPrefix(meta, "160000 ") {
			specs = append(specs, ":(exclude,literal)"+path)
		}
	}
	dirs, _ := run(nil, "ls-files", "-z", "--others", "--exclude-standard", "--directory", "--no-empty-directory")
	for _, f := range zlines(dirs) {
		if _, err := os.Lstat(filepath.Join(r.Path, f, ".git")); err == nil && strings.HasSuffix(f, "/") {
			specs = append(specs, ":(exclude,literal)"+strings.TrimSuffix(f, "/"))
		}
	}
	untracked, _ := run(nil, "ls-files", "-z", "--others", "--exclude-standard")
	for _, f := range zlines(untracked) {
		if fi, err := os.Lstat(filepath.Join(r.Path, f)); err == nil && fi.Mode().IsRegular() && fi.Size() > MaxSnapshotFile {
			specs = append(specs, ":(exclude,literal)"+f)
		}
	}
	add := append([]string{"add", "-A", "--ignore-errors", "--"}, specs...)
	addIdx := append(slices.Clip(withIdx), addEnv...)
	if _, err := run(addIdx, add...); err != nil {
		// The copy may have caught the index half-written by an agent's
		// git: once more from nothing (slower, every file is hashed).
		_ = os.Remove(idx)
		if _, err := run(addIdx, add...); err != nil {
			return "", err
		}
	}
	tree, err := run(withIdx, "write-tree")
	if err != nil {
		return "", err
	}

	ref := SnapshotRef(wsID)
	parent, _ := run(nil, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	old := parent
	if parent == "" {
		base := r.Base
		if base == "" {
			base = "HEAD"
		}
		if parent, err = run(nil, "merge-base", "HEAD", base); err != nil {
			if parent, err = run(nil, "rev-parse", "--verify", "--quiet", "HEAD^{commit}"); err != nil {
				parent = "" // a repo without a commit: the first snapshot is a root
			}
		}
	}
	if parent != "" {
		if t, err := run(nil, "rev-parse", parent+"^{tree}"); err == nil && t == tree && old != "" {
			return parent, nil // nothing changed since the last snapshot
		}
	}
	args := []string{"commit-tree", "--no-gpg-sign", tree, "-m", message}
	if parent != "" {
		args = append(args, "-p", parent)
	}
	commit, err := run(snapshotIdent, args...)
	if err != nil {
		return "", err
	}
	// Moves the ref only from the value read above: two snapshots of one
	// workspace at once would otherwise lose one (the daemon serialises
	// them; this keeps the chain whole regardless).
	upd := []string{"update-ref", "-m", "sulky snapshot", ref, commit}
	if old != "" {
		upd = append(upd, old)
	} else {
		upd = append(upd, "")
	}
	if _, err := run(nil, upd...); err != nil {
		return "", err
	}
	return commit, nil
}

// DropSnapshots removes a workspace's snapshot ref from a repo: git may
// then collect the commits. Archive keeps the ref (the history of an
// archived workspace reads it); this is for purging that history.
func DropSnapshots(repoPath, wsID string) error {
	defer lockRepo(repoPath)()
	return snapshotGit(context.Background(), io.Discard, store.WorkspaceRepo{RepoID: repoPath, Path: repoPath},
		"update-ref", "-d", SnapshotRef(wsID))
}

// Heads is the commit each git repo of w has checked out: the From of a
// diff of the uncommitted changes.
func Heads(w store.Workspace) map[string]string {
	out := map[string]string{}
	for _, r := range w.Repos {
		if h, err := gitOut(r.Path, "rev-parse", "--verify", "--quiet", "HEAD^{commit}"); err == nil {
			out[r.RepoID] = strings.TrimSpace(h)
		}
	}
	return out
}

// SnapshotFiles lists a directory from a snapshot commit, never from the
// repo folder's current working tree.
func SnapshotFiles(ctx context.Context, repo store.WorkspaceRepo, commit, dir string) (FileList, error) {
	dir, err := CleanRel(dir)
	out := FileList{Repo: repo.RepoID, Dir: dir, Entries: []FileEntry{}}
	if err != nil {
		return out, err
	}
	tree := commit
	if dir != "" {
		tree += ":" + dir
	}
	err = snapshotTree(ctx, repo, []string{"ls-tree", "-z", "-l", tree, "--"}, func(mode, path string, size int64) bool {
		if len(out.Entries) >= MaxFileEntries {
			out.Truncated = true
			return false
		}
		out.Entries = append(out.Entries, FileEntry{Name: path, Path: pathpkg.Join(dir, path), Dir: mode == "040000", Size: size})
		return true
	})
	sort.Slice(out.Entries, func(i, j int) bool {
		a, b := out.Entries[i], out.Entries[j]
		if a.Dir != b.Dir {
			return a.Dir
		}
		return a.Name < b.Name
	})
	return out, err
}

// SnapshotIndex indexes paths from the recorded trees without touching the
// working tree for timestamps or descending into submodules.
func SnapshotIndex(ctx context.Context, w store.Workspace, commits map[string]string) (*FileIndex, error) {
	ix := &FileIndex{snapshot: true}
	for _, repo := range w.Repos {
		commit := commits[repo.RepoID]
		if commit == "" {
			continue
		}
		short := strings.TrimPrefix(repo.RepoID, w.ProjectID+"/")
		err := snapshotTree(ctx, repo, []string{"ls-tree", "-r", "-z", commit, "--"}, func(_, path string, _ int64) bool {
			if len(ix.Files) >= MaxIndexFiles {
				ix.Truncated = true
				return false
			}
			ix.Files = append(ix.Files, IndexedFile{RepoID: repo.RepoID, Repo: short, Path: path,
				lower: strings.ToLower(path), base: strings.LastIndexByte(path, '/') + 1})
			return true
		})
		if err != nil {
			return ix, err
		}
		if ix.Truncated {
			break
		}
	}
	return ix, nil
}

// SnapshotFile reads a blob, limiting the retained output even for very
// large files. A symlink's blob contains the link text, not its target.
func SnapshotFile(ctx context.Context, repo store.WorkspaceRepo, commit, rel string, max int) (FileContent, error) {
	out := FileContent{Path: rel}
	if max <= 0 {
		max = DefaultFileBytes
	}
	max = min(max, MaxFileBytes)
	mode := ""
	err := snapshotTree(ctx, repo, []string{"ls-tree", "-z", "-l", commit, "--", rel}, func(m, path string, size int64) bool {
		if path == rel {
			mode, out.Size = m, size
		}
		return false
	})
	if err != nil {
		return out, err
	}
	switch mode {
	case "":
		return out, fmt.Errorf("%s is not in the snapshot", rel)
	case "040000":
		return out, fmt.Errorf("%s is a directory (workspace.files lists it)", rel)
	}
	buf := &snapshotPreview{remaining: max + 1}
	if err := snapshotGit(ctx, buf, repo, "show", "--no-textconv", "--no-ext-diff", commit+":"+rel); err != nil {
		return out, err
	}
	if mode == "120000" {
		out.Link = buf.data.String()
		out.Truncated = out.Size > int64(buf.data.Len())
		return out, nil
	}
	return filePreview(out, buf.data.Bytes(), max), nil
}

func snapshotTree(ctx context.Context, repo store.WorkspaceRepo, args []string, visit func(mode, path string, size int64) bool) error {
	var buf strings.Builder
	if err := snapshotGit(ctx, &buf, repo, args...); err != nil {
		return err
	}
	for entry := range strings.SplitSeq(buf.String(), "\x00") {
		head, path, ok := strings.Cut(entry, "\t")
		fields := strings.Fields(head)
		if !ok || len(fields) < 3 || fields[1] == "commit" {
			continue // gitlink to a submodule
		}
		var size int64
		if len(fields) == 4 {
			size, _ = strconv.ParseInt(fields[3], 10, 64)
		}
		if !visit(fields[0], path, size) {
			break
		}
	}
	return nil
}

func snapshotGit(ctx context.Context, out io.Writer, repo store.WorkspaceRepo, args ...string) error {
	env := []string{"GIT_OPTIONAL_LOCKS=0", "GIT_LITERAL_PATHSPECS=1", "GIT_NO_LAZY_FETCH=1", "GIT_NO_REPLACE_OBJECTS=1"}
	e, err := gitExecTo(ctx, out, repo.Path, "", env, append(slices.Clip(hooksOff), args...)...)
	if err != nil {
		return fmt.Errorf("%s: %w: %s", repo.RepoID, err, strings.TrimSpace(e))
	}
	return nil
}

type snapshotPreview struct {
	data      bytes.Buffer
	remaining int
}

func (b *snapshotPreview) Write(p []byte) (int, error) {
	n := min(len(p), b.remaining)
	_, _ = b.data.Write(p[:n])
	b.remaining -= n
	return len(p), nil
}
