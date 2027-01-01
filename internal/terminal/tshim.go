package terminal

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
)

// A terminal shim (`sulky tshim <spec>`) owns one terminal's PTY and
// process, so they outlive the daemon like an agent session's shim does.
// It serves its socket with NDJSON: to the client info, out (the replay
// buffer first, then live output) and exit; from it write, resize, kill and
// ack. Once the process exited, the shim waits until a client acknowledged
// the exit (or ShimLinger passed), so a restarting daemon still sees it.
// It also leaves the exit in a file beside its spec (<key>.exit, the
// terminal's Info), which only an acknowledgement removes: a daemon that
// comes back after the shim went still learns how the process ended
// (Recover). A setup's exit code decides whether its workspace is ready.
//
// The protocol only grows, since a daemon drives the shims of older
// versions: the replay's total (bytes written since the start, so a
// client knows the offset of what follows) is a field older shims leave
// out, and so is the exit file.

// ShimSpec is what a terminal shim runs; the daemon writes it beside the
// socket.
type ShimSpec struct {
	Info   Info     `json:"info"` // ID, WorkspaceID, Name, Command
	Dir    string   `json:"dir"`
	Env    []string `json:"env"`
	Rows   uint16   `json:"rows,omitempty"`
	Cols   uint16   `json:"cols,omitempty"`
	Socket string   `json:"socket"`
	// Linger replaces ShimLinger for this shim (0: ShimLinger); tests
	// shorten it.
	Linger time.Duration `json:"linger,omitempty"`
}

// ShimLinger is how long a terminal shim waits for a client to acknowledge
// the exit of its process.
var ShimLinger = 10 * time.Second

// exitPath is the exit file of the shim whose spec, socket or exit file
// is path.
func exitPath(path string) string {
	return strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(path, ".json"), ".sock"), ".exit") + ".exit"
}

// writeExit writes the exit file atomically: a daemon never reads half
// of one.
func writeExit(path string, info Info) error {
	b, err := json.Marshal(info)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// clientWriteTimeout is how long one write to a client may take before
// the client is dropped.
const clientWriteTimeout = 30 * time.Second

// killGrace is how long a killed process group has after SIGHUP and
// SIGTERM before SIGKILL.
const killGrace = 3 * time.Second

// inputMax bounds the input waiting for a process that does not read its
// terminal (the PTY itself takes about 1 KB on macOS).
const inputMax = 1 << 20

type shimMsg struct {
	Type string `json:"type"` // info | out | exit
	Info *Info  `json:"info,omitempty"`
	Data []byte `json:"data,omitempty"`
	Code int    `json:"code,omitempty"`
	// Total, on the replay: bytes the process wrote so far, the replayed
	// ones included (0 from a shim older than the field).
	Total int64 `json:"total,omitempty"`
}

type clientMsg struct {
	Op   string `json:"op"` // write | resize | kill | ack
	Data []byte `json:"data,omitempty"`
	Rows uint16 `json:"rows,omitempty"`
	Cols uint16 `json:"cols,omitempty"`
}

type tshim struct {
	spec ShimSpec
	ptmx *os.File
	cmd  *exec.Cmd
	in   *inputQueue
	exit string // the exit file

	mu      sync.Mutex
	info    Info
	killed  chan struct{} // made by the first kill; closed once its SIGKILL went
	buf     replayBuf     // the replay buffer: recent output, addressed by offsets
	clients map[*tclient]struct{}
	acked   chan struct{}
	ackOnce sync.Once
}

type tclient struct {
	conn net.Conn
	out  chan shimMsg
}

// RunShim runs the terminal shim for the spec at specPath until its
// process exited and the exit was acknowledged (or ShimLinger passed).
func RunShim(specPath string) error {
	b, err := os.ReadFile(specPath)
	if err != nil {
		return err
	}
	var spec ShimSpec
	if err := json.Unmarshal(b, &spec); err != nil {
		return err
	}
	if len(spec.Info.Command) == 0 {
		return errors.New("terminal shim: empty command")
	}
	_ = os.Remove(spec.Socket)
	ln, err := net.Listen("unix", spec.Socket)
	if err != nil {
		return err
	}
	_ = os.Chmod(spec.Socket, 0o600)
	defer func() {
		ln.Close()
		_ = os.Remove(spec.Socket)
		_ = os.Remove(specPath)
		_ = os.Remove(strings.TrimSuffix(specPath, ".json") + ".log") // a clean end needs no log
	}()

	cmd := exec.Command(spec.Info.Command[0], spec.Info.Command[1:]...)
	cmd.Dir = spec.Dir
	cmd.Env = append(spec.Env, "TERM=xterm-256color")
	rows, cols := spec.Rows, spec.Cols
	if rows == 0 || cols == 0 {
		rows, cols = 40, 120
	}
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: rows, Cols: cols})
	if err != nil {
		return err
	}
	s := &tshim{spec: spec, ptmx: ptmx, cmd: cmd, in: newInputQueue(ptmx, inputMax), exit: exitPath(specPath), clients: map[*tclient]struct{}{}, acked: make(chan struct{})}
	s.info = spec.Info
	s.info.PID, s.info.Running, s.info.StartedAt = cmd.Process.Pid, true, time.Now().UnixMilli()
	go s.accept(ln)
	s.pump()
	linger := ShimLinger
	if spec.Linger > 0 {
		linger = spec.Linger
	}
	select {
	case <-s.acked:
		_ = os.Remove(s.exit) // a client has the exit
	case <-time.After(linger):
	}
	// The leader may have gone on SIGTERM while members of its group that
	// ignore it live on: stay until the kill's SIGKILL went.
	s.mu.Lock()
	killed := s.killed
	s.mu.Unlock()
	if killed != nil {
		<-killed
	}
	s.mu.Lock()
	for c := range s.clients {
		close(c.out)
	}
	s.clients = nil
	s.mu.Unlock()
	return nil
}

