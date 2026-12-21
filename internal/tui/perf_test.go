package tui

// Performance benchmarks for the TUI's render path (task pf-u1). They stage
// a long transcript and a streaming message and measure what a frame costs:
//
//	go test ./internal/tui -run '^$' -bench 'Benchmark(View|Stream|Append|Markdown|Blocks)' -benchtime 20x

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
)

// benchTranscript stages n entries of a session's transcript: a prompt,
// then turns of a Markdown message, a completed command and a turn end,
// like a real session's trail.
func benchTranscript(n int) []attention.Entry {
	now := galleryNow.UnixMilli()
	es := []attention.Entry{{Seq: 1, Kind: attention.KindPrompt, Text: "run the tests and report what failed", TS: now - 900000}}
	seq := int64(2)
	for i := 0; len(es) < n; i++ {
		es = append(es,
			attention.Entry{Seq: seq, Kind: attention.KindMessage, TS: now - 800000 + int64(i)*2000,
				Text: fmt.Sprintf("## Step %d\n\nI'll run the tests now and check the result.\n\n- first the **build**\n- then `npm test`\n\n```console\n$ npm test\n```\n", i)},
			attention.Entry{Seq: seq + 1, Kind: attention.KindToolCall, TS: now - 799000 + int64(i)*2000,
				Text: "Run npm test", ToolCallID: fmt.Sprintf("call-%d", i), ToolKind: "execute", ToolStatus: "completed",
				Command: "npm test", Cwd: "/repo", StartedTS: now - 798000 + int64(i)*2000, EndedTS: now - 797000 + int64(i)*2000},
			attention.Entry{Seq: seq + 2, Kind: attention.KindTurnEnd, TS: now - 796000 + int64(i)*2000, Text: "end_turn"})
		seq += 3
	}
	return es[:n]
}

// benchModel is setup with a staged transcript, without a *testing.T.
func benchModel(b testing.TB, entries []attention.Entry) *Model {
	b.Helper()
	f := fixture()
	f.data[api.MSessionTranscript] = api.SessionTranscriptResult{Entries: entries, LastSeq: int64(len(entries))}
	m := newTestModel(func() (Conn, error) { return f, nil })
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	runCmds(m, m.Init(), 0)
	return m
}

// runCmds runs a command's message back into the model like drive, without
// the deadline (a benchmark has none) and skipping the blocking commands.
func runCmds(m *Model, cmd tea.Cmd, depth int) {
	if depth > 6 || cmd == nil || blocks(cmd) {
		return
	}
	switch msg := cmd().(type) {
	case nil:
	case tea.BatchMsg:
		for _, c := range msg {
			runCmds(m, c, depth+1)
		}
	default:
		_, next := m.Update(msg)
		runCmds(m, next, depth+1)
	}
}

// BenchmarkViewLongTranscript renders the overview's pane over a 400-entry
// transcript, frame after frame: the trail is rebuilt and drawn per frame.
func BenchmarkViewLongTranscript(b *testing.B) {
	m := benchModel(b, benchTranscript(400))
	if !strings.Contains(m.render(), "Step 132") {
		b.Fatal("the staged transcript is not in the pane")
	}
	b.ReportAllocs()
	for b.Loop() {
		m.render()
	}
}

// BenchmarkStreamChunks streams one message in 100-byte chunks into a
// 300-entry transcript, rendering after every chunk as Bubble Tea does.
func BenchmarkStreamChunks(b *testing.B) {
	entries := benchTranscript(300)
	m := benchModel(b, entries)
	t := m.transcripts["s1"]
	b.ReportAllocs()
	for b.Loop() {
		t.entries = append([]attention.Entry(nil), entries...)
		t.open, t.lastSeq, t.builds = nil, 0, nil
		for i := range 100 {
			appendEntry(t, attention.Entry{Seq: 9000 + int64(i), Kind: attention.KindMessage, TS: galleryNow.UnixMilli(),
				Text: strings.Repeat("streaming chunk text. ", 6)}, "m-stream")
			m.render()
		}
	}
}

// BenchmarkAppendEntryChunks appends one message in 100-byte chunks: the
// join of a streaming message, quadratic in its length before the fix.
func BenchmarkAppendEntryChunks(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		tr := &transcript{}
		for i := range 1000 {
			appendEntry(tr, attention.Entry{Seq: int64(i), Kind: attention.KindMessage, Text: strings.Repeat("x", 100)}, "m")
		}
		if len(tr.entries) != 1 || len(tr.entries[0].Text) != 100000 {
			b.Fatal("chunks did not join")
		}
	}
}

// BenchmarkRenderMarkdown renders a 4 KB Markdown message, as every frame
// of a streaming message does before the cache.
func BenchmarkRenderMarkdown(b *testing.B) {
	md := strings.Repeat("## Heading\n\nA paragraph with **bold**, `code` and a [link](https://example.org).\n\n- a list item\n- another one\n\n", 20)
	b.ReportAllocs()
	for b.Loop() {
		renderMarkdown(md, 100)
	}
}

// BenchmarkBuildBlocks groups a 400-entry transcript into blocks, as every
// frame's pane does before the cache.
func BenchmarkBuildBlocks(b *testing.B) {
	entries := benchTranscript(400)
	runs := []run{{entries: entries}}
	ac := trailCtx{now: galleryNow, model: benchModel(b, nil).modelLabel}
	b.ReportAllocs()
	for b.Loop() {
		buildBlocks(runs, "", ac)
	}
}
