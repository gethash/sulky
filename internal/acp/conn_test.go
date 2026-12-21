package acp

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

// waitTimeout bounds every wait in these tests: a condition that does not
// arrive within it fails the test instead of hanging it.
const waitTimeout = 5 * time.Second

// pipeConn is the other end of a Conn over an in-memory pipe: the frames
// the Conn sends arrive at reqs, and the test feeds incoming frames with
// Conn.Feed. The pipe is closed when the test ends.
func pipeConn(t *testing.T) (c *Conn, reqs <-chan []byte) {
	t.Helper()
	client, server := net.Pipe()
	t.Cleanup(func() { client.Close(); server.Close() })
	c = NewConn(&StdioTransport{W: client}, "boot")
	out := make(chan []byte, 8)
	go func() { _ = ReadFrames(server, func(f []byte) { out <- f }) }()
	return c, out
}

// waitFrame returns the next frame the Conn sent, parsed.
func waitFrame(t *testing.T, reqs <-chan []byte) *Message {
	t.Helper()
	select {
	case f := <-reqs:
		m, err := Parse(f)
		if err != nil {
			t.Fatalf("parse frame: %v", err)
		}
		return m
	case <-time.After(waitTimeout):
		t.Fatal("timed out waiting for a frame")
		return nil
	}
}

// waitErr returns the error a Call goroutine reported.
func waitErr(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(waitTimeout):
		t.Fatal("timed out waiting for a call")
		return nil
	}
}

// Close fails every pending Call: a call waiting for its response returns
// ErrClosed once the connection is closed, and a call started after Close
// fails at once.
func TestCloseFailsPendingCalls(t *testing.T) {
	c, reqs := pipeConn(t)

	done := make(chan error, 2)
	for range 2 {
		go func() {
			done <- c.Call(context.Background(), MethodSessionPrompt, PromptParams{SessionID: "s"}, nil)
		}()
	}
	for range 2 { // both requests reached the agent, so both calls are pending
		if m := waitFrame(t, reqs); m.Kind() != KindRequest {
			t.Fatalf("want a request, got %v", m)
		}
	}

	c.Close()
	for range 2 {
		if err := waitErr(t, done); !errors.Is(err, ErrClosed) {
			t.Fatalf("pending call after Close: %v, want ErrClosed", err)
		}
	}

	if err := c.Call(context.Background(), MethodSessionPrompt, PromptParams{SessionID: "s"}, nil); !errors.Is(err, ErrClosed) {
		t.Fatalf("call after Close: %v, want ErrClosed", err)
	}
	c.Close() // closing twice is harmless
}

// A Call whose context is cancelled returns the context's error promptly.
// A late response for its id goes to OnUnmatchedResponse: it neither
// panics nor leaks into another call.
func TestCallContextCancel(t *testing.T) {
	c, reqs := pipeConn(t)
	unmatched := make(chan *Message, 4)
	c.OnUnmatchedResponse = func(m *Message) { unmatched <- m }

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- c.Call(ctx, MethodSessionPrompt, PromptParams{SessionID: "s"}, nil) }()

	req := waitFrame(t, reqs)
	if req.Kind() != KindRequest {
		t.Fatalf("want a request, got %v", req)
	}

	cancel()
	if err := waitErr(t, done); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled call: %v, want context.Canceled", err)
	}

	// A second call is in flight while the first call's late response
	// arrives: the late response must not complete it.
	done2 := make(chan error, 1)
	var res PromptResult
	go func() { done2 <- c.Call(context.Background(), MethodSessionPrompt, PromptParams{SessionID: "s"}, &res) }()
	req2 := waitFrame(t, reqs)
	if req2.Kind() != KindRequest || req2.IDKey() == req.IDKey() {
		t.Fatalf("second request %+v, first %v", req2, req)
	}

	late, _ := NewErrorResponse(req.ID, CodeInternalError, "late")
	c.Feed(late)
	select {
	case m := <-unmatched:
		if m.IDKey() != req.IDKey() || m.Error == nil {
			t.Fatalf("late response %+v", m)
		}
	case <-time.After(waitTimeout):
		t.Fatal("the late response went nowhere")
	}

	resp, _ := NewResponse(req2.ID, PromptResult{StopReason: StopEndTurn})
	c.Feed(resp)
	if err := waitErr(t, done2); err != nil || res.StopReason != StopEndTurn {
		t.Fatalf("second call: %v %+v", err, res)
	}
}
