package daemon

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
)

// Limits of system.log. The first answer and every notification stay
// small enough for one JSON line a client reads at once.
const (
	logDefaultLines = 200
	logMaxLines     = 5000
	logMaxAnswer    = 1 << 20  // the first answer's lines together, in bytes
	logMaxLine      = 4 << 10  // one line as sent, before its "…"
	logPreCut       = 64 << 10 // one line as read: redacted at this length, then cut
	logMaxScan      = 16 << 20 // read backwards at most this much of each file
	logBatchBytes   = 256 << 10
	logChunk        = 64 << 10
)

// logPollEvery is how often a follow looks for appended lines; each look
// sends what it found as one notification (or several of logBatchBytes).
const logPollEvery = 250 * time.Millisecond

const errNoLogFile = "this daemon writes no log file: it was started without --log (sulky install and the app start it with --log)"

func (d *Daemon) registerLog() {
	d.api.Handle(api.MSystemLog, d.systemLog)
	d.api.Handle(api.MSystemLogStop, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.SystemLogStopParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		if !d.logFollows.stop(q.FollowID) {
			return nil, &api.Error{Code: api.CodeNotFound, Message: fmt.Sprintf("no log follow %q (it ended)", q.FollowID)}
		}
		return struct{}{}, nil
	})
}

// systemLog answers with the log's last lines and, with follow, starts
// sending the lines appended after them. It reads the file, never the
// daemon's logger: what it shows is what the file holds, panics included.
func (d *Daemon) systemLog(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.SystemLogParams
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	if q.Lines < 0 {
		return nil, &api.Error{Code: acp.CodeInvalidParams, Message: "lines must not be negative"}
	}
	n := q.Lines
	if n == 0 {
		n = logDefaultLines
	}
	n = min(n, logMaxLines)
	path := d.opts.LogFile
	if path == "" {
		return nil, &api.Error{Code: api.CodeApp, Message: errNoLogFile}
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("read the daemon log: %w", err)
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("read the daemon log: %w", err)
	}
	t := &logTail{n: n, budget: logMaxAnswer}
	// A line still being written is left to the follow.
	from, err := t.read(f, st.Size(), true)
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("read the daemon log: %w", err)
	}
	if !t.full() { // the generation before the last rotation fills up
		if old, err := os.Open(path + ".1"); err == nil {
			if ost, err := old.Stat(); err == nil {
				_, _ = t.read(old, ost.Size(), false)
			}
			old.Close()
		}
	}
	slices.Reverse(t.lines)
	res := api.SystemLogResult{Path: path, Lines: t.lines, Truncated: t.cut}
	if res.Lines == nil {
		res.Lines = []string{}
	}
	if !q.Follow {
		f.Close()
		return res, nil
	}
	res.FollowID = d.followLog(c, &logFollower{f: f, path: path, off: from})
	return res, nil
}

// logTail collects a log's last lines, newest first, reading backwards.
type logTail struct {
	lines  []string
	used   int // bytes of lines
	n      int
	budget int
	cut    bool // stopped at the budget or logMaxScan before the start
}

func (t *logTail) full() bool { return t.cut || len(t.lines) >= t.n }

func (t *logTail) add(seg []byte) bool {
	if len(t.lines) >= t.n {
		return false
	}
	s := logLine(seg)
	if t.used+len(s) > t.budget {
		t.cut = true
		return false
	}
	t.lines = append(t.lines, s)
	t.used += len(s)
	return true
}

// read adds lines from the end of r's first size bytes until t is full or
// the start is reached. partial: the bytes after the last newline are a
// line still being written and are left out; it returns where they begin
// (where a follow starts reading), size when there are none.
func (t *logTail) read(r io.ReaderAt, size int64, partial bool) (int64, error) {
	from, pos := size, size
	var carry []byte // the end of a line whose start lies further back
	first := true    // the next segment found is the file's last
	buf := make([]byte, logChunk)
	for pos > 0 {
		if t.full() {
			return from, nil
		}
		if size-pos >= logMaxScan {
			t.cut = true
			return from, nil
		}
		k := min(int64(len(buf)), pos)
		pos -= k
		if _, err := r.ReadAt(buf[:k], pos); err != nil && err != io.EOF {
			return from, err
		}
		// Only a line's first logPreCut bytes are ever shown: the rest of
		// a long one need not be carried along.
		data := append(append(make([]byte, 0, int(k)+min(len(carry), logPreCut)), buf[:k]...), carry[:min(len(carry), logPreCut)]...)
		for {
			i := bytes.LastIndexByte(data, '\n')
			if i < 0 {
				break
			}
			seg := data[i+1:]
			data = data[:i]
			if first {
				first = false
				if partial {
					from = pos + int64(i) + 1
					continue
				}
				if len(seg) == 0 { // the file ends with a newline
					continue
				}
			}
			if !t.add(seg) {
				return from, nil
			}
		}
		carry = data
	}
	if first && partial { // no newline at all: one line still being written
		return 0, nil
	}
	if !first || len(carry) > 0 {
		t.add(carry)
	}
	return from, nil
}

