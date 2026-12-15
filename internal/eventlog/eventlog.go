// Package eventlog is the append-only per-session frame log (events.jsonl)
// shared by shim (writer) and daemon (reader).
package eventlog

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"
)

// Directions.
const (
	DirIn  = "in"  // from agent
	DirOut = "out" // to agent
	DirSys = "sys" // shim lifecycle
)

// Sys event names.
const (
	SysStarted            = "started"
	SysTerminateRequested = "terminate_requested"
	SysHarnessExit        = "harness_exit"
	SysStartWarnings      = "start_warnings"
	// SysPromptFollows says that sulky sends a first prompt once the
	// handshake is done: the session stays starting until it goes out.
	// SysPromptDropped withdraws it (the prompt was refused or lost).
	SysPromptFollows = "prompt_follows"
	SysPromptDropped = "prompt_dropped"
	SysFrameDropped  = "frame_dropped" // a harness frame over the size limit
	// SysForked ends the part of a forked session's log that the daemon
	// copied from the source session (From) before the shim started.
	SysForked = "forked"
)

// Envelope is one logged frame.
type Envelope struct {
	Seq   int64           `json:"seq"`
	TS    int64           `json:"ts"` // unix millis
	Dir   string          `json:"dir"`
	Frame json.RawMessage `json:"frame"`
}

// Sys is the frame payload of DirSys envelopes.
type Sys struct {
	Event string `json:"event"`
	PID   int    `json:"pid,omitempty"`
	// Started records only: the shim's sulky version and
	// socket protocol. Older shims leave both out and speak protocol 1.
	Shim     string `json:"shim,omitempty"`
	Protocol int    `json:"protocol,omitempty"`
	Code     *int   `json:"code,omitempty"`
	Error    string `json:"error,omitempty"`
	From     string `json:"from,omitempty"` // forked: the source session
	// Forked records only: the models the source's account could use
	// (acp.UsableModels). Codex answers session/fork without that list.
	Usable   []string `json:"usable,omitempty"`
	Warnings []string `json:"warnings,omitempty"` // start_warnings: handshake and launch notes
}

// Writer appends envelopes with increasing sequence numbers.
type Writer struct {
	mu   sync.Mutex
	f    *os.File
	seq  int64
	size int64 // bytes of complete lines in the file
}

// OpenWriter opens (or creates) path and continues after its last seq.
// A partial last line (a crash mid-write) is cut off first: appending to it
// would glue the next frame onto it and make the log unreadable.
func OpenWriter(path string) (*Writer, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	last, good, err := scan(f, 0, func(e Envelope) error { return nil })
	if err == nil {
		err = f.Truncate(good)
	}
	if err == nil {
		_, err = f.Seek(good, io.SeekStart)
	}
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &Writer{f: f, seq: last, size: good}, nil
}

// Append writes one frame and returns its envelope. A failed write leaves
// neither the sequence number nor the file changed.
func (w *Writer) Append(dir string, frame []byte) (Envelope, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !json.Valid(frame) {
		q, _ := json.Marshal(string(frame))
		frame = q
	}
	e := Envelope{Seq: w.seq + 1, TS: time.Now().UnixMilli(), Dir: dir, Frame: append(json.RawMessage(nil), frame...)}
	line, err := json.Marshal(e)
	if err != nil {
		return e, err
	}
	line = append(line, '\n')
	if _, err := w.f.WriteAt(line, w.size); err != nil {
		_ = w.f.Truncate(w.size) // drop a partial line
		return e, err
	}
	w.seq++
	w.size += int64(len(line))
	return e, nil
}

// AppendSys writes a lifecycle event.
func (w *Writer) AppendSys(s Sys) (Envelope, error) {
	b, _ := json.Marshal(s)
	return w.Append(DirSys, b)
}

// Seq returns the last written sequence number.
func (w *Writer) Seq() int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.seq
}

func (w *Writer) Close() error { return w.f.Close() }

// Read calls fn for every envelope with Seq > after. A truncated last line
// (crash mid-write) is ignored; a broken line before it is an error.
func Read(path string, after int64, fn func(Envelope) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return ReadFrom(f, after, fn)
}

// ReadOffset is Read starting at byte offset off, which must be the end of
// a complete line (0, or what an earlier call returned). It returns the
// offset after the last complete line, so a reader can catch up later
// without reading the file again.
func ReadOffset(path string, off, after int64, fn func(Envelope) error) (int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return off, err
	}
	defer f.Close()
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return off, err
	}
	_, good, err := scanEach(f, readBuf(f, off), after, func(e Envelope, _ int64) error { return fn(e) })
	return off + good, err
}

// ReadOffsetEach is ReadOffset that also gives fn the byte offset right
// after each envelope's line, so a reader can stop at a line of its
// choosing and continue there later.
func ReadOffsetEach(path string, off, after int64, fn func(e Envelope, end int64) error) (int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return off, err
	}
	defer f.Close()
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return off, err
	}
	_, good, err := scanEach(f, readBuf(f, off), after, func(e Envelope, end int64) error { return fn(e, off+end) })
	return off + good, err
}

// readBuf sizes the read buffer to what follows off: a reader that catches
// up reads a few KB, and a fresh 1 MB buffer per call (zeroed, often
// faulted in from the OS) would cost more than the read itself.
func readBuf(f *os.File, off int64) int {
	fi, err := f.Stat()
	if err != nil {
		return maxBuf
	}
	return int(max(min(fi.Size()-off+1, maxBuf), 4096))
}

// maxBuf is the read buffer for whole logs. Longer lines still read whole.
const maxBuf = 1 << 20

// ReadFrom is Read on an open reader.
func ReadFrom(r io.Reader, after int64, fn func(Envelope) error) error {
	_, _, err := scan(r, after, fn)
	return err
}

// scan reads complete lines, calls fn for those with Seq > after and
// returns the last seq seen and the byte length of the complete lines.
func scan(r io.Reader, after int64, fn func(Envelope) error) (last, good int64, err error) {
	return scanEach(r, maxBuf, after, func(e Envelope, _ int64) error { return fn(e) })
}

// scanEach is scan with the byte offset after each line, relative to r's
// start, reading through a buffer of size bytes.
func scanEach(r io.Reader, size int, after int64, fn func(Envelope, int64) error) (last, good int64, err error) {
	br := bufio.NewReaderSize(r, size)
	for n := 1; ; n++ {
		line, rerr := br.ReadBytes('\n')
		if len(line) > 0 && line[len(line)-1] == '\n' {
			var e Envelope
			if jerr := json.Unmarshal(line, &e); jerr != nil {
				return last, good, fmt.Errorf("eventlog: bad line %d: %w", n, jerr)
			}
			good += int64(len(line))
			last = e.Seq
			if e.Seq > after {
				if ferr := fn(e, good); ferr != nil {
					return last, good, ferr
				}
			}
		}
		if errors.Is(rerr, io.EOF) {
			return last, good, nil
		}
		if rerr != nil {
			return last, good, rerr
		}
	}
}

// ParseSys decodes a sys frame.
func ParseSys(frame json.RawMessage) (Sys, bool) {
	var s Sys
	if err := json.Unmarshal(frame, &s); err != nil || s.Event == "" {
		return s, false
	}
	return s, true
}
