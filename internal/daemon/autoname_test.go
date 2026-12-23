package daemon_test

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/store"
)

// A workspace created with nothing typed (board 501) takes a word for its
// folder and branch and starts no agent; the first prompt that starts the
// agent renames the branch once, before the agent runs, unless the branch
// left the machine; the folder keeps the word.
func TestWorkspaceCreateNothingTyped(t *testing.T) {
	e := newEnv(t)
	site := filepath.Join(t.TempDir(), "site")
	gitRepo(t, site)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "site"
path = %q
`, fakeBin, site))
	e.startDaemon()

	// The dry run names the word the create takes.
	var pre store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", DryRun: true}, &pre)
	if pre.Name != "linden" || len(pre.Repos) != 1 || pre.Repos[0].Branch != "sulky/linden" {
		t.Fatalf("dry run: want linden on sulky/linden, have %s %+v", pre.Name, pre.Repos)
	}

	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web"}, &w)
	if w.Name != "linden" || !w.BranchAuto || w.StartPending {
		t.Fatalf("nothing typed: want linden, branch_auto, no held start; have %+v", w)
	}
	var runs api.WorkspaceSessionsResult
	e.must(api.MWorkspaceSessions, api.WorkspaceSessionsParams{Workspace: "web/linden"}, &runs)
	if len(runs.Sessions) != 0 {
		t.Fatalf("no agent starts before the first prompt: %+v", runs.Sessions)
	}

	// The first prompt renames the branch; the folder stays linden.
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/linden", Prompt: "Round shipping per order too"}, nil)
	got := e.workspace("web/linden")
	if got.BranchAuto || got.Repos[0].Branch != "sulky/round-shipping-per-order" || filepath.Base(filepath.Dir(got.Repos[0].Path)) != "linden" {
		t.Fatalf("after the first prompt: want sulky/round-shipping-per-order in folder linden, have %+v", got)
	}
	if out := gitIn(t, got.Repos[0].Path, "branch", "--show-current"); out != "sulky/round-shipping-per-order\n" {
		t.Fatalf("the worktree is on %q", out)
	}
	if exec.Command("git", "-C", site, "rev-parse", "--verify", "--quiet", "refs/heads/sulky/linden").Run() == nil {
		t.Fatal("sulky/linden is left behind")
	}
	e.waitState("web/linden", "awaiting_input")

	// The next one takes the next word; a branch with an upstream is not
	// renamed, and the chance is gone once an agent started.
	w = store.Workspace{}
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web"}, &w)
	if w.Name != "rowan" {
		t.Fatalf("second: want rowan, have %s", w.Name)
	}
	gitIn(t, w.Repos[0].Path, "config", "branch.sulky/rowan.remote", "origin")
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/rowan", Prompt: "Fix the coupon endpoint"}, nil)
	if got := e.workspace("web/rowan"); got.BranchAuto || got.Repos[0].Branch != "sulky/rowan" {
		t.Fatalf("pushed: the branch keeps its word: %+v", got)
	}
	e.waitState("web/rowan", "awaiting_input")

	// A start without a prompt ends the chance too.
	w = store.Workspace{}
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web"}, &w)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/" + w.Name}, nil)
	if got := e.workspace("web/" + w.Name); got.BranchAuto || got.Repos[0].Branch != "sulky/"+w.Name {
		t.Fatalf("started without a prompt: %+v", got)
	}

	// A name the person typed is never renamed.
	var typed store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &typed)
	if typed.BranchAuto || e.workspace("web/feat").BranchAuto {
		t.Fatalf("a typed name is the person's: %+v", typed)
	}
}
