package daemon_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

// TestSpawnProbesHarness: a planner's model and effort for a harness that
// never ran a session are checked against what a probe of it offers
// (initialize and session/new, no prompt, no session), once per daemon run
// and harness config; a probe that fails leaves them unchecked, as before,
// and the agent's refusal becomes a start warning.
func TestSpawnProbesHarness(t *testing.T) {
	e := newEnv(t)
	tmp := t.TempDir()
	gitRepo(t, filepath.Join(tmp, "web"))
	failFile := filepath.Join(tmp, "not-logged-in")
	if err := os.WriteFile(failFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	config := func(which string) string {
		return fmt.Sprintf(`
[harness.fake]
command = [%[1]q]
auth    = "provider"

[harness.fake2]
command = [%[1]q]
auth    = "provider"
env     = { FAKE_WHICH = %[4]q }

[harness.flaky]
command = [%[1]q]
auth    = "provider"
env     = { FAKE_NEW_FAIL_FILE = %[3]q }

[project.web]
harness = "fake"
[[project.web.repo]]
name = "web"
path = %[2]q
`, fakeBin, filepath.Join(tmp, "web"), failFile, which)
	}
	e.writeConfig(config("2"))
	e.startDaemon()

	answer := func(ref string) string {
		var tr api.SessionTranscriptResult
		e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: ref}, Limit: 20}, &tr)
		for i := len(tr.Entries) - 1; i >= 0; i-- {
			if tr.Entries[i].Kind == "message" {
				return tr.Entries[i].Text
			}
		}
		return ""
	}
	say := func(text, want string) {
		t.Helper()
		before := e.session("web/plan").StateSince
		e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/plan"}, Text: text}, nil)
		got := ""
		for deadline := time.Now().Add(40 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			if s := e.session("web/plan"); s.State == attention.AwaitingInput && s.StateSince != before {
				if got = answer("web/plan"); strings.Contains(got, want) {
					return
				}
			}
		}
		t.Fatalf("want %q in the planner's answer, have %q", want, got)
	}
	options := func(name string) []attention.SessionOption {
		var hs []api.HarnessInfo
		e.must(api.MHarnessList, nil, &hs)
		for _, h := range hs {
			if h.Name == name {
				return h.Options
			}
		}
		t.Fatalf("harness %s not listed", name)
		return nil
	}
	logged := func(what string) int {
		b, _ := os.ReadFile(filepath.Join(e.layout.Home, "daemon-test.log"))
		return strings.Count(string(b), what)
	}
	sessionDirs := func() int {
		des, _ := os.ReadDir(e.layout.SessionsDir())
		return len(des)
	}

	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "plan"}, nil)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/plan", Prompt: "hello"}, nil)
	e.waitSummary("web/plan", "echo: hello")

	// harness.list never starts a probe.
	if o := options("fake2"); len(o) != 0 {
		t.Fatalf("fake2's options before a probe: %+v", o)
	}

	// Before fake2 ran a session: refused from the probe's options.
	say(`MCPCALL:sulky.start_workspace {"harness":"fake2","model":"zzz","prompt":"x"}`, `mcp error: harness fake2 offers no model "zzz" (it offers: a, m1)`)
	say(`MCPCALL:sulky.start_workspace {"harness":"fake2","effort":"turbo","prompt":"x"}`, `mcp error: harness fake2 offers no effort "turbo" (it offers: low, medium, high, max)`)
	say(`MCPCALL:sulky.start_workspace {"harness":"fake2","model":"m1","effort":"low","name":"ok","prompt":"x"}`, "mcp ok: Proposed")
	if n := logged(`msg="harness probed" harness=fake2`); n != 1 {
		t.Fatalf("fake2 probed %d times, want once", n)
	}
	// The probe made no session, no inbox entry but the planner's, and
	// left no scratch directory behind; harness.list shows what it found.
	if n := sessionDirs(); n != 1 {
		t.Fatalf("session directories after the probe: %d, want the planner's only", n)
	}
	for _, x := range e.inboxAll() {
		if x.Workspace != "web/plan" || x.Harness != "fake" {
			t.Fatalf("inbox entry besides the planner's: %+v", x)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(e.layout.RunDir(), "probe-*")); len(left) != 0 {
		t.Fatalf("probe directories left: %v", left)
	}
	o := options("fake2")
	if i := slices.IndexFunc(o, func(o attention.SessionOption) bool { return o.Kind == attention.OptionModel }); i < 0 ||
		len(o[i].Values) != 2 || o[i].Values[0].Value != "a" || o[i].Values[1].Value != "m1" {
		t.Fatalf("fake2's options after the probe: %+v", o)
	}

	// A changed config probes again.
	e.writeConfig(config("3"))
	e.must(api.MConfigReload, nil, nil)
	say(`MCPCALL:sulky.start_workspace {"harness":"fake2","model":"zzz","prompt":"x"}`, `mcp error: harness fake2 offers no model "zzz"`)
	if n := logged(`msg="harness probed" harness=fake2`); n != 2 {
		t.Fatalf("fake2 probed %d times after a config change, want twice", n)
	}

	// A probe that fails: the model is not checked, the failure logged
	// once, and the probe not repeated.
	say(`MCPCALL:sulky.start_workspace {"harness":"flaky","model":"zzz","name":"kid","prompt":"hello child"}`, "mcp ok: Proposed")
	say(`MCPCALL:sulky.start_workspace {"harness":"flaky","model":"yyy","name":"kid2","prompt":"hello child"}`, "mcp ok: Proposed")
	if n := logged(`harness probe failed`); n != 1 {
		t.Fatalf("failed probes logged %d times, want once", n)
	}
	// Started, the agent's refusal is a start warning.
	if err := os.Remove(failFile); err != nil {
		t.Fatal(err)
	}
	var proposal string
	for _, x := range e.inboxAll() {
		if x.Review != nil && x.Review.Kind == api.ReviewWorkspaceProposed && x.Review.Title == "kid" {
			proposal = x.Review.Proposal
		}
	}
	if proposal == "" {
		t.Fatalf("no proposal kid in %+v", e.inboxAll())
	}
	e.must(api.MWorkspaceAcceptProposal, api.WorkspaceAcceptProposalParams{Proposal: proposal}, nil)
	// The shim logs the start warnings after the handshake, so the session
	// can await input a moment before the fold has stored them.
	var kid store.Session
	e.eventually(20*time.Second, `kid's session with the warning model "zzz" not offered`, func() bool {
		return e.call(api.MSessionGet, api.Target{Workspace: "web/kid"}, &kid) == nil && kid.State == attention.AwaitingInput &&
			slices.ContainsFunc(kid.Warnings, func(w string) bool { return strings.Contains(w, `model "zzz" not offered by the agent`) })
	})
}
