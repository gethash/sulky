package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/gethash/sulky/internal/store"
)

// RefPaths names what moves with the refs of a linked worktree: its own
// HEAD and reflog, and the common folder's refs of the branch, base and
// upstream. Statting them tells a commit, as the daemon's ref watcher does.
func TestRefPaths(t *testing.T) {
	t.Parallel()
	repo, r := worktreeRepo(t)
	run(t, repo, "config", "branch.sulky/x.remote", "upstream")
	run(t, repo, "config", "branch.sulky/x.merge", "refs/heads/sulky/y")
	real, err := filepath.EvalSymlinks(repo) // git reports the resolved path (macOS /var)
	if err != nil {
		t.Fatal(err)
	}
	common := filepath.Join(real, ".git")
	want := []string{
		filepath.Join(common, "worktrees", "wt", "HEAD"),
		filepath.Join(common, "worktrees", "wt", "logs", "HEAD"),
		filepath.Join(common, "packed-refs"),
		filepath.Join(common, "FETCH_HEAD"),
		filepath.Join(common, "logs", "refs", "heads"),
		filepath.Join(common, "refs", "heads", "sulky/x"),
		filepath.Join(common, "refs", "heads", "trunk"),
		filepath.Join(common, "refs", "remotes", "upstream", "sulky/y"),
		filepath.Join(common, "refs", "remotes", "origin", "trunk"),
	}
	got := RefPaths(r)
	for _, p := range want {
		if !slices.Contains(got, p) {
			t.Errorf("missing %s in %v", p, got)
		}
	}

	// A commit moves at least one of them.
	sig := func() map[string]string {
		out := map[string]string{}
		for _, p := range RefPaths(r) {
			if fi, err := os.Stat(p); err == nil {
				out[p] = fmt.Sprint(fi.ModTime().UnixNano(), "/", fi.Size())
			} else {
				out[p] = "-"
			}
		}
		return out
	}
	before := sig()
	run(t, r.Path, "commit", "-q", "--allow-empty", "-m", "work")
	after := sig()
	moved := 0
	for p, v := range after {
		if before[p] != v {
			moved++
		}
	}
	if moved == 0 {
		t.Fatal("a commit changed none of the watched files")
	}

	// Without an upstream in the config, origin/<branch>; a branch that
	// would walk out of the refs folder is dropped; a folder without git
	// has nothing.
	run(t, repo, "config", "--unset", "branch.sulky/x.remote")
	if got := RefPaths(r); !slices.Contains(got, filepath.Join(common, "refs", "remotes", "origin", "sulky/x")) {
		t.Errorf("no default upstream: %v", got)
	}
	evil := r
	evil.Branch = "../../x"
	for _, p := range RefPaths(evil) {
		if filepath.Base(filepath.Dir(p)) == ".." || len(p) < len(common) {
			t.Errorf("walked out: %s", p)
		}
	}
	if got := RefPaths(store.WorkspaceRepo{Path: t.TempDir()}); len(got) != 0 {
		t.Errorf("no git: %v", got)
	}
	// A main checkout follows the branch HEAD names.
	run(t, repo, "checkout", "-q", "-b", "other")
	if got := RefPaths(store.WorkspaceRepo{Path: real}); !slices.Contains(got, filepath.Join(common, "refs", "heads", "other")) {
		t.Errorf("main checkout does not follow HEAD: %v", got)
	}
}

// Incoming lists what the base gained, newest first, with the trailers.
func TestIncoming(t *testing.T) {
	t.Parallel()
	repo, r := worktreeRepo(t)
	if got := Incoming(t.Context(), r); len(got) != 0 {
		t.Fatalf("nothing gained yet: %+v", got)
	}
	run(t, repo, "commit", "-q", "--allow-empty", "-m", "one\n\nSulky-Session: s1\nSulky-Turn: 4")
	run(t, repo, "commit", "-q", "--allow-empty", "-m", "two")
	got := Incoming(t.Context(), r)
	if len(got) != 2 || got[0].Subject != "two" || got[1].Subject != "one" || got[1].Session != "s1" || got[1].Turn != 4 || got[0].Session != "" {
		t.Fatalf("incoming: %+v", got)
	}
	r.Base = ""
	if got := Incoming(t.Context(), r); got != nil {
		t.Fatalf("no base: %+v", got)
	}
}
