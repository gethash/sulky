package acp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

type loopback struct{ sent chan []byte }

func (l *loopback) Send(f []byte) error { l.sent <- f; return nil }

func TestCallAndDispatch(t *testing.T) {
	tr := &loopback{sent: make(chan []byte, 10)}
	c := NewConn(tr, "boot")
	done := make(chan error, 1)
	var res PromptResult
	go func() { done <- c.Call(context.Background(), MethodSessionPrompt, PromptParams{SessionID: "s"}, &res) }()
	req, _ := Parse(<-tr.sent)
	if req.Kind() != KindRequest || req.IDKey() != "s:boot-1" {
		t.Fatalf("req %+v", req)
	}
	resp, _ := NewResponse(req.ID, PromptResult{StopReason: StopEndTurn})
	c.Feed(resp)
	if err := <-done; err != nil || res.StopReason != StopEndTurn {
		t.Fatalf("call: %v %+v", err, res)
	}

	// Unknown agent request → method not found.
	c.Feed([]byte(`{"jsonrpc":"2.0","id":7,"method":"fs/read_text_file","params":{}}`))
	select {
	case f := <-tr.sent:
		m, _ := Parse(f)
		if m.Error == nil || m.Error.Code != CodeMethodNotFound || string(m.ID) != "7" {
			t.Fatalf("want -32601, got %s", f)
		}
	case <-time.After(time.Second):
		t.Fatal("no error response")
	}
}

func TestErrorKindAndPickOption(t *testing.T) {
	e := &Error{Code: CodeInternalError, Data: json.RawMessage(`{"errorKind":"rate_limit"}`)}
	if e.ErrorKind() != "rate_limit" {
		t.Fatal(e.ErrorKind())
	}
	busy := &Error{Code: CodeInvalidRequest, Data: json.RawMessage(`{"reason":"thread_active_writer","threadId":"t"}`)}
	if busy.Reason() != "thread_active_writer" || e.Reason() != "" || (*Error)(nil).Reason() != "" {
		t.Fatal(busy.Reason(), e.Reason())
	}
	opts := []PermissionOption{{"allow-once", "Yes", PermAllowOnce}, {"allow-with-updates", "Always", PermAllowAlways}, {"reject", "No", PermRejectOnce}}
	for dec, want := range map[string]string{"allow": "allow-once", "allow_always": "allow-with-updates", "deny": "reject", "reject_always": ""} {
		if got := PickOption(opts, dec); got != want {
			t.Errorf("%s: got %q want %q", dec, got, want)
		}
	}
}

func TestMCPServerJSON(t *testing.T) {
	b, _ := json.Marshal([]MCPServer{{Name: "fs", Command: "npx"}, {Name: "web", Type: "http", URL: "http://x"}})
	s := string(b)
	if !strings.Contains(s, `"args":[]`) || !strings.Contains(s, `"env":[]`) || !strings.Contains(s, `"headers":[]`) || strings.Contains(s, `"type":""`) {
		t.Fatal(s)
	}
}

// A duplicate response (an agent bug) must not block the read loop.
func TestDuplicateResponseDoesNotBlock(t *testing.T) {
	tr := &loopback{sent: make(chan []byte, 10)}
	c := NewConn(tr, "boot")
	unmatched := make(chan *Message, 2)
	c.OnUnmatchedResponse = func(m *Message) { unmatched <- m }
	done := make(chan error, 1)
	go func() { done <- c.Call(context.Background(), MethodSessionPrompt, PromptParams{SessionID: "s"}, nil) }()
	req, _ := Parse(<-tr.sent)
	resp, _ := NewResponse(req.ID, PromptResult{StopReason: StopEndTurn})
	fed := make(chan struct{})
	go func() {
		c.Feed(resp)
		c.Feed(resp)
		close(fed)
	}()
	select {
	case <-fed:
	case <-time.After(2 * time.Second):
		t.Fatal("second response blocked Dispatch")
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if len(unmatched) != 1 {
		t.Fatalf("duplicate should go to OnUnmatchedResponse, got %d", len(unmatched))
	}
}

// Parse never panics, and a parsed message has a consistent kind.
func FuzzParse(f *testing.F) {
	for _, s := range []string{`{"jsonrpc":"2.0","id":1,"method":"x"}`, `{"jsonrpc":"2.0","method":"x"}`, `{"jsonrpc":"2.0","id":"a","result":{}}`, `{"id":null,"error":{"code":1,"message":"m"}}`, `[]`, `null`, ``} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		m, err := Parse(b)
		if err != nil || m == nil {
			return
		}
		_ = m.Kind()
		_ = m.IDKey()
	})
}

