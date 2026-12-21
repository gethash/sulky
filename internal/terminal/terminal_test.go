package terminal

import (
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
	m.Detach()
	time.Sleep(50 * time.Millisecond)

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
	time.Sleep(50 * time.Millisecond)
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
