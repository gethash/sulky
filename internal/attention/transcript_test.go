package attention

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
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
	add(upd(`{"sessionUpdate":"tool_call","toolCallId":"d1","name":"exec_command","title":"echo hi","kind":"execute","status":"in_progress","content":[{"type":"terminal","terminalId":"d1"}],"rawInput":{"command":"/bin/zsh -lc \"echo hi\"","cwd":"/x"}}`))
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
	if e := out("d1"); e.Command != "echo hi" || e.Cwd != "" || e.ExitCode == nil || *e.ExitCode != 0 || e.StartedTS == 0 || e.EndedTS <= e.StartedTS {
		t.Fatalf("terminal call's command facts: %+v", e)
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
	// unfence takes off fences of three or more backticks or tildes, closed
	// by the same fence, and leaves a text alone whose body holds that fence.
	for in, want := range map[string]string{
		"```\nx\n```":                    "x",
		"```console\n$ ls\n```":          "$ ls",
		"``` a ` b\nx\n```":              "``` a ` b\nx\n```",
		"```\nx\n```\ny\n```":            "```\nx\n```\ny\n```",
		"plain":                          "plain",
		"```\n```":                       "",
		"````console\na\n```\nb\n````":   "a\n```\nb",
		"~~~\nx\n~~~":                    "x",
		"~~~~sh\nx\n~~~\n~~~~":           "x\n~~~",
		"````\nx\n```":                   "````\nx\n```",
		"```\nx\n````":                   "```\nx\n````",
		"````\nx\n````\ny\n````":         "````\nx\n````\ny\n````",
		"````\n````":                     "",
		"``\nx\n``":                      "``\nx\n``",
		"~~~\nx\n```":                    "~~~\nx\n```",
		"```` a ` b\nx\n````":            "```` a ` b\nx\n````",
		"````console\n$ ls\n\n````\n\n":  "$ ls",
		"\n````console\n$ ls\n````\n\n ": "$ ls",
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

// claudeBash is how claude-agent-acp 0.114 to 0.117.1 reports a Bash call:
// pending as "Terminal" with nothing in rawInput, an update naming the
// command with its cd, one with the bare command and its description as
// content, the toolResponse, then the completed update whose output sits
// in a four-backtick fence (it holds ``` itself) and ends in the cwd
// trailer, with a blank line before it.
var claudeBash = []string{
	`{"sessionUpdate":"tool_call","toolCallId":"toolu_1","name":"Bash","rawInput":{},"status":"pending","title":"Terminal","kind":"execute","content":[],"_meta":{"claudeCode":{"toolName":"Bash"}}}`,
	`{"_meta":{"claudeCode":{"toolName":"Bash"}},"toolCallId":"toolu_1","sessionUpdate":"tool_call_update","rawInput":{"command":"cd /repo && git ls-files | head"},"title":"cd /repo && git ls-files | head","kind":"execute"}`,
	`{"_meta":{"claudeCode":{"toolName":"Bash"}},"toolCallId":"toolu_1","sessionUpdate":"tool_call_update","rawInput":{"command":"git ls-files | head","description":"List tracked files"},"title":"git ls-files | head","kind":"execute","content":[{"type":"content","content":{"type":"text","text":"List tracked files"}}]}`,
	`{"_meta":{"claudeCode":{"toolResponse":{"stdout":"a.md\n` + "```" + `\nb.md","stderr":"","interrupted":false},"toolName":"Bash"}},"toolCallId":"toolu_1","sessionUpdate":"tool_call_update"}`,
	`{"_meta":{"claudeCode":{"toolName":"Bash"}},"toolCallId":"toolu_1","sessionUpdate":"tool_call_update","status":"completed","rawOutput":"a.md\n` + "```" + `\nb.md\nShell cwd was reset to /repo","content":[{"type":"content","content":{"type":"text","text":"` + "````console\\na.md\\n```\\nb.md\\n\\nShell cwd was reset to /repo\\n````" + `"}}]}`,
}

// turnOf folds the handshake, a prompt and the updates, and returns
// the fold's result of each step too.
func turnOf(t *testing.T, updates ...string) (*TranscriptBuilder, []Result) {
	t.Helper()
	steps := append(append([]step{}, handshake...),
		step{"out", `{"jsonrpc":"2.0","id":"b-3","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[{"type":"text","text":"go"}]}}`})
	for _, u := range updates {
		steps = append(steps, upd(u))
	}
	b := NewTranscript("s")
	for i, st := range steps {
		b.Add(eventlog.Envelope{Seq: int64(i + 1), TS: int64(100 + i), Dir: st.dir, Frame: json.RawMessage(st.frame)})
	}
	_, rs := run(t, steps) // the same fold, for its results
	return b, rs
}

func entryOf(t *testing.T, b *TranscriptBuilder, kind, id string) Entry {
	t.Helper()
	for _, e := range b.Entries {
		if e.Kind == kind && e.ToolCallID == id {
			return e
		}
	}
	t.Fatalf("no %s entry %s in %+v", kind, id, b.Entries)
	return Entry{}
}

// A call takes its text from the latest title an update gives it, and the
// session's summary follows while the call is the latest step: Claude's
// Bash reads as its command, not "Terminal". Its output is the command's,
// not the description, without fence and cwd trailer.
func TestToolTitleFromUpdates(t *testing.T) {
	for n, want := range []string{"Terminal", "cd /repo && git ls-files | head", "git ls-files | head", "git ls-files | head", "git ls-files | head"} {
		b, _ := turnOf(t, claudeBash[:n+1]...)
		e := entryOf(t, b, KindToolCall, "toolu_1")
		if e.Text != want {
			t.Errorf("after %d frames: text %q, want %q", n+1, e.Text, want)
		}
		if b.state.Summary != "⚙ "+want {
			t.Errorf("after %d frames: summary %q", n+1, b.state.Summary)
		}
		if n == 2 && e.Output != "" {
			t.Errorf("the description as output: %q", e.Output)
		}
	}
	b, _ := turnOf(t, claudeBash...)
	if e := entryOf(t, b, KindToolCall, "toolu_1"); e.Output != "a.md\n```\nb.md" || e.ToolStatus != "completed" || e.ToolKind != "execute" {
		t.Fatalf("output %q, status %q", e.Output, e.ToolStatus)
	}
	// The command without its cd (outside the session's /x: absolute), from
	// the update that named it (turnOf logs frame i at 100+i) to the
	// completed one; Claude names no exit status on success.
	if e := entryOf(t, b, KindToolCall, "toolu_1"); e.Command != "git ls-files | head" || e.Cwd != "/repo" || e.ExitCode != nil || e.StartedTS != 107 || e.EndedTS != 110 {
		t.Fatalf("command facts %+v", e)
	}
	if out, cut, ok := b.CallOutput("toolu_1"); out != "a.md\n```\nb.md" || cut != 0 || !ok {
		t.Fatalf("CallOutput: %q %d %v", out, cut, ok)
	}
	if _, _, ok := b.CallOutput("nope"); ok {
		t.Fatal("CallOutput of an unknown call")
	}

	// Something else said since: a late title leaves the summary alone.
	b, _ = turnOf(t, claudeBash[0], `{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Looking"}}`, claudeBash[1])
	if b.state.Summary != "Looking" {
		t.Fatalf("summary after a message: %q", b.state.Summary)
	}
	if e := entryOf(t, b, KindToolCall, "toolu_1"); e.Text != "cd /repo && git ls-files | head" {
		t.Fatalf("text after a message: %q", e.Text)
	}

	// A subagent's entry keeps its task, whatever title its updates carry.
	b, _ = turnOf(t,
		`{"sessionUpdate":"tool_call","toolCallId":"toolu_2","title":"Task","kind":"think","status":"pending","rawInput":{},"_meta":{"claudeCode":{"toolName":"Agent"}}}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"toolu_2","title":"Agent","rawInput":{"description":"Survey files","prompt":"list"},"_meta":{"claudeCode":{"toolName":"Agent"}}}`,
		`{"sessionUpdate":"tool_call","toolCallId":"toolu_3","title":"Terminal","kind":"execute","status":"pending","rawInput":{},"_meta":{"claudeCode":{"toolName":"Bash","parentToolUseId":"toolu_2"}}}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"toolu_3","title":"ls","_meta":{"claudeCode":{"toolName":"Bash","parentToolUseId":"toolu_2"}}}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"toolu_3","status":"completed","rawOutput":"notes.md\nShell cwd was reset to /repo","_meta":{"claudeCode":{"toolName":"Bash","parentToolUseId":"toolu_2"}}}`)
	if e := entryOf(t, b, KindSubagent, "toolu_2"); e.Text != "Survey files" {
		t.Fatalf("subagent text %q", e.Text)
	}
	// The subagent's own call: titled and its output found the same way.
	if e := entryOf(t, b, KindToolCall, "toolu_3"); e.Text != "ls" || e.Parent != "toolu_2" {
		t.Fatalf("subagent's call %+v", e)
	}
	if out, _, ok := b.CallOutput("toolu_3"); out != "notes.md" || !ok {
		t.Fatalf("subagent's call output %q %v", out, ok)
	}
}

// A failed call says which: its failed entry, and the update's summary
// (the live event, the TUI's live entry), name the call by its latest
// title, also when the failing update carries none.
func TestToolFailedNamesCall(t *testing.T) {
	failed := `{"_meta":{"claudeCode":{"toolName":"Bash"}},"toolCallId":"toolu_1","sessionUpdate":"tool_call_update","status":"failed","rawOutput":"exit code 1","content":[{"type":"content","content":{"type":"text","text":"` + "```console\\nfatal: not a git repository\\n```" + `"}}]}`
	b, rs := turnOf(t, append(slices.Clone(claudeBash[:3]), failed)...)
	if e := entryOf(t, b, EntryToolFailed, "toolu_1"); e.Text != "failed git ls-files | head" || e.ToolKind != "execute" {
		t.Fatalf("failed entry %q", e.Text)
	}
	if s := rs[len(rs)-1].Index.Summary; s != "failed git ls-files | head" {
		t.Fatalf("summary %q", s)
	}
	if e := entryOf(t, b, KindToolCall, "toolu_1"); e.Output != "fatal: not a git repository" || e.ToolStatus != "failed" {
		t.Fatalf("call %q %q", e.Output, e.ToolStatus)
	}
	// A failing update with its own title: that title.
	b, _ = turnOf(t, `{"sessionUpdate":"tool_call","toolCallId":"c1","title":"false","kind":"execute","status":"pending"}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"c1","title":"false --now","status":"failed"}`)
	if e := entryOf(t, b, EntryToolFailed, "c1"); e.Text != "failed false --now" {
		t.Fatalf("failed entry with a title %q", e.Text)
	}
}

// codex-acp 2.13.0 opens a thought with a chunk of blank lines and goes on
// with the same messageId: the entry starts at the first real text, keeps
// the breaks inside and none at its end.
func TestThoughtTrimmed(t *testing.T) {
	th := func(id, text string) string {
		b, _ := json.Marshal(text)
		return `{"sessionUpdate":"agent_thought_chunk","messageId":"` + id + `","content":{"type":"text","text":` + string(b) + `}}`
	}
	b, _ := turnOf(t, th("m1", "\n\n"), th("m1", "**Starting check**"), th("m1", "\n\n"), th("m1", "Reading the files.\n"))
	var got []string
	for _, e := range b.Entries {
		if e.Kind == KindThought {
			got = append(got, e.Text)
		}
	}
	if len(got) != 1 || got[0] != "**Starting check**\n\nReading the files." {
		t.Fatalf("thoughts %q", got)
	}
	// Only blank lines so far: no entry yet.
	b, _ = turnOf(t, th("m2", " \n\n"))
	for _, e := range b.Entries {
		if e.Kind == KindThought {
			t.Fatalf("a thought of blank lines: %q", e.Text)
		}
	}
	// A message in between: the next thought is an entry of its own, its
	// leading breaks gone; an indented first line keeps its indent.
	b, _ = turnOf(t, th("m1", "one"), `{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"said"}}`, th("m3", "\n\n  two"))
	got = nil
	for _, e := range b.Entries {
		if e.Kind == KindThought {
			got = append(got, e.Text)
		}
	}
	if len(got) != 2 || got[0] != "one" || got[1] != "  two" {
		t.Fatalf("thoughts %q", got)
	}
}

// The trailer Claude's Bash adds after a command that left its cwd is no
// output, in content and in rawOutput.
func TestToolOutputCwdTrailer(t *testing.T) {
	frame := func(u string) json.RawMessage {
		return json.RawMessage(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"a","update":` + u + `}}`)
	}
	for _, c := range []struct{ update, want string }{
		{claudeBash[4], "a.md\n```\nb.md"},
		{`{"sessionUpdate":"tool_call_update","toolCallId":"t","status":"completed","rawOutput":"1\nShell cwd was reset to /repo"}`, "1"},
		{`{"sessionUpdate":"tool_call_update","toolCallId":"t","status":"completed","rawOutput":"Shell cwd was reset to /repo\n"}`, ""},
		{`{"sessionUpdate":"tool_call_update","toolCallId":"t","status":"completed","rawOutput":"Shell cwd was reset to /repo\nmore"}`, "Shell cwd was reset to /repo\nmore"},
		{`{"sessionUpdate":"tool_call_update","toolCallId":"t","status":"completed","rawOutput":"echo Shell cwd was reset to x"}`, "echo Shell cwd was reset to x"},
	} {
		got, appendTo, ok := ToolOutput(frame(c.update))
		if got != c.want || appendTo || !ok {
			t.Errorf("%s: %q %v %v, want %q", c.update, got, appendTo, ok, c.want)
		}
	}
}

// Codex's reviewer on a shell command names the command, not "a tool
// call", from the review's first frame.
func TestGuardianCommand(t *testing.T) {
	b, rs := turnOf(t,
		`{"sessionUpdate":"tool_call","toolCallId":"guardian_assessment:9","kind":"think","title":"Guardian Review","status":"in_progress","rawInput":{"action":{"type":"command","source":"unifiedExec","command":"/bin/zsh -lc \"docker compose up -d\""},"targetItemId":"call_1"}}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"guardian_assessment:9","status":"completed","content":[{"type":"content","content":{"type":"text","text":"Status: Approved\nRisk: medium"}}],"rawOutput":{"decisionSource":"agent"}}`)
	r := rs[len(rs)-1]
	if r.Index.Kind != KindDecision || r.Index.Summary != "allow_once: run docker compose up -d" || r.ReviewerRisk != "medium" {
		t.Fatalf("decision %+v", r.Index)
	}
	if e := b.Entries[len(b.Entries)-1]; e.Kind != KindDecision || e.Text != "allow_once: run docker compose up -d" || e.DecidedBy != DecidedByReviewer {
		t.Fatalf("entry %+v", e)
	}
}

// at is a frame with the time the shim logged it.
type at struct {
	ts    int64
	dir   string // "in" (the agent's), "out" (sulky's)
	frame string
}

// inAt is a tool call update of the agent at ts.
func inAt(ts int64, update string) at { return at{ts, "in", upd(update).frame} }

// commandCallOf folds the handshake (session cwd /x), a prompt and the
// frames, and returns the tool_call entry of id.
func commandCallOf(t *testing.T, id string, frames ...at) Entry {
	t.Helper()
	b := NewTranscript("s")
	seq := int64(0)
	add := func(ts int64, dir, frame string) {
		seq++
		b.Add(eventlog.Envelope{Seq: seq, TS: ts, Dir: dir, Frame: json.RawMessage(frame)})
	}
	for _, st := range handshake {
		add(1, st.dir, st.frame)
	}
	add(2, "out", `{"jsonrpc":"2.0","id":"b-3","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[{"type":"text","text":"go"}]}}`)
	for _, f := range frames {
		add(f.ts, f.dir, f.frame)
	}
	return entryOf(t, b, KindToolCall, id)
}

func ptr(n int) *int { return &n }

// What an execute call says about its command, per harness, as the real
// frames shape it (docs/spikes): the command apart from its title, the
// folder when it is not the workspace's, the exit status where the harness
// has one, and when the call ran: from after the approval it waited for
// until its completed or failed frame.
func TestCommandFacts(t *testing.T) {
	const claudeMeta = `"_meta":{"claudeCode":{"toolName":"Bash"}}`
	claudeOpen := inAt(1000, `{"sessionUpdate":"tool_call","toolCallId":"c1","name":"Bash","rawInput":{},"status":"pending","title":"Terminal","kind":"execute","content":[],`+claudeMeta+`}`)
	claudeCmd := func(ts int64, command string) at {
		b, _ := json.Marshal(command)
		return inAt(ts, `{"sessionUpdate":"tool_call_update","toolCallId":"c1","rawInput":{"command":`+string(b)+`},"title":`+string(b)+`,"kind":"execute",`+claudeMeta+`}`)
	}
	claudeDone := func(ts int64, status, output string) at {
		b, _ := json.Marshal(output)
		return inAt(ts, `{"sessionUpdate":"tool_call_update","toolCallId":"c1","status":"`+status+`","rawOutput":`+string(b)+`,`+claudeMeta+`}`)
	}
	ask := func(ts int64, id int, call, command string) at {
		return at{ts, "in", `{"jsonrpc":"2.0","id":` + fmt.Sprint(id) + `,"method":"session/request_permission","params":{"sessionId":"acp-1","toolCall":{"toolCallId":"` + call + `","kind":"execute","title":"x","rawInput":{"command":"` + command + `"}},"options":[{"optionId":"allow-once","name":"Yes","kind":"allow_once"},{"optionId":"reject","name":"No","kind":"reject_once"}]}}`}
	}
	answer := func(ts int64, id int) at {
		return at{ts, "out", `{"jsonrpc":"2.0","id":` + fmt.Sprint(id) + `,"result":{"outcome":{"outcome":"selected","optionId":"allow-once"}}}`}
	}
	codexOpen := func(ts int64, command, cwd string) at {
		return inAt(ts, `{"sessionUpdate":"tool_call","toolCallId":"c1","name":"exec_command","title":"x","kind":"execute","status":"in_progress","content":[{"type":"terminal","terminalId":"c1"}],"rawInput":{"command":`+command+`,"cwd":"`+cwd+`"},"_meta":{"terminal_info":{"cwd":"`+cwd+`","terminal_id":"c1"}}}`)
	}
	codexDone := func(ts int64, status string, code int) at {
		return inAt(ts, `{"sessionUpdate":"tool_call_update","toolCallId":"c1","status":"`+status+`","_meta":{"terminal_output_delta":{"data":"out\n","terminal_id":"c1"},"terminal_exit":{"exit_code":`+fmt.Sprint(code)+`,"signal":null,"terminal_id":"c1"}}}`)
	}
	opencodeOpen := []at{
		inAt(1000, `{"sessionUpdate":"tool_call","toolCallId":"c1","name":"shell","title":"shell","kind":"execute","status":"pending","locations":[{"path":"/x"}],"rawInput":{"cwd":"/x"}}`),
		inAt(1001, `{"sessionUpdate":"tool_call_update","toolCallId":"c1","status":"in_progress","title":"go test ./...","rawInput":{"command":"go test ./...","cwd":"/x"}}`),
	}
	agyOpen := func(ts int64) at {
		return inAt(ts, `{"sessionUpdate":"tool_call","toolCallId":"c1","name":"run_command","title":"ls -la","kind":"execute","status":"in_progress","rawInput":{"CommandLine":"ls -la\nls docs","WaitMsBeforeAsync":5000,"toolSummary":"List"}}`)
	}

	for _, c := range []struct {
		name   string
		frames []at
		want   Entry // Command, Cwd, ExitCode, StartedTS, EndedTS
	}{
		// Claude: the command is the last one seen; a cd the model put in
		// front and the harness later dropped is the folder; the call began
		// when its command was complete (the opening frame has none).
		{"claude success", []at{claudeOpen, claudeCmd(1200, "cd /repo && git ls-files | head"), claudeCmd(1300, "git ls-files | head"), claudeDone(1400, "completed", "a.md")},
			Entry{Command: "git ls-files | head", Cwd: "/repo", StartedTS: 1200, EndedTS: 1400}},
		{"claude cd inside the root", []at{claudeOpen, claudeCmd(1200, "cd /x/sub && make test"), claudeDone(1900, "failed", "Exit code 2\nmake: *** [test] Error 1")},
			Entry{Command: "make test", Cwd: "sub", ExitCode: ptr(2), StartedTS: 1200, EndedTS: 1900}},
		{"claude cd to the root", []at{claudeOpen, claudeCmd(1200, `cd "/x" && ls`), claudeDone(1300, "completed", "a")},
			Entry{Command: "ls", StartedTS: 1200, EndedTS: 1300}},
		{"claude relative cd", []at{claudeOpen, claudeCmd(1200, "cd sub && ls"), claudeDone(1300, "completed", "a")},
			Entry{Command: "ls", Cwd: "sub", StartedTS: 1200, EndedTS: 1300}},
		{"claude multi-line", []at{claudeOpen, claudeCmd(1200, "cat <<EOF\nhi\nEOF\ntrue"), claudeDone(1300, "completed", "hi")},
			Entry{Command: "cat <<EOF\nhi\nEOF\ntrue", StartedTS: 1200, EndedTS: 1300}},
		{"claude refused: no exit", []at{claudeOpen, claudeCmd(1200, "rm -rf /"), claudeDone(1250, "failed", "User refused permission to run tool")},
			Entry{Command: "rm -rf /", StartedTS: 1200, EndedTS: 1250}},
		{"claude approval", []at{claudeOpen, claudeCmd(1100, "touch f"), ask(1150, 0, "c1", "touch f"), answer(5000, 0), claudeDone(5200, "completed", "")},
			Entry{Command: "touch f", StartedTS: 5000, EndedTS: 5200}},
		{"claude no output", []at{claudeOpen, claudeCmd(1200, "true")}, Entry{Command: "true", StartedTS: 1200}},

		// Codex: a shell wrapper comes off (string or argv), the folder is
		// rawInput.cwd, the exit status is terminal_exit's.
		{"codex zsh -lc", []at{codexOpen(1000, `"/bin/zsh -lc \"cd sub && go test ./... 2>&1 | tail -5\""`, "/x"), codexDone(1800, "completed", 0)},
			Entry{Command: "cd sub && go test ./... 2>&1 | tail -5", ExitCode: ptr(0), StartedTS: 1000, EndedTS: 1800}},
		{"codex quoted script", []at{codexOpen(1000, `"bash -lc 'echo \"a b\"'"`, "/x"), codexDone(1100, "completed", 0)},
			Entry{Command: `echo "a b"`, ExitCode: ptr(0), StartedTS: 1000, EndedTS: 1100}},
		{"codex argv", []at{codexOpen(1000, `["/bin/bash","-lc","make all"]`, "/x/pkg"), codexDone(1500, "failed", 2)},
			Entry{Command: "make all", Cwd: "pkg", ExitCode: ptr(2), StartedTS: 1000, EndedTS: 1500}},
		{"codex plain argv", []at{codexOpen(1000, `["ls","my dir"]`, "/tmp"), codexDone(1500, "completed", 0)},
			Entry{Command: "ls 'my dir'", Cwd: "/tmp", ExitCode: ptr(0), StartedTS: 1000, EndedTS: 1500}},
		{"codex not a wrapper", []at{codexOpen(1000, `"bash -c"`, "/x"), codexDone(1100, "completed", 0)},
			Entry{Command: "bash -c", ExitCode: ptr(0), StartedTS: 1000, EndedTS: 1100}},
		{"codex cannot start", []at{codexOpen(1000, `"ls"`, "/gone"), codexDone(1004, "failed", -1)},
			Entry{Command: "ls", Cwd: "/gone", ExitCode: ptr(-1), StartedTS: 1000, EndedTS: 1004}},
		{"codex approval", []at{codexOpen(1000, `"touch f"`, "/x"), ask(1003, 0, "c1", "touch f"), answer(12500, 0), codexDone(12529, "completed", 0)},
			Entry{Command: "touch f", ExitCode: ptr(0), StartedTS: 12500, EndedTS: 12529}},

		// OpenCode: status stays completed for a non-zero exit; a call moved
		// to the background has none.
		{"opencode exit 1 completed", append(slices.Clone(opencodeOpen), inAt(1180, `{"sessionUpdate":"tool_call_update","toolCallId":"c1","status":"completed","content":[{"type":"content","content":{"type":"text","text":"FAIL"}}],"rawOutput":{"metadata":{"status":"completed","truncated":false,"exit":1}}}`)),
			Entry{Command: "go test ./...", ExitCode: ptr(1), StartedTS: 1001, EndedTS: 1180}},
		{"opencode exit 0", append(slices.Clone(opencodeOpen), inAt(1180, `{"sessionUpdate":"tool_call_update","toolCallId":"c1","status":"completed","rawOutput":{"metadata":{"status":"completed","exit":0}}}`)),
			Entry{Command: "go test ./...", ExitCode: ptr(0), StartedTS: 1001, EndedTS: 1180}},
		{"opencode background", append(slices.Clone(opencodeOpen), inAt(121000, `{"sessionUpdate":"tool_call_update","toolCallId":"c1","status":"completed","rawOutput":{"metadata":{"status":"running","pid":7,"shellID":"s1","truncated":false}}}`)),
			Entry{Command: "go test ./...", StartedTS: 1001, EndedTS: 121000}},

		// Antigravity: CommandLine, no folder, exit_code on a completed call;
		// with an approval the second in_progress frame is the start.
		{"agy exit 2", []at{agyOpen(1000), inAt(1047, `{"sessionUpdate":"tool_call_update","toolCallId":"c1","status":"completed","rawOutput":{"output":"Command exited with code 2.\n","exit_code":2}}`)},
			Entry{Command: "ls -la\nls docs", ExitCode: ptr(2), StartedTS: 1000, EndedTS: 1047}},
		{"agy approval", []at{agyOpen(1000), inAt(1002, `{"sessionUpdate":"tool_call_update","toolCallId":"c1","status":"pending"}`), ask(1002, 0, "c1", "ls"), answer(5390, 0),
			inAt(5400, `{"sessionUpdate":"tool_call_update","toolCallId":"c1","status":"in_progress"}`),
			inAt(5450, `{"sessionUpdate":"tool_call_update","toolCallId":"c1","status":"completed","rawOutput":{"output":"x","exit_code":0}}`)},
			Entry{Command: "ls -la\nls docs", ExitCode: ptr(0), StartedTS: 5400, EndedTS: 5450}},
		{"agy refused", []at{agyOpen(1000), inAt(1002, `{"sessionUpdate":"tool_call_update","toolCallId":"c1","status":"pending"}`), inAt(9800, `{"sessionUpdate":"tool_call_update","toolCallId":"c1","status":"failed"}`)},
			Entry{Command: "ls -la\nls docs", StartedTS: 1000, EndedTS: 9800}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := commandCallOf(t, "c1", c.frames...)
			got := Entry{Command: e.Command, Cwd: e.Cwd, ExitCode: e.ExitCode, StartedTS: e.StartedTS, EndedTS: e.EndedTS}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %s, want %s", factsOf(got), factsOf(c.want))
			}
		})
	}

	// Calls that are no command: an MCP call of Codex (kind execute), a
	// call without a command.
	e := commandCallOf(t, "m1", inAt(1000, `{"sessionUpdate":"tool_call","toolCallId":"m1","title":"echo.whoami","kind":"execute","status":"in_progress","rawInput":{"server":"echo","tool":"whoami","arguments":{"command":"x"}},"_meta":{"is_mcp_tool_call":true}}`))
	if e.Command != "" || e.StartedTS != 0 || e.EndedTS != 0 {
		t.Errorf("an MCP call has command facts: %+v", e)
	}
	e = commandCallOf(t, "r1", inAt(1000, `{"sessionUpdate":"tool_call","toolCallId":"r1","title":"Read a","kind":"read","status":"completed","rawInput":{"command":"x"}}`))
	if e.Command != "" || e.EndedTS != 0 {
		t.Errorf("a read call has command facts: %+v", e)
	}

	// A command longer than an entry's text is cut like it, with an ellipsis.
	long := strings.Repeat("x", MaxEntryText+10)
	e = commandCallOf(t, "c1", claudeOpen, claudeCmd(1200, long), claudeDone(1300, "completed", ""))
	if !strings.HasSuffix(e.Command, "…") || len(e.Command) != MaxEntryText+len("…") {
		t.Errorf("command length %d, want it cut at %d", len(e.Command), MaxEntryText)
	}
}

