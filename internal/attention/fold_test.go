package attention

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/eventlog"
)

type step struct {
	dir   string
	frame string
}

func run(t *testing.T, steps []step) (*State, []Result) {
	t.Helper()
	s := New("sess1", 1)
	var rs []Result
	for i, st := range steps {
		rs = append(rs, s.Fold(eventlog.Envelope{Seq: int64(i + 1), TS: int64(100 + i), Dir: st.dir, Frame: json.RawMessage(st.frame)}))
	}
	return s, rs
}

var handshake = []step{
	{"sys", `{"event":"started","pid":42}`},
	{"out", `{"jsonrpc":"2.0","id":"b-1","method":"initialize","params":{"protocolVersion":1}}`},
	{"in", `{"jsonrpc":"2.0","id":"b-1","result":{"protocolVersion":1,"agentInfo":{"name":"fake","version":"9.9"}}}`},
	{"out", `{"jsonrpc":"2.0","id":"b-2","method":"session/new","params":{"cwd":"/x","mcpServers":[]}}`},
	{"in", `{"jsonrpc":"2.0","id":"b-2","result":{"sessionId":"acp-1"}}`},
}

func TestHandshakeAndTurn(t *testing.T) {
	steps := append(append([]step{}, handshake...),
		step{"out", `{"jsonrpc":"2.0","id":"b-3","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[{"type":"text","text":"hi"}]}}`},
		step{"in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"line one\nline two"}}}}`},
		step{"in", `{"jsonrpc":"2.0","id":"b-3","result":{"stopReason":"end_turn"}}`},
	)
	s, rs := run(t, steps)
	if s.PID != 42 || s.AdapterVersion != "9.9" || s.ACPSessionID != "acp-1" {
		t.Fatalf("handshake info: %+v", s)
	}
	if rs[4].StatusChanged != true || rs[5].Index.Kind != KindPrompt {
		t.Fatalf("unexpected results: %+v", rs)
	}
	if s.Status != AwaitingInput || s.Since != 107 {
		t.Fatalf("status=%s since=%d", s.Status, s.Since)
	}
	if s.Summary != "line two" {
		t.Fatalf("summary=%q", s.Summary)
	}
}

func TestPermissionLifecycle(t *testing.T) {
	steps := append(append([]step{}, handshake...),
		step{"out", `{"jsonrpc":"2.0","id":"b-3","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[]}}`},
		step{"in", `{"jsonrpc":"2.0","id":0,"method":"session/request_permission","params":{"sessionId":"acp-1","toolCall":{"toolCallId":"t1","kind":"execute","title":"Run ls","rawInput":{"command":"ls -la"}},"options":[{"optionId":"allow-once","name":"Yes","kind":"allow_once"},{"optionId":"reject","name":"No","kind":"reject_once"}]}}`},
	)
	s, rs := run(t, steps)
	if s.Status != NeedsApproval || len(s.Approvals) != 1 {
		t.Fatalf("status=%s approvals=%d", s.Status, len(s.Approvals))
	}
	op := rs[len(rs)-1].Opened
	if op == nil || op.ID != "sess1:7" || op.Detail != "ls -la" || op.ToolKind != "execute" {
		t.Fatalf("opened=%+v", op)
	}
	r := s.Fold(eventlog.Envelope{Seq: 8, TS: 200, Dir: "out", Frame: json.RawMessage(`{"jsonrpc":"2.0","id":0,"result":{"outcome":{"outcome":"selected","optionId":"allow-once"}}}`)})
	if s.Status != Running || r.Closed["sess1:7"] != "allow_once" {
		t.Fatalf("after decision: status=%s closed=%v", s.Status, r.Closed)
	}
}

func TestRateLimitAndError(t *testing.T) {
	base := append(append([]step{}, handshake...),
		step{"out", `{"jsonrpc":"2.0","id":"b-3","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[]}}`})
	rateLimit := step{"in", `{"jsonrpc":"2.0","id":"b-3","error":{"code":-32603,"message":"Internal error","data":{"errorKind":"rate_limit","rateLimit":{"resetsAt":1}}}}`}
	s, _ := run(t, append(append([]step{}, base...), rateLimit))
	if s.Status != RateLimited || s.RateLimitResetsAt != 1 {
		t.Fatalf("want rate_limited until 1, got %s %d", s.Status, s.RateLimitResetsAt)
	}
	// The reset time lives only while rate limited: the next prompt clears it.
	s, _ = run(t, append(append([]step{}, base...), rateLimit,
		step{"out", `{"jsonrpc":"2.0","id":"b-4","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[]}}`}))
	if s.Status != Running || s.RateLimitResetsAt != 0 {
		t.Fatalf("after the next prompt: %s %d", s.Status, s.RateLimitResetsAt)
	}
	s, _ = run(t, append(append([]step{}, base...),
		step{"in", `{"jsonrpc":"2.0","id":"b-3","error":{"code":-32603,"message":"boom","data":{"errorKind":"server_error"}}}`}))
	if s.Status != Error || s.LastError != "boom" {
		t.Fatalf("want error, got %s %q", s.Status, s.LastError)
	}
}

// TestSystemErrorTurn: Codex reports a failed turn on the side
// (threadStatus systemError) and answers the prompt with end_turn; the
// turn ends as an error with the last line of the agent's text, in
// either order, and the next prompt clears it.
func TestSystemErrorTurn(t *testing.T) {
	prompt := func(id string) step {
		return step{"out", `{"jsonrpc":"2.0","id":"` + id + `","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[]}}`}
	}
	answer := func(id string) step {
		return step{"in", `{"jsonrpc":"2.0","id":"` + id + `","result":{"stopReason":"end_turn"}}`}
	}
	text := func(t string) step {
		return upd(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"` + t + `"}}`)
	}
	sysErr := upd(`{"sessionUpdate":"session_info_update","_meta":{"codex":{"threadStatus":{"type":"systemError"}}}}`)
	active := upd(`{"sessionUpdate":"session_info_update","_meta":{"codex":{"threadStatus":{"type":"active","activeFlags":[]}}}}`)
	const want = "The 'gpt-5.5' model is not supported when using Codex with a ChatGPT account."

	// As codex-acp 2.13.0 sends it.
	seen := append(append([]step{}, handshake...), prompt("b-3"),
		text(`Warning: Model metadata for gpt-5.5 not found.\n\n`), active, sysErr, text(want+`\n\n`), answer("b-3"))
	s, _ := run(t, seen)
	if s.Status != Error || s.LastError != want || s.LastErrorMessage != nil {
		t.Fatalf("before the answer: %s %q", s.Status, s.LastError)
	}
	// The next prompt clears it and, answered alone, ends normally.
	s, _ = run(t, append(append([]step{}, seen...), prompt("b-4"), text("hello"), answer("b-4")))
	if s.Status != AwaitingInput || s.LastError != "" {
		t.Fatalf("next prompt: %s %q", s.Status, s.LastError)
	}

	// After the answer.
	s, _ = run(t, append(append([]step{}, handshake...), prompt("b-3"), text(want), answer("b-3"), sysErr))
	if s.Status != Error || s.LastError != want {
		t.Fatalf("after the answer: %s %q", s.Status, s.LastError)
	}
	// Without text sulky says it itself; a limit in the text is a rate limit.
	s, _ = run(t, append(append([]step{}, handshake...), prompt("b-3"), sysErr, answer("b-3")))
	if s.Status != Error || s.LastError != "the agent reported a system error" {
		t.Fatalf("no text: %s %q", s.Status, s.LastError)
	}
	s, _ = run(t, append(append([]step{}, handshake...), prompt("b-3"), sysErr, text("You've hit your usage limit."), answer("b-3")))
	if s.Status != RateLimited {
		t.Fatalf("limit: %s %q", s.Status, s.LastError)
	}
	// Other statuses change nothing.
	s, _ = run(t, append(append([]step{}, handshake...), prompt("b-3"), active, text("fine"), answer("b-3")))
	if s.Status != AwaitingInput || s.LastError != "" {
		t.Fatalf("active: %s %q", s.Status, s.LastError)
	}
}

func TestExit(t *testing.T) {
	code := `{"event":"harness_exit","code":3}`
	s, _ := run(t, append(append([]step{}, handshake...), step{"sys", code}))
	if s.Status != Error || !s.Ended || *s.ExitCode != 3 {
		t.Fatalf("crash: %+v", s)
	}
	s, _ = run(t, append(append([]step{}, handshake...), step{"sys", `{"event":"terminate_requested"}`}, step{"sys", `{"event":"harness_exit","code":0}`}))
	if s.Status != Stopped {
		t.Fatalf("stop: %s", s.Status)
	}
}

func TestReplayIdempotent(t *testing.T) {
	s, _ := run(t, handshake)
	r := s.Fold(eventlog.Envelope{Seq: 3, Dir: "sys", Frame: json.RawMessage(`{"event":"harness_exit","code":1}`)})
	if r.StatusChanged || s.Ended {
		t.Fatal("old seq must be ignored")
	}
}

func TestNewEpochAndReplay(t *testing.T) {
	steps := append(append([]step{}, handshake...),
		step{"sys", `{"event":"terminate_requested"}`},
		step{"sys", `{"event":"harness_exit","code":0}`},
		step{"sys", `{"event":"started","pid":43}`},
		step{"out", `{"jsonrpc":"2.0","id":"c-1","method":"initialize","params":{}}`},
		step{"in", `{"jsonrpc":"2.0","id":"c-1","result":{"protocolVersion":1}}`},
		step{"out", `{"jsonrpc":"2.0","id":"c-2","method":"session/load","params":{"sessionId":"acp-1"}}`},
		step{"in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"old answer"}}}}`},
		step{"in", `{"jsonrpc":"2.0","id":"c-2","result":{}}`},
	)
	s, rs := run(t, steps)
	if rs[7].Index.Kind != KindSystem || s.Ended || s.PID != 43 || s.ExitCode != nil {
		t.Fatalf("epoch not reset: %+v", s)
	}
	if rs[11].Index.Kind != KindReplay || s.Summary == "old answer" {
		t.Fatalf("replay must not update summary: kind=%s summary=%q", rs[11].Index.Kind, s.Summary)
	}
	if s.Status != AwaitingInput || s.ACPSessionID != "acp-1" {
		t.Fatalf("status=%s acp=%s", s.Status, s.ACPSessionID)
	}
}

