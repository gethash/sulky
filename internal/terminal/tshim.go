package terminal

import (
	"bufio"
	"encoding/json"
	"errors"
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
//
// The protocol only grows, since a daemon drives the shims of older
// versions: the replay's total (bytes written since the start, so a
// client knows the offset of what follows) is a field older shims leave
// out.

// ShimSpec is what a terminal shim runs; the daemon writes it beside the
// socket.
type ShimSpec struct {
	Info   Info     `json:"info"` // ID, WorkspaceID, Name, Command
	Dir    string   `json:"dir"`
	Env    []string `json:"env"`
	Rows   uint16   `json:"rows,omitempty"`
	Cols   uint16   `json:"cols,omitempty"`
	Socket string   `json:"socket"`
}

// ShimLinger is how long a terminal shim waits for a client to acknowledge
// the exit of its process.
var ShimLinger = 10 * time.Second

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

	mu      sync.Mutex
	info    Info
	buf     []byte
	total   int64 // bytes written since the start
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
	s := &tshim{spec: spec, ptmx: ptmx, cmd: cmd, clients: map[*tclient]struct{}{}, acked: make(chan struct{})}
	s.info = spec.Info
	s.info.PID, s.info.Running, s.info.StartedAt = cmd.Process.Pid, true, time.Now().UnixMilli()
	go s.accept(ln)
	s.pump()
	select {
	case <-s.acked:
	case <-time.After(ShimLinger):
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
		c.out <- shimMsg{Type: "out", Data: append([]byte(nil), s.buf...), Total: s.total}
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
		_ = c.conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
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
		switch m.Op {
		case "write":
			if s.running() {
				_, _ = s.ptmx.Write(m.Data)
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
			s.buf = append(s.buf, chunk...)
			s.total += int64(len(chunk))
			if len(s.buf) > BufferSize {
				s.buf = append([]byte(nil), s.buf[len(s.buf)-BufferSize:]...)
			}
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
	s.ptmx.Close()
	s.mu.Lock()
	s.info.Running = false
	s.info.ExitCode = &code
	s.info.EndedAt = time.Now().UnixMilli()
	info := s.info
	s.broadcast(shimMsg{Type: "info", Info: &info})
	s.broadcast(shimMsg{Type: "exit", Code: code})
	s.mu.Unlock()
}

// kill sends SIGHUP and SIGTERM to the process group, SIGKILL after 3s.
func (s *tshim) kill() {
	if !s.running() {
		return
	}
	pgid := s.cmd.Process.Pid // pty.Start makes the child a session leader
	_ = syscall.Kill(-pgid, syscall.SIGHUP)
	_ = syscall.Kill(-pgid, syscall.SIGTERM)
	go func() {
		time.Sleep(3 * time.Second)
		if s.running() {
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
		}
	}()
}
