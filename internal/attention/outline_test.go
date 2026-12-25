package attention

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/eventlog"
)

func headingsOf(t OutlineTurn) string {
	var parts []string
	for _, h := range t.Headings {
		parts = append(parts, fmt.Sprintf("%d:h%d#%d %q", h.Seq, h.Level, h.Index, h.Text))
	}
	return strings.Join(parts, "; ")
}

// Outline cuts at the turns' spans, takes the prompt's first line, and
// reads headings only from the agent's own messages, as blocks: a "#" in a
// code fence, a quote or a subagent's message is none.
func TestOutlineHeadings(t *testing.T) {
	entries := []Entry{
		{Seq: 1, Kind: KindSystem, Text: "harness started"},
		{Seq: 2, TS: 10, Kind: KindPrompt, Text: "\n\n  Fix the tax rounding \nand more"},
		{Seq: 3, Kind: KindMessage, Text: "# Alpha\nintro\n\n## Beta *and* `code` [link](http://x)\n\n```\n# not a heading\n```\n\n### Gamma\n\n#### Delta\n\n> # quoted\n\nTitle\n=====\n"},
		{Seq: 4, Kind: KindMessage, Subagent: "sub1", Text: "# From a subagent"},
		{Seq: 5, Kind: KindMessage, Parent: "task1", Text: "# Also a subagent"},
		{Seq: 6, Kind: KindThought, Text: "# thinking"},
		{Seq: 7, Kind: KindToolCall, Text: "# call"},
		{Seq: 8, TS: 90, Kind: KindTurnEnd, Text: "end_turn"},
		{Seq: 9, TS: 100, Kind: KindPrompt, Text: strings.Repeat("ä", 300), From: &EntryFrom{Session: "p", Workspace: "x/plan", Title: "Plan"}},
		{Seq: 10, Kind: KindMessage, Text: "no headings here - just a dash\n-"}, // a lone "-" underlines a setext heading
		{Seq: 11, TS: 150, Kind: KindTurnEnd, Text: "cancelled"},
	}
	turns := []Turn{
		{Seq: 8, TS: 90, StartedAt: 9, StartSeq: 2, Files: 3},
		{Seq: 11, TS: 150, StartedAt: 99, StartSeq: 9},
	}
	got := Outline(entries, turns, nil)
	if len(got) != 2 {
		t.Fatalf("turns: %+v", got)
	}
	a, b := got[0], got[1]
	if a.Number != 1 || a.PromptSeq != 2 || a.EndSeq != 8 || a.StartedAt != 9 || a.EndedAt != 90 || a.Files != 3 || a.Prompt != "Fix the tax rounding" || a.SelfStarted || a.Failed || a.Waiting || a.From != nil {
		t.Fatalf("turn 1: %+v", a)
	}
	// Index counts every level at the top level (4 is #### Delta); the quote's heading is none
	want := `3:h1#0 "Alpha"; 3:h2#1 "Beta and code link"; 3:h3#2 "Gamma"; 3:h1#4 "Title"`
	if headingsOf(a) != want || a.MoreHeadings != 0 {
		t.Fatalf("headings of turn 1:\n got %s\nwant %s", headingsOf(a), want)
	}
	if b.Number != 2 || b.PromptSeq != 9 || b.EndSeq != 11 || b.From == nil || b.From.Workspace != "x/plan" || !b.Failed {
		t.Fatalf("turn 2: %+v", b)
	}
	if r := []rune(b.Prompt); len(r) != OutlinePromptRunes || r[len(r)-1] != '…' {
		t.Fatalf("prompt cut: %d runes %q", len(r), b.Prompt)
	}
	if len(b.Headings) != 1 || b.Headings[0].Level != 2 || b.Headings[0].Text != "no headings here - just a dash" {
		t.Fatalf("setext heading of turn 2: %+v", b.Headings)
	}
}

// At most OutlineMaxHeadings are listed, the rest only counted.
func TestOutlineCap(t *testing.T) {
	var md strings.Builder
	for i := 0; i < 11; i++ {
		fmt.Fprintf(&md, "## Part %d\n\ntext\n\n", i)
	}
	entries := []Entry{{Seq: 1, Kind: KindPrompt, Text: "go"}, {Seq: 2, Kind: KindMessage, Text: md.String()}, {Seq: 3, Kind: KindMessage, Text: "# Last"}, {Seq: 4, Kind: KindTurnEnd}}
	got := Outline(entries, []Turn{{Seq: 4, StartSeq: 1}}, nil)
	h := got[0]
	if len(h.Headings) != OutlineMaxHeadings || h.MoreHeadings != 12-OutlineMaxHeadings || h.Headings[7].Text != "Part 7" || h.Headings[7].Index != 7 {
		t.Fatalf("cap: %d headings, %d more, %+v", len(h.Headings), h.MoreHeadings, h.Headings)
	}
}