// TestStartedWithoutExitStartsNewEpoch: a shim that died mid-turn (killed,
// a crash, a power loss) logged no harness_exit. The next process's
// started ends the dead one as an exit would: its turn ends, its approvals
// close, its prompt is no longer open, so the reclaimed session takes a
// prompt and no request id of the dead process is answered to the new one.
func TestStartedWithoutExitStartsNewEpoch(t *testing.T) {
	reclaim := []step{
		{"sys", `{"event":"started","pid":43}`}, // no harness_exit before it
		{"out", `{"jsonrpc":"2.0","id":"c-1","method":"initialize","params":{"protocolVersion":1}}`},
		{"in", `{"jsonrpc":"2.0","id":"c-1","result":{"protocolVersion":1}}`},
		{"out", `{"jsonrpc":"2.0","id":"c-2","method":"session/load","params":{"sessionId":"acp-1"}}`},
		{"in", `{"jsonrpc":"2.0","id":"c-2","result":{}}`},
	}
	permit := step{"in", `{"jsonrpc":"2.0","id":0,"method":"session/request_permission","params":{"sessionId":"acp-1","toolCall":{"toolCallId":"t1","kind":"execute","title":"Run ls","rawInput":{"command":"ls"}},"options":[{"optionId":"allow-once","name":"Yes","kind":"allow_once"}]}}`}
	question := step{"in", `{"jsonrpc":"2.0","id":1,"method":"fs/read_text_file","params":{"sessionId":"acp-1","path":"/x/a"}}`}
	for _, c := range []struct {
		name string
		mid  []step
	}{
		{"running", nil},
		{"needs approval", []step{permit, question}},
	} {
		t.Run(c.name, func(t *testing.T) {
			before := append(append(append([]step{}, handshake...), prompt3), c.mid...)
			s, _ := run(t, before)
			if !s.PromptOpen() || s.TurnStartedAt == 0 {
				t.Fatalf("setup: status=%s prompt open=%v", s.Status, s.PromptOpen())
			}
			steps := append(append([]step{}, before...), reclaim...)
			s, rs := run(t, steps)
			if s.Status != AwaitingInput || s.PromptOpen() || s.Busy() || s.Ended {
				t.Fatalf("after the reclaim: status=%s prompt open=%v busy=%v ended=%v", s.Status, s.PromptOpen(), s.Busy(), s.Ended)
			}
			if len(s.Approvals) != 0 || len(s.Unanswered) != 0 || len(s.Declines) != 0 || s.TurnStartedAt != 0 {
				t.Fatalf("the dead process's requests carried over: approvals %v, unanswered %v, declines %v, turn %d",
					s.Approvals, s.Unanswered, s.Declines, s.TurnStartedAt)
			}
			r := rs[len(before)]
			if r.Turn == nil || r.Turn.StartedAt != int64(100+len(handshake)) {
				t.Fatalf("the started did not end the dead process's turn: %+v", r.Turn)
			}
			if c.mid != nil {
				approval := fmt.Sprintf("sess1:%d", len(handshake)+2)
				if r.Closed[approval] != "cancelled" {
					t.Fatalf("approval %s not closed by the started: %v", approval, r.Closed)
				}
			}
			if s.PID != 43 {
				t.Fatalf("pid %d", s.PID)
			}
		})
	}
}

// TestResume: a session/resume reopens the session like a load; history
// that comes despite it is replay all the same. A failed resume does not
// fail the session: the supervisor goes on with session/load.
func TestResume(t *testing.T) {
	restart := append(append([]step{}, handshake...),
		step{"sys", `{"event":"terminate_requested"}`},
		step{"sys", `{"event":"harness_exit","code":0}`},
		step{"sys", `{"event":"started","pid":43}`},
		step{"out", `{"jsonrpc":"2.0","id":"c-1","method":"initialize","params":{}}`},
		step{"in", `{"jsonrpc":"2.0","id":"c-1","result":{"protocolVersion":1}}`},
	)
	s, rs := run(t, append(append([]step{}, restart...),
		step{"out", `{"jsonrpc":"2.0","id":"c-2","method":"session/resume","params":{"sessionId":"acp-1"}}`},
		step{"in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"old answer"}}}}`},
		step{"in", `{"jsonrpc":"2.0","id":"c-2","result":{"configOptions":[]}}`},
	))
	if rs[len(rs)-2].Index.Kind != KindReplay || s.Summary == "old answer" {
		t.Fatalf("history during a resume must count as replay: kind=%s summary=%q", rs[len(rs)-2].Index.Kind, s.Summary)
	}
	if s.Status != AwaitingInput || s.ACPSessionID != "acp-1" || s.LastError != "" {
		t.Fatalf("after resume: status=%s acp=%s err=%q", s.Status, s.ACPSessionID, s.LastError)
	}

	s, _ = run(t, append(append([]step{}, restart...),
		step{"out", `{"jsonrpc":"2.0","id":"c-2","method":"session/resume","params":{"sessionId":"acp-1"}}`},
		step{"in", `{"jsonrpc":"2.0","id":"c-2","error":{"code":-32002,"message":"Resource not found"}}`},
		step{"out", `{"jsonrpc":"2.0","id":"c-3","method":"session/load","params":{"sessionId":"acp-1"}}`},
		step{"in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"old answer"}}}}`},
		step{"in", `{"jsonrpc":"2.0","id":"c-3","result":{}}`},
	))
	if s.Status != AwaitingInput || s.LastError != "" || s.Summary == "old answer" {
		t.Fatalf("after a failed resume and a load: status=%s err=%q summary=%q", s.Status, s.LastError, s.Summary)
	}
}

type item struct {
	st    string
	since int64
}

func (i item) InboxState() string { return i.st }
func (i item) InboxSince() int64  { return i.since }

func TestRollupAndInboxOrder(t *testing.T) {
	if r := Rollup([]string{Running, AwaitingInput, Stopped}); r != AwaitingInput {
		t.Fatal(r)
	}
	if r := Rollup([]string{Running, NeedsApproval, Error}); r != NeedsApproval {
		t.Fatal(r)
	}
	if l := CountLabel([]string{Running, Running, Running, NeedsApproval, AwaitingInput, Stopped}); l != "3 running · 1 approval · 1 waiting" {
		t.Fatal(l)
	}
	items := []item{{AwaitingInput, 5}, {NeedsApproval, 9}, {AwaitingInput, 1}, {Error, 3}}
	SortInbox(items)
	if items[0].st != NeedsApproval || items[1].st != Error || items[2].since != 1 || items[3].since != 5 {
		t.Fatalf("%v", items)
	}
}

func TestTranscript(t *testing.T) {
	steps := append(append([]step{}, handshake...),
		step{"out", `{"jsonrpc":"2.0","id":"b-3","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[{"type":"text","text":"line one\nline two"}]}}`},
		step{"in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Hel"}}}}`},
		step{"in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"lo\nworld"}}}}`},
		step{"in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"tool_call","toolCallId":"t","title":"Run ls"}}}`},
		step{"in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"tool_call_update","toolCallId":"t","status":"completed"}}}`},
		step{"in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"done"}}}}`},
		step{"in", `{"jsonrpc":"2.0","id":"b-3","result":{"stopReason":"end_turn"}}`},
	)
	b := NewTranscript("sess1")
	for i, st := range steps {
		b.Add(eventlog.Envelope{Seq: int64(i + 1), Dir: st.dir, Frame: json.RawMessage(st.frame)})
	}
	var got []string
	for _, e := range b.Entries {
		got = append(got, e.Kind+"="+e.Text)
	}
	want := []string{"system=harness started (pid 42)", "prompt=line one\nline two", "message=Hello\nworld", "tool_call=Run ls", "message=done", "turn_end=end_turn"}
	if len(got) != len(want) {
		t.Fatalf("got %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("entry %d: got %q want %q", i, got[i], want[i])
		}
	}
}

func TestErrorIsLimit(t *testing.T) {
	for _, c := range []struct {
		err  string
		want bool
	}{
		{`{"code":-32603,"message":"x","data":{"errorKind":"rate_limit"}}`, true},
		{`{"code":-32603,"message":"x","data":{"errorKind":"usage_limit"}}`, true},
		{`{"code":-32603,"message":"x","data":{"rateLimit":{"resetsAt":1}}}`, true},
		{`{"code":-32603,"message":"x","data":{"rateLimit":null}}`, false},
		// message only, as OpenCode passes provider errors on
		{`{"code":-32603,"message":"AI_APICallError: Rate limit reached for requests"}`, true},
		{`{"code":-32603,"message":"{\"type\":\"error\",\"error\":{\"type\":\"rate_limit_error\"}}"}`, true},
		{`{"code":-32603,"message":"429 Too Many Requests"}`, true},
		{`{"code":-32603,"message":"You have reached your usage limit"}`, true},
		{`{"code":-32603,"message":"Overloaded"}`, false},
		{`{"code":-32603,"message":"file not found"}`, false},
	} {
		var e acp.Error
		if err := json.Unmarshal([]byte(c.err), &e); err != nil {
			t.Fatal(err)
		}
		if got := e.IsLimit(); got != c.want {
			t.Errorf("%s: %v, want %v", c.err, got, c.want)
		}
	}
	if (*acp.Error)(nil).IsLimit() {
		t.Error("nil is no limit error")
	}
}

// TestLimitOfEveryHarness: a limit makes the session rate limited with
// the harness's own words, whatever shape the harness reports it in.
func TestLimitOfEveryHarness(t *testing.T) {
	const usage = "You’ve hit your usage limit. Upgrade to Pro (https://chatgpt.com/explore/pro), visit https://chatgpt.com/settings/usage to purchase more credits or try again at 4:15 PM."
	prompt := step{"out", `{"jsonrpc":"2.0","id":"b-3","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[]}}`}
	sysErr := upd(`{"sessionUpdate":"session_info_update","_meta":{"codex":{"threadStatus":{"type":"systemError"}}}}`)
	text := func(t string) step {
		return upd(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"` + t + `"}}`)
	}

	// Codex's usage limit, in the order codex-acp 2.13.0 sent it: a
	// subagent fails, the thread errs, the text, then an error answer
	// that says only "Internal error" outside its data.
	s, rs := run(t, append(append([]step{}, handshake...), prompt,
		upd(`{"sessionUpdate":"subagent_update","sessionId":"acp-1:subagent:c1","state":{"state":"idle","stopReason":"error","error":{"code":-32603,"message":"`+usage+`"}}}`),
		sysErr, text(usage+`\n\n`),
		step{"in", `{"jsonrpc":"2.0","id":"b-3","error":{"code":-32603,"message":"Internal error","data":{"message":"` + usage + `","codexErrorInfo":"usageLimitExceeded"}}}`}))
	if s.Status != RateLimited || s.LastError != usage || s.RateLimitResetsAt != 0 {
		t.Fatalf("codex usage limit: %s %q %d", s.Status, s.LastError, s.RateLimitResetsAt)
	}
	if last := rs[len(rs)-1].Index; last.Kind != KindError || last.Summary != oneLine(usage, 200) {
		t.Fatalf("codex error entry: %+v", last)
	}

	// Codex's 429: retried on the side, then given up with text that
	// does not say "limit" and an ordinary end_turn.
	s, _ = run(t, append(append([]step{}, handshake...), prompt,
		upd(`{"sessionUpdate":"session_info_update","_meta":{"codex":{"error":{"message":"stream disconnected","codexErrorInfo":{"responseStreamDisconnected":{"httpStatusCode":429}},"turnId":"t1","willRetry":true}}}}`),
		sysErr, text(`stream disconnected before completion`),
		step{"in", `{"jsonrpc":"2.0","id":"b-3","result":{"stopReason":"end_turn"}}`}))
	if s.Status != RateLimited || s.LastError != "stream disconnected before completion" {
		t.Fatalf("codex 429: %s %q", s.Status, s.LastError)
	}
	// …and the next turn's failure is no limit on that account.
	s, _ = run(t, append(append([]step{}, handshake...), prompt,
		upd(`{"sessionUpdate":"session_info_update","_meta":{"codex":{"error":{"message":"x","codexErrorInfo":"rateLimitExceeded","turnId":"t1","willRetry":true}}}}`),
		step{"in", `{"jsonrpc":"2.0","id":"b-3","result":{"stopReason":"end_turn"}}`},
		step{"out", `{"jsonrpc":"2.0","id":"b-4","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[]}}`},
		sysErr, text(`model not supported`),
		step{"in", `{"jsonrpc":"2.0","id":"b-4","result":{"stopReason":"end_turn"}}`}))
	if s.Status != Error {
		t.Fatalf("a later failure: %s %q", s.Status, s.LastError)
	}

	// OpenCode gives a delay; it counts from when the error arrived (here
	// at 0.1 s) and rounds up, so the reset is never early.
	s, _ = run(t, append(append([]step{}, handshake...), prompt,
		step{"in", `{"jsonrpc":"2.0","id":"b-3","error":{"code":-32603,"message":"Internal error: Rate limited","data":{"service":"session","errorName":"provider.rate-limit","retryAfterMs":60000}}}`}))
	if s.Status != RateLimited || s.LastError != "Rate limited" || s.RateLimitResetsAt != 61 {
		t.Fatalf("opencode: %s %q %d", s.Status, s.LastError, s.RateLimitResetsAt)
	}

	// A limit can already strike when the session starts.
	s, _ = run(t, append(append([]step{}, handshake[:4]...),
		step{"in", `{"jsonrpc":"2.0","id":"b-2","error":{"code":-32603,"message":"Internal error","data":{"message":"` + usage + `","codexErrorInfo":"usageLimitExceeded"}}}`}))
	if s.Status != RateLimited || s.LastError != "session/new: "+usage {
		t.Fatalf("session/new: %s %q", s.Status, s.LastError)
	}
}

