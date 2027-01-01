// Package terminal manages the PTY processes of workspaces: an interactive
// shell, the run script (dev server) and setup/teardown. Each runs in its
// own terminal shim (`sulky tshim`, RunShim), which owns the PTY and the
// process, so they outlive the daemon like agent sessions do; the Manager
// in the daemon is a client of those shims and reattaches to them after a
// restart (Recover). Any number of API clients can attach to a terminal; a
// ring buffer replays recent output. Output is addressed by byte offsets
// since the terminal started, so a client sees what it missed and can
// resume from where it was; subscribers get it coalesced (BatchWindow).
package terminal

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// BufferSize is the replay buffer per terminal.
const BufferSize = 256 << 10

// replayBuf is a terminal's replay buffer: the most recent BufferSize
// bytes of output, addressed by the offset each byte had since the
// terminal started. A terminal that prints a few lines keeps a small
// buffer that grows with its output; once the output approaches
// BufferSize the capacity switches to 2×BufferSize and stays there, so
// an append fits without a copy or an allocation until the buffer
// outgrows that, and only then is it compacted in place (the kept
// bytes copied to the front, the slice resliced). A full buffer
// therefore costs one copy every 256 KB written instead of one per
// chunk, and the lock around it is held for far less. Readers trim the
// slack away (tail): they only ever see the most recent BufferSize
// bytes.
type replayBuf struct {
	buf   []byte
	total int64 // offset after the last byte received; the kept bytes end there
}

// append adds data, whose first byte sits at offset total.
func (b *replayBuf) append(data []byte) {
	if len(b.buf)+len(data) > BufferSize && cap(b.buf) < 2*BufferSize {
		// The output approaches the buffer: switch to the working size
		// (2×BufferSize) once, so the appends between compactions never
		// allocate again. A terminal that prints a few lines never gets
		// here and keeps its small buffer.
		nb := make([]byte, 2*BufferSize)
		copy(nb, b.buf)
		b.buf = nb[:len(b.buf)]
	}
	if len(b.buf)+len(data) > cap(b.buf) && len(b.buf) > BufferSize {
		// No room without a new allocation: compact in place, keeping
		// the most recent BufferSize bytes at the front.
		n := copy(b.buf, b.buf[len(b.buf)-BufferSize:])
		b.buf = b.buf[:n]
	}
	b.buf = append(b.buf, data...)
	b.total += int64(len(data))
}

// tail is the buffered output: the most recent BufferSize bytes (the
// slack between compactions is trimmed away).
func (b *replayBuf) tail() []byte {
	if len(b.buf) > BufferSize {
		return b.buf[len(b.buf)-BufferSize:]
	}
	return b.buf
}

// snapshot returns the buffered output as a copy.
func (b *replayBuf) snapshot() []byte {
	return append([]byte(nil), b.tail()...)
}

// from returns the buffered output from offset on and where it starts:
// at the buffer's start when offset is older than the buffer, or later
// than everything written (an offset from before a restart).
func (b *replayBuf) from(offset int64) ([]byte, int64) {
	tail := b.tail()
	first := b.total - int64(len(tail))
	if offset < first || offset > b.total {
		offset = first
	}
	return append([]byte(nil), tail[offset-first:]...), offset
}

// shimDialTimeout bounds connecting to a terminal shim and reading its
// hello; stopWait is how long the daemon waits for a killed terminal's
// read loop to end.
const (
	shimDialTimeout = 5 * time.Second
	stopWait        = 5 * time.Second
)

// BatchWindow is how long output is gathered before it goes to a
// subscriber: a busy dev server writes many small chunks, and each is a
// notification to every client. maxBatch sends earlier.
var BatchWindow = 16 * time.Millisecond

const maxBatch = 64 << 10

// Info describes a terminal.
type Info struct {
	ID          string   `json:"id"` // "<workspace-id>:<name>"
	WorkspaceID string   `json:"workspace_id"`
	Name        string   `json:"name"` // shell | run | setup | teardown | …
	Command     []string `json:"command"`
	PID         int      `json:"pid"`
	Running     bool     `json:"running"`
	ExitCode    *int     `json:"exit_code,omitempty"`
	StartedAt   int64    `json:"started_at"`
	EndedAt     int64    `json:"ended_at,omitempty"`
	// Title is what the person called the terminal (terminal.rename; ""
	// none: show Name). The daemon keeps it, not the terminal's shim.
	Title string `json:"title,omitempty"`
}

