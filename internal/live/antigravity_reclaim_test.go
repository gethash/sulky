//go:build live

package live

import (
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
)

// TestAntigravityReclaimWhileOpen (hand test, Antigravity: reclaim while the
// person's own agy still has the conversation open; LIVE_LONG=1, up to about
// 8 minutes): after a handoff the test opens the conversation with the
// resume command in a pseudo-terminal, as the person would, and reclaims
// the session while that agy is still up. agy has no lock (docs/spikes/
// antigravity.md: a prompt sent over ACP while a second agy has the
// conversation got no answer until that agy ended), so the test records
// what the reclaim does and whether a prompt sent meanwhile is answered
// while the other agy is open, after it is closed, or never. It fails
// only where sulky is left without a way out: a session that is neither
// answered after the own agy is closed nor usable after Cancel Turn.
func TestAntigravityReclaimWhileOpen(t *testing.T) {
	needLong(t)
	e := newLive(t, "antigravity", opts{})
	t.Logf("agy: %s", e.harnessVersion("antigravity"))
	s := e.start("", "Remember the code word ALPHA. Reply with the single word ok.")
	e.waitTurn(s.ID)

	var h struct {
		ResumeHint string `json:"resume_hint"`
	}
	e.must(api.MSessionHandoff, api.Target{Session: s.ID}, &h)
	if h.ResumeHint == "" {
		t.Fatal("the handoff gave no resume command")
	}
	t.Logf("resume command: %s", h.ResumeHint)
	own := startOwnAgy(t, h.ResumeHint)
	own.settle(30 * time.Second)
	if !own.running() {
		t.Skipf("the own agy ended at once, so it holds nothing open; its screen:\n%s", own.screen())
	}
	t.Logf("the own agy is up (pid %d); its screen:\n%s", own.cmd.Process.Pid, own.screen())

	if err := e.call(api.MSessionReclaim, api.Target{Session: s.ID}, nil); err != nil {
		t.Logf("OUTCOME reclaim while the own agy is open: refused: %v", err)
		own.close()
		e.must(api.MSessionReclaim, api.Target{Session: s.ID}, nil) // closed, it must work
		e.prompt(s.ID, "Which code word did I give you? Reply with it only.")
		answerTo(e, s.ID, "Which code word")
		return
	}
	t.Log("OUTCOME reclaim while the own agy is open: went through")

	e.prompt(s.ID, "Reply with the single word two.")
	start := time.Now()
	answered := false
	for time.Since(start) < 90*time.Second {
		if st := e.session(s.ID).State; st == attention.AwaitingInput {
			answered = true
			break
		} else if st == attention.Error {
			t.Logf("OUTCOME the prompt while the own agy is open: error %q", e.session(s.ID).LastError)
			break
		}
		time.Sleep(time.Second)
	}
	if answered {
		t.Logf("OUTCOME the prompt was answered after %s while the own agy was open: %q", time.Since(start).Round(time.Second), lastSaid(e, s.ID))
	} else {
		t.Logf("OUTCOME the prompt got no answer within %s while the own agy was open (state %s)", time.Since(start).Round(time.Second), e.session(s.ID).State)
	}

	own.close()
	closed := time.Now()
	if !answered {
		ok := false
		for time.Since(closed) < 3*time.Minute {
			if st := e.session(s.ID).State; st == attention.AwaitingInput || st == attention.Error {
				ok = true
				break
			}
			time.Sleep(time.Second)
		}
		if ok {
			t.Logf("OUTCOME after the own agy was closed the turn ended %s later in state %s; it said %q", time.Since(closed).Round(time.Second), e.session(s.ID).State, lastSaid(e, s.ID))
		} else {
			t.Logf("OUTCOME the prompt stayed unanswered 3 minutes after the own agy was closed; cancelling the turn")
			e.must(api.MSessionCancel, api.Target{Session: s.ID}, nil)
			e.eventually(time.Minute, "Cancel Turn did not end the stuck turn", func() bool {
				return e.session(s.ID).State == attention.AwaitingInput
			})
		}
	}
	e.prompt(s.ID, "Which code word did I give you? Reply with it only.")
	if got := strings.ToUpper(answerTo(e, s.ID, "Which code word")); !strings.Contains(got, "ALPHA") {
		t.Errorf("after the own agy was closed the session answers %q, not ALPHA: the conversation lost its context", got)
	}
}