// An omitted version stays empty and an omitted protocol defaults to 1.
// Reclaim starts a new epoch with the new shim’s metadata.
func TestShimVersionPerEpoch(t *testing.T) {
	s, _ := run(t, append(append([]step{}, handshake...),
		step{"sys", `{"event":"terminate_requested"}`},
		step{"sys", `{"event":"harness_exit","code":0}`}))
	if s.ShimVersion != "" || s.ShimProtocol != 1 {
		t.Fatalf("old shim: version %q protocol %d", s.ShimVersion, s.ShimProtocol)
	}
	r := s.Fold(eventlog.Envelope{Seq: 8, TS: 300, Dir: "sys", Frame: json.RawMessage(`{"event":"started","pid":44,"shim":"v1.1.0","protocol":2}`)})
	if !r.InfoChanged || s.ShimVersion != "v1.1.0" || s.ShimProtocol != 2 || s.PID != 44 {
		t.Fatalf("new shim: %+v", s)
	}
}

// Options come from session/new, the answer to set_config_option (the
// whole list, or the value asked for when the answer has none), the
// agent's own config_option_update and current_mode_update, also during
// session/load; a new process epoch starts without them.
func TestOptions(t *testing.T) {
	opts := func(model, mode, effort string) string {
		return `[{"id":"model","category":"model","type":"select","currentValue":"` + model + `","options":[{"value":"haiku","name":"Haiku"},{"value":"sonnet","name":"Sonnet"}]},` +
			`{"id":"mode","category":"mode","type":"select","currentValue":"` + mode + `","options":[{"value":"default"},{"value":"plan"},{"value":"auto"}]},` +
			`{"id":"effort","category":"thought_level","type":"select","currentValue":"` + effort + `"}]`
	}
	update := func(u string) step {
		return step{"in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":` + u + `}}`}
	}
	value := func(s *State, category string) string {
		o, _ := s.Option(category)
		return o.Value()
	}
	steps := []step{
		{"sys", `{"event":"started","pid":42}`},
		{"out", `{"jsonrpc":"2.0","id":"b-2","method":"session/new","params":{"cwd":"/x","mcpServers":[]}}`},
		{"in", `{"jsonrpc":"2.0","id":"b-2","result":{"sessionId":"acp-1","configOptions":` + opts("haiku", "auto", "high") + `}}`},
		// effort=low also moves the model (as Claude's adapter does)
		{"out", `{"jsonrpc":"2.0","id":"b-3","method":"session/set_config_option","params":{"sessionId":"acp-1","configId":"effort","value":"low"}}`},
		{"in", `{"jsonrpc":"2.0","id":"b-3","result":{"configOptions":` + opts("sonnet", "auto", "low") + `}}`},
		// an answer without a list: the value asked for applies
		{"out", `{"jsonrpc":"2.0","id":"b-4","method":"session/set_config_option","params":{"sessionId":"acp-1","configId":"mode","value":"plan"}}`},
		{"in", `{"jsonrpc":"2.0","id":"b-4","result":{}}`},
		// a refused change changes nothing
		{"out", `{"jsonrpc":"2.0","id":"b-5","method":"session/set_config_option","params":{"sessionId":"acp-1","configId":"mode","value":"bogus"}}`},
		{"in", `{"jsonrpc":"2.0","id":"b-5","error":{"code":-32602,"message":"invalid value"}}`},
		// the agent switches by itself
		update(`{"sessionUpdate":"current_mode_update","currentModeId":"default"}`),
		update(`{"sessionUpdate":"config_option_update","configOptions":` + opts("haiku", "default", "low") + `}`),
		update(`{"sessionUpdate":"current_mode_update","currentModeId":"default"}`), // no change
	}
	s, rs := run(t, steps)
	want := []bool{false, false, true, false, true, false, true, false, false, true, true, false}
	for i, w := range want {
		if rs[i].OptionsChanged != w {
			t.Errorf("step %d (%s): OptionsChanged %v, want %v", i, steps[i].frame[:min(60, len(steps[i].frame))], rs[i].OptionsChanged, w)
		}
	}
	if value(s, "model") != "haiku" || value(s, "mode") != "default" || value(s, "thought_level") != "low" || len(s.Options) != 3 {
		t.Fatalf("options: %+v", s.Options)
	}
	if o, _ := s.Option("model"); len(o.Values()) != 2 || o.Values()[1].Name != "Sonnet" {
		t.Fatalf("model values: %+v", o.Values())
	}

	// A new epoch forgets them until the agent reports again, then a
	// config_option_update during session/load counts.
	s.Fold(eventlog.Envelope{Seq: 20, TS: 300, Dir: "sys", Frame: json.RawMessage(`{"event":"harness_exit","code":0}`)})
	r := s.Fold(eventlog.Envelope{Seq: 21, TS: 301, Dir: "sys", Frame: json.RawMessage(`{"event":"started","pid":43}`)})
	if !r.OptionsChanged || s.Options != nil {
		t.Fatalf("new epoch keeps options: %+v", s.Options)
	}
	s.Fold(eventlog.Envelope{Seq: 22, TS: 302, Dir: "out", Frame: json.RawMessage(`{"jsonrpc":"2.0","id":"c-1","method":"session/load","params":{"sessionId":"acp-1"}}`)})
	s.Fold(eventlog.Envelope{Seq: 23, TS: 303, Dir: "in", Frame: json.RawMessage(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"config_option_update","configOptions":` + opts("sonnet", "plan", "max") + `}}}`)})
	if value(s, "mode") != "plan" || value(s, "thought_level") != "max" {
		t.Fatalf("update during load: %+v", s.Options)
	}
}

// TestOptionsByAgent: a change the agent makes by itself is marked as
// the agent's; a change sulky asked for is not, even when the agent reports
// it with current_mode_update before it answers, and an echo after the
// answer keeps the mark as it was.
func TestOptionsByAgent(t *testing.T) {
	opts := func(mode string) string {
		return `[{"id":"mode","category":"mode","type":"select","currentValue":"` + mode + `","options":[{"value":"default"},{"value":"plan"},{"value":"auto"}]}]`
	}
	steps := []step{
		{"sys", `{"event":"started","pid":42}`},
		{"out", `{"jsonrpc":"2.0","id":"b-2","method":"session/new","params":{"cwd":"/x","mcpServers":[]}}`},
		{"in", `{"jsonrpc":"2.0","id":"b-2","result":{"sessionId":"acp-1","configOptions":` + opts("plan") + `}}`},
		// the agent leaves plan mode by itself
		upd(`{"sessionUpdate":"current_mode_update","currentModeId":"default"}`),
		// a person sets it: reported before the answer, then echoed
		{"out", `{"jsonrpc":"2.0","id":"b-3","method":"session/set_config_option","params":{"sessionId":"acp-1","configId":"mode","value":"auto"}}`},
		upd(`{"sessionUpdate":"current_mode_update","currentModeId":"auto"}`),
		{"in", `{"jsonrpc":"2.0","id":"b-3","result":{"configOptions":` + opts("auto") + `}}`},
		upd(`{"sessionUpdate":"current_mode_update","currentModeId":"auto"}`),
		// the agent again, through config_option_update
		upd(`{"sessionUpdate":"config_option_update","configOptions":` + opts("default") + `}`),
	}
	want := []bool{false, false, false, true, true, false, false, false, true}
	s := New("sess1", 1)
	for i, st := range steps {
		s.Fold(eventlog.Envelope{Seq: int64(i + 1), TS: int64(100 + i), Dir: st.dir, Frame: json.RawMessage(st.frame)})
		if s.OptionsByAgent != want[i] {
			t.Errorf("step %d (%s): OptionsByAgent %v, want %v", i, st.frame[:min(70, len(st.frame))], s.OptionsByAgent, want[i])
		}
	}
	// A new epoch forgets it.
	s.Fold(eventlog.Envelope{Seq: 20, TS: 300, Dir: "sys", Frame: json.RawMessage(`{"event":"harness_exit","code":0}`)})
	s.Fold(eventlog.Envelope{Seq: 21, TS: 301, Dir: "sys", Frame: json.RawMessage(`{"event":"started","pid":43}`)})
	if s.OptionsByAgent {
		t.Fatal("a new epoch keeps the agent's mark")
	}
}

func upd(u string) step {
	return step{"in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":` + u + `}}`}
}

// TestSelfStartedRun: Claude works after the turn when a background
// subagent finishes, without a prompt, and closes the run with a
// usage_update naming its origin. An approval in such a run must not leave
// the session running for good.
func TestSelfStartedRun(t *testing.T) {
	spawn := `{"sessionUpdate":"tool_call","toolCallId":"task1","title":"Task","kind":"think","status":"pending","_meta":{"claudeCode":{"toolName":"Agent"}}}`
	steps := append(append([]step{}, handshake...),
		step{"out", `{"jsonrpc":"2.0","id":"b-3","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[]}}`},
		upd(spawn),
		upd(`{"sessionUpdate":"tool_call_update","toolCallId":"task1","rawInput":{"description":"List files","prompt":"run ls"},"title":"List files","_meta":{"claudeCode":{"toolName":"Agent"}}}`),
		upd(`{"sessionUpdate":"usage_update","used":1,"_meta":{"_claude/origin":{"kind":"human"}}}`), // inside the prompt: ignored
		step{"in", `{"jsonrpc":"2.0","id":"b-3","result":{"stopReason":"end_turn"}}`},
		// after the turn: the subagent's call, then its approval
		upd(`{"sessionUpdate":"tool_call","toolCallId":"c1","title":"ls","kind":"execute","_meta":{"claudeCode":{"toolName":"Bash","parentToolUseId":"task1"}}}`),
		step{"in", `{"jsonrpc":"2.0","id":0,"method":"session/request_permission","params":{"sessionId":"acp-1","toolCall":{"toolCallId":"c2","kind":"edit","title":"Write sub.txt","_meta":{"claudeCode":{"toolName":"Write","parentToolUseId":"task1"}}},"options":[{"optionId":"allow-once","name":"Yes","kind":"allow_once"}]}}`},
		step{"out", `{"jsonrpc":"2.0","id":0,"result":{"outcome":{"outcome":"selected","optionId":"allow-once"}}}`},
		upd(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"The subagent finished."}}`),
		upd(`{"sessionUpdate":"usage_update","used":2,"_meta":{"_claude/origin":{"kind":"task-notification","producer":"session-task"}}}`),
	)
	s := New("sess1", 1)
	var states []string
	var rs []Result
	for i, st := range steps {
		r := s.Fold(eventlog.Envelope{Seq: int64(i + 1), TS: int64(100 + i), Dir: st.dir, Frame: json.RawMessage(st.frame)})
		rs = append(rs, r)
		states = append(states, s.Status)
	}
	n := len(handshake)
	want := map[int]string{n + 4: AwaitingInput, n + 5: Running, n + 6: NeedsApproval, n + 7: Running, n + 9: AwaitingInput}
	for i, st := range want {
		if states[i] != st {
			t.Fatalf("after step %d: %s, want %s (all: %v)", i, states[i], st, states)
		}
	}
	if !rs[n+1].Spawn || rs[n+1].Index.Kind != KindSubagent || rs[n+2].Spawned != "List files" {
		t.Fatalf("spawn: %+v %+v", rs[n+1], rs[n+2])
	}
	if rs[n+5].Parent != "task1" || rs[n+5].ToolKind != "execute" || rs[n+6].Opened == nil || rs[n+6].Opened.Subagent != "List files" || rs[n+6].ToolKind != "edit" {
		t.Fatalf("subagent call and approval: %+v %+v", rs[n+5], rs[n+6].Opened)
	}
	if rs[n+9].Index.Kind != KindTurnEnd || s.Summary != "The subagent finished." {
		t.Fatalf("end of the self-started run: %+v %q", rs[n+9].Index, s.Summary)
	}

	b := NewTranscript("sess1")
	for i, st := range steps {
		b.Add(eventlog.Envelope{Seq: int64(i + 1), Dir: st.dir, Frame: json.RawMessage(st.frame)})
	}
	var got []string
	for _, e := range b.Entries {
		got = append(got, e.Kind+"="+e.Text+"|"+e.ToolCallID+"<"+e.Parent)
	}
	wantT := []string{"system=harness started (pid 42)|<", "prompt=|<", "subagent=List files|task1<", "turn_end=end_turn|<",
		"tool_call=ls|c1<task1", "permission=Write sub.txt|c2<task1", "decision=allow_once: Write sub.txt|<task1", "message=The subagent finished.|<", "turn_end=self-started|<"}
	if strings.Join(got, "\n") != strings.Join(wantT, "\n") {
		t.Fatalf("transcript:\n%s", strings.Join(got, "\n"))
	}
}

// TestOpenCodeSubagent: OpenCode's subagent calls name the subagent's
// session and description, not the start; they are linked by description.
func TestOpenCodeSubagent(t *testing.T) {
	steps := append(append([]step{}, handshake...),
		step{"out", `{"jsonrpc":"2.0","id":"b-3","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[]}}`},
		upd(`{"sessionUpdate":"tool_call","toolCallId":"s1","title":"subagent","kind":"think","status":"pending"}`),
		upd(`{"sessionUpdate":"tool_call_update","toolCallId":"s1","title":"subagent","kind":"think","status":"in_progress","rawInput":{"agent":"general","description":"Run ls","prompt":"…"}}`),
		upd(`{"sessionUpdate":"tool_call","toolCallId":"x1","title":"Run ls: shell","kind":"execute","_meta":{"opencode/child-session":{"id":"ses_child","parentID":"acp-1","depth":1,"title":"Run ls"}}}`),
		upd(`{"sessionUpdate":"tool_call_update","toolCallId":"x1","status":"completed","_meta":{"opencode/child-session":{"id":"ses_child","parentID":"acp-1","depth":1,"title":"Run ls"}}}`),
	)
	_, rs := run(t, steps)
	n := len(handshake)
	if rs[n+2].Spawned != "Run ls" || rs[n+3].Parent != "s1" || rs[n+4].Parent != "s1" {
		t.Fatalf("results: %+v / %+v / %+v", rs[n+2], rs[n+3], rs[n+4])
	}
}

