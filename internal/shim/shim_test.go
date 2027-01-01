package shim

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/eventlog"
	"github.com/gethash/sulky/internal/paths"
	"github.com/gethash/sulky/internal/testenv"
)

// startShim runs Run in-process for a harness command and returns the
// layout and a channel that receives Run's result.
func startShim(t *testing.T, id string, command ...string) (paths.Layout, chan error) {
	t.Helper()
	return runShim(t, newLayout(t, id), id, command...)
}

// newLayout makes a fresh home with the session's directory, so a test can
// write a log before the shim starts.
func newLayout(t *testing.T, id string) paths.Layout {
	t.Helper()
	layout := paths.Layout{Home: testenv.Home(t)}
	if err := layout.Ensure(); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(layout.SessionDir(id), 0o700)
	return layout
}

// runShim runs Run in-process in layout, like startShim.
func runShim(t *testing.T, layout paths.Layout, id string, command ...string) (paths.Layout, chan error) {
	t.Helper()
	spec, _ := json.Marshal(Spec{Command: command, CWD: "/"})
	os.WriteFile(layout.Spec(id), spec, 0o600)
	done := make(chan error, 1)
	go func() { done <- Run(layout, id) }()
	testenv.Eventually(t, 5*time.Second, "shim socket", func() bool {
		_, err := os.Stat(layout.ShimSocket(id))
		return err == nil
	})
	return layout, done
}

type testClient struct {
	conn net.Conn
	enc  *json.Encoder
	sc   *bufio.Scanner
}

func dial(t *testing.T, layout paths.Layout, id string, from int64) *testClient {
	t.Helper()
	conn, err := net.Dial("unix", layout.ShimSocket(id))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	c := &testClient{conn: conn, enc: json.NewEncoder(conn), sc: bufio.NewScanner(conn)}
	// The reader must hold a whole envelope line: the shim wraps frames up
	// to MaxFrame and Go's encoder escapes < > & inside them, so a line can
	// grow up to ~6x (the same room the production scanners allow).
	c.sc.Buffer(make([]byte, 0, 1<<20), MaxFrame*6+4096)
	c.enc.Encode(ClientMsg{Op: "hello", FromSeq: from})
	return c
}

// next returns the next message or fails after timeout.
func (c *testClient) next(t *testing.T, timeout time.Duration) ServerMsg {
	t.Helper()
	c.conn.SetReadDeadline(time.Now().Add(timeout))
	if !c.sc.Scan() {
		t.Fatalf("no message within %s: %v", timeout, c.sc.Err())
	}
	var m ServerMsg
	json.Unmarshal(c.sc.Bytes(), &m)
	return m
}

// A harness that is busy writing and does not read its stdin must not
// stall the shim: a large frame for it may not block logging its output.
func TestSendDoesNotBlockOutput(t *testing.T) {
	const lines = 3000
	script := fmt.Sprintf(`sleep 0.3; i=0; while [ $i -lt %d ]; do echo '{"jsonrpc":"2.0","method":"x","params":{"pad":"%s"}}'; i=$((i+1)); done; sleep 0.5`, lines, strings.Repeat("y", 200))
	layout, done := startShim(t, "s1", "/bin/sh", "-c", script)
	c := dial(t, layout, "s1", 1)
	for m := c.next(t, 5*time.Second); m.Type != "live"; m = c.next(t, 5*time.Second) {
	}
	big, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "big", "params": strings.Repeat("z", 1<<20)})
	c.enc.Encode(ClientMsg{Op: "send", Frame: big})
	got := 0
	for exited := false; !exited; {
		m := c.next(t, 5*time.Second)
		if m.Env == nil {
			continue
		}
		if m.Env.Dir == eventlog.DirIn {
			got++
		}
		sys, ok := eventlog.ParseSys(m.Env.Frame)
		exited = ok && m.Env.Dir == eventlog.DirSys && sys.Event == eventlog.SysHarnessExit
	}
	if got != lines {
		t.Fatalf("got %d of %d lines", got, lines)
	}
	c.enc.Encode(ClientMsg{Op: "close"})
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("shim did not end")
	}
}

