// Package api is the daemon's JSON-RPC 2.0 API, served as newline-delimited
// JSON over the Unix socket run/sulky.sock. Live updates are "event"
// notifications after "subscribe". The method table does not depend on the
// transport, so another one can be added without changing the methods.
package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"reflect"
	"runtime/debug"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
)

// Version of the API contract. Clients read it with api.version when they
// connect: the app ships its own daemon, but may meet another one (a
// development build, a socket forwarded over SSH, a remote host's daemon).
// Additions keep it – a new method (clients look in api.version's methods),
// a new optional field. Removing or renaming a method or field, or changing
// what one means, bumps it.
//
// A bump need not lock out every other version, because both sides state
// a range (Compatible): the daemon reports Version as `api` and
// MinClientVersion as `api_min`, the oldest client API whose meanings it
// still honours; a client keeps MinDaemonVersion, the oldest daemon API it
// can work with (what it needs from a newer API it asks for by method).
const Version = 1

// MinClientVersion is the daemon's `api_min`: the oldest client API whose
// meanings this daemon still honours. Raise it to Version when a bump breaks
// what older clients rely on; leave it when older clients keep working.
const MinClientVersion = 1

// MinDaemonVersion is the oldest daemon API this sulky's CLI and TUI (and,
// generated, the app) work with. Raise it when the client relies on a
// meaning an older daemon does not have.
const MinDaemonVersion = 1

// Compatible tells whether a client of Version may talk to a daemon that
// reports daemonAPI and daemonMin: the daemon is not older than the client
// supports (daemonAPI >= MinDaemonVersion) and still honours the client's
// meanings (daemonMin <= Version). A daemon from before `api_min` sends 0,
// which counts as its own `api`, so nothing loosens against it.
func Compatible(daemonAPI, daemonMin int) bool {
	return compatible(daemonAPI, daemonMin, Version, MinDaemonVersion)
}

func compatible(daemonAPI, daemonMin, client, clientMinDaemon int) bool {
	if daemonMin == 0 {
		daemonMin = daemonAPI
	}
	return daemonAPI >= clientMinDaemon && daemonMin <= client
}

// CheckVersion turns an api.version answer the client cannot work with into
// an error that says which side to update.
func CheckVersion(v VersionResult) error {
	if Compatible(v.API, v.APIMin) {
		return nil
	}
	if v.API < MinDaemonVersion {
		return fmt.Errorf("the daemon speaks API %d, this sulky needs %d or newer: update the daemon (sulky install, or quit and reopen the app)", v.API, MinDaemonVersion)
	}
	least := v.APIMin
	if least == 0 {
		least = v.API
	}
	return fmt.Errorf("the daemon speaks API %d and takes clients from API %d on, this sulky speaks %d: update this sulky", v.API, least, Version)
}

// Handler implements one method.
type Handler func(ctx context.Context, c *Conn, params json.RawMessage) (any, error)

// Error lets handlers choose a JSON-RPC error code.
type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	// Msg says Message in a form clients translate. It goes out in the
	// error's data as "error_message", beside a partial result's fields.
	Msg *msg.Message `json:"-"`
}

func (e *Error) Error() string { return e.Message }

// Error codes beyond JSON-RPC's.
const (
	CodeApp = -32000 // generic application error
	// CodeNotFound: the project, workspace, session, approval, terminal,
	// repo or other thing the call named does not exist.
	CodeNotFound = -32004
	// CodeConfirm: the change needs the person's say (it would stop
	// approval requests in a project with approvals = "ask", remove a
	// project with work in it, rewind files, purge an archive); the same
	// call with confirm goes ahead. A refusal confirm cannot lift is never
	// CodeConfirm.
	CodeConfirm = -32010
)

// The standard JSON-RPC codes the daemon answers with, named here so a
// client finds every code it can get in one package.
const (
	CodeParseError     = acp.CodeParseError     // a request line that is no JSON
	CodeInvalidRequest = acp.CodeInvalidRequest // a request over MaxRequest
	CodeMethodNotFound = acp.CodeMethodNotFound // a method the daemon does not know: it is older than the client
	CodeInvalidParams  = acp.CodeInvalidParams  // params that do not decode or a call the daemon refuses as wrong
	CodeInternalError  = acp.CodeInternalError  // a result that does not encode, or a handler that panicked
)