// states folds steps and returns the status after each.
func states(steps []step) []string {
	s := New("sess1", 1)
	var out []string
	for i, st := range steps {
		s.Fold(eventlog.Envelope{Seq: int64(i + 1), TS: int64(100 + i), Dir: st.dir, Frame: json.RawMessage(st.frame)})
		out = append(out, s.Status)
	}
	return out
}

var (
	prompt3   = step{"out", `{"jsonrpc":"2.0","id":"b-3","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[]}}`}
	endTurn3  = step{"in", `{"jsonrpc":"2.0","id":"b-3","result":{"stopReason":"end_turn"}}`}
	marker    = upd(`{"sessionUpdate":"usage_update","used":1,"_meta":{"_claude/origin":{"kind":"human"}}}`)
	taskEnd   = upd(`{"sessionUpdate":"usage_update","used":2,"_meta":{"_claude/origin":{"kind":"task-notification"}}}`)
	chunkLate = upd(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"more"}}`)
	subPermit = step{"in", `{"jsonrpc":"2.0","id":0,"method":"session/request_permission","params":{"sessionId":"acp-1","toolCall":{"toolCallId":"c2","kind":"edit","title":"Write x","_meta":{"claudeCode":{"parentToolUseId":"task1"}}},"options":[{"optionId":"allow-once","name":"Yes","kind":"allow_once"}]}}`}
	allow0    = step{"out", `{"jsonrpc":"2.0","id":0,"result":{"outcome":{"outcome":"selected","optionId":"allow-once"}}}`}
)

// TestNoRunWithoutMarker: an agent that never marks the end of its runs
// (OpenCode) cannot open one: a late update after the turn leaves the
// session waiting. Late updates of earlier tool calls never count as new
// work.
func TestNoRunWithoutMarker(t *testing.T) {
	st := states(append(append([]step{}, handshake...), prompt3, endTurn3, chunkLate))
	if got := st[len(st)-1]; got != AwaitingInput {
		t.Fatalf("without run marks a late chunk must not start a run: %s", got)
	}
	st = states(append(append([]step{}, handshake...), prompt3, marker, endTurn3,
		upd(`{"sessionUpdate":"tool_call_update","toolCallId":"t9","status":"cancelled"}`)))
	if got := st[len(st)-1]; got != AwaitingInput {
		t.Fatalf("a late tool_call_update must not start a run: %s", got)
	}
}

// TestCancelEndsSelfRun: cancelling work nobody prompted ends it.
func TestCancelEndsSelfRun(t *testing.T) {
	st := states(append(append([]step{}, handshake...), prompt3, marker, endTurn3, chunkLate,
		step{"out", `{"jsonrpc":"2.0","method":"session/cancel","params":{"sessionId":"acp-1"}}`}))
	n := len(st)
	if st[n-2] != Running || st[n-1] != AwaitingInput {
		t.Fatalf("states: %v", st[n-2:])
	}
}

// TestChildCancelKeepsRun: cancelling one subagent (session/cancel naming
// its child session) ends neither the agent's own run nor its turn: Claude
// answers the cancel itself and goes on (docs/spikes/claude-code.md).
func TestChildCancelKeepsRun(t *testing.T) {
	cancelChild := step{"out", `{"jsonrpc":"2.0","method":"session/cancel","params":{"sessionId":"ag1"}}`}
	s, rs := run(t, append(append([]step{}, handshake...), prompt3, upd(subState("ag1", "Survey files", "running", "")), marker, endTurn3, chunkLate, cancelChild))
	if !s.selfRun || s.Status != Running || s.TurnStartedAt == 0 || rs[len(rs)-1].Turn != nil {
		t.Fatalf("a child's cancel ended the self-started run: %s self=%v turn=%d", s.Status, s.selfRun, s.TurnStartedAt)
	}
	// in a prompted turn too
	s, _ = run(t, append(append([]step{}, handshake...), prompt3, upd(subState("ag1", "Survey files", "running", "")), cancelChild))
	if s.Status != Running || !s.PromptOpen() || s.TurnStartedAt == 0 {
		t.Fatalf("a child's cancel touched the turn: %s", s.Status)
	}
}

// TestBackgroundApproval: a background subagent's approval survives the
// end of the turn; decided outside any run, the session waits again. A run
// that closes while such an approval is open does not leave the session
// running once it is decided.
func TestBackgroundApproval(t *testing.T) {
	spawn := upd(`{"sessionUpdate":"tool_call","toolCallId":"task1","title":"Task","kind":"think","_meta":{"claudeCode":{"toolName":"Agent"}}}`)
	st := states(append(append([]step{}, handshake...), prompt3, spawn, subPermit, marker, endTurn3, allow0))
	n := len(st)
	if st[n-2] != NeedsApproval || st[n-1] != AwaitingInput {
		t.Fatalf("approval over the turn end: %v", st[n-3:])
	}
	// self run → approval → the run's mark → decision
	st = states(append(append([]step{}, handshake...), prompt3, spawn, marker, endTurn3, chunkLate, subPermit, taskEnd, allow0))
	n = len(st)
	if st[n-4] != Running || st[n-3] != NeedsApproval || st[n-2] != NeedsApproval || st[n-1] != AwaitingInput {
		t.Fatalf("approval across the run's end: %v", st[n-4:])
	}
	// a cancelled turn takes the subagent's request along
	s, _ := run(t, append(append([]step{}, handshake...), prompt3, spawn, subPermit,
		step{"in", `{"jsonrpc":"2.0","id":"b-3","result":{"stopReason":"cancelled"}}`}))
	if len(s.Approvals) != 0 || s.Status != AwaitingInput {
		t.Fatalf("cancelled turn: %s %d", s.Status, len(s.Approvals))
	}
	// a cancelled turn closes a plain request too, and the result says so
	s, rs := run(t, append(append([]step{}, handshake...), prompt3,
		step{"in", `{"jsonrpc":"2.0","id":5,"method":"session/request_permission","params":{"sessionId":"acp-1","toolCall":{"toolCallId":"t1"},"options":[]}}`},
		step{"in", `{"jsonrpc":"2.0","id":"b-3","result":{"stopReason":"cancelled"}}`}))
	if s.Status != AwaitingInput || len(s.Approvals) != 0 || rs[len(rs)-1].Closed["sess1:7"] != "cancelled" {
		t.Fatalf("status=%s approvals=%v closed=%v", s.Status, s.Approvals, rs[len(rs)-1].Closed)
	}
}

// TestAgentReports: prompt capabilities, commands, usage and title are
// folded; a new process forgets capabilities and commands (the agent sends
// them again) but keeps title and usage until new ones come.
func TestAgentReports(t *testing.T) {
	steps := []step{
		{"sys", `{"event":"started","pid":42}`},
		{"out", `{"jsonrpc":"2.0","id":"b-1","method":"initialize","params":{"protocolVersion":1}}`},
		{"in", `{"jsonrpc":"2.0","id":"b-1","result":{"protocolVersion":1,"agentCapabilities":{"promptCapabilities":{"image":true,"embeddedContext":true}}}}`},
		upd(`{"sessionUpdate":"available_commands_update","availableCommands":[{"name":"compact","description":"c"},{"name":"review","input":{"hint":"what"}}]}`),
		upd(`{"sessionUpdate":"session_info_update","title":"Fix the tax"}`),
		upd(`{"sessionUpdate":"usage_update","used":34000,"size":1000000,"cost":{"amount":0.4,"currency":"USD"}}`),
		upd(`{"sessionUpdate":"usage_update","used":34000,"size":1000000,"cost":{"amount":0.4,"currency":"USD"}}`),
		{"out", `{"jsonrpc":"2.0","id":"b-2","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[{"type":"text","text":"look"},{"type":"image","mimeType":"image/png","data":"AAAA","uri":"file:///tmp/Screen%20Shot.png"},{"type":"resource_link","uri":"file:///w/a.md","name":"a.md"}]}}`},
	}
	s, rs := run(t, steps)
	if !s.PromptCaps.Image || !s.PromptCaps.EmbeddedContext {
		t.Fatalf("caps: %+v", s.PromptCaps)
	}
	if len(s.Commands) != 2 || s.Commands[1].Hint != "what" || !rs[3].CommandsChanged {
		t.Fatalf("commands: %+v", s.Commands)
	}
	if s.Title != "Fix the tax" || s.ContextUsed != 34000 || s.Cost == nil || s.Cost.Amount != 0.4 || !rs[4].ReportChanged || !rs[5].ReportChanged || rs[6].ReportChanged {
		t.Fatalf("report: %+v %+v", s, rs[4:7])
	}
	if got := strings.Join(rs[7].Attachments, ","); got != "Screen Shot.png,a.md" || rs[7].Index.Summary != "look" {
		t.Fatalf("prompt attachments: %q %q", got, rs[7].Index.Summary)
	}
	s.Fold(eventlog.Envelope{Seq: 98, TS: 199, Dir: "sys", Frame: json.RawMessage(`{"event":"harness_exit","code":0}`)})
	s.Fold(eventlog.Envelope{Seq: 99, TS: 200, Dir: "sys", Frame: json.RawMessage(`{"event":"started","pid":43}`)})
	if s.PromptCaps.Image || len(s.Commands) != 0 || s.Title != "Fix the tax" || s.ContextUsed != 34000 {
		t.Fatalf("after a new epoch: %+v", s)
	}
}