// Spec describes how to start a terminal.
type Spec struct {
	WorkspaceID string
	Name        string
	Command     []string
	Dir         string
	Env         []string
	Rows, Cols  uint16
}

type Term struct {
	m    *Manager
	sock string // the shim's socket, redialled when the connection is lost

	sendMu sync.Mutex // one message on the connection at a time

	mu    sync.Mutex
	conn  net.Conn      // to the shim; a reattach replaces it
	lost  chan struct{} // while the connection is being replaced; closed after
	ended bool          // the connection went for good: nothing more to send
	info  Info
	buf   replayBuf // the replay buffer: recent output, addressed by offsets
	subs  map[*Sub]struct{}
	done  chan struct{}
}

// Sub receives output of one terminal.
type Sub struct {
	C    chan Chunk
	Exit chan int // receives the exit code once, after the last chunk
	t    *Term

	// Output gathered for the next chunk (guarded by t.mu).
	pending   []byte
	pendingAt int64
	timer     *time.Timer
}

// Chunk is output from Offset on. A chunk that does not start where the
// previous one ended follows output dropped for a slow subscriber.
type Chunk struct {
	Offset int64
	Data   []byte
}

type Manager struct {
	// Dir holds the shims' sockets and specs.
	Dir string
	// Spawn starts the terminal shim for a spec file and returns once it
	// runs (it serves its socket shortly after). Default: none; the daemon
	// sets it to start `sulky tshim <spec>`, tests run RunShim in process.
	Spawn func(specPath string) error
	// OnExit is called after a terminal's process ended.
	OnExit func(Info)
	// Linger is how long the shims it starts wait for the acknowledgement
	// of an exit (0: ShimLinger); tests shorten it.
	Linger time.Duration

	// sendTimeout bounds a write to a shim (0: defaultSendTimeout).
	sendTimeout time.Duration

	mu       sync.Mutex
	terms    map[string]*Term
	starting map[string]*sync.Mutex // one Start at a time per terminal id
	detached bool
	titles   sync.Map // terminal id → title
}

// SetTitle gives the terminal id a title its Info carries ("" removes it),
// also one that starts later under that id.
func (m *Manager) SetTitle(id, title string) {
	if title == "" {
		m.titles.Delete(id)
		return
	}
	m.titles.Store(id, title)
}

// NewManager returns a manager whose shims live in dir.
func NewManager(dir string, spawn func(specPath string) error) *Manager {
	return &Manager{Dir: dir, Spawn: spawn, terms: map[string]*Term{}, starting: map[string]*sync.Mutex{}}
}

// ID builds a terminal id.
func ID(workspaceID, name string) string { return workspaceID + ":" + name }

// key is a terminal's file name in Dir: readable when the id is plain, a
// hash otherwise (names come from clients).
func key(id string) string {
	ok := id != ""
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == ':' || r == '.') {
			ok = false
		}
	}
	if ok && len(id) <= 60 {
		return strings.ReplaceAll(id, ":", "-")
	}
	h := sha256.Sum256([]byte(id))
	return hex.EncodeToString(h[:12])
}

