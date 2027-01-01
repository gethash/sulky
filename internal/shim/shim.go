// Package shim is the per-session wrapper process ("sulky shim <id>"). It
// owns the harness's stdio, logs every frame to events.jsonl and exposes a
// Unix socket the daemon (re)attaches to. It is started with setsid and
// survives daemon restarts.
//
// Socket protocol (newline-delimited JSON):
//
//	client → shim:  {"op":"hello","from_seq":N,"protocol":P} | {"op":"send","frame":{…}} | {"op":"terminate"}
//	                | {"op":"close"} (client has seen harness_exit: stop lingering)
//	                | {"op":"start_warnings","warnings":[…]} | {"op":"prompt_follows"} | {"op":"prompt_dropped"}
//	                (send may carry "logged", what the log gets instead of the frame;
//	                Protocol below says which protocol added each op)
//	shim → client:  {"type":"event","env":{seq,ts,dir,frame}} | {"type":"live"}
//
// After hello, the shim replays all envelopes with seq ≥ from_seq from the
// log, sends "live" and then streams new envelopes. Frames sent by the client
// are logged (dir "out") and echoed back like any other envelope, so the
// client sees one totally ordered stream.
//
// Shims outlive daemon versions: an update replaces the binary under
// running shims, and the new daemon attaches to the old ones. The protocol
// therefore only grows. The shim announces its version and Protocol in the
// "started" record of the log, the client its protocol in hello; either
// side uses a newer op only when the other announced a protocol that has
// it. Shims from before the announcement speak protocol 1.
package shim

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/gethash/sulky/internal/eventlog"
	"github.com/gethash/sulky/internal/paths"
)

// Spec is written by the daemon before starting the shim.
type Spec struct {
	Command []string `json:"command"`
	CWD     string   `json:"cwd"`
}

// Protocol is the socket protocol this shim and daemon speak. Raise it
// with every new op or message, and keep handling every older one.
//
//  1. hello, send, terminate, close.
//  2. send may carry logged: what goes into the log (and to clients)
//     instead of frame, which still goes to the harness. A shim of
//     protocol 1 ignores it and logs frame.
//  3. start_warnings appends the daemon's launch and handshake notes.
//  4. prompt_follows and prompt_dropped append that a first prompt
//     follows the handshake, or no longer does.
const Protocol = 4

// Version is the sulky version of this binary (set by main).
var Version = "dev"

// ClientMsg is a message from the daemon.
type ClientMsg struct {
	Op       string          `json:"op"`
	FromSeq  int64           `json:"from_seq,omitempty"`
	Protocol int             `json:"protocol,omitempty"` // hello: the client's Protocol (absent: 1)
	Frame    json.RawMessage `json:"frame,omitempty"`
	// Logged (send, protocol 2) replaces Frame in the log and in what
	// clients see: the frame without its secrets.
	Logged   json.RawMessage `json:"logged,omitempty"`
	Warnings []string        `json:"warnings,omitempty"` // start_warnings, protocol 3
}

// ServerMsg is a message to the daemon.
type ServerMsg struct {
	Type string             `json:"type"` // event | live
	Env  *eventlog.Envelope `json:"env,omitempty"`
}

// Linger is how long the socket stays open after the harness exited, so a
// (re)connecting daemon can still observe the exit.
var Linger = 10 * time.Second

// MaxFrame is the largest frame read from the harness; longer ones are
// dropped (and logged), so one runaway line cannot stop the shim.
var MaxFrame = 64 << 20

// clientWriteTimeout is how long one write to the client may take before
// the client is dropped (it then reattaches and replays from its offset).
// It bounds each write, in a replay as in the live queue, never a whole
// replay: a client that folds a long log slowly but steadily stays, as the
// daemon's Supervisor.ReplayIdle waits for a replay that moves on. The
// harness never waits on it: writes run on the client's own goroutine.
var clientWriteTimeout = 30 * time.Second

// clientQueueMax bounds the frame bytes queued for a client that reads
// slower than the harness writes. A client whose queue would grow past it
// is dropped rather than letting the shim's memory grow without bound or
// blocking the harness: everything is in events.jsonl, so the client
// reattaches and replays what it missed. A single envelope larger than the
// bound is still queued when the queue is empty.
var clientQueueMax = 64 << 20

// KillGrace is the time between SIGTERM and SIGKILL.
var KillGrace = 5 * time.Second

// harnessStarting, when set (tests), runs just before the harness starts.
var harnessStarting func()

