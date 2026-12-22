package supervisor

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/eventlog"
	"github.com/gethash/sulky/internal/paths"
	"github.com/gethash/sulky/internal/shim"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/testenv"
)

// fakeShim serves session s1's socket like a shim: to each client it
// replays the envelopes of replay, says live, sends those of live, and
// closes the connection. Whatever the client writes is read and dropped.
type fakeShim struct {
	ln           net.Listener
	replay, live []byte
}

func newFakeShim(tb testing.TB, l paths.Layout) *fakeShim {
	tb.Helper()
	if err := os.MkdirAll(l.ShimSocketDir(), 0o700); err != nil {
		tb.Fatal(err)
	}
	ln, err := net.Listen("unix", l.ShimSocket("s1"))
	if err != nil {
		tb.Fatal(err)
	}
	f := &fakeShim{ln: ln}
	tb.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(c)
		}
	}()
	return f
}

func (f *fakeShim) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	if _, err := r.ReadBytes('\n'); err != nil { // hello
		return
	}
	go func() { _, _ = io.Copy(io.Discard, r) }()
	w := bufio.NewWriterSize(c, 1<<20)
	w.Write(f.replay)
	w.WriteString(`{"type":"live"}` + "\n")
	w.Write(f.live)
	w.Flush()
}

// envelopes encodes n streamed message chunks from seq first on as shim
// messages, then the harness's exit, so the session ends with the stream
// and nobody reattaches when the fake shim hangs up.
func envelopes(first, n int64) []byte {
	var out []byte
	ts := time.Now().UnixMilli()
	for seq := first; seq < first+n; seq++ {
		frame := fmt.Sprintf(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"a1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"chunk %d of a streamed answer"}}}}`, seq)
		b, _ := json.Marshal(shim.ServerMsg{Type: "event", Env: &eventlog.Envelope{Seq: seq, TS: ts, Dir: eventlog.DirIn, Frame: json.RawMessage(frame)}})
		out = append(append(out, b...), '\n')
	}
	code := 0
	exit, _ := json.Marshal(eventlog.Sys{Event: eventlog.SysHarnessExit, Code: &code})
	b, _ := json.Marshal(shim.ServerMsg{Type: "event", Env: &eventlog.Envelope{Seq: first + n, TS: ts, Dir: eventlog.DirSys, Frame: exit}})
	return append(append(out, b...), '\n')
}

// fakeShimSupervisor is a supervisor over a fresh store with session s1
// and the fake shim of its socket.
func fakeShimSupervisor(b testing.TB) (*Supervisor, *store.Store, *fakeShim) {
	b.Helper()
	st, _ := newTestStore(b)
	return fakeShimOn(b, st)
}

func fakeShimOn(b testing.TB, st *store.Store) (*Supervisor, *store.Store, *fakeShim) {
	b.Helper()
	l := paths.Layout{Home: testenv.Home(b)}
	s := &Supervisor{Layout: l, Store: st, Bus: bus.New(), Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Config: func() *config.Config { return &config.Config{} }}
	s.Init()
	b.Cleanup(s.Close)
	return s, st, newFakeShim(b, l)
}

// attachOnce attaches to s1 and waits until its read loop is done.
func attachOnce(b testing.TB, s *Supervisor, st *store.Store) {
	b.Helper()
	ws, err := st.Workspace("w1")
	if err != nil {
		b.Fatal(err)
	}
	l, err := s.attach("s1", ws)
	if err != nil {
		b.Fatal(err)
	}
	<-l.done
	// onDisconnect lets it go. Polled every millisecond, not with
	// testenv.Eventually's 50: benchmarks time this call.
	for deadline := time.Now().Add(10 * time.Second); s.liveCount() > 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			b.Fatal("session s1 still live 10s after its read loop ended")
		}
	}
}

func (s *Supervisor) liveCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.live)
}

// BenchmarkLiveEvents: what one streamed event costs a live session, from
// its line on the socket to its row in the store.
func BenchmarkLiveEvents(b *testing.B) {
	s, st, f := fakeShimSupervisor(b)
	f.live = envelopes(1, int64(b.N))
	b.ResetTimer()
	attachOnce(b, s, st)
	b.StopTimer()
	if sess, _ := st.Session("s1"); sess.LastEventSeq != int64(b.N)+1 {
		b.Fatalf("last_event_seq %d, want %d", sess.LastEventSeq, b.N+1)
	}
}

// BenchmarkReattachIndexed: what a daemon restart costs per event of a
// log the store has indexed already (the replay folds it all again).
func BenchmarkReattachIndexed(b *testing.B) {
	const n = 20000
	s, st, f := fakeShimSupervisor(b)
	f.replay = envelopes(1, n)
	attachOnce(b, s, st) // indexes the log
	b.ResetTimer()
	for range b.N {
		attachOnce(b, s, st)
	}
	b.StopTimer()
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/n, "ns/event")
}

// A reattach folds the whole log again but writes only the rows past the
// session's last_event_seq: those up to it are in the store (a row deleted
// there stays deleted), those after it (a crash before a batch was
// written) are added.
func TestReattachWritesRowsPastTheStore(t *testing.T) {
	st, path := newTestStore(t)
	s, _, f := fakeShimOn(t, st)
	f.replay = envelopes(1, 100) // seq 1–100, the exit at 101
	attachOnce(t, s, st)
	seqs := func() []int64 {
		t.Helper()
		evs, err := st.Events("s1", 0, 1000)
		if err != nil {
			t.Fatal(err)
		}
		var out []int64
		for _, e := range evs {
			out = append(out, e.Seq)
		}
		return out
	}
	if got := seqs(); len(got) != 101 || got[100] != 101 {
		t.Fatalf("rows after the first attach: %v", got)
	}
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`DELETE FROM event WHERE session_id='s1' AND seq IN (10,90)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE session SET last_event_seq=50 WHERE id='s1'`); err != nil {
		t.Fatal(err)
	}
	attachOnce(t, s, st)
	got := seqs()
	if slices.Contains(got, 10) || !slices.Contains(got, 90) || len(got) != 100 {
		t.Fatalf("rows after the reattach: %d rows, 10 in: %v, 90 in: %v", len(got), slices.Contains(got, 10), slices.Contains(got, 90))
	}
	if sess, _ := st.Session("s1"); sess.LastEventSeq != 101 || sess.EndedAt == 0 {
		t.Fatalf("session after the reattach: last_event_seq %d, ended %d", sess.LastEventSeq, sess.EndedAt)
	}
}
