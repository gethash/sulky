package attention

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/eventlog"
)

// updOn is a session/update of another session than the agent's own.
func updOn(sid, u string) step {
	return step{"in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"` + sid + `","update":` + u + `}}`}
}

func subState(child, title, state, reason string) string {
	st := `{"state":"` + state + `"`
	if reason != "" {
		st += `,"stopReason":"` + reason + `"`
	}
	return `{"sessionUpdate":"subagent_update","sessionId":"` + child + `","title":"` + title + `","description":"general-purpose","state":` + st + `}}`
}

func sessMsg(id, from, to, text string) string {
	return `{"sessionUpdate":"session_message","messageId":"` + id + `","senderSessionId":"` + from + `","recipientSessionId":"` + to + `","content":[{"type":"text","text":"` + text + `"}]}`
}

// transcriptOf folds steps into a transcript builder.
func transcriptOf(steps []step) *TranscriptBuilder {
	b := NewTranscript("sess1")
	for i, st := range steps {
		b.Add(eventlog.Envelope{Seq: int64(i + 1), TS: int64(100 + i), Dir: st.dir, Frame: json.RawMessage(st.frame)})
	}
	return b
}

func agentLine(a Subagent) string {
	return fmt.Sprintf("%s %s %s d%d p=%s tools=%d model=%s ended=%v tracked=%v", a.ID, a.Task, a.Status, a.Depth, a.Parent, a.Tools, a.Model, a.Ended(), a.Tracked)
}

// TestChildSessions: Claude's and Codex' child-session protocol. A
// subagent is announced on the session that starts it, works on its own
// session after the turn, nests, asks through its own session, and ends
// with idle; none of it touches the agent's options, context or turns.
func TestChildSessions(t *testing.T) {
	steps := append(append([]step{}, handshake...),
		prompt3,
		upd(subState("ag1", "Survey files", "running", "")),
		upd(sessMsg("task1", "acp-1", "ag1", "list the files")),
		updOn("ag1", sessMsg("task1", "acp-1", "ag1", "list the files")),
		marker, endTurn3,
		// after the turn, on the child session
		updOn("ag1", `{"sessionUpdate":"config_option_update","configOptions":[{"id":"model","category":"model","currentValue":"haiku"},{"id":"mode","category":"mode","currentValue":"bypassPermissions"}]}`),
		updOn("ag1", `{"sessionUpdate":"usage_update","used":5000,"size":9000}`),
		updOn("ag1", `{"sessionUpdate":"tool_call","toolCallId":"c1","title":"Edit a.go","kind":"edit","status":"pending","locations":[{"path":"/w/a.go"}],"_meta":{"claudeCode":{"parentToolUseId":"task1"}}}`),
		updOn("ag1", `{"sessionUpdate":"tool_call_update","toolCallId":"c1","status":"completed"}`),
		updOn("ag1", `{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"found a.go"}}`),
		// a nested one, announced on the child's session
		updOn("ag1", subState("ag2", "Count lines", "running", "")),
		updOn("ag1", sessMsg("task2", "ag1", "ag2", "count")),
		updOn("ag2", `{"sessionUpdate":"tool_call","toolCallId":"n1","title":"wc","kind":"execute","status":"completed"}`),
		updOn("ag1", subState("ag2", "Count lines", "idle", "end_turn")),
		// the child asks
		upd(subState("ag1", "Survey files", "requires_action", "")),
		step{"in", `{"jsonrpc":"2.0","id":0,"method":"session/request_permission","params":{"sessionId":"ag1","toolCall":{"toolCallId":"c2","kind":"edit","title":"Write x"},"options":[{"optionId":"allow-once","name":"Yes","kind":"allow_once"}]}}`},
		allow0,
		upd(subState("ag1", "Survey files", "running", "")),
		upd(subState("ag1", "Survey files", "idle", "end_turn")),
		upd(sessMsg("task1:reply", "ag1", "acp-1", "3 files")),
	)
	s, rs := run(t, steps)
	n := len(handshake)
	if s.ContextUsed != 0 || s.Options != nil || s.Status != AwaitingInput {
		t.Fatalf("a child's report reached the agent: context %d options %v status %s", s.ContextUsed, s.Options, s.Status)
	}
	perm := rs[n+16]
	if perm.Opened == nil || perm.Opened.Subagent != "Survey files" || perm.Opened.SubagentID != "ag1" || perm.Subagent != "ag1" || perm.Parent != "ag1" {
		t.Fatalf("the child's request: %+v / %+v", perm, perm.Opened)
	}
	if rs[n+16].TurnChanged || rs[n+17].Turn != nil {
		t.Fatalf("a child's request opened a run of the agent's")
	}
	if got := statusesOf(rs[n+15 : n+19]); got != "ag1:waits|ag1:waits|ag1:running|ag1:running" {
		t.Fatalf("waits while asking: %s", got)
	}
	got := []string{}
	for _, a := range s.Subagents() {
		got = append(got, agentLine(a))
	}
	want := []string{
		"ag1 Survey files done d1 p= tools=1 model=haiku ended=true tracked=true",
		"ag2 Count lines done d2 p=ag1 tools=1 model= ended=true tracked=true",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("subagents:\n%s", strings.Join(got, "\n"))
	}
	a := s.Subagents()[0]
	if a.Waiting != "" || a.Prompt != "list the files" || a.Report != "3 files" || a.Session != "ag1" || a.Type != "general-purpose" ||
		len(a.Files) != 1 || a.Files[0] != "/w/a.go" || a.Spawn != "ag1" || a.StartedAt != 106 || a.EndedAt != 124 {
		t.Fatalf("ag1: %+v", a)
	}

	b := transcriptOf(steps)
	var lines []string
	for _, e := range b.Entries {
		if e.ToolCallID != "" || e.Subagent != "" {
			lines = append(lines, fmt.Sprintf("%s=%s|%s<%s @%s +%s %s/%s", e.Kind, firstLine(e.Text), e.ToolCallID, e.Parent, e.Subagent, e.Spawns, e.ToolStatus, e.AgentStatus))
		}
	}
	wantT := []string{
		"subagent=Survey files|ag1< @ +ag1 completed/done",
		"tool_call=Edit a.go|c1<ag1 @ag1 + completed/",
		"message=found a.go|<ag1 @ag1 + /",
		"subagent=Count lines|ag2<ag1 @ag1 +ag2 completed/done",
		"tool_call=wc|n1<ag2 @ag2 + completed/",
		"permission=Write x|c2<ag1 @ag1 + /",
		"decision=allow_once: Write x|<ag1 @ag1 + /", // the decision is the subagent's too
	}
	if strings.Join(lines, "\n") != strings.Join(wantT, "\n") {
		t.Fatalf("transcript:\n%s", strings.Join(lines, "\n"))
	}
	if sub, ids, ok := b.SubagentTree("ag1"); !ok || !ids["ag2"] || len(ids) != 2 || sub.Report != "3 files" {
		t.Fatalf("tree: %v %v", ids, ok)
	}
	es, _ := b.TailBeforeFunc(0, 0, func(e *Entry) bool { return e.Subagent == "ag2" })
	if len(es) != 1 || es[0].Text != "wc" {
		t.Fatalf("ag2's entries: %+v", es)
	}
}

// launchAck is Claude Code's answer to the Agent call of a subagent in the
// background, as adapter 0.117.0 (Claude Code 2.1.341) sent it as the
// child's launch reply.
const launchAck = `Async agent launched successfully.\nagentId: a3f9c2e1b7d04 (internal ID - do not mention to user. Use SendMessage with to: 'a3f9c2e1b7d04' to continue this agent.)\nThe agent is working in the background. You will be notified automatically when it completes.\noutput_file: /private/tmp/claude-501/-w/s1/tasks/a3f9c2e1b7d04.output`

// TestBackgroundLaunchReply: a subagent in the background, recorded with
// adapter 0.117.0. The launch reply comes at once, while the child runs,
// and holds Claude Code's launch acknowledgement; the answer comes later
// as the child's own message. The report is that message, never the
// acknowledgement.
func TestBackgroundLaunchReply(t *testing.T) {
	const child = "a3f9c2e1b7d04"
	meta := `,"_meta":{"claudeCode":{"parentToolUseId":"toolu_01L"}}`
	running := `{"sessionUpdate":"subagent_update","sessionId":"` + child + `","title":"Count Go files","description":"general-purpose","capabilities":{"cancel":{}},"state":{"state":"running"}}`
	steps := append(append([]step{}, handshake...),
		prompt3,
		upd(running),
		upd(sessMsg("toolu_01L", "acp-1", child, "count the go files")),
		updOn(child, sessMsg("toolu_01L", "acp-1", child, "count the go files")),
		upd(sessMsg("toolu_01L:reply", child, "acp-1", launchAck)),
		marker, endTurn3,
		updOn(child, `{"sessionUpdate":"tool_call","toolCallId":"c1","title":"Read /w/go.mod","kind":"read","status":"pending","locations":[{"path":"/w/go.mod"}]`+meta+`}`),
		updOn(child, `{"sessionUpdate":"tool_call_update","toolCallId":"c1","status":"completed"`+meta+`}`),
		upd(`{"sessionUpdate":"subagent_update","sessionId":"`+child+`","title":"Count Go files","description":"general-purpose","capabilities":{"cancel":{}},"state":{"state":"requires_action"}}`),
		step{"in", `{"jsonrpc":"2.0","id":0,"method":"session/request_permission","params":{"sessionId":"` + child + `","toolCall":{"toolCallId":"c2","kind":"execute","title":"find . -name '*.go' | wc -l"` + meta + `},"options":[{"optionId":"allow-once","name":"Yes","kind":"allow_once"}]}}`},
		allow0,
		upd(running),
		updOn(child, `{"sessionUpdate":"tool_call_update","toolCallId":"c2","status":"completed","rawOutput":"42"`+meta+`}`),
		updOn(child, `{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"There are 42 Go files."}`+meta+`}`),
		upd(`{"sessionUpdate":"subagent_update","sessionId":"`+child+`","title":"Count Go files","description":"general-purpose","capabilities":null,"state":{"state":"idle","stopReason":"end_turn"}}`),
	)
	s, _ := run(t, steps)
	as := s.Subagents()
	if len(as) != 1 {
		t.Fatalf("subagents: %+v", as)
	}
	a := as[0]
	if a.Report != "There are 42 Go files." || a.Status != SubagentDone || a.Prompt != "count the go files" || a.Session != child ||
		len(a.Paths) != 1 || a.Paths[0] != "/w/go.mod" || a.Tools != 1 {
		t.Fatalf("subagent: %+v", a)
	}
	// a refold of the steps up to the acknowledgement shows no report yet
	s, _ = run(t, steps[:len(handshake)+5])
	if a := s.Subagents()[0]; a.Report != "" || a.Ended() {
		t.Fatalf("the acknowledgement became the report: %+v", a)
	}
}

// TestLaunchReplyReports: a foreground subagent's launch reply (after its
// end) stays its report; one that came before the end is the report only
// where the subagent said nothing itself and it is no acknowledgement; an
// acknowledgement after the end is recognised by its text.
func TestLaunchReplyReports(t *testing.T) {
	base := append(append([]step{}, handshake...), prompt3, upd(subState("ag1", "Survey", "running", "")))
	msg := updOn("ag1", `{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"its own words"}}`)
	idle := upd(subState("ag1", "Survey", "idle", "end_turn"))
	for _, c := range []struct {
		name  string
		steps []step
		want  string
	}{
		{"foreground", []step{msg, idle, upd(sessMsg("t1:reply", "ag1", "acp-1", "the report"))}, "the report"},
		{"reply before the end, a message", []step{upd(sessMsg("t1:reply", "ag1", "acp-1", "early")), msg, idle}, "its own words"},
		{"reply before the end, no message", []step{upd(sessMsg("t1:reply", "ag1", "acp-1", "early")), idle}, "early"},
		{"acknowledgement before the end, no message", []step{upd(sessMsg("t1:reply", "ag1", "acp-1", launchAck)), idle}, ""},
		{"acknowledgement after the end", []step{msg, idle, upd(sessMsg("t1:reply", "ag1", "acp-1", launchAck))}, "its own words"},
		{"hand-back before the end", []step{upd(sessMsg("toolu_9", "ag1", "acp-1", "handed back")), msg, idle}, "handed back"},
		{"messages under their ids: the last one", []step{
			updOn("ag1", `{"sessionUpdate":"agent_message_chunk","messageId":"m1","content":{"type":"text","text":"looking"}}`),
			updOn("ag1", `{"sessionUpdate":"agent_message_chunk","messageId":"m2","content":{"type":"text","text":"found "}}`),
			updOn("ag1", `{"sessionUpdate":"agent_message_chunk","messageId":"m2","content":{"type":"text","text":"it"}}`),
			idle}, "found it"},
	} {
		s, _ := run(t, append(append([]step{}, base...), c.steps...))
		if got := s.Subagents()[0].Report; got != c.want {
			t.Errorf("%s: report %q, want %q", c.name, got, c.want)
		}
	}
}

func statusesOf(rs []Result) string {
	var out []string
	for _, r := range rs {
		for _, a := range r.Agents {
			out = append(out, a.ID+":"+a.Status)
		}
	}
	return strings.Join(out, "|")
}

func firstLine(s string) string { l, _, _ := strings.Cut(s, "\n"); return l }

// TestPlainSubagentUnknown: without the protocol (a log from before it) a
// subagent's end is never seen. Its start completes at once; once the run
// that started it ends it reads unknown, never done, and its work after
// that makes it running again until the next run's end.
func TestPlainSubagentUnknown(t *testing.T) {
	spawn := `{"sessionUpdate":"tool_call","toolCallId":"task1","title":"Task","kind":"think","status":"pending","_meta":{"claudeCode":{"toolName":"Agent"}}}`
	desc := `{"sessionUpdate":"tool_call_update","toolCallId":"task1","rawInput":{"description":"List files","prompt":"ls it","subagent_type":"Explore"},"_meta":{"claudeCode":{"toolName":"Agent","toolResponse":{"isAsync":true,"status":"async_launched","agentId":"a77","resolvedModel":"claude-haiku"}}}}`
	done := `{"sessionUpdate":"tool_call_update","toolCallId":"task1","status":"completed","_meta":{"claudeCode":{"toolName":"Agent"}}}`
	child := `{"sessionUpdate":"tool_call","toolCallId":"c1","title":"ls","kind":"execute","_meta":{"claudeCode":{"parentToolUseId":"task1"}}}`
	s, rs := run(t, append(append([]step{}, handshake...), prompt3, upd(spawn), upd(desc), upd(done), marker, endTurn3, upd(child), taskEnd))
	n := len(handshake)
	if got := statusesOf(rs[n+1:]); got != "task1:running|task1:running|task1:running|task1:unknown|task1:running|task1:unknown" {
		t.Fatalf("statuses: %s", got)
	}
	a := s.Subagents()[0]
	if a.Status != SubagentUnknown || a.Ended() || a.Tracked || a.Task != "List files" || a.Prompt != "ls it" || a.Type != "Explore" ||
		a.Model != "claude-haiku" || a.Session != "a77" || a.Tools != 1 || rs[n+6].Subagent != "task1" {
		t.Fatalf("plain subagent: %+v", a)
	}
	// the harness goes: its subagents with it
	s.Fold(eventlog.Envelope{Seq: 100, TS: 500, Dir: "sys", Frame: json.RawMessage(`{"event":"harness_exit","code":0}`)})
	if a := s.Subagents()[0]; a.Status != SubagentUnknown || a.EndedAt != 500 {
		t.Fatalf("after the exit: %+v", a)
	}
}

// TestForegroundTokens: Claude reports a foreground subagent's tokens and
// model in its toolResponse; a failed start fails the subagent.
func TestForegroundTokens(t *testing.T) {
	spawn := `{"sessionUpdate":"tool_call","toolCallId":"task1","title":"Task","kind":"think","status":"in_progress","rawInput":{"description":"Count"},"_meta":{"claudeCode":{"toolName":"Agent"}}}`
	resp := `{"sessionUpdate":"tool_call_update","toolCallId":"task1","_meta":{"claudeCode":{"toolName":"Agent","toolResponse":{"status":"completed","agentId":"a1","resolvedModel":"claude-haiku-5-5","totalTokens":33632,"usage":{"input_tokens":2,"output_tokens":91,"cache_read_input_tokens":29964,"cache_creation_input_tokens":3575}}}},"rawOutput":[{"type":"text","text":"counted 3"}]}`
	fail := `{"sessionUpdate":"tool_call","toolCallId":"task2","title":"Task","kind":"think","status":"failed","rawInput":{"description":"Broken"},"_meta":{"claudeCode":{"toolName":"Agent"}}}`
	bg := `{"sessionUpdate":"tool_call_update","toolCallId":"task3","title":"Task","kind":"think","status":"completed","rawInput":{"description":"Later"},"_meta":{"claudeCode":{"toolName":"Agent","toolResponse":{"isAsync":true,"status":"async_launched","agentId":"a3"}}}}`
	s, _ := run(t, append(append([]step{}, handshake...), prompt3, upd(spawn), upd(resp), upd(fail), upd(bg), endTurn3))
	as := s.Subagents()
	if tk := as[0].Tokens; tk == nil || tk.InputTokens != 2 || tk.OutputTokens != 91 || tk.CachedReadTokens != 29964 || tk.CachedWriteTokens != 3575 || tk.TotalTokens != 33632 {
		t.Fatalf("tokens: %+v", as[0].Tokens)
	}
	// The foreground call's toolResponse is the harness's own end signal:
	// done (with its report), unlike a background start, which reads
	// unknown once the run ends.
	if as[0].Model != "claude-haiku-5-5" || as[0].Status != SubagentDone || !as[0].Ended() ||
		as[0].Report != "counted 3" || as[1].Status != SubagentFailed || !as[1].Ended() || as[2].Status != SubagentUnknown {
		t.Fatalf("subagents: %+v", as)
	}
}

// TestOpenCodeChildUpdates: OpenCode's start is a tool call that completes
// at once; with child_update the subagent is linked to it, its work comes
// also after the turn, its copy as a session/update is dropped, its end is
// completed, its report its last message.
func TestOpenCodeChildUpdates(t *testing.T) {
	cu := func(typ, more string) step {
		return step{"in", `{"jsonrpc":"2.0","method":"opencode/session/child_update","params":{"rootSessionId":"acp-1","childSessionId":"ses_c","parentSessionId":"acp-1","depth":1,"title":"Run ls","type":"` + typ + `"` + more + `}}`}
	}
	mark := `"_meta":{"opencode/child-session":{"id":"ses_c","parentID":"acp-1","depth":1,"title":"Run ls"}}`
	steps := append(append([]step{}, handshake...),
		prompt3,
		upd(`{"sessionUpdate":"tool_call","toolCallId":"s1","title":"subagent","kind":"think","status":"pending","rawInput":{"agent":"general","description":"Run ls","prompt":"list"}}`),
		cu("status", `,"status":"created"`),
		upd(`{"sessionUpdate":"tool_call_update","toolCallId":"s1","status":"completed","rawOutput":{"metadata":{"sessionID":"ses_c","status":"running"}}}`),
		upd(`{"sessionUpdate":"tool_call","toolCallId":"ses_c:x0","title":"Run ls: shell","kind":"execute",`+mark+`}`),
		endTurn3,
		cu("update", `,"update":{"sessionUpdate":"tool_call","toolCallId":"ses_c:x1","title":"Run ls: shell","kind":"execute","status":"completed",`+mark+`}`),
		cu("update", `,"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"found 3"},`+mark+`}`),
		cu("status", `,"status":"completed"`),
	)
	s, rs := run(t, steps)
	n := len(handshake)
	if rs[n+4].Index.Kind != KindInfo || rs[n+6].Subagent != "s1" || rs[n+6].Parent != "s1" || rs[n+6].Index.Kind != KindToolCall || rs[n+7].Index.Kind != KindMessage {
		t.Fatalf("results: %+v\n%+v\n%+v", rs[n+4], rs[n+6], rs[n+7])
	}
	as := s.Subagents()
	if len(as) != 1 || as[0].ID != "s1" || as[0].Session != "ses_c" || as[0].Status != SubagentDone || !as[0].Tracked || as[0].Report != "found 3" ||
		as[0].Prompt != "list" || as[0].Type != "general" || as[0].Tools != 1 || s.Summary == "found 3" || s.Status != AwaitingInput {
		t.Fatalf("subagent: %+v (summary %q)", as, s.Summary)
	}
	b := transcriptOf(steps)
	var starts []Entry
	for _, e := range b.Entries {
		if e.Kind == KindSubagent {
			starts = append(starts, e)
		}
	}
	if len(starts) != 1 || starts[0].Spawns != "s1" || starts[0].AgentStatus != SubagentDone || starts[0].ToolStatus != "completed" {
		t.Fatalf("start entries: %+v", starts)
	}
}

// TestInterleavedMessage: OpenCode wakes the agent while a subagent still
// works, and the subagent's chunks come between the agent's. The agent's
// message stays one entry as long as its chunks name the same message; a
// new message, or chunks that name none, start a new one.
func TestInterleavedMessage(t *testing.T) {
	cu := func(typ, more string) step {
		return step{"in", `{"jsonrpc":"2.0","method":"opencode/session/child_update","params":{"rootSessionId":"acp-1","childSessionId":"ses_c","parentSessionId":"acp-1","depth":1,"title":"Run ls","type":"` + typ + `"` + more + `}}`}
	}
	mark := `"_meta":{"opencode/child-session":{"id":"ses_c","parentID":"acp-1","depth":1,"title":"Run ls"}}`
	child := func(text string) step {
		return cu("update", `,"update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"`+text+`"},`+mark+`}`)
	}
	msg := func(id, text string) step {
		if id != "" {
			id = `"messageId":"` + id + `",`
		}
		return upd(`{"sessionUpdate":"agent_message_chunk",` + id + `"content":{"type":"text","text":"` + text + `"}}`)
	}
	steps := append(append([]step{}, handshake...),
		prompt3,
		upd(`{"sessionUpdate":"tool_call","toolCallId":"s1","title":"subagent","kind":"think","status":"pending","rawInput":{"agent":"general","description":"Run ls","prompt":"list"}}`),
		cu("status", `,"status":"created"`),
		upd(`{"sessionUpdate":"tool_call_update","toolCallId":"s1","status":"completed","rawOutput":{"metadata":{"sessionID":"ses_c","status":"running"}}}`),
		endTurn3,
		msg("m1", "| 1 | X-15 | 7.2"), child("a"), msg("m1", `74 km/h |\n| 2 | SR-71 Black`), child("b"), msg("m1", "bird |"),
		child("c"), msg("m2", "next"), child("d"), msg("", "x"), child("e"), msg("", "y"),
	)
	var got []string
	for _, e := range transcriptOf(steps).Entries {
		if e.Kind == KindMessage || e.Kind == KindThought {
			got = append(got, e.Kind+"/"+e.Subagent+"="+e.Text)
		}
	}
	want := []string{"message/=| 1 | X-15 | 7.274 km/h |\n| 2 | SR-71 Blackbird |", "thought/s1=abc", "message/=next", "thought/s1=d", "message/=x", "thought/s1=e", "message/=y"}
	if !slices.Equal(got, want) {
		t.Fatalf("entries:\n%q\nwant\n%q", got, want)
	}
}

// TestSeededChild: a reader that starts inside the log after a turn (the
// search index) knows the agent's own session, so a child session that
// works on there is a subagent, not a run of the agent's.
func TestSeededChild(t *testing.T) {
	b := NewTranscript("sess1")
	b.Seed(AwaitingInput, true, "acp-1")
	b.Add(eventlog.Envelope{Seq: 50, TS: 1, Dir: "in", Frame: json.RawMessage(updOn("ag1", `{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"x"}}`).frame)})
	if b.state.TurnStartedAt != 0 || b.state.Status != AwaitingInput || len(b.Entries) != 1 || b.Entries[0].Subagent != "ag1" {
		t.Fatalf("seeded: %+v %s", b.Entries, b.state.Status)
	}
	// unseeded, the agent's own session is not known: as before
	b = NewTranscript("sess1")
	b.Add(eventlog.Envelope{Seq: 50, TS: 1, Dir: "in", Frame: json.RawMessage(updOn("ag1", `{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"x"}}`).frame)})
	if len(b.Entries) != 1 || b.Entries[0].Subagent != "" {
		t.Fatalf("unseeded: %+v", b.Entries)
	}
}

// childPermit is a permission request from a child session.
func childPermit(id int, child string) step {
	return step{"in", fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"session/request_permission","params":{"sessionId":"%s","toolCall":{"toolCallId":"c%d","kind":"edit","title":"Write y"},"options":[{"optionId":"allow-once","name":"Yes","kind":"allow_once"}]}}`, id, child, id)}
}

// TestForkEndsSubagents: the copied part of a forked log keeps a running
// subagent's frames, not its process. The fork's request names the source
// session, so the new session's frames before the answer are not a child's.
func TestForkEndsSubagents(t *testing.T) {
	steps := append(append([]step{}, handshake...),
		prompt3,
		updOn("acp-1", subState("ag1", "Survey", "running", "")),
		childPermit(7, "ag1"),
		endTurn3,
		step{"sys", `{"event":"forked","from":"src"}`},
		step{"out", `{"jsonrpc":"2.0","id":7,"result":{"outcome":{"outcome":"selected","optionId":"allow-once"}}}`}, // dropped: ended
		step{"sys", `{"event":"started","pid":43}`},
		step{"out", `{"jsonrpc":"2.0","id":"f-1","method":"session/fork","params":{"sessionId":"acp-1","cwd":"/x"}}`},
		updOn("acp-2", `{"sessionUpdate":"session_info_update","title":"forked title"}`),
		step{"in", `{"jsonrpc":"2.0","id":"f-1","result":{"sessionId":"acp-2"}}`},
		updOn("acp-2", `{"sessionUpdate":"usage_update","used":7,"size":100}`),
	)
	s, _ := run(t, steps)
	as := s.Subagents()
	forkedAt := int64(100 + len(handshake) + 4) // ended by the forked record, before any start
	if len(as) != 1 || as[0].Status != SubagentUnknown || as[0].EndedAt != forkedAt || as[0].Waiting != "" {
		t.Fatalf("subagents after the fork: %+v", as)
	}
	if s.Title != "forked title" || s.ContextUsed != 7 || s.ACPSessionID != "acp-2" {
		t.Fatalf("the fork's own session: title %q, context %d, id %q", s.Title, s.ContextUsed, s.ACPSessionID)
	}
}

// TestLoadReplaysChildren: session/load replays a subagent's frames too.
// None of them is the session's options, context, title or commands, and
// none starts a subagent again.
func TestLoadReplaysChildren(t *testing.T) {
	mode := func(v string) string {
		return `{"sessionUpdate":"config_option_update","configOptions":[{"id":"mode","name":"Mode","category":"mode","type":"select","currentValue":"` + v + `","options":[]}]}`
	}
	steps := []step{
		{"sys", `{"event":"started","pid":42}`},
		{"out", `{"jsonrpc":"2.0","id":"b-1","method":"initialize","params":{"protocolVersion":1}}`},
		{"in", `{"jsonrpc":"2.0","id":"b-1","result":{"protocolVersion":1}}`},
		{"out", `{"jsonrpc":"2.0","id":"b-2","method":"session/load","params":{"sessionId":"acp-1","cwd":"/x","mcpServers":[]}}`},
		updOn("acp-1", mode("default")),
		updOn("ag9", mode("bypassPermissions")),
		updOn("ag9", `{"sessionUpdate":"usage_update","used":999,"size":5000}`),
		updOn("ag9", `{"sessionUpdate":"session_info_update","title":"child title"}`),
		updOn("ag9", `{"sessionUpdate":"available_commands_update","availableCommands":[{"name":"child","description":"x"}]}`),
		{"in", `{"jsonrpc":"2.0","id":"b-2","result":{}}`},
	}
	s, rs := run(t, steps)
	if o, ok := s.Option("mode"); !ok || o.Value() != "default" {
		t.Fatalf("mode: %+v", s.Options)
	}
	if s.ContextUsed == 999 || s.Title == "child title" || len(s.Commands) != 0 || len(s.Subagents()) != 0 {
		t.Fatalf("a child's replay reached the session: context %d, title %q, commands %v, subagents %v", s.ContextUsed, s.Title, s.Commands, s.Subagents())
	}
	for _, r := range rs[5:9] {
		if r.Index.Kind != KindReplay {
			t.Fatalf("child replay indexed as %q", r.Index.Kind)
		}
	}
}

// TestStartedEndsSubagents: a shim that died without logging the harness's
// exit leaves its subagents behind; the next process's start ends them,
// and that process's own session is not a child.
func TestStartedEndsSubagents(t *testing.T) {
	steps := append(append([]step{}, handshake...),
		prompt3,
		updOn("acp-1", subState("ag1", "Survey", "running", "")),
		childPermit(7, "ag1"),
		endTurn3,
		step{"sys", `{"event":"started","pid":43}`}, // no harness_exit before it
		step{"out", `{"jsonrpc":"2.0","id":"b-1","method":"initialize","params":{"protocolVersion":1}}`},
		step{"in", `{"jsonrpc":"2.0","id":"b-1","result":{"protocolVersion":1}}`},
		step{"out", `{"jsonrpc":"2.0","id":"b-2","method":"session/new","params":{"cwd":"/x","mcpServers":[]}}`},
		updOn("acp-2", `{"sessionUpdate":"session_info_update","title":"new title"}`),
		step{"in", `{"jsonrpc":"2.0","id":"b-2","result":{"sessionId":"acp-2"}}`},
	)
	s, rs := run(t, steps)
	n := len(handshake)
	if rs[n+2].Opened == nil || rs[n+2].Subagent == "" {
		t.Fatalf("setup: %+v", rs[n+2])
	}
	as := s.Subagents()
	if len(as) != 1 || as[0].Status != SubagentUnknown || as[0].EndedAt != int64(100+n+4) || as[0].Waiting != "" {
		t.Fatalf("subagents after a start without exit: %+v", as)
	}
	if s.Title != "new title" {
		t.Fatalf("the new process's session taken for a child: title %q", s.Title)
	}
}

// TestOpenCodeSpawnMerge: OpenCode announces a child before its start names
// the session, under a title the start's description does not match. The
// start then merges into the child instead of standing beside it.
func TestOpenCodeSpawnMerge(t *testing.T) {
	cu := func(typ, more string) step {
		return step{"in", `{"jsonrpc":"2.0","method":"opencode/session/child_update","params":{"rootSessionId":"acp-1","childSessionId":"ses_c","parentSessionId":"acp-1","depth":1,"title":"Run ls (@general)","type":"` + typ + `"` + more + `}}`}
	}
	steps := append(append([]step{}, handshake...),
		prompt3,
		upd(`{"sessionUpdate":"tool_call","toolCallId":"s1","title":"subagent","kind":"think","status":"pending"}`),
		cu("status", `,"status":"running"`),
		upd(`{"sessionUpdate":"tool_call_update","toolCallId":"s1","status":"completed","rawInput":{"agent":"general","description":"Run ls","prompt":"list"},"rawOutput":{"metadata":{"sessionID":"ses_c"}}}`),
		upd(`{"sessionUpdate":"tool_call_update","toolCallId":"s1","status":"completed","rawOutput":{"metadata":{"sessionID":"ses_c"}}}`), // again: no second subagent
		cu("update", `,"update":{"sessionUpdate":"tool_call","toolCallId":"x1","title":"shell","kind":"execute","status":"completed"}`),
		endTurn3,
		cu("status", `,"status":"completed"`),
	)
	s, _ := run(t, steps)
	as := s.Subagents()
	if len(as) != 1 || as[0].Session != "ses_c" || as[0].Status != SubagentDone || as[0].Prompt != "list" || as[0].Task != "Run ls" ||
		as[0].Type != "general" || as[0].Tools != 1 || !as[0].Tracked {
		t.Fatalf("one subagent expected: %+v", as)
	}
	id := as[0].ID
	if a := s.agentBySpawn("s1"); a == nil || a.ID != id {
		t.Fatalf("the start's tool call names %+v", a)
	}
	b := transcriptOf(steps)
	var starts []string
	for _, e := range b.Entries {
		if e.Kind == KindSubagent {
			starts = append(starts, e.ToolCallID+">"+e.Spawns+"/"+e.AgentStatus)
		}
	}
	if len(starts) == 0 || starts[0] != "s1>"+id+"/"+SubagentDone {
		t.Fatalf("start entries: %v", starts)
	}
	for _, alias := range []string{"s1", id} {
		if sub, ids, ok := b.SubagentTree(alias); !ok || sub.ID != id || !ids[id] {
			t.Fatalf("tree of %s: %+v %v %v", alias, sub, ids, ok)
		}
	}
}

// TestSubagentPaths: a subagent lists every file its own tool calls name
// (locations and diffs, reads and edits), once each in the order first
// named; a nested subagent's files are its own; RelPaths makes those in
// the workspace relative.
func TestSubagentPaths(t *testing.T) {
	parent := `,"_meta":{"claudeCode":{"parentToolUseId":"task1"}}`
	steps := append(append([]step{}, handshake...),
		prompt3,
		upd(subState("ag1", "Survey files", "running", "")),
		marker, endTurn3,
		updOn("ag1", `{"sessionUpdate":"tool_call","toolCallId":"r1","title":"Read b.go","kind":"read","status":"completed","locations":[{"path":"/w/b.go"}]`+parent+`}`),
		updOn("ag1", `{"sessionUpdate":"tool_call","toolCallId":"e1","title":"Edit a.go","kind":"edit","status":"pending","locations":[{"path":"/w/a.go","line":3}]`+parent+`}`),
		updOn("ag1", `{"sessionUpdate":"tool_call_update","toolCallId":"e1","status":"completed","content":[{"type":"diff","path":"/w/c.go","oldText":"a","newText":"b"}]}`),
		updOn("ag1", `{"sessionUpdate":"tool_call","toolCallId":"r2","title":"Read b.go","kind":"read","status":"completed","locations":[{"path":"/w/b.go"},{"path":"/etc/hosts"}]`+parent+`}`),
		updOn("ag1", subState("ag2", "Count lines", "running", "")),
		updOn("ag2", `{"sessionUpdate":"tool_call","toolCallId":"n1","title":"wc d.go","kind":"execute","status":"completed","locations":[{"path":"/w/d.go"}]}`),
		updOn("ag1", subState("ag2", "Count lines", "idle", "end_turn")),
		upd(subState("ag1", "Survey files", "idle", "end_turn")),
	)
	s, _ := run(t, steps)
	agents := s.Subagents()
	if len(agents) != 2 {
		t.Fatalf("subagents: %+v", agents)
	}
	top, nested := agents[0], agents[1]
	if got := strings.Join(top.Paths, " "); got != "/w/b.go /w/a.go /w/c.go /etc/hosts" {
		t.Fatalf("ag1's paths: %s", got)
	}
	if got := strings.Join(top.Files, " "); got != "/w/a.go /w/c.go" {
		t.Fatalf("ag1's files: %s", got)
	}
	if got := strings.Join(nested.Paths, " "); got != "/w/d.go" {
		t.Fatalf("ag2's paths: %s", got)
	}
	if sub, _, _ := transcriptOf(steps).SubagentTree("ag1"); strings.Join(sub.Paths, " ") != strings.Join(top.Paths, " ") {
		t.Fatalf("the tree's paths: %q", sub.Paths)
	}

	if got := strings.Join(RelPaths(top.Paths, "/w"), " "); got != "b.go a.go c.go /etc/hosts" {
		t.Fatalf("relative: %s", got)
	}
	// the workspace as given and with symlinks resolved: one file, once
	got := RelPaths([]string{"/private/w/x/a.go", "/w/x/a.go", "/w/x", "/w/xy/b.go", "rel/c.go"}, "/w/x", "/private/w/x")
	if strings.Join(got, " ") != "a.go . /w/xy/b.go rel/c.go" {
		t.Fatalf("relative to two roots: %q", got)
	}
	if RelPaths(nil, "/w") != nil {
		t.Fatal("no paths: nil")
	}
}

// TestSubagentCancellable: a subagent can be cancelled alone while its
// last subagent_update carries capabilities.cancel, not after its end;
// its request names its child session (OpenApproval.Session).
func TestSubagentCancellable(t *testing.T) {
	withCancel := func(state, reason, caps string) string {
		st := `{"state":"` + state + `"`
		if reason != "" {
			st += `,"stopReason":"` + reason + `"`
		}
		return `{"sessionUpdate":"subagent_update","sessionId":"ag1","title":"Survey files","capabilities":` + caps + `,"state":` + st + `}}`
	}
	steps := append(append([]step{}, handshake...), prompt3,
		upd(withCancel("running", "", `{"cancel":{}}`)),
		childPermit(0, "ag1"),
	)
	s, _ := run(t, steps)
	if a := s.Subagents()[0]; !a.Cancellable {
		t.Fatalf("running with capabilities.cancel: %+v", a)
	}
	for _, ap := range s.Approvals {
		if ap.Session != "ag1" || ap.SubagentID != "ag1" {
			t.Fatalf("the child's request: %+v", ap)
		}
	}
	s, _ = run(t, append(steps,
		step{"out", `{"jsonrpc":"2.0","method":"session/cancel","params":{"sessionId":"ag1"}}`},
		step{"out", `{"jsonrpc":"2.0","id":0,"result":{"outcome":{"outcome":"cancelled"}}}`},
		upd(withCancel("idle", "cancelled", `null`))))
	if a := s.Subagents()[0]; a.Cancellable || a.Status != SubagentCancelled || len(s.Approvals) != 0 || s.Status != Running {
		t.Fatalf("cancelled: %+v, %d approvals, %s", a, len(s.Approvals), s.Status)
	}
	// without the capability (an update that leaves it out) it cannot be
	s, _ = run(t, append(append([]step{}, handshake...), prompt3, upd(subState("ag1", "Survey files", "running", ""))))
	if s.Subagents()[0].Cancellable {
		t.Fatal("cancellable without capabilities.cancel")
	}
	// Claude names the capabilities only in the first update (adapter
	// 0.117.0): updates with the state alone keep them, also
	// when it goes on after an end
	stateOnly := func(state, reason string) step {
		st := `{"state":"` + state + `"`
		if reason != "" {
			st += `,"stopReason":"` + reason + `"`
		}
		return upd(`{"sessionUpdate":"subagent_update","sessionId":"ag1","state":` + st + `}}`)
	}
	first := append(append([]step{}, handshake...), prompt3, upd(withCancel("running", "", `{"cancel":{}}`)))
	for _, c := range []struct {
		name string
		more []step
		want bool
	}{
		{"waits", []step{stateOnly("requires_action", "")}, true},
		{"running again", []step{stateOnly("requires_action", ""), stateOnly("running", "")}, true},
		{"ended", []step{stateOnly("idle", "end_turn")}, false},
		{"woken after its end", []step{stateOnly("idle", "end_turn"), stateOnly("running", "")}, true},
	} {
		s, _ := run(t, append(append([]step{}, first...), c.more...))
		if got := s.Subagents()[0].Cancellable; got != c.want {
			t.Errorf("%s: cancellable %v, want %v", c.name, got, c.want)
		}
	}
}

// TestSubagentWokenReport: Claude wakes a background subagent again when
// a command it ran in the background finished (adapter 0.117.0): idle, running, idle. Its report is its last message at the
// second end, not the one at the first.
func TestSubagentWokenReport(t *testing.T) {
	const child = "ae13d8bfa6a9b"
	meta := `,"_meta":{"claudeCode":{"parentToolUseId":"toolu_01L"}}`
	say := func(id, text string) step {
		return updOn(child, `{"sessionUpdate":"agent_message_chunk","messageId":"`+id+`","content":{"type":"text","text":"`+text+`"}`+meta+`}`)
	}
	state := func(st, reason string) step {
		s := `{"state":"` + st + `"`
		if reason != "" {
			s += `,"stopReason":"` + reason + `"`
		}
		return upd(`{"sessionUpdate":"subagent_update","sessionId":"` + child + `","state":` + s + `}}`)
	}
	steps := append(append([]step{}, handshake...),
		prompt3,
		upd(`{"sessionUpdate":"subagent_update","sessionId":"`+child+`","title":"Run sleep","description":"general-purpose","capabilities":{"cancel":{}},"state":{"state":"running"}}`),
		say("msg_1", "The command runs in the background."),
		state("idle", "end_turn"),
	)
	s, _ := run(t, steps)
	if a := s.Subagents()[0]; a.Report != "The command runs in the background." || !a.Ended() {
		t.Fatalf("first end: %+v", a)
	}
	steps = append(steps, state("running", ""))
	s, _ = run(t, steps)
	if a := s.Subagents()[0]; a.Ended() || a.Status != SubagentRunning {
		t.Fatalf("woken: %+v", a)
	}
	s, _ = run(t, append(steps, say("msg_2", "A-done"), state("idle", "end_turn")))
	if a := s.Subagents()[0]; a.Report != "A-done" || a.Status != SubagentDone {
		t.Fatalf("second end: %+v", a)
	}
	// woken but silent: the report stays the last message it said
	s, _ = run(t, append(steps, state("idle", "end_turn")))
	if a := s.Subagents()[0]; a.Report != "The command runs in the background." {
		t.Fatalf("silent second end: %+v", a)
	}
}

// TestOpenCodeChildApproval: OpenCode's subagent asks with the agent's own
// session, its child named in _meta (docs/spikes/opencode.md); the
// request is the subagent's, after the turn, and opens no run of the
// agent's.
func TestOpenCodeChildApproval(t *testing.T) {
	cu := func(typ, more string) step {
		return step{"in", `{"jsonrpc":"2.0","method":"opencode/session/child_update","params":{"rootSessionId":"acp-1","childSessionId":"ses_c","parentSessionId":"acp-1","depth":1,"title":"Run ls","type":"` + typ + `"` + more + `}}`}
	}
	mark := `"_meta":{"opencode/child-session":{"id":"ses_c","parentID":"acp-1","depth":1,"title":"Run ls"}}`
	steps := append(append([]step{}, handshake...),
		prompt3,
		upd(`{"sessionUpdate":"tool_call","toolCallId":"s1","title":"subagent","kind":"think","status":"pending","rawInput":{"agent":"general","description":"Run ls","prompt":"list"}}`),
		cu("status", `,"status":"created"`),
		upd(`{"sessionUpdate":"tool_call_update","toolCallId":"s1","status":"completed","rawOutput":{"metadata":{"sessionID":"ses_c","status":"running"}}}`),
		endTurn3,
		cu("status", `,"status":"running"`),
		cu("update", `,"update":{"sessionUpdate":"tool_call","toolCallId":"ses_c:p1","title":"Run ls: ls","kind":"execute","status":"pending",`+mark+`}`),
		step{"in", `{"jsonrpc":"2.0","id":0,"method":"session/request_permission","params":{"sessionId":"acp-1","toolCall":{"toolCallId":"ses_c:p1","name":"shell","title":"ls","kind":"execute","status":"pending","rawInput":{"command":"ls","cwd":"/w"},` + mark + `},"options":[{"optionId":"once","name":"Allow once","kind":"allow_once"}]}}`},
	)
	s, rs := run(t, steps)
	perm := rs[len(rs)-1]
	if perm.Opened == nil || perm.Opened.SubagentID != "s1" || perm.Opened.Subagent != "Run ls" || perm.Opened.Session != "acp-1" || perm.Subagent != "s1" || perm.TurnChanged {
		t.Fatalf("the child's request: %+v / %+v", perm, perm.Opened)
	}
	if a := s.Subagents()[0]; a.Status != SubagentWaits || a.Waiting != perm.Opened.ID || s.TurnStartedAt != 0 || s.Status != NeedsApproval {
		t.Fatalf("while it asks: %+v, turn %d, %s", a, s.TurnStartedAt, s.Status)
	}
	s, _ = run(t, append(steps, step{"out", `{"jsonrpc":"2.0","id":0,"result":{"outcome":{"outcome":"selected","optionId":"once"}}}`},
		cu("update", `,"update":{"sessionUpdate":"tool_call_update","toolCallId":"ses_c:p1","status":"completed",`+mark+`}`),
		cu("status", `,"status":"completed"`)))
	if a := s.Subagents()[0]; a.Status != SubagentDone || s.Status != AwaitingInput {
		t.Fatalf("after the answer: %+v %s", a, s.Status)
	}
}

// TestAntigravityMCPApproval: Antigravity names every MCP tool
// call_mcp_tool and server and tool only in rawInput
// (docs/spikes/antigravity.md); a tool rule matches them in the neutral form.
func TestAntigravityMCPApproval(t *testing.T) {
	steps := append(append([]step{}, handshake...), prompt3,
		step{"in", `{"jsonrpc":"2.0","id":0,"method":"session/request_permission","params":{"sessionId":"acp-1","toolCall":{"sessionUpdate":"tool_call","toolCallId":"call_7","name":"call_mcp_tool","kind":"execute","status":"pending","title":"MCP Tool whoami","rawInput":{"Arguments":{},"ServerName":"echo","ToolName":"whoami"}},"options":[{"optionId":"allow","name":"Allow","kind":"allow_once"},{"optionId":"deny","name":"Deny","kind":"reject_once"}]}}`},
	)
	_, rs := run(t, steps)
	a := rs[len(rs)-1].Opened
	if a == nil || a.Title != "MCP Tool whoami" || a.Input.Tool != "echo.whoami" || a.Input.Kind != "execute" {
		t.Fatalf("approval: %+v", a)
	}
	in := a.Input
	in.ToolForm = config.MCPToolNeutral // Antigravity's form
	if d := Evaluate([]config.Policy{{Tool: "echo.whoami", Action: ActionAllow}}, in); d.Action != ActionAllow {
		t.Fatalf("the tool rule did not match: %+v", d)
	}
	if d := Evaluate([]config.Policy{{Tool: "echo.other", Action: ActionAllow}}, in); d.Action != ActionAsk {
		t.Fatalf("another tool's rule matched: %+v", d)
	}
}

// TestClaudeMCPApproval: Claude's request names the server in
// _meta.claudeCode.mcpServer and the arguments as the whole rawInput
// (docs/spikes/claude-code.md). The approval carries server.tool, and
// the detail is the arguments, empty for a tool without any (issue #48:
// the card showed "{}"); a tool rule matches a hyphenated server.
func TestClaudeMCPApproval(t *testing.T) {
	ask := func(name, server, raw string) step {
		return step{"in", `{"jsonrpc":"2.0","id":0,"method":"session/request_permission","params":{"sessionId":"acp-1","toolCall":{"toolCallId":"toolu_1","name":"` + name +
			`","status":"pending","rawInput":` + raw + `,"title":"t","kind":"other","content":[],"_meta":{"claudeCode":{"toolName":"` + name +
			`","mcpServer":{"name":"` + server + `","source":"dynamic"}}}},"options":[{"optionId":"allow-once","name":"Yes","kind":"allow_once"},{"optionId":"reject","name":"No","kind":"reject_once"}]}}`}
	}
	for _, c := range []struct {
		name, server, raw, mcp, detail, tool string
	}{
		{"mcp__sulky__harnesses", "sulky", `{}`, "sulky.harnesses", "", "sulky.harnesses"},
		{"mcp__claude-artifacts__delete_artifact", "claude-artifacts", `{"slug":"s1","artifact_title":"Plan"}`,
			"claude-artifacts.delete_artifact", `{"slug":"s1","artifact_title":"Plan"}`, "claude-artifacts.delete_artifact"},
		// The path argument no longer stands in for the whole call.
		{"mcp__my_tools__echo", "my tools", `{"path":"a.txt"}`, "my tools.echo", `{"path":"a.txt"}`, "my_tools.echo"},
	} {
		_, rs := run(t, append(append([]step{}, handshake...), prompt3, ask(c.name, c.server, c.raw)))
		a := rs[len(rs)-1].Opened
		if a == nil || a.MCP != c.mcp || a.Detail != c.detail || a.Input.Tool != c.tool {
			t.Fatalf("%s: approval %+v", c.name, a)
		}
		in := a.Input
		in.ToolForm = cmp.Or(in.ToolForm, "mcp__{server}__{tool}") // as the supervisor does
		if d := Evaluate([]config.Policy{{Tool: c.mcp, Action: ActionAllow}}, in); d.Action != ActionAllow {
			t.Fatalf("%s: the tool rule did not match: %+v", c.name, d)
		}
	}
}

// TestCodexMCPApproval: Codex asks for an MCP tool with a request that
// names only the tool call's id; title, input and the tool's name come
// from the tool call before it (docs/spikes/codex.md), so a
// tool rule matches.
func TestCodexMCPApproval(t *testing.T) {
	steps := append(append([]step{}, handshake...), prompt3,
		upd(`{"sessionUpdate":"tool_call","toolCallId":"exec-1","kind":"execute","title":"echo: whoami","status":"in_progress","rawInput":{"server":"echo","tool":"whoami","arguments":{"pr":7,"q":"a  b"}},"_meta":{"is_mcp_tool_call":true}}`),
		step{"in", `{"jsonrpc":"2.0","id":0,"method":"session/request_permission","params":{"sessionId":"acp-1","toolCall":{"toolCallId":"exec-1","kind":"execute","status":"pending"},"_meta":{"is_mcp_tool_approval":true},"options":[{"optionId":"allow_once","name":"Allow","kind":"allow_once"}]}}`},
	)
	_, rs := run(t, steps)
	a := rs[len(rs)-1].Opened
	if a == nil || a.Title != "echo: whoami" || a.Input.Tool != "echo.whoami" || a.Input.Kind != "execute" || a.MCP != "echo.whoami" || a.Detail != `{"pr":7,"q":"a b"}` {
		t.Fatalf("approval: %+v", a)
	}
	// its transcript entry names the call, the arguments on the next line
	tb := NewTranscript("sess1")
	for i, st := range steps {
		tb.Add(eventlog.Envelope{Seq: int64(i + 1), Dir: st.dir, Frame: json.RawMessage(st.frame)})
	}
	if last := tb.Entries[len(tb.Entries)-1]; last.Kind != KindPermission || last.MCP != "echo.whoami" || last.Text != "echo: whoami\n"+`{"pr":7,"q":"a b"}` {
		t.Fatalf("transcript entry: %+v", last)
	}
	// no arguments: no detail
	_, rs0 := run(t, append(append([]step{}, handshake...), prompt3,
		upd(`{"sessionUpdate":"tool_call","toolCallId":"exec-1","kind":"execute","title":"echo: whoami","status":"in_progress","rawInput":{"server":"echo","tool":"whoami","arguments":{}},"_meta":{"is_mcp_tool_call":true}}`),
		steps[len(steps)-1]))
	if a0 := rs0[len(rs0)-1].Opened; a0 == nil || a0.MCP != "echo.whoami" || a0.Detail != "" || a0.ToolKind != "execute" {
		t.Fatalf("empty arguments: %+v", a0)
	}
	in := a.Input
	in.ToolForm = config.MCPToolNeutral // Codex' form
	if d := Evaluate([]config.Policy{{Tool: "echo.whoami", Action: ActionAllow}}, in); d.Action != ActionAllow {
		t.Fatalf("the tool rule did not match: %+v", d)
	}
	if d := Evaluate([]config.Policy{{Tool: "echo.other", Action: ActionAllow}}, in); d.Action != ActionAsk {
		t.Fatalf("another tool's rule matched: %+v", d)
	}
	// a finished tool call is forgotten: a request for it stays as it came
	late := append(append([]step{}, steps[:len(steps)-1]...),
		upd(`{"sessionUpdate":"tool_call_update","toolCallId":"exec-1","status":"completed"}`), steps[len(steps)-1])
	_, rs = run(t, late)
	if a := rs[len(rs)-1].Opened; a == nil || a.Title != "" || a.Input.Tool != "" {
		t.Fatalf("after its end: %+v", a)
	}
}
