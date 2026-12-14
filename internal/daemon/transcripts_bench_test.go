package daemon

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

// benchLog writes a log of about 7 MB (the size of a long real session),
// or copies SULKY_BENCH_LOG (only read) to dir, and returns its path.
func benchLog(b *testing.B, dir string) string {
	b.Helper()
	path := filepath.Join(dir, "events.jsonl")
	if src := os.Getenv("SULKY_BENCH_LOG"); src != "" {
		in, err := os.Open(src)
		if err != nil {
			b.Fatal(err)
		}
		defer in.Close()
		out, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			b.Fatal(err)
		}
		if _, err := io.Copy(out, in); err != nil {
			b.Fatal(err)
		}
		out.Close()
		return path
	}
	l := newSynthLog(b, path, "s")
	for n := 0; ; n++ {
		l.turn(b, n, 40, 2)
		if fi, _ := os.Stat(path); fi.Size() >= 7<<20 {
			break
		}
	}
	l.w.Close()
	return path
}

// BenchmarkTranscriptFold is session.transcript before the cache: the
// whole log folded on every call (500 entries asked for, like the app).
func BenchmarkTranscriptFold(b *testing.B) {
	path := benchLog(b, b.TempDir())
	fi, _ := os.Stat(path)
	b.SetBytes(fi.Size())
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		freshTail(b, "s", path, 0, 500)
	}
}

// BenchmarkTranscriptCached is one session.transcript call on a warm
// cache after about 50 envelopes were appended to the log. Bytes are the
// appended ones: what a call reads.
func BenchmarkTranscriptCached(b *testing.B) {
	dir := b.TempDir()
	base := benchLog(b, dir)
	data, err := os.ReadFile(base)
	if err != nil {
		b.Fatal(err)
	}
	path := filepath.Join(dir, "live.jsonl")
	var c transcriptCache
	var l *synthLog
	turn := 1
	// fresh copy of the base log and a warm cache, so the log does not
	// grow without bound over b.N
	reset := func() {
		if l != nil {
			l.w.Close()
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			b.Fatal(err)
		}
		c = transcriptCache{}
		if _, _, _, _, err := c.tail("s", path, 0, 500, ""); err != nil {
			b.Fatal(err)
		}
		l = newSynthLog(b, path, "s")
	}
	appendTurn := func() int64 {
		before, _ := os.Stat(path)
		l.turn(b, turn, 42, 2) // 51 envelopes (turn%3 == 1: no permission)
		turn += 3
		after, _ := os.Stat(path)
		return after.Size() - before.Size()
	}
	reset()
	b.SetBytes(appendTurn())
	if _, _, _, _, err := c.tail("s", path, 0, 500, ""); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		if i%200 == 199 {
			reset()
		}
		appendTurn()
		b.StartTimer()
		if _, _, _, _, err := c.tail("s", path, 0, 500, ""); err != nil {
			b.Fatal(err)
		}
	}
}
