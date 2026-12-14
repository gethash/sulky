package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
)

// Transport sends one complete JSON-RPC frame (without trailing newline).
type Transport interface {
	Send(frame []byte) error
}

// RequestHandler handles requests from the agent (e.g. request_permission).
// It must eventually cause a response to be sent via Conn.Respond; returning
// handled=false makes Conn answer with "method not found".
type RequestHandler func(msg *Message) (handled bool)

// NotificationHandler handles notifications from the agent (session/update).
type NotificationHandler func(msg *Message)

// Conn is a JSON-RPC client connection to an agent.
type Conn struct {
	tr     Transport
	prefix string
	next   atomic.Uint64

	mu      sync.Mutex
	pending map[string]chan *Message
	closed  bool

	OnRequest      RequestHandler
	OnNotification NotificationHandler
	// OnUnmatchedResponse is called for responses with no live caller, e.g.
	// a prompt response that arrives after a daemon restart.
	OnUnmatchedResponse func(msg *Message)
}

// NewConn creates a connection. idPrefix makes request ids unique across
// process restarts (e.g. a boot id); ids look like "<prefix>-<n>".
func NewConn(tr Transport, idPrefix string) *Conn {
	return &Conn{tr: tr, prefix: idPrefix, pending: map[string]chan *Message{}}
}

// NextID returns a fresh request id.
func (c *Conn) NextID() string {
	return fmt.Sprintf("%s-%d", c.prefix, c.next.Add(1))
}

// ErrClosed is returned for calls on a closed connection.
var ErrClosed = errors.New("acp: connection closed")

// Call sends a request and waits for its response. result may be nil.
func (c *Conn) Call(ctx context.Context, method string, params, result any) error {
	id := c.NextID()
	frame, err := NewRequest(id, method, params)
	if err != nil {
		return err
	}
	ch := make(chan *Message, 1)
	key := "s:" + id
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return ErrClosed
	}
	c.pending[key] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, key)
		c.mu.Unlock()
	}()
	if err := c.tr.Send(frame); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case resp, ok := <-ch:
		if !ok {
			return ErrClosed
		}
		if resp.Error != nil {
			return resp.Error
		}
		if result != nil && len(resp.Result) > 0 {
			return json.Unmarshal(resp.Result, result)
		}
		return nil
	}
}

// Start sends a request without waiting; the response is delivered to
// OnUnmatchedResponse. Returns the request id.
func (c *Conn) Start(method string, params any) (string, error) {
	id := c.NextID()
	frame, err := NewRequest(id, method, params)
	if err != nil {
		return "", err
	}
	return id, c.tr.Send(frame)
}

// Notify sends a notification.
func (c *Conn) Notify(method string, params any) error {
	frame, err := NewNotification(method, params)
	if err != nil {
		return err
	}
	return c.tr.Send(frame)
}

// Respond answers a request from the agent.
func (c *Conn) Respond(id json.RawMessage, result any) error {
	frame, err := NewResponse(id, result)
	if err != nil {
		return err
	}
	return c.tr.Send(frame)
}

// RespondError answers a request from the agent with an error.
func (c *Conn) RespondError(id json.RawMessage, code int, msg string) error {
	frame, err := NewErrorResponse(id, code, msg)
	if err != nil {
		return err
	}
	return c.tr.Send(frame)
}

// Feed processes one incoming frame from the agent.
func (c *Conn) Feed(frame []byte) error {
	msg, err := Parse(frame)
	if err != nil {
		return err
	}
	c.Dispatch(msg)
	return nil
}

// Dispatch processes one parsed incoming message.
func (c *Conn) Dispatch(msg *Message) {
	switch msg.Kind() {
	case KindResponse:
		c.mu.Lock()
		ch := c.pending[msg.IDKey()]
		delete(c.pending, msg.IDKey()) // one response per request; a duplicate goes to OnUnmatchedResponse
		c.mu.Unlock()
		if ch != nil {
			select {
			case ch <- msg:
			default: // never block the read loop
			}
		} else if c.OnUnmatchedResponse != nil {
			c.OnUnmatchedResponse(msg)
		}
	case KindRequest:
		handled := false
		if c.OnRequest != nil {
			handled = c.OnRequest(msg)
		}
		if !handled {
			_ = c.RespondError(msg.ID, CodeMethodNotFound, "method not supported by client: "+msg.Method)
		}
	case KindNotification:
		if c.OnNotification != nil {
			c.OnNotification(msg)
		}
	}
}

// Close fails all pending calls.
func (c *Conn) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	c.closed = true
	for k, ch := range c.pending {
		close(ch)
		delete(c.pending, k)
	}
}

// StdioTransport writes newline-delimited frames to w. It is safe for
// concurrent use. Tap, if set, sees every outgoing frame.
type StdioTransport struct {
	mu  sync.Mutex
	W   io.Writer
	Tap func(frame []byte)
}

func (t *StdioTransport) Send(frame []byte) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.Tap != nil {
		t.Tap(frame)
	}
	if _, err := t.W.Write(append(append([]byte{}, frame...), '\n')); err != nil {
		return err
	}
	return nil
}

// ReadFrames reads newline-delimited frames from r and calls fn for each
// until EOF or error. Lines can be large (tool output), so the buffer grows
// up to 64 MiB.
func ReadFrames(r io.Reader, fn func(frame []byte)) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		fn(append([]byte(nil), line...))
	}
	return sc.Err()
}
