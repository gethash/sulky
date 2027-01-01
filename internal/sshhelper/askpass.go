package sshhelper

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"time"
)

// The environment the app gives ssh, and ssh passes on to its askpass.
const (
	EnvSocket = "SULKY_ASKPASS_SOCKET"
	EnvToken  = "SULKY_ASKPASS_TOKEN"
	// EnvHint is ssh's own: "none" for a notice that wants no answer (a
	// FIDO key's "Confirm user presence"), "confirm" for some yes/no
	// questions, unset otherwise.
	EnvHint = "SSH_ASKPASS_PROMPT"
)

// HintNone is the hint of a notice: ssh kills the askpass once it is done
// with it (the key was touched) and reads nothing from it.
const HintNone = "none"

// Limits that keep an askpass from hanging on: ssh waits on it, and so would
// the connection the app is opening.
const (
	DialTimeout   = 2 * time.Second
	AnswerTimeout = 10 * time.Minute
	OrphanPoll    = time.Second
	// maxLine bounds the app's one answer line.
	maxLine = 64 << 10
)

// AskRequest is the one line the askpass sends the app.
type AskRequest struct {
	Token  string `json:"token"`
	Prompt string `json:"prompt"`
	Hint   string `json:"hint"`
}

// AskAnswer is the one line the app sends back: "yes", or "" for no.
type AskAnswer struct {
	Answer string `json:"answer"`
}

// Askpass asks the app one of ssh's questions.
type Askpass struct {
	Socket, Token, Prompt, Hint string
	// Stop carries a signal that ends the wait (SIGTERM from ssh).
	Stop <-chan os.Signal
	// Orphaned says whether the parent (ssh) is gone; nil: its pid is 1.
	Orphaned func() bool
	// Timeout ends any wait (0: AnswerTimeout); Poll is how often Orphaned
	// is asked (0: OrphanPoll).
	Timeout, Poll time.Duration
}

// AskpassFromEnv reads the socket, token and hint ssh's environment carries.
func AskpassFromEnv(prompt string, getenv func(string) string) (Askpass, error) {
	a := Askpass{Socket: getenv(EnvSocket), Token: getenv(EnvToken), Prompt: prompt, Hint: getenv(EnvHint)}
	switch {
	case a.Socket == "":
		return a, fmt.Errorf("%s is not set: only the sulky app's ssh connection runs this", EnvSocket)
	case a.Token == "":
		return a, fmt.Errorf("%s is not set: only the sulky app's ssh connection runs this", EnvToken)
	}
	return a, nil
}

// Run asks and returns the exit status for ssh. stdout gets exactly "yes\n"
// with status 0 when the app answered exactly "yes", and nothing otherwise:
// status 1, which ssh takes as no. For a notice (HintNone) it waits until
// ssh stops it or the app closes the socket, then returns 0 with nothing
// written. Errors go to stderr, never an answer's text.
func (a Askpass) Run(stdout, stderr io.Writer) int {
	fail := func(format string, args ...any) int {
		fmt.Fprintf(stderr, "sulky ssh-askpass: "+format+"\n", args...)
		return 1
	}
	timeout := a.Timeout
	if timeout <= 0 {
		timeout = AnswerTimeout
	}
	poll := a.Poll
	if poll <= 0 {
		poll = OrphanPoll
	}
	orphaned := a.Orphaned
	if orphaned == nil {
		orphaned = func() bool { return os.Getppid() == 1 }
	}

	conn, err := net.DialTimeout("unix", a.Socket, DialTimeout)
	if err != nil {
		return fail("cannot reach the app: %v", err)
	}
	defer conn.Close()
	// The read needs no deadline of its own: Run returns at the
	// deadline below, and closing conn ends the read.
	_ = conn.SetWriteDeadline(time.Now().Add(DialTimeout))
	line, err := json.Marshal(AskRequest{Token: a.Token, Prompt: a.Prompt, Hint: a.Hint})
	if err != nil {
		return fail("%v", err)
	}
	if _, err := conn.Write(append(line, '\n')); err != nil {
		return fail("cannot ask the app: %v", err)
	}

	type reply struct {
		line []byte
		err  error
	}
	got := make(chan reply, 1)
	go func() {
		l, err := bufio.NewReader(io.LimitReader(conn, maxLine)).ReadBytes('\n')
		got <- reply{l, err}
	}()
	tick := time.NewTicker(poll)
	defer tick.Stop()
	deadline := time.After(timeout)
	for {
		select {
		case r := <-got:
			if a.Hint == HintNone {
				// The app closed the notice (or sent something): ssh no
				// longer waits on it.
				return 0
			}
			return answer(r.line, r.err, stdout, fail)
		case <-a.Stop:
			if a.Hint == HintNone {
				return 0
			}
			return fail("stopped before the app answered")
		case <-tick.C:
			if orphaned() {
				return fail("ssh is gone")
			}
		case <-deadline:
			return fail("no answer from the app after %s", timeout)
		}
	}
}

// answer writes "yes\n" for exactly "yes" and nothing for anything else.
func answer(line []byte, err error, stdout io.Writer, fail func(string, ...any) int) int {
	// A last line without its newline still counts.
	if err != nil && !(errors.Is(err, io.EOF) && len(line) > 0) {
		if errors.Is(err, io.EOF) {
			return fail("the app closed the question without an answer")
		}
		return fail("reading the app's answer: %v", err)
	}
	var ans AskAnswer
	if err := json.Unmarshal(line, &ans); err != nil {
		return fail("the app's answer is not JSON")
	}
	switch ans.Answer {
	case "yes":
		if _, err := io.WriteString(stdout, "yes\n"); err != nil {
			return fail("%v", err)
		}
		return 0
	case "":
		return 1
	default:
		// Never repeated: it could be a secret that came the wrong way.
		return fail("refused an answer other than yes or empty")
	}
}
