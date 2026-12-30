package acp

import (
	"strings"
	"testing"
)

func TestRedactSecrets(t *testing.T) {
	frame := `{"jsonrpc":"2.0","id":"x1","method":"session/new","params":{"cwd":"/w","mcpServers":[` +
		`{"name":"gh","command":"gh-mcp","args":[],"env":[{"name":"GH_TOKEN","value":"ghp-1"}]},` +
		`{"type":"http","name":"docs","url":"https://d","headers":[{"name":"Authorization","value":"Bearer t-2"}]}]}}`
	out, ok := RedactSecrets([]byte(frame))
	s := string(out)
	if !ok || strings.Contains(s, "ghp-1") || strings.Contains(s, "t-2") || !strings.Contains(s, `"GH_TOKEN"`) ||
		!strings.Contains(s, `"Authorization"`) || !strings.Contains(s, `"cwd":"/w"`) || !strings.Contains(s, `"id":"x1"`) {
		t.Fatalf("redacted: %s %v", s, ok)
	}
	for _, f := range []string{
		`{"jsonrpc":"2.0","id":1,"method":"session/prompt","params":{"prompt":[]}}`,
		`{"jsonrpc":"2.0","id":1,"method":"session/new","params":{"cwd":"/w","mcpServers":[{"name":"a","command":"c","args":[],"env":[]}]}}`,
		`not json`,
	} {
		if _, ok := RedactSecrets([]byte(f)); ok {
			t.Errorf("nothing to hide in %s", f)
		}
	}
}

func TestLogOnly(t *testing.T) {
	frame := `{"jsonrpc":"2.0","id":"x1","method":"session/prompt","params":{"sessionId":"a","prompt":[{"type":"text","text":"hi"}],` +
		`"_meta":{"sulky/from":{"session":"s1","workspace":"p/plan"}}}}`
	out, ok := LogOnly([]byte(frame))
	s := string(out)
	if !ok || strings.Contains(s, "sulky/from") || strings.Contains(s, "_meta") || !strings.Contains(s, `"text":"hi"`) || !strings.Contains(s, `"id":"x1"`) {
		t.Fatalf("for the agent: %s %v", s, ok)
	}
	other := `{"jsonrpc":"2.0","id":"x1","method":"session/prompt","params":{"sessionId":"a","prompt":[],"_meta":{"sulky/from":{},"x":1}}}`
	if out, ok := LogOnly([]byte(other)); !ok || string(out) != `{"id":"x1","jsonrpc":"2.0","method":"session/prompt","params":{"_meta":{"x":1},"prompt":[],"sessionId":"a"}}` {
		t.Fatalf("other _meta kept: %s %v", out, ok)
	}
	for _, f := range []string{
		`{"jsonrpc":"2.0","id":1,"method":"session/prompt","params":{"prompt":[{"type":"text","text":"sulky/from"}]}}`,
		`{"jsonrpc":"2.0","id":1,"method":"session/cancel","params":{"_meta":{"sulky/from":{}}}}`,
		`not json "sulky/from"`,
	} {
		if _, ok := LogOnly([]byte(f)); ok {
			t.Errorf("nothing for the log alone in %s", f)
		}
	}
}

// The frames Conn sends for session/new, load, resume and fork are
// redacted; the quick check before decoding must never let one through.
func TestRedactSecretsConnFrames(t *testing.T) {
	servers := []MCPServer{
		{Name: "gh", Command: "gh-mcp", Env: []EnvVariable{{Name: "GH_TOKEN", Value: "ghp-1<&>"}}},
		{Type: "http", Name: "docs", URL: "https://d", Headers: []HTTPHeader{{Name: "Authorization", Value: "Bearer t-2"}}},
	}
	for method, params := range map[string]any{
		MethodSessionNew:    NewSessionParams{CWD: "/w", MCPServers: servers},
		MethodSessionLoad:   LoadSessionParams{SessionID: "s", CWD: "/w", MCPServers: servers},
		MethodSessionResume: LoadSessionParams{SessionID: "s", CWD: "/w", MCPServers: servers},
		MethodSessionFork:   ForkSessionParams{SessionID: "s", CWD: "/w", MCPServers: servers, CursorID: "c1"},
	} {
		frame, err := NewRequest("x1", method, params)
		if err != nil {
			t.Fatal(err)
		}
		out, ok := RedactSecrets(frame)
		if !ok || strings.Contains(string(out), "ghp-1") || strings.Contains(string(out), "t-2") {
			t.Fatalf("%s: %s %v", method, out, ok)
		}
	}
	// A prompt that talks about the methods is no session/new.
	frame, _ := NewRequest("x2", MethodSessionPrompt, map[string]any{"prompt": []map[string]string{{"type": "text", "text": `call "session/new" with "mcpServers"`}}})
	if _, ok := RedactSecrets(frame); ok {
		t.Fatalf("a prompt was redacted: %s", frame)
	}
}

func BenchmarkRedactSecretsPrompt(b *testing.B) {
	frame, _ := NewRequest("x2", MethodSessionPrompt, map[string]any{"prompt": []map[string]string{{"type": "text", "text": strings.Repeat("a long prompt ", 100000)}}})
	b.SetBytes(int64(len(frame)))
	b.ReportAllocs()
	for b.Loop() {
		RedactSecrets(frame)
	}
}
