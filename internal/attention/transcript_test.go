package attention

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/gethash/sulky/internal/eventlog"
)

// TailBefore pages back from a seq: a search hit older than the loaded tail
// is reached page by page, and More says whether anything is left.
func TestTailBefore(t *testing.T) {
	b := NewTranscript("s")
	for _, seq := range []int64{2, 5, 9, 14, 20} {
		b.Entries = append(b.Entries, Entry{Seq: seq})
	}
	seqs := func(es []Entry) string { return fmt.Sprint(len(es), es[0].Seq, es[len(es)-1].Seq) }
	for _, c := range []struct {
		before int64
		n      int
		want   string
		more   bool
	}{
		{0, 2, "2 14 20", true},
		{0, 0, "5 2 20", false},
		{14, 2, "2 5 9", true},
		{13, 2, "2 5 9", true}, // a seq inside an entry's range starts before the next entry
		{9, 5, "2 2 5", false},
		{100, 10, "5 2 20", false},
	} {
		got, more := b.TailBefore(c.before, c.n)
		if seqs(got) != c.want || more != c.more {
			t.Errorf("before %d, n %d: %s more=%v, want %s more=%v", c.before, c.n, seqs(got), more, c.want, c.more)
		}
	}
	if got, more := b.TailBefore(2, 5); len(got) != 0 || more {
		t.Fatalf("before the first entry: %v %v", got, more)
	}
}

