package daemon_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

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

// sameWhile compares the transcript with a fresh fold, also a short page
// and pages back, until done holds.
func (e *env) sameWhile(ref string, done func() bool) {
	e.t.Helper()
	e.eventually(15*time.Second, ref+": condition while reading the transcript", func() bool {
		tr := e.sameAsFold(ref, 0, 0)
		e.sameAsFold(ref, 0, 7)
		if n := len(tr.Entries); n > 2 {
			e.sameAsFold(ref, tr.Entries[n/2].Seq, 5)
		}
		return done()
	})
}

// TestTranscriptCache: session.transcript reads each log on from where
// it stopped and still answers what a fold of the whole log gives: during
// and after turns, a message that grows between calls, paging back, a
// stop and reclaim (a new process epoch), a crash and its reclaim, who
// decided an approval, and a log replaced by a shorter one.
func TestTranscriptCache(t *testing.T) {
	e := turnsEnv(t)
	target := api.Target{Workspace: "web"}
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "hi"}, nil)
	// Awaiting input alone can be the moment after the handshake, before
	// the first prompt's turn: wait for its answer.
	e.waitSummary("web", "echo: hi")
	e.sameAsFold("web", 0, 0)

	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: target, Text: "LONG:30"}, nil)
	e.sameWhile("web", func() bool { return e.session("web").LastSummary == "long 30" })
	tr := e.sameAsFold("web", 0, 0)
	if len(tr.Entries) < 60 {
		t.Fatalf("entries after LONG:30: %d", len(tr.Entries))
	}
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: target, Text: "SLOW"}, nil)
	e.sameWhile("web", func() bool { return e.session("web").State == attention.AwaitingInput })
	tr = e.sameAsFold("web", 0, 0)
	if last := tr.Entries[len(tr.Entries)-2]; last.Kind != attention.KindMessage || !strings.Contains(last.Text, "chunk 0") || !strings.Contains(last.Text, "chunk 9") {
		t.Fatalf("a message read in parts: %+v", tr.Entries[len(tr.Entries)-3:])
	}
	// paging back to the start
	for before := int64(0); ; {
		page := e.sameAsFold("web", before, 10)
		if !page.More {
			break
		}
		before = page.Entries[0].Seq
	}

	// who decided, on the daemon's copy of the entries
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: target, Text: "PERMIT"}, nil)
	a := e.waitApproval("web")
	e.sameAsFold("web", 0, 0)
	e.must(api.MApprovalDecide, api.ApprovalDecideParams{ID: a.ID, Decision: "allow_once"}, nil)
	e.waitSummary("web", "permission: allow-once")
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
	e.sameAsFold("web", 0, 0)

	// stop and reclaim: the log goes on with a new epoch
	e.must(api.MSessionStop, target, nil)
	e.waitState("web", attention.Stopped)
	e.sameAsFold("web", 0, 0)
	var rc supervisor.ReclaimResult
	e.must(api.MSessionReclaim, target, &rc)
	e.waitState("web", attention.AwaitingInput)
	e.sameAsFold("web", 0, 0)
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: target, Text: "LONG:5"}, nil)
	e.sameWhile("web", func() bool { return e.session("web").LastSummary == "long 5" })

	// a crash and its reclaim
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: target, Text: "CRASH"}, nil)
	e.sameWhile("web", func() bool { return e.session("web").State == attention.Error })
	e.must(api.MSessionReclaim, target, &rc)
	e.waitState("web", attention.AwaitingInput)
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: target, Text: "LONG:3"}, nil)
	e.sameWhile("web", func() bool { return e.session("web").LastSummary == "long 3" })

	// a log cut short in place, then replaced by another, shorter file:
	// folded from the start
	e.must(api.MSessionStop, target, nil)
	e.waitState("web", attention.Stopped)
	e.waitEnded("web")
	full := e.sameAsFold("web", 0, 0)
	path := e.layout.Events(full.Session.ID)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitAfter(string(data), "\n")
	if err := os.Truncate(path, int64(len(strings.Join(lines[:len(lines)/2], "")))); err != nil {
		t.Fatal(err)
	}
	if cut := e.sameAsFold("web", 0, 0); cut.LastSeq >= full.LastSeq {
		t.Fatalf("last seq after the cut: %d of %d", cut.LastSeq, full.LastSeq)
	}
	other := filepath.Join(filepath.Dir(path), "other.jsonl")
	if err := os.WriteFile(other, []byte(strings.Join(lines[:10], "")), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(other, path); err != nil {
		t.Fatal(err)
	}
	if short := e.sameAsFold("web", 0, 0); short.LastSeq != 10 {
		t.Fatalf("last seq of the shorter log: %d", short.LastSeq)
	}
}
