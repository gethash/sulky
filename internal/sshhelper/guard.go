// Package sshhelper holds the two small helpers the Mac app runs around its
// own ssh connection to a remote sulky daemon, both as hidden subcommands of
// the bundled sulky binary:
//
//   - Guard (`sulky ssh-guard -- ssh …`) ties the ssh process to the app's
//     life. The app keeps the write end of the guard's stdin; when the app
//     goes, even by SIGKILL, the pipe closes and the guard ends ssh. Without
//     it a crashed app would leave its tunnel and control master behind.
//   - Askpass (`sulky ssh-askpass <prompt>`) is ssh's SSH_ASKPASS: it carries
//     the prompt to the app over a Unix socket and turns the app's answer into
//     what ssh reads. It only ever prints "yes": it never carries a
//     passphrase, PIN or password, so a confused or hostile answer cannot put
//     a secret into ssh's hands through sulky.
//
// The package imports nothing of sulky.
package sshhelper

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// DefaultKillAfter is how long the child gets between SIGTERM and SIGKILL
// once the lifeline is gone.
const DefaultKillAfter = 3 * time.Second

// Guard runs one command for as long as its lifeline stays open.
type Guard struct {
	// Argv is the command and its arguments.
	Argv []string
	// Lifeline is read until it ends (EOF or any error); then the child
	// gets SIGTERM, and SIGKILL after KillAfter.
	Lifeline io.Reader
	// Signals carries the signals the guard received; each is passed on
	// to the child.
	Signals <-chan os.Signal
	// Stdout and Stderr are the child's; an *os.File is handed over as
	// is, so the child writes to it directly. Stdin is always /dev/null:
	// the guard's own stdin is the lifeline.
	Stdout, Stderr io.Writer
	// KillAfter is the grace before SIGKILL (0: DefaultKillAfter).
	KillAfter time.Duration
}

// ExitStart is the exit status when the command could not start, as a
// shell reports a command it could not run.
const ExitStart = 127

// Run starts the command and waits for it. It returns the child's exit
// status, 128+signal for a child a signal ended, or ExitStart with the error
// when it could not start.
//
// The child leads a process group of its own and every signal goes to that
// group, so whatever ssh started (a ProxyCommand, a ProxyJump's ssh) ends
// with it.
func (g Guard) Run() (int, error) {
	if len(g.Argv) == 0 {
		return ExitStart, errors.New("no command")
	}
	killAfter := g.KillAfter
	if killAfter <= 0 {
		killAfter = DefaultKillAfter
	}
	cmd := exec.Command(g.Argv[0], g.Argv[1:]...)
	cmd.Stdout, cmd.Stderr = g.Stdout, g.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return ExitStart, err
	}
	pgid := cmd.Process.Pid

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	lost := make(chan struct{})
	if g.Lifeline != nil {
		go func() {
			_, _ = io.Copy(io.Discard, g.Lifeline)
			close(lost)
		}()
	}

	var kill <-chan time.Time
	for {
		select {
		case err := <-done:
			return exitStatus(cmd.ProcessState, err)
		case s := <-g.Signals:
			if sig, ok := s.(syscall.Signal); ok {
				_ = syscall.Kill(-pgid, sig)
			}
		case <-lost:
			lost = nil
			_ = syscall.Kill(-pgid, syscall.SIGTERM)
			kill = time.After(killAfter)
		case <-kill:
			kill = nil
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
		}
	}
}

// exitStatus is the status a shell would report for the child.
func exitStatus(ps *os.ProcessState, err error) (int, error) {
	if ps == nil {
		return 1, err
	}
	if ws, ok := ps.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal()), nil
	}
	var ee *exec.ExitError
	if err != nil && !errors.As(err, &ee) {
		return 1, fmt.Errorf("wait: %w", err)
	}
	return ps.ExitCode(), nil
}
