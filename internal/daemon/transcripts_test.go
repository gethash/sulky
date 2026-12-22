package daemon_test

import (
	"os"
	"reflect"
	"testing"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/eventlog"
	"github.com/gethash/sulky/internal/supervisor"
)

// sameAsFold asks for ref's transcript and compares it with a fresh fold
// of the session's log up to the seq the answer names: the daemon reads
// the log on from where it was, a fresh fold reads all of it. Who decided
// comes from the daemon's approval rows, not the log; it is compared
// without.
func (e *env) sameAsFold(ref string, before int64, limit int) api.SessionTranscriptResult {
	e.t.Helper()
	var tr api.SessionTranscriptResult
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: ref}, BeforeSeq: before, Limit: limit}, &tr)
	b := attention.NewTranscript(tr.Session.ID)
	err := eventlog.Read(e.layout.Events(tr.Session.ID), 0, func(env eventlog.Envelope) error {
		if env.Seq <= tr.LastSeq { // what the shim appended since is not in the answer
			b.Add(env)
		}
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		e.t.Fatal(err)
	}
	if limit <= 0 {
		limit = 200
	}
	want, more := b.TailBefore(before, limit)
	got := make([]attention.Entry, len(tr.Entries))
	for i, x := range tr.Entries {
		x.DecidedBy, x.Rule = "", ""
		got[i] = x
	}
	if len(want) == 0 && len(got) == 0 {
		want, got = nil, nil // null and [] decode alike here
	}
	if tr.LastSeq != b.LastSeq || tr.More != more || !reflect.DeepEqual(got, want) {
		e.t.Fatalf("transcript of %s (before %d, limit %d) differs from a fresh fold: last %d/%d more %v/%v entries %d/%d\n%+v\n%+v",
			ref, before, limit, tr.LastSeq, b.LastSeq, tr.More, more, len(got), len(want), got, want)
	}
	return tr
}

// TestTranscriptCache: session.transcript still answers what a fold of the
// whole log gives across a real process epoch — a stop and reclaim, a
// crash and its reclaim — and who decided an approval comes from the
// daemon's store, not the log. The cache's own continuation across
// appends, a partial last line, paging back, a replaced or removed log,
// eviction and concurrency are proven in process in
// transcripts_internal_test.go.
func TestTranscriptCache(t *testing.T) {
	e := turnsEnv(t)
	target := api.Target{Workspace: "web"}
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "hi"}, nil)
	e.waitSummary("web", "echo: hi")

	// who decided, on the daemon's copy of the entries (the log does not
	// say; the daemon's approval rows do)
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: target, Text: "PERMIT"}, nil)
	a := e.waitApproval("web")
	e.must(api.MApprovalDecide, api.ApprovalDecideParams{ID: a.ID, Decision: "allow_once"}, nil)
	e.waitSummary("web", "permission: allow-once")
	var tr api.SessionTranscriptResult
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: target}, &tr)
	var decided string
	for _, x := range tr.Entries {
		if x.Kind == attention.KindDecision && x.Approval == a.ID {
			decided = x.DecidedBy
		}
	}
	if decided != "user" {
		t.Fatalf("decision entry: decided by %q in %+v", decided, tr.Entries[len(tr.Entries)-4:])
	}

	// stop and reclaim: the log goes on with a new process epoch, and the
	// cache still answers what a fresh fold gives
	e.must(api.MSessionStop, target, nil)
	e.waitState("web", attention.Stopped)
	e.sameAsFold("web", 0, 0)
	var rc supervisor.ReclaimResult
	e.must(api.MSessionReclaim, target, &rc)
	e.waitState("web", attention.AwaitingInput)
	e.sameAsFold("web", 0, 0)

	// a crash and its reclaim: another new epoch
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: target, Text: "CRASH"}, nil)
	e.waitState("web", attention.Error)
	e.must(api.MSessionReclaim, target, &rc)
	e.waitState("web", attention.AwaitingInput)
	e.sameAsFold("web", 0, 0)
}
