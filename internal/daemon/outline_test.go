package daemon_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
)

// TestOutline: session.outline lists one entry per turn of the session's
// whole log, numbered as session.context_history numbers the finished
// ones, with the agent's headings (a code fence's "#" is none); the
// running turn has no end yet and ends cancelled (failed) after a cancel.
func TestOutline(t *testing.T) {
	e := turnsEnv(t)
	web := api.Target{Workspace: "web"}
	outline := func() api.SessionOutlineResult {
		var res api.SessionOutlineResult
		e.must(api.MSessionOutline, api.SessionOutlineParams{Target: web}, &res)
		return res
	}
	heads := func(o api.OutlineTurn) string {
		var parts []string
		for _, h := range o.Headings {
			parts = append(parts, fmt.Sprintf("h%d#%d %s", h.Level, h.Index, h.Text))
		}
		return strings.Join(parts, "; ")
	}
	const want = "h1#0 Alpha; h2#1 Beta; h3#2 Gamma"

	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "HEADINGS first"}, nil)
	e.waitState("web", attention.AwaitingInput)
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: web, Text: "HEADINGS second\nwith a second line"}, nil)
	var got api.SessionOutlineResult
	e.eventually(10*time.Second, "two finished turns in the outline", func() bool {
		got = outline()
		return len(got.Turns) == 2 && got.Turns[1].EndSeq != 0
	})
	if got.Session.ID == "" {
		t.Fatalf("no session in the result: %+v", got)
	}
	for i, o := range got.Turns {
		if o.Number != i+1 || o.PromptSeq == 0 || o.EndSeq <= o.PromptSeq || o.SelfStarted || o.Failed || o.Waiting || o.From != nil ||
			o.StartedAt == 0 || o.EndedAt < o.StartedAt || o.MoreHeadings != 0 || heads(o) != want {
			t.Fatalf("turn %d: %+v (%s)", i+1, o, heads(o))
		}
		if len(o.Headings) != 3 || o.Headings[0].Seq <= o.PromptSeq || o.Headings[0].Seq >= o.EndSeq {
			t.Fatalf("turn %d: headings outside the turn: %+v", i+1, o)
		}
	}
	if got.Turns[0].Prompt != "HEADINGS first" || got.Turns[1].Prompt != "HEADINGS second" {
		t.Fatalf("prompts: %q, %q", got.Turns[0].Prompt, got.Turns[1].Prompt)
	}

	// the numbers and ends are the store's turns
	var h api.SessionContextHistoryResult
	e.eventually(10*time.Second, "both turns in the history", func() bool {
		e.must(api.MSessionContextHistory, web, &h)
		return len(h.Turns) == 2
	})
	for i, tn := range h.Turns {
		if got.Turns[i].EndSeq != tn.Seq || got.Turns[i].StartedAt != tn.StartedAt || got.Turns[i].Files != tn.Files {
			t.Fatalf("turn %d disagrees with session.context_history: %+v vs %+v", i+1, got.Turns[i], tn)
		}
	}

	// a running turn: no end yet, its prompt in
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: web, Text: "HANG"}, nil)
	e.eventually(10*time.Second, "the running turn in the outline", func() bool {
		got = outline()
		return len(got.Turns) == 3
	})
	run := got.Turns[2]
	if run.Number != 3 || run.EndSeq != 0 || run.EndedAt != 0 || run.StartedAt == 0 || run.Prompt != "HANG" || run.Failed || run.Waiting || run.SelfStarted {
		t.Fatalf("running turn: %+v", run)
	}
	if got.Turns[1].EndSeq == 0 || got.Turns[0].Number != 1 {
		t.Fatalf("finished turns changed: %+v", got.Turns)
	}

	e.must(api.MSessionCancel, web, nil)
	e.eventually(10*time.Second, "the cancelled turn ended", func() bool {
		got = outline()
		return len(got.Turns) == 3 && got.Turns[2].EndSeq != 0
	})
	if end := got.Turns[2]; !end.Failed || end.Waiting || end.EndedAt == 0 {
		t.Fatalf("cancelled turn: %+v", end)
	}
}
