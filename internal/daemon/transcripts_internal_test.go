package daemon

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/eventlog"
)

// synthLog appends turns that look like a real agent's: a prompt, message
// chunks, a tool call with locations and its updates, a permission
// request and its answer, the end of the turn.
type synthLog struct {
	w   *eventlog.Writer
	sid string
	id  int // request ids
}

func newSynthLog(tb testing.TB, path, sid string) *synthLog {
	tb.Helper()
	w, err := eventlog.OpenWriter(path)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { w.Close() })
	l := &synthLog{w: w, sid: sid}
	if w.Seq() == 0 {
		l.sys(tb, eventlog.Sys{Event: eventlog.SysStarted, PID: 1})
	}
	return l
}

func (l *synthLog) sys(tb testing.TB, s eventlog.Sys) {
	if _, err := l.w.AppendSys(s); err != nil {
		tb.Fatal(err)
	}
}

func (l *synthLog) frame(tb testing.TB, dir string, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		tb.Fatal(err)
	}
	if _, err := l.w.Append(dir, b); err != nil {
		tb.Fatal(err)
	}
}

func (l *synthLog) update(tb testing.TB, u map[string]any) {
	l.frame(tb, eventlog.DirIn, map[string]any{"jsonrpc": "2.0", "method": "session/update",
		"params": map[string]any{"sessionId": l.sid, "update": u}})
}

