package eventlog

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func seqs(t *testing.T, path string, after int64) []int64 {
	t.Helper()
	var out []int64
	if err := Read(path, after, func(e Envelope) error { out = append(out, e.Seq); return nil }); err != nil {
		t.Fatalf("read: %v", err)
	}
	return out
}

func TestWriterContinuesAfterLastSeq(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	w, err := OpenWriter(path)
	if err != nil {
		t.Fatal(err)
	}
	w.Append(DirIn, []byte(`{"a":1}`))
	w.Append(DirOut, []byte(`not json`)) // stored as a JSON string
	w.Close()

	w, err = OpenWriter(path)
	if err != nil {
		t.Fatal(err)
	}
	e, _ := w.AppendSys(Sys{Event: SysStarted, PID: 7})
	w.Close()
	if e.Seq != 3 {
		t.Fatalf("seq after reopen: %d", e.Seq)
	}
	if got := seqs(t, path, 1); len(got) != 2 || got[0] != 2 || got[1] != 3 {
		t.Fatalf("read after 1: %v", got)
	}
	var sys []Sys
	Read(path, 0, func(e Envelope) error {
		if s, ok := ParseSys(e.Frame); ok && e.Dir == DirSys {
			sys = append(sys, s)
		}
		return nil
	})
	if len(sys) != 1 || sys[0].Event != SysStarted || sys[0].PID != 7 {
		t.Fatalf("sys: %+v", sys)
	}
}

// A crash mid-write leaves a partial last line. Reading ignores it; the
// next writer must cut it off, or its first line is glued onto the partial
// one and the log is unreadable from then on.
func TestWriterRepairsTruncatedLastLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	w, _ := OpenWriter(path)
	w.Append(DirIn, []byte(`{"a":1}`))
	w.Append(DirIn, []byte(`{"a":2}`))
	w.Close()
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(`{"seq":3,"ts":17,"dir":"in","fra`)
	f.Close()

	if got := seqs(t, path, 0); len(got) != 2 {
		t.Fatalf("partial line must be ignored: %v", got)
	}
	w, err := OpenWriter(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Append(DirIn, []byte(`{"a":3}`)); err != nil {
		t.Fatal(err)
	}
	w.Close()
	if got := seqs(t, path, 0); len(got) != 3 || got[2] != 3 {
		t.Fatalf("after repair: %v", got)
	}
}

func TestFailedAppendKeepsSeq(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	w, _ := OpenWriter(path)
	w.Append(DirIn, []byte(`{"a":1}`))
	w.f.Close() // every further write fails
	if _, err := w.Append(DirIn, []byte(`{"a":2}`)); err == nil {
		t.Fatal("append on a closed file must fail")
	}
	if w.Seq() != 1 {
		t.Fatalf("seq advanced on a failed write: %d", w.Seq())
	}
}

func TestBadLineInTheMiddleIsAnError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	os.WriteFile(path, []byte("{\"seq\":1,\"dir\":\"in\",\"frame\":{}}\ngarbage\n{\"seq\":3,\"dir\":\"in\",\"frame\":{}}\n"), 0o600)
	err := Read(path, 0, func(Envelope) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Fatalf("want an error naming line 2, got %v", err)
	}
	if _, err := OpenWriter(path); err == nil {
		t.Fatal("a corrupt log must not be continued silently")
	}
}

// ReadFrom never panics, whatever is in the file.
func FuzzReadFrom(f *testing.F) {
	f.Add([]byte("{\"seq\":1,\"dir\":\"in\",\"frame\":{}}\n{\"seq\":2,\"dir\":\"out\",\"frame\":\"x\"}\n"))
	f.Add([]byte("{\"seq\":1}\n{\"seq\":"))
	f.Add([]byte("garbage\n"))
	f.Add([]byte(""))
	f.Fuzz(func(t *testing.T, data []byte) {
		_ = ReadFrom(strings.NewReader(string(data)), -1<<62, func(Envelope) error { return nil })
	})
}

