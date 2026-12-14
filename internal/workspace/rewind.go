package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// RestoreTree makes the working tree of the repo at path hold what commit
// to holds, where commit from holds what it has now (a snapshot just
// taken, or HEAD of a fresh checkout): files that differ are written,
// files only in from are removed. Files in neither (ignored ones, those of
// copy_files, untracked files too large for a snapshot) stay. The index
// is then reset to HEAD, so the restored state shows as uncommitted
// changes; HEAD and the branch stay where they are. It returns the paths
// that changed. Like the snapshots it runs no filter of the repo.
func RestoreTree(path, from, to string) ([]string, error) {
	env, err := filtersOff(path)
	if err != nil {
		return nil, err
	}
	run := func(extra []string, args ...string) (string, error) {
		o, e, err := gitExec(path, "", append(append([]string{}, env...), extra...), args...)
		if err != nil {
			return "", fmt.Errorf("git %s: %v: %s", args[0], err, strings.TrimSpace(e))
		}
		return o, nil
	}
	changed, err := run(nil, "diff-tree", "-r", "-z", "--name-only", "--no-renames", "--no-ext-diff", "--no-textconv", from, to)
	if err != nil {
		return nil, err
	}
	paths := zlines(changed)
	if len(paths) == 0 {
		return nil, nil
	}
	dir, err := os.MkdirTemp("", "sulky-rewind-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	idx := []string{"GIT_INDEX_FILE=" + filepath.Join(dir, "index")}
	if _, err := run(idx, "read-tree", from); err != nil {
		return nil, err
	}
	// Two trees with --reset: what changes between them is written or
	// removed, whatever the working tree has there now (from is it).
	if _, err := run(idx, "read-tree", "--reset", "-u", from, to); err != nil {
		return nil, err
	}
	if _, errOut, err := gitRun(path, "", "reset", "-q"); err != nil {
		return paths, fmt.Errorf("git reset: %v: %s", err, strings.TrimSpace(errOut))
	}
	return paths, nil
}

// CheckoutAt points the freshly created worktree at path (its branch made
// just now) at commit, the HEAD of the workspace it copies.
func CheckoutAt(path, commit string) error {
	if out, err := gitOut(path, "reset", "-q", "--hard", commit); err != nil {
		return fmt.Errorf("git reset in %s: %v: %s", path, err, strings.TrimSpace(out))
	}
	return nil
}
