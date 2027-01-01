package shim

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/eventlog"
	"github.com/gethash/sulky/internal/paths"
	"github.com/gethash/sulky/internal/testenv"
)

// The turn file holds the number the store gives the running turn: counted
// over the whole log, a shim of a later process included, written when
// the prompt is logged and gone when the harness ended.
func TestTurnFile(t *testing.T) {
	dir := t.TempDir()
	events, path := filepath.Join(dir, "events.jsonl"), filepath.Join(dir, "x.turn")
	w, err := eventlog.OpenWriter(events)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	logger := log.New(io.Discard, "", 0)
	var tf *turnFile
	add := func(d, frame string) {
		t.Helper()
		e, err := w.Append(d, []byte(frame))
		if err != nil {
			t.Fatal(err)
		}
		tf.add(e, true)
	}
	started := func() {
		add(eventlog.DirSys, string(mustJSON(eventlog.Sys{Event: eventlog.SysStarted, PID: 1, Shim: "test", Protocol: Protocol})))
	}
	prompt := func(id int) {
		add(eventlog.DirOut, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"session/prompt","params":{"sessionId":"a","prompt":[{"type":"text","text":"hi"}]}}`, id))
	}
	answer := func(id int) {
		add(eventlog.DirIn, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"stopReason":"end_turn"}}`, id))
	}
	turn := func() string {
		t.Helper()
		b, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			return "none"
		}
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	if newTurnFile("", "s", logger) != nil {
		t.Fatal("a turn file without SULKY_TURN_FILE")
	}
	if err := os.WriteFile(path, []byte("9\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tf = newTurnFile(path, "s", logger)
	tf.load(events, -1)
	if got := turn(); got != "none" {
		t.Fatalf("an earlier process's number survived: %q", got)
	}
	started()
	prompt(1)
	if got := turn(); got != "1\n" {
		t.Fatalf("first turn: %q", got)
	}
	answer(1)
	if got := turn(); got != "1\n" {
		t.Fatalf("after the first turn: %q", got)
	}
	prompt(2)
	if got := turn(); got != "2\n" {
		t.Fatalf("second turn: %q", got)
	}
	// The process ends inside turn 2, which ends the turn.
	code := 1
	add(eventlog.DirSys, string(mustJSON(eventlog.Sys{Event: eventlog.SysHarnessExit, Code: &code})))
	tf.close()
	if got := turn(); got != "none" {
		t.Fatalf("after the harness ended: %q", got)
	}

	// A reclaim's shim folds the log so far: the exit ended turn 2.
	tf = newTurnFile(path, "s", logger)
	tf.load(events, -1)
	started()
	prompt(3)
	if got := turn(); got != "3\n" {
		t.Fatalf("after a reclaim: %q", got)
	}
	answer(3)
	prompt(4)
	if got := turn(); got != "4\n" {
		t.Fatalf("next turn: %q", got)
	}

	// A shim killed in turn 4 logged no exit: the next process's start
	// ends that turn as an exit would, and the next prompt is turn 5.
	tf.close()
	tf = newTurnFile(path, "s", logger)
	tf.load(events, -1)
	started()
	prompt(5)
	if got := turn(); got != "5\n" {
		t.Fatalf("after a turn a killed shim left: %q", got)
	}
	answer(5)
	prompt(6)
	if got := turn(); got != "6\n" {
		t.Fatalf("the turn after it: %q", got)
	}
}

// turnWrite is one number the turn file got, and the envelope that
// brought it.
type turnWrite struct {
	seq int64
	n   int
}

// The turn file of a running shim folds on its own goroutine. Over a
// realistic session (REPLAY scripts, a background subagent's run nobody
// prompted, approvals, a second process), it writes the numbers the
// fold of the whole log in order gives, at the same envelopes: the
// numbers commits carry stay what the store says.
func TestTurnFeedMatchesFold(t *testing.T) {
	bins, err := testenv.Build()
	if err != nil {
		t.Fatal(err)
	}
	defer bins.Remove()
	var mu sync.Mutex
	var live []turnWrite
	turnWritten = func(seq int64, n int) {
		mu.Lock()
		live = append(live, turnWrite{seq, n})
		mu.Unlock()
	}
	t.Cleanup(func() { turnWritten = nil })
	turnPath := filepath.Join(t.TempDir(), "s.turn")
	t.Setenv("SULKY_TURN_FILE", turnPath)
	t.Setenv("FAKE_NOSUBAGENTS", "1")

	layout := paths.Layout{Home: testenv.Home(t)}
	if err := layout.Ensure(); err != nil {
		t.Fatal(err)
	}
	const id = "st"
	os.MkdirAll(layout.SessionDir(id), 0o700)
	cwd := t.TempDir() // the scripts' edits really write
	spec, _ := json.Marshal(Spec{Command: []string{bins.Fake}, CWD: cwd})
	os.WriteFile(layout.Spec(id), spec, 0o600)
	t.Cleanup(func() {
		if t.Failed() {
			b, _ := os.ReadFile(layout.Events(id))
			lines := strings.Split(strings.TrimSpace(string(b)), "\n")
			t.Logf("the log's last lines:\n%s", strings.Join(lines[max(0, len(lines)-12):], "\n"))
		}
	})

	// One process of the session: the prompts one after another, each
	// until its answer, and then until the agent's own run closed.
	var lastSeq []int64 // the log's last seq after each process
	process := func(prompts ...string) {
		t.Helper()
		done := make(chan error, 1)
		go func() { done <- Run(layout, id) }()
		testenv.Eventually(t, 5*time.Second, "shim socket", func() bool {
			_, err := os.Stat(layout.ShimSocket(id))
			return err == nil
		})
		c := dial(t, layout, id, 1<<62)
		c.next(t, 5*time.Second) // live
		send := func(frame string) { c.enc.Encode(ClientMsg{Op: "send", Frame: json.RawMessage(frame)}) }
		// waitFor reads until a frame from the agent is the answer to
		// request id (id >= 0) or contains want, allowing every
		// permission request on the way.
		waitFor := func(id int, want string) json.RawMessage {
			t.Helper()
			for {
				m := c.next(t, 20*time.Second)
				if m.Env == nil || m.Env.Dir != eventlog.DirIn {
					continue
				}
				var req struct {
					ID     json.RawMessage `json:"id"`
					Method string          `json:"method"`
					Result json.RawMessage `json:"result"`
					Error  json.RawMessage `json:"error"`
					Params struct {
						Options []struct {
							OptionID string `json:"optionId"`
							Kind     string `json:"kind"`
						} `json:"options"`
					} `json:"params"`
				}
				_ = json.Unmarshal(m.Env.Frame, &req)
				if req.Method == "session/request_permission" {
					for _, o := range req.Params.Options {
						if strings.HasPrefix(o.Kind, "allow") {
							send(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"outcome":{"outcome":"selected","optionId":%q}}}`, req.ID, o.OptionID))
							break
						}
					}
				}
				if id >= 0 && req.Method == "" && string(req.ID) == fmt.Sprint(id) && (req.Result != nil || req.Error != nil) {
					return m.Env.Frame
				}
				if id < 0 && strings.Contains(string(m.Env.Frame), want) {
					return m.Env.Frame
				}
			}
		}
		send(`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{}}}`)
		waitFor(0, "")
		send(fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"session/new","params":{"cwd":%q,"mcpServers":[]}}`, cwd))
		var res struct {
			Result struct {
				SessionID string `json:"sessionId"`
			} `json:"result"`
		}
		json.Unmarshal(waitFor(1, ""), &res)
		for i, p := range prompts {
			pid := 10 + i
			send(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"session/prompt","params":{"sessionId":%q,"prompt":[{"type":"text","text":%q}]}}`, pid, res.Result.SessionID, p))
			waitFor(pid, "")
			if strings.Contains(p, "SUBAGENT") {
				waitFor(-1, `_claude/origin`) // the closing usage_update of the agent's own run
			}
		}
		c.enc.Encode(ClientMsg{Op: "terminate"})
		for {
			m := c.next(t, 20*time.Second)
			if m.Env != nil && m.Env.Dir == eventlog.DirSys && strings.Contains(string(m.Env.Frame), eventlog.SysHarnessExit) {
				break
			}
		}
		c.enc.Encode(ClientMsg{Op: "close"})
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		var last int64
		eventlog.Read(layout.Events(id), 0, func(e eventlog.Envelope) error { last = e.Seq; return nil })
		lastSeq = append(lastSeq, last)
		if _, err := os.Stat(turnPath); !os.IsNotExist(err) {
			t.Fatalf("the turn file outlived its harness: %v", err)
		}
	}
	process("REPLAY:coupon-endpoint", "SUBAGENT PERMIT", "REPLAY:round-tax")
	process("REPLAY:search-index", "SUBAGENT", "REPLAY:search-mapping") // the first fails on a rate limit

	// The fold of the whole log, envelope by envelope, each process
	// starting from what the earlier ones logged.
	var want []turnWrite
	syncPath := filepath.Join(t.TempDir(), "sync.turn")
	turnWritten = func(seq int64, n int) { want = append(want, turnWrite{seq, n}) }
	logger := log.New(io.Discard, "", 0)
	var from int64
	for _, upto := range lastSeq {
		tf := newTurnFile(syncPath, id, logger)
		tf.load(layout.Events(id), from)
		eventlog.Read(layout.Events(id), from, func(e eventlog.Envelope) error {
			if e.Seq <= upto {
				tf.add(e, true)
			}
			return nil
		})
		tf.close()
		from = upto
	}
	mu.Lock()
	defer mu.Unlock()
	if fmt.Sprint(live) != fmt.Sprint(want) {
		t.Fatalf("the running shim wrote %v, the fold of the log %v", live, want)
	}
	// Four turns per process: the subagent's own runs (3 and 7) between
	// the prompts.
	var ns []int
	for _, w := range want {
		ns = append(ns, w.n)
	}
	if fmt.Sprint(ns) != "[1 2 3 4 5 6 7 8]" {
		t.Fatalf("turn numbers %v", ns)
	}
}

// A frame for the harness that waits for the turn file waits for it, and
// so does every frame after it; nothing waits behind a frame that need not.
func TestStdinWaitsForTurnFile(t *testing.T) {
	r, w := io.Pipe()
	q := newStdinQueue(w, log.New(io.Discard, "", 0))
	defer q.stop()
	ready := make(chan struct{})
	q.push([]byte("a\n"), nil)
	q.push([]byte("b\n"), ready)
	q.push([]byte("c\n"), nil)
	br := bufio.NewReader(r)
	if l, _ := br.ReadString('\n'); l != "a\n" {
		t.Fatalf("first: %q", l)
	}
	got := make(chan string, 2)
	go func() {
		for range 2 {
			l, _ := br.ReadString('\n')
			got <- l
		}
	}()
	select {
	case l := <-got:
		t.Fatalf("%q went out before the turn file was written", l)
	case <-time.After(100 * time.Millisecond):
	}
	close(ready)
	if a, b := <-got, <-got; a != "b\n" || b != "c\n" {
		t.Fatalf("after: %q %q", a, b)
	}
}

// The feed folds in order and lets a waiting frame go once the file holds
// the turn it starts; close waits for what is queued and takes the file
// away.
func TestTurnFeed(t *testing.T) {
	dir := t.TempDir()
	events, path := filepath.Join(dir, "events.jsonl"), filepath.Join(dir, "x.turn")
	w, err := eventlog.OpenWriter(events)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	appendFrame := func(d, frame string) *eventlog.Envelope {
		e, err := w.Append(d, []byte(frame))
		if err != nil {
			t.Fatal(err)
		}
		return &e
	}
	prompt := func(id int) string {
		return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"session/prompt","params":{"sessionId":"a","prompt":[{"type":"text","text":"hi"}]}}`, id)
	}
	answer := func(id int) string {
		return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"stopReason":"end_turn"}}`, id)
	}
	// An earlier process: two turns, the second cut off by a killed shim.
	appendFrame(eventlog.DirSys, string(mustJSON(eventlog.Sys{Event: eventlog.SysStarted, PID: 1})))
	appendFrame(eventlog.DirOut, prompt(1))
	appendFrame(eventlog.DirIn, answer(1))
	appendFrame(eventlog.DirOut, prompt(2))

	f := startTurnFeed(newTurnFile(path, "s", log.New(io.Discard, "", 0)), events, w.Seq())
	f.add(appendFrame(eventlog.DirSys, string(mustJSON(eventlog.Sys{Event: eventlog.SysStarted, PID: 2}))), false)
	<-f.add(appendFrame(eventlog.DirOut, prompt(3)), true)
	if b, _ := os.ReadFile(path); string(b) != "3\n" {
		t.Fatalf("the new process's start ends the killed shim's turn: %q", b)
	}
	f.add(appendFrame(eventlog.DirIn, answer(3)), false)
	<-f.add(appendFrame(eventlog.DirOut, prompt(4)), true)
	if b, _ := os.ReadFile(path); string(b) != "4\n" {
		t.Fatalf("next turn: %q", b)
	}
	f.close()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("after close: %v", err)
	}
	if f.add(appendFrame(eventlog.DirOut, prompt(5)), true) != nil {
		t.Fatal("a closed feed made a frame wait")
	}
}