func (s *tshim) accept(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		c := &tclient{conn: conn, out: make(chan shimMsg, 4096)}
		s.mu.Lock()
		if s.clients == nil { // shutting down
			s.mu.Unlock()
			conn.Close()
			continue
		}
		info := s.info
		c.out <- shimMsg{Type: "info", Info: &info}
		c.out <- shimMsg{Type: "out", Data: s.buf.snapshot(), Total: s.buf.total}
		if !info.Running {
			c.out <- shimMsg{Type: "exit", Code: *info.ExitCode}
		}
		s.clients[c] = struct{}{}
		s.mu.Unlock()
		go c.write()
		go s.read(c)
	}
}

// write sends a client its messages; one that cannot keep up is dropped
// (it reattaches and gets the replay buffer).
func (c *tclient) write() {
	enc := json.NewEncoder(c.conn)
	for m := range c.out {
		_ = c.conn.SetWriteDeadline(time.Now().Add(clientWriteTimeout))
		if err := enc.Encode(m); err != nil {
			break
		}
	}
	c.conn.Close()
}

func (s *tshim) read(c *tclient) {
	sc := bufio.NewScanner(c.conn)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		var m clientMsg
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		// Input is only queued: a process that does not read its terminal
		// must not keep this loop from the kill, resize and ack behind it.
		switch m.Op {
		case "write":
			if s.running() {
				s.in.push(m.Data)
			}
		case "resize":
			if s.running() {
				_ = pty.Setsize(s.ptmx, &pty.Winsize{Rows: m.Rows, Cols: m.Cols})
			}
		case "kill":
			s.kill()
		case "ack":
			if !s.running() {
				s.ackOnce.Do(func() { close(s.acked) })
			}
		}
	}
	s.mu.Lock()
	if _, ok := s.clients[c]; ok {
		delete(s.clients, c)
		close(c.out)
	}
	s.mu.Unlock()
}

func (s *tshim) running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.info.Running
}

// broadcast queues m for every client; a full queue drops that client.
// Caller holds s.mu.
func (s *tshim) broadcast(m shimMsg) {
	for c := range s.clients {
		select {
		case c.out <- m:
		default:
			delete(s.clients, c)
			close(c.out)
		}
	}
}