// ReadOffset continues where the last call stopped, ignores a partial last
// line until it is whole, and reads lines longer than its buffer (sized to
// what follows the offset) whole.
func TestReadOffsetCatchesUp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	w, _ := OpenWriter(path)
	defer w.Close()
	w.Append(DirIn, []byte(`{"a":1}`))
	var got []int64
	collect := func(e Envelope) error { got = append(got, e.Seq); return nil }
	off, err := ReadOffset(path, 0, 0, collect)
	if err != nil {
		t.Fatal(err)
	}
	big := `{"t":"` + strings.Repeat("x", 3<<20) + `"}` // over the largest buffer
	w.Append(DirIn, []byte(big))
	w.Append(DirIn, []byte(`{"a":3}`))
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(`{"seq":4,"dir":"in"`) // a write in progress
	f.Close()
	if off, err = ReadOffset(path, off, 0, collect); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(path); off != fi.Size()-int64(len(`{"seq":4,"dir":"in"`)) {
		t.Fatalf("offset %d stops before the partial line", off)
	}
	if len(got) != 3 || got[0] != 1 || got[1] != 2 || got[2] != 3 {
		t.Fatalf("seqs: %v", got)
	}
	if off2, err := ReadOffset(path, off, 0, collect); err != nil || off2 != off || len(got) != 3 {
		t.Fatalf("nothing new: off %d/%d err %v seqs %v", off2, off, err, got)
	}
}

// marshalLine is how Append encoded a line before it encoded in one pass:
// the line every reader, and every older daemon, knows.
func marshalLine(e Envelope, frame []byte) []byte {
	if !json.Valid(frame) {
		frame, _ = json.Marshal(string(frame))
	}
	e.Frame = append(json.RawMessage(nil), frame...)
	line, _ := json.Marshal(e)
	return append(line, '\n')
}

// appendFrames are frames of every shape the log meets: JSON with and
// without whitespace, with what Marshal escapes (< > & U+2028 U+2029, and
// 0xE2 characters it leaves alone), invalid UTF-8, and frames that are
// not JSON at all and get wrapped as strings.
var appendFrames = []string{
	`{"a":1}`,
	" {\n\t\"a\" : [ 1 , 2.5e3 , true , null ] ,\r\n \"b\" : { } } \n",
	`{"jsonrpc":"2.0","id":7,"method":"session/prompt","params":{"prompt":[{"type":"text","text":"if a < b && c > d { x &= 1 }"}]}}`,
	`{"t":"line sep para – “quoted” €"}`,
	"{\"t\":\"raw \xe2\x80\xa8 and \xe2\x80\xa9 and \xe2\x82\xac\"}",
	"{\"t\":\"bad utf8 \xff\xfe \xe2\x80\"}",
	`{"t":"escaped < already \\ \" \/ \n"}`,
	`"just a string"`,
	`12345`,
	`null`,
	`[]`,
	``,
	` `,
	`not json`,
	`{"a":1`,
	`{"a":1} trailing`,
	"control \x00\x01\x1f chars < & >",
	"bad utf8 \xff \xe2\x80\xa8 outside json",
	`{"seq":99,"frame":"a line that looks like an envelope"}`,
	`{"t":"` + strings.Repeat("<&> x", 30000) + `"}`,
	`{"t":"` + strings.Repeat("y", 200000) + `"}`,
}

// Append writes the bytes Marshal wrote, for every frame and direction:
// events.jsonl only grows, it never changes its form.
func TestAppendMatchesMarshal(t *testing.T) {
	for _, dir := range []string{DirIn, DirOut, DirSys, "odd\"<dir>"} {
		for i, frame := range appendFrames {
			e := Envelope{Seq: int64(i + 1), TS: 1734567890123, Dir: dir}
			got, at := encodeLine(e, []byte(frame))
			want := marshalLine(e, []byte(frame))
			if !bytes.Equal(got, want) {
				t.Fatalf("frame %d (%s): line differs\n got %q\nwant %q", i, dir, trim(got), trim(want))
			}
			var back Envelope
			if err := json.Unmarshal(want, &back); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got[at:len(got)-2], back.Frame) {
				t.Fatalf("frame %d: frame offset %d is wrong", i, at)
			}
		}
	}
}