// clientStalled, when set (tests), runs when a client is dropped for a full
// queue, a failed write or a failed replay.
var clientStalled func()

// attachStep, when set (tests), runs after step 1 and after step 2 of
// attach, so a test can let the harness write in between.
var attachStep func(step int)

type shim struct {
	layout paths.Layout
	id     string
	log    *log.Logger

	// mu serialises append, the enqueue to the client and its
	// registration. Nothing writes to a socket while holding it.
	mu     sync.Mutex
	w      *eventlog.Writer
	client *client
	stdin  *stdinQueue
	pgid   int
	exited bool
	closed chan struct{} // closed when a client acknowledged the exit
	once   sync.Once
	turns  *turnFeed // SULKY_TURN_FILE: queued under mu, folded outside it

	writeTimeout time.Duration // clientWriteTimeout at start
	queueMax     int           // clientQueueMax at start
	stalled      func()        // clientStalled at start
	attachStep   func(int)     // attachStep at start
}

// client is an attached daemon. Envelopes for it are queued under shim.mu
// and written by its own goroutine (writeLoop), so a client that stops
// reading never holds up the harness's output or the shim's lock.
type client struct {
	conn    net.Conn
	enc     *json.Encoder
	timeout time.Duration

	mu     sync.Mutex
	out    []*eventlog.Envelope
	queued int // frame bytes in out
	wake   chan struct{}
	done   chan struct{} // closed by drop
	once   sync.Once
}

func newClient(conn net.Conn, timeout time.Duration) *client {
	// Frames come escaped from the log (eventlog.Append and Read), so
	// the encoder would only search them again for < > &: the bytes on
	// the socket are the same either way.
	enc := json.NewEncoder(conn)
	enc.SetEscapeHTML(false)
	return &client{conn: conn, enc: enc, timeout: timeout, wake: make(chan struct{}, 1), done: make(chan struct{})}
}

// push queues env and reports whether it fit within max bytes.
func (c *client) push(env *eventlog.Envelope, max int) bool {
	c.mu.Lock()
	n := len(env.Frame)
	if len(c.out) > 0 && c.queued+n > max {
		c.mu.Unlock()
		return false
	}
	c.out = append(c.out, env)
	c.queued += n
	c.mu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
	return true
}

// write sends one message with the client's write deadline.
func (c *client) write(m ServerMsg) error {
	_ = c.conn.SetWriteDeadline(time.Now().Add(c.timeout))
	return c.enc.Encode(m)
}

// drop closes the connection and stops writeLoop. A write cut off by it
// leaves at most a broken last line, after which nothing else is written.
func (c *client) drop() {
	c.once.Do(func() {
		close(c.done)
		c.conn.Close()
	})
}

// writeLoop writes the queued envelopes in order until the client is
// dropped. A failed or timed-out write drops the client; it reattaches and
// replays from the log.
func (s *shim) writeLoop(c *client) {
	for {
		c.mu.Lock()
		batch := c.out
		c.out, c.queued = nil, 0
		c.mu.Unlock()
		for _, env := range batch {
			if err := c.write(ServerMsg{Type: "event", Env: env}); err != nil {
				stalled := false
				select {
				case <-c.done: // dropped on purpose; already logged
				default:
					s.log.Printf("client write failed, dropping: %v", err)
					stalled = true
				}
				s.dropClient(c)
				if stalled && s.stalled != nil {
					s.stalled()
				}
				return
			}
		}
		if len(batch) > 0 {
			continue
		}
		select {
		case <-c.wake:
		case <-c.done:
			return
		}
	}
}

// dropClient drops c and unregisters it if it is still the live client.
func (s *shim) dropClient(c *client) {
	c.drop()
	s.mu.Lock()
	if s.client == c {
		s.client = nil
	}
	s.mu.Unlock()
}