// TestEntryFiles: the files of a tool call come from its locations and its
// diff content, also in later updates, and from a permission request.
func TestEntryFiles(t *testing.T) {
	steps := append(append([]step{}, handshake...),
		step{"out", `{"jsonrpc":"2.0","id":"b-3","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[]}}`},
		upd(`{"sessionUpdate":"tool_call","toolCallId":"e1","title":"Edit a.go","kind":"edit","status":"pending","locations":[{"path":"/w/a.go","line":3}]}`),
		upd(`{"sessionUpdate":"tool_call_update","toolCallId":"e1","status":"completed","content":[{"type":"diff","path":"/w/a.go","oldText":"x","newText":"y"},{"type":"diff","path":"/w/b.go","newText":"z"},{"type":"content","content":{"type":"text","text":"done"}}]}`),
		step{"in", `{"jsonrpc":"2.0","id":0,"method":"session/request_permission","params":{"sessionId":"acp-1","toolCall":{"toolCallId":"e2","title":"Write c.go","kind":"edit","locations":[{"path":"/w/c.go"}]},"options":[{"optionId":"y","name":"Yes","kind":"allow_once"}]}}`},
		upd(`{"sessionUpdate":"tool_call","toolCallId":"r1","title":"Read","kind":"read","locations":"bad"}`),
	)
	b := NewTranscript("sess1")
	for i, st := range steps {
		b.Add(eventlog.Envelope{Seq: int64(i + 1), Dir: st.dir, Frame: json.RawMessage(st.frame)})
	}
	got := map[string]string{}
	for _, e := range b.Entries {
		got[e.ToolCallID+"/"+e.Kind] = fmt.Sprint(e.Files)
	}
	want := map[string]string{"e1/tool_call": "[{/w/a.go 3} {/w/b.go 0}]", "e2/permission": "[{/w/c.go 0}]", "r1/tool_call": "[]"}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s: %s, want %s (all: %v)", k, got[k], w, got)
		}
	}
}

// TestTurnFacts: a turn's start stays through an approval; tool calls and
// the files of edits are counted per turn; a run the agent starts itself
// is a turn of its own; the transcript keeps each call's last status and
// one point per finished turn with the context reported around its end.
func TestTurnFacts(t *testing.T) {
	steps := append(append([]step{}, handshake...),
		step{"out", `{"jsonrpc":"2.0","id":"b-3","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[]}}`},
		upd(`{"sessionUpdate":"tool_call","toolCallId":"e1","title":"Edit a","kind":"edit","status":"pending","locations":[{"path":"/w/a.go"}]}`),
		step{"in", `{"jsonrpc":"2.0","id":0,"method":"session/request_permission","params":{"sessionId":"acp-1","toolCall":{"toolCallId":"e1","kind":"edit","title":"Edit a"},"options":[{"optionId":"y","name":"Yes","kind":"allow_once"}]}}`},
		step{"out", `{"jsonrpc":"2.0","id":0,"result":{"outcome":{"outcome":"selected","optionId":"y"}}}`},
		upd(`{"sessionUpdate":"tool_call_update","toolCallId":"e1","status":"completed","locations":[{"path":"/w/a.go"},{"path":"/w/b.go"}]}`),
		upd(`{"sessionUpdate":"tool_call","toolCallId":"r1","title":"Read c","kind":"read","status":"in_progress","locations":[{"path":"/w/c.go"}]}`),
		upd(`{"sessionUpdate":"tool_call_update","toolCallId":"r1","status":"failed"}`),
		upd(`{"sessionUpdate":"usage_update","used":500,"size":1000}`),
		step{"in", `{"jsonrpc":"2.0","id":"b-3","result":{"stopReason":"end_turn"}}`},
		upd(`{"sessionUpdate":"usage_update","used":600,"size":1000,"cost":{"amount":0.5,"currency":"USD"}}`),
	)
	s := New("sess1", 1)
	var starts []int64
	var rs []Result
	for i, st := range steps {
		rs = append(rs, s.Fold(eventlog.Envelope{Seq: int64(i + 1), TS: int64(100 + i), Dir: st.dir, Frame: json.RawMessage(st.frame)}))
		starts = append(starts, s.TurnStartedAt)
	}
	n := len(handshake)
	if starts[n] != int64(100+n) || starts[n+3] != starts[n] || starts[n+8] != 0 || !rs[n].TurnChanged || !rs[n+8].TurnChanged {
		t.Fatalf("turn start: %v", starts)
	}
	if rs[n+1].ToolStatus != "pending" || rs[n+6].ToolStatus != "failed" {
		t.Fatalf("tool status: %q %q", rs[n+1].ToolStatus, rs[n+6].ToolStatus)
	}
	if s.TurnTools != 2 || s.TurnFiles != 2 || rs[n+8].Turn == nil || rs[n+8].Turn.Files != 2 || rs[n+8].Turn.StartedAt != int64(100+n) {
		t.Fatalf("counts: tools %d files %d turn %+v", s.TurnTools, s.TurnFiles, rs[n+8].Turn)
	}

	b := NewTranscript("sess1")
	for i, st := range steps {
		b.Add(eventlog.Envelope{Seq: int64(i + 1), TS: int64(100 + i), Dir: st.dir, Frame: json.RawMessage(st.frame)})
	}
	var status []string
	for _, e := range b.Entries {
		if e.Kind == KindToolCall {
			status = append(status, e.ToolCallID+"="+e.ToolStatus)
		}
	}
	if strings.Join(status, ",") != "e1=completed,r1=failed" {
		t.Fatalf("entry status: %v", status)
	}
	if len(b.Turns) != 1 || b.Turns[0].ContextUsed != 600 || b.Turns[0].Cost != 0.5 || b.Turns[0].Files != 2 || b.Turns[0].Tools != 2 || b.Report != nil {
		t.Fatalf("turns: %+v report %+v", b.Turns, b.Report)
	}

	// a builder that starts after the turn end takes the report for the
	// turn before it
	late := NewTranscript("sess1")
	late.Add(eventlog.Envelope{Seq: 99, Dir: "in", Frame: json.RawMessage(steps[len(steps)-1].frame)})
	if late.Report == nil || late.Report.ContextUsed != 600 || len(late.Turns) != 0 {
		t.Fatalf("late report: %+v", late.Report)
	}
}

// TestFilesSeen: a read or edit tool call reports its files when it
// completes (the paths may come with the start or the update), also
// outside a turn (a background subagent reads after the turn that started
// it); a failed call, another kind and a session/load replay report
// none.
func TestFilesSeen(t *testing.T) {
	steps := append(append([]step{}, handshake...),
		upd(`{"sessionUpdate":"tool_call","toolCallId":"r0","title":"Read z","kind":"read","status":"completed","locations":[{"path":"/w/z.go"}]}`),
		step{"out", `{"jsonrpc":"2.0","id":"b-3","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[]}}`},
		upd(`{"sessionUpdate":"tool_call","toolCallId":"r1","title":"Read a","kind":"read","status":"pending","locations":[{"path":"/w/a.go"}]}`),
		upd(`{"sessionUpdate":"tool_call_update","toolCallId":"r1","status":"completed"}`),
		upd(`{"sessionUpdate":"tool_call","toolCallId":"e1","title":"Edit b","kind":"edit","status":"in_progress"}`),
		upd(`{"sessionUpdate":"tool_call_update","toolCallId":"e1","status":"completed","content":[{"type":"diff","path":"/w/b.go","oldText":"a","newText":"b"}]}`),
		upd(`{"sessionUpdate":"tool_call","toolCallId":"r2","title":"Read c","kind":"read","status":"pending","locations":[{"path":"/w/c.go"}]}`),
		upd(`{"sessionUpdate":"tool_call_update","toolCallId":"r2","status":"failed"}`),
		upd(`{"sessionUpdate":"tool_call","toolCallId":"x1","title":"ls","kind":"execute","status":"completed","locations":[{"path":"/w/d.go"}]}`),
		step{"in", `{"jsonrpc":"2.0","id":"b-3","result":{"stopReason":"end_turn"}}`},
		// a session/load replays history: none of it counts
		step{"out", `{"jsonrpc":"2.0","id":"b-4","method":"session/load","params":{"sessionId":"acp-1"}}`},
		upd(`{"sessionUpdate":"tool_call","toolCallId":"h1","title":"Read h","kind":"read","status":"completed","locations":[{"path":"/w/h.go"}]}`),
		step{"in", `{"jsonrpc":"2.0","id":"b-4","result":{}}`},
	)
	_, rs := run(t, steps)
	var got []string
	for _, r := range rs {
		for _, f := range r.FilesSeen {
			got = append(got, r.SeenKind+":"+f)
		}
	}
	if strings.Join(got, " ") != "read:/w/z.go read:/w/a.go edit:/w/b.go" {
		t.Fatalf("files seen: %v", got)
	}
}

// TestWriterCalls: a tool call that can change files reports its start
// (its first frame, or the permission request that comes before it) and
// its end; reads, a call without a kind and a session/load replay report
// nothing. OpenWriters lists the calls still open.
func TestWriterCalls(t *testing.T) {
	steps := append(append([]step{}, handshake...),
		step{"out", `{"jsonrpc":"2.0","id":"b-3","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[]}}`},
		upd(`{"sessionUpdate":"tool_call","toolCallId":"x1","title":"make","kind":"execute","status":"pending"}`),
		upd(`{"sessionUpdate":"tool_call_update","toolCallId":"x1","status":"in_progress"}`),
		upd(`{"sessionUpdate":"tool_call_update","toolCallId":"x1","status":"completed"}`),
		step{"in", `{"jsonrpc":"2.0","id":0,"method":"session/request_permission","params":{"sessionId":"acp-1","toolCall":{"toolCallId":"x2","kind":"execute","title":"rm a"},"options":[{"optionId":"allow-once","name":"Yes","kind":"allow_once"}]}}`},
		upd(`{"sessionUpdate":"tool_call","toolCallId":"x2","title":"rm a","kind":"execute","status":"in_progress"}`),
		upd(`{"sessionUpdate":"tool_call_update","toolCallId":"x2","status":"failed"}`),
		upd(`{"sessionUpdate":"tool_call","toolCallId":"e1","title":"Edit b","kind":"edit","status":"completed"}`),
		upd(`{"sessionUpdate":"tool_call","toolCallId":"r1","title":"Read c","kind":"read","status":"pending"}`),
		upd(`{"sessionUpdate":"tool_call_update","toolCallId":"u1","status":"completed"}`),
		upd(`{"sessionUpdate":"tool_call","toolCallId":"x3","title":"sleep","kind":"execute","status":"pending"}`),
		step{"out", `{"jsonrpc":"2.0","id":"b-4","method":"session/load","params":{"sessionId":"acp-1"}}`},
		upd(`{"sessionUpdate":"tool_call","toolCallId":"h1","title":"old","kind":"execute","status":"pending"}`),
		step{"in", `{"jsonrpc":"2.0","id":"b-4","result":{}}`},
	)
	s, rs := run(t, steps)
	var got []string
	for _, r := range rs {
		if w := r.Writer; w != nil {
			got = append(got, fmt.Sprintf("%s:%s:%v:%v", w.ID, w.Kind, w.Start, w.End))
		}
	}
	want := "x1:execute:true:false x1:execute:false:true x2:execute:true:false x2:execute:false:true e1:edit:true:true x3:execute:true:false"
	if strings.Join(got, " ") != want {
		t.Fatalf("writers:\n got %v\nwant %v", got, want)
	}
	if open := s.OpenWriters(); len(open) != 1 || open[0] != (WriterCall{ID: "x3", Kind: "execute"}) {
		t.Fatalf("open writers: %+v", open)
	}
}