// A turn that is still running has no end; a permission nobody answered
// makes it wait, one a decision answers (by name or by order) does not,
// and the harness's own reviewer answers none.
func TestOutlineRunningAndWaiting(t *testing.T) {
	base := []Entry{
		{Seq: 1, Kind: KindPrompt, Text: "one"},
		{Seq: 2, Kind: KindPermission, Text: "old request"}, // belongs to a finished turn
		{Seq: 3, Kind: KindTurnEnd, Text: "end_turn"},
		{Seq: 4, Kind: KindPrompt, Text: "two"},
		{Seq: 5, Kind: KindMessage, Text: "# Working"},
	}
	turns := []Turn{{Seq: 3, StartSeq: 1}}
	open := &Turn{StartSeq: 4, StartedAt: 40, Files: 2}
	cases := []struct {
		name string
		more []Entry
		want bool
	}{
		{"none asked", nil, false},
		{"asked", []Entry{{Seq: 6, Kind: KindPermission}}, true},
		{"named", []Entry{{Seq: 6, Kind: KindPermission}, {Seq: 7, Kind: KindDecision, Approval: "s:6"}}, false},
		{"other named", []Entry{{Seq: 6, Kind: KindPermission}, {Seq: 7, Kind: KindPermission}, {Seq: 8, Kind: KindDecision, Approval: "s:7"}}, true},
		{"unnamed takes the earliest", []Entry{{Seq: 6, Kind: KindPermission}, {Seq: 7, Kind: KindDecision}}, false},
		{"reviewer", []Entry{{Seq: 6, Kind: KindPermission}, {Seq: 7, Kind: KindDecision, DecidedBy: DecidedByReviewer}}, true},
		{"a subagent's request waits too", []Entry{{Seq: 6, Kind: KindPermission, Subagent: "sub", Parent: "t"}}, true},
	}
	for _, c := range cases {
		got := Outline(append(append([]Entry{}, base...), c.more...), turns, open)
		if len(got) != 2 {
			t.Fatalf("%s: %+v", c.name, got)
		}
		r := got[1]
		if r.Number != 2 || r.EndSeq != 0 || r.EndedAt != 0 || r.StartedAt != 40 || r.Files != 2 || r.PromptSeq != 4 || r.Waiting != c.want || len(r.Headings) != 1 {
			t.Fatalf("%s: running turn %+v", c.name, r)
		}
		if got[0].Waiting {
			t.Fatalf("%s: a finished turn does not wait", c.name)
		}
	}
	if got := Outline(base, nil, nil); len(got) != 0 {
		t.Fatalf("no turns: %+v", got)
	}
}

// Numbers come from the builder's turns, whatever entries the turns left:
// a turn that ended in an error answer has no turn_end entry, a run the
// agent started itself has no prompt, and a prompt a restart cut off is no
// turn. The result agrees with TranscriptBuilder.Turns, which the store's
// rows (session.context_history) are made from.
func TestOutlineBuilder(t *testing.T) {
	prompt := func(id, text string) step {
		return step{"out", `{"jsonrpc":"2.0","id":"` + id + `","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[{"type":"text","text":` + fmt.Sprintf("%q", text) + `}]}}`}
	}
	msg := func(text string) step {
		return upd(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":` + fmt.Sprintf("%q", text) + `}}`)
	}
	steps := append(append([]step{}, handshake...),
		prompt("b-3", "first"), msg("# One\nbody"),
		upd(`{"sessionUpdate":"usage_update","used":1,"_meta":{"_claude/origin":{"kind":"human"}}}`), // the agent marks its runs
		step{"in", `{"jsonrpc":"2.0","id":"b-3","result":{"stopReason":"end_turn"}}`},
		// a run of its own: a call, a message, the run's closing mark
		upd(`{"sessionUpdate":"tool_call","toolCallId":"c1","title":"ls","kind":"execute","status":"pending"}`),
		msg("# Own run"),
		upd(`{"sessionUpdate":"usage_update","used":2,"_meta":{"_claude/origin":{"kind":"task-notification"}}}`),
		prompt("b-4", "second"), msg("## Two"),
		step{"in", `{"jsonrpc":"2.0","id":"b-4","error":{"code":-32000,"message":"boom"}}`},
		prompt("b-5", "third, running"), msg("### Three"),
	)
	b := NewTranscript("s")
	for i, st := range steps {
		b.Add(eventlog.Envelope{Seq: int64(i + 1), TS: int64(1000 + i), Dir: st.dir, Frame: json.RawMessage(st.frame)})
	}
	entries, turns, open := b.OutlineInput()
	got := Outline(entries, turns, open)
	if len(b.Turns) != 3 || open == nil || len(got) != 4 {
		t.Fatalf("turns %d, open %v, outline %d: %+v", len(b.Turns), open, len(got), got)
	}
	type row struct {
		n               int
		prompt          string
		self, failed    bool
		running         bool
		headingsSummary string
	}
	var rows []row
	for _, o := range got {
		rows = append(rows, row{o.Number, o.Prompt, o.SelfStarted, o.Failed, o.EndSeq == 0, headingsOf(o)})
	}
	want := []row{
		{1, "first", false, false, false, `7:h1#0 "One"`},
		{2, "", true, false, false, `11:h1#0 "Own run"`},
		{3, "second", false, true, false, `14:h2#0 "Two"`},
		{4, "third, running", false, false, true, `17:h3#0 "Three"`},
	}
	if fmt.Sprint(rows) != fmt.Sprint(want) {
		t.Fatalf("outline:\n got %v\nwant %v", rows, want)
	}
	for i, tn := range b.Turns {
		if got[i].EndSeq != tn.Seq || got[i].StartedAt != tn.StartedAt {
			t.Fatalf("turn %d disagrees with the builder: %+v vs %+v", i+1, got[i], tn)
		}
	}
}