// Run executes the shim for session id until the harness exits.
func Run(layout paths.Layout, id string) error {
	logger := log.New(os.Stderr, "shim["+id+"] ", log.LstdFlags|log.Lmicroseconds)
	signal.Ignore(syscall.SIGHUP, syscall.SIGPIPE)

	var spec Spec
	b, err := os.ReadFile(layout.Spec(id))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, &spec); err != nil {
		return fmt.Errorf("spec: %w", err)
	}
	if len(spec.Command) == 0 {
		return errors.New("spec: empty command")
	}

	w, err := eventlog.OpenWriter(layout.Events(id))
	if err != nil {
		return err
	}
	defer w.Close()
	s := &shim{layout: layout, id: id, log: logger, w: w, closed: make(chan struct{}),
		writeTimeout: clientWriteTimeout, queueMax: clientQueueMax, stalled: clientStalled,
		attachStep: attachStep}
	s.turns = startTurnFeed(newTurnFile(os.Getenv("SULKY_TURN_FILE"), id, logger), layout.Events(id), w.Seq())

	sock := layout.ShimSocket(id)
	if err := paths.CheckSocket(sock); err != nil {
		return err
	}
	_ = os.Remove(sock)
	ln, err := net.Listen("unix", sock)
	if err != nil {
		return err
	}
	_ = os.Chmod(sock, 0o600)
	// Closing the listener removes the socket file. Nothing else may remove
	// it later: by then a new shim of the same session (reclaim) may own the
	// path.
	//
	// Clients are accepted only once the harness runs (or failed to start):
	// a client served earlier could send its first frame (initialize) before
	// there is a stdin to take it, and the frame would be lost. Until then a
	// dial waits in the listen backlog.
	var acceptOnce sync.Once
	accept := func() { acceptOnce.Do(func() { go s.acceptLoop(ln) }) }

	code, runErr := s.runHarness(spec, accept)
	// Also when the harness never started (a missing interpreter or
	// folder): a client that sees harness_exit may close at once.
	s.mu.Lock()
	s.exited = true
	s.mu.Unlock()
	accept()
	exit := eventlog.Sys{Event: eventlog.SysHarnessExit, Code: &code}
	if runErr != nil {
		exit.Error = runErr.Error()
		logger.Printf("harness: %v", runErr)
	}
	s.append(eventlog.DirSys, mustJSON(exit))
	s.turns.close() // before a reclaim's shim can take the session over
	logger.Printf("harness exited with %d; lingering up to %s", code, Linger)
	select {
	case <-time.After(Linger):
	case <-s.closed:
	}
	ln.Close()
	s.mu.Lock()
	if s.client != nil {
		s.client.drop()
		s.client = nil
	}
	s.mu.Unlock()
	return nil
}

// runHarness starts the harness, calls started once its stdin takes frames,
// and returns when it exited.
func (s *shim) runHarness(spec Spec, started func()) (int, error) {
	cmd := exec.Command(spec.Command[0], spec.Command[1:]...)
	cmd.Dir = spec.CWD
	cmd.Env = os.Environ()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if f, err := os.OpenFile(s.layout.HarnessStderr(s.id), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		cmd.Stderr = f
		defer f.Close()
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return -1, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return -1, err
	}
	if harnessStarting != nil {
		harnessStarting()
	}
	if err := cmd.Start(); err != nil {
		return -1, err
	}
	q := newStdinQueue(stdin, s.log)
	defer q.stop()
	s.mu.Lock()
	s.stdin = q
	s.pgid = cmd.Process.Pid
	s.mu.Unlock()
	s.append(eventlog.DirSys, mustJSON(eventlog.Sys{Event: eventlog.SysStarted, PID: cmd.Process.Pid, Shim: Version, Protocol: Protocol}))
	started()

	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		for range sigs {
			s.terminate()
		}
	}()

	readErr := acpReadFrames(stdout, func(frame []byte) {
		s.append(eventlog.DirIn, frame)
	}, func(n int) {
		s.log.Printf("dropped a frame of %d bytes (limit %d)", n, MaxFrame)
		s.append(eventlog.DirSys, mustJSON(eventlog.Sys{Event: eventlog.SysFrameDropped, Error: fmt.Sprintf("harness frame of %d bytes over the %d byte limit dropped", n, MaxFrame)}))
	})
	if readErr != nil {
		s.log.Printf("read stdout: %v", readErr)
	}
	err = cmd.Wait()
	signal.Stop(sigs)
	s.mu.Lock()
	s.exited = true
	s.mu.Unlock()
	code := cmd.ProcessState.ExitCode()
	var ee *exec.ExitError
	if err != nil && !errors.As(err, &ee) {
		return code, err
	}
	return code, nil
}

// append logs a frame and queues it for the attached client.
func (s *shim) append(dir string, frame []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	env, err := s.w.Append(dir, frame)
	if err != nil {
		s.log.Printf("append: %v", err)
		return
	}
	s.broadcastLocked(&env)
	s.turns.add(&env, false)
}