// turn appends one turn of about 4+chunks+tools*3 envelopes.
func (l *synthLog) turn(tb testing.TB, n, chunks, tools int) {
	l.id++
	pid := l.id
	l.frame(tb, eventlog.DirOut, map[string]any{"jsonrpc": "2.0", "id": pid, "method": "session/prompt",
		"params": map[string]any{"sessionId": l.sid, "prompt": []map[string]any{{"type": "text", "text": fmt.Sprintf("turn %d: change the parser", n)}}}})
	for i := range chunks {
		l.update(tb, map[string]any{"sessionUpdate": "agent_message_chunk",
			"content": map[string]any{"type": "text", "text": fmt.Sprintf("chunk %d of turn %d, %s ", i, n, strings.Repeat("words ", 30))}})
		if i == chunks/2 {
			l.update(tb, map[string]any{"sessionUpdate": "agent_thought_chunk", "content": map[string]any{"type": "text", "text": "thinking"}})
		}
	}
	for i := range tools {
		tc := fmt.Sprintf("t%d-%d", n, i)
		path := fmt.Sprintf("/repo/file%d.go", i)
		l.update(tb, map[string]any{"sessionUpdate": "tool_call", "toolCallId": tc, "title": "Edit " + path, "kind": "edit",
			"status": "pending", "locations": []map[string]any{{"path": path, "line": 3}}})
		l.update(tb, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": tc, "status": "in_progress",
			"content": []map[string]any{{"type": "diff", "path": path, "oldText": "a", "newText": "b"}}})
		l.update(tb, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": tc, "status": "completed"})
	}
	if n%3 == 0 {
		l.id++
		rid := 1000000 + l.id
		l.frame(tb, eventlog.DirIn, map[string]any{"jsonrpc": "2.0", "id": rid, "method": "session/request_permission",
			"params": map[string]any{"sessionId": l.sid, "toolCall": map[string]any{"toolCallId": fmt.Sprintf("p%d", n), "title": "Run make", "kind": "execute"},
				"options": []map[string]any{{"optionId": "allow", "name": "Allow", "kind": "allow_once"}, {"optionId": "deny", "name": "Deny", "kind": "reject_once"}}}})
		l.frame(tb, eventlog.DirOut, map[string]any{"jsonrpc": "2.0", "id": rid, "result": map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": "allow"}}})
	}
	l.frame(tb, eventlog.DirIn, map[string]any{"jsonrpc": "2.0", "id": pid, "result": map[string]any{"stopReason": "end_turn"}})
}

// freshTail is what session.transcript returned before the cache: a fold
// of the whole log.
func freshTail(tb testing.TB, id, path string, before int64, limit int) ([]attention.Entry, int64, bool) {
	tb.Helper()
	b := attention.NewTranscript(id)
	if err := eventlog.Read(path, 0, func(e eventlog.Envelope) error { b.Add(e); return nil }); err != nil && !os.IsNotExist(err) {
		tb.Fatal(err)
	}
	entries, more := b.TailBefore(before, limit)
	return entries, b.LastSeq, more
}

func checkTail(t *testing.T, c *transcriptCache, id, path string, before int64, limit int) {
	t.Helper()
	got, last, more, _, err := c.tail(id, path, before, limit, "")
	if err != nil {
		t.Fatal(err)
	}
	want, wlast, wmore := freshTail(t, id, path, before, limit)
	if last != wlast || more != wmore || !reflect.DeepEqual(got, want) {
		t.Fatalf("cached transcript (before %d, limit %d) differs from a fresh fold: last %d/%d more %v/%v entries %d/%d\n%+v\n%+v",
			before, limit, last, wlast, more, wmore, len(got), len(want), got, want)
	}
}

// TestTranscriptCacheContinues: reading on after each append, across a
// partial last line the writer later cuts off, a new process epoch and
// paging back gives what a full fold gives; the copy handed out does not
// change under later appends.
func TestTranscriptCacheContinues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	const id = "sess"
	var c transcriptCache
	checkTail(t, &c, id, path, 0, 200) // no log yet
	if c.len() != 0 {
		t.Fatal("a missing log stays cached")
	}
	l := newSynthLog(t, path, id)
	for n := range 12 {
		l.turn(t, n, 3, 2)
		checkTail(t, &c, id, path, 0, 200)
		checkTail(t, &c, id, path, 0, 5)
	}
	// a message spread over two reads merges like in one
	l.frame(t, eventlog.DirOut, map[string]any{"jsonrpc": "2.0", "id": 99, "method": "session/prompt",
		"params": map[string]any{"sessionId": id, "prompt": []map[string]any{{"type": "text", "text": "split"}}}})
	l.update(t, map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "first half "}})
	held, _, _, _, _ := c.tail(id, path, 0, 3, "")
	heldCopy := append([]attention.Entry(nil), held...)
	checkTail(t, &c, id, path, 0, 200)
	l.update(t, map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "second half"}})
	checkTail(t, &c, id, path, 0, 200)
	if !reflect.DeepEqual(held, heldCopy) {
		t.Fatal("entries handed out changed with the log")
	}

	// a crash mid-write: a partial line is not folded, and the next
	// writer cuts it off and continues at the same offset
	l.w.Close()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`{"seq":9999,"dir":"in","fra`)
	f.Close()
	checkTail(t, &c, id, path, 0, 200)
	l = newSynthLog(t, path, id)
	l.sys(t, eventlog.Sys{Event: eventlog.SysHarnessExit})
	l.sys(t, eventlog.Sys{Event: eventlog.SysStarted, PID: 2}) // reclaim: a new epoch
	for n := range 4 {
		l.turn(t, 100+n, 2, 1)
		checkTail(t, &c, id, path, 0, 200)
	}
	// paging back from a seq
	all, _, _, _, _ := c.tail(id, path, 0, 0, "")
	for _, before := range []int64{all[len(all)-1].Seq, all[len(all)/2].Seq, all[1].Seq, 1} {
		checkTail(t, &c, id, path, before, 7)
	}
}

