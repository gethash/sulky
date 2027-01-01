package daemon_test

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/harness"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
)

// emptyGitRepo is git init without a commit: HEAD names the unborn main.
func emptyGitRepo(t *testing.T, dir string) {
	t.Helper()
	os.MkdirAll(dir, 0o755)
	if out, err := exec.Command("git", "-C", dir, "init", "-q", "-b", "main").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
}

// wantNoCommits checks that err is the refusal for a repo without
// commits, with its message id.
func wantNoCommits(t *testing.T, what string, err error, repo string) {
	t.Helper()
	var ae *api.Error
	if !errors.As(err, &ae) || ae.Msg == nil || ae.Msg.ID != msg.RepoNoCommits || ae.Msg.Args["repo"] != repo {
		t.Fatalf("%s: want %s for %s, have %#v", what, msg.RepoNoCommits, repo, err)
	}
}

// TestEmptyRepo: in a repo without commits, a new workspace and its dry run
// are refused with repo_no_commits and leave nothing behind, a direct
// workspace starts, project.branches and project.check say so, and after
// the first commit a new workspace works without a reload.
func TestEmptyRepo(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "app")
	emptyGitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.p]
harness = "fake"
[[project.p.repo]]
name = "app"
path = %q
`, fakeBin, repo))
	e.startDaemon()

	wantNoCommits(t, "dry run", e.call(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "p", Name: "x", Place: api.PlaceNew, DryRun: true}, nil), "p/app")
	err := e.call(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "p", Name: "x", Place: api.PlaceNew}, nil)
	wantNoCommits(t, "new", err, "p/app")
	if want := "app has no commits yet – make a first commit, or start a direct workspace"; err.Error() != want {
		t.Fatalf("text: %q, want %q", err, want)
	}
	wantNoCommits(t, "new from main", e.call(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "p", Name: "x", Place: api.PlaceNew, Base: "main"}, nil), "p/app")
	var wss []store.Workspace
	e.must(api.MWorkspaceList, api.WorkspaceListParams{Project: "p"}, &wss)
	for _, w := range wss {
		if w.Name == "x" {
			t.Fatal("a refused create made the workspace")
		}
	}

	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "p", Name: "d", Place: api.PlaceDirect}, &w)
	if w.Kind != store.KindDirect {
		t.Fatalf("direct in an empty repo: %+v", w)
	}

	var br api.ProjectBranchesResult
	e.must(api.MProjectBranches, api.ProjectBranchesParams{Project: "p"}, &br)
	if len(br.Repos) != 1 || !br.Repos[0].NoCommits {
		t.Fatalf("branches of an empty repo: %+v", br)
	}
	var fs []harness.Finding
	e.must(api.MProjectCheck, api.WorkspaceRef{Workspace: "p"}, &fs)
	found := false
	for _, f := range fs {
		if f.Msg != nil && f.Msg.ID == msg.RepoNoCommits {
			found = f.Level == "warn" && f.Repo == "p/app" && f.Msg.Args["repo"] == "p/app"
		}
	}
	if !found {
		t.Fatalf("project.check of an empty repo: %+v", fs)
	}

	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "first")
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "p", Name: "x", Place: api.PlaceNew}, &w)
	if w.Kind != store.KindWorktree {
		t.Fatalf("new after the first commit: %+v", w)
	}
	br = api.ProjectBranchesResult{}
	e.must(api.MProjectBranches, api.ProjectBranchesParams{Project: "p"}, &br)
	if br.Repos[0].NoCommits {
		t.Fatalf("branches after the first commit: %+v", br)
	}
	e.must(api.MProjectCheck, api.WorkspaceRef{Workspace: "p"}, &fs)
	for _, f := range fs {
		if f.Msg != nil && f.Msg.ID == msg.RepoNoCommits {
			t.Fatalf("project.check after the first commit: %+v", fs)
		}
	}
}

// TestAgentWorkspaceNoCommits: an agent's proposal in a repo without
// commits is refused at once, in its tool call, so nothing impossible
// reaches the inbox; one proposed before the repo lost its commits is
// refused when accepted, with repo_no_commits, and stays in the inbox.
func TestAgentWorkspaceNoCommits(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "web")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "web"
path = %q
`, fakeBin, repo))
	e.startDaemon()

	// Direct, so the planner adds no branch that would count as a commit.
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "plan", Place: api.PlaceDirect}, nil)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/plan", Prompt: "hello"}, nil)
	planner := e.waitSummary("web/plan", "echo: hello")
	var r api.WorkspaceSpawnResult
	e.must(api.MWorkspaceSpawn, api.WorkspaceSpawnParams{Session: planner.ID, Name: "early", Prompt: "hello early"}, &r)
	if r.Proposal == "" {
		t.Fatalf("not proposed: %+v", r)
	}
	proposals := func() int {
		n := 0
		for _, x := range e.inboxAll() {
			if x.Review != nil && x.Review.Kind == api.ReviewWorkspaceProposed {
				n++
			}
		}
		return n
	}
	if n := proposals(); n != 1 {
		t.Fatalf("proposals: %d", n)
	}

	// The repo's only branch goes: HEAD names an unborn main again.
	gitIn(t, repo, "update-ref", "-d", "refs/heads/main")

	err := e.call(api.MWorkspaceSpawn, api.WorkspaceSpawnParams{Session: planner.ID, Name: "late", Prompt: "hello late"}, nil)
	wantNoCommits(t, "spawn", err, "web/web")
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/plan"}, Text: `MCPCALL:sulky.start_workspace {"name":"kid","prompt":"hello kid"}`}, nil)
	e.waitSummary("web/plan", "mcp error: web has no commits yet: a new workspace needs a first commit in it")
	if n := proposals(); n != 1 {
		t.Fatalf("a refused spawn reached the inbox: %d proposals", n)
	}

	err = e.call(api.MWorkspaceAcceptProposal, api.WorkspaceAcceptProposalParams{Proposal: r.Proposal}, nil)
	wantNoCommits(t, "accept", err, "web/web")
	if n := proposals(); n != 1 {
		t.Fatal("a refused accept dropped the proposal")
	}

	// With a commit again, the same proposal starts.
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "first")
	var w store.Workspace
	e.must(api.MWorkspaceAcceptProposal, api.WorkspaceAcceptProposalParams{Proposal: r.Proposal}, &w)
	if w.Name != "early" || w.Kind != store.KindWorktree {
		t.Fatalf("accepted after the first commit: %+v", w)
	}
	// The accepted workspace's agent starts after the call returns; wait
	// for it, so the teardown stops its session instead of missing a shim
	// that comes up after it looked.
	e.waitSummary("web/early", "echo: hello early")
}
