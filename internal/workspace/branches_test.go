package workspace

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// CheckedOut maps each branch checked out in a worktree of the repo to that
// worktree's path; a detached HEAD lists nothing and neither does a folder
// that is no repo.
func TestCheckedOut(t *testing.T) {
	t.Parallel()
	repo, r := worktreeRepo(t)
	// git reports the worktree paths resolved; on macOS the temp folder lies
	// behind /var → /private/var, so compare through a symlink too.
	realRepo, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	realWt, err := filepath.EvalSymlinks(r.Path)
	if err != nil {
		t.Fatal(err)
	}
	held := CheckedOut(repo)
	if held["trunk"] != realRepo {
		t.Errorf("trunk = %q, want %q", held["trunk"], realRepo)
	}
	if held["sulky/x"] != realWt {
		t.Errorf("sulky/x = %q, want %q", held["sulky/x"], realWt)
	}
	// a detached worktree has no branch to map
	detached := filepath.Join(t.TempDir(), "detached")
	run(t, repo, "worktree", "add", "-q", "--detach", detached, "trunk")
	if held := CheckedOut(repo); len(held) != 2 {
		t.Fatalf("checked out: %v", held)
	}
	// a folder that is no repo lists nothing
	if m := CheckedOut(t.TempDir()); len(m) != 0 {
		t.Fatalf("non-repo: %v", m)
	}
}

// CurrentBranch is the branch checked out at path, read from .git/HEAD where
// that is a directory and through git where .git is a file (a worktree); ""
// when detached or not a repo.
func TestCurrentBranch(t *testing.T) {
	t.Parallel()
	repo, r := worktreeRepo(t)
	if got := CurrentBranch(repo); got != "trunk" {
		t.Errorf("main checkout = %q, want trunk", got)
	}
	if got := CurrentBranch(r.Path); got != "sulky/x" {
		t.Errorf("worktree = %q, want sulky/x", got)
	}
	run(t, r.Path, "checkout", "-q", "--detach", "HEAD")
	if got := CurrentBranch(r.Path); got != "" {
		t.Errorf("detached = %q, want empty", got)
	}
	if got := CurrentBranch(t.TempDir()); got != "" {
		t.Errorf("non-repo = %q, want empty", got)
	}
}