// Replay from a sequence number, then live events; the newest client wins.
func TestReplayAndNewestClientWins(t *testing.T) {
	layout, done := startShim(t, "s2", "/bin/sh", "-c", `read x; echo '{"jsonrpc":"2.0","method":"one"}'; read y; echo '{"jsonrpc":"2.0","method":"two"}'`)
	a := dial(t, layout, "s2", 1)
	var seqs []int64
	for m := a.next(t, 5*time.Second); m.Type != "live"; m = a.next(t, 5*time.Second) {
		seqs = append(seqs, m.Env.Seq)
	}
	if len(seqs) != 1 { // "started"
		t.Fatalf("replay: %v", seqs)
	}
	a.enc.Encode(ClientMsg{Op: "send", Frame: json.RawMessage(`{"jsonrpc":"2.0","method":"go"}`)})
	if m := a.next(t, 5*time.Second); m.Env == nil || m.Env.Dir != eventlog.DirOut {
		t.Fatalf("sent frame not echoed: %+v", m)
	}
	if m := a.next(t, 5*time.Second); m.Env == nil || !strings.Contains(string(m.Env.Frame), "one") {
		t.Fatalf("harness output: %+v", m)
	}
	// A second client replays from seq 3 and takes over.
	b := dial(t, layout, "s2", 3)
	if m := b.next(t, 5*time.Second); m.Env == nil || m.Env.Seq != 3 {
		t.Fatalf("replay from 3: %+v", m)
	}
	if m := b.next(t, 5*time.Second); m.Type != "live" {
		t.Fatalf("want live, got %+v", m)
	}
	a.conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	for a.sc.Scan() {
	}
	b.enc.Encode(ClientMsg{Op: "send", Frame: json.RawMessage(`{"jsonrpc":"2.0","method":"go"}`)})
	b.next(t, 5*time.Second) // echo
	if m := b.next(t, 5*time.Second); m.Env == nil || !strings.Contains(string(m.Env.Frame), "two") {
		t.Fatalf("second harness output: %+v", m)
	}
	var exit eventlog.Sys
	for exit.Event != eventlog.SysHarnessExit {
		m := b.next(t, 5*time.Second)
		if m.Env != nil {
			exit, _ = eventlog.ParseSys(m.Env.Frame)
		}
	}
	b.enc.Encode(ClientMsg{Op: "close"})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(layout.ShimSocket("s2"))); err == nil {
		t.Fatal("socket still there after the shim ended")
	}
}

// A frame over MaxFrame is dropped and reported; reading goes on.
func TestOverlongFrameIsDropped(t *testing.T) {
	old := MaxFrame
	MaxFrame = 1 << 16
	defer func() { MaxFrame = old }()
	script := `head -c 200000 /dev/zero | tr '\0' x; echo; echo '{"jsonrpc":"2.0","method":"after"}'`
	layout, done := startShim(t, "s3", "/bin/sh", "-c", script)
	c := dial(t, layout, "s3", 1)
	var dropped, after bool
	for exited := false; !exited; {
		m := c.next(t, 5*time.Second)
		if m.Env == nil {
			continue
		}
		sys, ok := eventlog.ParseSys(m.Env.Frame)
		if ok && m.Env.Dir == eventlog.DirSys {
			dropped = dropped || sys.Event == eventlog.SysFrameDropped
			exited = sys.Event == eventlog.SysHarnessExit
		}
		after = after || strings.Contains(string(m.Env.Frame), `"after"`)
	}
	if !dropped || !after {
		t.Fatalf("dropped=%v after=%v", dropped, after)
	}
	c.enc.Encode(ClientMsg{Op: "close"})
	<-done
}

