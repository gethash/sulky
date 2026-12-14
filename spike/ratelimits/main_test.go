package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/eventlog"
	"github.com/gethash/sulky/internal/paths"
)

type frame struct {
	dir   string
	frame string
}

// writeLog writes a session's events.jsonl (one second apart from base)
// and its spec.json under the home.
func writeLog(t *testing.T, l paths.Layout, id, command string, base time.Time, frames []frame) {
	t.Helper()
	if err := os.MkdirAll(l.SessionDir(id), 0o700); err != nil {
		t.Fatal(err)
	}
	spec, _ := json.Marshal(map[string]any{"command": strings.Fields(command), "cwd": "/x"})
	if err := os.WriteFile(l.Spec(id), spec, 0o600); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	for i, f := range frames {
		line, _ := json.Marshal(eventlog.Envelope{Seq: int64(i + 1), TS: base.Add(time.Duration(i) * time.Second).UnixMilli(), Dir: f.dir, Frame: json.RawMessage(f.frame)})
		b.Write(line)
		b.WriteByte('\n')
	}
	if err := os.WriteFile(l.Events(id), b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func handshake(name, version string) []frame {
	return []frame{
		{"sys", `{"event":"started","pid":42}`},
		{"out", `{"jsonrpc":"2.0","id":"b-1","method":"initialize","params":{"protocolVersion":1}}`},
		{"in", `{"jsonrpc":"2.0","id":"b-1","result":{"protocolVersion":1,"agentInfo":{"name":"` + name + `","version":"` + version + `"}}}`},
		{"out", `{"jsonrpc":"2.0","id":"b-2","method":"session/new","params":{"cwd":"/x","mcpServers":[]}}`},
		{"in", `{"jsonrpc":"2.0","id":"b-2","result":{"sessionId":"acp-1"}}`},
	}
}

func prompt(id string) frame {
	return frame{"out", `{"jsonrpc":"2.0","id":"` + id + `","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[{"type":"text","text":"SECRET PROMPT TEXT"}]}}`}
}

func failed(id, message, data string) frame {
	if data != "" {
		data = `,"data":` + data
	}
	return frame{"in", `{"jsonrpc":"2.0","id":"` + id + `","error":{"code":-32603,"message":"` + message + `"` + data + `}}`}
}

func TestScan(t *testing.T) {
	l := paths.Layout{Home: t.TempDir()}
	base := time.Now().Add(-time.Hour).Truncate(time.Second)

	// Claude: a window near its limit, a classified limit with a reset
	// time, an unrelated error and the turn after the reset.
	claude := append(handshake("claude-agent-acp", "0.117.0"),
		frame{"in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"usage_update","used":1,"size":100,"_meta":{"_claude/rateLimit":{"status":"allowed_warning","rateLimitType":"five_hour","resetsAt":4102444800}}}}}`},
		prompt("b-3"),
		failed("b-3", "Internal error", `{"errorKind":"rate_limit","rateLimit":{"resetsAt":4102444800}}`),
		prompt("b-4"),
		failed("b-4", "boom", `{"errorKind":"server_error"}`),
	)
	writeLog(t, l, "claude1", "npx -y @agentclientprotocol/claude-agent-acp", base, claude)

	// OpenCode: the provider's words are no phrase the fold knows
	// (UNCLASSIFIED); the same words in another turn are listed once; a
	// message it does know is classified.
	oc := append(handshake("opencode", "2.5.1"),
		prompt("b-3"),
		failed("b-3", "Provider returned HTTP 429 for model x", ""),
		prompt("b-4"),
		failed("b-4", "Provider returned HTTP 429 for model x", ""),
		prompt("b-5"),
		failed("b-5", "Too Many Requests", ""),
	)
	writeLog(t, l, "oc1", "opencode acp", base.Add(10*time.Minute), oc)

	// Codex: a failed turn it reports on the side, whose text names a
	// limit the fold knows.
	codex := append(handshake("codex-acp", "2.13.0"),
		prompt("b-3"),
		frame{"in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"session_info_update","_meta":{"codex":{"threadStatus":{"type":"systemError"}}}}}}`},
		frame{"in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"You've hit your usage limit."}}}}`},
		frame{"in", `{"jsonrpc":"2.0","id":"b-3","result":{"stopReason":"end_turn"}}`},
	)
	writeLog(t, l, "codex1", "npx -y @agentclientprotocol/codex-acp", base.Add(20*time.Minute), codex)

	// A session that never failed, and one with an unreadable spec.
	writeLog(t, l, "fine1", "agy acp", base, append(handshake("agy", "1.5.29"), prompt("b-3"),
		frame{"in", `{"jsonrpc":"2.0","id":"b-3","result":{"stopReason":"end_turn"}}`}))

	fs, err := Scan(l, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	type want struct{ kind, harness, adapter, session, text string }
	wants := []want{
		{Window, "claude", "claude-agent-acp@0.117.0", "claude1", "five_hour allowed_warning"},
		{Classified, "claude", "claude-agent-acp@0.117.0", "claude1", "Internal error"},
		{Unclassified, "opencode", "opencode@2.5.1", "oc1", "HTTP 429"},
		{Classified, "opencode", "opencode@2.5.1", "oc1", "Too Many Requests"},
		{Classified, "codex", "codex-acp@2.13.0", "codex1", "usage limit"},
	}
	if len(fs) != len(wants) {
		t.Fatalf("%d findings, want %d: %+v", len(fs), len(wants), fs)
	}
	for i, w := range wants {
		f := fs[i]
		if f.Kind != w.kind || f.Harness != w.harness || f.Adapter != w.adapter || f.Session != w.session || !strings.Contains(f.Text, w.text) {
			t.Errorf("finding %d: %+v, want %+v", i, f, w)
		}
	}
	if !fs[1].Resets.Equal(time.Unix(4102444800, 0)) {
		t.Errorf("reset time: %v", fs[1].Resets)
	}

	var out bytes.Buffer
	Report(&out, fs)
	text := out.String()
	for _, s := range []string{"CLASSIFIED", "UNCLASSIFIED", "WINDOW", "3 classified", "1 unclassified", "1 plan windows", "internal/attention"} {
		if !strings.Contains(text, s) {
			t.Errorf("report lacks %q:\n%s", s, text)
		}
	}
	if strings.Contains(text, "SECRET PROMPT TEXT") {
		t.Errorf("the report prints a prompt:\n%s", text)
	}

	// -since keeps only the frames after the cutoff.
	recent, err := Scan(l, base.Add(15*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(recent) != 1 || recent[0].Session != "codex1" {
		t.Fatalf("since: %+v", recent)
	}
}

func TestScanWithoutSessions(t *testing.T) {
	l := paths.Layout{Home: filepath.Join(t.TempDir(), "none")}
	if _, err := Scan(l, time.Time{}); err == nil {
		t.Fatal("a home without sessions is not an error to hide")
	}
	var out bytes.Buffer
	Report(&out, nil)
	if !strings.Contains(out.String(), "no limit seen yet") {
		t.Fatalf("report: %q", out.String())
	}
}
