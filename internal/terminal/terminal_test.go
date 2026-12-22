package terminal

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// newManager runs the terminal shims in process, in a short directory
// (socket paths are limited).
func newManager(t *testing.T) *Manager {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "sktm")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return NewManager(dir, func(spec string) error {
		go func() { _ = RunShim(spec) }()
		return nil
	})
}

// A terminal outlives its manager (the daemon): another one reattaches,
// replays the output so far, writes to it and sees it end.
func TestDetachAndRecover(t *testing.T) {
	m := newManager(t)
	term, err := m.Start(Spec{WorkspaceID: "w", Name: "run", Command: []string{"/bin/sh", "-c", `echo before; while read x; do echo "got $x"; done; exit 5`}, Dir: "/"}, false)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first output", func() bool { return strings.Contains(string(term.Output()), "before") })
	// Detach only lets go of the shim, which takes another client at
	// once: the second manager reattaches without waiting.
	m.Detach()

	m2 := NewManager(m.Dir, m.Spawn)
	exited := make(chan Info, 1)
	m2.OnExit = func(i Info) { exited <- i }
	if got := m2.Recover(); len(got) != 1 || got[0].ID != "w:run" || !got[0].Running {
		t.Fatalf("recovered %+v", got)
	}
	t2, err := m2.Get("w:run")
	if err != nil || !strings.Contains(string(t2.Output()), "before") {
		t.Fatalf("replay after reattach: %v %q", err, t2.Output())
	}
	if err := t2.Write([]byte("again\n")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "output after reattach", func() bool { return strings.Contains(string(t2.Output()), "got again") })
	t2.Kill()
	if code, err := t2.Wait(5 * time.Second); err != nil || code < 128 {
		t.Fatalf("killed: %d %v", code, err)
	}
	if i := <-exited; i.Running || i.ID != "w:run" {
		t.Fatalf("on exit %+v", i)
	}
	// The shim goes once the exit is acknowledged; nothing to recover.
	waitFor(t, "shim gone", func() bool { return len(NewManager(m.Dir, nil).Recover()) == 0 })
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatal("timed out waiting for " + what)
}

func TestTerminalLifecycle(t *testing.T) {
	m := newManager(t)
	defer m.Close()
	exited := make(chan Info, 1)
	m.OnExit = func(i Info) { exited <- i }
	term, err := m.Start(Spec{WorkspaceID: "w", Name: "shell", Command: []string{"/bin/sh", "-c", `echo hello $FOO; read x; echo "got $x"; exit 3`}, Env: []string{"FOO=bar"}, Dir: "/"}, false)
	if err != nil {
		t.Fatal(err)
	}
	snap, sub := term.Subscribe()
	defer sub.Close()
	var out strings.Builder
	out.Write(snap)
	deadline := time.After(5 * time.Second)
	wrote := false
	if strings.Contains(out.String(), "hello bar") { // already in the replay
		wrote = true
		if err := term.Write([]byte("abc\n")); err != nil {
			t.Fatal(err)
		}
	}
	for {
		select {
		case b := <-sub.C:
			out.Write(b.Data)
			if !wrote && strings.Contains(out.String(), "hello bar") {
				wrote = true
				if err := term.Write([]byte("abc\n")); err != nil {
					t.Fatal(err)
				}
			}
		case code := <-sub.Exit:
			// Drain remaining output.
			for len(sub.C) > 0 {
				out.Write((<-sub.C).Data)
			}
			if code != 3 || !strings.Contains(out.String(), "got abc") {
				t.Fatalf("code=%d out=%q", code, out.String())
			}
			if i := <-exited; i.Running || *i.ExitCode != 3 {
				t.Fatalf("info %+v", i)
			}
			// Late subscribers get the buffer and the exit code.
			snap, s2 := term.Subscribe()
			if !strings.Contains(string(snap), "got abc") || <-s2.Exit != 3 {
				t.Fatal("late subscribe")
			}
			return
		case <-deadline:
			t.Fatalf("timeout, out=%q", out.String())
		}
	}
}

func TestStartReusesAndRestarts(t *testing.T) {
	m := newManager(t)
	defer m.Close()
	spec := Spec{WorkspaceID: "w", Name: "run", Command: []string{"/bin/sh", "-c", "sleep 30"}, Dir: "/"}
	a, err := m.Start(spec, false)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := m.Start(spec, false)
	if a != b {
		t.Fatal("running terminal should be reused")
	}
	c, err := m.Start(spec, true)
	if err != nil || c == a || a.Running() {
		t.Fatalf("restart: %v", err)
	}
	if code, _ := a.Wait(time.Second); code < 128 {
		t.Fatalf("killed terminal exit code %d", code)
	}
	m.KillWorkspace("w")
	if len(m.List("w")) != 0 || c.Running() {
		t.Fatal("kill workspace")
	}
}