// A frame just under MaxFrame, full of '<': the shim wraps it in a JSON
// envelope and Go's encoder escapes the '<' (\u003c, six bytes each), so the
// line on the wire grows up to ~6x the frame — past a scanner limit that
// only allows MaxFrame. Both the shim's serve scanner (client → shim) and the
// daemon's readLoop (shim → client) need room for the envelope, or they fail
// with bufio.ErrTooLong and the session is reattached forever. MaxFrame is
// lowered so the test stays fast.
func TestFrameNearMaxFrameSurvivesEscaping(t *testing.T) {
	old := MaxFrame
	MaxFrame = 1024
	defer func() { MaxFrame = old }()
	// The harness waits for the frame on stdin, so the send is never dropped.
	layout, done := startShim(t, "s10", "/bin/sh", "-c", `read x`)
	c := dial(t, layout, "s10", 1)
	// A frame slightly under MaxFrame, mostly '<'.
	frame := json.RawMessage(`{"jsonrpc":"2.0","method":"big","params":"` + strings.Repeat("<", 900) + `"}`)
	if len(frame) >= MaxFrame {
		t.Fatalf("frame is %d bytes, want under the %d byte limit", len(frame), MaxFrame)
	}
	c.enc.Encode(ClientMsg{Op: "send", Frame: frame})
	// The echoed envelope comes back with the '<' escaped (\u003c), so the
	// frame the reader holds is longer than MaxFrame — the very inflation
	// that broke a scanner limit of MaxFrame. The reader's scanner must hold
	// the whole line.
	var got int
	for exited := false; !exited; {
		m := c.next(t, 10*time.Second)
		if m.Env == nil {
			continue
		}
		if m.Env.Dir == eventlog.DirOut {
			got = len(m.Env.Frame)
		}
		sys, ok := eventlog.ParseSys(m.Env.Frame)
		exited = ok && m.Env.Dir == eventlog.DirSys && sys.Event == eventlog.SysHarnessExit
	}
	if got == 0 {
		t.Fatal("never received the echoed frame")
	}
	if got <= MaxFrame {
		t.Fatalf("echo frame is %d bytes, want more than MaxFrame (%d): the escaping did not inflate it", got, MaxFrame)
	}
	c.enc.Encode(ClientMsg{Op: "close"})
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("shim did not end")
	}
}