// broadcastLocked queues env for the client; the caller holds s.mu and
// has just appended env to the log, so the queue is in log order. A client
// whose queue is full is dropped (see clientQueueMax).
func (s *shim) broadcastLocked(env *eventlog.Envelope) {
	c := s.client
	if c == nil {
		return
	}
	if !c.push(env, s.queueMax) {
		s.log.Printf("client queue over %d bytes, dropping", s.queueMax)
		c.drop()
		s.client = nil
		if s.stalled != nil {
			s.stalled()
		}
	}
}

func (s *shim) acceptLoop(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		go s.serve(conn)
	}
}

func (s *shim) serve(conn net.Conn) {
	defer conn.Close()
	sc := bufio.NewScanner(conn)
	// Client frames go up to MaxFrame wrapped in a JSON envelope, and a
	// frame encoded with Go's default escaping (sulky's own frames, and
	// every message of daemons that escaped the envelope too) has < > &
	// as \u00XX, so a line can grow up to ~6x. The scanner must hold the
	// whole envelope or sc.Scan fails with bufio.ErrTooLong and the
	// client is dropped.
	sc.Buffer(make([]byte, 0, 1<<20), MaxFrame*6+4096)
	if !sc.Scan() {
		return
	}
	var hello ClientMsg
	if err := json.Unmarshal(sc.Bytes(), &hello); err != nil || hello.Op != "hello" {
		s.log.Printf("bad hello: %s", sc.Bytes())
		return
	}
	c := newClient(conn, s.writeTimeout)
	defer s.dropClient(c)
	if err := s.attach(c, hello.FromSeq); err != nil {
		s.log.Printf("attach: %v", err)
		select {
		case <-c.done: // a newer client took over
		default:
			if s.stalled != nil {
				s.stalled()
			}
		}
		return
	}
	go s.writeLoop(c)
	s.log.Printf("client attached from seq %d", hello.FromSeq)
	for sc.Scan() {
		var m ClientMsg
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			s.log.Printf("bad client msg: %v", err)
			continue
		}
		switch m.Op {
		case "send":
			s.send(m.Frame, m.Logged)
		case "start_warnings":
			if len(m.Warnings) != 0 {
				s.append(eventlog.DirSys, mustJSON(eventlog.Sys{Event: eventlog.SysStartWarnings, Warnings: m.Warnings}))
			}
		case "prompt_follows":
			s.append(eventlog.DirSys, mustJSON(eventlog.Sys{Event: eventlog.SysPromptFollows}))
		case "prompt_dropped":
			s.append(eventlog.DirSys, mustJSON(eventlog.Sys{Event: eventlog.SysPromptDropped}))
		case "terminate":
			s.terminate()
		case "close":
			s.mu.Lock()
			exited := s.exited
			s.mu.Unlock()
			if exited {
				s.once.Do(func() { close(s.closed) })
			}
		}
	}
	if err := sc.Err(); err != nil {
		s.log.Printf("client stream: %v", err)
	}
}

// attach replays the log from fromSeq, sends live and registers c as the
// live client; serve starts c's writeLoop afterwards. No step writes to
// the socket under s.mu:
//
//  1. Without the lock, the log is replayed up to its end at that moment.
//  2. Under the lock, c becomes the live client (the newest client wins)
//     and upto, the last seq written so far, is noted. Every later
//     append queues its envelope for c, in log order.
//  3. Without the lock, the envelopes appended during step 1 (seq ≤
//     upto) are replayed from where step 1 stopped, then live is sent.
//
// The replay ends at upto and the queue starts after it, so the client
// sees every envelope once and in order. The queue is written only once
// attach returned; until then it fills, bounded by clientQueueMax.
//
// Each replayed envelope is written with its own deadline (c.write), so
// the replay may take as long as the client keeps reading.
func (s *shim) attach(c *client, fromSeq int64) error {
	last := fromSeq - 1
	var upto int64 = -1 // < 0: no bound (step 1)
	replay := func(e eventlog.Envelope) error {
		if upto >= 0 && e.Seq > upto {
			return errReplayDone
		}
		last = e.Seq
		return c.write(ServerMsg{Type: "event", Env: &e})
	}
	path := s.layout.Events(s.id)
	off, err := eventlog.ReadOffset(path, 0, last, replay)
	if err != nil {
		return err
	}
	if s.attachStep != nil {
		s.attachStep(1)
	}
	s.mu.Lock()
	if s.client != nil {
		s.client.drop() // newest client wins
	}
	s.client = c
	upto = s.w.Seq()
	s.mu.Unlock()
	if s.attachStep != nil {
		s.attachStep(2)
	}
	// Lines up to upto were complete before the lock was released; later
	// ones may be half written, and the queue holds them anyway.
	if last < upto {
		if _, err := eventlog.ReadOffset(path, off, last, replay); err != nil && !errors.Is(err, errReplayDone) {
			return err
		}
	}
	if last < upto { // the queue starts after upto: a gap
		return fmt.Errorf("replay stopped at seq %d of %d", last, upto)
	}
	return c.write(ServerMsg{Type: "live"})
}

