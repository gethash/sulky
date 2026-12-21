package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/bus"
)

// wantLine is a notification as Notify wrote it before events were
// encoded once for every connection: params marshalled, then the message
// through the connection's json.Encoder.
func wantLine(t *testing.T, method string, params any) []byte {
	t.Helper()
	p, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(acp.Message{JSONRPC: "2.0", Method: method, Params: p}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// awaitLines waits until s has written n lines.
func awaitLines(t *testing.T, s *sinkConn, n int64) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for s.lines.Load() < n {
		if time.Now().After(deadline) {
			t.Fatalf("%d lines written, want %d", s.lines.Load(), n)
		}
		time.Sleep(time.Millisecond)
	}
}

// Every connection gets the events its topics want, in order, and each
// line is byte for byte what it was when every pump encoded the event
// itself, though the connections now share one encoding.
func TestEventBytesUnchanged(t *testing.T) {
	type nested struct {
		Name  string            `json:"name"`
		Tags  []string          `json:"tags,omitempty"`
		Extra map[string]string `json:"extra,omitempty"`
		Raw   []byte            `json:"raw,omitempty"`
	}
	events := []bus.Event{
		{Type: bus.SessionEvent, ProjectID: "p", WorkspaceID: "w", SessionID: "s",
			Data: map[string]any{"seq": 1, "text": "<b>&amp;</b> \u2028\u2029 \x7f é 🙂 \xff invalid", "ratio": 0.1}},
		{Type: bus.SessionStateChanged, ProjectID: "p", SessionID: "s", Data: nested{Name: "a\"b", Tags: []string{"x"}, Extra: map[string]string{"z": "1", "a": "2"}, Raw: []byte{0, 1, 254}}},
		{Type: bus.ProjectChanged, ProjectID: "q"},
		{Type: bus.SessionSummary, ProjectID: "p", SessionID: "s", Data: "last line\n"},
		{Type: bus.Notification, ProjectID: "p", SessionID: "s", Data: nil},
		{Type: bus.WorkspaceChanged, ProjectID: "p", WorkspaceID: "w", Data: json.RawMessage(`{"spaced": [1, 2]}`)},
	}
	topics := [][]string{{"all"}, {"session:s"}, {"project:p"}, {"notify"}, {"all", "session:s"}}
	b := bus.New()
	sinks := make([][]*sinkConn, len(topics))
	for i, tt := range topics {
		sinks[i] = pumpConns(t, b, 2, true, tt...) // two per filter: they share the bytes
	}
	for _, e := range events {
		b.Publish(e)
	}
	for i, tt := range topics {
		var want []byte
		var n int64
		for j, e := range events {
			e.Rev = int64(j + 1)
			if !slices.ContainsFunc(tt, e.Matches) {
				continue
			}
			want = append(want, wantLine(t, NEvent, e)...)
			n++
		}
		for _, s := range sinks[i] {
			awaitLines(t, s, n)
			if got := s.bytes(); !bytes.Equal(got, want) {
				t.Errorf("topics %v:\n got %s\nwant %s", tt, got, want)
			}
		}
	}
}

// A connection that falls behind gets its buffered events and then the
// resync the bus put in for it, each as it was written before.
func TestResyncBytesUnchanged(t *testing.T) {
	b := bus.New()
	s := &sinkConn{keep: true}
	c := newConn(NewServer(b, nil), s)
	c.sub = b.Subscribe("all")
	t.Cleanup(c.stopSub)
	n := cap(c.sub.C) + 10
	for i := range n {
		b.Publish(bus.Event{Type: bus.ProjectChanged, ProjectID: "p", Data: i})
	}
	go c.pump(c.sub)
	var want []byte
	for i := range cap(c.sub.C) - 1 {
		want = append(want, wantLine(t, NEvent, bus.Event{Rev: int64(i + 1), Type: bus.ProjectChanged, ProjectID: "p", Data: i})...)
	}
	want = append(want, wantLine(t, NEvent, bus.Event{Rev: int64(cap(c.sub.C)), Type: bus.Resync})...)
	awaitLines(t, s, int64(cap(c.sub.C)))
	if got := s.bytes(); !bytes.Equal(got, want) {
		t.Errorf("lines differ from the earlier encoding:\n got %.300s…\nwant %.300s…", got, want)
	}
}

// Notify writes other notifications as before too, terminal output among
// them.
func TestNotifyBytesUnchanged(t *testing.T) {
	cases := []struct {
		method string
		params any
	}{
		{NTerminalOutput, TerminalOutput{ID: "w:dev<1>", Data: []byte("\x1b[31mred\x1b[0m\r\n\xff"), Offset: 42}},
		{NTerminalExit, TerminalExit{ID: "w:dev", Code: 3}},
		{"odd&<method>", map[string]any{"a": nil}},
		{NEvent, nil},
		{"", struct{}{}},
	}
	for _, tc := range cases {
		s := &sinkConn{keep: true}
		c := newConn(NewServer(bus.New(), nil), s)
		if err := c.Notify(tc.method, tc.params); err != nil {
			t.Fatal(err)
		}
		if got, want := s.bytes(), wantLine(t, tc.method, tc.params); !bytes.Equal(got, want) {
			t.Errorf("%q:\n got %s\nwant %s", tc.method, got, want)
		}
	}
}

// sinkConn is a net.Conn that keeps nothing of what is written but counts
// the lines, so a benchmark measures the daemon's side of event delivery
// without a socket and a reader. With keep set it records the bytes.
type sinkConn struct {
	lines atomic.Int64
	keep  bool
	mu    sync.Mutex
	buf   bytes.Buffer
}

func (s *sinkConn) Write(p []byte) (int, error) {
	if s.keep {
		s.mu.Lock()
		s.buf.Write(p)
		s.mu.Unlock()
	}
	s.lines.Add(int64(bytes.Count(p, []byte{'\n'})))
	return len(p), nil
}

func (s *sinkConn) Read([]byte) (int, error)         { select {} }
func (s *sinkConn) Close() error                     { return nil }
func (s *sinkConn) LocalAddr() net.Addr              { return nil }
func (s *sinkConn) RemoteAddr() net.Addr             { return nil }
func (s *sinkConn) SetDeadline(time.Time) error      { return nil }
func (s *sinkConn) SetReadDeadline(time.Time) error  { return nil }
func (s *sinkConn) SetWriteDeadline(time.Time) error { return nil }

func (s *sinkConn) bytes() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return bytes.Clone(s.buf.Bytes())
}