// The socket protocol only grows (see the package comment): this pins the
// wire format of protocol 1. A shim announces version and protocol in its
// started record, and attaches clients whose hello has no protocol as well as clients that send one.
func TestProtocolPinned(t *testing.T) {
	if Protocol != 4 {
		t.Fatal("Protocol changed: keep handling every older protocol and extend this test for the new ops")
	}
	for _, tc := range []struct {
		msg  any
		want string
	}{
		{ClientMsg{Op: "hello", FromSeq: 3, Protocol: 1}, `{"op":"hello","from_seq":3,"protocol":1}`},
		{ClientMsg{Op: "send", Frame: json.RawMessage(`{"jsonrpc":"2.0"}`)}, `{"op":"send","frame":{"jsonrpc":"2.0"}}`},
		{ClientMsg{Op: "send", Frame: json.RawMessage(`{"a":1}`), Logged: json.RawMessage(`{"a":0}`)}, `{"op":"send","frame":{"a":1},"logged":{"a":0}}`},
		{ClientMsg{Op: "start_warnings", Warnings: []string{"using m1"}}, `{"op":"start_warnings","warnings":["using m1"]}`},
		{ClientMsg{Op: "prompt_follows"}, `{"op":"prompt_follows"}`},
		{ClientMsg{Op: "prompt_dropped"}, `{"op":"prompt_dropped"}`},
		{ClientMsg{Op: "terminate"}, `{"op":"terminate"}`},
		{ClientMsg{Op: "close"}, `{"op":"close"}`},
		{ServerMsg{Type: "live"}, `{"type":"live"}`},
		{ServerMsg{Type: "event", Env: &eventlog.Envelope{Seq: 1, TS: 2, Dir: "sys", Frame: json.RawMessage(`{}`)}}, `{"type":"event","env":{"seq":1,"ts":2,"dir":"sys","frame":{}}}`},
	} {
		b, _ := json.Marshal(tc.msg)
		if string(b) != tc.want {
			t.Errorf("wire format changed:\n got  %s\n want %s", b, tc.want)
		}
	}

	old := Version
	Version = "v9.9.9"
	t.Cleanup(func() { Version = old })
	layout, done := startShim(t, "s4", "/bin/sh", "-c", "read x")
	for _, hello := range []string{`{"op":"hello","from_seq":1}`, `{"op":"hello","from_seq":1,"protocol":1}`} {
		conn, err := net.Dial("unix", layout.ShimSocket("s4"))
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintln(conn, hello)
		c := &testClient{conn: conn, enc: json.NewEncoder(conn), sc: bufio.NewScanner(conn)}
		m := c.next(t, 5*time.Second)
		sys, _ := eventlog.ParseSys(m.Env.Frame)
		if sys.Event != eventlog.SysStarted || sys.Shim != "v9.9.9" || sys.Protocol != Protocol {
			t.Fatalf("%s: started record %+v", hello, sys)
		}
		if m := c.next(t, 5*time.Second); m.Type != "live" {
			t.Fatalf("%s: want live, got %+v", hello, m)
		}
		conn.Close()
	}
	c := dial(t, layout, "s4", 1<<62)
	c.next(t, 5*time.Second) // live
	c.enc.Encode(ClientMsg{Op: "prompt_follows"})
	c.enc.Encode(ClientMsg{Op: "prompt_dropped"})
	c.enc.Encode(ClientMsg{Op: "send", Frame: json.RawMessage(`{"jsonrpc":"2.0","method":"bye"}`)})
	var events []string
	for {
		m := c.next(t, 5*time.Second)
		if m.Env != nil {
			sys, ok := eventlog.ParseSys(m.Env.Frame)
			if ok && sys.Event == eventlog.SysHarnessExit {
				break
			}
			if ok {
				events = append(events, sys.Event)
			}
		}
	}
	if strings.Join(events, ",") != "prompt_follows,prompt_dropped" {
		t.Fatalf("sys records before the exit: %v", events)
	}
	c.enc.Encode(ClientMsg{Op: "close"})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// send with logged (protocol 2): the harness gets the frame, the log and
// the client the logged form.
func TestSendLogged(t *testing.T) {
	got := filepath.Join(t.TempDir(), "got")
	layout, done := startShim(t, "s9", "/bin/sh", "-c", `read x; printf '%s' "$x" > `+got)
	c := dial(t, layout, "s9", 1<<62)
	c.next(t, 5*time.Second) // live
	c.enc.Encode(ClientMsg{Op: "send", Frame: json.RawMessage(`{"token":"tok-secret"}`), Logged: json.RawMessage(`{"token":"[redacted]"}`)})
	var echoed string
	for {
		m := c.next(t, 5*time.Second)
		if m.Env == nil {
			continue
		}
		if m.Env.Dir == eventlog.DirOut {
			echoed = string(m.Env.Frame)
		}
		if sys, ok := eventlog.ParseSys(m.Env.Frame); ok && sys.Event == eventlog.SysHarnessExit {
			break
		}
	}
	c.enc.Encode(ClientMsg{Op: "close"})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(got)
	log, _ := os.ReadFile(layout.Events("s9"))
	if string(b) != `{"token":"tok-secret"}` || strings.Contains(string(log), "tok-secret") || echoed != `{"token":"[redacted]"}` {
		t.Fatalf("harness got %s, echoed %s, log:\n%s", b, echoed, log)
	}
}

// A client that attaches while the harness is still starting must not lose
// its first frame (a daemon sends initialize right after attaching): the
// shim serves clients only once the harness runs.
func TestSendWhileHarnessStarts(t *testing.T) {
	harnessStarting = func() { time.Sleep(300 * time.Millisecond) }
	t.Cleanup(func() { harnessStarting = nil })
	layout, done := startShim(t, "s7", "/bin/sh", "-c", `read x; echo '{"jsonrpc":"2.0","method":"got"}'`)
	c := dial(t, layout, "s7", 1)
	c.enc.Encode(ClientMsg{Op: "send", Frame: json.RawMessage(`{"jsonrpc":"2.0","id":0,"method":"initialize"}`)})
	for {
		m := c.next(t, 5*time.Second)
		if m.Env != nil && m.Env.Dir == eventlog.DirIn && strings.Contains(string(m.Env.Frame), `"got"`) {
			break
		}
	}
	for {
		m := c.next(t, 5*time.Second)
		if m.Env == nil {
			continue
		}
		if sys, ok := eventlog.ParseSys(m.Env.Frame); ok && sys.Event == eventlog.SysHarnessExit {
			break
		}
	}
	c.enc.Encode(ClientMsg{Op: "close"})
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("shim did not end")
	}
}

// readSeqs reads envelopes until "live" (untilLive) or until n more
// envelopes arrived, and checks that their seqs follow on from next.
// It returns the seq the next envelope must have.
func (c *testClient) readSeqs(t *testing.T, next int64, untilLive bool, n int) int64 {
	t.Helper()
	for i := 0; untilLive || i < n; i++ {
		m := c.next(t, 10*time.Second)
		if m.Type == "live" {
			if !untilLive {
				t.Fatal("a second live")
			}
			return next
		}
		if m.Env == nil || m.Env.Seq != next {
			t.Fatalf("want seq %d, got %+v", next, m)
		}
		next++
	}
	return next
}

