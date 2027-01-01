package terminal

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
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

// TestRecoverAfterLinger: a process that ends while no client is attached,
// and whose shim then goes after its linger, still comes back with its
// exit code from the file the shim left; once recovered, the file is gone.
func TestRecoverAfterLinger(t *testing.T) {
	m := newManager(t)
	m.Linger = 100 * time.Millisecond
	gate := filepath.Join(m.Dir, "gate")
	term, err := m.Start(Spec{WorkspaceID: "w", Name: "setup", Command: []string{"/bin/sh", "-c", fmt.Sprintf(`while [ ! -e %s ]; do sleep 0.02; done; exit 3`, gate)}, Dir: "/"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if !term.Running() {
		t.Fatal("ended before the gate")
	}
	m.Detach() // the daemon stops; nobody acknowledges the exit
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "shim gone after its linger", func() bool {
		socks, _ := filepath.Glob(filepath.Join(m.Dir, "*.sock"))
		return len(socks) == 0
	})

	m2 := NewManager(m.Dir, m.Spawn)
	got := m2.Recover()
	if len(got) != 1 || got[0].ID != "w:setup" || got[0].Running || got[0].ExitCode == nil || *got[0].ExitCode != 3 || got[0].EndedAt == 0 {
		t.Fatalf("recovered %+v", got)
	}
	t2, err := m2.Get("w:setup")
	if err != nil {
		t.Fatal(err)
	}
	if code, err := t2.Wait(time.Second); err != nil || code != 3 {
		t.Fatalf("wait: %d %v", code, err)
	}
	_, sub := t2.Subscribe()
	if code := <-sub.Exit; code != 3 {
		t.Fatalf("subscriber's exit %d", code)
	}
	t2.Kill()
	if err := t2.Write([]byte("x")); err == nil {
		t.Fatal("write to an ended terminal must fail")
	}
	m2.Detach()
	if left, _ := filepath.Glob(filepath.Join(m.Dir, "*")); len(left) != 1 || left[0] != gate {
		t.Fatalf("left in the dir: %v", left)
	}
	if again := NewManager(m.Dir, nil).Recover(); len(again) != 0 {
		t.Fatalf("recovered twice: %+v", again)
	}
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

// outputFrom reads the buffered output from offset on under the lock.
func outputFrom(t *Term, offset int64) ([]byte, int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.buf.from(offset)
}

// Subscribe is SubscribeFrom(0) without the offsets.
func (t *Term) Subscribe() ([]byte, *Sub) {
	snap, _, _, s := t.SubscribeFrom(0)
	return snap, s
}

// Offset is where the next output will start (bytes written so far).
func (t *Term) Offset() int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.buf.total
}

// Close kills all terminals.
func (m *Manager) Close() {
	m.mu.Lock()
	var ws []string
	for _, t := range m.terms {
		ws = append(ws, t.Info().WorkspaceID)
	}
	m.mu.Unlock()
	for _, w := range ws {
		m.KillWorkspace(w)
	}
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

// A process that never reads its terminal: the input piles up beyond what
// the PTY takes, and the shim must still read the kill behind it. Every
// write returns at once, since the shim only queues it.
func TestKillWhileInputBlocked(t *testing.T) {
	m := newManager(t)
	m.sendTimeout = 2 * time.Second
	term, err := m.Start(Spec{WorkspaceID: "w", Name: "run", Command: []string{"/bin/sleep", "60"}, Dir: "/"}, false)
	if err != nil {
		t.Fatal(err)
	}
	// Lines: in canonical mode a PTY blocks its writer on complete lines
	// the process does not read, about 1 KB of them on macOS.
	piece := bytes.Repeat([]byte("xxxxxxx\n"), 512)
	for i := 0; i < 64; i++ { // 256 KB
		if err := term.Write(piece); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}
	if err := term.Kill(); err != nil {
		t.Fatal(err)
	}
	if code, err := term.Wait(5 * time.Second); err != nil || code < 128 {
		t.Fatalf("killed: %d %v", code, err)
	}
	if term.Running() {
		t.Fatal("still running")
	}
}

// A kill's SIGKILL reaches a member of the process group that ignores
// SIGTERM and SIGHUP, also once the leader went on SIGTERM.
func TestKillEndsStubbornChild(t *testing.T) {
	m := newManager(t)
	// The child tells its pid once it ignores the signals, then lets go of
	// the terminal, so the leader's end is the PTY's end.
	term, err := m.Start(Spec{WorkspaceID: "w", Name: "run", Command: []string{"/bin/sh", "-c",
		`sh -c 'trap "" TERM HUP; echo "child $$"; exec sleep 60 </dev/null >/dev/null 2>&1' & wait`}, Dir: "/"}, false)
	if err != nil {
		t.Fatal(err)
	}
	var pid int
	waitFor(t, "the child's pid", func() bool {
		_, err := fmt.Sscanf(strings.TrimSpace(string(term.Output())), "child %d", &pid)
		return err == nil
	})
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	if err := term.Kill(); err != nil {
		t.Fatal(err)
	}
	if _, err := term.Wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the stubborn child gone", func() bool { return syscall.Kill(pid, 0) == syscall.ESRCH })
}

// A write that times out closes the connection, where it may have left
// half a line, and the terminal reattaches: a later kill reaches the
// shim. A proxy between manager and shim stands in for a shim that
// stopped reading: on its first connection it passes only the shim's
// messages on, on later ones both ways.
func TestFailedSendReattaches(t *testing.T) {
	m := newManager(t)
	real, err := m.Start(Spec{WorkspaceID: "w", Name: "run", Command: []string{"/bin/sleep", "60"}, Dir: "/"}, false)
	if err != nil {
		t.Fatal(err)
	}
	m.Detach() // the proxy is the shim's only client

	dir, err := os.MkdirTemp("/tmp", "sktp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	ln, err := net.Listen("unix", filepath.Join(dir, "p.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	first := make(chan net.Conn, 1)
	go func() {
		for n := 0; ; n++ {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			up, err := net.Dial("unix", real.sock)
			if err != nil {
				c.Close()
				continue
			}
			go func() { _, _ = io.Copy(c, up); c.Close(); up.Close() }()
			if n == 0 {
				first <- c
				continue
			}
			go func() { _, _ = io.Copy(up, c); up.Close() }()
		}
	}()

	m2 := NewManager(dir, nil)
	m2.sendTimeout = 200 * time.Millisecond
	if got := m2.Recover(); len(got) != 1 || !got[0].Running {
		t.Fatalf("recovered %+v", got)
	}
	term, err := m2.Get("w:run")
	if err != nil {
		t.Fatal(err)
	}
	c1 := <-first
	var werr error
	for i := 0; i < 1000 && werr == nil; i++ {
		werr = term.Write(bytes.Repeat([]byte("x"), 4<<10))
	}
	if werr == nil {
		t.Fatal("writes to a shim that does not read never failed")
	}
	// Closed: reading the first connection ends instead of waiting for
	// the rest of a line.
	_ = c1.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.Copy(io.Discard, c1); err != nil {
		t.Fatalf("the connection with the failed write is still open: %v", err)
	}
	if err := term.Kill(); err != nil {
		t.Fatal(err)
	}
	if code, err := term.Wait(5 * time.Second); err != nil || code < 128 {
		t.Fatalf("kill after the reattach: %d %v", code, err)
	}
	if got, _ := m2.Get("w:run"); got != term {
		t.Fatal("the reattach replaced the terminal")
	}
}

// After a reattach the shim's replay fills in what went by: only the part
// past the buffer, or, when more went by than the replay holds, the
// replay from its offset on.
func TestCatchUp(t *testing.T) {
	term := &Term{subs: map[*Sub]struct{}{}}
	term.buf.append([]byte("abcdef"))
	_, _, _, sub := term.SubscribeFrom(6)
	next := func() Chunk {
		term.mu.Lock()
		sub.flush()
		term.mu.Unlock()
		return <-sub.C
	}
	term.mu.Lock()
	term.catchUp([]byte("cdefgh"), 8)
	term.mu.Unlock()
	if c := next(); c.Offset != 6 || string(c.Data) != "gh" || string(term.Output()) != "abcdefgh" {
		t.Fatalf("caught up %d %q, buffer %q", c.Offset, c.Data, term.Output())
	}
	term.mu.Lock()
	term.catchUp([]byte("xyz"), 20)
	term.mu.Unlock()
	if c := next(); c.Offset != 17 || string(c.Data) != "xyz" || string(term.Output()) != "xyz" || term.Offset() != 20 {
		t.Fatalf("after a gap %d %q, buffer %q at %d", c.Offset, c.Data, term.Output(), term.Offset())
	}
	sub.Close()
}

// The input queue keeps the order, takes no more than its bound (one
// piece over it only into an empty queue), and its writer ends after a
// close once the write under way returned.
func TestInputQueue(t *testing.T) {
	pr, pw := io.Pipe()
	q := newInputQueue(pw, 10)
	for _, c := range []struct {
		in string
		ok bool
	}{{"aaaa", true}, {"bbbb", true}, {"cccc", false}, {"dd", true}, {"e", false}} {
		if got := q.push([]byte(c.in)); got != c.ok {
			t.Fatalf("push %q: %v, want %v", c.in, got, c.ok)
		}
	}
	got := make([]byte, 10)
	if _, err := io.ReadFull(pr, got); err != nil || string(got) != "aaaabbbbdd" {
		t.Fatalf("read %q %v", got, err)
	}
	big := bytes.Repeat([]byte("f"), 20)
	waitFor(t, "an empty queue", func() bool { return q.push(big) })
	got = make([]byte, 20)
	if _, err := io.ReadFull(pr, got); err != nil || !bytes.Equal(got, big) {
		t.Fatalf("read %q %v", got, err)
	}
	waitFor(t, "an empty queue", func() bool { return q.push([]byte("g")) })
	q.close() // the writer is blocked writing "g"
	if q.push([]byte("h")) {
		t.Fatal("a closed queue took input")
	}
	pr.Close()
	select {
	case <-q.done:
	case <-time.After(5 * time.Second):
		t.Fatal("writer still running after close")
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
