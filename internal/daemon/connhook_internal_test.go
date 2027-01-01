package daemon

import (
	"context"
	"encoding/json"
	"net"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/testenv"
)

// A long-lived connection that attaches and resizes terminals over and over
// registers its clean-up once per purpose, and it runs when the connection
// closes.
func TestConnOnceRunsOncePerKeyAndOnClose(t *testing.T) {
	d := &Daemon{}
	var a, b atomic.Int32
	s := api.NewServer(bus.New(), nil)
	s.Handle("hook", func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		for range 50 {
			d.connOnce(c, "a", func() { a.Add(1) })
		}
		d.connOnce(c, "b", func() { b.Add(1) })
		return struct{}{}, nil
	})
	sock := filepath.Join(testenv.Home(t), "api.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go s.Serve(ctx, ln)
	t.Cleanup(func() { cancel(); ln.Close(); s.Close() })

	c, err := api.Dial(sock)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Call(ctx, "hook", nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Call(ctx, "hook", nil, nil); err != nil {
		t.Fatal(err)
	}
	c.Close()
	deadline := time.Now().Add(5 * time.Second)
	for (a.Load() == 0 || b.Load() == 0) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if a.Load() != 1 || b.Load() != 1 {
		t.Fatalf("clean-ups ran a=%d b=%d, want once each", a.Load(), b.Load())
	}
	n := 0
	d.connHooks.Range(func(_, _ any) bool { n++; return true })
	if n != 0 {
		t.Fatalf("%d hook marks left after the close", n)
	}
}

// A closed connection's sizes all go at once, and the terminals that others
// still view get the smallest of what is left.
func TestTermSizesDropConn(t *testing.T) {
	var s termSizes
	a, b := &api.Conn{}, &api.Conn{}
	s.set("t1", a, 30, 100)
	s.set("t1", b, 20, 120)
	s.set("t2", a, 10, 10)
	left := s.dropConn(a)
	if len(left) != 1 || left["t1"] != [2]uint16{20, 120} {
		t.Fatalf("left %v", left)
	}
	if len(s.m) != 1 || len(s.m["t1"]) != 1 {
		t.Fatalf("sizes %v", s.m)
	}
}