// A client that stops reading must not stop the harness: its output keeps
// going into events.jsonl, the client is dropped (its queue overflows, or a
// write times out), and a fresh attach replays the whole log in order.
func TestStalledClientDoesNotBlockHarness(t *testing.T) {
	const lines = 4000
	pad := strings.Repeat("p", 400)
	script := fmt.Sprintf(`read x; i=0; while [ $i -lt %d ]; do echo '{"jsonrpc":"2.0","method":"x","params":{"pad":"%s"}}'; i=$((i+1)); done; echo '{"jsonrpc":"2.0","method":"done"}'; read y`, lines, pad)
	for _, tc := range []struct {
		name     string
		queueMax int
		timeout  time.Duration
	}{
		{"queue full", 64 << 10, time.Hour},
		{"write timeout", 1 << 30, 200 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			oldMax, oldTimeout := clientQueueMax, clientWriteTimeout
			clientQueueMax, clientWriteTimeout = tc.queueMax, tc.timeout
			stalled := make(chan struct{}, 1)
			clientStalled = func() { stalled <- struct{}{} }
			t.Cleanup(func() { clientQueueMax, clientWriteTimeout, clientStalled = oldMax, oldTimeout, nil })
			id := "st" + strings.ReplaceAll(tc.name, " ", "")[:4]
			layout, done := startShim(t, id, "/bin/sh", "-c", script)

			a := dial(t, layout, id, 1)
			a.readSeqs(t, 1, true, 0)
			a.enc.Encode(ClientMsg{Op: "send", Frame: json.RawMessage(`{"jsonrpc":"2.0","method":"go"}`)})
			// a reads no more. The harness still writes all its output.
			testenv.Eventually(t, 10*time.Second, "harness output in the log", func() bool {
				b, _ := os.ReadFile(layout.Events(id))
				return strings.Contains(string(b), `"method":"done"`)
			})
			select {
			case <-stalled:
			case <-time.After(10 * time.Second):
				t.Fatal("stalled client not dropped")
			}
			// What a got is a gap-free prefix, then EOF (a write cut off
			// by the drop may leave a broken last line).
			a.conn.SetReadDeadline(time.Now().Add(10 * time.Second))
			next := int64(2)
			for a.sc.Scan() {
				var m ServerMsg
				if json.Unmarshal(a.sc.Bytes(), &m) != nil {
					continue
				}
				if m.Env == nil || m.Env.Seq != next {
					t.Fatalf("stalled client: want seq %d, got %+v", next, m)
				}
				next++
			}
			if err := a.sc.Err(); err != nil {
				t.Fatalf("dropped client not closed: %v", err)
			}
			if next >= lines {
				t.Fatalf("stalled client got %d envelopes: it never stalled", next-1)
			}

			var logged int64
			eventlog.Read(layout.Events(id), 0, func(e eventlog.Envelope) error { logged = e.Seq; return nil })
			b := dial(t, layout, id, 1)
			if got := b.readSeqs(t, 1, true, 0) - 1; got != logged {
				t.Fatalf("replay ended at seq %d, log at %d", got, logged)
			}
			b.enc.Encode(ClientMsg{Op: "send", Frame: json.RawMessage(`{"jsonrpc":"2.0","method":"bye"}`)})
			for {
				m := b.next(t, 10*time.Second)
				if m.Env == nil || m.Env.Seq != logged+1 {
					t.Fatalf("want seq %d, got %+v", logged+1, m)
				}
				logged++
				if sys, ok := eventlog.ParseSys(m.Env.Frame); ok && sys.Event == eventlog.SysHarnessExit {
					break
				}
			}
			b.enc.Encode(ClientMsg{Op: "close"})
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("shim did not end")
			}
		})
	}
}