// Compaction: Claude's "compact" tool call, Codex's think call of the same
// title (its update names only the id: the fold remembers it), OpenCode's
// info update; finished only when completed.
func TestCompaction(t *testing.T) {
	for _, c := range []struct {
		raw           string
		compact, done bool
	}{
		{`{"sessionUpdate":"tool_call","toolCallId":"c","status":"in_progress","_meta":{"claudeCode":{"toolName":"compact"}}}`, true, false},
		{`{"sessionUpdate":"tool_call_update","toolCallId":"c","status":"completed","_meta":{"claudeCode":{"toolName":"compact"}}}`, true, true},
		{`{"sessionUpdate":"tool_call","toolCallId":"x","status":"completed","_meta":{"claudeCode":{"toolName":"Bash"}}}`, false, false},
		{`{"sessionUpdate":"tool_call","toolCallId":"k","kind":"think","title":"Compact conversation","status":"in_progress"}`, true, false},
		{`{"sessionUpdate":"tool_call_update","toolCallId":"k","status":"completed"}`, false, false},
		{`{"sessionUpdate":"tool_call","toolCallId":"t","kind":"think","title":"Thinking","status":"completed"}`, false, false},
		{`{"sessionUpdate":"session_info_update","_meta":{"opencode/compaction":{"status":"started","reason":"manual"}}}`, true, false},
		{`{"sessionUpdate":"session_info_update","_meta":{"opencode/compaction":{"status":"completed","reason":"manual"}}}`, true, true},
		{`{"sessionUpdate":"session_info_update","title":"x"}`, false, false},
	} {
		var u SessionUpdate
		if err := json.Unmarshal([]byte(c.raw), &u); err != nil {
			t.Fatal(err)
		}
		if compact, done := u.Compaction(); compact != c.compact || done != c.done {
			t.Errorf("%s: compact %v done %v", c.raw, compact, done)
		}
	}
}

// SystemError: Codex's threadStatus systemError on a session_info_update,
// as codex-acp 2.13.0 sends it; its other statuses are not one.
func TestSystemError(t *testing.T) {
	for _, c := range []struct {
		raw  string
		want bool
	}{
		{`{"sessionUpdate":"session_info_update","_meta":{"codex":{"threadStatus":{"type":"systemError"}}}}`, true},
		{`{"sessionUpdate":"session_info_update","_meta":{"codex":{"threadStatus":{"type":"active","activeFlags":[]}}}}`, false},
		{`{"sessionUpdate":"session_info_update","_meta":{"codex":{"threadStatus":{"type":"idle"}}}}`, false},
		{`{"sessionUpdate":"session_info_update","title":"x"}`, false},
		{`{"sessionUpdate":"agent_message_chunk","_meta":{"codex":{"threadStatus":{"type":"systemError"}}}}`, false},
		{`{"sessionUpdate":"session_info_update","_meta":{"codex":"odd"}}`, false},
	} {
		var u SessionUpdate
		if err := json.Unmarshal([]byte(c.raw), &u); err != nil {
			t.Fatal(err)
		}
		if got := u.SystemError(); got != c.want {
			t.Errorf("%s: %v", c.raw, got)
		}
	}
}

