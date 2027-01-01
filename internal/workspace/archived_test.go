package workspace

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/store"
)

func TestArchivedBranchState(t *testing.T) {
	t.Parallel()
	_, repo := placesEnv(t)
	r := store.WorkspaceRepo{Path: repo, IsWorktree: true, Branch: "sulky/feat"}
	check := func(want string) {
		t.Helper()
		if got := BranchStateOf(r); got != want {
			t.Errorf("branch state = %q, want %q", got, want)
		}
	}
	run(t, repo, "branch", r.Branch)
	check("kept")
	if err := os.Rename(repo, repo+".away"); err != nil {
		t.Fatal(err)
	}
	check("unknown")
	if note := ArchivedCommits(r).Note; !strings.Contains(note, "could not check") {
		t.Errorf("unavailable repo: %q", note)
	}
	if err := os.Rename(repo+".away", repo); err != nil {
		t.Fatal(err)
	}
	check("kept")
	run(t, repo, "branch", "-D", r.Branch)
	run(t, repo, "branch", r.Branch+"/other")
	check("deleted")
	r.IsWorktree = false
	check("")
}

// ResolveAny: an id exactly (archived too), a ref the active workspace
// first, else the newest archived one of that name; Resolve stays active
// only.
func TestResolveAny(t *testing.T) {
	t.Parallel()
	m, _ := placesEnv(t)
	first, err := m.Create("p", "feat", CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Archive(first, ArchiveOptions{}); err != nil {
		t.Fatal(err)
	}
	second, err := m.Create("p", "feat", CreateOptions{}) // continues sulky/feat
	if err != nil || !second.Repos[0].Reused || !second.Repos[0].CreatedBranch {
		t.Fatalf("second feat: %+v %v", second, err)
	}
	if err := m.Archive(second, ArchiveOptions{}); err != nil {
		t.Fatal(err)
	}
	if w, err := m.ResolveAny("p/feat"); err != nil || w.ID != second.ID || w.ArchivedAt == 0 {
		t.Fatalf("newest archived by ref: %+v %v", w.ID, err)
	}
	active, err := m.Create("p", "feat", CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for ref, want := range map[string]string{"p/feat": active.ID, first.ID: first.ID, second.ID: second.ID, active.ID: active.ID} {
		if w, err := m.ResolveAny(ref); err != nil || w.ID != want {
			t.Errorf("ResolveAny(%s) = %s %v, want %s", ref, w.ID, err, want)
		}
	}
	if _, err := m.Resolve(first.ID); err == nil {
		t.Error("Resolve must not find an archived workspace by its id")
	}
	if _, err := m.ResolveAny("p/nope"); err == nil {
		t.Error("an unknown ref")
	}
	if a, _ := m.Store.Workspace(first.ID); BranchStateOf(AtRepos(a, mustRepos(t, m)).Repos[0]) != BranchKept {
		t.Error("the branch is still there")
	}
}

// Restoring continues the old branch where it exists (sulky's own stays
// sulky's), and starts a new one from the old base where it was deleted.
func TestRestoreBranches(t *testing.T) {
	t.Parallel()
	m, repo := placesEnv(t)
	old, err := m.Create("p", "fix", CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	run(t, old.Path, "commit", "-q", "--allow-empty", "-m", "work")
	if err := m.Archive(old, ArchiveOptions{}); err != nil {
		t.Fatal(err)
	}
	old, _ = m.Store.Workspace(old.ID)
	restore := func() CreateOptions {
		return CreateOptions{RestoredFrom: old.ID, Restore: map[string]RestoreRepo{"p/app": {Branch: old.Repos[0].Branch, Base: old.Repos[0].Base}}}
	}
	back, err := m.Create("p", "again", restore())
	if err != nil || back.Repos[0].Branch != "sulky/fix" || !back.Repos[0].Reused || back.Repos[0].Restored != RestoredContinued || !back.Repos[0].CreatedBranch || back.RestoredFrom != old.ID {
		t.Fatalf("restore on the kept branch: %+v %v", back, err)
	}
	if got := run(t, back.Repos[0].Path, "log", "-1", "--format=%s"); got != "work\n" {
		t.Fatalf("the restored worktree is not on the old branch: %q", got)
	}
	// Restoring it a second time while the branch is checked out there.
	if _, err := m.Preview("p", "third", restore()); err == nil {
		t.Fatal("a branch checked out in a workspace cannot be restored twice")
	}
	if err := m.Archive(back, ArchiveOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	run(t, repo, "branch", "-D", "sulky/fix")
	pre, err := m.Preview("p", "fix", restore())
	if err != nil || pre.Repos[0].Branch != "sulky/fix" || pre.Repos[0].Reused || pre.Repos[0].Restored != RestoredNew || pre.Repos[0].Base != "trunk" {
		t.Fatalf("preview with the branch gone: %+v %v", pre, err)
	}
	fresh, err := m.Create("p", "fix", restore())
	if err != nil || fresh.Repos[0].Branch != "sulky/fix" || fresh.Repos[0].Reused || !fresh.Repos[0].CreatedBranch {
		t.Fatalf("restore with the branch gone: %+v %v", fresh, err)
	}
	if exec.Command("git", "-C", repo, "rev-parse", "--verify", "--quiet", "refs/heads/sulky/fix").Run() != nil {
		t.Fatal("no new branch")
	}
}

func mustRepos(t *testing.T, m *Manager) []store.Repo {
	t.Helper()
	rs, err := m.Store.AllRepos("p")
	if err != nil {
		t.Fatal(err)
	}
	return rs
}
