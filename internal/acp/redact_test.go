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
