package attention

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/eventlog"
)

// Fold never panics on any frame, and folding a log twice from the start
// gives the same state (replay after a reattach).
func FuzzFold(f *testing.F) {
	for _, st := range handshake {
		f.Add(st.dir, st.frame)
	}
	f.Add("in", `{"jsonrpc":"2.0","id":0,"method":"session/request_permission","params":{"sessionId":"acp-1","toolCall":{"toolCallId":"t","kind":"execute","rawInput":{"command":"ls"}},"options":[]}}`)
	f.Add("in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"hi"}}}}`)
	f.Add("sys", `{"event":"harness_exit","code":1}`)
	f.Add("in", `{"jsonrpc":"2.0","id":"b-3","error":{"code":-32603,"message":"rate limit"}}`)
	f.Add("out", `not json`)
	f.Add("out", `{"jsonrpc":"2.0","id":"b-3","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[{"type":"text","text":"hi"}],"_meta":{"sulky/from":{"session":"s0","workspace":"p/plan"}}}}`)
	f.Add("in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"config_option_update","configOptions":[{"id":"mode","category":"mode","currentValue":"plan"}]}}}`)
	f.Add("in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"current_mode_update","currentModeId":"auto"}}}`)
	f.Add("out", `{"jsonrpc":"2.0","id":"b-9","method":"session/set_config_option","params":{"sessionId":"acp-1","configId":"effort","value":"low"}}`)
	f.Add("in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"tool_call","toolCallId":"c1","title":"ls","_meta":{"claudeCode":{"parentToolUseId":"task1"},"opencode/child-session":{"id":"ses_x","title":"t"}}}}}`)
	f.Add("in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"usage_update","_meta":{"_claude/origin":{"kind":"task-notification"}}}}}`)
	f.Add("in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"subagent_update","sessionId":"ag1","title":"t","state":{"state":"idle","stopReason":"end_turn"}}}}`)
	f.Add("in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"session_message","messageId":"m","senderSessionId":"ag1","recipientSessionId":"acp-1","content":[{"type":"text","text":"r"}]}}}`)
	f.Add("in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"tool_call","toolCallId":"w1","name":"mcp__sulky__wait","status":"pending","rawInput":{"workspaces":["a"],"timeout_s":"9"}}}}`)
	f.Add("in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"tool_call_update","toolCallId":"w1","status":"in_progress","rawInput":{"code":"return tools.sulky.wait({workspaces: ['a', \"b\"]})"}}}}`)
	f.Add("in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"tool_call_update","toolCallId":"w1","status":"completed","rawOutput":{"result":{"content":[{"type":"text","text":"Changed"}]},"metadata":{"toolCalls":[{"tool":"sulky.wait","input":{}}]}}}}}`)
	f.Add("in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"ag1","update":{"sessionUpdate":"tool_call","toolCallId":"c1","kind":"edit","locations":[{"path":"/x"}]}}}`)
	f.Add("in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"tool_call","toolCallId":"mcp_startup.sulky.0f3e","title":"mcp__sulky__startup","kind":"other","status":"failed"}}}`)
	f.Add("in", `{"jsonrpc":"2.0","id":1,"method":"session/request_permission","params":{"sessionId":"ag1","toolCall":{"toolCallId":"t","kind":"edit"},"options":[]}}`)
	f.Add("in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"session_info_update","_meta":{"codex":{"threadStatus":{"type":"systemError"}}}}}}`)
	f.Add("in", `{"jsonrpc":"2.0","method":"opencode/session/child_update","params":{"rootSessionId":"acp-1","childSessionId":"ses_c","parentSessionId":"acp-1","type":"status","status":"created","title":"t"}}`)
	f.Add("in", `{"jsonrpc":"2.0","method":"opencode/session/child_update","params":{"rootSessionId":"acp-1","childSessionId":"ses_c","type":"update","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"x"}}}}`)
	f.Fuzz(func(t *testing.T, dir, frame string) {
		var log []eventlog.Envelope
		for i, st := range handshake {
			log = append(log, eventlog.Envelope{Seq: int64(i + 1), TS: int64(i), Dir: st.dir, Frame: json.RawMessage(st.frame)})
		}
		raw := json.RawMessage(frame)
		if !json.Valid(raw) {
			raw, _ = json.Marshal(frame) // the event log stores invalid frames as strings
		}
		log = append(log, eventlog.Envelope{Seq: int64(len(log) + 1), TS: 99, Dir: dir, Frame: raw})
		a, b := New("s", 0), New("s", 0)
		for _, e := range log {
			a.Fold(e)
		}
		for _, e := range log {
			b.Fold(e)
		}
		for _, e := range log { // a second pass over the same log is a no-op
			b.Fold(e)
		}
		if a.Status != b.Status || a.Ended != b.Ended || len(a.Approvals) != len(b.Approvals) || len(a.Subagents()) != len(b.Subagents()) {
			t.Fatalf("replay changed the state: %s/%v/%d vs %s/%v/%d", a.Status, a.Ended, len(a.Approvals), b.Status, b.Ended, len(b.Approvals))
		}
	})
}

// No command an allow rule matches gets through when it chains commands.
func FuzzCompoundNeverAllowed(f *testing.F) {
	for _, s := range []string{"npm test", "npm test && rm -rf /", "npm test; x", "npm test | sh", "npm test & x", "npm test `x`", "npm test $(x)", "npm test > f", "npm test\nx"} {
		f.Add(s)
	}
	rules := []config.Policy{{Kind: "execute", Command: "^npm test", Action: "allow"}}
	f.Fuzz(func(t *testing.T, cmd string) {
		d := Evaluate(rules, PolicyInput{Kind: "execute", Command: cmd})
		if d.Action == ActionAllow && IsCompound(cmd) {
			t.Fatalf("compound command allowed: %q", cmd)
		}
	})
}

// OpenCode's code is read as JavaScript literals: never a panic, and what
// is read is JSON.
func FuzzJSArgs(f *testing.F) {
	for _, s := range []string{")", `{ workspaces: ["a", 'b',], timeout_s: 5 })`, "{text: `x ${y}`})", `{a: "\u00e9\n"})`, `[[[[1]]]])`, `{a: -1.5e2, b: undefined}`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if v, ok := jsArgs(s); ok && !json.Valid(v) {
			t.Fatalf("%q read as %s", s, v)
		}
	})
}

// The summary of a streamed message, folded chunk by chunk, equals the one
// taken from the whole message at once, however the message is split:
// mid-line, mid-rune, inside a run of spaces, past msgLineCap.
func FuzzMsgSummary(f *testing.F) {
	long := strings.Repeat("some streamed words ", 80)
	for _, c := range []struct {
		text  string
		sizes []byte
	}{
		{"", nil},
		{"hello world", []byte{3}},
		{"first line\nsecond  line \n\n  \n", []byte{4, 7}},
		{"a\r\nb\t\v\fc\n", []byte{1}},
		{long, []byte{80}},
		{long + "\n" + long[:300], []byte{77, 13}},
		{strings.Repeat("ü", 600), []byte{1, 3}},         // runes split across chunks
		{"x\u00a0y\u2028z\u0085 \n\u3000", []byte{2, 1}}, // spaces outside ASCII, split too
		{strings.Repeat("\xc2", 300) + strings.Repeat("\xa0x", 400), []byte{5}},
		{strings.Repeat("\xf0\x9f\x98\x80 ", 300), []byte{3}},
		{strings.Repeat(" ", 3000) + "tail", []byte{200}},
		{"\xff\xfe broken \xe2\x82", []byte{2}},
		{" " + strings.Repeat("x", 200) + " y", nil}, // 200 runes, then one more
	} {
		f.Add(c.text, c.sizes)
	}
	f.Fuzz(func(t *testing.T, text string, sizes []byte) {
		var m msgSummary
		rest, i := text, 0
		for rest != "" {
			n := len(rest)
			if len(sizes) > 0 {
				n = min(n, 1+int(sizes[i%len(sizes)])*int(sizes[i%len(sizes)])/8)
			}
			m.write(rest[:n])
			rest, i = rest[n:], i+1
			done := text[:len(text)-len(rest)]
			if got, want := m.summary(), oneLine(lastLine(done), 200); got != want {
				t.Fatalf("after %d bytes: summary %q, from the whole message %q", len(done), got, want)
			}
		}
	})
}

// lastLine is how the fold took the summary from the whole message before
// it kept msgSummary; FuzzMsgSummary holds the two equal.
func lastLine(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n "), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if t := strings.TrimSpace(lines[i]); t != "" {
			return t
		}
	}
	return ""
}

// FuzzOneLine: oneLine, which reads no further than its cut, gives what
// joining all of strings.Fields and cutting the runes gave.
func FuzzOneLine(f *testing.F) {
	for _, s := range []string{"", " ", "a", " a", "a ", "a  b", "a\tb", "a b", "a\u0085b", "\xe2\x82 b", "\xe2\x82\xac", "\xff\xfe x",
		strings.Repeat("ab ", 70), strings.Repeat("é", 200), strings.Repeat("é", 201), strings.Repeat("x", 199) + " \xe2\x82 y z"} {
		f.Add(s, 200)
		f.Add(s, 3)
	}
	f.Fuzz(func(t *testing.T, s string, max int) {
		if max < 1 || max > 400 {
			return
		}
		if g, w := oneLine(s, max), legacyOneLine(s, max); g != w {
			t.Fatalf("oneLine(%q, %d) = %q, want %q", s, max, g, w)
		}
	})
}