// OriginHead is the branch refs/remotes/origin/HEAD points to, "" when the
// clone has none.
func TestOriginHead(t *testing.T) {
	t.Parallel()
	repo := filepath.Join(t.TempDir(), "r")
	os.MkdirAll(repo, 0o755)
	gitInit(t, repo)
	if got := OriginHead(repo); got != "" {
		t.Errorf("without origin/HEAD = %q, want empty", got)
	}
	run(t, repo, "update-ref", "refs/remotes/origin/trunk", "HEAD")
	run(t, repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
	if got := OriginHead(repo); got != "trunk" {
		t.Errorf("origin/HEAD = %q, want trunk", got)
	}
}

// LastCommitAt is when HEAD was committed (unix ms), 0 without a commit.
func TestLastCommitAt(t *testing.T) {
	t.Parallel()
	repo := filepath.Join(t.TempDir(), "r")
	os.MkdirAll(repo, 0o755)
	gitInit(t, repo)
	got := LastCommitAt(repo)
	if got <= 0 {
		t.Fatalf("LastCommitAt = %d, want > 0", got)
	}
	ct, _ := strconv.ParseInt(strings.TrimSpace(run(t, repo, "log", "-1", "--format=%ct")), 10, 64)
	if got != ct*1000 {
		t.Errorf("LastCommitAt = %d, want %d", got, ct*1000)
	}
	// an unborn HEAD and a folder that is no repo: 0
	fresh := filepath.Join(t.TempDir(), "fresh")
	os.MkdirAll(fresh, 0o755)
	run(t, fresh, "init", "-q", "-b", "trunk")
	if got := LastCommitAt(fresh); got != 0 {
		t.Errorf("unborn HEAD = %d, want 0", got)
	}
	if got := LastCommitAt(t.TempDir()); got != 0 {
		t.Errorf("non-repo = %d, want 0", got)
	}
}

// Branches lists the local branches and the remote-tracking ones without a
// local branch of that name, newest tip first: the default branch is marked,
// a limit cuts the list, origin/HEAD is never listed, and a repo without
// commits lists none.
func TestBranches(t *testing.T) {
	t.Parallel()
	repo := filepath.Join(t.TempDir(), "r")
	os.MkdirAll(repo, 0o755)
	gitInit(t, repo)
	run(t, repo, "branch", "feature/x")
	run(t, repo, "branch", "older")
	run(t, repo, "update-ref", "refs/remotes/origin/feature/x", "HEAD") // shadowed by the local one
	run(t, repo, "update-ref", "refs/remotes/origin/remote-only", "HEAD")
	run(t, repo, "update-ref", "refs/remotes/origin/HEAD", "HEAD") // never listed
	run(t, repo, "update-ref", "refs/remotes/fork/other", "HEAD")

	bs, err := Branches(repo, "trunk", 0)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Branch{}
	for _, b := range bs {
		byName[b.Name] = b
	}
	if b, ok := byName["trunk"]; !ok || b.Remote != "" || !b.Default || b.Commit == "" || b.Subject != "init" || b.CommittedAt <= 0 {
		t.Errorf("trunk: %+v", b)
	}
	if b, ok := byName["feature/x"]; !ok || b.Remote != "" {
		t.Errorf("feature/x: %+v", b)
	}
	if b, ok := byName["remote-only"]; !ok || b.Remote != "origin" {
		t.Errorf("remote-only: %+v", b)
	}
	if b, ok := byName["other"]; !ok || b.Remote != "fork" {
		t.Errorf("fork/other: %+v", b)
	}
	if _, ok := byName["HEAD"]; ok {
		t.Error("origin/HEAD was listed")
	}
	if len(bs) != 5 { // trunk, feature/x, older, remote-only, other
		t.Fatalf("branches: %d, want 5: %+v", len(bs), bs)
	}

	// a limit cuts the list
	if limited, err := Branches(repo, "trunk", 2); err != nil || len(limited) != 2 {
		t.Fatalf("limit: %d %v", len(limited), err)
	}

	// a repo without commits lists none, without an error
	fresh := filepath.Join(t.TempDir(), "fresh")
	os.MkdirAll(fresh, 0o755)
	run(t, fresh, "init", "-q", "-b", "trunk")
	if bs, err := Branches(fresh, "trunk", 0); err != nil || len(bs) != 0 {
		t.Fatalf("unborn: %v %v", bs, err)
	}
	// a folder that is no repo fails
	if _, err := Branches(t.TempDir(), "trunk", 0); err == nil {
		t.Fatal("Branches outside a repo did not fail")
	}
}

// TestRepoLockKeyedByCommonDir: the main checkout and a linked worktree of
// one repository take one repository lock, so a `branch -m` in the
// worktree waits for a lock taken in the main checkout; a commit's
// checkout lock is another lock, and `worktree list` takes none.
func TestRepoLockKeyedByCommonDir(t *testing.T) {
	t.Parallel()
	repo, r := worktreeRepo(t)
	if a, b := repoKey(repo), repoKey(r.Path); a != b {
		t.Fatalf("main %q and worktree %q key different locks", a, b)
	}
	unlock := lockRepo(repo)
	m, ok := repoLocks.Load(repoKey(r.Path))
	if !ok || m.(*sync.Mutex).TryLock() {
		t.Fatal("the worktree's repository lock is free while the main checkout holds it")
	}
	// A commit's lock in the main checkout is not the repository lock.
	unlockCheckout := lockCheckout(repo)
	unlockCheckout()
	done := make(chan error, 1)
	go func() {
		_, err := gitOut(r.Path, "branch", "-m", r.Branch, "sulky/renamed")
		done <- err
	}()
	// `worktree list` is a read: it does not wait for the lock.
	if wt := CheckedOut(repo); wt["trunk"] == "" {
		t.Fatalf("worktree list while the lock is held: %v", wt)
	}
	unlock()
	if err := <-done; err != nil {
		t.Fatalf("branch -m: %v", err)
	}
	if changesRepo([]string{"worktree", "list", "--porcelain"}) || !changesRepo([]string{"-c", "core.hooksPath=/dev/null", "branch", "-m", "a", "b"}) || !changesRepo([]string{"worktree", "add", "x"}) {
		t.Fatal("changesRepo")
	}
}
