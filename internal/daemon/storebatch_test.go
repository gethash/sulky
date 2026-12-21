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
	"github.com/gethash/sulky/internal/eventlog"
	"github.com/gethash/sulky/internal/store"
)

// batchEnv runs a daemon with one project "b" on the fake agent.
func batchEnv(t *testing.T, extraEnv ...string) *env {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "b")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.b]
harness = "fake"
[[project.b.repo]]
name = "b"
path = %q
`, fakeBin, repo))
	e.extraEnv = append(e.extraEnv, extraEnv...)
	e.startDaemon()
	return e
}

// logSeqs is the seq of every envelope in ref's events.jsonl.
func (e *env) logSeqs(ref string) []int64 {
	e.t.Helper()
	var seqs []int64
	if err := eventlog.Read(e.layout.Events(e.session(ref).ID), 0, func(env eventlog.Envelope) error {
		seqs = append(seqs, env.Seq)
		return nil
	}); err != nil {
		e.t.Fatal(err)
	}
	return seqs
}

// rowSeqs is the seq of every index row the store has of ref's session.
func (e *env) rowSeqs(ref string) []int64 {
	e.t.Helper()
	var evs api.SessionEventsResult
	e.must(api.MSessionEvents, api.SessionEventsParams{Target: api.Target{Workspace: ref}, Limit: 100000}, &evs)
	seqs := make([]int64, len(evs.Events))
	for i, ev := range evs.Events {
		seqs[i] = ev.Seq
	}
	return seqs
}

// indexed reports whether the store has a row for every envelope of ref's
// log, and the session's last_event_seq names the log's last one.
func (e *env) indexed(ref string) bool {
	e.t.Helper()
	logs := e.logSeqs(ref)
	return len(logs) > 0 && slices.Equal(e.rowSeqs(ref), logs) && e.session(ref).LastEventSeq == logs[len(logs)-1]
}

// waitEvents waits until ref's log has an envelope whose frame holds text.
func (e *env) waitEvents(ref, text string) {
	e.t.Helper()
	e.eventually(10*time.Second, ref+": log without "+text, func() bool {
		found := false
		_ = eventlog.Read(e.layout.Events(e.session(ref).ID), 0, func(env eventlog.Envelope) error {
			found = found || strings.Contains(string(env.Frame), text)
			return nil
		})
		return found
	})
}

// An approval is in the store, and the session's row says it waits for
// the person, by the time anyone hears of it: the inbox, the notifier and
// approval.decide read the store when the event arrives, so batching the
// store's writes must not delay what the person waits on.
func TestApprovalStoredBeforeAnnounced(t *testing.T) {
	e := batchEnv(t)
	var s store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "b"}, &s)
	e.waitState("b", attention.AwaitingInput)
	c, err := api.Dial(e.layout.APISocket())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Call(context.Background(), api.MSubscribe, api.SubscribeParams{Topics: []string{"session:" + s.ID}}, nil); err != nil {
		t.Fatal(err)
	}
	for round := range 3 {
		e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "b"}, Text: "PERMIT"}, nil)
		var opened store.Approval
		timeout := time.After(10 * time.Second)
		for opened.ID == "" {
			select {
			case ev := <-c.Events:
				if ev.Type == bus.ApprovalOpened {
					if err := decode(ev.Data, &opened); err != nil {
						t.Fatal(err)
					}
				}
			case <-timeout:
				t.Fatalf("round %d: no approval.opened", round)
			}
		}
		// at once, without waiting: the rows were written before the event
		var open []store.Approval
		e.must(api.MApprovalList, api.ApprovalListParams{Session: s.ID}, &open)
		if !slices.ContainsFunc(open, func(a store.Approval) bool { return a.ID == opened.ID }) {
			t.Fatalf("round %d: approval %s announced but not listed: %+v", round, opened.ID, open)
		}
		if got := e.session("b"); got.State != attention.NeedsApproval || got.LastEventSeq < opened.RequestSeq {
			t.Fatalf("round %d: session row behind the approval at seq %d: state %s, last_event_seq %d", round, opened.RequestSeq, got.State, got.LastEventSeq)
		}
		e.must(api.MApprovalDecide, api.ApprovalDecideParams{ID: opened.ID, Decision: "allow_once"}, nil)
		e.waitSummary("b", "permission: allow-once")
	}
}

// A burst of streamed output reaches the store without any later event to
// carry it: the turn stays running after it, and still every envelope gets
// its row and last_event_seq the burst's last seq within moments.
func TestStoreRowsAfterBurst(t *testing.T) {
	e := batchEnv(t)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "b"}, nil)
	e.waitState("b", attention.AwaitingInput)
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "b"}, Text: "BURST:300"}, nil)
	e.waitEvents("b", "burst 300")
	e.eventually(5*time.Second, "rows of the burst", func() bool { return e.indexed("b") })
	if st := e.session("b").State; st != attention.Running {
		t.Fatalf("state %s after the burst, want running (the turn hangs)", st)
	}
	e.must(api.MSessionCancel, api.Target{Workspace: "b"}, nil)
	e.waitState("b", attention.AwaitingInput)
	e.eventually(5*time.Second, "rows after the cancel", func() bool { return e.indexed("b") })
}

// A restart replays every log, and the store already has most of its
// rows: the fold sees everything again, the rows the store has stay as
// they are and those it missed (a crash before a batch was written) are
// added, and the session goes on.
func TestRestartWithIndexedLog(t *testing.T) {
	e := batchEnv(t)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "b"}, nil)
	e.waitState("b", attention.AwaitingInput)
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "b"}, Text: "LONG:40"}, nil)
	e.waitSummary("b", "long 40")
	e.eventually(5*time.Second, "rows before the restart", func() bool { return e.indexed("b") })

	// a restart while idle: everything is indexed
	e.killDaemon()
	e.startDaemon()
	if s := e.session("b"); s.State != attention.AwaitingInput || s.EndedAt != 0 {
		t.Fatalf("after a restart: %s ended %d (%s)", s.State, s.EndedAt, s.LastError)
	}
	if !e.indexed("b") {
		t.Fatalf("rows after a restart: %d rows, log %d", len(e.rowSeqs("b")), len(e.logSeqs("b")))
	}

	// a crash right after a burst: rows the daemon had not written yet
	// come from the replay
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "b"}, Text: "BURST:500"}, nil)
	e.waitEvents("b", "burst 500")
	e.killDaemon()
	e.startDaemon()
	if s := e.session("b"); s.State != attention.Running || s.EndedAt != 0 {
		t.Fatalf("after a crash mid-turn: %s ended %d (%s)", s.State, s.EndedAt, s.LastError)
	}
	if !e.indexed("b") {
		t.Fatalf("rows after a crash: %d rows, log %d", len(e.rowSeqs("b")), len(e.logSeqs("b")))
	}
	e.must(api.MSessionCancel, api.Target{Workspace: "b"}, nil)
	e.waitState("b", attention.AwaitingInput)
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "b"}, Text: "after the restarts"}, nil)
	e.waitSummary("b", "echo: after the restarts")
	e.eventually(5*time.Second, "rows after the restarts", func() bool { return e.indexed("b") })
}

// A replay that takes longer than the shim may stay silent, but moves on,
// is waited for: the session stays live instead of being finalised as
// "shim not running".
func TestSlowReplayKeepsSession(t *testing.T) {
	const idle, pace = 300 * time.Millisecond, 15 * time.Millisecond
	e := batchEnv(t)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "b"}, nil)
	e.waitState("b", attention.AwaitingInput)
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "b"}, Text: "LONG:40"}, nil)
	e.waitSummary("b", "long 40")
	n := len(e.logSeqs("b"))
	if time.Duration(n)*pace < 3*idle {
		t.Fatalf("a log of %d envelopes replays in less than %s", n, 3*idle)
	}
	e.killDaemon()
	e.extraEnv = append(e.extraEnv, "SULKY_TEST_REPLAY_IDLE="+idle.String(), "SULKY_TEST_REPLAY_PACE="+pace.String())
	start := time.Now()
	e.startDaemon() // returns once the session is reattached
	if took := time.Since(start); took < time.Duration(n)*pace {
		t.Fatalf("recovered in %s, the replay alone takes %s", took, time.Duration(n)*pace)
	}
	if s := e.session("b"); s.State != attention.AwaitingInput || s.EndedAt != 0 {
		t.Fatalf("after a slow replay: %s ended %d (%s)", s.State, s.EndedAt, s.LastError)
	}
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "b"}, Text: "still here"}, nil)
	e.waitSummary("b", "echo: still here")
}
