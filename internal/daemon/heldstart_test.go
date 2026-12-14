package daemon_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

// A held start the supervisor refuses (here: a harness the config does
// not know yet) stays held and shows: the workspace waits in the inbox
// with msg start_failed instead of the failure only being logged, and
// workspace.setup starts it again once the cause is gone.
func TestHeldStartFailureShows(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(t.TempDir(), "notes")
	os.MkdirAll(dir, 0o755)
	cfg := fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"
%%s
[project.n]
harness = "fake"
[[project.n.repo]]
name = "notes"
path = %q
`, fakeBin, dir)
	e.writeConfig(fmt.Sprintf(cfg, ""))
	e.startDaemon()
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "n", Prompt: "hello later", Harness: "later"}, &w)
	var entry api.InboxEntry
	e.eventually(10*time.Second, "the refused start in the inbox", func() bool {
		for _, x := range e.inbox() {
			if x.Workspace == w.Ref() {
				entry = x
				return true
			}
		}
		return false
	})
	if entry.State != attention.SetupFailed || entry.LastErrorMessage == nil || entry.LastErrorMessage.ID != "start_failed" ||
		entry.LastErrorMessage.Args["error"] == "" || !strings.Contains(entry.LastError, "did not start") {
		t.Fatalf("inbox entry: %+v %+v", entry, entry.LastErrorMessage)
	}
	if got := e.workspace(w.Ref()); got.State != store.WSError || !got.StartPending {
		t.Fatalf("the start is kept: %+v", got)
	}
	cli := exec.Command(sulkyBin, "inbox")
	cli.Env = bins.Env(e.layout.Home, e.extraEnv...)
	b, _ := cli.CombinedOutput()
	if out := string(b); !strings.Contains(out, "START FAILED") || !strings.Contains(out, "sulky ws setup "+w.Ref()) {
		t.Fatalf("sulky inbox:\n%s", out)
	}

	// The harness exists now: setup (Retry) starts what was held.
	e.writeConfig(fmt.Sprintf(cfg, fmt.Sprintf("[harness.later]\ncommand = [%q]\nauth    = \"provider\"\n", fakeBin)))
	e.must(api.MConfigReload, nil, nil)
	e.must(api.MWorkspaceSetup, api.WorkspaceRef{Workspace: w.Ref()}, nil)
	e.waitSession(w.Ref())
	e.waitSummary(w.Ref(), "echo: hello later")
	if got := e.workspace(w.Ref()); got.State != store.WSReady || got.StartPending {
		t.Fatalf("after the retry: %+v", got)
	}
	for _, x := range e.inbox() {
		if x.Workspace == w.Ref() && x.State == attention.SetupFailed {
			t.Fatalf("still failed: %+v", x)
		}
	}
}

// A start with after_setup on a workspace whose held start was refused:
// the setup is done, so the newest prompt replaces the held one and starts
// at once; refused too, it is the one kept (its error shows).
func TestNewStartReplacesAFailedHold(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(t.TempDir(), "notes")
	os.MkdirAll(dir, 0o755)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.n]
harness = "fake"
[[project.n.repo]]
name = "notes"
path = %q
`, fakeBin, dir))
	e.startDaemon()
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "n", Prompt: "hello later", Harness: "later"}, &w)
	failed := func(what string) store.Workspace {
		var got store.Workspace
		e.eventually(10*time.Second, what, func() bool {
			got = e.workspace(w.Ref())
			return got.State == store.WSError && got.StateMessage != nil && got.StateMessage.ID == "start_failed"
		})
		return got
	}
	failed("the held start refused")

	// Refused again: the newest prompt is kept, its error shows.
	err := e.call(api.MSessionStart, api.SessionStartParams{Workspace: w.Ref(), Harness: "nowhere", Prompt: "newest", AfterSetup: true}, nil)
	if err == nil {
		t.Fatal("a start with an unknown harness went through")
	}
	if got := failed("still refused"); !got.StartPending || !strings.Contains(got.StateDetail, "nowhere") {
		t.Fatalf("the newest start is the one kept: %+v", got)
	}

	// A start that works: now, with its prompt; nothing held, no error.
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: w.Ref(), Prompt: "the newer one", AfterSetup: true}, nil)
	e.waitSession(w.Ref())
	e.waitSummary(w.Ref(), "echo: the newer one")
	if got := e.workspace(w.Ref()); got.State != store.WSReady || got.StartPending {
		t.Fatalf("after the new start: %+v", got)
	}
}

// TestWorkspaceCreateModelEffort: workspace.create's model and effort go
// with the first session's start: echoed by the dry run, held with the
// start while the setup runs, also across a daemon restart, and set when
// it starts. A value the agent does not offer is no refusal, as with
// session.start: the session starts with the agent's own.
func TestWorkspaceCreateModelEffort(t *testing.T) {
	e := newEnv(t)
	site := filepath.Join(t.TempDir(), "site")
	gitRepo(t, site)
	gate := filepath.Join(e.layout.Home, "setup-gate")
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.web]
harness = "fake"
setup   = "while [ ! -e %s ]; do sleep 0.05; done"
[[project.web.repo]]
name = "site"
path = %q
`, fakeBin, gate, site))
	e.startDaemon()

	var pre store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "m", Prompt: "hello", Model: "m1", Effort: "low", DryRun: true}, &pre)
	if pre.ID != "" || pre.Start == nil || *pre.Start != (store.WorkspaceStart{Model: "m1", Effort: "low"}) {
		t.Fatalf("dry run: %+v start %+v", pre, pre.Start)
	}
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "m", Prompt: "hello", Model: "m1", Effort: "low"}, &w)
	if !w.StartPending || w.Start != nil {
		t.Fatalf("held start: %+v", w)
	}
	e.stopDaemon()
	e.startDaemon()
	if got := e.workspace(w.Ref()); !got.StartPending || got.State != store.WSSettingUp {
		t.Fatalf("after a restart: %+v", got)
	}
	os.WriteFile(gate, nil, 0o600)
	e.waitSession(w.Ref())
	e.waitSummary(w.Ref(), "echo: hello")
	if s := e.session(w.Ref()); s.Model != "m1" || s.Effort != "low" {
		t.Fatalf("the held start's options: model %q effort %q", s.Model, s.Effort)
	}

	// Not offered: the agent's own, as session.start would (a warning).
	var d store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "d", Place: api.PlaceDirect, Prompt: "hi", Model: "nope", Effort: "medium"}, &d)
	e.waitSession(d.Ref())
	e.waitSummary(d.Ref(), "echo: hi")
	if s := e.session(d.Ref()); s.Model != "a" || s.Effort != "medium" {
		t.Fatalf("unknown model: model %q effort %q", s.Model, s.Effort)
	}
}