// A background grandchild keeps the PTY open after the shell exited. The
// terminal must still end (no zombie, Running false) when its process does.
func TestExitWithBackgroundChild(t *testing.T) {
	m := newManager(t)
	defer m.Close()
	term, err := m.Start(Spec{WorkspaceID: "w", Name: "bg", Command: []string{"/bin/sh", "-c", "sleep 30 & echo started; exit 4"}, Dir: "/"}, false)
	if err != nil {
		t.Fatal(err)
	}
	code, err := term.Wait(5 * time.Second)
	if err != nil || code != 4 {
		t.Fatalf("wait: %d %v", code, err)
	}
	if term.Running() || !strings.Contains(string(term.Output()), "started") {
		t.Fatalf("running=%v output=%q", term.Running(), term.Output())
	}
}

// Concurrent starts of the same terminal must not spawn two processes.
func TestConcurrentStartSameTerminal(t *testing.T) {
	m := newManager(t)
	defer m.Close()
	var wg sync.WaitGroup
	terms := make([]*Term, 8)
	for i := range terms {
		wg.Add(1)
		go func() {
			defer wg.Done()
			terms[i], _ = m.Start(Spec{WorkspaceID: "w", Name: "shell", Command: []string{"/bin/sh", "-c", "sleep 30"}, Dir: "/"}, false)
		}()
	}
	wg.Wait()
	for _, x := range terms[1:] {
		if x != terms[0] {
			t.Fatal("two processes for one terminal id")
		}
	}
}

// outputFrom calls the unexported Term.outputFrom under the lock.
func outputFrom(t *Term, offset int64) ([]byte, int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.outputFrom(offset)
}