type Server struct {
	Log     *slog.Logger
	Bus     *bus.Bus
	methods map[string]Handler
	// writeTimeout bounds one write to a client. A client that reads
	// nothing for that long is disconnected: it reconnects and takes a
	// fresh snapshot, instead of staying connected without events.
	writeTimeout time.Duration

	mu    sync.Mutex
	conns map[*Conn]struct{}
	wg    sync.WaitGroup
}

func NewServer(b *bus.Bus, log *slog.Logger) *Server {
	s := &Server{Bus: b, Log: log, methods: map[string]Handler{}, conns: map[*Conn]struct{}{}, writeTimeout: 10 * time.Second}
	s.Handle("subscribe", s.subscribe)
	s.Handle("unsubscribe", s.unsubscribe)
	s.Handle(MCancel, s.cancel)
	return s
}

// Handle registers a method.
func (s *Server) Handle(method string, h Handler) { s.methods[method] = h }

// Methods returns the registered method names, sorted.
func (s *Server) Methods() []string {
	out := make([]string, 0, len(s.methods))
	for m := range s.methods {
		out = append(out, m)
	}
	slices.Sort(out)
	return out
}

// Serve accepts connections until ln is closed. An accept error that
// passes (out of file descriptors, a connection aborted before it was
// accepted) is retried after a short wait instead of ending the daemon.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	var delay time.Duration
	for {
		nc, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			if !temporaryAccept(err) {
				return err
			}
			delay = min(max(2*delay, 5*time.Millisecond), time.Second)
			if s.Log != nil {
				s.Log.Warn("api accept", "err", err, "retry_in", delay)
			}
			select {
			case <-time.After(delay):
			case <-ctx.Done():
				return nil
			}
			continue
		}
		delay = 0
		if err := samePeer(nc); err != nil {
			if s.Log != nil {
				s.Log.Warn("connection refused", "err", err)
			}
			nc.Close()
			continue
		}
		c := newConn(s, nc)
		s.mu.Lock()
		s.conns[c] = struct{}{}
		s.mu.Unlock()
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			c.serve(ctx)
			s.mu.Lock()
			delete(s.conns, c)
			s.mu.Unlock()
		}()
	}
}