// The write timeout bounds each replayed envelope, never the whole replay
// (the daemon's ReplayIdle is the same rule): a client that folds a long
// log slowly but steadily gets all of it and goes live, one that stops
// reading is dropped once a write waited the timeout.
func TestSlowReplayOutlivesWriteTimeout(t *testing.T) {
	const (
		timeout = 200 * time.Millisecond
		pace    = 20 * time.Millisecond // per envelope, well within timeout
		logged  = 30                    // × pace is several timeouts
	)
	oldTimeout := clientWriteTimeout
	clientWriteTimeout = timeout
	stalled := make(chan struct{}, 4)
	clientStalled = func() {
		select {
		case stalled <- struct{}{}:
		default:
		}
	}
	t.Cleanup(func() { clientWriteTimeout, clientStalled = oldTimeout, nil })

	// Each frame is larger than a unix socket's buffer (Linux's default is
	// ~208 KiB, macOS's far less), so every replayed write waits until the
	// client reads it.
	frame := []byte(`{"jsonrpc":"2.0","method":"x","params":{"pad":"` + strings.Repeat("p", 512<<10) + `"}}`)
	start := func(t *testing.T, id string) (paths.Layout, chan error) {
		layout := newLayout(t, id)
		w, err := eventlog.OpenWriter(layout.Events(id))
		if err != nil {
			t.Fatal(err)
		}
		for range logged {
			if _, err := w.Append(eventlog.DirIn, frame); err != nil {
				t.Fatal(err)
			}
		}
		w.Close()
		return runShim(t, layout, id, "/bin/sh", "-c", "read x")
	}
	// finish lets the harness exit through c, which is live after the
	// replay, and waits for the shim to end.
	finish := func(t *testing.T, c *testClient, done chan error) {
		t.Helper()
		c.enc.Encode(ClientMsg{Op: "send", Frame: json.RawMessage(`{"jsonrpc":"2.0","method":"bye"}`)})
		for {
			m := c.next(t, 10*time.Second)
			if m.Env == nil {
				continue
			}
			if sys, ok := eventlog.ParseSys(m.Env.Frame); ok && sys.Event == eventlog.SysHarnessExit {
				break
			}
		}
		c.enc.Encode(ClientMsg{Op: "close"})
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("shim did not end")
		}
	}

	t.Run("slow reader stays", func(t *testing.T) {
		layout, done := start(t, "sr1")
		c := dial(t, layout, "sr1", 1)
		began := time.Now()
		next := int64(1)
		for {
			m := c.next(t, 10*time.Second)
			if m.Type == "live" {
				break
			}
			if m.Env == nil || m.Env.Seq != next {
				t.Fatalf("want seq %d, got type %q", next, m.Type)
			}
			next++
			time.Sleep(pace)
		}
		if got := next - 1; got != logged+1 { // + "started"
			t.Fatalf("replayed %d envelopes, want %d", got, logged+1)
		}
		if took := time.Since(began); took < 2*timeout {
			t.Fatalf("replay took %s: too fast to outlast the timeout %s", took, timeout)
		}
		select {
		case <-stalled:
			t.Fatal("a slow but steady client was dropped")
		default:
		}
		finish(t, c, done)
	})

	t.Run("stopped reader is dropped", func(t *testing.T) {
		layout, done := start(t, "sr2")
		a := dial(t, layout, "sr2", 1)
		if m := a.next(t, 10*time.Second); m.Env == nil || m.Env.Seq != 1 {
			t.Fatalf("first envelope: %+v", m.Type)
		}
		lastRead := time.Now()
		// a reads no more.
		select {
		case <-stalled:
		case <-time.After(10 * time.Second):
			t.Fatal("a client that stopped reading was not dropped")
		}
		// The shim's next write, and its deadline, began while a still
		// read the first envelope, so the drop can come a little before
		// timeout after lastRead, but never at once.
		if idle := time.Since(lastRead); idle < timeout/2 {
			t.Fatalf("dropped after %s, well before the timeout %s", idle, timeout)
		}
		// What a still gets is the rest of the replay's prefix, then EOF:
		// never live.
		a.conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		for a.sc.Scan() {
			var m ServerMsg
			if json.Unmarshal(a.sc.Bytes(), &m) == nil && m.Type == "live" {
				t.Fatal("a dropped client went live")
			}
		}
		if err := a.sc.Err(); err != nil {
			t.Fatalf("dropped client not closed: %v", err)
		}
		// A fresh client picks up after the log (no replay) and ends it.
		finish(t, dial(t, layout, "sr2", logged+2), done)
	})
}

