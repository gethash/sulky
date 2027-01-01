package workspace

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/paths"
	"github.com/gethash/sulky/internal/store"
)

func TestSlug(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"Fix the login bug in the header": "fix-the-login-bug",
		"  Übersetze die Hilfe!":          "uebersetze-die-hilfe",
		"Add 2FA":                         "add-2fa",
		"Don't break the build":           "dont-break-the-build",
		"日本語":                             "",
		"internationalization-and-localization-everywhere now": "internationalization-and",
		"one two three four five six":                          "one-two-three-four",
	} {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
		if got := Slug(in); len(got) > maxSlugLen {
			t.Errorf("Slug(%q) = %q too long", in, got)
		}
	}
}

// placesEnv is a project "p" with one git repo (branch trunk) and its
// manager.
func placesEnv(t *testing.T) (*Manager, string) {
	t.Helper()
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "app")
	os.MkdirAll(repo, 0o755)
	gitInit(t, repo)
	layout := paths.Layout{Home: filepath.Join(tmp, "home")}
	layout.Ensure()
	st, err := store.Open(layout.DB())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	m := &Manager{Layout: layout, Store: st}
	cfg := &config.Config{Project: map[string]config.Project{"p": {Name: "P", Harness: "claude", Repo: []config.Repo{{Name: "app", Path: repo}}}}}
	if err := m.SyncProjects(cfg); err != nil {
		t.Fatal(err)
	}
	return m, repo
}