func factsOf(e Entry) string {
	exit := "nil"
	if e.ExitCode != nil {
		exit = fmt.Sprint(*e.ExitCode)
	}
	return fmt.Sprintf("{command %q cwd %q exit %s started %d ended %d}", e.Command, e.Cwd, exit, e.StartedTS, e.EndedTS)
}

// TestStepsNoToolRow: Antigravity's update_steps calls become the
// checklist, not tool rows; the turn counts no tool for them and the
// session's summary stays on the last real call.
func TestStepsNoToolRow(t *testing.T) {
	b, _ := turnOf(t,
		`{"sessionUpdate":"tool_call","toolCallId":"c1","name":"update_steps","kind":"other","title":"Run update_steps","status":"in_progress","rawInput":{"steps":[{"status":"in_progress","title":"a"}]}}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"c1","name":"update_steps","kind":"other","title":"Run update_steps","status":"completed","rawInput":{"steps":[{"status":"in_progress","title":"a"}]}}`,
		`{"sessionUpdate":"tool_call","toolCallId":"c2","name":"write_file","kind":"edit","title":"File a.txt","status":"completed","rawInput":{}}`,
		`{"sessionUpdate":"tool_call","toolCallId":"c3","name":"update_steps","kind":"other","title":"Run update_steps","status":"in_progress","rawInput":{"steps":[{"status":"done","title":"a"}]}}`,
	)
	for _, e := range b.Entries {
		if e.ToolCallID == "c1" || e.ToolCallID == "c3" || strings.Contains(e.Text, "update_steps") {
			t.Fatalf("update_steps has a row: %+v", e)
		}
	}
	entryOf(t, b, KindToolCall, "c2")
	if got := b.state.Plan; len(got) != 1 || got[0].Content != "a" || got[0].Status != "completed" {
		t.Fatalf("plan %+v", got)
	}
	if strings.Contains(b.state.Summary, "update_steps") {
		t.Fatalf("summary %q", b.state.Summary)
	}
}