// Codex's reviewer (docs/spikes/codex.md): the first frame names the call,
// the last says how it ended and with what risk; any other tool call is
// none.
func TestGuardianReview(t *testing.T) {
	for _, c := range []struct {
		frame string
		want  GuardianReview
		ok    bool
	}{
		{`{"sessionUpdate":"tool_call","toolCallId":"guardian_assessment:1","kind":"think","title":"Guardian Review","status":"in_progress","rawInput":{"action":{"type":"mcpToolCall","server":"echo","toolName":"whoami"}}}`,
			GuardianReview{Server: "echo", Tool: "whoami"}, true},
		{`{"sessionUpdate":"tool_call_update","toolCallId":"guardian_assessment:1","status":"completed","content":[{"type":"content","content":{"type":"text","text":"Status: Approved\nRisk: low\nreads only"}}],"rawOutput":{"decisionSource":"agent"}}`,
			GuardianReview{Done: true, Approved: true, Risk: "low"}, true},
		{`{"sessionUpdate":"tool_call_update","toolCallId":"guardian_assessment:2","status":"completed","content":[{"type":"content","content":{"type":"text","text":"Status: Denied\nRisk: high"}}]}`,
			GuardianReview{Done: true, Risk: "high"}, true},
		{`{"sessionUpdate":"tool_call_update","toolCallId":"guardian_assessment:3","status":"completed","rawOutput":{"decision":"rejected","risk":"Medium"}}`,
			GuardianReview{Done: true, Risk: "medium"}, true},
		{`{"sessionUpdate":"tool_call_update","toolCallId":"guardian_assessment:4","status":"failed"}`,
			GuardianReview{Done: true}, true},
		{`{"sessionUpdate":"tool_call","toolCallId":"exec-1","kind":"think","title":"Guardian Review","status":"completed"}`, GuardianReview{}, false},
		// A shell command: the command without the shell Codex wraps it in.
		{`{"sessionUpdate":"tool_call","toolCallId":"guardian_assessment:5","kind":"think","title":"Guardian Review","status":"in_progress","rawInput":{"action":{"type":"command","source":"unifiedExec","command":"/bin/zsh -lc \"docker compose up -d\""},"targetItemId":"call_7"}}`,
			GuardianReview{Command: "docker compose up -d"}, true},
		{`{"sessionUpdate":"tool_call","toolCallId":"guardian_assessment:6","kind":"think","title":"Guardian Review","status":"in_progress","rawInput":{"action":{"type":"command","command":["/bin/bash","-lc","rm -rf build"]}}}`,
			GuardianReview{Command: "rm -rf build"}, true},
	} {
		var u SessionUpdate
		if err := json.Unmarshal([]byte(c.frame), &u); err != nil {
			t.Fatal(err)
		}
		got, ok := u.GuardianReview()
		if ok != c.ok || got != c.want {
			t.Errorf("%s:\n got %+v %v\nwant %+v %v", c.frame, got, ok, c.want, c.ok)
		}
	}
}

// UnwrapShell takes off the shell a command runs in and one level of its
// quotes; anything that is not such a wrapper stays as it is.
func TestUnwrapShell(t *testing.T) {
	for in, want := range map[string]string{
		`/bin/zsh -lc "docker compose up -d"`:  "docker compose up -d",
		`/bin/bash -lc 'git status'`:           "git status",
		`bash -c ls`:                           "ls",
		`sh -c "echo \"hi\" \$HOME"`:           `echo "hi" $HOME`,
		`/bin/bash -lc 'echo it'\''s'`:         `echo it's`,
		`/usr/local/bin/zsh -l -c "make test"`: "make test",
		`  /bin/zsh -lc "npm test"  `:          "npm test",
		`/bin/zsh script.sh`:                   "/bin/zsh script.sh",
		`/bin/zsh -l`:                          "/bin/zsh -l",
		`python -c "print(1)"`:                 `python -c "print(1)"`,
		`git status`:                           "git status",
		`/bin/zsh -lc "a" && b`:                `/bin/zsh -lc "a" && b`,
		`/bin/zsh -lc "a" "b"`:                 `/bin/zsh -lc "a" "b"`,
		`/bin/zsh -lc 'a' 'b'`:                 `/bin/zsh -lc 'a' 'b'`,
		`/bin/zsh --login -c "x"`:              "x",
		`bash -c`:                              "bash -c",
		` git status `:                         " git status ",
		// Something outside the script would run: no wrapper.
		`/bin/$(rm -rf x)/bash -c "git status"`: `/bin/$(rm -rf x)/bash -c "git status"`,
		`bash -x;echo -c "git status"`:          `bash -x;echo -c "git status"`,
		"bash -`rm`c \"git status\"":            "bash -`rm`c \"git status\"",
	} {
		if got := UnwrapShell(in); got != want {
			t.Errorf("UnwrapShell(%q) = %q, want %q", in, got, want)
		}
	}
}