func TestPlaces(t *testing.T) {
	t.Parallel()
	m, repo := placesEnv(t)
	run(t, repo, "branch", "feature/x")

	// An existing branch: a worktree on it, not sulky's own.
	pre, err := m.Preview("p", "x", CreateOptions{Place: PlaceBranch, Branch: "feature/x"})
	if err != nil || pre.Repos[0].Branch != "feature/x" || pre.Repos[0].CheckedOut != nil || pre.Repos[0].CreatedBranch {
		t.Fatalf("preview: %+v %v", pre, err)
	}
	w, err := m.Create("p", "x", CreateOptions{Place: PlaceBranch, Branch: "feature/x"})
	if err != nil || w.Kind != store.KindWorktree || w.Repos[0].Branch != "feature/x" || w.Repos[0].CreatedBranch {
		t.Fatalf("create on a branch: %+v %v", w, err)
	}
	// Checked out there now: the preview says where, a create refuses.
	pre, err = m.Preview("p", "y", CreateOptions{Place: PlaceBranch, Branch: "feature/x"})
	if err != nil || pre.Repos[0].CheckedOut == nil || pre.Repos[0].CheckedOut.WorkspaceID != w.ID || pre.Repos[0].CheckedOut.Workspace != "p/x" {
		t.Fatalf("preview of a held branch: %+v %v", pre.Repos[0].CheckedOut, err)
	}
	if _, err := m.Create("p", "y", CreateOptions{Place: PlaceBranch, Branch: "feature/x"}); err == nil || !strings.Contains(err.Error(), "p/x") {
		t.Fatalf("a held branch: %v", err)
	}
	// The project folder's branch: held by main.
	pre, _ = m.Preview("p", "y", CreateOptions{Place: PlaceBranch, Branch: "trunk"})
	if h := pre.Repos[0].CheckedOut; h == nil || !h.Main || h.Workspace != "p/main" {
		t.Fatalf("the folder's branch: %+v", h)
	}
	if _, err := m.Create("p", "y", CreateOptions{Place: PlaceBranch, Branch: "nope"}); err == nil {
		t.Fatal("a branch that does not exist")
	}

	// Archive with delete_branch keeps the person's branch, even forced.
	if err := m.Archive(w, ArchiveOptions{DeleteBranch: true, Force: true}); err != nil {
		t.Fatal(err)
	}
	if exec.Command("git", "-C", repo, "rev-parse", "--verify", "--quiet", "refs/heads/feature/x").Run() != nil {
		t.Fatal("archive deleted a branch sulky did not create")
	}

	// A new branch from a given base is sulky's; archived it goes.
	n, err := m.Create("p", "n", CreateOptions{Base: "feature/x"})
	if err != nil || !n.Repos[0].CreatedBranch || n.Repos[0].Base != "feature/x" {
		t.Fatalf("new branch: %+v %v", n, err)
	}
	checks, _ := m.ArchiveChecks(n, ArchiveOptions{DeleteBranch: true})
	if len(checks) != 1 || !checks[0].OK {
		t.Fatalf("checks: %+v", checks)
	}
	if err := m.Archive(n, ArchiveOptions{DeleteBranch: true}); err != nil {
		t.Fatal(err)
	}
	if exec.Command("git", "-C", repo, "rev-parse", "--verify", "--quiet", "refs/heads/sulky/n").Run() == nil {
		t.Fatal("sulky's landed branch stayed")
	}

	// Direct: the project folder, two at once, no worktree; archive
	// leaves the folder.
	d1, err := m.Create("p", "d1", CreateOptions{Place: PlaceDirect, Setup: true})
	if err != nil || d1.Kind != store.KindDirect || d1.Path != repo || d1.State != store.WSReady || !d1.Repos[0].IsGit || d1.Repos[0].IsWorktree {
		t.Fatalf("direct: %+v %v", d1, err)
	}
	if _, err := m.Create("p", "d2", CreateOptions{Place: PlaceDirect}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(m.Layout.WorkspaceDir("p", "d1")); err == nil {
		t.Fatal("a direct workspace made a folder")
	}
	if err := m.Archive(d1, ArchiveOptions{DeleteBranch: true, Force: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, ".git")); err != nil {
		t.Fatal("archiving a direct workspace touched the folder")
	}

	// Free names skip taken ones and branches of archived workspaces.
	if n, _ := m.FreeName("p", "d2"); n != "d2-2" {
		t.Fatalf("free name: %s", n)
	}
	if n, _ := m.FreeName("p", "n"); n != "n" {
		t.Fatalf("free name after the branch went: %s", n)
	}
	if n, _ := m.FreeName("p", ""); n != "workspace" {
		t.Fatalf("free name without a slug: %s", n)
	}
}

// A branch or base sulky is given must be one git takes as a branch, and
// never start with "+": a push refspec "+main" forces main. Git itself
// makes a branch "+trunk", so it can exist; sulky still refuses it.
func TestBranchNames(t *testing.T) {
	t.Parallel()
	for b, ok := range map[string]bool{
		"feature/x": true, "sulky/fix-2": true, "a+b": true, "v1.2": true,
		"+main": false, "-x": false, "HEAD": false, "a..b": false, "a b": false, "a~1": false, "a:b": false,
		"a@{1}": false, "@": false, "x.lock": false, "x/": false, "/x": false, "a//b": false, ".x": false,
		"a/.b": false, "x.": false, "a\x7fb": false, "a\tb": false,
	} {
		if err := checkBranchName(b); (err == nil) != ok {
			t.Errorf("checkBranchName(%q) = %v, want ok %v", b, err, ok)
		}
	}

	m, repo := placesEnv(t)
	run(t, repo, "branch", "+trunk")
	for i, opt := range []CreateOptions{{Place: PlaceBranch, Branch: "+trunk"}, {Base: "+trunk"}, {RestoreBranch: "+trunk"}} {
		name := fmt.Sprintf("x%d", i)
		if _, err := m.Preview("p", name, opt); err == nil || !strings.Contains(err.Error(), "not a valid branch name") {
			t.Errorf("preview %+v: %v", opt, err)
		}
		if _, err := m.Create("p", name, opt); err == nil || !strings.Contains(err.Error(), "not a valid branch name") {
			t.Errorf("create %+v: %v", opt, err)
		}
	}
	if out := run(t, repo, "worktree", "list", "--porcelain"); strings.Count(out, "worktree ") != 1 {
		t.Fatalf("a worktree was made:\n%s", out)
	}
}

// A project without git works directly, and its files come from the
// folder.
func TestPlacesWithoutGit(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	dir := filepath.Join(tmp, "notes")
	os.MkdirAll(filepath.Join(dir, "sub"), 0o755)
	os.WriteFile(filepath.Join(dir, "a.md"), []byte("a\n"), 0o644)
	layout := paths.Layout{Home: filepath.Join(tmp, "home")}
	layout.Ensure()
	st, err := store.Open(layout.DB())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := &Manager{Layout: layout, Store: st}
	if err := m.SyncProjects(&config.Config{Project: map[string]config.Project{"n": {Name: "N", Harness: "claude", Repo: []config.Repo{{Name: "notes", Path: dir}}}}}); err != nil {
		t.Fatal(err)
	}
	w, err := m.Create("n", "w", CreateOptions{Place: PlaceNew})
	if err != nil || w.Kind != store.KindDirect || w.Path != dir {
		t.Fatalf("no git: %+v %v", w, err)
	}
	if _, err := m.Create("n", "b", CreateOptions{Place: PlaceBranch, Branch: "x"}); err == nil {
		t.Fatal("a branch without git")
	}
	// branching = "pick" without git: no branch to pick, so directly.
	if p, err := m.Create("n", "p", CreateOptions{Place: PlaceBranch}); err != nil || p.Kind != store.KindDirect {
		t.Fatalf("pick without git: %+v %v", p, err)
	}
	l, err := Files(w.Repos[0], "", false)
	if err != nil || len(l.Entries) != 2 || l.Entries[0].Name != "sub" || !l.Entries[0].Dir || l.Entries[1].Name != "a.md" || l.Entries[1].Size != 2 {
		t.Fatalf("files without git: %+v %v", l, err)
	}
	if _, err := Files(w.Repos[0], "../x", false); err == nil {
		t.Fatal("a path outside the folder")
	}
}

// Branches of remotes: matched exactly, the local branch git makes for
// one is sulky's, and archiving never touches the remote's.
func TestRemoteBranches(t *testing.T) {
	t.Parallel()
	m, repo := placesEnv(t)
	run(t, repo, "remote", "add", "origin", "https://forge.test/acme/app.git")
	run(t, repo, "update-ref", "refs/remotes/origin/feature/x", "HEAD")
	run(t, repo, "update-ref", "refs/remotes/origin/rb", "HEAD")

	// "x" is not origin/feature/x.
	if _, err := m.Create("p", "x", CreateOptions{Place: PlaceBranch, Branch: "x"}); err == nil || !strings.Contains(err.Error(), `no branch "x"`) {
		t.Fatalf("a branch matched across a slash: %v", err)
	}
	// A branch only origin has: git makes the local branch, which is sulky's.
	w, err := m.Create("p", "r", CreateOptions{Place: PlaceBranch, Branch: "rb"})
	if err != nil || !w.Repos[0].CreatedBranch || w.Repos[0].Reused || w.Repos[0].Branch != "rb" {
		t.Fatalf("remote branch: %+v %v", w.Repos, err)
	}
	if err := m.Archive(w, ArchiveOptions{DeleteBranch: true, Force: true}); err != nil {
		t.Fatal(err)
	}
	if exec.Command("git", "-C", repo, "rev-parse", "--verify", "--quiet", "refs/heads/rb").Run() == nil {
		t.Fatal("the local branch sulky made stayed")
	}
	if exec.Command("git", "-C", repo, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/rb").Run() != nil {
		t.Fatal("archive touched the remote's branch")
	}
	// Two remotes with the branch: which one is not guessed.
	run(t, repo, "remote", "add", "fork", "https://forge.test/me/app.git")
	run(t, repo, "update-ref", "refs/remotes/fork/rb", "HEAD")
	if _, err := m.Create("p", "r2", CreateOptions{Place: PlaceBranch, Branch: "rb"}); err == nil || !strings.Contains(err.Error(), "several remotes") {
		t.Fatalf("a branch on two remotes: %v", err)
	}
}

// Direct workspaces share the project folder: a name is claimed once, two
// commits do not trip over each other's index.lock, and the dry run writes
// nothing.
func TestDirectShared(t *testing.T) {
	t.Parallel()
	m, repo := placesEnv(t)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = m.Create("p", "same", CreateOptions{Place: PlaceDirect})
		}(i)
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) || !errors.Is(cmp.Or(errs[0], errs[1]), ErrNameTaken) {
		t.Fatalf("two creates of one name: %v", errs)
	}
	if _, err := m.Create("p", "same", CreateOptions{Place: PlaceDirect}); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("a taken name: %v", err)
	}
	d1, _ := m.Store.WorkspaceByName("p", "same")
	d2, err := m.Create("p", "other", CreateOptions{Place: PlaceDirect})
	if err != nil {
		t.Fatal(err)
	}
	for round := range 5 {
		for f := range 20 {
			os.WriteFile(filepath.Join(repo, fmt.Sprintf("f%d-%d.txt", round, f)), []byte("x\n"), 0o644)
		}
		var cerrs [2]error
		for i, w := range []store.Workspace{d1, d2} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, cerrs[i] = Commit(w, fmt.Sprintf("round %d", round), nil, nil)
			}()
		}
		wg.Wait()
		if cerrs[0] != nil || cerrs[1] != nil {
			t.Fatalf("round %d: concurrent commits in one folder: %v", round, cerrs)
		}
	}
	if st := run(t, repo, "status", "--porcelain"); st != "" {
		t.Fatalf("left uncommitted: %s", st)
	}
}