// temporaryAccept tells an accept error that goes away by itself from one
// that means the listener is broken.
func temporaryAccept(err error) bool {
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	for _, e := range []syscall.Errno{syscall.EMFILE, syscall.ENFILE, syscall.ECONNABORTED, syscall.ENOBUFS, syscall.ENOMEM, syscall.EINTR} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

// Close disconnects all clients and waits for handlers.
func (s *Server) Close() {
	s.mu.Lock()
	for c := range s.conns {
		c.nc.Close()
	}
	s.mu.Unlock()
	s.wg.Wait()
}

// Conn is one client connection.
type Conn struct {
	srv *Server
	nc  net.Conn
	wmu sync.Mutex

	smu     sync.Mutex
	sub     *bus.Sub
	onClose []func()
	// closed is set once the connection's cleanup has run. A handler still
	// running then must not leave anything behind that nobody removes.
	closed bool

	// inflight holds the cancel function of each request still being
	// handled, by its id (acp.IDKey), for the cancel notification.
	imu      sync.Mutex
	inflight map[string]context.CancelFunc
}

func newConn(s *Server, nc net.Conn) *Conn {
	return &Conn{srv: s, nc: nc}
}

// OnClose registers fn to run when the client disconnects (e.g. to end a
// terminal stream). On a connection that is already gone (a handler that
// was still running when the client left) fn runs at once.
func (c *Conn) OnClose(fn func()) {
	c.smu.Lock()
	if c.closed {
		c.smu.Unlock()
		fn()
		return
	}
	c.onClose = append(c.onClose, fn)
	c.smu.Unlock()
}

func (c *Conn) runOnClose() {
	c.smu.Lock()
	c.closed = true
	fns := c.onClose
	c.onClose = nil
	c.smu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

// write sends v as one line. It encodes before writing, so that only a
// failed write, never an unencodable value, closes the connection.
func (c *Conn) write(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return c.send(b, newline)
}

// send writes one line made of parts. A write that fails or times out
// closes the connection: it may have left half a line, and a client that
// stayed connected would get no more events and no resync. The read loop
// then ends, the cleanup runs and the client reconnects with a fresh
// snapshot.
func (c *Conn) send(parts ...[]byte) error {
	bufs := net.Buffers(parts)
	c.wmu.Lock()
	defer c.wmu.Unlock()
	_ = c.nc.SetWriteDeadline(time.Now().Add(c.srv.writeTimeout))
	if _, err := bufs.WriteTo(c.nc); err != nil {
		c.nc.Close()
		return err
	}
	return nil
}

// Notify sends a notification to this client.
func (c *Conn) Notify(method string, params any) error {
	p, err := json.Marshal(params)
	if err != nil {
		return err
	}
	return c.notifyJSON(method, p)
}

// notifyJSON sends a notification whose params are already encoded, as
// json.Marshal writes them (compact, HTML escaped). The line is byte for
// byte what write(acp.Message{JSONRPC: "2.0", Method: method, Params:
// params}) sends, without the encoder checking and copying params once
// more; params is only read, so one encoding can go to every client.
func (c *Conn) notifyJSON(method string, params []byte) error {
	if method == "" || len(params) == 0 { // omitted fields: leave them to the encoder
		return c.write(acp.Message{JSONRPC: "2.0", Method: method, Params: params})
	}
	head := eventHead
	if method != NEvent {
		m, err := json.Marshal(method)
		if err != nil {
			return err
		}
		head = slices.Concat([]byte(`{"jsonrpc":"2.0","method":`), m, []byte(`,"params":`))
	}
	return c.send(head, params, notifyTail)
}

// eventHead opens an "event" notification up to its params; notifyTail
// closes every notification. Both are only read.
var (
	eventHead  = []byte(`{"jsonrpc":"2.0","method":"event","params":`)
	notifyTail = []byte("}\n")
	newline    = []byte("\n")
)

// MaxRequest caps one request line: room for a prompt with 20 MB of
// pasted attachments, base64 in JSON. A longer line ends the connection.
const MaxRequest = 32 << 20

// MaxResponse is the longest line a client reads (a reply or a
// notification); one longer ends its connection.
const MaxResponse = 64 << 20

func (c *Conn) serve(ctx context.Context) {
	// Handlers get a context that ends with the connection (the client
	// went away) or with the server (the daemon is stopping), so long
	// operations such as a teardown or a push stop instead of running on
	// for nobody, and Close does not wait on them.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer c.nc.Close()
	defer c.stopSub()
	defer c.runOnClose()
	sc := bufio.NewScanner(c.nc)
	sc.Buffer(make([]byte, 0, 1<<16), MaxRequest)
	for sc.Scan() {
		line := append([]byte(nil), sc.Bytes()...)
		var m acp.Message
		if err := json.Unmarshal(line, &m); err != nil {
			_ = c.write(acp.Message{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &acp.Error{Code: acp.CodeParseError, Message: err.Error()}})
			continue
		}
		if m.Method == "" {
			continue
		}
		// The request is registered here, before its handler's goroutine
		// starts, so a cancel read from the next line always finds it.
		hctx, done := c.begin(ctx, &m)
		// Handlers run concurrently so a slow session.start doesn't block
		// other calls on the same connection.
		c.srv.wg.Add(1)
		go func() {
			defer c.srv.wg.Done()
			defer done()
			c.handle(hctx, &m)
		}()
	}
	if errors.Is(sc.Err(), bufio.ErrTooLong) {
		// Say why before the connection goes, instead of a bare EOF.
		_ = c.write(acp.Message{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &acp.Error{Code: acp.CodeInvalidRequest, Message: fmt.Sprintf("request over %d MB", MaxRequest>>20)}})
	}
}

// begin gives a request a context of its own, so that cancel can end it
// without touching the connection's other requests; done releases it.
// Notifications (no id) run on the connection's context.
func (c *Conn) begin(ctx context.Context, m *acp.Message) (context.Context, func()) {
	if m.Kind() != acp.KindRequest {
		return ctx, func() {}
	}
	rctx, cancel := context.WithCancel(ctx)
	key := m.IDKey()
	c.imu.Lock()
	if c.inflight == nil {
		c.inflight = map[string]context.CancelFunc{}
	}
	c.inflight[key] = cancel
	c.imu.Unlock()
	return rctx, func() {
		c.imu.Lock()
		delete(c.inflight, key)
		c.imu.Unlock()
		cancel()
	}
}

// cancel is the "cancel" notification: it ends the context of this
// connection's in-flight request with that id. A request that finished, or
// never existed, is not an error: the client may have lost the race.
func (s *Server) cancel(ctx context.Context, c *Conn, params json.RawMessage) (any, error) {
	var p CancelParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	c.imu.Lock()
	cancel := c.inflight["n:"+strconv.FormatInt(p.ID, 10)]
	c.imu.Unlock()
	if cancel != nil {
		cancel()
	}
	return struct{}{}, nil
}

func (c *Conn) handle(ctx context.Context, m *acp.Message) {
	start := time.Now()
	h, ok := c.srv.methods[m.Method]
	var result any
	var err error
	if !ok {
		err = &Error{Code: acp.CodeMethodNotFound, Message: "unknown method " + m.Method}
	} else {
		result, err = c.call(ctx, h, m)
	}
	if m.Kind() != acp.KindRequest {
		return // notification: no response
	}
	resp := acp.Message{JSONRPC: "2.0", ID: m.ID}
	if err != nil {
		code := CodeApp
		var ae *Error
		if errors.As(err, &ae) {
			code = ae.Code
		} else if errors.Is(err, store.ErrNotFound) {
			// A row a handler looked up without mapping the miss itself.
			code = CodeNotFound
		}
		resp.Error = &acp.Error{Code: code, Message: err.Error()}
		// What a handler got done before it failed (e.g. the repos already
		// committed or pushed) goes along as error data.
		partial := partialData(result)
		if ae != nil && ae.Msg != nil {
			partial = withErrorMessage(partial, ae.Msg)
		}
		if partial != nil {
			resp.Error.Data = partial
		}
	} else {
		b, merr := json.Marshal(result)
		if merr != nil {
			resp.Error = &acp.Error{Code: acp.CodeInternalError, Message: merr.Error()}
		} else {
			resp.Result = b
		}
	}
	if werr := c.write(resp); werr != nil && c.srv.Log != nil {
		c.srv.Log.Debug("api write", "err", werr)
	}
	// Per-call timing at debug level, so a slow UI can be traced to the
	// daemon or ruled out without a profiler.
	if c.srv.Log != nil {
		c.srv.Log.Debug("api call", "method", m.Method, "ms", float64(time.Since(start).Microseconds())/1000,
			"bytes", len(resp.Result), "err", resp.Error != nil)
	}
}

// call runs a handler. A panic in it fails this request alone: it is
// logged with its stack and answered as an internal error, and the daemon
// and the connection go on.
func (c *Conn) call(ctx context.Context, h Handler, m *acp.Message) (result any, err error) {
	defer func() {
		if r := recover(); r != nil {
			if c.srv.Log != nil {
				c.srv.Log.Error("api handler panic", "method", m.Method, "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
			}
			result, err = nil, &Error{Code: acp.CodeInternalError, Message: "internal error in " + m.Method}
		}
	}()
	return h(ctx, c, m.Params)
}

// ---- subscriptions ----

func (s *Server) subscribe(ctx context.Context, c *Conn, params json.RawMessage) (any, error) {
	var p SubscribeParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	if len(p.Topics) == 0 {
		p.Topics = []string{"all"}
	}
	c.smu.Lock()
	defer c.smu.Unlock()
	if c.closed {
		// The client left while this request was on its way: a new
		// subscription would stay in the bus with nobody to remove it.
		return nil, &Error{Code: CodeApp, Message: "connection closed"}
	}
	if c.sub == nil {
		c.sub = s.Bus.Subscribe(p.Topics...)
		go c.pump(c.sub)
	} else {
		c.sub.Add(p.Topics...)
	}
	return SubscribeResult{Rev: s.Bus.Rev()}, nil
}

func (s *Server) unsubscribe(ctx context.Context, c *Conn, params json.RawMessage) (any, error) {
	var p SubscribeParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	c.smu.Lock()
	defer c.smu.Unlock()
	if c.sub != nil {
		if len(p.Topics) == 0 {
			s.Bus.Unsubscribe(c.sub)
			close(c.sub.C)
			c.sub = nil
		} else {
			c.sub.Remove(p.Topics...)
		}
	}
	return struct{}{}, nil
}

func (c *Conn) pump(sub *bus.Sub) {
	for e := range sub.C {
		p, err := e.JSON() // encoded once for every connection that gets e
		if err == nil {
			err = c.notifyJSON(NEvent, p)
		}
		if err != nil {
			return
		}
	}
}

func (c *Conn) stopSub() {
	c.smu.Lock()
	defer c.smu.Unlock()
	c.closed = true
	if c.sub != nil {
		c.srv.Bus.Unsubscribe(c.sub)
		close(c.sub.C)
		c.sub = nil
	}
}

func decode(params json.RawMessage, v any) error {
	if len(params) == 0 || string(params) == "null" {
		return nil
	}
	if err := json.Unmarshal(params, v); err != nil {
		return &Error{Code: acp.CodeInvalidParams, Message: "invalid params: " + err.Error()}
	}
	return nil
}

// Decode is exported for handlers in other packages.
func Decode(params json.RawMessage, v any) error { return decode(params, v) }

// partialData marshals a handler's result returned together with an error;
// nil if there is none. A zero value (a handler's `T{}, err`) is none
// either: data goes out only when something was done, so a client that
// decodes it as a partial result never reads an empty one as such.
func partialData(result any) json.RawMessage {
	if result == nil {
		return nil
	}
	if v := reflect.ValueOf(result); v.IsZero() || (v.Kind() == reflect.Pointer || v.Kind() == reflect.Map || v.Kind() == reflect.Slice) && v.IsNil() {
		return nil
	}
	b, err := json.Marshal(result)
	if err != nil || string(b) == "null" || string(b) == "{}" {
		return nil
	}
	return b
}

// withErrorMessage adds m to a partial result's object as "error_message"
// (an object of its own without one). A partial result that is no object
// keeps its shape and the message stays out.
func withErrorMessage(partial json.RawMessage, m *msg.Message) json.RawMessage {
	obj := map[string]json.RawMessage{}
	if partial != nil && json.Unmarshal(partial, &obj) != nil {
		return partial
	}
	b, err := json.Marshal(m)
	if err != nil {
		return partial
	}
	obj["error_message"] = b
	out, err := json.Marshal(obj)
	if err != nil {
		return partial
	}
	return out
}

// samePeer refuses a connection from another user. The socket's directory
// (0700) already keeps others out; this holds even if its mode is changed
// or the socket is forwarded somewhere it is reachable for more. A
// connection that is no unix socket (tests with a pipe) is let through.
func samePeer(nc net.Conn) error {
	uc, ok := nc.(*net.UnixConn)
	if !ok {
		return nil
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return err
	}
	var uid uint32
	var credErr error
	if err := raw.Control(func(fd uintptr) { uid, credErr = peerUID(fd) }); err != nil {
		return err
	}
	if credErr != nil {
		return fmt.Errorf("peer credentials: %w", credErr)
	}
	if want := uint32(os.Getuid()); uid != want {
		return fmt.Errorf("peer is user %d, not %d", uid, want)
	}
	return nil
}