// Output is addressed by offsets: chunks are coalesced and follow each
// other without gaps, a subscriber can start from an offset, and after a
// reattach (the daemon restarted) the offsets go on where they were.
func TestOffsetsAndBatching(t *testing.T) {
	m := newManager(t)
	term, err := m.Start(Spec{WorkspaceID: "w", Name: "run", Command: []string{"/bin/sh", "-c",
		`echo first; while read x; do i=0; while [ $i -lt 50 ]; do echo "$x $i"; i=$((i+1)); done; done`}, Dir: "/"}, false)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first output", func() bool { return strings.Contains(string(term.Output()), "first") })
	snap, start, next, sub := term.SubscribeFrom(0)
	if start != 0 || next != int64(len(snap)) || !strings.HasPrefix(string(snap), "first") {
		t.Fatalf("snapshot from 0: start %d next %d %q", start, next, snap)
	}
	if err := term.Write([]byte("burst\n")); err != nil {
		t.Fatal(err)
	}
	var got strings.Builder
	chunks := 0
	at := next
	for !strings.Contains(got.String(), "burst 49") {
		select {
		case c := <-sub.C:
			if c.Offset != at {
				t.Fatalf("chunk at %d, want %d", c.Offset, at)
			}
			at += int64(len(c.Data))
			got.Write(c.Data)
			chunks++
		case <-time.After(5 * time.Second):
			t.Fatalf("burst: %q", got.String())
		}
	}
	sub.Close()
	// 50 lines written one by one arrive in a few chunks
	if chunks > 10 {
		t.Errorf("%d chunks for one burst", chunks)
	}
	if term.Offset() != at {
		t.Fatalf("offset %d, chunks reached %d", term.Offset(), at)
	}
	// Resuming from an offset replays only what came after it.
	if b, s := outputFrom(term, next); s != next || string(b) != got.String() {
		t.Fatalf("output from %d: at %d %q", next, s, b)
	}
	// An offset from another run (beyond what was written) gives everything.
	if b, s := outputFrom(term, at+1000); s != 0 || len(b) != int(at) {
		t.Fatalf("output from a later offset: at %d, %d bytes", s, len(b))
	}

	m.Detach()
	m2 := NewManager(m.Dir, m.Spawn)
	defer m2.Close()
	m2.Recover()
	t2, err := m2.Get("w:run")
	if err != nil {
		t.Fatal(err)
	}
	if t2.Offset() != at {
		t.Fatalf("offset after reattach %d, want %d", t2.Offset(), at)
	}
	snap, start, _, sub2 := t2.SubscribeFrom(at)
	defer sub2.Close()
	if len(snap) != 0 || start != at {
		t.Fatalf("resume after reattach: start %d %q", start, snap)
	}
	t2.Write([]byte("again\n"))
	select {
	case c := <-sub2.C:
		if c.Offset != at || !strings.HasPrefix(string(c.Data), "again") {
			t.Fatalf("first chunk after reattach: %d %q", c.Offset, c.Data)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no output after reattach")
	}
}

// The replay buffer against the behaviour it replaced (keep everything,
// trim to the last BufferSize bytes after every chunk): over many chunks
// of mixed sizes, including one larger than the buffer, the bytes and
// the offsets must come out exactly the same.
func TestReplayBuffer(t *testing.T) {
	var b replayBuf
	var want []byte // everything written so far
	sizes := []int{1, 3, 1 << 10, 7, 32 << 10, 2}
	for i := 0; i < 1200; i++ {
		n := sizes[i%len(sizes)]
		if i == 700 {
			n = BufferSize + 4096 // one chunk larger than the buffer
		}
		data := make([]byte, n)
		for j := range data {
			data[j] = byte(i + j)
		}
		b.append(data)
		want = append(want, data...)
		if b.total != int64(len(want)) {
			t.Fatalf("chunk %d: total %d, want %d", i, b.total, len(want))
		}
		tail := want
		if len(tail) > BufferSize {
			tail = tail[len(tail)-BufferSize:]
		}
		first := int64(len(want)) - int64(len(tail))
		if got := b.snapshot(); !bytes.Equal(got, tail) {
			t.Fatalf("chunk %d: snapshot %d bytes, want %d", i, len(got), len(tail))
		}
		for _, off := range []int64{-1, first - 1, first, first + 1, int64(len(want)) - 1, int64(len(want)), int64(len(want)) + 1} {
			got, start := b.from(off)
			w := off
			if w < first || w > int64(len(want)) {
				w = first
			}
			if start != w || !bytes.Equal(got, tail[w-first:]) {
				t.Fatalf("chunk %d: from(%d): start %d, %d bytes", i, off, start, len(got))
			}
		}
	}
}

// A terminal that prints a few lines must not cost the working buffer:
// the capacity stays small until the output approaches BufferSize, and
// only then does the buffer switch to 2×BufferSize.
func TestReplayBufferSmallTerminal(t *testing.T) {
	var b replayBuf
	for i := 0; i < 100; i++ {
		b.append([]byte("line\n"))
	}
	if cap(b.buf) >= 2*BufferSize {
		t.Fatalf("a few lines switched to the working buffer (cap %d)", cap(b.buf))
	}
	b.append(bytes.Repeat([]byte("x"), BufferSize))
	if cap(b.buf) != 2*BufferSize {
		t.Fatalf("capacity once the buffer fills: %d, want %d", cap(b.buf), 2*BufferSize)
	}
}

// A terminal that writes past the replay buffer: the output, the offsets
// and a reattached daemon's replay must be the ones the old buffer
// produced (the last BufferSize bytes, offsets since the start).
func TestReplayBufferFullTerminal(t *testing.T) {
	m := newManager(t)
	const out = 300000 // bytes of output, past the 256 KB buffer
	term, err := m.Start(Spec{WorkspaceID: "w", Name: "big", Command: []string{"/bin/sh", "-c", `head -c 300000 /dev/zero | tr '\0' 'x'; printf done; sleep 30`}, Dir: "/"}, false)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "all output", func() bool { return term.Offset() == out+4 })
	want := append(bytes.Repeat([]byte("x"), out), "done"...)
	tail := want[len(want)-BufferSize:]
	if got := term.Output(); !bytes.Equal(got, tail) {
		t.Fatalf("output with a full buffer: %d bytes, want %d", len(got), BufferSize)
	}
	// An offset older than the buffer gives the buffer's start, a newer
	// one only what follows it.
	if b, s := outputFrom(term, 0); s != int64(len(want)-BufferSize) || !bytes.Equal(b, tail) {
		t.Fatalf("from 0: start %d, %d bytes", s, len(b))
	}
	if b, s := outputFrom(term, int64(len(want)-1000)); s != int64(len(want)-1000) || !bytes.Equal(b, want[len(want)-1000:]) {
		t.Fatalf("from the end: start %d, %d bytes", s, len(b))
	}
	// A reattached daemon gets the trimmed replay and the offsets.
	m.Detach()
	m2 := NewManager(m.Dir, m.Spawn)
	m2.Recover()
	t2, err := m2.Get("w:big")
	if err != nil {
		t.Fatal(err)
	}
	if t2.Offset() != int64(len(want)) {
		t.Fatalf("offset after reattach: %d, want %d", t2.Offset(), len(want))
	}
	if got := t2.Output(); !bytes.Equal(got, tail) {
		t.Fatalf("replay after reattach: %d bytes, want %d", len(got), BufferSize)
	}
	snap, start, next, sub := t2.SubscribeFrom(int64(len(want) - 100))
	sub.Close()
	if start != int64(len(want)-100) || next != int64(len(want)) || !bytes.Equal(snap, want[len(want)-100:]) {
		t.Fatalf("resume after reattach: start %d, next %d, %d bytes", start, next, len(snap))
	}
	// End the terminal so its shim goes.
	t2.Kill()
	if _, err := t2.Wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
}

// BenchmarkTerminalOut measures buffering terminal output once the
// replay buffer is full: the per-chunk cost the review measured at
// ~85 µs and ~598 KB per chunk, every chunk re-allocating and copying
// the whole buffer under the lock. The in-place compaction amortises
// to the chunk copy plus one compaction every BufferSize bytes.
func BenchmarkTerminalOut(b *testing.B) {
	for _, size := range []int{1 << 10, 32 << 10} {
		b.Run(fmt.Sprint(size>>10)+"KB", func(b *testing.B) {
			chunk := make([]byte, size)
			for i := range chunk {
				chunk[i] = byte(i)
			}
			var buf replayBuf
			buf.append(bytes.Repeat([]byte("x"), BufferSize)) // the buffer full …
			buf.append(bytes.Repeat([]byte("x"), BufferSize)) // … and the slack used
			b.SetBytes(int64(size))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				buf.append(chunk)
			}
		})
	}
}
