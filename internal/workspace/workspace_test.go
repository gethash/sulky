package workspace

import (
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
	"github.com/gethash/sulky/internal/testenv"
)

// TestMain gives every test the git identity at once: most tests here run
// in parallel (each in its own repos), and t.Setenv refuses those. The few
// that change package state (filterTTL, RemoteTimeout, PATH or the
// environment) stay sequential and so never overlap them.
func TestMain(m *testing.M) {
	testenv.LeaveSession()
	testenv.GitIdentityAll()
	os.Exit(m.Run())
}

func gitInit(t testing.TB, dir string) {
	t.Helper()
	for _, args := range [][]string{
		{"init", "-q", "-b", "trunk"},
		{"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "init"},
	} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
}

func TestCreateWorkspaceMultiRepo(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	a, b, plain := filepath.Join(tmp, "a"), filepath.Join(tmp, "b"), filepath.Join(tmp, "docs")
	for _, d := range []string{a, b, plain} {
		os.MkdirAll(d, 0o755)
	}
	gitInit(t, a)
	gitInit(t, b)

	layout := paths.Layout{Home: filepath.Join(tmp, "home")}
	layout.Ensure()
	st, err := store.Open(layout.DB())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := &Manager{Layout: layout, Store: st}
	cfg := &config.Config{Project: map[string]config.Project{"p": {Name: "P", Harness: "claude", Repo: []config.Repo{
		{Name: "a", Path: a}, {Name: "b", Path: b}, {Name: "docs", Path: plain},
	}}}}
	if err := m.SyncProjects(cfg); err != nil {
		t.Fatal(err)
	}
	main, err := m.Resolve("p")
	if err != nil || main.Kind != "main" {
		t.Fatalf("main: %+v %v", main, err)
	}
	if target, _ := os.Readlink(filepath.Join(main.Path, "a")); target != a {
		t.Fatalf("main symlink a -> %q", target)
	}
	repos, _ := st.Repos("p")
	if repos[0].DefaultBranch != "trunk" || repos[2].IsGit {
		t.Fatalf("repos: %+v", repos)
	}

	os.WriteFile(filepath.Join(a, ".gitignore"), []byte(".env\nconf/\n"), 0o644)
	exec.Command("git", "-C", a, "add", ".gitignore").Run()
	exec.Command("git", "-C", a, "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "ignore").Run()
	os.WriteFile(filepath.Join(a, ".env"), []byte("SECRET=1\n"), 0o600)
	os.MkdirAll(filepath.Join(a, "conf"), 0o755)
	os.WriteFile(filepath.Join(a, "conf", "local.json"), []byte("{}"), 0o644)
	from, to := testenv.PortRange(t, 30, 10)
	ports := PortRange{From: from, To: to, Block: 10}
	w, err := m.Create("p", "feat", CreateOptions{CopyFiles: []string{".env", "conf", "missing.txt"}, Setup: true, Ports: ports})
	if err != nil {
		t.Fatal(err)
	}
	if w.Path != layout.WorkspaceDir("p", "feat") || len(w.Repos) != 3 {
		t.Fatalf("ws: %+v", w)
	}
	out, err := exec.Command("git", "-C", filepath.Join(w.Path, "a"), "branch", "--show-current").Output()
	if err != nil || string(out) != "sulky/feat\n" {
		t.Fatalf("branch: %q %v", out, err)
	}
	if fi, err := os.Lstat(filepath.Join(w.Path, "docs")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("plain folder should be symlinked")
	}
	if b, err := os.ReadFile(filepath.Join(w.Path, "a", ".env")); err != nil || string(b) != "SECRET=1\n" {
		t.Fatalf("copy_files .env: %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(w.Path, "a", "conf", "local.json")); err != nil {
		t.Fatal("copy_files dir")
	}
	if w.PortBase != from || w.State != store.WSSettingUp || w.Repos[0].Base != "trunk" {
		t.Fatalf("port/state/base: %d %s %+v", w.PortBase, w.State, w.Repos[0])
	}
	w2, err := m.Create("p", "second", CreateOptions{Ports: ports})
	if err != nil || w2.PortBase != from+10 {
		t.Fatalf("second block: %d %v", w2.PortBase, err)
	}
	env := strings.Join(Env(w2, 10), " ")
	if !strings.Contains(env, fmt.Sprintf("PORT=%d", from+10)) || !strings.Contains(env, "SULKY_WORKSPACE=p/second") {
		t.Fatal(env)
	}

	// Diff: one commit on the branch, one uncommitted change, one untracked file.
	wa := filepath.Join(w.Path, "a")
	os.WriteFile(filepath.Join(wa, "committed.txt"), []byte("c\n"), 0o644)
	exec.Command("git", "-C", wa, "add", "committed.txt").Run()
	exec.Command("git", "-C", wa, "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "c").Run()
	os.WriteFile(filepath.Join(wa, "new.txt"), []byte("n\n"), 0o644)
	diffs := Diff(w, DiffOptions{Patch: true})
	if len(diffs) != 2 { // a and b (docs is a plain folder)
		t.Fatalf("diffs: %+v", diffs)
	}
	da := diffs[0]
	got := strings.Join(da.Files, ",")
	if da.Base != "trunk" || !strings.Contains(got, "committed.txt") || !strings.Contains(got, "new.txt") || !strings.Contains(da.Patch, "+n") {
		t.Fatalf("diff a: files=%s patch=%q", got, da.Patch)
	}
	if strings.Contains(got, ".env") {
		t.Fatal("ignored copy_files (.env) must not show up in the diff")
	}

	// Archive refuses dirty worktrees, frees the port with --force.
	if err := m.Archive(w, ArchiveOptions{}); err == nil {
		t.Fatal("dirty archive must fail")
	}
	if err := m.Archive(w, ArchiveOptions{Force: true, DeleteBranch: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(w.Path); !os.IsNotExist(err) {
		t.Fatal("worktree dir still there")
	}
	if out, _ := exec.Command("git", "-C", a, "branch", "--list", "sulky/feat").Output(); len(out) != 0 {
		t.Fatal("branch not deleted")
	}
	if used, _ := st.UsedPorts(); used[from] || !used[from+10] {
		t.Fatalf("ports after archive: %v", used)
	}
	if _, err := m.Create("p", "feat", CreateOptions{}); err != nil {
		t.Fatalf("name reusable after archive: %v", err)
	}
	if _, err := m.Create("p", "second", CreateOptions{}); err == nil {
		t.Fatal("duplicate must fail")
	}
	// Rollback: the branch is checked out in b's main checkout, so b fails
	// after a succeeded → a's worktree and new branch must be removed again.
	exec.Command("git", "-C", b, "checkout", "-q", "-b", "sulky/clash").Run()
	if _, err := m.Create("p", "clash", CreateOptions{}); err == nil {
		t.Fatal("expected failure")
	}
	if _, err := os.Stat(layout.WorkspaceDir("p", "clash")); !os.IsNotExist(err) {
		t.Fatal("rollback left directory behind")
	}
	if out, _ := exec.Command("git", "-C", a, "branch", "--list", "sulky/clash").Output(); len(out) != 0 {
		t.Fatal("rollback left the new branch in a")
	}
	if out, _ := exec.Command("git", "-C", b, "branch", "--list", "sulky/clash").Output(); len(out) == 0 {
		t.Fatal("rollback must not delete a pre-existing branch")
	}

	// Re-creating an archived name continues on the kept branch; the dry
	// run says so before, and changes nothing.
	pre, err := m.Preview("p", "second2", CreateOptions{Setup: true})
	if err != nil || pre.ID != "" || pre.State != store.WSSettingUp || len(pre.Repos) == 0 || pre.Repos[0].Reused || pre.Repos[0].Branch != "sulky/second2" {
		t.Fatalf("preview of a new name: %+v %v", pre, err)
	}
	if _, err := os.Stat(m.Layout.WorkspaceDir("p", "second2")); err == nil {
		t.Fatal("the dry run created the workspace directory")
	}
	if _, err := m.Preview("p", "feat", CreateOptions{}); err == nil {
		t.Fatal("dry run of an existing workspace must fail like create")
	}
	w3, err := m.Create("p", "second2", CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(w3.Path, "a", "kept.txt"), []byte("k"), 0o644)
	exec.Command("git", "-C", filepath.Join(w3.Path, "a"), "add", ".").Run()
	exec.Command("git", "-C", filepath.Join(w3.Path, "a"), "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "k").Run()
	if err := m.Archive(w3, ArchiveOptions{}); err != nil {
		t.Fatal(err)
	}
	if pre, err := m.Preview("p", "second2", CreateOptions{}); err != nil || !pre.Repos[0].Reused {
		t.Fatalf("preview with the kept branch: %+v %v", pre.Repos, err)
	}
	w4, err := m.Create("p", "second2", CreateOptions{})
	if err != nil || !w4.Repos[0].Reused {
		t.Fatalf("recreate with kept branch: %v %+v", err, w4.Repos)
	}
	if _, err := os.Stat(filepath.Join(w4.Path, "a", "kept.txt")); err != nil {
		t.Fatal("kept branch not reused")
	}
}

// Two concurrent creates of one name: one wins, and the loser's rollback
// must not delete the winner's worktree.
func TestConcurrentCreateSameName(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	site := filepath.Join(tmp, "site")
	os.MkdirAll(site, 0o755)
	gitInit(t, site)
	layout := paths.Layout{Home: filepath.Join(tmp, "home")}
	layout.Ensure()
	st, _ := store.Open(layout.DB())
	defer st.Close()
	m := &Manager{Layout: layout, Store: st}
	m.SyncProjects(&config.Config{Project: map[string]config.Project{"p": {Name: "P", Harness: "claude", Repo: []config.Repo{{Name: "site", Path: site}}}}})
	var wg sync.WaitGroup
	ws := make([]store.Workspace, 6)
	errs := make([]error, 6)
	for i := range ws {
		wg.Add(1)
		go func() { defer wg.Done(); ws[i], errs[i] = m.Create("p", "same", CreateOptions{}) }()
	}
	wg.Wait()
	won := -1
	for i, err := range errs {
		if err == nil {
			if won >= 0 {
				t.Fatal("two creates of one workspace succeeded")
			}
			won = i
		}
	}
	if won < 0 {
		t.Fatalf("no create succeeded: %v", errs)
	}
	if _, err := os.Stat(filepath.Join(ws[won].Path, ".git")); err != nil {
		t.Fatalf("winner's worktree damaged by a loser's rollback: %v", err)
	}
}

// An archive that failed part-way (one worktree already removed) can be
// run again and finishes.
func TestArchiveResumes(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	a, b := filepath.Join(tmp, "a"), filepath.Join(tmp, "b")
	for _, d := range []string{a, b} {
		os.MkdirAll(d, 0o755)
		gitInit(t, d)
	}
	layout := paths.Layout{Home: filepath.Join(tmp, "home")}
	layout.Ensure()
	st, _ := store.Open(layout.DB())
	defer st.Close()
	m := &Manager{Layout: layout, Store: st}
	m.SyncProjects(&config.Config{Project: map[string]config.Project{"p": {Name: "P", Harness: "claude", Repo: []config.Repo{{Name: "a", Path: a}, {Name: "b", Path: b}}}}})
	w, err := m.Create("p", "x", CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// As if an earlier archive removed a's worktree and branch, then failed.
	if out, err := exec.Command("git", "-C", a, "worktree", "remove", "--force", w.Repos[0].Path).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	exec.Command("git", "-C", a, "branch", "-D", "sulky/x").Run()
	if err := m.Archive(w, ArchiveOptions{DeleteBranch: true}); err != nil {
		t.Fatalf("archive after a partial one: %v", err)
	}
	if got, _ := st.Workspace(w.ID); got.State != store.WSArchived {
		t.Fatalf("state %s", got.State)
	}
}

// A repo removed from config.toml is no longer part of new workspaces or of
// main, while workspaces that still have a worktree of it can be archived.
func TestRepoRemovedFromConfig(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	a, b := filepath.Join(tmp, "a"), filepath.Join(tmp, "b")
	for _, d := range []string{a, b} {
		os.MkdirAll(d, 0o755)
		gitInit(t, d)
	}
	layout := paths.Layout{Home: filepath.Join(tmp, "home")}
	layout.Ensure()
	st, _ := store.Open(layout.DB())
	defer st.Close()
	m := &Manager{Layout: layout, Store: st}
	both := []config.Repo{{Name: "a", Path: a}, {Name: "b", Path: b}}
	m.SyncProjects(&config.Config{Project: map[string]config.Project{"p": {Name: "P", Harness: "claude", Repo: both}}})
	x, err := m.Create("p", "x", CreateOptions{})
	if err != nil || len(x.Repos) != 2 {
		t.Fatalf("x: %+v %v", x.Repos, err)
	}
	if err := m.SyncProjects(&config.Config{Project: map[string]config.Project{"p": {Name: "P", Harness: "claude", Repo: both[:1]}}}); err != nil {
		t.Fatal(err)
	}
	if repos, _ := st.Repos("p"); len(repos) != 1 || repos[0].Name != "a" {
		t.Fatalf("repos after removal: %+v", repos)
	}
	if main, _ := st.WorkspaceByName("p", MainName); len(main.Repos) != 1 || main.Path != a {
		t.Fatalf("main after removal: %s %+v", main.Path, main.Repos)
	}
	y, err := m.Create("p", "y", CreateOptions{})
	if err != nil || len(y.Repos) != 1 {
		t.Fatalf("y: %+v %v", y.Repos, err)
	}
	if err := m.Archive(x, ArchiveOptions{DeleteBranch: true}); err != nil {
		t.Fatalf("archive of a workspace with a removed repo: %v", err)
	}
}

// Concurrent creates of different workspaces in one repo all succeed: git
// worktree changes are serialised per repo (git's .git/worktrees naming is
// not safe for concurrent adds).
func TestConcurrentCreatesInOneRepo(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	site := filepath.Join(tmp, "site")
	os.MkdirAll(site, 0o755)
	gitInit(t, site)
	layout := paths.Layout{Home: filepath.Join(tmp, "home")}
	layout.Ensure()
	st, _ := store.Open(layout.DB())
	defer st.Close()
	m := &Manager{Layout: layout, Store: st}
	m.SyncProjects(&config.Config{Project: map[string]config.Project{"p": {Name: "P", Harness: "claude", Repo: []config.Repo{{Name: "site", Path: site}}}}})
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func() { defer wg.Done(); _, errs[i] = m.Create("p", fmt.Sprintf("w%d", i), CreateOptions{}) }()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("create w%d: %v", i, err)
		}
	}
}

// TestSyncProjectsParallel: SyncProjects reads every repo's git facts with
// bounded parallelism and still writes the projects in order. Five projects of
// two git repos each — more repos than syncParallel, so the reads run in
// several rounds: every fact lands with its own repo, and a project whose repo
// folder is gone reports its error while the others still sync.
func TestSyncProjectsParallel(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	layout := paths.Layout{Home: filepath.Join(tmp, "home")}
	layout.Ensure()
	st, err := store.Open(layout.DB())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := &Manager{Layout: layout, Store: st}

	cfg := &config.Config{Project: map[string]config.Project{}}
	wantPath := map[string]string{}
	for i := range 5 {
		id := fmt.Sprintf("p%d", i)
		var repos []config.Repo
		for j := range 2 {
			dir := filepath.Join(tmp, fmt.Sprintf("repo%d_%d", i, j))
			os.MkdirAll(dir, 0o755)
			gitInit(t, dir)
			repos = append(repos, config.Repo{Name: fmt.Sprintf("r%d", j), Path: dir})
			wantPath[fmt.Sprintf("%s/r%d", id, j)] = dir
		}
		cfg.Project[id] = config.Project{Name: strings.ToUpper(id), Harness: "claude", Repo: repos}
	}
	if err := m.SyncProjects(cfg); err != nil {
		t.Fatal(err)
	}
	for id, p := range cfg.Project {
		got, err := st.Repos(id)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != len(p.Repo) {
			t.Fatalf("%s: %d repos, want %d", id, len(got), len(p.Repo))
		}
		byID := map[string]store.Repo{}
		for _, g := range got {
			byID[g.ID] = g
		}
		for _, r := range p.Repo {
			g := byID[id+"/"+r.Name]
			if g.Path != wantPath[g.ID] || !g.IsGit || g.DefaultBranch != "trunk" {
				t.Fatalf("%s repo %s: %+v, want path %s", id, r.Name, g, wantPath[g.ID])
			}
		}
		if _, err := m.Resolve(id); err != nil {
			t.Fatalf("%s main workspace: %v", id, err)
		}
	}

	// A project whose repo folder is gone reports its error; the others
	// still sync.
	bad := &config.Config{Project: map[string]config.Project{
		"good": {Name: "Good", Harness: "claude", Repo: []config.Repo{{Name: "r", Path: filepath.Join(tmp, "repo0_0")}}},
		"bad":  {Name: "Bad", Harness: "claude", Repo: []config.Repo{{Name: "r", Path: filepath.Join(tmp, "missing")}}},
	}}
	err = m.SyncProjects(bad)
	if err == nil || !strings.Contains(err.Error(), "project bad") {
		t.Fatalf("want the bad project's error, got %v", err)
	}
	if _, err := m.Resolve("good"); err != nil {
		t.Fatalf("good did not sync: %v", err)
	}
}

// BenchmarkSyncProjects measures SyncProjects over many projects and repos,
// the way a daemon start and every config write run it. The per-repo git
// reads (three git processes per git repo without a default branch) are the
// bulk; they run side by side (syncParallel) while the store writes stay in
// project order.
func BenchmarkSyncProjects(b *testing.B) {
	for _, n := range []int{8, 30} {
		b.Run(fmt.Sprintf("%d_projects_2_repos", n), func(b *testing.B) {
			tmp := b.TempDir()
			layout := paths.Layout{Home: filepath.Join(tmp, "home")}
			layout.Ensure()
			st, err := store.Open(layout.DB())
			if err != nil {
				b.Fatal(err)
			}
			defer st.Close()
			m := &Manager{Layout: layout, Store: st}
			cfg := &config.Config{Project: map[string]config.Project{}}
			for i := range n {
				id := fmt.Sprintf("p%d", i)
				var repos []config.Repo
				for j := range 2 {
					dir := filepath.Join(tmp, fmt.Sprintf("r%d_%d", i, j))
					os.MkdirAll(dir, 0o755)
					gitInit(b, dir)
					repos = append(repos, config.Repo{Name: fmt.Sprintf("r%d", j), Path: dir})
				}
				cfg.Project[id] = config.Project{Name: id, Harness: "claude", Repo: repos}
			}
			b.ResetTimer()
			for range b.N {
				if err := m.SyncProjects(cfg); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// A `git worktree add` that fails after git made the branch and the
// worktree (a post-checkout hook that exits 1) must leave neither behind:
// the name can be used again, and the new branch counts as sulky's own.
func TestCreateRollsBackFailedWorktreeAdd(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	site := filepath.Join(tmp, "site")
	os.MkdirAll(site, 0o755)
	gitInit(t, site)
	hook := filepath.Join(site, ".git", "hooks", "post-checkout")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	layout := paths.Layout{Home: filepath.Join(tmp, "home")}
	layout.Ensure()
	st, _ := store.Open(layout.DB())
	defer st.Close()
	m := &Manager{Layout: layout, Store: st}
	m.SyncProjects(&config.Config{Project: map[string]config.Project{"p": {Name: "P", Harness: "claude", Repo: []config.Repo{{Name: "site", Path: site}}}}})

	if _, err := m.Create("p", "feat", CreateOptions{}); err == nil {
		t.Fatal("a failing post-checkout hook did not fail the create")
	}
	if out, _ := exec.Command("git", "-C", site, "branch", "--list", "sulky/feat").Output(); strings.TrimSpace(string(out)) != "" {
		t.Fatalf("the new branch stayed: %q", out)
	}
	if out, _ := exec.Command("git", "-C", site, "worktree", "list", "--porcelain").Output(); strings.Count(string(out), "worktree ") != 1 {
		t.Fatalf("the half-made worktree stayed registered:\n%s", out)
	}

	os.Remove(hook)
	w, err := m.Create("p", "feat", CreateOptions{})
	if err != nil {
		t.Fatalf("the name is not free after the rollback: %v", err)
	}
	if len(w.Repos) != 1 || !w.Repos[0].CreatedBranch {
		t.Fatalf("the branch of the second create is not sulky's own: %+v", w.Repos)
	}
}
