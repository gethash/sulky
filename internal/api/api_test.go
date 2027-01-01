package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/testenv"
)

// serve starts a server with the given handlers on a socket in a short
// temporary directory and returns its path.
func serve(t *testing.T, b *bus.Bus, handlers map[string]Handler) string {
	t.Helper()
	s := NewServer(b, nil)
	for m, h := range handlers {
		s.Handle(m, h)
	}
	return serveServer(t, s)
}

// serveServer serves an already set up server, as serve does.
func serveServer(t *testing.T, s *Server) string {
	t.Helper()
	sock := filepath.Join(testenv.Home(t), "api.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go s.Serve(ctx, ln)
	t.Cleanup(func() { cancel(); ln.Close(); s.Close() })
	return sock
}

type echoParams struct {
	Text string `json:"text"`
}

func TestCallsAndErrors(t *testing.T) {
	type part struct {
		Done []string `json:"done"`
	}
	sock := serve(t, bus.New(), map[string]Handler{
		"echo": func(ctx context.Context, c *Conn, p json.RawMessage) (any, error) {
			var q echoParams
			if err := Decode(p, &q); err != nil {
				return nil, err
			}
			return q, nil
		},
		"missing": func(ctx context.Context, c *Conn, p json.RawMessage) (any, error) {
			return nil, &Error{Code: CodeNotFound, Message: "no such thing"}
		},
		"partial": func(ctx context.Context, c *Conn, p json.RawMessage) (any, error) {
			return part{Done: []string{"a"}}, errors.New("b failed")
		},
	})
	c, err := Dial(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := context.Background()

	var out echoParams
	if err := c.Call(ctx, "echo", echoParams{Text: "hi"}, &out); err != nil || out.Text != "hi" {
		t.Fatalf("echo: %+v %v", out, err)
	}
	var ae *Error
	if err := c.Call(ctx, "missing", nil, nil); !errors.As(err, &ae) || ae.Code != CodeNotFound {
		t.Fatalf("app error code: %v", err)
	}
	if err := c.Call(ctx, "nope", nil, nil); !errors.As(err, &ae) || !strings.Contains(ae.Message, "unknown method") {
		t.Fatalf("unknown method: %v", err)
	}
	if err := c.Call(ctx, "echo", "not an object", nil); err == nil {
		t.Fatal("bad params must fail")
	}
	var p part
	if err := c.Call(ctx, "partial", nil, &p); err == nil || len(p.Done) != 1 {
		t.Fatalf("partial result: %+v %v", p, err)
	}
}

// Raw protocol: a parse error gets a response with id null, a
// notification (no id) gets none.
func TestProtocolEdges(t *testing.T) {
	called := make(chan struct{}, 1)
	sock := serve(t, bus.New(), map[string]Handler{
		"ping": func(ctx context.Context, c *Conn, p json.RawMessage) (any, error) {
			called <- struct{}{}
			return "pong", nil
		},
	})
	nc, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	sc := bufio.NewScanner(nc)
	fmt.Fprintln(nc, `{not json`)
	nc.SetReadDeadline(time.Now().Add(2 * time.Second))
	if !sc.Scan() || !strings.Contains(sc.Text(), `"id":null`) || !strings.Contains(sc.Text(), "-32700") {
		t.Fatalf("parse error response: %q", sc.Text())
	}
	fmt.Fprintln(nc, `{"jsonrpc":"2.0","method":"ping"}`)
	<-called
	fmt.Fprintln(nc, `{"jsonrpc":"2.0","id":5,"method":"ping"}`)
	if !sc.Scan() || !strings.Contains(sc.Text(), `"id":5`) {
		t.Fatalf("a notification must not be answered; next line: %q", sc.Text())
	}
}

// A handler's context ends when its client goes away; OnClose runs.
func TestContextEndsWithConnection(t *testing.T) {
	started, ended, closed := make(chan struct{}), make(chan error, 1), make(chan struct{})
	sock := serve(t, bus.New(), map[string]Handler{
		"wait": func(ctx context.Context, c *Conn, p json.RawMessage) (any, error) {
			c.OnClose(func() { close(closed) })
			close(started)
			<-ctx.Done()
			ended <- ctx.Err()
			return nil, ctx.Err()
		},
	})
	c, _ := Dial(sock)
	go c.Call(context.Background(), "wait", nil, nil)
	<-started
	c.Close()
	select {
	case err := <-ended:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("ctx: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("handler context did not end with the connection")
	}
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("OnClose did not run")
	}
}

// A call abandoned by its caller leaves nothing behind in the client.
func TestCancelledCallIsForgotten(t *testing.T) {
	release := make(chan struct{})
	sock := serve(t, bus.New(), map[string]Handler{
		"slow": func(ctx context.Context, c *Conn, p json.RawMessage) (any, error) {
			<-release
			return "late", nil
		},
	})
	c, _ := Dial(sock)
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := c.Call(ctx, "slow", nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want deadline, got %v", err)
	}
	c.mu.Lock()
	n := len(c.pend)
	c.mu.Unlock()
	close(release)
	if n != 0 {
		t.Fatalf("%d pending calls left after cancel", n)
	}
}

// The cancel notification ends the context of that request alone: another
// request in flight on the same connection and the connection itself go on.
// Cancelling an id that is not in flight, or sending a notification the
// server does not know, changes nothing and is not answered.
func TestCancelNotification(t *testing.T) {
	started := make(chan string, 2)
	ended := make(chan string, 2)
	sock := serve(t, bus.New(), map[string]Handler{
		"wait": func(ctx context.Context, c *Conn, p json.RawMessage) (any, error) {
			var q echoParams
			_ = Decode(p, &q)
			started <- q.Text
			<-ctx.Done()
			ended <- q.Text
			return nil, ctx.Err()
		},
		"ping": func(ctx context.Context, c *Conn, p json.RawMessage) (any, error) { return "pong", nil },
	})
	c, err := Dial(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	// Two waiting requests; the second is cancelled by its caller's context.
	go c.Call(context.Background(), "wait", echoParams{Text: "stays"}, nil)
	if got := <-started; got != "stays" {
		t.Fatalf("started %q", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	res := make(chan error, 1)
	go func() { res <- c.CallCancelling(ctx, "wait", echoParams{Text: "goes"}, nil) }()
	<-started
	cancel()
	if err := <-res; !errors.Is(err, context.Canceled) {
		t.Fatalf("caller: %v", err)
	}
	select {
	case who := <-ended:
		if who != "goes" {
			t.Fatalf("the wrong request ended: %q", who)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the handler's context did not end after the cancel notification")
	}

	// Plain Call does not cancel: the daemon goes on with what it was asked.
	ctx2, cancel2 := context.WithCancel(context.Background())
	go c.Call(ctx2, "wait", echoParams{Text: "plain"}, nil)
	<-started
	cancel2()

	// Unknown ids and unknown notifications are harmless; the connection
	// still answers, and the two others are still waiting.
	b, _ := json.Marshal(CancelParams{ID: 9999})
	c.wmu.Lock()
	_ = c.enc.Encode(acp.Message{JSONRPC: "2.0", Method: MCancel, Params: b})
	_ = c.enc.Encode(acp.Message{JSONRPC: "2.0", Method: "no.such.notification", Params: b})
	c.wmu.Unlock()
	var pong string
	if err := c.Call(context.Background(), "ping", nil, &pong); err != nil || pong != "pong" {
		t.Fatalf("ping: %q %v", pong, err)
	}
	select {
	case who := <-ended:
		t.Fatalf("%q ended without being cancelled", who)
	case <-time.After(200 * time.Millisecond):
	}
}

// subscribe delivers bus events as notifications; unsubscribe stops them.
func TestSubscribe(t *testing.T) {
	b := bus.New()
	sock := serve(t, b, nil)
	c, _ := Dial(sock)
	defer c.Close()
	ctx := context.Background()
	if err := c.Call(ctx, "subscribe", SubscribeParams{Topics: []string{"project:p"}}, nil); err != nil {
		t.Fatal(err)
	}
	b.Publish(bus.Event{Type: bus.ProjectChanged, ProjectID: "q"})
	b.Publish(bus.Event{Type: bus.ProjectChanged, ProjectID: "p"})
	select {
	case e := <-c.Events:
		if e.ProjectID != "p" {
			t.Fatalf("topic filter: %+v", e)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no event")
	}
	if err := c.Call(ctx, "unsubscribe", nil, nil); err != nil {
		t.Fatal(err)
	}
	b.Publish(bus.Event{Type: bus.ProjectChanged, ProjectID: "p"})
	select {
	case e := <-c.Events:
		t.Fatalf("event after unsubscribe: %+v", e)
	case <-time.After(200 * time.Millisecond):
	}
}

// A slow consumer must not lose events silently: once the Events channel
// has dropped one, the next event that fits is preceded by a Resync, as
// the daemon's bus does for its own slow subscribers.
func TestClientResyncAfterDrop(t *testing.T) {
	// "push" writes n event notifications to the calling client and then
	// answers, so when the Call returns the client's reader has already
	// processed every event: they were written before the answer.
	sock := serve(t, bus.New(), map[string]Handler{
		"push": func(ctx context.Context, c *Conn, p json.RawMessage) (any, error) {
			var n int
			if err := Decode(p, &n); err != nil {
				return nil, err
			}
			for i := 1; i <= n; i++ {
				if err := c.Notify(NEvent, bus.Event{Rev: int64(i), Type: "test.event"}); err != nil {
					return nil, err
				}
			}
			return struct{}{}, nil
		},
	})
	c, err := Dial(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := context.Background()

	buf := cap(c.Events)
	// More events than the buffer, and the consumer reads none: the first
	// buf fill the channel, the rest are dropped.
	if err := c.Call(ctx, "push", buf+2, nil); err != nil {
		t.Fatal(err)
	}
	// The buffered events arrive in order, no Resync among them.
	for i := 0; i < buf; i++ {
		if e := <-c.Events; e.Type != "test.event" {
			t.Fatalf("buffered event %d: %+v", i, e)
		}
	}
	// One more event: the drop is marked with a Resync ahead of it.
	if err := c.Call(ctx, "push", 1, nil); err != nil {
		t.Fatal(err)
	}
	if e := <-c.Events; e.Type != bus.Resync {
		t.Fatalf("after the drops: %+v, want a resync", e)
	}
	if e := <-c.Events; e.Type != "test.event" {
		t.Fatalf("after the resync: %+v", e)
	}
}

// The client hands the structured message on in Error.Msg, whether the
// error carries a partial result or not; an error without one has none.
func TestClientErrorMessage(t *testing.T) {
	type part struct {
		Done []string `json:"done"`
	}
	sock := serve(t, bus.New(), map[string]Handler{
		"alone": func(ctx context.Context, c *Conn, p json.RawMessage) (any, error) {
			return nil, &Error{Code: CodeApp, Message: "web: boom", Msg: msg.New(msg.FetchFailed, "repo", "web", "detail", "boom")}
		},
		"partial": func(ctx context.Context, c *Conn, p json.RawMessage) (any, error) {
			return part{Done: []string{"a"}}, &Error{Code: CodeApp, Message: "web: boom", Msg: msg.New(msg.FetchFailed, "repo", "web", "detail", "boom")}
		},
		"plain": func(ctx context.Context, c *Conn, p json.RawMessage) (any, error) {
			return part{Done: []string{"a"}}, &Error{Code: CodeApp, Message: "no message"}
		},
	})
	c, err := Dial(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var p part
	for _, method := range []string{"alone", "partial"} {
		var ae *Error
		if err := c.Call(context.Background(), method, nil, &p); !errors.As(err, &ae) || ae.Msg == nil || ae.Msg.ID != msg.FetchFailed || ae.Msg.Args["repo"] != "web" || ae.Msg.Args["detail"] != "boom" {
			t.Fatalf("%s: %v", method, err)
		}
	}
	if len(p.Done) != 1 {
		t.Fatalf("the partial result is still decoded: %+v", p)
	}
	var ae *Error
	if err := c.Call(context.Background(), "plain", nil, nil); !errors.As(err, &ae) || ae.Msg != nil || ae.Message != "no message" {
		t.Fatalf("plain: %v", err)
	}
}

// api.version lists the methods in one order, whatever the map says.
func TestMethodsAreSorted(t *testing.T) {
	s := NewServer(bus.New(), nil)
	for _, m := range []string{"m.e", "m.b", "m.h", "m.a", "m.d", "m.g", "m.c", "m.f"} {
		s.Handle(m, func(ctx context.Context, c *Conn, p json.RawMessage) (any, error) { return nil, nil })
	}
	for range 20 {
		if got := s.Methods(); !slices.IsSorted(got) || !slices.Contains(got, "m.h") {
			t.Fatalf("methods %v", got)
		}
	}
}

// An error's message goes out in its data, beside a partial result or on
// its own; a partial result that is no object keeps its shape.
func TestErrorMessageInData(t *testing.T) {
	m := msg.New(msg.NoToken, "forge", "GitHub")
	for _, c := range []struct{ partial, want string }{
		{"", `{"error_message":{"id":"no_token","args":{"forge":"GitHub"}}}`},
		{`{"pushed":["web/a"]}`, `{"error_message":{"id":"no_token","args":{"forge":"GitHub"}},"pushed":["web/a"]}`},
		{`["x"]`, `["x"]`},
	} {
		var p json.RawMessage
		if c.partial != "" {
			p = json.RawMessage(c.partial)
		}
		if got := string(withErrorMessage(p, m)); got != c.want {
			t.Errorf("%s: %s", c.partial, got)
		}
	}
}

// TestCompatible: a client talks to a daemon when the daemon is not older
// than the client supports and still honours the client's meanings; a
// daemon without api_min takes clients of its own API and newer ones only.
func TestCompatible(t *testing.T) {
	for _, tc := range []struct {
		daemon, daemonMin, client, clientMinDaemon int
		want                                       bool
	}{
		{1, 1, 1, 1, true},
		{1, 0, 1, 1, true},  // a daemon from before api_min, same API
		{2, 1, 1, 1, true},  // a newer daemon that still honours API 1
		{2, 2, 1, 1, false}, // a newer daemon that changed what API 1 meant
		{2, 0, 1, 1, false}, // a newer daemon from before api_min
		{1, 1, 2, 1, true},  // a newer client that still works with API 1
		{1, 1, 2, 2, false}, // a newer client that needs API 2
		{1, 0, 2, 2, false},
		{3, 2, 2, 2, true},
		{3, 3, 2, 1, false},
	} {
		if got := compatible(tc.daemon, tc.daemonMin, tc.client, tc.clientMinDaemon); got != tc.want {
			t.Errorf("daemon %d (min %d), client %d (min daemon %d): got %v", tc.daemon, tc.daemonMin, tc.client, tc.clientMinDaemon, got)
		}
	}
	if !Compatible(Version, MinClientVersion) || MinClientVersion > Version || MinDaemonVersion > Version {
		t.Errorf("this build does not take itself: version %d, min client %d, min daemon %d", Version, MinClientVersion, MinDaemonVersion)
	}
	if err := CheckVersion(VersionResult{API: Version, APIMin: MinClientVersion}); err != nil {
		t.Errorf("this build's daemon: %v", err)
	}
	if err := CheckVersion(VersionResult{API: Version + 1, APIMin: Version + 1}); err == nil || !strings.Contains(err.Error(), "update this sulky") {
		t.Errorf("a daemon past this client: %v", err)
	}
	if err := CheckVersion(VersionResult{API: MinDaemonVersion - 1}); err == nil || !strings.Contains(err.Error(), "update the daemon") {
		t.Errorf("a daemon before this client: %v", err)
	}
}

// Error data goes out only when a handler got something done: a zero
// value returned beside the error (`T{}, err`) is none, a pointer to one
// still is (its zero fields are news).
func TestPartialDataSkipsZero(t *testing.T) {
	type res struct {
		Name  string   `json:"name"`
		Hosts []string `json:"hosts"`
	}
	type held struct {
		Received int64 `json:"received"`
	}
	for _, c := range []struct {
		result any
		want   string
	}{
		{nil, ""},
		{res{}, ""},
		{(*res)(nil), ""},
		{res{Name: "x"}, `{"name":"x","hosts":null}`},
		{&held{}, `{"received":0}`},
		{struct{}{}, ""},
	} {
		if got := string(partialData(c.result)); got != c.want {
			t.Errorf("%#v: %q, want %q", c.result, got, c.want)
		}
	}
}

// A store row a handler looked up without mapping the miss answers
// CodeNotFound, not the generic CodeApp.
func TestStoreNotFoundIsNotFound(t *testing.T) {
	sock := serve(t, bus.New(), map[string]Handler{
		"row": func(ctx context.Context, c *Conn, p json.RawMessage) (any, error) {
			return nil, fmt.Errorf("session %q: %w", "x", store.ErrNotFound)
		},
	})
	c, err := Dial(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var ae *Error
	if err := c.Call(context.Background(), "row", nil, nil); !errors.As(err, &ae) || ae.Code != CodeNotFound {
		t.Fatalf("store miss: %v", err)
	}
}
