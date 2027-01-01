package daemon

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestLogFollowerReadsAppendedLines drives the follower directly: lines
// split across polls, an over-long line sent cut once, the byte cap per
// batch, and a truncated file read again from the start.
func TestLogFollowerReadsAppendedLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sulky.log")
	w, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	fl := &logFollower{f: f, path: path}
	defer fl.close()
	var batches [][]string
	poll := func() []string {
		t.Helper()
		batches = nil
		if err := fl.poll(func(l []string) error { batches = append(batches, l); return nil }); err != nil {
			t.Fatal(err)
		}
		return slices.Concat(batches...)
	}
	write := func(s string) {
		if _, err := w.WriteString(s); err != nil {
			t.Fatal(err)
		}
	}

	write("one\ntw")
	if got := poll(); !slices.Equal(got, []string{"one"}) {
		t.Fatalf("first poll: %q", got)
	}
	write("o\n")
	if got := poll(); !slices.Equal(got, []string{"two"}) {
		t.Fatalf("line split across polls: %q", got)
	}
	write(strings.Repeat("z", logPreCut+logChunk) + "\nafter\n")
	if got := poll(); len(got) != 2 || !strings.HasSuffix(got[0], "…") || got[1] != "after" {
		t.Fatalf("over-long line: %d lines", len(got))
	}
	var many strings.Builder
	for i := range 200 {
		fmt.Fprintf(&many, "%03d %s\n", i, strings.Repeat("q", 3000))
	}
	write(many.String())
	if got := poll(); len(got) != 200 || len(batches) < 2 {
		t.Fatalf("600 KB: %d lines in %d batches", len(got), len(batches))
	}
	for _, b := range batches {
		n := 0
		for _, l := range b {
			n += len(l)
		}
		if n > logBatchBytes+logMaxLine+len("…") {
			t.Fatalf("batch of %d bytes", n)
		}
	}
	if err := os.Truncate(path, 0); err != nil {
		t.Fatal(err)
	}
	write("fresh\n")
	if got := poll(); !slices.Equal(got, []string{"fresh"}) {
		t.Fatalf("after truncate: %q", got)
	}
}

// TestLogTail reads backwards: a line still being written is left for the
// follow, a file without a final newline still gives its last line, and
// the byte budget drops the oldest lines.
func TestLogTail(t *testing.T) {
	data := []byte("a\nb\nc\npart")
	tl := &logTail{n: 10, budget: logMaxAnswer}
	from, err := tl.read(strings.NewReader(string(data)), int64(len(data)), true)
	if err != nil || from != 6 || !slices.Equal(tl.lines, []string{"c", "b", "a"}) {
		t.Fatalf("partial: from %d, %q, %v", from, tl.lines, err)
	}
	tl = &logTail{n: 10, budget: logMaxAnswer}
	if _, err := tl.read(strings.NewReader(string(data)), int64(len(data)), false); err != nil || !slices.Equal(tl.lines, []string{"part", "c", "b", "a"}) {
		t.Fatalf("complete: %q", tl.lines)
	}
	tl = &logTail{n: 2, budget: logMaxAnswer}
	if _, _ = tl.read(strings.NewReader(string(data)), int64(len(data)), false); !slices.Equal(tl.lines, []string{"part", "c"}) || tl.cut {
		t.Fatalf("n: %q", tl.lines)
	}
	tl = &logTail{n: 10, budget: 5}
	if _, _ = tl.read(strings.NewReader(string(data)), int64(len(data)), false); !slices.Equal(tl.lines, []string{"part", "c"}) || !tl.cut {
		t.Fatalf("budget: %q cut %v", tl.lines, tl.cut)
	}
	// A line longer than a chunk, read back across several.
	long := strings.Repeat("L", 3*logChunk)
	data = []byte("first\n" + long + "\nlast\n")
	tl = &logTail{n: 10, budget: logMaxAnswer}
	if _, err := tl.read(strings.NewReader(string(data)), int64(len(data)), true); err != nil || len(tl.lines) != 3 ||
		tl.lines[0] != "last" || tl.lines[1] != strings.Repeat("L", logMaxLine)+"…" || tl.lines[2] != "first" {
		t.Fatalf("long line: %d lines", len(tl.lines))
	}
}