// ownAgy is the person's own agy: the resume command run in a
// pseudo-terminal, whose output is read and kept (its tail) so the test can
// tell what the screen said.
type ownAgy struct {
	t      *testing.T
	cmd    *exec.Cmd
	ptmx   *os.File
	exited chan struct{}
	mu     sync.Mutex
	tail   []byte
	last   time.Time // the last output
}

var ansi = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]|\x1b\\][^\x07\x1b]*(\x07|\x1b\\\\)|\x1b[()][A-Za-z0-9]")

func startOwnAgy(t *testing.T, hint string) *ownAgy {
	t.Helper()
	o := &ownAgy{t: t, cmd: exec.Command("sh", "-c", hint), exited: make(chan struct{}), last: time.Now()}
	o.cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	ptmx, err := pty.StartWithSize(o.cmd, &pty.Winsize{Rows: 40, Cols: 120})
	if err != nil {
		t.Fatalf("start %q in a pty: %v", hint, err)
	}
	o.ptmx = ptmx
	go func() { _, _ = io.Copy(o, ptmx) }()
	go func() { _ = o.cmd.Wait(); close(o.exited) }()
	t.Cleanup(o.close)
	return o
}

func (o *ownAgy) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.tail = append(o.tail, p...)
	if len(o.tail) > 16<<10 {
		o.tail = o.tail[len(o.tail)-16<<10:]
	}
	o.last = time.Now()
	return len(p), nil
}

func (o *ownAgy) running() bool {
	select {
	case <-o.exited:
		return false
	default:
		return true
	}
}

// settle waits until agy's output was quiet for 3 s (it has drawn its
// screen), at most limit.
func (o *ownAgy) settle(limit time.Duration) {
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) && o.running() {
		o.mu.Lock()
		quiet := time.Since(o.last) > 3*time.Second && len(o.tail) > 0
		o.mu.Unlock()
		if quiet {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
}

// screen is the last lines agy wrote, without escape sequences.
func (o *ownAgy) screen() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	text := ansi.ReplaceAllString(string(o.tail), "")
	var lines []string
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines[max(0, len(lines)-15):], "\n")
}

// close ends the own agy: Ctrl-C twice as a person would, then its
// process group.
func (o *ownAgy) close() {
	if o.running() {
		_, _ = o.ptmx.Write([]byte{3})
		time.Sleep(500 * time.Millisecond)
		_, _ = o.ptmx.Write([]byte{3})
		select {
		case <-o.exited:
		case <-time.After(5 * time.Second):
			_ = syscall.Kill(-o.cmd.Process.Pid, syscall.SIGTERM)
			select {
			case <-o.exited:
			case <-time.After(5 * time.Second):
				_ = syscall.Kill(-o.cmd.Process.Pid, syscall.SIGKILL)
				<-o.exited
			}
		}
	}
	_ = o.ptmx.Close()
}

// answerTo waits for the turn of the newest prompt that contains part to
// end and returns the agent's last message after it. Right after
// session.prompt the session can still read awaiting input, so waiting for
// that state alone can return the answer to the prompt before.
func answerTo(e *liveEnv, id, part string) string {
	e.t.Helper()
	ans := ""
	e.eventually(turnTimeout, id+": no answer to "+part, func() bool {
		seen := false
		ans = ""
		for _, en := range e.transcript(id, "").Entries {
			switch {
			case en.Kind == attention.KindPrompt && strings.Contains(en.Text, part):
				seen, ans = true, ""
			case seen && en.Kind == attention.KindMessage:
				ans = en.Text
			}
		}
		return seen && ans != "" && e.session(id).State == attention.AwaitingInput
	})
	return ans
}