// CommandOf reads every form a harness gives a command in: a string, an
// argv array (joined so a shell reads the same words back), Antigravity's
// CommandLine; the script is what a shell wrapper runs.
func TestCommandOf(t *testing.T) {
	for _, c := range []struct{ in, raw, script string }{
		{`{"command":"ls -la"}`, "ls -la", "ls -la"},
		{`{"command":"/bin/zsh -lc \"git push\"","cwd":"/x"}`, `/bin/zsh -lc "git push"`, "git push"},
		{`{"command":["bash","-lc","git push"]}`, `bash -lc 'git push'`, "git push"},
		{`{"command":["git","push"]}`, "git push", "git push"},
		{`{"command":["ls","my dir","it's"]}`, `ls 'my dir' 'it'\''s'`, `ls 'my dir' 'it'\''s'`},
		{`{"CommandLine":"git status --short"}`, "git status --short", "git status --short"},
		{`{"path":"/x"}`, "", ""},
		{`{"command":[]}`, "", ""},
		{``, "", ""},
	} {
		raw, script := CommandOf(json.RawMessage(c.in))
		if raw != c.raw || script != c.script {
			t.Errorf("CommandOf(%s) = %q, %q; want %q, %q", c.in, raw, script, c.raw, c.script)
		}
		if raw != "" && UnwrapShell(raw) != script {
			t.Errorf("CommandOf(%s): UnwrapShell(raw) = %q, want the script %q", c.in, UnwrapShell(raw), script)
		}
	}
}

// MCPTool reads Claude's permission request only with the server it names
// in _meta: the tool's name alone cannot be split where a server's name
// holds "__" (issue #48).
func TestMCPToolClaude(t *testing.T) {
	meta := func(server string) json.RawMessage {
		return json.RawMessage(`{"claudeCode":{"toolName":"mcp__a__b__c","mcpServer":{"name":"` + server + `","source":"dynamic"}}}`)
	}
	for _, c := range []struct {
		name         string
		tc           ToolCallInfo
		server, tool string
		ok           bool
	}{
		{"server in meta", ToolCallInfo{Name: "mcp__a__b__c", RawInput: json.RawMessage(`{"x":1}`), Meta: meta("a__b")}, "a__b", "c", true},
		{"name from meta", ToolCallInfo{Meta: meta("a")}, "a", "b__c", true},
		{"normalised server", ToolCallInfo{Name: "mcp__my_tools__echo", Meta: meta("my tools")}, "my tools", "echo", true},
		{"other server", ToolCallInfo{Name: "mcp__a__b__c", Meta: meta("z")}, "", "", false},
		{"no server", ToolCallInfo{Name: "mcp__sulky__commit", Meta: json.RawMessage(`{"claudeCode":{"toolName":"mcp__sulky__commit"}}`)}, "", "", false},
		{"not an MCP tool", ToolCallInfo{Name: "Bash", Meta: meta("a")}, "", "", false},
	} {
		server, tool, args, ok := c.tc.MCPTool()
		if server != c.server || tool != c.tool || ok != c.ok || (ok && string(args) != string(c.tc.RawInput)) {
			t.Errorf("%s: %q %q %s %v", c.name, server, tool, args, ok)
		}
	}
}

