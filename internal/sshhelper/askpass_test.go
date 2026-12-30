package sshhelper

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/testenv"
)

const testToken = "t0ken"

// fakeApp is the app's side of the askpass socket: it takes one question
// and hands it to the test, which answers through the connection.
type fakeApp struct {
	path string
	asks chan asked
}

type asked struct {
	req  AskRequest
	conn net.Conn
}

func newFakeApp(t *testing.T) *fakeApp {
	t.Helper()
	path := filepath.Join(testenv.Home(t), "askpass.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	app := &fakeApp{path: path, asks: make(chan asked, 1)}
	var mu sync.Mutex
	var conns []net.Conn
	t.Cleanup(func() {
		ln.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range conns {
			c.Close()
		}
	})
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, conn)
			mu.Unlock()
			line, err := bufio.NewReader(conn).ReadBytes('\n')
			var req AskRequest
			if err != nil || json.Unmarshal(line, &req) != nil {
				// The test sees the zero request and fails on it.
				req = AskRequest{}
			}
			app.asks <- asked{req, conn}
		}
	}()
	return app
}

// next is the next question, or a failure after a while.
func (f *fakeApp) next(t *testing.T) asked {
	t.Helper()
	select {
	case a := <-f.asks:
		return a
	case <-time.After(5 * time.Second):
		t.Fatal("no question reached the app")
		return asked{}
	}
}

type result struct {
	code           int
	stdout, stderr string
}

func runAskpass(a Askpass) <-chan result {
	ch := make(chan result, 1)
	go func() {
		var out, errb bytes.Buffer
		code := a.Run(&out, &errb)
		ch <- result{code, out.String(), errb.String()}
	}()
	return ch
}

func waitResult(t *testing.T, ch <-chan result) result {
	t.Helper()
	select {
	case r := <-ch:
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("the askpass still waits")
		return result{}
	}
}

func TestAskpassAnswers(t *testing.T) {
	for _, tc := range []struct {
		name   string
		reply  string // written as is, then the connection closes
		code   int
		stdout string
	}{
		{"yes", `{"answer":"yes"}` + "\n", 0, "yes\n"},
		{"yes without newline", `{"answer":"yes"}`, 0, "yes\n"},
		{"empty is no", `{"answer":""}` + "\n", 1, ""},
		{"a secret is refused", `{"answer":"hunter2"}` + "\n", 1, ""},
		{"Yes is not yes", `{"answer":"Yes"}` + "\n", 1, ""},
		{"not JSON", "yes\n", 1, ""},
		{"closed without answer", "", 1, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := newFakeApp(t)
			prompt := "The authenticity of host 'devbox' can't be established.\nAre you sure you want to continue connecting (yes/no/[fingerprint])? "
			ch := runAskpass(Askpass{Socket: app.path, Token: testToken, Prompt: prompt, Hint: "confirm"})
			q := app.next(t)
			if q.req != (AskRequest{Token: testToken, Prompt: prompt, Hint: "confirm"}) {
				t.Errorf("the app got %+v", q.req)
			}
			q.conn.Write([]byte(tc.reply))
			q.conn.Close()
			r := waitResult(t, ch)
			if r.code != tc.code || r.stdout != tc.stdout {
				t.Errorf("got status %d, stdout %q; want %d, %q (stderr %q)", r.code, r.stdout, tc.code, tc.stdout, r.stderr)
			}
			if strings.Contains(r.stderr, "hunter2") {
				t.Errorf("stderr repeats the answer: %q", r.stderr)
			}
		})
	}
}

func TestAskpassEnv(t *testing.T) {
	env := func(m map[string]string) func(string) string {
		return func(k string) string { return m[k] }
	}
	for _, tc := range []struct {
		name string
		env  map[string]string
	}{
		{"no socket", map[string]string{EnvToken: testToken}},
		{"no token", map[string]string{EnvSocket: "/tmp/x.sock"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := AskpassFromEnv("p", env(tc.env)); err == nil {
				t.Error("no error")
			}
		})
	}
	a, err := AskpassFromEnv("p", env(map[string]string{EnvSocket: "/s", EnvToken: testToken, EnvHint: "none"}))
	if err != nil || a.Socket != "/s" || a.Token != testToken || a.Prompt != "p" || a.Hint != "none" {
		t.Errorf("got %+v, %v", a, err)
	}
}

