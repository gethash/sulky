package eventlog

import (
	"os"
	"path/filepath"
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
