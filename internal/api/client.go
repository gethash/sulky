package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"sync"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/msg"
)

// errorMessage reads the structured form of an error's text, which the
// server puts into the error data as "error_message" (Error.Msg); nil
// when the daemon sent none.
func errorMessage(data json.RawMessage) *msg.Message {
	if len(data) == 0 {
		return nil
	}
	var d struct {
		Message *msg.Message `json:"error_message"`
	}
	if json.Unmarshal(data, &d) != nil || d.Message == nil || d.Message.ID == "" {
		return nil
	}
	return d.Message
}

// Client talks to the daemon socket. Calls may run at the same time, but the
// daemon handles the requests of one connection concurrently, so it does not
// keep their order: a caller that needs one request to take effect before the
// next awaits the answer first.
type Client struct {
	nc   net.Conn
	wmu  sync.Mutex
	enc  *json.Encoder
	mu   sync.Mutex
	next int
	pend map[string]chan *acp.Message
	err  error
	// dropped: a send to Events was dropped because the consumer was
	// slow; the next event that fits is preceded by a Resync, as the
	// daemon's bus does for its own slow subscribers. Only c.read, the
	// single reader goroutine, touches it, so no lock guards it.
	dropped bool
	// Events receives "event" notifications after Subscribe.
	Events chan Event
	// Notifications receives all other notifications (terminal output, …).
	Notifications chan *acp.Message
	done          chan struct{}
}

// Dial connects to the daemon socket.
func Dial(socket string) (*Client, error) {
	nc, err := net.Dial("unix", socket)
	if err != nil {
		return nil, fmt.Errorf("daemon not reachable at %s (is it running? `sulky daemon` or `sulky install`): %w", socket, err)
	}
	c := &Client{nc: nc, enc: json.NewEncoder(nc), pend: map[string]chan *acp.Message{}, Events: make(chan Event, 1024), Notifications: make(chan *acp.Message, 8192), done: make(chan struct{})}
	go c.read()
	return c, nil
}

func (c *Client) Close() error { return c.nc.Close() }

// Done is closed when the connection ends.
func (c *Client) Done() <-chan struct{} { return c.done }

func (c *Client) read() {
	defer close(c.done)
	defer close(c.Events)
	defer close(c.Notifications)
	sc := bufio.NewScanner(c.nc)
	sc.Buffer(make([]byte, 0, 1<<16), MaxResponse)
	for sc.Scan() {
		var m acp.Message
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			continue
		}
		if m.Method == NEvent {
			var e Event
			if json.Unmarshal(m.Params, &e) == nil {
				// A drop is remembered: the next event that fits is
				// preceded by a Resync – the marker the daemon's bus
				// sends its own slow subscribers – so the consumer
				// takes a fresh snapshot instead of keeping a gapped
				// transcript.
				if c.dropped {
					select {
					case c.Events <- Event{Type: bus.Resync}:
						c.dropped = false
					default:
					}
				}
				select {
				case c.Events <- e:
				default:
					c.dropped = true
				}
			}
			continue
		}
		if m.Method != "" {
			mm := m
			select {
			case c.Notifications <- &mm:
			default:
			}
			continue
		}
		c.mu.Lock()
		ch := c.pend[m.IDKey()]
		delete(c.pend, m.IDKey())
		c.mu.Unlock()
		if ch != nil {
			ch <- &m
		}
	}
	c.mu.Lock()
	c.err = errors.New("daemon connection closed")
	for k, ch := range c.pend {
		close(ch)
		delete(c.pend, k)
	}
	c.mu.Unlock()
}

// Call invokes a method and decodes the result into result (may be nil).
// When ctx ends first it stops waiting; the daemon goes on with the call.
func (c *Client) Call(ctx context.Context, method string, params, result any) error {
	return c.call(ctx, false, method, params, result)
}

// CallCancelling is Call for a read whose work should stop when ctx ends:
// it also sends the daemon the cancel notification, which ends the
// request's context there (git processes included). Only for methods that
// change nothing, or that may be left half-done.
func (c *Client) CallCancelling(ctx context.Context, method string, params, result any) error {
	return c.call(ctx, true, method, params, result)
}

func (c *Client) call(ctx context.Context, cancelOnDone bool, method string, params, result any) error {
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return c.err
	}
	c.next++
	id := c.next
	ch := make(chan *acp.Message, 1)
	c.pend["n:"+strconv.Itoa(id)] = ch
	c.mu.Unlock()
	var p json.RawMessage
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			return err
		}
		p = b
	}
	forget := func() {
		c.mu.Lock()
		delete(c.pend, "n:"+strconv.Itoa(id))
		c.mu.Unlock()
	}
	c.wmu.Lock()
	err := c.enc.Encode(acp.Message{JSONRPC: "2.0", ID: json.RawMessage(strconv.Itoa(id)), Method: method, Params: p})
	c.wmu.Unlock()
	if err != nil {
		forget()
		return err
	}
	select {
	case <-ctx.Done():
		forget()
		if cancelOnDone {
			// An older daemon ignores the notification, like any unknown one.
			b, _ := json.Marshal(CancelParams{ID: int64(id)})
			c.wmu.Lock()
			_ = c.enc.Encode(acp.Message{JSONRPC: "2.0", Method: MCancel, Params: b})
			c.wmu.Unlock()
		}
		return ctx.Err()
	case m, ok := <-ch:
		if !ok {
			return errors.New("daemon connection closed")
		}
		if m.Error != nil {
			// A partial result travels as error data: decode it into result
			// so the caller can show what was done before the failure.
			if result != nil && len(m.Error.Data) > 0 {
				_ = json.Unmarshal(m.Error.Data, result)
			}
			return &Error{Code: m.Error.Code, Message: m.Error.Message, Msg: errorMessage(m.Error.Data)}
		}
		if result != nil {
			return json.Unmarshal(m.Result, result)
		}
		return nil
	}
}