// MCPServer also names the server of Claude's tool_call frames, which
// carry no mcpServer: their title says it, checked against the name.
func TestMCPServer(t *testing.T) {
	claude := func(name, title string) ToolCallInfo {
		return ToolCallInfo{Title: title, Meta: json.RawMessage(`{"claudeCode":{"toolName":"` + name + `"}}`)}
	}
	for _, c := range []struct {
		name string
		tc   ToolCallInfo
		want string
	}{
		{"claude stream", claude("mcp__echo__ask", "echo: ask"), "echo"},
		{"claude stream, normalised", claude("mcp__claude_ai_Slack__send", "claude.ai Slack: send"), "claude.ai Slack"},
		{"claude stream, __ in the name", claude("mcp__a__b__c", "a__b: c"), "a__b"},
		{"title of another tool", claude("mcp__echo__ask", "echo: whoami"), ""},
		{"no title", claude("mcp__echo__ask", ""), ""},
		{"not an MCP tool", claude("Bash", "echo: ask"), ""},
		{"claude permission", ToolCallInfo{Name: "mcp__my_tools__echo", Meta: json.RawMessage(`{"claudeCode":{"mcpServer":{"name":"my tools"}}}`)}, "my tools"},
		{"codex", ToolCallInfo{Title: "echo: ask", RawInput: json.RawMessage(`{"server":"echo","tool":"ask","arguments":{}}`),
			Meta: json.RawMessage(`{"is_mcp_tool_call":true}`)}, "echo"},
		{"antigravity", ToolCallInfo{Name: AntigravityMCPToolName, RawInput: json.RawMessage(`{"ServerName":"echo","ToolName":"ask"}`)}, "echo"},
	} {
		if got := c.tc.MCPServer(); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// MCPQuestion reads Codex' permission request for a message-only MCP
// form (docs/spikes/codex.md "MCP servers' elicitations").
func TestMCPQuestion(t *testing.T) {
	server, msg, ok := ToolCallInfo{RawInput: json.RawMessage(`{"serverName":"echo","description":"Continue?","schema":{"type":"object","properties":{}}}`)}.MCPQuestion()
	if !ok || server != "echo" || msg != "Continue?" {
		t.Errorf("%q %q %v", server, msg, ok)
	}
	if _, _, ok := (ToolCallInfo{RawInput: json.RawMessage(`{"command":"ls"}`)}).MCPQuestion(); ok {
		t.Error("a command read as an MCP question")
	}
}

// TestStepsEntries: Antigravity's update_steps calls are read as the
// checklist (frames as agy 1.6.6 sent them); other tools are not.
func TestStepsEntries(t *testing.T) {
	steps := `{"steps":[{"status":"done","title":"Create a.txt"},{"status":"in_progress","title":"Create b.txt"},{"status":"pending","title":"Create c.txt"}]}`
	for _, kind := range []string{"tool_call", "tool_call_update"} {
		u := SessionUpdate{SessionUpdate: kind, Name: "update_steps", Kind: "other", Title: "Run update_steps", RawInput: json.RawMessage(steps)}
		es, ok := u.StepsEntries()
		want := []PlanEntry{{Content: "Create a.txt", Status: "completed"}, {Content: "Create b.txt", Status: "in_progress"}, {Content: "Create c.txt", Status: "pending"}}
		if !ok || len(es) != 3 || es[0] != want[0] || es[1] != want[1] || es[2] != want[2] {
			t.Fatalf("%s: %+v %v", kind, es, ok)
		}
	}
	if es, ok := (&SessionUpdate{SessionUpdate: "tool_call", Name: "update_steps", RawInput: json.RawMessage(`{"steps":[]}`)}).StepsEntries(); !ok || len(es) != 0 {
		t.Fatalf("empty list: %+v %v", es, ok)
	}
	for _, u := range []SessionUpdate{
		{SessionUpdate: "tool_call", Name: "write_file", RawInput: json.RawMessage(steps)},
		{SessionUpdate: "tool_call", Name: "update_steps", RawInput: json.RawMessage(`{}`)},
		{SessionUpdate: "tool_call", Name: "update_steps"},
		{SessionUpdate: "plan", Name: "update_steps", RawInput: json.RawMessage(steps)},
	} {
		if _, ok := u.StepsEntries(); ok {
			t.Fatalf("read as a checklist: %+v", u)
		}
	}
}