// errReplayDone stops attach's catch-up at the first queued envelope.
var errReplayDone = errors.New("replay done")

func (s *shim) send(frame, logged json.RawMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stdin == nil || s.exited {
		s.log.Printf("send while harness not running; dropped")
		return
	}
	if len(logged) == 0 {
		logged = frame
	}
	env, err := s.w.Append(eventlog.DirOut, logged)
	if err != nil {
		s.log.Printf("append: %v", err)
		return
	}
	// The client sees the frame first; the harness gets it once the turn
	// file has folded it (fed): a prompt only when its turn's number is
	// on disk, an answer only when what it answers is folded.
	s.broadcastLocked(&env)
	fed := s.turns.add(&env, true)
	// Queued under the lock, so stdin gets frames in log order; written
	// without it, so a harness that is not reading cannot stall the shim.
	s.stdin.push(append(append([]byte{}, frame...), '\n'), fed)
}

func (s *shim) terminate() {
	s.mu.Lock()
	pgid, exited := s.pgid, s.exited
	s.mu.Unlock()
	if exited || pgid == 0 {
		return
	}
	s.append(eventlog.DirSys, mustJSON(eventlog.Sys{Event: eventlog.SysTerminateRequested}))
	_ = syscall.Kill(-pgid, syscall.SIGTERM)
	go func() {
		time.Sleep(KillGrace)
		s.mu.Lock()
		exited := s.exited
		s.mu.Unlock()
		if !exited {
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
		}
	}()
}

// acpReadFrames calls fn for every non-empty line of r. A line longer than
// MaxFrame is skipped (tooLong gets its size) and reading goes on: the
// harness must never block on a full stdout pipe.
func acpReadFrames(r io.Reader, fn func([]byte), tooLong func(int)) error {
	br := bufio.NewReaderSize(r, 1<<20)
	var line []byte
	dropped := 0 // > 0 while skipping an over-long line
	for {
		chunk, err := br.ReadSlice('\n')
		if dropped > 0 {
			dropped += len(chunk)
		} else if line = append(line, chunk...); len(line) > MaxFrame {
			dropped, line = len(line), line[:0]
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if dropped > 0 {
			if err == nil {
				tooLong(dropped)
				dropped = 0
			}
		} else if l := bytes.TrimRight(line, "\r\n"); len(l) > 0 {
			fn(append([]byte(nil), l...))
		}
		line = line[:0]
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// stdinQueue feeds the harness's stdin from its own goroutine. Frames are
// pushed in log order and written in that order. A frame with a ready
// channel waits for it, and the frames after it wait with it.
type stdinQueue struct {
	mu     sync.Mutex
	frames []stdinFrame
	wake   chan struct{}
	done   chan struct{}
}

type stdinFrame struct {
	b     []byte
	ready <-chan struct{} // nil: write at once
}

func newStdinQueue(w io.WriteCloser, log *log.Logger) *stdinQueue {
	q := &stdinQueue{wake: make(chan struct{}, 1), done: make(chan struct{})}
	go func() {
		defer w.Close()
		for {
			q.mu.Lock()
			batch := q.frames
			q.frames = nil
			q.mu.Unlock()
			for _, f := range batch {
				if f.ready != nil {
					select {
					case <-f.ready:
					case <-q.done:
						return
					}
				}
				if _, err := w.Write(f.b); err != nil {
					log.Printf("write harness stdin: %v", err)
				}
			}
			if len(batch) > 0 {
				continue
			}
			select {
			case <-q.wake:
			case <-q.done:
				return
			}
		}
	}()
	return q
}

func (q *stdinQueue) push(b []byte, ready <-chan struct{}) {
	q.mu.Lock()
	q.frames = append(q.frames, stdinFrame{b, ready})
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *stdinQueue) stop() { close(q.done) }

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
