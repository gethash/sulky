package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/testenv"
)

// A client that stops reading is disconnected once a write has waited for
// the write deadline: it must not stay connected with its events stopped.
func TestSlowClientIsDisconnected(t *testing.T) {
	b := bus.New()
	ready, gone := make(chan struct{}), make(chan struct{})
	s := NewServer(b, nil)
	s.writeTimeout = 100 * time.Millisecond
	s.Handle("hook", func(ctx context.Context, c *Conn, p json.RawMessage) (any, error) {
		if _, err := c.srv.subscribe(ctx, c, nil); err != nil {
			return nil, err
		}
		c.OnClose(func() { close(gone) })
		close(ready)
		return struct{}{}, nil
	})
	sock := serveServer(t, s)

	nc, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	fmt.Fprintln(nc, `{"jsonrpc":"2.0","id":1,"method":"hook"}`)
	<-ready
	// Far more than any socket buffer holds; the client reads none of it.
	big := strings.Repeat("x", 16<<10)
	for range 1000 {
		b.Publish(bus.Event{Type: "test.event", Data: big})
	}
	select {
	case <-gone:
	case <-time.After(10 * time.Second):
		t.Fatal("a client that reads nothing is still connected")
	}
	// The client sees the end of the stream once it reads again.
	nc.SetReadDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.Copy(io.Discard, nc); err != nil {
		t.Fatalf("client: %v, want EOF", err)
	}
}

// A handler still running when its client leaves registers cleanup after
// the connection's cleanup ran: it runs at once instead of never.
func TestOnCloseAfterClose(t *testing.T) {
	started, first, second, release := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
	sock := serve(t, bus.New(), map[string]Handler{
		"late": func(ctx context.Context, c *Conn, p json.RawMessage) (any, error) {
			c.OnClose(func() { close(first) })
			close(started)
			<-release
			c.OnClose(func() { close(second) })
			return struct{}{}, nil
		},
	})
	c, err := Dial(sock)
	if err != nil {
		t.Fatal(err)
	}
	go c.Call(context.Background(), "late", nil, nil)
	<-started
	c.Close()
	select {
	case <-first:
	case <-time.After(5 * time.Second):
		t.Fatal("OnClose did not run when the client left")
	}
	close(release)
	select {
	case <-second:
	case <-time.After(5 * time.Second):
		t.Fatal("OnClose after the connection closed never ran")
	}
}

// A subscribe handled after its client left is refused and leaves no
// subscription behind in the bus.
func TestSubscribeAfterClose(t *testing.T) {
	type outcome struct {
		err error
		sub *bus.Sub
	}
	started, first, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	res := make(chan outcome, 1)
	sock := serve(t, bus.New(), map[string]Handler{
		"late": func(ctx context.Context, c *Conn, p json.RawMessage) (any, error) {
			c.OnClose(func() { close(first) })
			close(started)
			<-release
			_, err := c.srv.subscribe(ctx, c, nil)
			c.smu.Lock()
			res <- outcome{err, c.sub}
			c.smu.Unlock()
			return struct{}{}, nil
		},
	})
	c, err := Dial(sock)
	if err != nil {
		t.Fatal(err)
	}
	go c.Call(context.Background(), "late", nil, nil)
	<-started
	c.Close()
	select {
	case <-first:
	case <-time.After(5 * time.Second):
		t.Fatal("the connection's cleanup did not run")
	}
	close(release)
	o := <-res
	if o.err == nil || o.sub != nil {
		t.Fatalf("subscribe after close: err %v, sub %v", o.err, o.sub)
	}
}

// lockedBuffer is a log sink the server's goroutines and the test share.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// A handler that panics fails its own request with an internal error and
// a logged stack; the daemon and the connection go on.
func TestHandlerPanicIsAnError(t *testing.T) {
	var logs lockedBuffer
	s := NewServer(bus.New(), slog.New(slog.NewTextHandler(&logs, nil)))
	s.Handle("boom", func(ctx context.Context, c *Conn, p json.RawMessage) (any, error) {
		var m map[string]int
		m["x"] = 1 // a nil map: panics
		return nil, nil
	})
	s.Handle("ping", func(ctx context.Context, c *Conn, p json.RawMessage) (any, error) { return "pong", nil })
	sock := serveServer(t, s)

	c, err := Dial(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var ae *Error
	if err := c.Call(context.Background(), "boom", nil, nil); !errors.As(err, &ae) || ae.Code != acp.CodeInternalError {
		t.Fatalf("boom: %v, want code %d", err, acp.CodeInternalError)
	}
	var pong string
	if err := c.Call(context.Background(), "ping", nil, &pong); err != nil || pong != "pong" {
		t.Fatalf("the next call on the same connection: %q %v", pong, err)
	}
	if l := logs.String(); !strings.Contains(l, "api handler panic") || !strings.Contains(l, "method=boom") || !strings.Contains(l, "stack=") {
		t.Fatalf("the panic is not logged with its stack:\n%s", l)
	}
}

// flakyListener fails its first Accept the way an exhausted file
// descriptor table does.
type flakyListener struct {
	net.Listener
	once sync.Once
}

func (l *flakyListener) Accept() (net.Conn, error) {
	var fail bool
	l.once.Do(func() { fail = true })
	if fail {
		return nil, &net.OpError{Op: "accept", Net: "unix", Err: os.NewSyscallError("accept", syscall.EMFILE)}
	}
	return l.Listener.Accept()
}

// An accept error that passes does not end serving.
func TestServeRetriesTemporaryAcceptError(t *testing.T) {
	s := NewServer(bus.New(), nil)
	s.Handle("ping", func(ctx context.Context, c *Conn, p json.RawMessage) (any, error) { return "pong", nil })
	sock := filepath.Join(testenv.Home(t), "api.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- s.Serve(ctx, &flakyListener{Listener: ln}) }()
	t.Cleanup(func() { cancel(); ln.Close(); s.Close() })

	c, err := Dial(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	cctx, ccancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer ccancel()
	var pong string
	if err := c.Call(cctx, "ping", nil, &pong); err != nil || pong != "pong" {
		select {
		case serr := <-served:
			t.Fatalf("Serve returned %v", serr)
		default:
		}
		t.Fatalf("ping after a failed accept: %q %v", pong, err)
	}
	ln.Close()
	if err := <-served; err != nil {
		t.Fatalf("Serve after the listener closed: %v", err)
	}
}