// Clients that attach while the harness streams see replay and live
// envelopes as one gap-free sequence: the replay ends where the queue
// starts. attach is held after its unlocked replay (so the catch-up has a
// tail to read) and after registering the client (so envelopes queue up
// before the catch-up is written) until the harness wrote more.
func TestAttachWhileStreaming(t *testing.T) {
	var events atomic.Pointer[string] // set once the shim runs
	attachStep = func(int) {
		lines := func() int { b, _ := os.ReadFile(*events.Load()); return strings.Count(string(b), "\n") }
		until := lines() + 10
		for deadline := time.Now().Add(5 * time.Second); lines() < until && time.Now().Before(deadline); {
			time.Sleep(time.Millisecond)
		}
	}
	t.Cleanup(func() { attachStep = nil })
	script := `while :; do echo '{"jsonrpc":"2.0","method":"x"}'; echo '{"jsonrpc":"2.0","method":"y"}'; sleep 0.002; done`
	layout, done := startShim(t, "s11", "/bin/sh", "-c", script)
	path := layout.Events("s11")
	events.Store(&path)
	// Each client replays from 1 or from a little before where the one
	// before it stopped, so its replay crosses into the live stream.
	var c *testClient
	next := int64(1)
	for i := range 6 {
		from := max(1, next-int64(30*i))
		if i%3 == 0 {
			from = 1
		}
		c = dial(t, layout, "s11", from)
		next = c.readSeqs(t, from, true, 0)
		next = c.readSeqs(t, next, false, 100)
	}
	c.enc.Encode(ClientMsg{Op: "terminate"})
	var last int64
	for {
		m := c.next(t, 10*time.Second)
		if m.Env == nil || (last != 0 && m.Env.Seq != last+1) {
			t.Fatalf("after seq %d: %+v", last, m)
		}
		last = m.Env.Seq
		if sys, ok := eventlog.ParseSys(m.Env.Frame); ok && sys.Event == eventlog.SysHarnessExit {
			break
		}
	}
	c.enc.Encode(ClientMsg{Op: "close"})
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("shim did not end")
	}
}

// Daemons encode what they send the shim without HTML escaping, and the
// shim encodes what it sends them the same way. Old and new peers must
// read the same from it: a shim decodes either form of a send to frames
// that mean the same and log to the same bytes, and the envelopes a shim
// sends are byte for byte what Go's default encoder made of them.
func TestSocketEncodingInterop(t *testing.T) {
	frames := []string{
		`{"jsonrpc":"2.0","id":3,"method":"session/prompt","params":{"prompt":[{"type":"text","text":"a < b && c > d"}]}}`,
		"{\"t\":\"raw \xe2\x80\xa8 sep \xe2\x80\xa9 para \xe2\x82\xac “q”\"}",
		`{"t":"escaped <&>  "}`,
		`{"jsonrpc":"2.0","id":4,"result":{"outcome":{"outcome":"selected","optionId":"allow<&>"}}}`,
	}
	path := filepath.Join(t.TempDir(), "events.jsonl")
	w, err := eventlog.OpenWriter(path)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	noEscape := func(v any) []byte {
		var b strings.Builder
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(v); err != nil {
			t.Fatal(err)
		}
		return []byte(b.String())
	}
	for _, f := range frames {
		m := ClientMsg{Op: "send", Frame: json.RawMessage(f), Logged: json.RawMessage(f)}
		old, _ := json.Marshal(m)
		var a, b ClientMsg
		if err := json.Unmarshal(old, &a); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(noEscape(m), &b); err != nil {
			t.Fatal(err)
		}
		var va, vb any
		json.Unmarshal(a.Frame, &va)
		json.Unmarshal(b.Frame, &vb)
		if fmt.Sprint(va) != fmt.Sprint(vb) {
			t.Fatalf("the harness gets another frame: %s / %s", a.Frame, b.Frame)
		}
		ea, _ := w.Append(eventlog.DirOut, a.Logged)
		eb, _ := w.Append(eventlog.DirOut, b.Logged)
		if string(ea.Frame) != string(eb.Frame) {
			t.Fatalf("logged differently: %s / %s", ea.Frame, eb.Frame)
		}
		sm := ServerMsg{Type: "event", Env: &eb}
		want, _ := json.Marshal(sm)
		if got := noEscape(sm); string(got) != string(want)+"\n" {
			t.Fatalf("an envelope on the socket changed:\n got %s\nwant %s", got, want)
		}
	}
	// Replayed envelopes are the log's own bytes as well.
	eventlog.Read(path, 0, func(e eventlog.Envelope) error {
		sm := ServerMsg{Type: "event", Env: &e}
		want, _ := json.Marshal(sm)
		if got := noEscape(sm); string(got) != string(want)+"\n" {
			t.Fatalf("a replayed envelope changed:\n got %s\nwant %s", got, want)
		}
		return nil
	})
}