// TestFoldPlan: the checklist comes as the legacy plan or as a plan_update
// of type items (keyed by planId); a markdown plan_update leaves it,
// plan_removed of its planId clears it, of another plan does not, and a
// subagent's plan never counts.
func TestFoldPlan(t *testing.T) {
	plan := func(s *State) string {
		var b []string
		for _, e := range s.Plan {
			b = append(b, e.Content+"/"+e.Status)
		}
		return strings.Join(b, " ")
	}
	cases := []struct {
		name    string
		updates []string
		want    string
		changes int
	}{
		{"legacy", []string{
			`{"sessionUpdate":"plan","entries":[{"content":"a","priority":"high","status":"pending"}]}`,
			`{"sessionUpdate":"plan","entries":[{"content":"a","priority":"high","status":"completed"}]}`,
		}, "a/completed", 2},
		{"items", []string{
			`{"sessionUpdate":"plan_update","plan":{"type":"items","planId":"plan","entries":[{"content":"a","status":"pending","priority":"medium"},{"content":"b","status":"pending","priority":"medium"}]}}`,
			`{"sessionUpdate":"plan_update","plan":{"type":"items","planId":"plan","entries":[{"content":"a","status":"pending","priority":"medium"},{"content":"b","status":"pending","priority":"medium"}]}}`,
		}, "a/pending b/pending", 1},
		{"markdown leaves the checklist", []string{
			`{"sessionUpdate":"plan_update","plan":{"type":"items","planId":"plan","entries":[{"content":"a","status":"in_progress"}]}}`,
			`{"sessionUpdate":"plan_update","plan":{"type":"markdown","planId":"plan-mode","content":"# Rename"}}`,
		}, "a/in_progress", 2}, // the second change is the markdown plan's (TestFoldPlanMarkdown)
		{"removed", []string{
			`{"sessionUpdate":"plan_update","plan":{"type":"items","planId":"plan","entries":[{"content":"a","status":"completed"}]}}`,
			`{"sessionUpdate":"plan_removed","planId":"plan"}`,
		}, "", 2},
		{"another plan removed", []string{
			`{"sessionUpdate":"plan_update","plan":{"type":"items","planId":"plan","entries":[{"content":"a","status":"completed"}]}}`,
			`{"sessionUpdate":"plan_removed","planId":"plan-mode"}`,
		}, "a/completed", 1},
		{"legacy removed", []string{
			`{"sessionUpdate":"plan","entries":[{"content":"a"}]}`,
			`{"sessionUpdate":"plan_removed","planId":"plan"}`,
		}, "", 2},
		{"subagent", []string{
			`{"sessionUpdate":"plan_update","plan":{"type":"items","planId":"plan","entries":[{"content":"a"}]},"_meta":{"claudeCode":{"parentToolUseId":"t1"}}}`,
		}, "", 0},
		// Antigravity: update_steps tool calls, each with the whole list,
		// the call and its completing update alike (agy 1.6.6).
		{"antigravity steps", []string{
			`{"sessionUpdate":"tool_call","toolCallId":"c1","name":"update_steps","kind":"other","title":"Run update_steps","status":"in_progress","rawInput":{"steps":[{"status":"in_progress","title":"a"},{"status":"pending","title":"b"}]}}`,
			`{"sessionUpdate":"tool_call_update","toolCallId":"c1","name":"update_steps","kind":"other","title":"Run update_steps","status":"completed","rawInput":{"steps":[{"status":"in_progress","title":"a"},{"status":"pending","title":"b"}]}}`,
			`{"sessionUpdate":"tool_call","toolCallId":"c2","name":"update_steps","kind":"other","title":"Run update_steps","status":"in_progress","rawInput":{"steps":[{"status":"done","title":"a"},{"status":"in_progress","title":"b"}]}}`,
		}, "a/completed b/in_progress", 2},
		{"antigravity steps emptied", []string{
			`{"sessionUpdate":"tool_call","toolCallId":"c1","name":"update_steps","status":"in_progress","rawInput":{"steps":[{"status":"pending","title":"a"}]}}`,
			`{"sessionUpdate":"tool_call","toolCallId":"c2","name":"update_steps","status":"in_progress","rawInput":{"steps":[]}}`,
		}, "", 2},
		{"another tool with steps", []string{
			`{"sessionUpdate":"tool_call","toolCallId":"c1","name":"write_file","status":"in_progress","rawInput":{"steps":[{"status":"pending","title":"a"}]}}`,
		}, "", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			steps := append(append([]step{}, handshake...),
				step{"out", `{"jsonrpc":"2.0","id":"b-3","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[]}}`})
			for _, u := range c.updates {
				steps = append(steps, upd(u))
			}
			s, rs := run(t, steps)
			n := 0
			for _, r := range rs {
				if r.PlanChanged {
					n++
				}
			}
			if plan(s) != c.want || n != c.changes {
				t.Fatalf("plan %q with %d changes, want %q with %d", plan(s), n, c.want, c.changes)
			}
		})
	}
}

// TestFoldPlanMarkdown: Claude's plan mode asks to leave the plan with a
// switch_mode request carrying it as markdown, then (approved) sends it as
// a markdown plan_update: kept as PlanMarkdown, beside a checklist of the
// same turn, through a turn without a plan, cleared by a later turn's
// checklist or by plan_removed of its planId; a subagent's never counts.
func TestFoldPlanMarkdown(t *testing.T) {
	prompt := func(id string) step {
		return step{"out", `{"jsonrpc":"2.0","id":"` + id + `","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[]}}`}
	}
	end := func(id string) step {
		return step{"in", `{"jsonrpc":"2.0","id":"` + id + `","result":{"stopReason":"end_turn"}}`}
	}
	ask := func(meta string) step {
		return step{"in", `{"jsonrpc":"2.0","id":7,"method":"session/request_permission","params":{"sessionId":"acp-1","toolCall":{"toolCallId":"p1","kind":"switch_mode","title":"Approve Plan","rawInput":{"plan":"# Write hi\n\n1. write"}` + meta + `},"options":[{"optionId":"y","name":"Yes","kind":"allow_once"}]}}`}
	}
	answer := step{"out", `{"jsonrpc":"2.0","id":7,"result":{"outcome":{"outcome":"selected","optionId":"y"}}}`}
	items := upd(`{"sessionUpdate":"plan_update","plan":{"type":"items","planId":"plan","entries":[{"content":"a","status":"pending"}]}}`)
	md := upd(`{"sessionUpdate":"plan_update","plan":{"type":"markdown","planId":"plan-mode","content":"# Write hi\n\n1. write"}}`)

	base := append(append([]step{}, handshake...), prompt("b-3"), ask(""))
	s, rs := run(t, base)
	if s.PlanMarkdown != "# Write hi\n\n1. write" || !rs[len(rs)-1].PlanChanged {
		t.Fatalf("from the request: %q", s.PlanMarkdown)
	}
	// the approval names the plan, never its rawInput (issue #8)
	if op := rs[len(rs)-1].Opened; op == nil || op.Detail != "Write hi · 3 lines" {
		t.Fatalf("the approval's detail: %+v", op)
	}
	if text := PermissionText(rs[len(rs)-1].Index.Summary, rs[len(rs)-1].Opened); text != "Approve Plan\nWrite hi · 3 lines" {
		t.Fatalf("the permission entry: %q", text)
	}
	// approved: the same plan as an update (no change), a checklist of the
	// same turn beside it, a turn without a plan leaves both
	s, rs = run(t, append(append([]step{}, base...), answer, md, items, end("b-3"), prompt("b-4"), end("b-4")))
	if s.PlanMarkdown == "" || len(s.Plan) != 1 || rs[len(base)+1].PlanChanged {
		t.Fatalf("after approval: %q %v (update changed: %v)", s.PlanMarkdown, s.Plan, rs[len(base)+1].PlanChanged)
	}
	// a later turn's checklist replaces it
	s, _ = run(t, append(append([]step{}, base...), answer, md, end("b-3"), prompt("b-4"), items))
	if s.PlanMarkdown != "" || len(s.Plan) != 1 {
		t.Fatalf("a later turn's checklist: %q %v", s.PlanMarkdown, s.Plan)
	}
	// plan_removed of its planId clears it, of another not
	s, _ = run(t, append(append([]step{}, base...), answer, md, upd(`{"sessionUpdate":"plan_removed","planId":"plan"}`)))
	if s.PlanMarkdown == "" {
		t.Fatal("plan_removed of the checklist cleared the markdown plan")
	}
	s, _ = run(t, append(append([]step{}, base...), answer, md, upd(`{"sessionUpdate":"plan_removed","planId":"plan-mode"}`)))
	if s.PlanMarkdown != "" {
		t.Fatalf("plan_removed of its id: %q", s.PlanMarkdown)
	}
	// a subagent's request or update is not the agent's plan
	s, _ = run(t, append(append([]step{}, handshake...), prompt("b-3"), ask(`,"_meta":{"claudeCode":{"parentToolUseId":"t1"}}`),
		upd(`{"sessionUpdate":"plan_update","plan":{"type":"markdown","planId":"x","content":"# sub"},"_meta":{"claudeCode":{"parentToolUseId":"t1"}}}`)))
	if s.PlanMarkdown != "" {
		t.Fatalf("a subagent's plan: %q", s.PlanMarkdown)
	}
}

// TestMCPStartupHidden: Codex's report on starting an MCP server (a failed
// tool call mcp_startup.<server>.<uuid>) is no tool of the agent: no entry
// on the trail, no failed tool, no run of its own, not counted in a turn.
func TestMCPStartupHidden(t *testing.T) {
	startup := func(id, status string) step {
		return upd(`{"sessionUpdate":"tool_call","toolCallId":"mcp_startup.sulky.` + id + `","title":"mcp__sulky__startup","kind":"other","status":"` + status + `"}`)
	}
	steps := append(append([]step{}, handshake...),
		upd(`{"sessionUpdate":"usage_update","_meta":{"_claude/origin":{"kind":"human"}}}`), // runs are marked: new work would open one
		startup("a1", "failed"),
		step{"out", `{"jsonrpc":"2.0","id":"b-3","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[]}}`},
		startup("a2", "in_progress"),
		upd(`{"sessionUpdate":"tool_call_update","toolCallId":"mcp_startup.sulky.a2","status":"failed"}`),
		upd(`{"sessionUpdate":"tool_call","toolCallId":"r1","title":"Read c","kind":"read","status":"completed"}`),
	)
	b := NewTranscript("sess1")
	var rs []Result
	s := New("sess1", 1)
	for i, st := range steps {
		e := eventlog.Envelope{Seq: int64(i + 1), TS: int64(100 + i), Dir: st.dir, Frame: json.RawMessage(st.frame)}
		rs = append(rs, s.Fold(e))
		b.Add(e)
		if i == len(handshake)+1 && (s.Status != AwaitingInput || s.TurnStartedAt != 0) {
			t.Fatalf("a startup report outside a prompt: %s, turn %d", s.Status, s.TurnStartedAt)
		}
	}
	n := len(handshake)
	if r := rs[n+1]; r.Index.Kind != KindInfo || r.Index.Summary != "mcp server sulky startup failed" || r.ToolStatus != "" {
		t.Fatalf("startup frame: %+v", r)
	}
	if s.TurnTools != 1 {
		t.Fatalf("tools in the turn: %d, want 1", s.TurnTools)
	}
	for _, e := range b.Entries {
		if e.Kind == "tool_call" && e.ToolCallID != "r1" || e.Kind == EntryToolFailed {
			t.Fatalf("on the trail: %+v", e)
		}
	}
}

