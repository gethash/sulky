package workspace

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gethash/sulky/internal/store"
)

// RefPaths lists the files and folders whose (mtime, size, existence)
// change when the refs of the repo at r move: HEAD and its reflog, the
// packed refs, FETCH_HEAD, the branch, its base and its upstream ref and
// their reflogs, and the folder of the branch reflogs. A caller that stats
// them every few seconds notices a commit, checkout, fetch, push or rebase
// without running git. Nothing here executes git or repo code: the files
// are read as text. The list is empty for a folder that is no git repo.
//
// It follows the checkout: a main or direct workspace has no fixed branch,
// so the branch is read from HEAD each time.
func RefPaths(r store.WorkspaceRepo) []string {
	gitDir, common, ok := gitDirs(r.Path)
	if !ok {
		return nil
	}
	paths := []string{
		filepath.Join(gitDir, "HEAD"),
		filepath.Join(gitDir, "logs", "HEAD"),
		filepath.Join(common, "packed-refs"),
		filepath.Join(common, "FETCH_HEAD"),
		filepath.Join(common, "logs", "refs", "heads"),
	}
	branch := r.Branch
	if !r.IsWorktree || branch == "" {
		branch = headBranch(gitDir)
	}
	ref := func(name string) {
		if !safeRefName(name) {
			return
		}
		paths = append(paths, filepath.Join(common, "refs", "heads", name), filepath.Join(common, "logs", "refs", "heads", name))
	}
	if branch != "" {
		ref(branch)
		if remote, merge := branchUpstream(common, branch); safeRefName(remote) && safeRefName(merge) {
			paths = append(paths, filepath.Join(common, "refs", "remotes", remote, merge))
		} else if safeRefName(branch) {
			paths = append(paths, filepath.Join(common, "refs", "remotes", "origin", branch))
		}
	}
	if r.Base != "" && r.Base != branch {
		ref(r.Base)
		if safeRefName(r.Base) {
			paths = append(paths, filepath.Join(common, "refs", "remotes", "origin", r.Base))
		}
	}
	return paths
}

// safeRefName: a branch name as git allows it never holds "..", and one
// that does (a store row gone wrong) must not walk out of the refs folder.
func safeRefName(s string) bool {
	return s != "" && !strings.Contains(s, "..") && !filepath.IsAbs(s)
}

// headBranch is the branch HEAD points at ("" when detached or unreadable).
func headBranch(gitDir string) string {
	b, err := os.ReadFile(filepath.Join(gitDir, "HEAD"))
	if err != nil {
		return ""
	}
	ref, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "ref: refs/heads/")
	if !ok {
		return ""
	}
	return ref
}

// branchUpstream reads the branch's remote and the branch it tracks there
// ("origin", "x") from the repo's config file; "" when it has none. It
// reads the file as text and runs nothing.
func branchUpstream(common, branch string) (remote, merge string) {
	f, err := os.Open(filepath.Join(common, "config"))
	if err != nil {
		return "", ""
	}
	defer f.Close()
	want := fmt.Sprintf("[branch %q]", branch)
	in := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") {
			in = strings.EqualFold(line, want)
			continue
		}
		if !in {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), `"`)
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "remote":
			remote = v
		case "merge":
			merge = strings.TrimPrefix(v, "refs/heads/")
		}
	}
	return remote, merge
}

// incomingLimit is how many of the base's new commits Incoming reads.
const incomingLimit = 50

// Incoming lists the newest commits the base has and the branch does not
// (the ones a "behind" count counts), newest first, at most incomingLimit:
// a client wants the sessions behind them, which is in their trailers. The
// graph, refs and marks of LogCommit are not filled. It is empty without a
// base or branch tip, and when git fails or ctx ends.
func Incoming(ctx context.Context, r store.WorkspaceRepo) []LogCommit {
	if r.Base == "" {
		return nil
	}
	ids, err := resolveCtx(ctx, r.Path, tip(r), r.Base)
	if err != nil || ids[0] == "" || ids[1] == "" {
		return nil
	}
	out, err := gitReadCtx(ctx, r.Path, "", "log", "--no-color", "-z", fmt.Sprintf("--max-count=%d", incomingLimit),
		"--format="+logFormat, ids[1], "^"+ids[0], "--")
	if err != nil {
		return nil
	}
	return parseLog(out)
}