// logLine makes one line of the log fit to send: redacted first, so a cut
// never leaves part of a secret unrecognised, then cut at logMaxLine on a
// rune boundary and marked with "…".
func logLine(b []byte) string {
	b = bytes.TrimSuffix(b, []byte("\r"))
	if len(b) > logPreCut {
		b = b[:logPreCut]
	}
	s := redactLog(string(b))
	if len(s) > logMaxLine {
		cut := logMaxLine
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut] + "…"
	}
	return s
}

// logFollow is one running follow; stop ends it. Its goroutine removes it
// from logFollows when it has ended, so a follow that is listed still runs.
type logFollow struct{ stop func() }

type logFollows struct {
	mu sync.Mutex
	m  map[string]*logFollow
}

func (l *logFollows) add(id string, f *logFollow) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m = map[string]*logFollow{}
	}
	l.m[id] = f
}

func (l *logFollows) remove(id string) {
	l.mu.Lock()
	delete(l.m, id)
	l.mu.Unlock()
}

// stop ends the follow id; false when there is none (any more).
func (l *logFollows) stop(id string) bool {
	l.mu.Lock()
	f := l.m[id]
	l.mu.Unlock()
	if f == nil {
		return false
	}
	f.stop()
	return true
}

// followLog sends the lines appended to the log as system.log.lines
// notifications until system.log.stop, the connection's end or the
// daemon's. The goroutine is this follow's alone: a slow client holds up
// its own connection's writes (up to Conn's write deadline, then the
// follow ends) and nothing else in the daemon.
func (d *Daemon) followLog(c *api.Conn, fl *logFollower) string {
	id := newLogFollowID()
	stop := make(chan struct{})
	var once sync.Once
	f := &logFollow{stop: func() { once.Do(func() { close(stop) }) }}
	d.logFollows.add(id, f)
	c.OnClose(f.stop)
	go func() {
		defer d.logFollows.remove(id)
		defer fl.close()
		stopped := func() bool {
			select {
			case <-stop:
				return true
			case <-d.ctx.Done():
				return true
			default:
				return false
			}
		}
		send := func(lines []string) error {
			if stopped() {
				return context.Canceled
			}
			return c.Notify(api.NSystemLogLines, api.SystemLogLines{FollowID: id, Lines: lines})
		}
		tick := time.NewTicker(logPollEvery)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-d.ctx.Done():
				return
			case <-tick.C:
			}
			if fl.poll(send) != nil {
				return
			}
		}
	}()
	return id
}

func newLogFollowID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "log-" + hex.EncodeToString(b)
}

// logFollower reads what is appended to the log file from off on. A file
// that was replaced (a new inode at path) or truncated is read again from
// its start.
type logFollower struct {
	f       *os.File
	path    string
	off     int64
	pending []byte // a line without its newline yet
	skip    bool   // the rest of an over-long line, already sent cut
	buf     []byte
}

func (l *logFollower) close() {
	if l.f != nil {
		l.f.Close()
	}
}

// poll reads everything appended since the last poll and hands it to send
// in batches of at most logBatchBytes; send's error ends the follow.
func (l *logFollower) poll(send func([]string) error) error {
	cur, err := l.f.Stat()
	if err != nil {
		return err
	}
	if st, err := os.Stat(l.path); err == nil && !os.SameFile(st, cur) {
		// Replaced: follow the file now at path. A path that is gone
		// keeps the open file, which the daemon may still write.
		if nf, err := os.Open(l.path); err == nil {
			l.f.Close()
			l.f, l.off, l.pending, l.skip = nf, 0, nil, false
			if cur, err = nf.Stat(); err != nil {
				return err
			}
		}
	}
	if cur.Size() < l.off { // truncated
		l.off, l.pending, l.skip = 0, nil, false
	}
	if l.buf == nil {
		l.buf = make([]byte, logChunk)
	}
	var batch []string
	size := 0
	emit := func(b []byte) error {
		s := logLine(b)
		batch = append(batch, s)
		size += len(s)
		if size < logBatchBytes {
			return nil
		}
		err := send(batch)
		batch, size = nil, 0
		return err
	}
	for {
		k, err := l.f.ReadAt(l.buf, l.off)
		l.off += int64(k)
		data := l.buf[:k]
		for len(data) > 0 {
			i := bytes.IndexByte(data, '\n')
			if i < 0 {
				if !l.skip {
					l.pending = append(l.pending, data...)
					if len(l.pending) > logPreCut { // sent cut now; the rest is skipped
						if err := emit(l.pending); err != nil {
							return err
						}
						l.pending, l.skip = l.pending[:0], true
					}
				}
				break
			}
			if l.skip {
				l.skip = false
			} else if err := emit(append(l.pending, data[:i]...)); err != nil {
				return err
			}
			l.pending = l.pending[:0]
			data = data[i+1:]
		}
		if err == io.EOF || k < len(l.buf) {
			break
		}
		if err != nil {
			return err
		}
	}
	if len(batch) > 0 {
		return send(batch)
	}
	return nil
}