func trim(b []byte) []byte {
	if len(b) > 300 {
		return b[:300]
	}
	return b
}

// Through the writer: the file holds the old bytes, and the returned
// envelope's frame is the logged one.
func TestAppendWritesMarshalBytes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	w, err := OpenWriter(path)
	if err != nil {
		t.Fatal(err)
	}
	var want []byte
	for _, frame := range appendFrames {
		e, err := w.Append(DirIn, []byte(frame))
		if err != nil {
			t.Fatal(err)
		}
		line := marshalLine(Envelope{Seq: e.Seq, TS: e.TS, Dir: DirIn}, []byte(frame))
		want = append(want, line...)
		var back Envelope
		_ = json.Unmarshal(line, &back)
		if !bytes.Equal(e.Frame, back.Frame) {
			t.Fatalf("seq %d: returned frame %q, logged %q", e.Seq, trim(e.Frame), trim(back.Frame))
		}
	}
	w.Close()
	got, _ := os.ReadFile(path)
	if !bytes.Equal(got, want) {
		t.Fatal("the file differs from what Marshal wrote")
	}
}

func FuzzAppendMatchesMarshal(f *testing.F) {
	for _, frame := range appendFrames {
		f.Add([]byte(frame))
	}
	f.Fuzz(func(t *testing.T, frame []byte) {
		e := Envelope{Seq: 3, TS: 4, Dir: DirOut}
		if got, _ := encodeLine(e, frame); !bytes.Equal(got, marshalLine(e, frame)) {
			t.Fatalf("got %q\nwant %q", got, marshalLine(e, frame))
		}
	})
}

// openState is what OpenWriter made of a file: the seq it continues
// after, and the file's content once opened (any partial line cut off).
func openState(t *testing.T, content []byte) (int64, []byte, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "events.jsonl")
	if content != nil {
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	w, err := OpenWriter(path)
	if err != nil {
		return 0, nil, err
	}
	seq := w.Seq()
	w.Close()
	b, _ := os.ReadFile(path)
	return seq, b, nil
}

// scanState is what the forward scan OpenWriter used before reading from
// the end makes of the same content.
func scanState(content []byte) (int64, []byte, error) {
	last, good, err := scan(bytes.NewReader(content), 0, func(Envelope) error { return nil })
	if err != nil {
		return 0, nil, err
	}
	return last, content[:good], nil
}

// OpenWriter reads the log from its end and repairs it exactly as the
// forward scan did: the same seq, the same cut, the same refusals. A
// corrupt log is the worst outcome a session can have.
func TestOpenWriterRepairs(t *testing.T) {
	line := func(seq int, frame string) string {
		return string(marshalLine(Envelope{Seq: int64(seq), TS: 1, Dir: DirIn}, []byte(frame)))
	}
	huge := line(2, `{"t":"`+strings.Repeat("z", 3*tailChunk+17)+`"}`)
	hugeNL := line(3, `{"t":"`+strings.Repeat("\\n", 2*tailChunk)+`"}`)
	cases := []struct {
		name    string
		content string
		bad     bool
	}{
		{"empty", "", false},
		{"one line", line(1, `{}`), false},
		{"one partial line", `{"seq":1,"ts":1,"dir":"in","fra`, false},
		{"only a newline", "\n", true},
		{"partial after one line", line(1, `{}`) + `{"seq":2,"ts"`, false},
		{"partial newline-free tail over many chunks", line(1, `{}`) + strings.Repeat("p", 5*tailChunk+3), false},
		{"several lines", line(1, `{}`) + line(2, `{"a":2}`) + line(3, `"x"`), false},
		{"seq gaps keep the last", line(5, `{}`) + line(9, `{}`), false},
		{"a huge last line", line(1, `{}`) + huge, false},
		{"a huge line, then partial", line(1, `{}`) + huge + `{"seq":3,`, false},
		{"a huge first line", huge + line(3, `{}`), false},
		{"escaped newlines in a huge line", line(1, `{}`) + hugeNL, false},
		{"a huge partial line", line(1, `{}`) + huge[:len(huge)-1], false},
		{"blank last line", line(1, `{}`) + "\n", true},
		{"garbage last line", line(1, `{}`) + "garbage\n", true},
		{"garbage in the middle", line(1, `{}`) + "garbage\n" + line(3, `{}`), true},
		{"garbage first", "garbage\n" + line(2, `{}`), true},
		{"a blank line in the middle", line(1, `{}`) + "\n" + line(2, `{}`), true},
		{"crlf lines", strings.ReplaceAll(line(1, `{}`)+line(2, `{}`), "\n", "\r\n"), false},
		{"a last line that is JSON but no envelope", line(1, `{}`) + "[1,2]\n", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			wantSeq, wantContent, wantErr := scanState([]byte(c.content))
			seq, content, err := openState(t, []byte(c.content))
			if (err != nil) != c.bad || (wantErr != nil) != c.bad {
				t.Fatalf("error: got %v, the forward scan %v, want bad=%v", err, wantErr, c.bad)
			}
			if c.bad {
				return
			}
			if seq != wantSeq || !bytes.Equal(content, wantContent) {
				t.Fatalf("got seq %d and %d bytes, the forward scan seq %d and %d bytes", seq, len(content), wantSeq, len(wantContent))
			}
		})
	}
}

