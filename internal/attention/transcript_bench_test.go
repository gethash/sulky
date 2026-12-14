package attention

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/eventlog"
)

// BenchmarkNewTranscript measures what session.transcript does per call:
// read the whole events.jsonl, fold it into a transcript and cut the tail
// the app asks for. A real log of a long session is several MB, so this is
// the daemon's share of the time a click in the app waits for.
//
// SULKY_BENCH_LOG=<path> benchmarks a real file instead; it is only read.
func BenchmarkNewTranscript(b *testing.B) {
	path := os.Getenv("SULKY_BENCH_LOG")
	if path == "" {
		path = filepath.Join(b.TempDir(), "events.jsonl")
		writeBenchLog(b, path, 7<<20)
	}
	fi, err := os.Stat(path)
	if err != nil {
		b.Fatal(err)
	}
	b.SetBytes(fi.Size())
	b.ReportAllocs()
	b.ResetTimer()
	var n int
	for i := 0; i < b.N; i++ {
		t := NewTranscript("s")
		if err := eventlog.Read(path, 0, func(e eventlog.Envelope) error { t.Add(e); return nil }); err != nil {
			b.Fatal(err)
		}
		es, _ := t.TailBefore(0, 500)
		n = len(es)
	}
	b.ReportMetric(float64(n), "entries")
}

// writeBenchLog writes turns shaped like a Claude session's until the file
// reaches size: a prompt, a streamed answer, a tool call with its update and
// the turn's end.
func writeBenchLog(b *testing.B, path string, size int64) {
	b.Helper()
	w, err := eventlog.OpenWriter(path)
	if err != nil {
		b.Fatal(err)
	}
	defer w.Close()
	if _, err := w.AppendSys(eventlog.Sys{Event: "started", PID: 42}); err != nil {
		b.Fatal(err)
	}
	upd := func(u string) []byte {
		return []byte(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":` + u + `}}`)
	}
	type rec struct {
		dir   string
		frame []byte
	}
	chunk := strings.Repeat("some streamed words ", 4)
	var written int64
	for turn := 0; written < size; turn++ {
		id := fmt.Sprintf("b-%d", turn)
		tc := fmt.Sprintf("t%d", turn)
		frames := []rec{{"out", []byte(`{"jsonrpc":"2.0","id":"` + id + `","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[{"type":"text","text":"please look at turn ` + id + `"}]}}`)}}
		for i := 0; i < 40; i++ {
			frames = append(frames, rec{"in", upd(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"` + chunk + `"}}`)})
		}
		frames = append(frames,
			rec{"in", upd(`{"sessionUpdate":"tool_call","toolCallId":"` + tc + `","title":"Run ls","kind":"execute","status":"pending"}`)},
			rec{"in", upd(`{"sessionUpdate":"tool_call_update","toolCallId":"` + tc + `","status":"completed"}`)},
			rec{"in", []byte(`{"jsonrpc":"2.0","id":"` + id + `","result":{"stopReason":"end_turn"}}`)},
		)
		for _, f := range frames {
			if _, err := w.Append(f.dir, f.frame); err != nil {
				b.Fatal(err)
			}
			written += int64(len(f.frame)) + 50 // the envelope around it
		}
	}
}