// Start launches a terminal. If one with the same id is still running it is
// returned unchanged (restart=false) or killed and replaced (restart=true).
func (m *Manager) Start(s Spec, restart bool) (*Term, error) {
	id := ID(s.WorkspaceID, s.Name)
	// Without this, two concurrent starts of one id both spawn, and the
	// first process drops out of the map where Kill and archive find it.
	m.mu.Lock()
	lock := m.starting[id]
	if lock == nil {
		lock = &sync.Mutex{}
		m.starting[id] = lock
	}
	m.mu.Unlock()
	lock.Lock()
	defer lock.Unlock()
	m.mu.Lock()
	old := m.terms[id]
	m.mu.Unlock()
	if old != nil && old.Running() {
		if !restart {
			return old, nil
		}
		if err := old.Kill(); err != nil {
			return nil, fmt.Errorf("terminal %s: stop: %w", id, err)
		}
		select {
		case <-old.done:
		case <-time.After(stopWait):
			return nil, fmt.Errorf("terminal %s did not stop", id)
		}
	}
	if old != nil {
		_ = old.send(clientMsg{Op: "ack"}) // an ended one's shim may go now
	}
	if len(s.Command) == 0 {
		return nil, errors.New("terminal: empty command")
	}
	if m.Spawn == nil {
		return nil, errors.New("terminal: no way to start a terminal shim")
	}
	if err := os.MkdirAll(m.Dir, 0o700); err != nil {
		return nil, err
	}
	// Each shim gets files of its own: one that is still lingering removes
	// only its own socket and spec when it goes.
	rnd := make([]byte, 4)
	_, _ = rand.Read(rnd)
	k := key(id) + "-" + hex.EncodeToString(rnd)
	spec := ShimSpec{Info: Info{ID: id, WorkspaceID: s.WorkspaceID, Name: s.Name, Command: s.Command},
		Dir: s.Dir, Env: s.Env, Rows: s.Rows, Cols: s.Cols, Socket: filepath.Join(m.Dir, k+".sock"), Linger: m.Linger}
	b, _ := json.Marshal(spec)
	specPath := filepath.Join(m.Dir, k+".json")
	if err := os.WriteFile(specPath, b, 0o600); err != nil {
		return nil, err
	}
	_ = os.Remove(spec.Socket) // a dead shim's; the new one listens there
	if err := m.Spawn(specPath); err != nil {
		return nil, err
	}
	var conn net.Conn
	var err error
	for deadline := time.Now().Add(shimDialTimeout); ; {
		if conn, err = net.Dial("unix", spec.Socket); err == nil || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		return nil, fmt.Errorf("terminal %s: shim did not come up: %w", id, err)
	}
	return m.attach(conn, spec.Socket)
}

// handshake reads what a shim sends a new client first: its info and the
// replay buffer (replay.Type is "" when that is not one). On an error it
// closes conn.
func handshake(conn net.Conn) (sc *bufio.Scanner, info Info, replay shimMsg, err error) {
	sc = bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 64<<10), 2*BufferSize+(1<<20))
	_ = conn.SetReadDeadline(time.Now().Add(shimDialTimeout))
	if !sc.Scan() {
		conn.Close()
		return nil, info, replay, fmt.Errorf("terminal shim: no info: %v", sc.Err())
	}
	var first shimMsg
	if err := json.Unmarshal(sc.Bytes(), &first); err != nil || first.Type != "info" || first.Info == nil {
		conn.Close()
		return nil, info, replay, fmt.Errorf("terminal shim: unexpected %q", sc.Bytes())
	}
	// The replay buffer always follows: read it here, so a reattached
	// terminal has its output at once.
	if !sc.Scan() {
		conn.Close()
		return nil, info, replay, fmt.Errorf("terminal shim: no replay: %v", sc.Err())
	}
	_ = conn.SetReadDeadline(time.Time{})
	if json.Unmarshal(sc.Bytes(), &replay) != nil || replay.Type != "out" {
		replay = shimMsg{}
	}
	return sc, *first.Info, replay, nil
}

// attach reads a shim's first messages (info and replay) and registers
// the term.
func (m *Manager) attach(conn net.Conn, sock string) (*Term, error) {
	sc, info, replay, err := handshake(conn)
	if err != nil {
		return nil, err
	}
	t := &Term{m: m, sock: sock, conn: conn, info: info, subs: map[*Sub]struct{}{}, done: make(chan struct{})}
	if replay.Type == "out" {
		// A shim older than the total: offsets start at its buffer.
		t.buf = replayBuf{buf: replay.Data, total: max(replay.Total, int64(len(replay.Data)))}
	}
	m.register(t)
	go t.read(conn, sc)
	return t, nil
}

// register makes t the terminal of its id. After a restart two shims may
// serve one id: a lingering ended one and the one started after it. The
// running one is the terminal.
func (m *Manager) register(t *Term) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if cur := m.terms[t.info.ID]; cur == nil || !cur.Running() || t.info.Running {
		m.terms[t.info.ID] = t
	}
}

// ended makes a terminal from the exit file a shim left behind when it
// went before any client acknowledged the exit: it has no shim and no
// output, only how its process ended.
func (m *Manager) ended(path string) (*Term, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var info Info
	if err := json.Unmarshal(b, &info); err != nil {
		return nil, err
	}
	if info.ID == "" || info.ExitCode == nil {
		return nil, fmt.Errorf("terminal exit file %s: no exit", path)
	}
	info.Running = false
	t := &Term{m: m, info: info, ended: true, subs: map[*Sub]struct{}{}, done: make(chan struct{})}
	close(t.done)
	m.register(t)
	return t, nil
}

func (m *Manager) isDetached() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.detached
}

