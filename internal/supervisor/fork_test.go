package supervisor

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/eventlog"
)

// TestForkCopyLeavesReopenedHistory: what session/load replays, and what
// a session/resume sends before its answer, stays out of a fork's copy;
// the turns after it come along.
func TestForkCopyLeavesReopenedHistory(t *testing.T) {
	for _, method := range []string{"session/load", "session/resume"} {
		frames := []struct{ dir, frame string }{
			{"out", `{"jsonrpc":"2.0","id":"c-1","method":"` + method + `","params":{"sessionId":"acp-1"}}`},
			{"in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"old answer"}}}}`},
			{"in", `{"jsonrpc":"2.0","id":"c-1","result":{}}`},
			{"out", `{"jsonrpc":"2.0","id":"c-2","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[{"type":"text","text":"hi"}]}}`},
			{"in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"new answer"}}}}`},
			{"in", `{"jsonrpc":"2.0","id":"c-2","result":{"stopReason":"end_turn"}}`},
		}
		var envs []eventlog.Envelope
		for i, f := range frames {
			envs = append(envs, eventlog.Envelope{Seq: int64(i + 1), Dir: f.dir, Frame: json.RawMessage(f.frame)})
		}
		var got strings.Builder
		for _, e := range forkCopy(envs, 0) {
			got.Write(e.Frame)
		}
		if strings.Contains(got.String(), "old answer") || strings.Contains(got.String(), method) {
			t.Errorf("%s: the reopened history was copied: %s", method, got.String())
		}
		if !strings.Contains(got.String(), "new answer") || !strings.Contains(got.String(), "end_turn") {
			t.Errorf("%s: the turn after it is missing: %s", method, got.String())
		}
	}
}
