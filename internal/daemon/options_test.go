package daemon_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/supervisor"
)

// optionsEnv runs a daemon with two projects on the fake agent: "free"
// without approvals = "ask", "guarded" with it (the fake harness enforces
// asking through its mode, like Claude).
func optionsEnv(t *testing.T) *env {
	e := newEnv(t)
	dir := t.TempDir()
	for _, r := range []string{"free", "guarded"} {
		gitRepo(t, filepath.Join(dir, r))
	}
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command   = [%[1]q]
auth      = "provider"
ask_mode  = "default"
ask_modes = ["default", "plan"]

[project.free]
harness = "fake"
effort  = "low"
[[project.free.repo]]
name = "free"
path = %[2]q

[project.guarded]
harness   = "fake"
approvals = "ask"
[[project.guarded.repo]]
name = "guarded"
path = %[3]q
`, fakeBin, filepath.Join(dir, "free"), filepath.Join(dir, "guarded")))
	e.startDaemon()
	return e
}

func current(v api.SessionOptionsResult, kind string) string {
	for _, o := range v.Options {
		if o.Kind == kind {
			return o.Current
		}
	}
	return ""
}

func confirmCode(err error) bool {
	var ae *api.Error
	return errors.As(err, &ae) && ae.Code == api.CodeConfirm
}

// TestSessionOptions: effort at start, what session.options offers,
// switching while running (with the event and side effects), refusals,
// switches by the agent itself, and a reclaim that keeps the options.
func TestSessionOptions(t *testing.T) {
	e := optionsEnv(t)
	c, err := api.Dial(e.layout.APISocket())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := context.Background()
	if err := c.Call(ctx, api.MSubscribe, api.SubscribeParams{Topics: []string{"all"}}, nil); err != nil {
		t.Fatal(err)
	}
	optionsEvent := func(want func(api.SessionOptionsResult) bool) {
		t.Helper()
		timeout := time.After(10 * time.Second)
		for {
			select {
			case ev := <-c.Events:
				if ev.Type != bus.SessionOptionsChanged {
					continue
				}
				var v api.SessionOptionsResult
				if decode(ev.Data, &v) == nil && want(v) {
					return
				}
			case <-timeout:
				t.Fatal("no matching session.options_changed event")
			}
		}
	}

	// effort from the project; mode and model as the agent has them
	var s store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "free"}, &s)
	e.eventually(5*time.Second, "effort recorded", func() bool { return e.session("free").Effort == "low" })
	if x := e.session("free"); x.Mode != "auto" || x.Model != "a" {
		t.Fatalf("session after start: %+v", x)
	}
	var v api.SessionOptionsResult
	e.must(api.MSessionOptions, api.Target{Workspace: "free"}, &v)
	if v.Guarded || v.ApprovalsOff || len(v.Options) != 3 || current(v, "effort") != "low" || current(v, "mode") != "auto" {
		t.Fatalf("options: %+v", v)
	}
	for _, o := range v.Options {
		if o.Kind == "mode" && (len(o.Values) != 5 || o.Values[2].Value != "plan" || o.Values[2].Asks) {
			t.Fatalf("mode values (unguarded: no asks marks): %+v", o.Values)
		}
	}

	// switch while running; effort max also moves the model (side effect)
	var res api.SessionConfigureResult
	e.must(api.MSessionConfigure, api.SessionConfigureParams{Target: api.Target{Workspace: "free"}, Mode: "plan", Effort: "max"}, &res)
	if current(res.Options, "mode") != "plan" || current(res.Options, "effort") != "max" || current(res.Options, "model") != "m1" {
		t.Fatalf("after configure: %+v", res.Options)
	}
	if res.Session.Mode != "plan" || res.Session.Effort != "max" || res.Session.Model != "m1" || res.Session.ModelName != "Fake M1" {
		t.Fatalf("session after configure: %+v", res.Session)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], `Model changed from "a" to "m1" as a side effect`) {
		t.Fatalf("warnings: %v", res.Warnings)
	}
	// A change through session.configure (any client, the CLI too) is not
	// the agent's own.
	optionsEvent(func(v api.SessionOptionsResult) bool {
		if v.ByAgent {
			t.Errorf("a configured change marked as the agent's: %+v", v)
		}
		return current(v, "model") == "m1"
	})

	// refusals change nothing
	for _, p := range []api.SessionConfigureParams{
		{Target: api.Target{Workspace: "free"}, Mode: "warp"},
		{Target: api.Target{Workspace: "free"}, Effort: "low", Options: map[string]string{"turbo": "on"}},
	} {
		if err := e.call(api.MSessionConfigure, p, nil); err == nil {
			t.Fatalf("%+v must fail", p)
		}
	}
	if x := e.session("free"); x.Effort != "max" {
		t.Fatalf("a refused change must change nothing: %+v", x)
	}

	// generic options by id, and the agent switching by itself
	e.must(api.MSessionConfigure, api.SessionConfigureParams{Target: api.Target{Workspace: "free"}, Options: map[string]string{"effort": "medium"}}, &res)
	if current(res.Options, "effort") != "medium" {
		t.Fatalf("option by id: %+v", res.Options)
	}
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "free"}, Text: "SWITCHMODE:acceptEdits"}, nil)
	e.waitSummary("free", "mode acceptEdits")
	optionsEvent(func(v api.SessionOptionsResult) bool { return current(v, "mode") == "acceptEdits" && v.ByAgent })
	if x := e.session("free"); x.Mode != "acceptEdits" {
		t.Fatalf("agent switch not recorded: %+v", x)
	}

	// a reclaim keeps the session's own options
	e.must(api.MSessionStop, api.Target{Workspace: "free"}, nil)
	e.waitEnded("free")
	if err := e.call(api.MSessionConfigure, api.SessionConfigureParams{Target: api.Target{Workspace: "free"}, Mode: "plan"}, nil); err == nil {
		t.Fatal("an ended session must not be configurable")
	}
	e.must(api.MSessionReclaim, api.Target{Workspace: "free"}, nil)
	e.eventually(10*time.Second, "options restored after reclaim", func() bool {
		x := e.session("free")
		return x.EndedAt == 0 && x.Mode == "acceptEdits" && x.Effort == "medium" && x.Model == "m1"
	})
}

// TestApprovalsGuard: in a project with approvals = "ask", leaving an
// asking mode needs a confirmation, through session.configure and through
// Claude's "Approve Plan" (two allow_always options); a reclaim does not
// bring a non-asking mode back.
func TestApprovalsGuard(t *testing.T) {
	e := optionsEnv(t)
	var s store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "guarded"}, &s)
	e.eventually(5*time.Second, "ask mode set", func() bool { return e.session("guarded").Mode == "default" })
	var v api.SessionOptionsResult
	e.must(api.MSessionOptions, api.Target{Workspace: "guarded"}, &v)
	if !v.Guarded || v.ApprovalsOff {
		t.Fatalf("guarded options: %+v", v)
	}
	if e.statusRow("guarded").ApprovalsOff {
		t.Fatal("a session in its ask mode is not approvals off on the board")
	}
	var modeID string
	for _, o := range v.Options {
		if o.Kind != "mode" {
			continue
		}
		modeID = o.ID
		var asks []string
		for _, x := range o.Values {
			if x.Asks {
				asks = append(asks, x.Value)
			}
		}
		if !slices.Equal(asks, []string{"default", "plan"}) {
			t.Fatalf("asking modes: %v", asks)
		}
	}

	// plan asks too; auto needs confirm
	e.must(api.MSessionConfigure, api.SessionConfigureParams{Target: api.Target{Workspace: "guarded"}, Mode: "plan"}, nil)
	if err := e.call(api.MSessionConfigure, api.SessionConfigureParams{Target: api.Target{Workspace: "guarded"}, Mode: "auto"}, nil); !confirmCode(err) {
		t.Fatalf("auto without confirm: %v", err)
	}
	if modeID == "" {
		t.Fatal("no mode option")
	}
	if err := e.call(api.MSessionConfigure, api.SessionConfigureParams{
		Target: api.Target{Workspace: "guarded"}, Options: map[string]string{modeID: "auto"},
	}, nil); !confirmCode(err) {
		t.Fatalf("a non-asking mode needs confirmation through any option path: %v", err)
	}
	if e.session("guarded").Mode != "plan" {
		t.Fatal("a refused switch must not change the mode")
	}

	// "Approve Plan": allow_always would pick auto → confirm; allow once
	// keeps asking; a specific option by id with confirm
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "guarded"}, Text: "PLANEXIT"}, nil)
	a := e.waitApproval("guarded")
	if err := e.call(api.MApprovalDecide, api.ApprovalDecideParams{ID: a.ID, Decision: "allow_always"}, nil); !confirmCode(err) {
		t.Fatalf("allow_always on Approve Plan without confirm: %v", err)
	}
	var decided store.Approval
	e.must(api.MApprovalDecide, api.ApprovalDecideParams{ID: a.ID, Decision: "allow_once"}, &decided)
	if decided.OptionID != "exit-plan-default" {
		t.Fatalf("decided: %+v", decided)
	}
	e.waitSummary("guarded", "plan approved: default")

	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "guarded"}, Text: "PLANEXIT"}, nil)
	a = e.waitApproval("guarded")
	if err := e.call(api.MApprovalDecide, api.ApprovalDecideParams{ID: a.ID, OptionID: "nope", Confirm: true}, nil); err == nil {
		t.Fatal("an unknown option id must fail")
	}
	e.must(api.MApprovalDecide, api.ApprovalDecideParams{ID: a.ID, Decision: "allow_always", OptionID: "exit-plan-bypass", Confirm: true}, &decided)
	if decided.OptionID != "exit-plan-bypass" || decided.Decision != "allow_always" {
		t.Fatalf("decided by id: %+v", decided)
	}
	e.waitSummary("guarded", "plan approved: bypassPermissions")
	e.must(api.MSessionOptions, api.Target{Workspace: "guarded"}, &v)
	if !v.ApprovalsOff || current(v, "mode") != "bypassPermissions" {
		t.Fatalf("approvals off not shown: %+v", v)
	}
	// Every card says so: status carries it per row.
	e.eventually(5*time.Second, "approvals off in status", func() bool { return e.statusRow("guarded").ApprovalsOff })

	// a confirmed switch counts for this run only
	e.must(api.MSessionConfigure, api.SessionConfigureParams{Target: api.Target{Workspace: "guarded"}, Mode: "auto", Confirm: true}, nil)
	e.must(api.MSessionStop, api.Target{Workspace: "guarded"}, nil)
	e.waitEnded("guarded")
	var rec struct {
		Session store.Session `json:"session"`
	}
	e.must(api.MSessionReclaim, api.Target{Workspace: "guarded"}, &rec)
	e.eventually(10*time.Second, "ask mode after reclaim", func() bool {
		x := e.session("guarded")
		return x.EndedAt == 0 && x.Mode == "default"
	})
}

// waitApproval waits for the open approval of ref's session.
func (e *env) waitApproval(ref string) store.Approval {
	e.t.Helper()
	var out store.Approval
	e.eventually(10*time.Second, ref+": no open approval", func() bool {
		s := e.session(ref)
		var aps []store.Approval
		if e.call(api.MApprovalList, api.ApprovalListParams{Session: s.ID}, &aps) != nil || len(aps) == 0 {
			return false
		}
		out = aps[0]
		return true
	})
	return out
}

// decode converts event data (decoded as generic JSON) into v.
func decode(data any, v any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// statusRow is the workspace's row in status.
func (e *env) statusRow(ref string) api.BoardRow {
	e.t.Helper()
	var st api.StatusResult
	e.must(api.MStatus, nil, &st)
	for _, r := range st.Rows {
		// A bare project id names its main workspace, as targets do.
		if r.Workspace.Ref() == ref || (r.Project.ID == ref && r.Workspace.Kind == "main") {
			return r
		}
	}
	e.t.Fatalf("no row %q in status", ref)
	return api.BoardRow{}
}

// TestUnusableModel: like Codex with a model in ~/.codex/config.toml the
// account cannot use (FAKE_CONFIG_MODEL), a session starts on the first
// model the agent lists as usable instead, with a warning, and its model
// menu leaves the unusable one out. A project's model the account cannot
// use is replaced the same way; the first prompt runs. A fork, whose
// answer has no list of usable models (like Codex'), keeps the source's.
func TestUnusableModel(t *testing.T) {
	e := newEnv(t)
	dir := t.TempDir()
	for _, r := range []string{"plain", "pinned"} {
		gitRepo(t, filepath.Join(dir, r))
	}
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%[1]q]
auth    = "provider"
env     = { FAKE_CONFIG_MODEL = "cfg" }

[project.plain]
harness = "fake"
[[project.plain.repo]]
name = "plain"
path = %[2]q

[project.pinned]
harness = "fake"
model   = "cfg"
[[project.pinned.repo]]
name = "pinned"
path = %[3]q
`, fakeBin, filepath.Join(dir, "plain"), filepath.Join(dir, "pinned")))
	e.startDaemon()

	for _, tc := range []struct{ ws, warning string }{
		{"plain", `the agent's default model "cfg" is not available to this account – using m1`},
		{"pinned", `model "cfg" is not available to this account – using m1`},
	} {
		var s store.Session
		e.must(api.MSessionStart, api.SessionStartParams{Workspace: tc.ws, Prompt: "hi"}, &s)
		if !slices.Contains(s.Warnings, tc.warning) {
			t.Fatalf("%s: warnings %q, want %q", tc.ws, s.Warnings, tc.warning)
		}
		e.eventually(10*time.Second, "start warning is folded", func() bool {
			return e.countEvents(tc.ws, "start_warnings") > 0 && slices.Contains(e.session(tc.ws).Warnings, tc.warning)
		})
		e.waitSummary(tc.ws, "echo: hi")
		if x := e.waitState(tc.ws, attention.AwaitingInput); x.Model != "m1" || x.LastError != "" {
			t.Fatalf("%s: session %+v", tc.ws, x)
		}
		var v api.SessionOptionsResult
		e.must(api.MSessionOptions, api.Target{Workspace: tc.ws}, &v)
		for _, o := range v.Options {
			if o.Kind != "model" {
				continue
			}
			var values []string
			for _, x := range o.Values {
				values = append(values, x.Value)
			}
			if o.Current != "m1" || !slices.Equal(values, []string{"a", "m1"}) {
				t.Fatalf("%s: model option %+v", tc.ws, o)
			}
		}
	}

	pinned := e.session("pinned")
	e.killDaemon()
	e.startDaemon()
	e.waitState("pinned", attention.AwaitingInput)
	if got := e.session("pinned").Warnings; !slices.Equal(got, pinned.Warnings) {
		t.Fatalf("start warnings after daemon restart: %q, want %q", got, pinned.Warnings)
	}
	e.must(api.MSessionStop, api.Target{Session: pinned.ID}, nil)
	e.waitEnded("pinned")
	var reclaimed supervisor.ReclaimResult
	e.must(api.MSessionReclaim, api.Target{Session: pinned.ID}, &reclaimed)
	for _, warning := range pinned.Warnings {
		if !slices.Contains(reclaimed.Session.Warnings, warning) {
			t.Fatalf("reclaim lost %q: %+v", warning, reclaimed.Session)
		}
	}

	src := e.session("plain")
	var fork api.SessionForkResult
	e.must(api.MSessionFork, api.SessionForkParams{Target: api.Target{Workspace: "plain"}}, &fork)
	if fork.Method != api.ForkMethodWhole || fork.Session.ForkedFrom != src.ID {
		t.Fatalf("fork: %+v", fork)
	}
	e.waitState("plain", attention.AwaitingInput)
	var v api.SessionOptionsResult
	e.must(api.MSessionOptions, api.Target{Workspace: "plain"}, &v)
	for _, o := range v.Options {
		if o.Kind == "model" && (o.Current != "m1" || len(o.Values) != 2 || o.Values[0].Value != "a") {
			t.Fatalf("fork: model option %+v", o)
		}
	}
}

