package daemon_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
)

// TestSystemLog reads the daemon's log over the API: the last lines,
// filled from the rotated sulky.log.1, capped per line and per answer,
// redacted; following it sends appended lines in batches, across a
// truncation and a replacement, until a stop or the connection's end.
// The daemon writes its own lines into the same file, so the checks look
// for the test's lines among them.
func TestSystemLog(t *testing.T) {
	e := newEnv(t)
	e.writeConfig("")
	logPath := e.layout.DaemonLog()
	if err := os.MkdirAll(filepath.Dir(logPath), 0o700); err != nil {
		t.Fatal(err)
	}
	var old []string
	for i := range 100 {
		old = append(old, fmt.Sprintf("old %02d", i))
	}
	if err := os.WriteFile(logPath+".1", []byte(strings.Join(old, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.args = []string{"--log"}
	e.startDaemon()

	appendLog := func(lines ...string) {
		t.Helper()
		f, err := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString(strings.Join(lines, "\n") + "\n"); err != nil { // one write: no daemon line in between
			t.Fatal(err)
		}
	}
	read := func(n int) api.SystemLogResult {
		t.Helper()
		var r api.SystemLogResult
		e.must(api.MSystemLog, api.SystemLogParams{Lines: n}, &r)
		return r
	}
	with := func(lines []string, prefix string) []string {
		var out []string
		for _, l := range lines {
			if strings.HasPrefix(l, prefix) {
				out = append(out, l)
			}
		}
		return out
	}

	// The current file holds only this daemon's few lines: the rest
	// comes from the generation before.
	r := read(5000)
	if r.Path != logPath || r.Truncated || len(r.Lines) < 101 || !slices.Equal(r.Lines[:100], old) {
		t.Fatalf("filled from .1: path %s, truncated %v, %d lines: %q", r.Path, r.Truncated, len(r.Lines), r.Lines[:min(len(r.Lines), 3)])
	}
	if !slices.ContainsFunc(r.Lines[100:], func(l string) bool { return strings.Contains(l, "sulky daemon ready") }) {
		t.Fatalf("the daemon's own lines are missing: %q", r.Lines[100:])
	}

	// Redaction and the line cap; then 300 numbered lines last.
	redact := map[string]string{
		`r1 level=INFO msg=start api_key=abc123 harness=claude`:                `r1 level=INFO msg=start api_key=[redacted] harness=claude`,
		`r2 msg="key sk-ant-api03-AbCdEf_12-xyz rejected"`:                     `r2 msg="key [redacted] rejected"`,
		`r3 push with ghp_ABCDEFGHIJKLMNOPQRSTuvwx1234 failed`:                 `r3 push with [redacted] failed`,
		`r4 header="Bearer eyJhbGciOi.abc.def" next=1`:                         `r4 header="Bearer [redacted]" next=1`,
		`r5 body={"token":"a b","model":"haiku"}`:                              `r5 body={"token":"[redacted]","model":"haiku"}`,
		`r6 disk-usage=12 task-runner=go monkey=banana tokens=1500 keychain=x`: `r6 disk-usage=12 task-runner=go monkey=banana tokens=1500 keychain=x`,
	}
	var lines []string
	for in := range redact {
		lines = append(lines, in)
	}
	lines = append(lines, "long "+strings.Repeat("x", 10<<10))
	for i := range 300 {
		lines = append(lines, fmt.Sprintf("line %03d", i))
	}
	appendLog(lines...)

	r = read(50)
	if len(r.Lines) != 50 {
		t.Fatalf("50 lines asked, %d sent", len(r.Lines))
	}
	if got := with(r.Lines, "line "); len(got) < 40 || got[len(got)-1] != "line 299" {
		t.Fatalf("the last 50 lines: %q", r.Lines)
	}
	if r = read(0); len(r.Lines) != 200 {
		t.Fatalf("default: %d lines", len(r.Lines))
	}
	r = read(400)
	for in, want := range redact {
		got := with(r.Lines, in[:3])
		if len(got) != 1 || got[0] != want {
			t.Errorf("redacted %q\n got  %q\n want %q", in, got, want)
		}
	}
	if got := with(r.Lines, "long "); len(got) != 1 || len(got[0]) > 4096+len("…") || !strings.HasSuffix(got[0], "…") {
		t.Errorf("long line not cut: %d bytes", len(got[0]))
	}
	if err := e.call(api.MSystemLog, api.SystemLogParams{Lines: -1}, nil); err == nil {
		t.Error("negative lines must fail")
	}

	// The first answer stays under 1 MiB: the oldest lines go first.
	var big []string
	for i := range 600 {
		big = append(big, fmt.Sprintf("big %03d %s", i, strings.Repeat("y", 3000)))
	}
	appendLog(big...)
	r = read(5000)
	total := 0
	for _, l := range r.Lines {
		total += len(l)
	}
	got := with(r.Lines, "big ")
	if !r.Truncated || total > 1<<20 || len(got) == 0 || !strings.HasPrefix(got[len(got)-1], "big 599 ") ||
		strings.HasPrefix(got[0], "big 000 ") || slices.Contains(r.Lines, "old 00") {
		t.Fatalf("1 MiB cap: truncated %v, %d bytes, %d big lines", r.Truncated, total, len(got))
	}

	// Follow: appended lines arrive in batches.
	c, err := api.Dial(e.layout.APISocket())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var fr api.SystemLogResult
	if err := c.Call(ctx, api.MSystemLog, api.SystemLogParams{Lines: 1, Follow: true}, &fr); err != nil {
		t.Fatal(err)
	}
	if fr.FollowID == "" || len(fr.Lines) != 1 {
		t.Fatalf("follow answer: %+v", fr)
	}
	var followed []string
	batches := 0
	drain := func() {
		for len(c.Notifications) > 0 {
			m := <-c.Notifications
			if m.Method != api.NSystemLogLines {
				continue
			}
			var n api.SystemLogLines
			if err := json.Unmarshal(m.Params, &n); err != nil || n.FollowID != fr.FollowID {
				t.Fatalf("notification %s: %v", m.Params, err)
			}
			if len(with(n.Lines, "f-")) > 0 {
				batches++
			}
			followed = append(followed, n.Lines...)
		}
	}
	var want []string
	for i := range 100 {
		want = append(want, fmt.Sprintf("f-%03d secret=s%d", i, i))
	}
	appendLog(want...)
	e.eventually(10*time.Second, "followed lines", func() bool {
		drain()
		return len(with(followed, "f-")) == 100
	})
	got = with(followed, "f-")
	if got[0] != "f-000 secret=[redacted]" || got[99] != "f-099 secret=[redacted]" || !slices.IsSorted(got) {
		t.Fatalf("followed: %q … %q", got[0], got[len(got)-1])
	}
	if batches >= 10 {
		t.Errorf("100 lines written at once came in %d notifications", batches)
	}

	// Truncated, then replaced: read again from the start.
	if err := os.Truncate(logPath, 0); err != nil {
		t.Fatal(err)
	}
	appendLog("after truncate")
	e.eventually(10*time.Second, "line after truncate", func() bool {
		drain()
		return slices.Contains(followed, "after truncate")
	})
	tmp := logPath + ".new"
	if err := os.WriteFile(tmp, []byte("replaced file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, logPath); err != nil {
		t.Fatal(err)
	}
	e.eventually(10*time.Second, "line of the replaced file", func() bool {
		drain()
		return slices.Contains(followed, "replaced file")
	})

	// Stop ends the follow: once its goroutine is gone the id is unknown.
	stopped := func(id string) func() bool {
		return func() bool {
			err := e.call(api.MSystemLogStop, api.SystemLogStopParams{FollowID: id}, nil)
			var ae *api.Error
			return errors.As(err, &ae) && ae.Code == api.CodeNotFound
		}
	}
	if err := c.Call(ctx, api.MSystemLogStop, api.SystemLogStopParams{FollowID: fr.FollowID}, nil); err != nil {
		t.Fatal(err)
	}
	e.eventually(5*time.Second, "follow ended after stop", stopped(fr.FollowID))

	// So does the connection's end.
	c2, err := api.Dial(e.layout.APISocket())
	if err != nil {
		t.Fatal(err)
	}
	var fr2 api.SystemLogResult
	if err := c2.Call(ctx, api.MSystemLog, api.SystemLogParams{Follow: true}, &fr2); err != nil {
		t.Fatal(err)
	}
	// Any connection that knows the id can stop it.
	if err := e.call(api.MSystemLogStop, api.SystemLogStopParams{FollowID: fr2.FollowID}, nil); err != nil {
		t.Fatalf("stop from another connection: %v", err)
	}
	e.eventually(5*time.Second, "second follow ended", stopped(fr2.FollowID))
	if err := c2.Call(ctx, api.MSystemLog, api.SystemLogParams{Follow: true}, &fr2); err != nil {
		t.Fatal(err)
	}
	c2.Close()
	e.eventually(5*time.Second, "follow ended with its connection", stopped(fr2.FollowID))

	// A daemon started without --log has no file to show.
	e.stopDaemon()
	e.args = nil
	e.startDaemon()
	err = e.call(api.MSystemLog, api.SystemLogParams{}, nil)
	if err == nil || !strings.Contains(err.Error(), "started without --log") {
		t.Fatalf("without --log: %v", err)
	}
}