// read follows the shim over conn, and over the connections that replace
// it when it is lost while the shim still runs: a write that failed
// closed it (send), or the shim dropped a client that could not keep up.
// Only a shim that is gone ends the terminal without its exit.
func (t *Term) read(conn net.Conn, sc *bufio.Scanner) {
	for {
		exited := t.follow(sc)
		conn.Close()
		if exited || t.m.isDetached() {
			break
		}
		var err error
		if conn, sc, err = t.reattach(); err != nil {
			if !t.m.isDetached() {
				t.finish(-1)
			}
			break
		}
	}
	t.mu.Lock()
	t.ended = true
	if t.lost != nil { // senders waiting for a reattach that will not come
		close(t.lost)
		t.lost = nil
	}
	t.mu.Unlock()
}

// reattach dials the shim again after the connection was lost and
// catches up on the output that went by meanwhile. Senders wait for it.
func (t *Term) reattach() (net.Conn, *bufio.Scanner, error) {
	t.mu.Lock()
	if t.lost == nil {
		t.lost = make(chan struct{})
	}
	t.mu.Unlock()
	conn, err := net.DialTimeout("unix", t.sock, shimDialTimeout)
	if err != nil {
		return nil, nil, err
	}
	sc, info, replay, err := handshake(conn)
	if err != nil {
		return nil, nil, err
	}
	t.mu.Lock()
	t.info = info
	// A shim older than the total gives no offsets to line its replay up
	// with: what went by while the connection was down is not caught up.
	if replay.Type == "out" && replay.Total > 0 {
		t.catchUp(replay.Data, replay.Total)
	}
	t.conn = conn
	close(t.lost)
	t.lost = nil
	t.mu.Unlock()
	if t.m.isDetached() { // Detach may have closed the old connection only
		conn.Close()
		return nil, nil, errors.New("terminal: detached")
	}
	return conn, sc, nil
}

// catchUp adds what the shim's replay (data, ending at offset total) has
// beyond the buffer. When more went by than the replay holds, the buffer
// starts over from it and a subscriber's next chunk shows the gap. Caller
// holds t.mu.
func (t *Term) catchUp(data []byte, total int64) {
	first := total - int64(len(data))
	switch {
	case t.buf.total >= first && t.buf.total < total:
		off := t.buf.total
		missed := data[off-first:]
		t.buf.append(missed)
		for s := range t.subs {
			s.add(off, missed)
		}
	case t.buf.total < first:
		t.buf = replayBuf{buf: append([]byte(nil), data...), total: total}
		for s := range t.subs {
			s.flush()
			s.add(first, data)
		}
	}
}

// follow reads the shim's messages until the connection ends: output
// into the buffer and to subscribers, the exit to waiters and OnExit,
// then acknowledges it so the shim may go. It reports whether the exit
// came.
func (t *Term) follow(sc *bufio.Scanner) (exited bool) {
	for sc.Scan() {
		var msg shimMsg
		if json.Unmarshal(sc.Bytes(), &msg) != nil {
			continue
		}
		switch msg.Type {
		case "info":
			if msg.Info != nil {
				t.mu.Lock()
				t.info = *msg.Info
				t.mu.Unlock()
			}
		case "out":
			t.mu.Lock()
			off := t.buf.total
			t.buf.append(msg.Data)
			for s := range t.subs {
				s.add(off, msg.Data)
			}
			t.mu.Unlock()
		case "exit":
			exited = true
			t.finish(msg.Code)
			// The exit file goes too: a shim past its linger no longer
			// takes the ack, and the next daemon would show the exit again.
			_ = os.Remove(exitPath(t.sock))
			// Not on this goroutine: a send waits for a reattach, which
			// only this goroutine does.
			go t.send(clientMsg{Op: "ack"})
		}
	}
	return exited
}

func (t *Term) finish(code int) {
	t.mu.Lock()
	select {
	case <-t.done:
		t.mu.Unlock()
		return
	default:
	}
	t.info.Running = false
	if t.info.ExitCode == nil {
		t.info.ExitCode = &code
	}
	if t.info.EndedAt == 0 {
		t.info.EndedAt = time.Now().UnixMilli()
	}
	for s := range t.subs {
		s.flush()
		s.Exit <- *t.info.ExitCode
	}
	t.mu.Unlock()
	close(t.done)
	if t.m.OnExit != nil {
		t.m.OnExit(t.Info())
	}
}