// A tool call's output: the text of its content (the last update's,
// Claude's ```console fence taken off), the agent's rawOutput when no text
// came, Codex' terminal_output (and terminal_output_delta) added up; the description of a tool_call
// still running is no output. Long output keeps its end.
func TestToolOutput(t *testing.T) {
	upd := func(u string) eventlog.Envelope {
		return eventlog.Envelope{Dir: "in", Frame: json.RawMessage(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"a","update":` + u + `}}`)}
	}
	b := NewTranscript("s")
	seq := int64(0)
	add := func(e eventlog.Envelope) {
		seq++
		e.Seq, e.TS = seq, seq
		b.Add(e)
	}
	for _, st := range handshake {
		add(eventlog.Envelope{Dir: st.dir, Frame: json.RawMessage(st.frame)})
	}
	add(eventlog.Envelope{Dir: "out", Frame: json.RawMessage(`{"jsonrpc":"2.0","id":"b-3","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[]}}`)})
	add(upd(`{"sessionUpdate":"tool_call","toolCallId":"c1","title":"ls","kind":"execute","status":"pending","content":[{"type":"content","content":{"type":"text","text":"List files"}}]}`))
	add(upd(`{"sessionUpdate":"tool_call","toolCallId":"o1","title":"bash","kind":"execute","status":"pending"}`))
	add(upd(`{"sessionUpdate":"tool_call","toolCallId":"x1","title":"cargo","kind":"execute","status":"in_progress"}`))
	// codex-acp 2.13.0: the output as terminal_output_delta on the update
	// that completes the call.
	add(upd(`{"sessionUpdate":"tool_call","toolCallId":"d1","name":"exec_command","title":"echo hi","kind":"execute","status":"in_progress","content":[{"type":"terminal","terminalId":"d1"}]}`))
	add(upd(`{"sessionUpdate":"tool_call_update","toolCallId":"d1","status":"completed","_meta":{"terminal_output_delta":{"data":"hi\n","terminal_id":"d1"},"terminal_exit":{"exit_code":0,"signal":null,"terminal_id":"d1"}}}`))
	out := func(id string) Entry {
		t.Helper()
		for _, e := range b.Entries {
			if e.ToolCallID == id && e.Kind == KindToolCall {
				return e
			}
		}
		t.Fatalf("no entry %s", id)
		return Entry{}
	}
	if e := out("c1"); e.Output != "" {
		t.Fatalf("a running call's description as output: %q", e.Output)
	}
	add(upd(`{"sessionUpdate":"tool_call_update","toolCallId":"c1","status":"completed","content":[{"type":"content","content":{"type":"text","text":"` + "```console\\na.txt\\nb.txt\\n```" + `"}}]}`))
	add(upd(`{"sessionUpdate":"tool_call_update","toolCallId":"o1","status":"completed","rawOutput":{"output":"ok\n","metadata":{"exit":0}}}`))
	add(upd(`{"sessionUpdate":"tool_call_update","toolCallId":"x1","_meta":{"terminal_output":{"terminal_id":"x1","data":"Compiling a\n"}}}`))
	add(upd(`{"sessionUpdate":"tool_call_update","toolCallId":"x1","_meta":{"terminal_output":{"terminal_id":"x1","data":"Compiling b\n"}}}`))
	add(upd(`{"sessionUpdate":"tool_call_update","toolCallId":"x1","status":"completed","_meta":{"terminal_exit":{"exit_code":0}}}`))
	if e := out("c1"); e.Output != "a.txt\nb.txt" || e.OutputCut != 0 {
		t.Fatalf("content text: %q", e.Output)
	}
	if e := out("o1"); e.Output != "ok" {
		t.Fatalf("rawOutput: %q", e.Output)
	}
	if e := out("x1"); e.Output != "Compiling a\nCompiling b" {
		t.Fatalf("terminal output: %q", e.Output)
	}
	if e := out("d1"); e.Output != "hi" {
		t.Fatalf("terminal output delta: %q", e.Output)
	}

	var long strings.Builder
	for i := 1; i <= 250; i++ {
		fmt.Fprintf(&long, "line %d\n", i)
	}
	text, cut := capOutput(long.String())
	if cut != 50 || !strings.HasPrefix(text, "line 51\n") || !strings.HasSuffix(text, "line 250") {
		t.Fatalf("200 lines: cut %d, %q…", cut, text[:20])
	}
	wide := strings.Repeat("x", 100) + "\n"
	text, cut = capOutput(strings.Repeat(wide, 190))
	if len(text) > MaxOutputBytes || cut != 190-strings.Count(text, "\n")-1 || !strings.HasPrefix(text, "xxx") {
		t.Fatalf("16 KB: %d bytes, cut %d", len(text), cut)
	}
	text, cut = capOutput(strings.Repeat("é", MaxOutputBytes))
	if len(text) > MaxOutputBytes || !utf8.ValidString(text) || cut != 1 {
		t.Fatalf("one long line: %d bytes, valid %v, cut %d", len(text), utf8.ValidString(text), cut)
	}
	for in, want := range map[string]string{
		"```\nx\n```":           "x",
		"```console\n$ ls\n```": "$ ls",
		"``` a ` b\nx\n```":     "``` a ` b\nx\n```",
		"```\nx\n```\ny\n```":   "```\nx\n```\ny\n```",
		"plain":                 "plain",
		"```\n```":              "",
	} {
		if got := unfence(in); got != want {
			t.Errorf("unfence(%q) = %q, want %q", in, got, want)
		}
	}
}

// A prompt an agent sent through sulky names it (acp.MetaFrom in the
// logged frame); one without the mark, or with a mark that names no
// session, is the person's.
func TestPromptFrom(t *testing.T) {
	from := &EntryFrom{Session: "plan1", Workspace: "p/plan", Title: "Plan it"}
	params, _ := json.Marshal(map[string]any{"sessionId": "acp-1", "prompt": []any{map[string]string{"type": "text", "text": "do it"}}, "_meta": from.Meta()})
	steps := append(append([]step{}, handshake...),
		step{"out", `{"jsonrpc":"2.0","id":"b-3","method":"session/prompt","params":` + string(params) + `}`},
		step{"in", `{"jsonrpc":"2.0","id":"b-3","result":{"stopReason":"end_turn"}}`},
		step{"out", `{"jsonrpc":"2.0","id":"b-4","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[{"type":"text","text":"mine"}]}}`},
		step{"in", `{"jsonrpc":"2.0","id":"b-4","result":{"stopReason":"end_turn"}}`},
		step{"out", `{"jsonrpc":"2.0","id":"b-5","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[{"type":"text","text":"odd"}],"_meta":{"sulky/from":{"workspace":"p/x"}}}}`},
	)
	var prompts []Entry
	for _, e := range transcriptOf(steps).Entries {
		if e.Kind == KindPrompt {
			prompts = append(prompts, e)
		}
	}
	if len(prompts) != 3 || prompts[0].Text != "do it" || prompts[0].From == nil || *prompts[0].From != *from || prompts[1].From != nil || prompts[2].From != nil {
		t.Fatalf("prompts: %+v", prompts)
	}
	b, _ := json.Marshal(prompts[0])
	if !strings.Contains(string(b), `"from":{"session":"plan1","workspace":"p/plan","title":"Plan it"}`) {
		t.Fatalf("json: %s", b)
	}
	if b, _ := json.Marshal(prompts[1]); strings.Contains(string(b), "from") {
		t.Fatalf("the person's prompt: %s", b)
	}
}

// The start_warnings record becomes a system entry marked as warnings;
// another system entry is not marked.
func TestTranscriptStartWarnings(t *testing.T) {
	steps := append(append([]step{}, handshake...),
		step{"sys", `{"event":"start_warnings","warnings":["model gone","AGENTS.md cut"]}`})
	b := NewTranscript("sess1")
	for i, st := range steps {
		b.Add(eventlog.Envelope{Seq: int64(i + 1), Dir: st.dir, Frame: json.RawMessage(st.frame)})
	}
	first, last := b.Entries[0], b.Entries[len(b.Entries)-1]
	if first.Kind != KindSystem || first.Warning {
		t.Fatalf("start entry: %+v", first)
	}
	if last.Kind != KindSystem || !last.Warning || last.Text != "model gone\nAGENTS.md cut" {
		t.Fatalf("warnings entry: %+v", last)
	}
}

// planEntries returns the plan entries of steps' transcript.
func planEntries(steps []step) []Entry {
	var out []Entry
	for _, e := range transcriptOf(steps).Entries {
		if e.Kind == KindPlan {
			out = append(out, e)
		}
	}
	return out
}

// A markdown plan is one plan entry per turn: Claude's request carries it
// (the entry comes before the permission entry, same seq), a changed plan
// of the same turn updates the entry's text, a plan in another turn adds
// one, the same text again and a subagent's plan add none.
func TestTranscriptPlanEntries(t *testing.T) {
	md := func(text string) step {
		return upd(`{"sessionUpdate":"plan_update","plan":{"type":"markdown","planId":"plan-mode","content":"` + text + `"}}`)
	}
	ask := func(id int, text string) step {
		return step{"in", `{"jsonrpc":"2.0","id":` + string(rune('0'+id)) + `,"method":"session/request_permission","params":{"sessionId":"acp-1","toolCall":{"toolCallId":"p1","kind":"switch_mode","title":"Approve Plan","rawInput":{"plan":"` + text + `"}},"options":[{"optionId":"y","name":"Yes","kind":"allow_once"}]}}`}
	}
	base := append(append([]step{}, handshake...), planPrompt("b-3"))

	// Claude: the request carries the plan; approved, the update repeats it
	steps := append(append([]step{}, base...), ask(7, "# One"), step{"out", `{"jsonrpc":"2.0","id":7,"result":{"outcome":{"outcome":"selected","optionId":"y"}}}`}, md("# One"))
	b := transcriptOf(steps)
	var kinds []string
	for _, e := range b.Entries[len(b.Entries)-3:] {
		kinds = append(kinds, e.Kind)
	}
	if got := strings.Join(kinds, " "); got != "plan permission decision" {
		t.Fatalf("Claude entries: %s", got)
	}
	pe, perm := b.Entries[len(b.Entries)-3], b.Entries[len(b.Entries)-2]
	if pe.Text != "# One" || pe.Seq != perm.Seq || pe.Seq != int64(len(base)+1) {
		t.Fatalf("plan entry: %+v, permission %+v", pe, perm)
	}
	if n := len(planEntries(steps)); n != 1 {
		t.Fatalf("%d plan entries after the repeat, want 1", n)
	}

	// Codex: plan_update twice in one turn: one entry, the later text, the first seq
	steps = append(append([]step{}, base...), md("# Draft"), upd(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"hm"}}`), md("# Final"), md("# Final"))
	es := planEntries(steps)
	if len(es) != 1 || es[0].Text != "# Final" || es[0].Seq != int64(len(base)+1) {
		t.Fatalf("two updates of one turn: %+v", es)
	}

	// two turns: two entries; the same text in the second adds none
	steps = append(append([]step{}, base...), md("# One"), planEnd("b-3"), planPrompt("b-4"), md("# One"), md("# Two"), planEnd("b-4"), planPrompt("b-5"), md("# Two"))
	es = planEntries(steps)
	if len(es) != 2 || es[0].Text != "# One" || es[1].Text != "# Two" {
		t.Fatalf("two turns: %+v", es)
	}

	// a subagent's plan is none
	steps = append(append([]step{}, base...),
		upd(`{"sessionUpdate":"plan_update","plan":{"type":"markdown","planId":"x","content":"# sub"},"_meta":{"claudeCode":{"parentToolUseId":"t1"}}}`),
		upd(`{"sessionUpdate":"plan_update","plan":{"type":"items","planId":"plan","entries":[{"content":"a","status":"pending"}]}}`))
	if es := planEntries(steps); len(es) != 0 {
		t.Fatalf("a subagent's plan: %+v", es)
	}

	// a plan over MaxEntryText stays whole (MaxPlanMarkdown caps it)
	big := strings.Repeat("x", MaxEntryText+100)
	if es := planEntries(append(append([]step{}, base...), md(big))); len(es) != 1 || es[0].Text != big {
		t.Fatalf("a long plan: %d entries", len(es))
	}
}

// Antigravity's plan file write is the plan entry; its path alone changing
// adds none.
func TestTranscriptPlanEntryAntigravity(t *testing.T) {
	const file = "/Users/u/.gemini/antigravity-cli/brain/e293cee4/implementation_plan.md"
	write := func(id, content string) step {
		in := `{"Path":"` + file + `","Content":"` + content + `","Overwrite":true}`
		return upd(`{"sessionUpdate":"tool_call_update","toolCallId":"` + id + `","kind":"edit","status":"completed","locations":[{"path":"` + file + `"}],"rawInput":` + in + `,"content":[{"type":"diff","path":"` + file + `","newText":"` + content + `"}]}`)
	}
	steps := append(append([]step{}, handshake...), planPrompt("b-3"), write("w1", "# A"), write("w2", "# B"))
	if es := planEntries(steps); len(es) != 1 || es[0].Text != "# B" {
		t.Fatalf("antigravity: %+v", es)
	}
}

// A page of the transcript never parts a plan entry from the request that
// shares its seq: the next page asks for entries before that seq.
func TestTailBeforeKeepsSeq(t *testing.T) {
	b := NewTranscript("s")
	b.Entries = append(b.Entries, []Entry{{Seq: 1}, {Seq: 5, Kind: KindPlan}, {Seq: 5, Kind: KindPermission}, {Seq: 9}}...)
	if got, more := b.TailBefore(0, 2); len(got) != 3 || got[0].Kind != KindPlan || !more {
		t.Fatalf("TailBefore: %+v %v", got, more)
	}
	if got, _ := b.TailBeforeFunc(0, 2, func(*Entry) bool { return true }); len(got) != 3 {
		t.Fatalf("TailBeforeFunc: %+v", got)
	}
}

// The decision entry of an MCP call carries the call's server.tool like its
// permission entry; another call's decision does not.
func TestTranscriptDecisionMCP(t *testing.T) {
	steps := append(append([]step{}, handshake...), prompt3,
		upd(`{"sessionUpdate":"tool_call","toolCallId":"exec-1","kind":"execute","title":"echo: whoami","status":"in_progress","rawInput":{"server":"echo","tool":"whoami","arguments":{"pr":7}},"_meta":{"is_mcp_tool_call":true}}`),
		step{"in", `{"jsonrpc":"2.0","id":0,"method":"session/request_permission","params":{"sessionId":"acp-1","toolCall":{"toolCallId":"exec-1","kind":"execute","status":"pending"},"_meta":{"is_mcp_tool_approval":true},"options":[{"optionId":"allow_once","name":"Allow","kind":"allow_once"}]}}`},
		step{"out", `{"jsonrpc":"2.0","id":0,"result":{"outcome":{"outcome":"selected","optionId":"allow_once"}}}`},
		step{"in", `{"jsonrpc":"2.0","id":1,"method":"session/request_permission","params":{"sessionId":"acp-1","toolCall":{"toolCallId":"b1","kind":"execute","title":"ls"},"options":[{"optionId":"allow_once","name":"Allow","kind":"allow_once"}]}}`},
		step{"out", `{"jsonrpc":"2.0","id":1,"result":{"outcome":{"outcome":"selected","optionId":"allow_once"}}}`},
	)
	var perm, dec []Entry
	for _, e := range transcriptOf(steps).Entries {
		switch e.Kind {
		case KindPermission:
			perm = append(perm, e)
		case KindDecision:
			dec = append(dec, e)
		}
	}
	if len(perm) != 2 || len(dec) != 2 {
		t.Fatalf("entries: %d permissions, %d decisions", len(perm), len(dec))
	}
	if dec[0].MCP != "echo.whoami" || dec[0].MCP != perm[0].MCP || dec[0].Approval == "" {
		t.Fatalf("MCP decision: %+v (permission %+v)", dec[0], perm[0])
	}
	if dec[1].MCP != "" || perm[1].MCP != "" {
		t.Fatalf("plain decision: %+v", dec[1])
	}
}