// A log OpenWriter refuses is left as it was: nothing cut, nothing added.
func TestOpenWriterLeavesACorruptLogAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	content := "{\"seq\":1,\"dir\":\"in\",\"frame\":{}}\ngarbage\n{\"seq\":3,\"dir\":\"in\",\"frame\":{}}\n{\"seq\":4,"
	os.WriteFile(path, []byte(content), 0o600)
	if _, err := OpenWriter(path); err == nil {
		t.Fatal("a corrupt log must not be continued")
	}
	if b, _ := os.ReadFile(path); string(b) != content {
		t.Fatalf("a refused log was changed: %q", b)
	}
}

// The repair holds over generations of writers that each crash mid-line:
// every frame written stays readable, in order, without gaps.
func TestWriterCrashGenerations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	var want int64
	for gen := 0; gen < 20; gen++ {
		w, err := OpenWriter(path)
		if err != nil {
			t.Fatal(err)
		}
		if w.Seq() != want {
			t.Fatalf("generation %d continues after %d, want %d", gen, w.Seq(), want)
		}
		for i := 0; i <= gen%4; i++ {
			frame := `{"gen":` + strconv.Itoa(gen) + `,"pad":"` + strings.Repeat("q", gen*gen*997) + `"}`
			if _, err := w.Append(DirIn, []byte(frame)); err != nil {
				t.Fatal(err)
			}
			want++
		}
		w.Close()
		// The crash: half of a line, of varying length.
		f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
		f.WriteString(`{"seq":` + strconv.FormatInt(want+1, 10) + `,"ts":1,"dir":"in","frame":{"x":"` + strings.Repeat("r", gen*7919))
		f.Close()
	}
	var got []int64
	if err := Read(path, 0, func(e Envelope) error { got = append(got, e.Seq); return nil }); err != nil {
		t.Fatal(err)
	}
	for i, s := range got {
		if s != int64(i+1) {
			t.Fatalf("seqs %v", got)
		}
	}
	if int64(len(got)) != want {
		t.Fatalf("%d envelopes, want %d", len(got), want)
	}
}

// The bench log: about 7 MB of session frames, the size the review measured.
func benchLog(b *testing.B) string {
	path := filepath.Join(b.TempDir(), "events.jsonl")
	w, _ := OpenWriter(path)
	chunk := `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"some words <b> & more"}}}}`
	tool := `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s","update":{"sessionUpdate":"tool_call_update","toolCallId":"t","content":[{"type":"content","content":{"type":"text","text":"` + strings.Repeat("output line\\n", 800) + `"}}]}}}`
	for i := 0; i < 2000; i++ {
		for j := 0; j < 10; j++ {
			w.Append(DirIn, []byte(chunk))
		}
		w.Append(DirIn, []byte(tool))
	}
	w.Close()
	return path
}

