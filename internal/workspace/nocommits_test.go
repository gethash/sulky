package workspace

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/paths"
	"github.com/gethash/sulky/internal/store"
)

// emptyRepo is git init without a commit: HEAD names the unborn main.
func emptyRepo(t *testing.T, dir string) {
	t.Helper()
	os.MkdirAll(dir, 0o755)
	if out, err := exec.Command("git", "-C", dir, "init", "-q", "-b", "main").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
}

// emptyEnv is placesEnv with a repo that has no commit yet.
func emptyEnv(t *testing.T) (*Manager, string) {
	t.Helper()
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "app")
	emptyRepo(t, repo)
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

func TestHasCommits(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	empty := filepath.Join(tmp, "empty")
	emptyRepo(t, empty)
	if HasCommits(empty) {
		t.Fatal("a repo without commits has commits")
	}
	full := filepath.Join(tmp, "full")
	os.MkdirAll(full, 0o755)
	gitInit(t, full)
	if !HasCommits(full) {
		t.Fatal("a repo with a commit has none")
	}
	// An orphan branch checked out: HEAD is unborn, but the repo has history.
	run(t, full, "checkout", "-q", "--orphan", "fresh")
	if hasCommit(full, "HEAD") {
		t.Fatal("the orphan HEAD resolves")
	}
	if !HasCommits(full) {
		t.Fatal("an orphan branch in a repo with history counts as empty")
	}
}

func TestBranchPlanNoCommits(t *testing.T) {
	t.Parallel()
	m, repo := emptyEnv(t)
	repos, err := m.Store.Repos("p")
	if err != nil || len(repos) != 1 {
		t.Fatalf("repos: %v %v", repos, err)
	}
	r := repos[0]
	if r.DefaultBranch != "main" {
		t.Fatalf("default branch of the unborn main: %q", r.DefaultBranch)
	}
	for _, base := range []string{"", "main"} {
		_, _, err := branchPlan(r, "sulky/x", base)
		var nc *NoCommitsError
		if !errors.As(err, &nc) {
			t.Fatalf("base %q: %v, want NoCommitsError", base, err)
		}
		if !strings.Contains(err.Error(), "app has no commits yet") {
			t.Fatalf("text: %v", err)
		}
		if m := nc.Message(); m.ID != msg.RepoNoCommits || m.Args["repo"] != "p/app" {
			t.Fatalf("message: %+v", m)
		}
	}
	// With a commit, a base that does not exist keeps its own words.
	run(t, repo, "commit", "-q", "--allow-empty", "-m", "first")
	_, _, err = branchPlan(r, "sulky/x", "nope")
	var nc *NoCommitsError
	if err == nil || errors.As(err, &nc) || !strings.Contains(err.Error(), `no branch or commit "nope"`) {
		t.Fatalf("missing base in a repo with commits: %v", err)
	}
	if base, _, err := branchPlan(r, "sulky/x", ""); err != nil || base != "main" {
		t.Fatalf("after the first commit: %q %v", base, err)
	}
}

// TestCreateNoCommits: a new workspace is refused and leaves nothing
// behind, a direct one works and its diff lists the new files, and after
// the first commit place new works without a sync.
func TestCreateNoCommits(t *testing.T) {
	t.Parallel()
	m, repo := emptyEnv(t)
	for _, opt := range []CreateOptions{{Place: PlaceNew}, {Place: PlaceNew, Base: "main"}} {
		if _, err := m.Preview("p", "x", opt); !errors.As(err, new(*NoCommitsError)) {
			t.Fatalf("preview %+v: %v", opt, err)
		}
		if _, err := m.Create("p", "x", opt); !errors.As(err, new(*NoCommitsError)) {
			t.Fatalf("create %+v: %v", opt, err)
		}
	}
	if _, err := m.Store.WorkspaceByName("p", "x"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("the refused workspace is stored: %v", err)
	}
	if out := run(t, repo, "branch", "--list", "sulky/*"); strings.TrimSpace(out) != "" {
		t.Fatalf("a branch was left: %q", out)
	}
	if _, err := os.Stat(m.Layout.WorkspaceDir("p", "x")); !os.IsNotExist(err) {
		t.Fatalf("the workspace folder was left: %v", err)
	}

	d, err := m.Create("p", "d", CreateOptions{Place: PlaceDirect})
	if err != nil {
		t.Fatalf("direct in an empty repo: %v", err)
	}
	os.WriteFile(filepath.Join(repo, "README.md"), []byte("hello\n"), 0o644)
	diffs := Diff(d, DiffOptions{Uncommitted: true})
	if len(diffs) != 1 || diffs[0].Error != "" || !slices.Contains(diffs[0].Files, "README.md") {
		t.Fatalf("diff of a direct workspace without commits: %+v", diffs)
	}
	run(t, repo, "add", "README.md")
	diffs = Diff(d, DiffOptions{Uncommitted: true})
	if len(diffs) != 1 || diffs[0].Error != "" || !slices.Contains(diffs[0].Files, "README.md") {
		t.Fatalf("diff with a staged file and no commit: %+v", diffs)
	}

	run(t, repo, "commit", "-q", "-m", "first")
	if _, err := m.Create("p", "x", CreateOptions{Place: PlaceNew}); err != nil {
		t.Fatalf("new after the first commit: %v", err)
	}
}