func TestAskpassNoApp(t *testing.T) {
	r := waitResult(t, runAskpass(Askpass{Socket: filepath.Join(testenv.Home(t), "none.sock"), Token: testToken, Prompt: "p"}))
	if r.code != 1 || r.stdout != "" || r.stderr == "" {
		t.Errorf("got %+v", r)
	}
}

// A notice (FIDO presence) waits until the app closes it, then ends without
// a word on stdout.
func TestAskpassNoticeWaitsForClose(t *testing.T) {
	app := newFakeApp(t)
	ch := runAskpass(Askpass{Socket: app.path, Token: testToken, Prompt: "Confirm user presence for key ED25519-SK SHA256:abc", Hint: HintNone})
	q := app.next(t)
	select {
	case r := <-ch:
		t.Fatalf("the notice ended while the app held it: %+v", r)
	default:
	}
	q.conn.Close()
	if r := waitResult(t, ch); r.code != 0 || r.stdout != "" {
		t.Errorf("got %+v, want status 0 and no stdout", r)
	}
}

// ssh ends a notice with SIGTERM once the key was touched.
func TestAskpassNoticeStops(t *testing.T) {
	app := newFakeApp(t)
	stop := make(chan os.Signal, 1)
	ch := runAskpass(Askpass{Socket: app.path, Token: testToken, Prompt: "Confirm user presence", Hint: HintNone, Stop: stop})
	app.next(t)
	stop <- syscall.SIGTERM
	if r := waitResult(t, ch); r.code != 0 || r.stdout != "" {
		t.Errorf("got %+v, want status 0 and no stdout", r)
	}
}

func TestAskpassGivesUp(t *testing.T) {
	t.Run("timeout", func(t *testing.T) {
		app := newFakeApp(t)
		ch := runAskpass(Askpass{Socket: app.path, Token: testToken, Prompt: "p", Timeout: 100 * time.Millisecond})
		app.next(t)
		if r := waitResult(t, ch); r.code != 1 || r.stdout != "" {
			t.Errorf("got %+v", r)
		}
	})
	t.Run("ssh gone", func(t *testing.T) {
		app := newFakeApp(t)
		var orphaned atomic.Bool
		ch := runAskpass(Askpass{Socket: app.path, Token: testToken, Prompt: "p", Hint: HintNone,
			Orphaned: orphaned.Load, Poll: 10 * time.Millisecond})
		app.next(t)
		orphaned.Store(true)
		if r := waitResult(t, ch); r.code != 1 || r.stdout != "" {
			t.Errorf("got %+v", r)
		}
	})
}

// The real process as ssh runs it: environment in, exactly "yes\n" out.
func TestAskpassProcess(t *testing.T) {
	app := newFakeApp(t)
	cmd := helper(t, "askpass", []string{EnvSocket + "=" + app.path, EnvToken + "=" + testToken, EnvHint + "="}, "Are you sure (yes/no/[fingerprint])? ")
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	q := app.next(t)
	q.conn.Write([]byte(`{"answer":"yes"}` + "\n"))
	if code := exitCode(t, cmd.Wait()); code != 0 || out.String() != "yes\n" {
		t.Errorf("got status %d, stdout %q", code, out.String())
	}

	cmd = helper(t, "askpass", []string{EnvSocket + "=", EnvToken + "="}, "p")
	out.Reset()
	cmd.Stdout = &out
	if code := exitCode(t, cmd.Run()); code != 1 || out.Len() != 0 {
		t.Errorf("without the environment: status %d, stdout %q", code, out.String())
	}
}