func (s *tshim) pump() {
	b := make([]byte, 32<<10)
	for {
		n, err := s.ptmx.Read(b)
		if n > 0 {
			chunk := append([]byte(nil), b[:n]...)
			s.mu.Lock()
			s.buf.append(chunk)
			s.broadcast(shimMsg{Type: "out", Data: chunk})
			s.mu.Unlock()
		}
		if err != nil {
			break // EIO when the process side closed
		}
	}
	_ = s.cmd.Wait()
	code := s.cmd.ProcessState.ExitCode()
	if ws, ok := s.cmd.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		code = 128 + int(ws.Signal())
	}
	s.in.close()
	s.ptmx.Close()
	s.mu.Lock()
	s.info.Running = false
	s.info.ExitCode = &code
	s.info.EndedAt = time.Now().UnixMilli()
	info := s.info
	// Written before any client hears of the exit, so the file a client
	// removes once it has the exit is never written after that.
	if err := writeExit(s.exit, info); err != nil {
		log.Printf("terminal exit file: %v", err)
	}
	s.broadcast(shimMsg{Type: "info", Info: &info})
	s.broadcast(shimMsg{Type: "exit", Code: code})
	s.mu.Unlock()
}

// kill sends SIGHUP and SIGTERM to the process group, SIGKILL after
// killGrace. SIGKILL goes to the group even when the leader has gone by
// then: a member that ignores SIGTERM and SIGHUP (a dev server's worker, a
// watcher) would otherwise outlive the kill. The group id cannot be
// reused while a member lives, and ESRCH once none does is harmless.
func (s *tshim) kill() {
	s.in.close() // input for a process that is going only delays it
	s.mu.Lock()
	if !s.info.Running {
		s.mu.Unlock()
		return
	}
	first := s.killed == nil
	if first {
		s.killed = make(chan struct{})
	}
	killed := s.killed
	s.mu.Unlock()
	pgid := s.cmd.Process.Pid // pty.Start makes the child a session leader
	_ = syscall.Kill(-pgid, syscall.SIGHUP)
	_ = syscall.Kill(-pgid, syscall.SIGTERM)
	if !first {
		return
	}
	go func() {
		time.Sleep(killGrace)
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
		close(killed)
	}()
}

// inputQueue feeds the PTY from its own goroutine, so the goroutine that
// reads a client's ops never blocks on a process that does not read its
// terminal. It holds at most max bytes (one push larger than that still
// goes into an empty queue: a big paste). Input beyond it is dropped, the
// newest first, as a full tty input queue drops what is typed into it:
// the process still gets the start of the input, in order, rather than a
// hole in the middle of a paste. The queue only fills when the process
// has not read for a long while; the drop is logged once per episode.
type inputQueue struct {
	mu       sync.Mutex
	bufs     [][]byte
	n        int // bytes queued, the one being written included
	max      int
	closed   bool
	dropping bool
	wake     chan struct{}
	done     chan struct{} // closed when the writer goroutine ended
}

func newInputQueue(w io.Writer, max int) *inputQueue {
	q := &inputQueue{max: max, wake: make(chan struct{}, 1), done: make(chan struct{})}
	go q.run(w)
	return q
}

// push queues b and reports whether it was taken: false when the queue
// is full or closed.
func (q *inputQueue) push(b []byte) bool {
	if len(b) == 0 {
		return true
	}
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return false
	}
	if q.n > 0 && q.n+len(b) > q.max {
		if !q.dropping {
			q.dropping = true
			log.Printf("terminal input: %d bytes wait for the process to read them; dropping input until it does", q.n)
		}
		q.mu.Unlock()
		return false
	}
	q.dropping = false
	q.bufs = append(q.bufs, b)
	q.n += len(b)
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
	return true
}

// close drops what waits and ends the writer once its current write
// returned (a PTY write returns when the process reads or is gone).
func (q *inputQueue) close() {
	q.mu.Lock()
	q.closed = true
	q.bufs, q.n = nil, 0
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *inputQueue) run(w io.Writer) {
	defer close(q.done)
	for {
		q.mu.Lock()
		if q.closed {
			q.mu.Unlock()
			return
		}
		if len(q.bufs) == 0 {
			q.mu.Unlock()
			<-q.wake
			continue
		}
		b := q.bufs[0]
		q.bufs[0] = nil
		q.bufs = q.bufs[1:]
		q.mu.Unlock()
		_, err := w.Write(b)
		q.mu.Lock()
		if !q.closed {
			q.n -= len(b)
		}
		q.mu.Unlock()
		if err != nil { // EIO: the process side is gone
			q.close()
			return
		}
	}
}