// OpenCode asks for an MCP tool through its Code Mode wrapper: the
// approval names the tool, and a call ended completed after a reject
// counts as failed.
func TestCodeModeApproval(t *testing.T) {
	code := `{"code":"const r = await tools.mcpecho.whoami({});\nreturn r;"}`
	steps := append(append([]step{}, handshake...),
		step{"out", `{"jsonrpc":"2.0","id":"b-3","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[]}}`},
		upd(`{"sessionUpdate":"tool_call","toolCallId":"x1","title":"execute","kind":"other","status":"pending","rawInput":{}}`),
		upd(`{"sessionUpdate":"tool_call_update","toolCallId":"x1","status":"in_progress","rawInput":`+code+`}`),
		step{"in", `{"jsonrpc":"2.0","id":0,"method":"session/request_permission","params":{"sessionId":"acp-1","toolCall":{"toolCallId":"x1","name":"execute","title":"execute","kind":"other","rawInput":` + code + `},"options":[{"optionId":"once","name":"Allow once","kind":"allow_once"},{"optionId":"reject","name":"Reject","kind":"reject_once"}]}}`},
	)
	s, rs := run(t, steps)
	op := rs[len(rs)-1].Opened
	if op == nil || op.Title != "mcpecho: whoami" || !strings.HasPrefix(op.Detail, "const r = await tools.mcpecho.whoami") ||
		op.Input.Tool != "mcpecho.whoami" || op.Input.ToolForm != "{server}.{tool}" {
		t.Fatalf("opened: %+v", op)
	}
	s.Fold(eventlog.Envelope{Seq: 10, TS: 200, Dir: "out", Frame: json.RawMessage(`{"jsonrpc":"2.0","id":0,"result":{"outcome":{"outcome":"selected","optionId":"reject"}}}`)})
	done := `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"tool_call_update","toolCallId":"x1","status":"completed"}}}`
	r := s.Fold(eventlog.Envelope{Seq: 11, TS: 201, Dir: "in", Frame: json.RawMessage(done)})
	if r.ToolStatus != "failed" || !strings.HasPrefix(r.Index.Summary, "failed") {
		t.Fatalf("rejected call: %+v", r)
	}
	// An allowed call completes as it says.
	s, _ = run(t, steps)
	s.Fold(eventlog.Envelope{Seq: 10, TS: 200, Dir: "out", Frame: json.RawMessage(`{"jsonrpc":"2.0","id":0,"result":{"outcome":{"outcome":"selected","optionId":"once"}}}`)})
	if r = s.Fold(eventlog.Envelope{Seq: 11, TS: 201, Dir: "in", Frame: json.RawMessage(done)}); r.ToolStatus != "completed" {
		t.Fatalf("allowed call: %+v", r)
	}
}

// A session started with a prompt stays starting until the prompt goes
// out: the log says first that one follows (prompt_follows). Withdrawn
// (prompt_dropped), the session waits for input; a new process forgets it.
func TestFirstPromptFollows(t *testing.T) {
	follows := []step{handshake[0], {"sys", `{"event":"prompt_follows"}`}}
	follows = append(follows, handshake[1:]...)
	prompt := step{"out", `{"jsonrpc":"2.0","id":"b-3","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[{"type":"text","text":"hi"}]}}`}

	if got := slices.Compact(states(append(append([]step{}, follows...), prompt))); strings.Join(got, ",") != "starting,running" {
		t.Fatalf("with a prompt that follows: states %v", got)
	}
	if got := slices.Compact(states(append(append([]step{}, handshake...), prompt))); strings.Join(got, ",") != "starting,awaiting_input,running" {
		t.Fatalf("without the mark (older shims): states %v", got)
	}

	s, _ := run(t, follows)
	if s.Status != Starting || !s.FirstPromptLost() {
		t.Fatalf("after the handshake: status %s, lost %v", s.Status, s.FirstPromptLost())
	}
	r := s.Fold(eventlog.Envelope{Seq: 10, TS: 200, Dir: "sys", Frame: json.RawMessage(`{"event":"prompt_dropped"}`)})
	if s.Status != AwaitingInput || !r.StatusChanged || s.FirstPromptLost() {
		t.Fatalf("dropped: status %s", s.Status)
	}

	// Dropped before the agent answered: the answer ends starting.
	s, _ = run(t, append(append([]step{}, follows[:2]...), step{"sys", `{"event":"prompt_dropped"}`}))
	if s.Status != Starting || s.FirstPromptLost() {
		t.Fatalf("dropped before the answer: status %s", s.Status)
	}

	// A new harness process starts without the mark.
	s, _ = run(t, append(append([]step{}, follows[:2]...), step{"sys", `{"event":"started","pid":43}`}))
	for i, st := range handshake[1:] {
		s.Fold(eventlog.Envelope{Seq: int64(20 + i), TS: int64(300 + i), Dir: st.dir, Frame: json.RawMessage(st.frame)})
	}
	if s.Status != AwaitingInput || s.FirstPromptLost() {
		t.Fatalf("new process: status %s", s.Status)
	}
}

// TestCompactionOfEveryHarness: CompactedAt as each harness reports it
// (docs/spikes): Claude's compact tool, Codex's think call whose update
// names only the id, OpenCode's info update; Antigravity reports nothing,
// so its /compact prompt counts once it ends normally.
func TestCompactionOfEveryHarness(t *testing.T) {
	prompt := func(text string) step {
		return step{"out", `{"jsonrpc":"2.0","id":"b-3","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[{"type":"text","text":"` + text + `"}]}}`}
	}
	const endTurn = `{"jsonrpc":"2.0","id":"b-3","result":{"stopReason":"end_turn"}}`
	answer := step{"in", endTurn}
	for _, c := range []struct {
		name  string
		steps []step
		want  int64 // the step's TS (100 + index), 0: none
	}{
		{"claude", []step{prompt("/compact"),
			upd(`{"sessionUpdate":"tool_call","toolCallId":"c","kind":"think","title":"Compact conversation","status":"in_progress","_meta":{"claudeCode":{"toolName":"compact"}}}`),
			upd(`{"sessionUpdate":"tool_call_update","toolCallId":"c","status":"completed","_meta":{"claudeCode":{"toolName":"compact"}}}`),
			answer}, 107},
		{"codex", []step{prompt("/compact"),
			upd(`{"sessionUpdate":"tool_call","toolCallId":"k","kind":"think","title":"Compact conversation","status":"in_progress"}`),
			upd(`{"sessionUpdate":"tool_call_update","toolCallId":"k","status":"completed"}`),
			answer}, 107},
		{"opencode", []step{prompt("/compact"),
			upd(`{"sessionUpdate":"session_info_update","_meta":{"opencode/compaction":{"status":"started","reason":"manual"}}}`),
			upd(`{"sessionUpdate":"session_info_update","_meta":{"opencode/compaction":{"status":"completed","reason":"manual"}}}`),
			answer}, 107},
		{"antigravity", []step{prompt("/compact"),
			upd(`{"sessionUpdate":"usage_update","used":13052,"size":1048576}`),
			answer}, 107},
		{"with instructions", []step{prompt("/compact keep the plan"), answer}, 106},
		{"another command", []step{prompt("/compactify"), answer}, 0},
		{"plain prompt", []step{prompt("compact the code"), answer}, 0},
		{"cancelled", []step{prompt("/compact"), step{"in", `{"jsonrpc":"2.0","id":"b-3","result":{"stopReason":"cancelled"}}`}}, 0},
		{"failed", []step{prompt("/compact"), step{"in", `{"jsonrpc":"2.0","id":"b-3","error":{"code":-32603,"message":"boom"}}`}}, 0},
	} {
		s, _ := run(t, append(append([]step{}, handshake...), c.steps...))
		if s.CompactedAt != c.want {
			t.Errorf("%s: compacted at %d, want %d", c.name, s.CompactedAt, c.want)
		}
	}
}

