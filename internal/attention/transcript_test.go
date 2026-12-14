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
