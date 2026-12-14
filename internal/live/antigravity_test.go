//go:build live

package live

import (
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

// TestAntigravitySulkyTool (hand test, Antigravity: a call of sulky's own
// tools; the weekly window per model group): under approvals=ask the call
// asks and runs once allowed; after the turn the daemon has asked
// `agy usage` for the plan's windows.
func TestAntigravitySulkyTool(t *testing.T) {
	e := newLive(t, "antigravity", opts{})
	s := e.start("", "Call the pr_status tool of the MCP server named sulky once, then tell me in one line what it said.")
	a := e.waitApproval(s.ID, func(a store.Approval) bool { return strings.Contains(a.Title+a.Detail, "pr_status") })
	e.decide(a, "allow_once")
	e.answerAll(s.ID)
	var u api.AccountUsageResult
	e.eventually(time.Minute, "Antigravity's weekly window", func() bool {
		_ = e.call(api.MAccountUsage, nil, &u)
		for _, w := range u.Windows {
			if w.Harness == "antigravity" && w.Window == "seven_day" && w.LimitName != "" {
				return true
			}
		}
		return false
	})
}

// TestAntigravityAcceptEditsMCP (hand test, Antigravity: MCP tools under
// accept-edits): whether agy asks before an MCP tool in accept-edits is
// what this records; either way the call must not slip past the inbox
// unseen, so the transcript shows it.
func TestAntigravityAcceptEditsMCP(t *testing.T) {
	e := newLive(t, "antigravity", opts{harness: true})
	s := e.startWith(api.SessionStartParams{Stop: "edits",
		Prompt: "Call the pr_status tool of the MCP server named sulky once, then tell me in one line what it said."})
	asked := e.answerAll(s.ID)
	t.Logf("agy asked %d time(s) under accept-edits: %v", len(asked), asked)
	tr := e.transcript(s.ID, "")
	for _, en := range tr.Entries {
		if en.Sulky != nil || strings.Contains(en.Text, "pr_status") {
			return
		}
	}
	t.Fatal("the MCP call is not in the transcript")
}

// TestAntigravityFork (hand test, Antigravity: a fork, then a fork of the
// fork after its own new turns). agy announces no session cursors
// (agy 1.5.29), so sulky forks whole sessions and says so; a
// fork then keeps every turn. Should agy announce cursors one day, the
// fork after turn 1 must forget turn 2.
func TestAntigravityFork(t *testing.T) {
	e := newLive(t, "antigravity", opts{})
	s := e.start("", "Remember the code word ALPHA. Reply with the single word ok.")
	e.waitTurn(s.ID)
	e.prompt(s.ID, "Remember the code word BETA too. Reply with the single word ok.")
	e.waitTurn(s.ID)
	f, r := e.fork(s.ID, 0)
	t.Logf("fork after turn 1: method %s, note %q", r.Method, r.Note)
	e.prompt(f.ID, "Which code words do you remember? Reply with them only.")
	e.waitTurn(f.ID)
	got := strings.ToUpper(lastSaid(e, f.ID))
	switch r.Method {
	case api.ForkMethodWhole:
		if !strings.Contains(r.Note, "whole") || !strings.Contains(got, "ALPHA") || !strings.Contains(got, "BETA") {
			t.Fatalf("a whole fork: note %q, remembers %q", r.Note, got)
		}
	case api.ForkMethodTurn:
		if !strings.Contains(got, "ALPHA") || strings.Contains(got, "BETA") {
			t.Fatalf("the fork after turn 1 remembers: %q", got)
		}
	default:
		t.Fatalf("fork method %s (%s)", r.Method, r.Note)
	}
	e.prompt(f.ID, "Remember the code word GAMMA too. Reply with the single word ok.")
	e.waitTurn(f.ID)
	ff, _ := e.fork(f.ID, -1)
	e.prompt(ff.ID, "Which code words do you remember? Reply with them only.")
	e.waitTurn(ff.ID)
	if got := strings.ToUpper(lastSaid(e, ff.ID)); !strings.Contains(got, "ALPHA") || !strings.Contains(got, "GAMMA") {
		t.Fatalf("the fork of the fork remembers: %q", got)
	}
}

// fork forks the session after its turn n (0-based; -1 the last) and
// returns the new session with the daemon's answer.
func (e *liveEnv) fork(id string, n int) (store.Session, api.SessionForkResult) {
	e.t.Helper()
	var h api.SessionContextHistoryResult
	e.must(api.MSessionContextHistory, api.Target{Session: id}, &h)
	if len(h.Turns) == 0 {
		e.t.Fatalf("%s has no turns to fork after", id)
	}
	turn := h.Turns[len(h.Turns)-1]
	if n >= 0 {
		turn = h.Turns[n]
	}
	var r api.SessionForkResult
	e.must(api.MSessionFork, api.SessionForkParams{Target: api.Target{Session: id}, AfterTurn: turn.Seq}, &r)
	if r.Session == nil {
		e.t.Fatalf("fork of %s: no session (%s)", id, r.Note)
	}
	e.started = append(e.started, r.Session.ID)
	e.waitTurn(r.Session.ID)
	return *r.Session, r
}

// lastSaid is the agent's last message in the session.
func lastSaid(e *liveEnv, id string) string {
	tr := e.transcript(id, "")
	for i := len(tr.Entries) - 1; i >= 0; i-- {
		if tr.Entries[i].Kind == attention.KindMessage {
			return tr.Entries[i].Text
		}
	}
	return ""
}

// TestAntigravitySubagent (hand test, Antigravity: a subagent run): what
// sulky shows when agy works through a subagent. agy decides itself
// whether it uses one; without one the test is skipped.
func TestAntigravitySubagent(t *testing.T) {
	e := newLive(t, "antigravity", opts{})
	s := e.start("", "Use a subagent (delegate to another agent) to count the files in this folder, then reply with the count only.")
	e.answerAll(s.ID)
	as := e.subagents(s.ID)
	if len(as) == 0 {
		t.Skip("agy used no subagent")
	}
	for _, a := range as {
		if !a.Ended() || a.Task == "" {
			t.Errorf("subagent after the turn: %+v", a)
		}
	}
}

// TestAntigravityProbe (hand test, Antigravity: the probe of its models
// before the first session): an OpenCode planner proposes an Antigravity
// workspace with a model while agy never ran here; the daemon probes agy
// to check it, and harness.list shows the models it offered.
func TestAntigravityProbe(t *testing.T) {
	e := newLive(t, "opencode", opts{})
	e.needHarness("antigravity")
	s := e.start("", `Call the start_workspace tool of the MCP server named sulky exactly once with harness "antigravity", `+
		`model "gemini-4-hydrogen", name "child" and prompt "Reply with the single word ok.". Then end your turn.`)
	var kids api.WorkspaceChildrenResult
	e.eventually(turnTimeout, "the proposal", func() bool {
		var aps []store.Approval
		_ = e.call(api.MApprovalList, api.ApprovalListParams{Session: s.ID}, &aps)
		for _, a := range aps {
			e.decide(a, "allow_once")
		}
		_ = e.call(api.MWorkspaceChildren, api.WorkspaceChildrenParams{Session: s.ID}, &kids)
		return len(kids.Proposals) == 1
	})
	var hs []api.HarnessInfo
	e.must(api.MHarnessList, nil, &hs)
	for _, h := range hs {
		if h.Name == "antigravity" {
			if len(h.Options) == 0 {
				t.Fatal("agy was not probed: harness.list has no options for it")
			}
			t.Logf("agy offered: %+v", h.Options)
		}
	}
	e.must(api.MInboxAcknowledge, api.InboxEntryParams{Entry: "wsproposal:" + kids.Proposals[0].ID}, nil)
}