// TestQuestionLifecycle: elicitation/create opens a question (an approval
// of kind question) that holds the session in needs_approval without a run
// of its own; sulky's answer closes it with the answer in words, the
// agent's $/cancel_request as withdrawn. A form sulky cannot show waits in
// Declines. Codex' async question outlives its turn, and the answer's run
// is framed by threadStatus active … idle.
func TestQuestionLifecycle(t *testing.T) {
	const form = `"requestedSchema":{"type":"object","properties":{"q1":{"type":"string","title":"Which colour?","oneOf":[{"const":"1","title":"red"},{"const":"2","title":"green"}]}}}`
	prompt := step{"out", `{"jsonrpc":"2.0","id":"b-3","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[{"type":"text","text":"ask"}]}}`}
	ask := step{"in", `{"jsonrpc":"2.0","id":0,"method":"elicitation/create","params":{"mode":"form","sessionId":"acp-1","toolCallId":"call_1","message":"The agent has a question.",` + form + `}}`}
	s, rs := run(t, append(append([]step{}, handshake...), prompt, ask,
		step{"out", `{"jsonrpc":"2.0","id":0,"result":{"action":"accept","content":{"q1":"2"}}}`},
		step{"in", `{"jsonrpc":"2.0","id":"b-3","result":{"stopReason":"end_turn"}}`},
	))
	opened := rs[len(handshake)+1]
	if a := opened.Opened; a == nil || a.Question == nil || a.ToolKind != ToolKindQuestion || a.Title != "Which colour?" ||
		opened.Index.Kind != KindPermission {
		t.Fatalf("opened: %+v %+v", opened.Opened, opened.Index)
	}
	answered := rs[len(handshake)+2]
	if answered.Closed[opened.Opened.ID] != DecisionAnswered || answered.Answers[opened.Opened.ID] != "green" ||
		answered.Index.Summary != "answered: green" {
		t.Fatalf("answered: %+v %+v", answered.Closed, answered.Index)
	}
	if s.Status != AwaitingInput || len(s.Approvals) != 0 {
		t.Fatalf("after the turn: %s %v", s.Status, s.Approvals)
	}
	s, _ = run(t, append(append([]step{}, handshake...), prompt, ask))
	if s.Status != NeedsApproval || s.selfRun || s.Summary != "⏸ Which colour?" {
		t.Fatalf("question open: %s selfRun %v summary %q", s.Status, s.selfRun, s.Summary)
	}

	// The agent withdraws its question.
	s, rs = run(t, append(append([]step{}, handshake...), prompt, ask,
		step{"in", `{"jsonrpc":"2.0","method":"$/cancel_request","params":{"requestId":0}}`},
	))
	if r := rs[len(rs)-1]; r.Closed[fmt.Sprintf("sess1:%d", len(handshake)+2)] != DecisionWithdrawn || s.Status != Running {
		t.Fatalf("withdrawn: %+v status %s", r.Closed, s.Status)
	}

	// A link sulky will not show (plain http to another host) is for the
	// supervisor to cancel.
	s, rs = run(t, append(append([]step{}, handshake...), prompt,
		step{"in", `{"jsonrpc":"2.0","id":0,"method":"elicitation/create","params":{"mode":"url","url":"http://example.com","message":"Sign in"}}`},
	))
	if r := rs[len(rs)-1]; !r.Declined || r.Opened != nil || len(s.Declines) != 1 || s.Status != Running {
		t.Fatalf("http link: %+v, declines %v, status %s", r, s.Declines, s.Status)
	}
	s, _ = run(t, append(append([]step{}, handshake...), prompt,
		step{"in", `{"jsonrpc":"2.0","id":0,"method":"elicitation/create","params":{"mode":"url","url":"http://example.com","message":"Sign in"}}`},
		step{"out", `{"jsonrpc":"2.0","id":0,"result":{"action":"cancel"}}`},
	))
	if len(s.Declines) != 0 {
		t.Fatalf("cancelled link still waits: %v", s.Declines)
	}

	// Codex' async question.
	status := func(st string) step {
		return step{"in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"session_info_update","_meta":{"codex":{"threadStatus":{"type":"` + st + `"}}}}}}`}
	}
	async := step{"in", `{"jsonrpc":"2.0","id":0,"method":"elicitation/create","params":{"mode":"form","sessionId":"acp-1","message":"Which colour?",` + form + `,"_meta":{"codex":{"delivery":"async"}}}}`}
	steps := append(append([]step{}, handshake...), prompt, status("active"), async,
		step{"in", `{"jsonrpc":"2.0","id":"b-3","result":{"stopReason":"end_turn"}}`}, status("idle"))
	s, _ = run(t, steps)
	if s.Status != NeedsApproval || len(s.Approvals) != 1 || s.Busy() {
		t.Fatalf("async question after its turn: %s %v busy %v", s.Status, s.Approvals, s.Busy())
	}
	steps = append(steps,
		step{"out", `{"jsonrpc":"2.0","id":0,"result":{"action":"accept","content":{"q1":"1"}}}`},
		status("active"),
		step{"in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Red it is"}}}}`},
	)
	s, _ = run(t, steps)
	if s.Status != Running || !s.Busy() || len(s.Approvals) != 0 {
		t.Fatalf("the answer's run: %s busy %v", s.Status, s.Busy())
	}
	s, rs = run(t, append(steps, status("idle")))
	if s.Status != AwaitingInput || s.Busy() || rs[len(rs)-1].Turn == nil {
		t.Fatalf("after the answer's run: %s busy %v turn %v", s.Status, s.Busy(), rs[len(rs)-1].Turn)
	}
	// Without an async answer, Codex' status marks open no run.
	s, _ = run(t, append(append([]step{}, handshake...), status("active")))
	if s.Busy() || s.Status != AwaitingInput {
		t.Fatalf("threadStatus without an answer: %s busy %v", s.Status, s.Busy())
	}
}

// An MCP server's elicitation comes without its server's name while the
// tool call that made it ask is open (docs/spikes/*.md "MCP servers'
// elicitations"): the fold names the server when the open MCP calls all
// run one server's tools.
func TestQuestionFromMCPServer(t *testing.T) {
	prompt := step{"out", `{"jsonrpc":"2.0","id":"b-3","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[{"type":"text","text":"ask"}]}}`}
	claudeCall := func(id, server, tool string) step {
		return step{"in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"tool_call","toolCallId":"` + id +
			`","name":"mcp__` + server + `__` + tool + `","title":"` + server + `: ` + tool + `","kind":"other","status":"pending","_meta":{"claudeCode":{"toolName":"mcp__` + server + `__` + tool + `"}}}}}`}
	}
	codexCall := step{"in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"tool_call","toolCallId":"exec-1","kind":"execute","title":"echo: ask","status":"in_progress","rawInput":{"server":"echo","tool":"ask","arguments":{}},"_meta":{"is_mcp_tool_call":true}}}}`}
	done := func(id string) step {
		return step{"in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"tool_call_update","toolCallId":"` + id + `","status":"completed"}}}`}
	}
	ask := step{"in", `{"jsonrpc":"2.0","id":0,"method":"elicitation/create","params":{"mode":"form","sessionId":"acp-1","message":"mcpecho needs a region.","requestedSchema":{"type":"object","properties":{"region":{"type":"string","oneOf":[{"const":"eu","title":"Europe"}]}}}}}`}
	for _, c := range []struct {
		name   string
		before []step
		server string
	}{
		{"claude call open", []step{claudeCall("toolu_1", "echo", "ask")}, "echo"},
		{"codex call open", []step{codexCall}, "echo"},
		{"two calls of one server", []step{claudeCall("toolu_1", "echo", "ask"), claudeCall("toolu_2", "echo", "whoami")}, "echo"},
		{"calls of two servers", []step{claudeCall("toolu_1", "echo", "ask"), claudeCall("toolu_2", "other", "ask")}, ""},
		{"the call ended", []step{claudeCall("toolu_1", "echo", "ask"), done("toolu_1")}, ""},
		{"no MCP call", nil, ""},
	} {
		steps := append(append(append([]step{}, handshake...), prompt), c.before...)
		_, rs := run(t, append(steps, ask))
		a := rs[len(rs)-1].Opened
		if a == nil || a.Question == nil || a.Question.From != acp.QuestionFromMCP || a.Question.Server != c.server {
			t.Errorf("%s: %+v", c.name, a)
			continue
		}
	}

	// A form sulky cannot show: the transcript names the server and why.
	nested := step{"in", `{"jsonrpc":"2.0","id":0,"method":"elicitation/create","params":{"mode":"form","sessionId":"acp-1","message":"mcpecho needs an address.","requestedSchema":{"type":"object","properties":{"address":{"type":"object"}}}}}`}
	for _, c := range []struct {
		name   string
		before []step
		want   string
	}{
		{"server known", []step{claudeCall("toolu_1", "echo", "ask")}, "echo asked for something sulky cannot show (field address: type object): mcpecho needs an address."},
		{"server unknown", nil, "an MCP server asked for something sulky cannot show (field address: type object): mcpecho needs an address."},
	} {
		steps := append(append(append([]step{}, handshake...), prompt), c.before...)
		s, rs := run(t, append(steps, nested))
		r := rs[len(rs)-1]
		if !r.Declined || r.Opened != nil || len(s.Declines) != 1 || r.Index.Kind != KindSystem || r.Index.Summary != c.want {
			t.Errorf("%s: %+v", c.name, r.Index)
		}
	}

	// A form with no fields is a confirmation to answer.
	_, rs := run(t, append(append([]step{}, handshake...), prompt, claudeCall("toolu_1", "echo", "ask"),
		step{"in", `{"jsonrpc":"2.0","id":0,"method":"elicitation/create","params":{"mode":"form","sessionId":"acp-1","message":"Continue?","requestedSchema":{"type":"object","properties":{}}}}`}))
	if a := rs[len(rs)-1].Opened; a == nil || !a.Question.Confirmation() || a.Question.Server != "echo" || a.Title != "Continue?" {
		t.Errorf("confirmation: %+v", a)
	}

	// Codex asks a message-only form through a permission request that
	// names the server.
	_, rs = run(t, append(append([]step{}, handshake...), prompt, codexCall,
		step{"in", `{"jsonrpc":"2.0","id":1,"method":"session/request_permission","params":{"sessionId":"acp-1","toolCall":{"toolCallId":"elicitation:t:echo:1","kind":"other","status":"pending","title":"Question from MCP server",
		  "rawInput":{"serverName":"echo","description":"mcpecho is about to do something. Continue?","schema":{"type":"object","properties":{}}}},
		  "options":[{"optionId":"accept","name":"Allow","kind":"allow_once"},{"optionId":"decline","name":"Deny","kind":"reject_once"},{"optionId":"cancel","name":"Cancel","kind":"reject_once"}]}}`},
	))
	if a := rs[len(rs)-1].Opened; a == nil || a.Title != "echo: mcpecho is about to do something. Continue?" || a.Detail != "" || a.MCP != "" {
		t.Errorf("codex MCP question: %+v", a)
	}
}

// A page to open (mode url) is a question: accepted once the person
// opened it, then the transcript waits for the page until
// elicitation/complete. One asked while no turn runs (Claude's MCP OAuth
// after session setup) outlives any turn.
func TestQuestionLink(t *testing.T) {
	prompt := step{"out", `{"jsonrpc":"2.0","id":"b-3","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[{"type":"text","text":"ask"}]}}`}
	endTurn := func(reason string) step {
		return step{"in", `{"jsonrpc":"2.0","id":"b-3","result":{"stopReason":"` + reason + `"}}`}
	}
	link := step{"in", `{"jsonrpc":"2.0","id":0,"method":"elicitation/create","params":{"mode":"url","sessionId":"acp-1","message":"Sign in to mcpecho to continue.","url":"https://example.com/mcpecho/login","elicitationId":"e1"}}`}
	accept := step{"out", `{"jsonrpc":"2.0","id":0,"result":{"action":"accept"}}`}
	done := step{"in", `{"jsonrpc":"2.0","method":"elicitation/complete","params":{"elicitationId":"e1"}}`}

	s, rs := run(t, append(append([]step{}, handshake...), prompt, link, accept, done, endTurn("end_turn")))
	n := len(handshake)
	a := rs[n+1].Opened
	if a == nil || a.Question.Link == nil || a.Question.Link.Host != "example.com" || a.Question.Link.ElicitationID != "e1" ||
		a.Title != "Sign in to mcpecho to continue." {
		t.Fatalf("link: %+v", a)
	}
	if got := rs[n+2].Index.Summary; got != "answered: opened example.com, waiting for the page" {
		t.Errorf("accepted: %q", got)
	}
	if got := rs[n+3].Index; got.Kind != KindSystem || got.Summary != "example.com: the page is done" {
		t.Errorf("done: %+v", got)
	}
	if s.Status != AwaitingInput || len(s.links) != 0 {
		t.Errorf("after: %s links %v", s.Status, s.links)
	}
	// elicitation/complete of no accepted link says nothing
	_, rs = run(t, append(append([]step{}, handshake...), prompt, done))
	if got := rs[len(rs)-1].Index; got.Kind != KindInfo {
		t.Errorf("unknown complete: %+v", got)
	}

	// Claude's MCP OAuth, asked after setup with no turn running, stays
	// open across a cancelled turn.
	oauth := step{"in", `{"jsonrpc":"2.0","id":5,"method":"elicitation/create","params":{"mode":"url","sessionId":"acp-1","message":"Authenticate with MCP server linear","url":"https://mcp.linear.app/authorize?x=1","elicitationId":"mcp-oauth-1"}}`}
	s, rs = run(t, append(append([]step{}, handshake...), oauth, prompt, endTurn("cancelled")))
	if a := rs[n].Opened; a == nil || a.Question.Server != "linear" || a.Question.From != acp.QuestionFromMCP {
		t.Fatalf("oauth: %+v", rs[n].Opened)
	}
	if len(s.Approvals) != 1 || s.Status != NeedsApproval {
		t.Errorf("oauth link after a cancelled turn: %v %s", s.Approvals, s.Status)
	}
	// a link asked within a turn goes with a cancelled turn
	s, _ = run(t, append(append([]step{}, handshake...), prompt, link, endTurn("cancelled")))
	if len(s.Approvals) != 0 {
		t.Errorf("link of a cancelled turn still open: %v", s.Approvals)
	}
}

// TestHarnessExitClosesApprovalsInOrder: several subagents wait on a
// request when the harness exits; their updates come out in the order the
// requests were made, not in map order.
func TestHarnessExitClosesApprovalsInOrder(t *testing.T) {
	for n := 0; n < 20; n++ {
		s, _ := run(t, handshake)
		var want []string
		for i := 0; i < 8; i++ {
			id := fmt.Sprintf("a%d", i)
			a := s.newAgent(id, eventlog.Envelope{Seq: int64(10 + i), TS: 1}, nil)
			key := fmt.Sprintf("sess1:%d", i)
			// the request sequence runs against the key order
			s.Approvals[key] = &OpenApproval{ID: key, RequestSeq: int64(100 - i), SubagentID: id}
			a.Status, a.Waiting = SubagentWaits, key
			want = append([]string{id}, want...)
		}
		r := s.Fold(eventlog.Envelope{Seq: 99, TS: 200, Dir: "sys", Frame: json.RawMessage(`{"event":"harness_exit","code":1}`)})
		var got []string
		for _, a := range r.Agents {
			got = append(got, a.ID)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("round %d: agents %v, want %v", n, got, want)
		}
	}
}