// pumpConns subscribes n connections to topics, each with its own pump as
// the subscribe method starts it, and returns their sinks.
func pumpConns(t testing.TB, b *bus.Bus, n int, keep bool, topics ...string) []*sinkConn {
	srv := NewServer(b, nil)
	sinks := make([]*sinkConn, n)
	for i := range sinks {
		sinks[i] = &sinkConn{keep: keep}
		c := newConn(srv, sinks[i])
		c.sub = b.Subscribe(topics...)
		go c.pump(c.sub)
		t.Cleanup(c.stopSub)
	}
	return sinks
}

// chunkEvent is a streamed message chunk as the supervisor publishes it:
// a session.event whose data carries the chunk's text.
func chunkEvent(seq int64, text string) bus.Event {
	return bus.Event{Type: bus.SessionEvent, ProjectID: "p", WorkspaceID: "w", SessionID: "s",
		Data: map[string]any{"seq": seq, "ts": 1766300000000, "dir": "in", "method": "session/update",
			"kind": "agent_message_chunk", "summary": "", "text": text}}
}

// BenchmarkEventDelivery publishes 16 KB message chunks to n subscribed
// connections and waits until every one has written each chunk.
func BenchmarkEventDelivery(b *testing.B) {
	text := strings.Repeat("A streamed chunk of agent prose, with \"quotes\", <tags> & ünïcödé.\n", 16<<10/68)
	for _, n := range []int{1, 4, 16} {
		b.Run(fmt.Sprintf("subscribers=%d", n), func(b *testing.B) {
			bs := bus.New()
			sinks := pumpConns(b, bs, n, false, "session:s")
			b.ReportAllocs()
			b.ResetTimer()
			cpu0 := cpuTime()
			for i := range b.N {
				bs.Publish(chunkEvent(int64(i), text))
				// Wait now and then so no subscriber's buffer overflows into
				// a resync.
				if i%256 == 255 || i == b.N-1 {
					for _, s := range sinks {
						for s.lines.Load() < int64(i+1) {
							time.Sleep(10 * time.Microsecond)
						}
					}
				}
			}
			b.ReportMetric(float64(cpuTime()-cpu0)/float64(b.N), "cpu-ns/op")
		})
	}
}

// cpuTime is the process's user and system time in nanoseconds: the work
// every pump did, which wall time per op hides when pumps run in parallel.
func cpuTime() int64 {
	var ru syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
	return ru.Utime.Nano() + ru.Stime.Nano()
}
