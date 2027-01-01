package daemon_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

// TestStops: the ring of stops per harness – one with a mode per stop
// (like Claude) and one whose ask, edits and auto share a mode (like
// OpenCode's build), where sulky's answers make the difference: edits
// allow_once inside the worktree only, auto everything a policy leaves
// open. The stop survives a daemon restart (it is in the log); in a
// guarded project edits and auto need confirm, a project's stop is where
// sessions start, and a reclaim falls back to ask.
func TestStops(t *testing.T) {
	e := newEnv(t)
	dir := t.TempDir()
	for _, r := range []string{"oc", "guarded", "claude"} {
		gitRepo(t, filepath.Join(dir, r))
	}
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command   = [%[1]q]
auth      = "provider"
ask_mode  = "default"
ask_modes = ["default", "plan"]
stops     = { plan = ["plan"], ask = ["default"], edits = ["acceptEdits"], auto = ["auto"] }

[harness.fakeoc]
command = [%[1]q]
auth    = "provider"
stops   = { plan = ["mode=plan"], ask = ["default"], edits = ["default"], auto = ["default"] }

[project.oc]
harness = "fakeoc"
[[project.oc.policy]]
kind    = "execute"
command = "^rm "
action  = "deny"
[[project.oc.repo]]
name = "oc"
path = %[2]q

[project.guarded]
harness   = "fake"
approvals = "ask"
stop      = "plan"
[[project.guarded.repo]]
name = "guarded"
path = %[3]q

[project.claude]
harness = "fake"
stop    = "edits"
[[project.claude.repo]]
name = "claude"
path = %[4]q
`, fakeBin, filepath.Join(dir, "oc"), filepath.Join(dir, "guarded"), filepath.Join(dir, "claude")))
	e.startDaemon()
	options := func(ref string) api.SessionOptionsResult {
		t.Helper()
		var v api.SessionOptionsResult
		e.must(api.MSessionOptions, api.Target{Workspace: ref}, &v)
		return v
	}
	configure := func(ref, stop string, confirm bool) (api.SessionConfigureResult, error) {
		var res api.SessionConfigureResult
		err := e.call(api.MSessionConfigure, api.SessionConfigureParams{Target: api.Target{Workspace: ref}, Stop: stop, Confirm: confirm}, &res)
		return res, err
	}
	prompt := func(ref, text string) {
		t.Helper()
		e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: ref}, Text: text}, nil)
	}
	decidedBy := func(sessionID string) []string {
		var all []store.Approval
		e.must(api.MApprovalList, api.ApprovalListParams{All: true}, &all)
		var out []string
		for _, a := range all {
			if strings.HasPrefix(a.ID, sessionID+":") {
				out = append(out, a.DecidedBy+"/"+a.Decision)
			}
		}
		return out
	}

	// --- one mode for three stops ---
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "oc"}, nil)
	e.waitState("oc", attention.AwaitingInput)
	v := options("oc")
	if len(v.Stops) != 4 || v.Stop != "" || !v.Stops[2].Available || v.Stops[2].Locked || v.Stops[2].Mode != "default" || v.Stops[0].Mode != "mode=plan" {
		t.Fatalf("stops (mode auto is outside the ring): %+v", v)
	}
	res, err := configure("oc", "edits", false)
	if err != nil || res.Options.Stop != "edits" || current(res.Options, "mode") != "default" {
		t.Fatalf("to edits: %v %+v", err, res.Options)
	}
	e.eventually(5*time.Second, "stop recorded", func() bool { return e.session("oc").Stop == "edits" })
	prompt("oc", "PERMIT:edit:notes.md")
	e.waitSummary("oc", "permission: once") // allow_once, never allow_always
	prompt("oc", "PERMIT:edit:../elsewhere.md")
	e.waitState("oc", attention.NeedsApproval)
	var open []store.Approval
	e.must(api.MApprovalList, api.ApprovalListParams{}, &open)
	if len(open) != 1 {
		t.Fatalf("open approvals: %+v", open)
	}
	e.must(api.MApprovalDecide, api.ApprovalDecideParams{ID: open[0].ID, Decision: "reject_once"}, nil)
	e.waitSummary("oc", "permission: reject")
	if got := decidedBy(e.session("oc").ID); len(got) != 2 || got[0] != "stop/allow_once" || got[1] != "user/reject_once" {
		t.Fatalf("decisions: %v", got)
	}
	// Ask: the same edit goes to the person.
	if _, err := configure("oc", "ask", false); err != nil {
		t.Fatal(err)
	}
	prompt("oc", "PERMIT:edit:notes.md")
	e.waitState("oc", attention.NeedsApproval)
	e.must(api.MApprovalList, api.ApprovalListParams{}, &open)
	e.must(api.MApprovalDecide, api.ApprovalDecideParams{ID: open[0].ID, Decision: "allow_once"}, nil)
	e.waitState("oc", attention.AwaitingInput)
	// Auto: a command passes, a deny rule still holds.
	if res, err := configure("oc", "auto", false); err != nil || !res.Options.ApprovalsOff {
		t.Fatalf("to auto: %v %+v", err, res.Options)
	}
	prompt("oc", "PERMIT")
	e.waitSummary("oc", "permission: allow-once")
	// The stop is in the log: a new daemon folds it back.
	e.stopDaemon()
	e.startDaemon()
	e.eventually(10*time.Second, "stop after restart", func() bool {
		// The API serves while sessions are reattached: until then the
		// session is "not running".
		var v api.SessionOptionsResult
		return e.call(api.MSessionOptions, api.Target{Workspace: "oc"}, &v) == nil && v.Stop == "auto"
	})

	// --- guarded: start in the project's stop, edits needs confirm ---
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "guarded"}, nil)
	e.waitState("guarded", attention.AwaitingInput)
	e.eventually(5*time.Second, "started in plan", func() bool { return options("guarded").Stop == "plan" })
	v = options("guarded")
	if !v.Stops[2].Locked || !v.Stops[3].Locked || v.Stops[1].Locked || current(v, "mode") != "plan" {
		t.Fatalf("guarded stops: %+v", v)
	}
	if _, err := configure("guarded", "auto", false); !confirmCode(err) {
		t.Fatalf("auto without confirm: %v", err)
	}
	if err := e.call(api.MSessionConfigure, api.SessionConfigureParams{Target: api.Target{Workspace: "guarded"}, Stop: "ask", Mode: "plan"}, nil); err == nil {
		t.Fatal("stop and mode together")
	}
	if res, err := configure("guarded", "edits", true); err != nil || res.Options.Stop != "edits" || current(res.Options, "mode") != "acceptEdits" || res.Options.Stops[2].Locked {
		t.Fatalf("edits confirmed: %v %+v", err, res.Options)
	}
	e.must(api.MSessionStop, api.Target{Workspace: "guarded"}, nil)
	e.waitEnded("guarded")
	var rr struct {
		Session store.Session `json:"session"`
	}
	e.must(api.MSessionReclaim, api.Target{Workspace: "guarded"}, &rr)
	e.waitState("guarded", attention.AwaitingInput)
	e.eventually(5*time.Second, "back to ask after a reclaim", func() bool {
		v := options("guarded")
		return v.Stop == "ask" && current(v, "mode") == "default"
	})

	// --- a project's stop sets the mode at start, unless the start names
	// a mode or a stop of its own ---
	for _, c := range []struct {
		q          api.SessionStartParams
		stop, mode string
	}{
		{api.SessionStartParams{Workspace: "claude"}, "edits", "acceptEdits"},
		{api.SessionStartParams{Workspace: "claude", Mode: "plan"}, "plan", "plan"},
		{api.SessionStartParams{Workspace: "claude", Mode: "bypassPermissions"}, "", "bypassPermissions"},
		{api.SessionStartParams{Workspace: "claude", Stop: "ask"}, "ask", "default"},
	} {
		e.must(api.MSessionStart, c.q, nil)
		e.waitState("claude", attention.AwaitingInput)
		e.eventually(5*time.Second, fmt.Sprintf("started with %+v", c.q), func() bool {
			s := e.session("claude")
			return s.Stop == c.stop && s.Mode == c.mode
		})
		e.must(api.MSessionStop, api.Target{Workspace: "claude"}, nil)
		e.waitEnded("claude")
	}
}

// TestGuardedStopRefusedFallsBackToAsk: in a guarded project a stop the
// agent cannot take (here one of its options is missing, like Codex's ask
// without collaboration_mode) leaves the ask mode in its place, at start
// and at reclaim, with a warning: not the mode the agent starts in (the
// fake agent's auto, which does not ask).
func TestGuardedStopRefusedFallsBackToAsk(t *testing.T) {
	e := newEnv(t)
	dir := t.TempDir()
	gitRepo(t, filepath.Join(dir, "g"))
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command   = [%[1]q]
auth      = "provider"
ask_mode  = "default"
ask_modes = ["default", "plan"]
stops     = { plan = ["plan"], ask = ["collaboration_mode=ask", "default"], edits = ["acceptEdits"], auto = ["auto"] }

[project.g]
harness   = "fake"
approvals = "ask"
stop      = "ask"
[[project.g.repo]]
name = "g"
path = %[2]q
`, fakeBin, filepath.Join(dir, "g")))
	e.startDaemon()
	warned := func(ws []string) bool {
		for _, w := range ws {
			if strings.Contains(w, `stop "ask" not set`) && strings.Contains(w, `mode "default" instead`) {
				return true
			}
		}
		return false
	}
	// The live options: a new process starts without the last run's.
	mode := func() string {
		var v api.SessionOptionsResult
		if e.call(api.MSessionOptions, api.Target{Workspace: "g"}, &v) != nil {
			return ""
		}
		return current(v, "mode")
	}
	var started store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "g"}, &started)
	if !warned(started.Warnings) {
		t.Fatalf("start warnings: %q", started.Warnings)
	}
	e.waitState("g", attention.AwaitingInput)
	e.eventually(5*time.Second, "started in the ask mode", func() bool { return mode() == "default" })

	e.must(api.MSessionStop, api.Target{Workspace: "g"}, nil)
	e.waitEnded("g")
	var rr struct {
		Session store.Session `json:"session"`
	}
	e.must(api.MSessionReclaim, api.Target{Workspace: "g"}, &rr)
	if !warned(rr.Session.Warnings) {
		t.Fatalf("reclaim warnings: %q", rr.Session.Warnings)
	}
	e.waitState("g", attention.AwaitingInput)
	e.eventually(5*time.Second, "reclaimed in the ask mode", func() bool { return mode() == "default" })
}
