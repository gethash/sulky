package attention

import (
	"encoding/json"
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
// the daemon's share of the time a click in the app waits for. The chat
// log is turns of streamed text and calls without output; the tools log
// is shaped after Claude's Bash and Edit calls, whose output and diffs
// make up most of a real log.
//
// SULKY_BENCH_LOG=<path> benchmarks a real file instead; it is only read.
func BenchmarkNewTranscript(b *testing.B) {
	for _, shape := range benchShapes {
		b.Run(shape.name, func(b *testing.B) {
			path := benchLogPath(b, shape.tools)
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
		})
	}
}

// BenchmarkLivePath measures what the supervisor does with each envelope
// of a live session besides the store and the bus: fold it, take its
// command facts, read the text or files its event carries and dispatch
// the agent's frames (livePublish). The log is read into memory first.
func BenchmarkLivePath(b *testing.B) {
	for _, shape := range benchShapes {
		b.Run(shape.name, func(b *testing.B) {
			envs := readBenchEnvs(b, benchLogPath(b, shape.tools))
			var size int64
			for _, e := range envs {
				size += int64(len(e.Frame))
			}
			b.SetBytes(size)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				s, cmds := New("s", 0), NewCommandFacts()
				for _, e := range envs {
					livePublish(e, s.Fold(e), cmds)
				}
			}
		})
	}
}