// TestTranscriptCacheOtherFile: a log replaced by a shorter one, or by
// another file of the same size or longer, is folded from the start.
func TestTranscriptCacheOtherFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.jsonl")
	const id = "sess"
	var c transcriptCache
	l := newSynthLog(t, path, id)
	for n := range 6 {
		l.turn(t, n, 2, 1)
	}
	checkTail(t, &c, id, path, 0, 200)
	l.w.Close()

	// shorter
	short := filepath.Join(dir, "short.jsonl")
	s := newSynthLog(t, short, id)
	s.turn(t, 50, 1, 0)
	s.w.Close()
	if err := os.Rename(short, path); err != nil {
		t.Fatal(err)
	}
	checkTail(t, &c, id, path, 0, 200)

	// longer, a different file
	long := filepath.Join(dir, "long.jsonl")
	g := newSynthLog(t, long, id)
	for n := range 9 {
		g.turn(t, 70+n, 4, 2)
	}
	g.w.Close()
	if err := os.Rename(long, path); err != nil {
		t.Fatal(err)
	}
	checkTail(t, &c, id, path, 0, 200)

	// same file, rewritten in place with other content that is longer
	// (no writer does this; the seqs give it away)
	data, _ := os.ReadFile(path)
	g2 := filepath.Join(dir, "g2.jsonl")
	x := newSynthLog(t, g2, id)
	for n := range 12 {
		x.turn(t, 200+n, 4, 2)
	}
	x.w.Close()
	more, _ := os.ReadFile(g2)
	if len(more) <= len(data) {
		t.Fatal("rewrite must be longer")
	}
	if err := os.WriteFile(path, more, 0o600); err != nil {
		t.Fatal(err)
	}
	checkTail(t, &c, id, path, 0, 200)

	// removed
	os.Remove(path)
	checkTail(t, &c, id, path, 0, 200)
	if c.len() != 0 {
		t.Fatal("the entry of a removed log stays")
	}
}

// TestTranscriptCacheEviction: idle entries go after transcriptIdle, and
// no more than transcriptCap stay.
func TestTranscriptCacheEviction(t *testing.T) {
	dir := t.TempDir()
	now := time.Unix(1000, 0)
	c := transcriptCache{now: func() time.Time { return now }}
	path := func(i int) string { return filepath.Join(dir, fmt.Sprintf("%d.jsonl", i)) }
	for i := range transcriptCap + 4 {
		l := newSynthLog(t, path(i), "s")
		l.turn(t, i, 1, 0)
		if _, _, _, _, err := c.tail(fmt.Sprint(i), path(i), 0, 10, ""); err != nil {
			t.Fatal(err)
		}
		now = now.Add(time.Second)
	}
	if c.len() != transcriptCap {
		t.Fatalf("%d entries, cap %d", c.len(), transcriptCap)
	}
	if _, ok := c.m["0"]; ok {
		t.Fatal("the least recently used entry stays")
	}
	now = now.Add(transcriptIdle + time.Minute)
	if _, _, _, _, err := c.tail("5", path(5), 0, 10, ""); err != nil {
		t.Fatal(err)
	}
	if c.len() != 1 {
		t.Fatalf("idle entries stay: %d", c.len())
	}
}

// TestTranscriptCacheConcurrent: readers of one session and of others
// while the log grows; each answer is a consistent prefix (run with
// -race: the copies handed out are not touched by later folds).
func TestTranscriptCacheConcurrent(t *testing.T) {
	dir := t.TempDir()
	var c transcriptCache
	paths := []string{filepath.Join(dir, "a.jsonl"), filepath.Join(dir, "b.jsonl")}
	logs := []*synthLog{newSynthLog(t, paths[0], "a"), newSynthLog(t, paths[1], "b")}
	done := make(chan struct{})
	errs := make(chan error, 8)
	var wg sync.WaitGroup
	for r := range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id := []string{"a", "b"}[r%2]
			for {
				select {
				case <-done:
					return
				default:
				}
				entries, last, _, _, err := c.tail(id, paths[r%2], 0, 50, "")
				if err != nil {
					errs <- err
					return
				}
				for i := range entries {
					entries[i].Text += "!" // the copy is the caller's
					if entries[i].Seq > last {
						errs <- fmt.Errorf("entry %d after last seq %d", entries[i].Seq, last)
						return
					}
				}
			}
		}()
	}
	for n := range 40 {
		logs[n%2].turn(t, n, 3, 1)
	}
	close(done)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	for i, id := range []string{"a", "b"} {
		checkTail(t, &c, id, paths[i], 0, 200)
	}
}