// TestEffortAfterModel: Codex lists its effort option only once the model
// is one the account can use (FAKE_EFFORT_AFTER_MODEL, on top of an
// unusable default model). The project's effort is applied from the list
// the model change answers with, so the start warns about no missing
// option and the effort is in effect.
func TestEffortAfterModel(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "site")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"
env     = { FAKE_CONFIG_MODEL = "cfg", FAKE_EFFORT_AFTER_MODEL = "1" }

[project.web]
harness = "fake"
effort  = "low"
[[project.web.repo]]
name = "site"
path = %q
`, fakeBin, repo))
	e.startDaemon()
	var s store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "hi"}, &s)
	e.waitSummary("web", "echo: hi")
	e.waitState("web", attention.AwaitingInput)
	for _, w := range s.Warnings {
		if strings.Contains(w, "effort") {
			t.Fatalf("a start warning about the effort: %q", s.Warnings)
		}
	}
	var v api.SessionOptionsResult
	e.must(api.MSessionOptions, api.Target{Workspace: "web"}, &v)
	if current(v, "effort") != "low" || current(v, "model") != "m1" {
		t.Fatalf("options in effect: %+v", v.Options)
	}
	e.eventually(10*time.Second, "effort recorded", func() bool { return e.session("web").Effort == "low" })
}