// The dry run of a direct workspace in a project of several repos does
// not write the main workspace's folder of links.
func TestDirectPreviewWritesNothing(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	a, b := filepath.Join(tmp, "a"), filepath.Join(tmp, "b")
	for _, d := range []string{a, b} {
		os.MkdirAll(d, 0o755)
		gitInit(t, d)
	}
	layout := paths.Layout{Home: filepath.Join(tmp, "home")}
	layout.Ensure()
	st, err := store.Open(layout.DB())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := &Manager{Layout: layout, Store: st}
	if err := m.SyncProjects(&config.Config{Project: map[string]config.Project{"p": {Name: "P", Harness: "claude", Repo: []config.Repo{{Name: "a", Path: a}, {Name: "b", Path: b}}}}}); err != nil {
		t.Fatal(err)
	}
	links := layout.WorkspaceDir("p", MainName)
	if err := os.RemoveAll(links); err != nil {
		t.Fatal(err)
	}
	w, err := m.Preview("p", "d", CreateOptions{Place: PlaceDirect})
	if err != nil || w.Path != links || w.Kind != store.KindDirect {
		t.Fatalf("preview: %+v %v", w, err)
	}
	if _, err := os.Stat(links); !os.IsNotExist(err) {
		t.Fatalf("the dry run wrote %s: %v", links, err)
	}
	if _, err := m.Create("p", "d", CreateOptions{Place: PlaceDirect}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(links, "a")); err != nil {
		t.Fatalf("create made no links: %v", err)
	}
}