// BenchmarkLargeToolOutput is one tool_call_update that carries 1.5 MB of
// command output (Codex's rawOutput holds it twice over, formatted and
// aggregated), through the live path and the transcript.
func BenchmarkLargeToolOutput(b *testing.B) {
	envs := largeOutputEnvs()
	b.SetBytes(int64(len(envs[len(envs)-1].Frame)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s, cmds, t := New("s", 0), NewCommandFacts(), NewTranscript("s")
		for _, e := range envs {
			livePublish(e, s.Fold(e), cmds)
			t.Add(e)
		}
	}
}

// livePublish is the supervisor's work on one folded envelope (readLoop,
// publish) without the store and the bus.
func livePublish(e eventlog.Envelope, r Result, cmds *CommandFacts) {
	for _, id := range cmds.Add(e, r) {
		_, _ = cmds.Info(id)
	}
	f := FrameOf(e, r)
	switch r.Index.Kind {
	case KindMessage, KindThought:
		_, _ = f.Chunk()
	case KindToolCall, KindToolUpdate, KindSubagent, KindPermission:
		_ = f.Files()
	}
	if e.Dir == eventlog.DirIn {
		_, _ = f.Message()
	}
}

var benchShapes = []struct {
	name  string
	tools bool
}{{"chat", false}, {"tools", true}}

// benchLogPath is SULKY_BENCH_LOG, or a written log of about 7 MB.
func benchLogPath(b *testing.B, tools bool) string {
	b.Helper()
	if path := os.Getenv("SULKY_BENCH_LOG"); path != "" {
		return path
	}
	path := filepath.Join(b.TempDir(), "events.jsonl")
	writeBenchLog(b, path, 7<<20, tools)
	return path
}

func readBenchEnvs(b *testing.B, path string) []eventlog.Envelope {
	b.Helper()
	var envs []eventlog.Envelope
	if err := eventlog.Read(path, 0, func(e eventlog.Envelope) error {
		e.Frame = append(json.RawMessage(nil), e.Frame...)
		envs = append(envs, e)
		return nil
	}); err != nil {
		b.Fatal(err)
	}
	return envs
}

// writeBenchLog writes benchFrames to path until the file reaches size.
func writeBenchLog(b *testing.B, path string, size int64, tools bool) {
	b.Helper()
	w, err := eventlog.OpenWriter(path)
	if err != nil {
		b.Fatal(err)
	}
	defer w.Close()
	if _, err := w.AppendSys(eventlog.Sys{Event: "started", PID: 42}); err != nil {
		b.Fatal(err)
	}
	for _, f := range benchFrames(size, tools) {
		if _, err := w.Append(f.dir, f.frame); err != nil {
			b.Fatal(err)
		}
	}
}

// benchEnvs is benchFrames as envelopes with a fixed clock, after the
// harness's start: the same input on every run.
func benchEnvs(size int64, tools bool) []eventlog.Envelope {
	sys, _ := json.Marshal(eventlog.Sys{Event: eventlog.SysStarted, PID: 42})
	envs := []eventlog.Envelope{{Seq: 1, TS: benchEpoch, Dir: eventlog.DirSys, Frame: sys}}
	for _, f := range benchFrames(size, tools) {
		n := int64(len(envs)) + 1
		envs = append(envs, eventlog.Envelope{Seq: n, TS: benchEpoch + 7*n, Dir: f.dir, Frame: f.frame})
	}
	return envs
}

const benchEpoch = 1_766_000_000_000

type benchFrame struct {
	dir   string
	frame []byte
}

// benchFrames are turns shaped like a Claude session's, until their
// frames (and the envelopes around them) reach size: a prompt, a streamed
// answer, a tool call with its update and the turn's end. With tools,
// every turn also runs a command whose output comes as Claude's Bash
// sends it (the tool response in _meta, then rawOutput and a fenced
// content), and edits a file (rawInput, then a diff); every 16th turn's
// command is Codex-shaped instead (rawOutput with formatted and
// aggregated output) and puts out 200 KB.
func benchFrames(size int64, tools bool) []benchFrame {
	upd := func(u string) []byte {
		return []byte(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":` + u + `}}`)
	}
	str := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	chunk := strings.Repeat("some streamed words ", 4)
	var out []benchFrame
	var written int64
	for turn := 0; written < size; turn++ {
		id := fmt.Sprintf("b-%d", turn)
		tc := fmt.Sprintf("t%d", turn)
		frames := []benchFrame{{"out", []byte(`{"jsonrpc":"2.0","id":"` + id + `","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[{"type":"text","text":"please look at turn ` + id + `"}]}}`)}}
		for i := 0; i < 40; i++ {
			frames = append(frames, benchFrame{"in", upd(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"` + chunk + `"}}`)})
		}
		frames = append(frames,
			benchFrame{"in", upd(`{"sessionUpdate":"tool_call","toolCallId":"` + tc + `","title":"Run ls","kind":"execute","status":"pending"}`)},
			benchFrame{"in", upd(`{"sessionUpdate":"tool_call_update","toolCallId":"` + tc + `","status":"completed"}`)},
		)
		if tools {
			frames = append(frames, benchToolFrames(turn, upd, str)...)
		}
		frames = append(frames, benchFrame{"in", []byte(`{"jsonrpc":"2.0","id":"` + id + `","result":{"stopReason":"end_turn"}}`)})
		for _, f := range frames {
			written += int64(len(f.frame)) + 50 // the envelope around it
		}
		out = append(out, frames...)
	}
	return out
}

func benchToolFrames(turn int, upd func(string) []byte, str func(string) string) []benchFrame {
	bash := fmt.Sprintf("tb%d", turn)
	edit := fmt.Sprintf("te%d", turn)
	file := fmt.Sprintf("/repo/internal/pkg%d/file.go", turn%7)
	var lines []string
	for i := 0; i < 120; i++ {
		lines = append(lines, fmt.Sprintf("ok  \tgithub.com/example/repo/internal/pkg%d\t0.%03ds", i, i*7%1000))
	}
	output := strings.Join(lines, "\n")
	command := "cd /repo && go test ./..."
	var frames []benchFrame
	add := func(u string) { frames = append(frames, benchFrame{"in", upd(u)}) }
	if turn%16 == 15 {
		big := strings.Repeat(output+"\n", 200<<10/len(output))
		add(`{"sessionUpdate":"tool_call","toolCallId":"` + bash + `","title":"go test ./...","kind":"execute","status":"in_progress","name":"exec_command","rawInput":{"command":["/bin/zsh","-lc","go test ./..."],"cwd":"/repo"}}`)
		add(`{"sessionUpdate":"tool_call_update","toolCallId":"` + bash + `","status":"completed","rawOutput":{"formatted_output":` + str(big) + `,"aggregated_output":` + str(big) + `,"stdout":` + str(big) + `,"stderr":"","exit_code":0},"_meta":{"terminal_exit":{"exit_code":0}}}`)
	} else {
		add(`{"sessionUpdate":"tool_call","toolCallId":"` + bash + `","name":"Bash","rawInput":{},"status":"pending","title":"Terminal","kind":"execute","content":[],"_meta":{"claudeCode":{"toolName":"Bash"}}}`)
		add(`{"sessionUpdate":"tool_call_update","toolCallId":"` + bash + `","title":` + str(command) + `,"rawInput":{"command":` + str(command) + `,"description":"Run the tests"}}`)
		add(`{"sessionUpdate":"tool_call_update","toolCallId":"` + bash + `","title":"go test ./...","content":[{"type":"content","content":{"type":"text","text":"Run the tests"}}],"rawInput":{"command":` + str(command) + `,"description":"Run the tests"}}`)
		add(`{"sessionUpdate":"tool_call_update","toolCallId":"` + bash + `","_meta":{"claudeCode":{"toolName":"Bash","toolResponse":{"stdout":` + str(output) + `,"stderr":"","interrupted":false}}}}`)
		add(`{"sessionUpdate":"tool_call_update","toolCallId":"` + bash + `","status":"completed","rawOutput":` + str(output) + `,"content":[{"type":"content","content":{"type":"text","text":` + str("```console\n"+output+"\n```") + `}}]}`)
	}
	old := strings.Repeat("\tx := compute(a, b)\n", 60)
	neu := strings.Repeat("\tx := computeFast(a, b)\n", 60)
	add(`{"sessionUpdate":"tool_call","toolCallId":"` + edit + `","name":"Edit","title":"Edit ` + file + `","kind":"edit","status":"pending","locations":[{"path":"` + file + `","line":12}],"rawInput":{"file_path":"` + file + `","old_string":` + str(old) + `,"new_string":` + str(neu) + `}}`)
	add(`{"sessionUpdate":"tool_call_update","toolCallId":"` + edit + `","status":"completed","content":[{"type":"diff","path":"` + file + `","oldText":` + str(old) + `,"newText":` + str(neu) + `}],"locations":[{"path":"` + file + `","line":12}]}`)
	return frames
}

// largeOutputEnvs is a prompt, a Codex command call and its completing
// update with 1.5 MB of output.
func largeOutputEnvs() []eventlog.Envelope {
	big := strings.Repeat("ok  \tgithub.com/example/repo/internal/pkg\t0.123s\n", 1536<<10/48)
	str := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	upd := func(u string) json.RawMessage {
		return json.RawMessage(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":` + u + `}}`)
	}
	sys, _ := json.Marshal(eventlog.Sys{Event: eventlog.SysStarted, PID: 42})
	return []eventlog.Envelope{
		{Seq: 1, TS: benchEpoch, Dir: eventlog.DirSys, Frame: sys},
		{Seq: 2, TS: benchEpoch + 1, Dir: "out", Frame: json.RawMessage(`{"jsonrpc":"2.0","id":"p1","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[{"type":"text","text":"run the tests"}]}}`)},
		{Seq: 3, TS: benchEpoch + 2, Dir: "in", Frame: upd(`{"sessionUpdate":"tool_call","toolCallId":"c1","title":"go test ./...","kind":"execute","status":"in_progress","name":"exec_command","rawInput":{"command":["/bin/zsh","-lc","go test ./..."],"cwd":"/repo"}}`)},
		{Seq: 4, TS: benchEpoch + 3, Dir: "in", Frame: upd(`{"sessionUpdate":"tool_call_update","toolCallId":"c1","status":"completed","rawOutput":{"formatted_output":` + str(big) + `,"aggregated_output":` + str(big) + `,"exit_code":0},"_meta":{"terminal_exit":{"exit_code":0}}}`)},
	}
}
