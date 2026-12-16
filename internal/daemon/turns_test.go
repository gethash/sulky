package daemon_test

import (
	"context"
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

func turnsEnv(t *testing.T) *env {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "site")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "site"
path = %q
`, fakeBin, repo))
	e.startDaemon()
	return e
}

// TestFirstPromptStarting: a session started with a prompt goes from
// starting straight to running. It never waits for input in between,
// where a client would send the next prompt into the first one's turn.
func TestFirstPromptStarting(t *testing.T) {
	e := turnsEnv(t)
	c, err := api.Dial(e.layout.APISocket())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Call(context.Background(), api.MSubscribe, api.SubscribeParams{Topics: []string{"all"}}, nil); err != nil {
		t.Fatal(err)
	}
	var s store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "hi"}, &s)
	if s.State == attention.AwaitingInput {
		t.Fatalf("start returned a session waiting for input: %+v", s)
	}
	var seen []string
	timeout := time.After(10 * time.Second)
	for !slices.Contains(seen, attention.Running) {
		select {
		case ev := <-c.Events:
			if ev.Type != bus.SessionStateChanged || ev.SessionID != s.ID {
				continue
			}
			var snap supervisor.StateSnapshot
			if decode(ev.Data, &snap) != nil {
				t.Fatalf("state event data: %v", ev.Data)
			}
			seen = append(seen, snap.State)
			if snap.State == attention.AwaitingInput && !slices.Contains(seen, attention.Running) {
				t.Fatalf("waiting for input before the first turn: %v", seen)
			}
		case <-timeout:
			t.Fatalf("no running state; seen %v", seen)
		}
	}
	e.waitSummary("web", "echo: hi")
}

// TestPromptAfterTurn: a prompt with after_turn goes out at once when no
// turn runs, and otherwise when the turn ends (also one that waits on an
// approval, and across a daemon restart); newer ones wait behind it, and
// it can be dropped.
func TestPromptAfterTurn(t *testing.T) {
	e := turnsEnv(t)
	target := api.Target{Workspace: "web"}
	prompt := func(text string, after bool) store.Session {
		t.Helper()
		var s store.Session
		e.must(api.MSessionPrompt, api.SessionPromptParams{Target: target, Text: text, AfterTurn: after}, &s)
		return s
	}
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "hi"}, nil)
	// The state reads awaiting_input for a moment before the first prompt
	// goes out: wait for its answer.
	e.waitSummary("web", "echo: hi")

	// no turn runs: at once
	if s := prompt("right away", true); s.PromptQueued != "" || s.PromptQueuedAfterTurn {
		t.Fatalf("held without a turn: %+v", s)
	}
	e.waitSummary("web", "echo: right away")

	// a running turn: held in order, the first sent at its end, the next
	// at the end of the turn after
	prompt("HANG", false)
	e.waitState("web", attention.Running)
	if s := e.session("web"); s.TurnStartedAt == 0 {
		t.Fatalf("no turn start: %+v", s)
	}
	prompt("first in line", true)
	s := prompt("after the turn", true)
	if !s.PromptQueuedAfterTurn || s.PromptQueued != "first in line" || s.PromptQueuedFor != 0 ||
		len(s.PromptsQueued) != 2 || s.PromptsQueued[1].Text != "after the turn" || s.PromptsQueued[1].After != api.QueueAfterTurn {
		t.Fatalf("not held for the turn: %+v", s)
	}
	// Holding kicks the queue at once: a prompt sent during the turn would
	// be on its way within milliseconds.
	time.Sleep(200 * time.Millisecond)
	if got := e.session("web"); got.State != attention.Running || got.PromptQueued == "" {
		t.Fatalf("sent during the turn: %+v", got)
	}
	e.must(api.MSessionCancel, target, nil)
	e.waitSummary("web", "echo: after the turn")
	if got := e.session("web"); got.PromptQueued != "" || got.PromptQueuedAfterTurn {
		t.Fatalf("still held after sending: %+v", got)
	}

	// a turn waiting on an approval
	prompt("PERMIT", false)
	ap := e.waitApproval("web")
	prompt("after the approval", true)
	e.must(api.MApprovalDecide, api.ApprovalDecideParams{ID: ap.ID, Decision: "allow_once"}, nil)
	e.waitSummary("web", "echo: after the approval")

	// dropped
	prompt("HANG", false)
	e.waitState("web", attention.Running)
	prompt("never", true)
	var dropped store.Session
	if e.must(api.MSessionUnqueue, target, &dropped); dropped.PromptQueued != "" {
		t.Fatalf("unqueue: %+v", dropped)
	}
	e.must(api.MSessionCancel, target, nil)
	e.waitState("web", attention.AwaitingInput)

	// a restart keeps it
	prompt("HANG", false)
	e.waitState("web", attention.Running)
	prompt("survives the restart", true)
	e.stopDaemon()
	e.startDaemon()
	e.waitState("web", attention.Running)
	e.must(api.MSessionCancel, target, nil)
	e.waitSummary("web", "echo: survives the restart")
	if got := e.session("web"); got.LastSummary == "echo: never" {
		t.Fatal("the dropped prompt went out")
	}
}

// TestTurnFacts: the running turn's start, its tool calls and the files
// its edits name; the status of each tool call in the transcript; one
// context point per finished turn.
func TestTurnFacts(t *testing.T) {
	e := turnsEnv(t)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "hi"}, nil)
	// Awaiting input alone can be the moment after the handshake, before
	// the first prompt's turn: wait for its answer.
	e.waitSummary("web", "echo: hi")
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "EDIT"}, nil)
	s := e.waitSummary("web", "edited")
	if s.TurnStartedAt != 0 || s.TurnTools != 1 || s.TurnFiles != 2 {
		t.Fatalf("turn facts: started %d tools %d files %d", s.TurnStartedAt, s.TurnTools, s.TurnFiles)
	}
	var tr api.SessionTranscriptResult
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web"}}, &tr)
	var status []string
	for _, x := range tr.Entries {
		if x.Kind == attention.KindToolCall {
			status = append(status, x.ToolStatus)
		}
	}
	if strings.Join(status, ",") != "completed" {
		t.Fatalf("tool status: %v", status)
	}

	var h api.SessionContextHistoryResult
	e.eventually(10*time.Second, "two turns in the history", func() bool {
		e.must(api.MSessionContextHistory, api.Target{Workspace: "web"}, &h)
		return len(h.Turns) == 2
	})
	last := h.Turns[1]
	if last.ContextUsed != 1200 || last.ContextSize != 200000 || last.Cost != 0.25 || last.Files != 2 || last.Tools != 1 ||
		last.StartedAt == 0 || last.TS < last.StartedAt || h.Turns[0].Files != 0 {
		t.Fatalf("history: %+v", h.Turns)
	}

	// a run the agent starts itself after the turn (a background
	// subagent) is a turn of its own, though an index pass starts in it
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "SUBAGENT"}, nil)
	// The fake agent reports context and cost once more after its own
	// run ended: the row is whole only with that report.
	e.eventually(10*time.Second, "the agent's own run in the history, with its late report", func() bool {
		e.must(api.MSessionContextHistory, api.Target{Workspace: "web"}, &h)
		return len(h.Turns) == 4 && h.Turns[3].ContextUsed == 1200
	})
	if own := h.Turns[3]; own.StartedAt == 0 || own.Tools == 0 || own.ContextSize == 0 {
		t.Fatalf("history with the agent's own run: %+v", h.Turns)
	}

	// a rebuild from the log gives the same rows
	e.stopDaemon()
	resetSearch(t, e)
	e.startDaemon()
	var again api.SessionContextHistoryResult
	e.eventually(10*time.Second, "history rebuilt", func() bool {
		e.must(api.MSessionContextHistory, api.Target{Workspace: "web"}, &again)
		return len(again.Turns) == len(h.Turns)
	})
	for i := range h.Turns {
		if again.Turns[i] != h.Turns[i] {
			t.Fatalf("rebuilt history differs at %d:\n%+v\n%+v", i, again.Turns, h.Turns)
		}
	}
	if again.Turns[1] != last {
		t.Fatalf("history after a rebuild: %+v", again.Turns)
	}

	// a tool call that fails keeps that status on its entry
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "FAIL"}, nil)
	if s = e.waitSummary("web", "failed"); s.TurnTools != 1 {
		t.Fatalf("tools in the failed turn: %d", s.TurnTools)
	}
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web"}}, &tr)
	var failed string
	for _, x := range tr.Entries {
		if x.Kind == attention.KindToolCall && x.ToolCallID == "f1" {
			failed = x.ToolStatus
		}
	}
	if failed != "failed" {
		t.Fatalf("status of the failed tool call: %q", failed)
	}
}

// TestInboxHolds: finished turns as review entries, questions not;
// acknowledge until new activity; snooze until a time, another session's
// end or the rate limit's reset, kept across a restart; the digest.
func TestInboxHolds(t *testing.T) {
	e := turnsEnv(t)
	since := time.Now().UnixMilli()
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "b"}, nil)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "hi"}, nil)
	e.waitSummary("web", "echo: hi") // the first turn ended, not just the handshake
	sid := e.session("web").ID
	entry := func() *api.InboxEntry {
		for _, x := range e.inboxAll() {
			if x.ID == "session:"+sid {
				return &x
			}
		}
		return nil
	}
	if x := entry(); x == nil || x.Review == nil || x.Review.Kind != api.ReviewTurnEnded {
		t.Fatalf("a finished turn is no review entry: %+v", x)
	}
	prompt := func(text string) {
		t.Helper()
		e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: text}, nil)
	}
	prompt("ready?")
	e.waitSummary("web", "echo: ready?")
	if x := entry(); x == nil || x.Review != nil {
		t.Fatalf("a question is a review entry: %+v", x)
	}

	// acknowledged: gone until new activity
	e.must(api.MInboxAcknowledge, api.InboxEntryParams{Entry: "session:" + sid}, nil)
	if x := entry(); x != nil {
		t.Fatalf("acknowledged entry listed: %+v", x)
	}
	prompt("more")
	e.waitSummary("web", "echo: more")
	if x := entry(); x == nil {
		t.Fatal("new activity did not bring the entry back")
	}

	// snoozed until a time: listed last, marked, back by itself
	var res api.InboxResult
	e.must(api.MInboxSnooze, api.InboxSnoozeParams{Entry: "session:" + sid, Until: api.UntilTime, At: time.Now().Unix() + 2}, &res)
	if x := entry(); x == nil || x.Snoozed == nil || x.Snoozed.UntilKind != api.UntilTime {
		t.Fatalf("snoozed entry: %+v", x)
	}
	e.eventually(10*time.Second, "back after its time", func() bool { x := entry(); return x != nil && x.Snoozed == nil })

	// until another session is done
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/b", Prompt: "HANG"}, nil)
	e.waitState("web/b", attention.Running)
	other := e.session("web/b").ID
	e.must(api.MInboxSnooze, api.InboxSnoozeParams{Entry: "session:" + sid, Until: api.UntilSession, Session: other}, nil)
	e.stopDaemon() // kept across a restart
	e.startDaemon()
	if x := entry(); x == nil || x.Snoozed == nil || x.Snoozed.UntilRef != other {
		t.Fatalf("snoozed until web/b: %+v", x)
	}
	e.must(api.MSessionCancel, api.Target{Workspace: "web/b"}, nil)
	e.eventually(10*time.Second, "back when web/b is done", func() bool { x := entry(); return x != nil && x.Snoozed == nil })

	// until the rate limit resets
	prompt("RATELIMIT:120")
	e.waitState("web", attention.RateLimited)
	resets := e.session("web").RateLimitResetsAt
	e.must(api.MInboxSnooze, api.InboxSnoozeParams{Entry: "session:" + sid, Until: api.UntilReset}, nil)
	if x := entry(); x == nil || x.Snoozed == nil || x.Snoozed.UntilAt != resets {
		t.Fatalf("snoozed until the reset: %+v", x)
	}

	// refusals
	for _, p := range []api.InboxSnoozeParams{
		{Entry: "session:nope", Until: api.UntilTime, At: time.Now().Unix() + 60},
		{Entry: "session:" + sid, Until: api.UntilTime, At: 1},
		{Entry: "session:" + sid, Until: api.UntilChecks},
		{Entry: "session:" + sid, Until: api.UntilSession, Session: sid},
		{Entry: "session:" + sid, Until: "later"},
	} {
		if err := e.call(api.MInboxSnooze, p, nil); err == nil {
			t.Fatalf("snooze accepted: %+v", p)
		}
	}

	// the digest: turns since the start; nothing waits but the snoozed one
	var dg api.DigestResult
	e.eventually(10*time.Second, "turns in the digest", func() bool {
		e.must(api.MDigest, api.DigestParams{Since: since}, &dg)
		return dg.Turns >= 5
	})
	if len(dg.Workspaces) == 0 || dg.Workspaces[0].Workspace == "" || dg.Merged == nil || dg.Opened == nil {
		t.Fatalf("digest: %+v", dg)
	}
	for _, x := range e.inbox() {
		if x.Snoozed == nil && x.Review == nil && dg.Waiting == 0 {
			t.Fatalf("digest says nothing waits, inbox has %+v", x)
		}
	}
}

// resetSearch empties the derived index of a stopped daemon's store, as a
// migration that rebuilds it does.
func resetSearch(t *testing.T, e *env) {
	t.Helper()
	st, err := store.Open(e.layout.DB())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.ResetSearch(); err != nil {
		t.Fatal(err)
	}
}