// defaultSendTimeout bounds a write to a shim.
const defaultSendTimeout = 5 * time.Second

// send writes one message to the shim. A write that fails or times out
// may have left half a line on the connection, and the shim would skip
// the next message glued to it (a lost kill or ack): the connection is
// closed instead, and read reattaches. A send that finds a reattach under
// way waits for it.
func (t *Term) send(m clientMsg) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	timeout := defaultSendTimeout
	if t.m.sendTimeout > 0 {
		timeout = t.m.sendTimeout
	}
	t.sendMu.Lock()
	defer t.sendMu.Unlock()
	t.mu.Lock()
	conn, lost := t.conn, t.lost
	t.mu.Unlock()
	if conn == nil { // one recovered from its exit file: no shim to talk to
		return errors.New("terminal: no shim")
	}
	if lost != nil {
		select {
		case <-lost:
		case <-time.After(timeout):
			return errors.New("terminal: reattaching to its shim")
		}
		t.mu.Lock()
		conn = t.conn
		t.mu.Unlock()
	}
	_ = conn.SetWriteDeadline(time.Now().Add(timeout))
	if _, err := conn.Write(b); err != nil {
		t.mu.Lock()
		if t.conn == conn && t.lost == nil && !t.ended {
			t.lost = make(chan struct{})
		}
		t.mu.Unlock()
		conn.Close()
		return err
	}
	return nil
}

// Recover reattaches to the terminal shims left in Dir (the daemon
// restarted); a socket nobody serves any more is removed with its spec.
// A shim that went before any client acknowledged its process's exit
// left that exit in a file: it comes back as an ended terminal without
// output, and the file goes with it. Without one (a shim older than the
// file, or one that was killed) the terminal is gone.
func (m *Manager) Recover() []Info {
	socks, _ := filepath.Glob(filepath.Join(m.Dir, "*.sock"))
	var out []Info
	served := map[string]bool{} // exit files their lingering shims still own
	for _, s := range socks {
		conn, err := net.Dial("unix", s)
		if err != nil {
			_ = os.Remove(s)
			_ = os.Remove(strings.TrimSuffix(s, ".sock") + ".json")
			continue
		}
		served[exitPath(s)] = true
		t, err := m.attach(conn, s)
		if err != nil {
			continue
		}
		out = append(out, t.Info())
	}
	exits, _ := filepath.Glob(filepath.Join(m.Dir, "*.exit"))
	for _, e := range exits {
		if served[e] {
			continue
		}
		t, err := m.ended(e)
		_ = os.Remove(e)
		_ = os.Remove(strings.TrimSuffix(e, ".exit") + ".json")
		if err != nil {
			continue
		}
		out = append(out, t.Info())
	}
	return out
}

// Get returns a terminal by id.
func (m *Manager) Get(id string) (*Term, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.terms[id]
	if !ok {
		return nil, fmt.Errorf("no terminal %s", id)
	}
	return t, nil
}

