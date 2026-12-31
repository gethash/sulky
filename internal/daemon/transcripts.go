package daemon

import (
	"errors"
	"os"
	"sync"
	"time"

	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/eventlog"
)

// Limits of the transcript cache: a session nobody looked at for
// transcriptIdle is folded again from the start when asked next; at most
// transcriptCap sessions stay folded.
const (
	transcriptIdle = 10 * time.Minute
	transcriptCap  = 16
)

// transcriptCache keeps, per session, the transcript folded up to a byte
// offset of its events.jsonl, so session.transcript reads only what the
// shim appended since instead of the whole log. Continuing a builder
// equals a full fold: the fold is deterministic and the log only grows
// (the writer cuts a partial last line only beyond what a reader counted
// as complete). The cache is memory only and rebuilt from the log.
type transcriptCache struct {
	mu  sync.Mutex
	m   map[string]*transcriptEntry
	now func() time.Time // tests
}

type transcriptEntry struct {
	mu   sync.Mutex // one reader of the session at a time
	b    *attention.TranscriptBuilder
	off  int64       // end of the last complete line folded into b
	file os.FileInfo // the file folded, to notice a replaced one
	used time.Time   // under transcriptCache.mu
}

// errOtherLog: the bytes after the offset do not continue what was folded.
var errOtherLog = errors.New("transcript: log does not continue the folded one")

// errNoSubagent: the transcript was asked for a subagent the log does not
// know.
var errNoSubagent = errors.New("no such subagent")

// tail returns the last limit entries before the seq before (see
// attention.TranscriptBuilder.TailBefore) of the session's log at path,
// the highest seq folded and whether older entries remain. With a
// subagent, only its entries and those of the subagents it started, and
// the subagent itself. The entries are a copy the caller may change. A
// missing log is an empty transcript.
func (c *transcriptCache) tail(id, path string, before int64, limit int, subagent string) ([]attention.Entry, int64, bool, *attention.Subagent, error) {
	var (
		entries []attention.Entry
		last    int64
		more    bool
		sub     *attention.Subagent
	)
	err := c.use(id, path, func(b *attention.TranscriptBuilder) error {
		var keep func(*attention.Entry) bool
		if subagent != "" {
			a, ids, ok := b.SubagentTree(subagent)
			if !ok {
				return errNoSubagent
			}
			sub = &a
			keep = func(e *attention.Entry) bool { return ids[e.Subagent] }
		}
		// The builder changes its entries on the next Add (a message chunk
		// grows the last one, a tool update sets a status), so callers get
		// their own slice. The entries' slices (files, attachments) are
		// never changed in place: a new file reallocates
		// (TranscriptBuilder.noteFiles).
		entries, more = b.TailBeforeFunc(before, limit, keep)
		last = b.LastSeq
		return nil
	})
	if err == nil && subagent != "" && sub == nil {
		err = errNoSubagent // no log yet
	}
	return entries, last, more, sub, err
}

// errNoToolCall: the output was asked for a tool call the log does not
// know.
var errNoToolCall = errors.New("no such tool call")

// toolOutput returns the output of one tool call of the session's log at
// path (attention.TranscriptBuilder.CallOutput), from the same cached fold
// session.transcript reads.
func (c *transcriptCache) toolOutput(id, path, toolCallID string) (string, int, error) {
	var (
		out string
		cut int
	)
	found := false
	err := c.use(id, path, func(b *attention.TranscriptBuilder) error {
		out, cut, found = b.CallOutput(toolCallID)
		return nil
	})
	if err == nil && !found {
		err = errNoToolCall
	}
	return out, cut, err
}

// errNoMessage: an image was asked for at a seq where no message starts.
var errNoMessage = errors.New("no message at that seq")

// messageAt returns the text of the message that starts at seq in the
// session's log at path.
func (c *transcriptCache) messageAt(id, path string, seq int64) (string, error) {
	var (
		text  string
		found bool
	)
	err := c.use(id, path, func(b *attention.TranscriptBuilder) error {
		text, found = b.MessageAt(seq)
		return nil
	})
	if err == nil && !found {
		err = errNoMessage
	}
	return text, err
}

// subagents returns the session's subagents as its log at path has them.
func (c *transcriptCache) subagents(id, path string) ([]attention.Subagent, error) {
	out := []attention.Subagent{}
	err := c.use(id, path, func(b *attention.TranscriptBuilder) error {
		out = b.Subagents()
		return nil
	})
	return out, err
}

// outline returns what attention.Outline reads of the session's log at
// path: copies made under the entry's lock, so the markdown of the
// messages is parsed after it is released.
func (c *transcriptCache) outline(id, path string) (entries []attention.Entry, turns []attention.Turn, open *attention.Turn, err error) {
	err = c.use(id, path, func(b *attention.TranscriptBuilder) error {
		entries, turns, open = b.OutlineInput()
		return nil
	})
	return entries, turns, open, err
}

// use calls f with the session's builder, caught up with its log at path;
// a missing log calls nothing.
func (c *transcriptCache) use(id, path string, f func(*attention.TranscriptBuilder) error) error {
	ent := c.entry(id)
	ent.mu.Lock()
	defer ent.mu.Unlock()
	if err := ent.catchUp(id, path); err != nil {
		// fold again from the start, once: a replaced or broken file
		ent.reset()
		if err = ent.catchUp(id, path); err != nil {
			ent.reset()
			c.drop(id, ent)
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
	}
	return f(ent.b)
}

// entry returns the session's entry, a new one if none, evicting idle and
// least recently used entries.
func (c *transcriptCache) entry(id string) *transcriptEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if c.now != nil {
		now = c.now()
	}
	if c.m == nil {
		c.m = map[string]*transcriptEntry{}
	}
	for k, e := range c.m {
		if k != id && now.Sub(e.used) > transcriptIdle {
			delete(c.m, k)
		}
	}
	e, ok := c.m[id]
	if !ok {
		for len(c.m) >= transcriptCap {
			var oldest string
			for k, x := range c.m {
				if oldest == "" || x.used.Before(c.m[oldest].used) {
					oldest = k
				}
			}
			delete(c.m, oldest)
		}
		e = &transcriptEntry{}
		c.m[id] = e
	}
	e.used = now
	return e
}

// drop removes the session's entry if it is still ent (a newer one may
// have taken its place after an eviction).
func (c *transcriptCache) drop(id string, ent *transcriptEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m[id] == ent {
		delete(c.m, id)
	}
}

// len reports the entries held (tests).
func (c *transcriptCache) len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.m)
}

func (e *transcriptEntry) reset() { e.b, e.off, e.file = nil, 0, nil }

// catchUp folds what the log gained since the last call. An error leaves
// the entry half folded: the caller resets it.
func (e *transcriptEntry) catchUp(id, path string) error {
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	if e.b != nil && (fi.Size() < e.off || !os.SameFile(fi, e.file)) {
		return errOtherLog
	}
	if e.b == nil {
		e.b, e.off = attention.NewTranscript(id), 0
	}
	if fi.Size() == e.off {
		e.file = fi
		return nil
	}
	b := e.b
	off, err := eventlog.ReadOffset(path, e.off, 0, func(env eventlog.Envelope) error {
		if b.LastSeq > 0 && env.Seq <= b.LastSeq {
			return errOtherLog // seqs only grow within one log
		}
		b.Add(env)
		return nil
	})
	if err != nil {
		return err
	}
	e.off, e.file = off, fi
	return nil
}