func BenchmarkOpenWriter(b *testing.B) {
	path := benchLog(b)
	fi, _ := os.Stat(path)
	b.SetBytes(fi.Size())
	b.ReportAllocs()
	for b.Loop() {
		w, err := OpenWriter(path)
		if err != nil {
			b.Fatal(err)
		}
		w.Close()
	}
}

func BenchmarkAppend100K(b *testing.B) {
	frame := []byte(`{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"tool_call_update","content":"` + strings.Repeat("a <b> & c ", 10000) + `"}}}`)
	path := filepath.Join(b.TempDir(), "events.jsonl")
	w, _ := OpenWriter(path)
	defer w.Close()
	b.SetBytes(int64(len(frame)))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := w.Append(DirIn, frame); err != nil {
			b.Fatal(err)
		}
	}
}

// benchFrames are 100 KB frames: plain text, code with a few characters
// Marshal escapes, and dense markup.
var benchFrames = map[string][]byte{
	"plain":  []byte(`{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"tool_call_update","content":"` + strings.Repeat("output line\\n", 8500) + `"}}}`),
	"code":   []byte(`{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"tool_call_update","content":"` + strings.Repeat("for i := 0; i < n && ok; i++ {\\n", 3300) + `"}}}`),
	"markup": []byte(`{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"tool_call_update","content":"` + strings.Repeat("a <b> & c ", 10000) + `"}}}`),
}

func BenchmarkEncodeLine(b *testing.B) {
	e := Envelope{Seq: 123456, TS: 1734567890123, Dir: DirIn}
	for _, name := range []string{"plain", "code", "markup"} {
		frame := benchFrames[name]
		b.Run(name+"/marshal", func(b *testing.B) {
			b.SetBytes(int64(len(frame)))
			b.ReportAllocs()
			for b.Loop() {
				marshalLine(e, frame)
			}
		})
		b.Run(name+"/onepass", func(b *testing.B) {
			b.SetBytes(int64(len(frame)))
			b.ReportAllocs()
			for b.Loop() {
				encodeLine(e, frame)
			}
		})
	}
}

// Whatever the file holds, OpenWriter continues where the forward scan
// did and refuses only what it refused. The one difference: a line before
// the last that is valid JSON but no envelope, which nothing writes, is
// let through.
func FuzzOpenWriterMatchesScan(f *testing.F) {
	line := func(seq int, frame string) string {
		return string(marshalLine(Envelope{Seq: int64(seq), TS: 1, Dir: DirIn}, []byte(frame)))
	}
	f.Add([]byte(line(1, `{}`) + line(2, `"x"`) + `{"seq":3,`))
	f.Add([]byte(line(1, `{}`) + "garbage\n" + line(3, `{}`)))
	f.Add([]byte("\n\n"))
	f.Add([]byte(""))
	f.Add([]byte(`{"seq":1}` + "\r\n" + `{"seq":2}`))
	f.Fuzz(func(t *testing.T, content []byte) {
		seq, got, err := openState(t, content)
		wantSeq, want, werr := scanState(content)
		switch {
		case werr == nil && (err != nil || seq != wantSeq || !bytes.Equal(got, want)):
			t.Fatalf("got seq %d, %d bytes, %v; the scan seq %d, %d bytes", seq, len(got), err, wantSeq, len(want))
		case err != nil && werr == nil:
			t.Fatalf("refused what the scan took: %v", err)
		case err == nil && werr != nil:
			// Only for a line of JSON that is no envelope before the last.
			for _, l := range bytes.Split(content[:bytes.LastIndexByte(content, '\n')+1], []byte("\n")) {
				if len(l) > 0 && !json.Valid(l) {
					t.Fatalf("took a log the scan refused (%v)", werr)
				}
			}
		}
	})
}
