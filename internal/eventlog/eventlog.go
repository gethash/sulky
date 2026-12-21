// Package eventlog is the append-only per-session frame log (events.jsonl)
// shared by shim (writer) and daemon (reader).
package eventlog

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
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
// would glue the next frame onto it and make the log unreadable. The last
// complete line, found from the end, gives the seq; the lines before it
// are only checked, not decoded, so a corrupt log is still never
// continued silently.
func OpenWriter(path string) (*Writer, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	last, good, err := openTail(f)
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

// openTail returns the seq of f's last complete line and the byte length
// of its complete lines; what follows the last newline is a partial line.
// The last complete line is decoded, as the writer continues after it.
// Every line before it must be valid JSON: what a crash, a glued line or
// garbage leaves is not. (scan, which decodes every line, also refuses
// JSON that is no envelope; nothing sulky writes makes such a line.)
func openTail(f *os.File) (last, good int64, err error) {
	fi, err := f.Stat()
	if err != nil {
		return 0, 0, err
	}
	end, err := lastByteBefore(f, fi.Size(), '\n')
	if err != nil || end < 0 {
		return 0, 0, err // no complete line
	}
	start, err := lastByteBefore(f, end, '\n')
	if err != nil {
		return 0, 0, err
	}
	start++ // after the newline before the last line, or 0
	line := make([]byte, end+1-start)
	if _, err := f.ReadAt(line, start); err != nil {
		return 0, 0, err
	}
	var e Envelope
	if err := json.Unmarshal(line, &e); err != nil {
		return 0, 0, fmt.Errorf("eventlog: bad last line at byte %d: %w", start, err)
	}
	if err := checkLines(io.NewSectionReader(f, 0, start)); err != nil {
		return 0, 0, err
	}
	return e.Seq, end + 1, nil
}

// tailChunk is how much lastByteBefore reads at a time.
const tailChunk = 64 << 10

// lastByteBefore returns the offset of the last c in f before off, or -1.
func lastByteBefore(f *os.File, off int64, c byte) (int64, error) {
	buf := make([]byte, min(off, tailChunk))
	for off > 0 {
		n := min(off, int64(len(buf)))
		off -= n
		if _, err := f.ReadAt(buf[:n], off); err != nil {
			return -1, err
		}
		if i := bytes.LastIndexByte(buf[:n], c); i >= 0 {
			return off + int64(i), nil
		}
	}
	return -1, nil
}

// checkLines returns an error naming the first complete line of r that is
// not valid JSON, like scan. It decodes nothing and allocates only for a
// line longer than its buffer.
func checkLines(r io.Reader) error {
	br := bufio.NewReaderSize(r, checkBuf)
	var long []byte // a line longer than the buffer, gathered
	for n := 1; ; n++ {
		line, err := br.ReadSlice('\n')
		for errors.Is(err, bufio.ErrBufferFull) {
			long = append(long, line...)
			line, err = br.ReadSlice('\n')
		}
		if len(long) > 0 {
			line, long = append(long, line...), long[:0]
		}
		if len(line) > 0 && line[len(line)-1] == '\n' && !json.Valid(line) {
			return fmt.Errorf("eventlog: bad line %d", n)
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// checkBuf is checkLines' buffer: most lines fit, and it stays in cache.
const checkBuf = 64 << 10

// Append writes one frame and returns its envelope. A failed write leaves
// neither the sequence number nor the file changed. A frame that is not
// valid JSON is logged as a JSON string. The returned Frame is the frame
// as the line holds it: compact, < > & U+2028 U+2029 escaped.
func (w *Writer) Append(dir string, frame []byte) (Envelope, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	e := Envelope{Seq: w.seq + 1, TS: time.Now().UnixMilli(), Dir: dir}
	line, at := encodeLine(e, frame)
	e.Frame = line[at : len(line)-2 : len(line)-2] // without "}\n"
	if _, err := w.f.WriteAt(line, w.size); err != nil {
		_ = w.f.Truncate(w.size) // drop a partial line
		return e, err
	}
	w.seq++
	w.size += int64(len(line))
	return e, nil
}

// encodeLine returns e's log line with frame, newline included, and where
// the frame starts in it. The bytes are json.Marshal(e)'s, the frame
// compacted and escaped as Marshal does with a json.RawMessage, so every
// reader decodes the same; the frame is validated and compacted in one
// pass instead of json.Valid and Marshal's two.
func encodeLine(e Envelope, frame []byte) ([]byte, int) {
	b := make([]byte, 0, len(frame)+64)
	b = append(b, `{"seq":`...)
	b = strconv.AppendInt(b, e.Seq, 10)
	b = append(b, `,"ts":`...)
	b = strconv.AppendInt(b, e.TS, 10)
	b = append(b, `,"dir":`...)
	dir, _ := json.Marshal(e.Dir)
	b = append(b, dir...)
	b = append(b, `,"frame":`...)
	at := len(b)
	buf := bytes.NewBuffer(b)
	if err := json.Compact(buf, frame); err != nil {
		// Not JSON: logged as a string, which Marshal returns compact
		// and escaped.
		buf.Truncate(at)
		q, _ := json.Marshal(string(frame))
		buf.Write(q)
	} else if b = buf.Bytes(); bytes.ContainsAny(b[at:], "<>&") || bytes.IndexByte(b[at:], 0xE2) >= 0 {
		// Each escape grows the value by 5 bytes: sized once.
		buf = bytes.NewBuffer(make([]byte, 0, len(b)+5*escapes(b[at:])+2))
		buf.Write(b[:at])
		json.HTMLEscape(buf, b[at:])
	}
	buf.WriteString("}\n")
	return buf.Bytes(), at
}

// escapes bounds how many characters of a compact JSON value Marshal
// escapes: < > &, and U+2028 and U+2029, counted by their lead byte 0xE2
// (which other characters share; HTMLEscape leaves those as they are).
func escapes(b []byte) int {
	return bytes.Count(b, []byte{'<'}) + bytes.Count(b, []byte{'>'}) +
		bytes.Count(b, []byte{'&'}) + bytes.Count(b, []byte{0xE2})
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