// List returns the terminals of a workspace ("" for all).
func (m *Manager) List(workspaceID string) []Info {
	m.mu.Lock()
	ts := make([]*Term, 0, len(m.terms))
	for _, t := range m.terms {
		ts = append(ts, t)
	}
	m.mu.Unlock()
	var out []Info
	for _, t := range ts {
		if i := t.Info(); workspaceID == "" || i.WorkspaceID == workspaceID {
			out = append(out, i)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// KillWorkspace kills all terminals of a workspace and forgets them.
func (m *Manager) KillWorkspace(workspaceID string) {
	m.mu.Lock()
	var ts []*Term
	for id, t := range m.terms {
		if t.Info().WorkspaceID == workspaceID {
			ts = append(ts, t)
			delete(m.terms, id)
		}
	}
	m.mu.Unlock()
	for _, t := range ts {
		t.Kill()
		select {
		case <-t.done:
		case <-time.After(stopWait):
		}
	}
}

// Close kills all terminals (tests; the daemon detaches instead).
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

// Detach leaves every terminal running in its shim and closes the
// connections: the daemon is going, a new one reattaches.
func (m *Manager) Detach() {
	m.mu.Lock()
	m.detached = true
	ts := make([]*Term, 0, len(m.terms))
	for _, t := range m.terms {
		ts = append(ts, t)
	}
	m.mu.Unlock()
	for _, t := range ts {
		t.mu.Lock()
		conn := t.conn
		t.mu.Unlock()
		if conn != nil {
			conn.Close()
		}
	}
}

func (t *Term) Info() Info {
	t.mu.Lock()
	i := t.info
	t.mu.Unlock()
	if t.m != nil {
		if v, ok := t.m.titles.Load(i.ID); ok {
			i.Title = v.(string)
		}
	}
	return i
}

func (t *Term) Running() bool { return t.Info().Running }

// Done is closed when the process has exited.
func (t *Term) Done() <-chan struct{} { return t.done }

// Write sends input to the terminal.
func (t *Term) Write(p []byte) error {
	if !t.Running() {
		return errors.New("terminal has exited")
	}
	return t.send(clientMsg{Op: "write", Data: p})
}

// Resize changes the window size.
func (t *Term) Resize(rows, cols uint16) error {
	if !t.Running() {
		return nil
	}
	return t.send(clientMsg{Op: "resize", Rows: rows, Cols: cols})
}

// Kill ends the terminal's process group: SIGHUP and SIGTERM, SIGKILL after
// 3s (done by the shim). An error says the kill did not reach the shim.
func (t *Term) Kill() error {
	if !t.Running() {
		return nil
	}
	err := t.send(clientMsg{Op: "kill"})
	if err != nil && t.Running() {
		// The failed write closed the connection; this send waits for the
		// reattach and goes out on the new one.
		err = t.send(clientMsg{Op: "kill"})
	}
	return err
}

// Subscribe returns the buffered output so far and a subscription for new
// output. If the terminal already exited, Exit receives the code at once.
func (t *Term) Subscribe() ([]byte, *Sub) {
	snap, _, _, s := t.SubscribeFrom(0)
	return snap, s
}

// SubscribeFrom is Subscribe with the replay from offset on (see
// outputFrom); next is where the first chunk on C starts.
func (t *Term) SubscribeFrom(offset int64) (snap []byte, start, next int64, s *Sub) {
	t.mu.Lock()
	defer t.mu.Unlock()
	s = &Sub{C: make(chan Chunk, 256), Exit: make(chan int, 1), t: t}
	snap, start = t.buf.from(offset)
	if !t.info.Running && t.info.ExitCode != nil {
		s.Exit <- *t.info.ExitCode
	} else {
		t.subs[s] = struct{}{}
	}
	return snap, start, t.buf.total, s
}

// add gathers output for the subscriber; the chunk goes after BatchWindow
// or once maxBatch bytes are waiting. Caller holds t.mu.
func (s *Sub) add(off int64, data []byte) {
	if len(s.pending) == 0 {
		s.pendingAt = off
		s.timer = time.AfterFunc(BatchWindow, func() {
			s.t.mu.Lock()
			defer s.t.mu.Unlock()
			if _, ok := s.t.subs[s]; ok {
				s.flush()
			}
		})
	}
	s.pending = append(s.pending, data...)
	if len(s.pending) >= maxBatch {
		s.flush()
	}
}

// flush sends what was gathered; a subscriber that cannot keep up loses
// it rather than block the terminal (the next chunk's offset shows the
// gap). Caller holds t.mu.
func (s *Sub) flush() {
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if len(s.pending) == 0 {
		return
	}
	select {
	case s.C <- Chunk{Offset: s.pendingAt, Data: s.pending}:
	default:
	}
	s.pending = nil
}

// Close ends the subscription.
func (s *Sub) Close() {
	s.t.mu.Lock()
	delete(s.t.subs, s)
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.t.mu.Unlock()
}

// Output returns the buffered output.
func (t *Term) Output() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.buf.snapshot()
}

// outputFrom returns the buffered output from offset on and where it
// starts (see replayBuf.from).
func (t *Term) outputFrom(offset int64) ([]byte, int64) {
	return t.buf.from(offset)
}

// Offset is where the next output will start (bytes written so far).
func (t *Term) Offset() int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.buf.total
}

// Wait blocks until the process exits or the timeout passes.
func (t *Term) Wait(timeout time.Duration) (int, error) {
	return t.WaitContext(context.Background(), timeout)
}

// WaitContext is Wait that also ends when ctx does.
func (t *Term) WaitContext(ctx context.Context, timeout time.Duration) (int, error) {
	select {
	case <-t.done:
		return *t.Info().ExitCode, nil
	case <-time.After(timeout):
		return -1, fmt.Errorf("terminal %s still running after %s", t.Info().ID, timeout)
	case <-ctx.Done():
		return -1, ctx.Err()
	}
}
