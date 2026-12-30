package sshhelper

import (
	"bufio"
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/testenv"
)

// envMain makes the test binary run GuardMain or AskpassMain with the
// arguments after "--", so a test sees the real process: its stdin, its
// signals, its exit status.
const envMain = "SSHHELPER_TEST_MAIN"

func TestMain(m *testing.M) {
	if mode := os.Getenv(envMain); mode != "" {
		var args []string
		for i, a := range os.Args {
			if a == "--" {
				args = os.Args[i+1:]
				break
			}
		}
		switch mode {
		case "guard":
			os.Exit(GuardMain(args))
		case "askpass":
			os.Exit(AskpassMain(args))
		}
		os.Exit(99)
	}
	os.Exit(m.Run())
}

// helper starts the test binary as `sulky ssh-<mode>` with args.
func helper(t *testing.T, mode string, env []string, args ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(os.Args[0], append([]string{"--"}, args...)...)
	cmd.Env = append(append(os.Environ(), envMain+"="+mode), env...)
	return cmd
}

// readyChild prints the pid of its shell (the process group's leader) and
// then "ready", once script's traps are set.
func readyChild(script string) []string {
	if script != "" {
		script += "; "
	}
	return []string{"/bin/sh", "-c", `echo $$; ` + script + `echo ready; while :; do sleep 1 & wait $!; done`}
}

// waitReady reads the child's pid and its "ready" line.
func waitReady(t *testing.T, r *bufio.Reader) int {
	pid, _ := waitReadyLines(t, r)
	return pid
}

// waitReadyLines also returns what the script printed before "ready".
func waitReadyLines(t *testing.T, r *bufio.Reader) (int, []string) {
	t.Helper()
	line, err := r.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatalf("pid line %q: %v", line, err)
	}
	// Whatever happens below, no child outlives the test.
	t.Cleanup(func() { _ = syscall.Kill(-pid, syscall.SIGKILL) })
	var said []string
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatalf("before ready: %q: %v", line, err)
		}
		if line == "ready\n" {
			return pid, said
		}
		said = append(said, strings.TrimSpace(line))
	}
}

func gone(pid int) bool {
	return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}

// exitCode is the status a finished helper process reported.
func exitCode(t *testing.T, err error) int {
	t.Helper()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &ee):
		return ee.ExitCode()
	}
	t.Fatal(err)
	return -1
}

// The app's lifeline: once its end of the guard's stdin closes, as when
// the app is killed, the child ends, and so does what the child started (a
// ProxyCommand's process).
func TestGuardProcessLifelineEnds(t *testing.T) {
	cmd := helper(t, "guard", nil, readyChild(`sleep 60 & echo $!`)...)
	lifeline, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid, said := waitReadyLines(t, bufio.NewReader(out))
	grandchild, err := strconv.Atoi(said[0])
	if err != nil {
		t.Fatal(said)
	}

	start := time.Now()
	lifeline.Close()
	code := exitCode(t, cmd.Wait())
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("the guard took %s to end its child", took)
	}
	if code != 128+int(syscall.SIGTERM) {
		t.Errorf("exit status %d, want %d (SIGTERM)", code, 128+int(syscall.SIGTERM))
	}
	if !gone(pid) {
		t.Errorf("child %d still runs", pid)
	}
	testenv.Eventually(t, 2*time.Second, "the child's own child is gone", func() bool { return gone(grandchild) })
}

// A SIGTERM to the guard reaches the child, and the child's own exit status
// comes back.
func TestGuardProcessForwardsSIGTERM(t *testing.T) {
	cmd := helper(t, "guard", nil, readyChild(`trap 'exit 5' TERM`)...)
	lifeline, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer lifeline.Close()
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitReady(t, bufio.NewReader(out))
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if code := exitCode(t, cmd.Wait()); code != 5 {
		t.Errorf("exit status %d, want the child's trap status 5", code)
	}
}

// runGuard runs g in the background with a lifeline the test holds.
func runGuard(t *testing.T, g Guard) (lifeline *io.PipeWriter, stdout *bufio.Reader, done <-chan int) {
	t.Helper()
	lr, lw := io.Pipe()
	or, ow, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	g.Lifeline, g.Stdout = lr, ow
	ch := make(chan int, 1)
	go func() {
		code, err := g.Run()
		if err != nil {
			t.Error(err)
		}
		ow.Close()
		ch <- code
	}()
	t.Cleanup(func() {
		lw.Close()
		or.Close()
	})
	return lw, bufio.NewReader(or), ch
}

func wait(t *testing.T, done <-chan int, within time.Duration) int {
	t.Helper()
	select {
	case code := <-done:
		return code
	case <-time.After(within):
		t.Fatalf("the guard still runs after %s", within)
		return -1
	}
}

func TestGuardForwardsSignals(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP} {
		t.Run(sig.String(), func(t *testing.T) {
			sigs := make(chan os.Signal, 1)
			name := strings.TrimPrefix(sigName(sig), "SIG")
			_, out, done := runGuard(t, Guard{
				Argv:    readyChild(`trap 'echo got ` + name + `; exit 0' ` + name),
				Signals: sigs,
			})
			waitReady(t, out)
			sigs <- sig
			if line, _ := out.ReadString('\n'); line != "got "+name+"\n" {
				t.Errorf("child said %q, want got %s", line, name)
			}
			if code := wait(t, done, 5*time.Second); code != 0 {
				t.Errorf("exit status %d, want 0", code)
			}
		})
	}
}

func sigName(s syscall.Signal) string {
	switch s {
	case syscall.SIGTERM:
		return "SIGTERM"
	case syscall.SIGINT:
		return "SIGINT"
	case syscall.SIGHUP:
		return "SIGHUP"
	}
	return s.String()
}

// A child that exits on its own ends the guard with its status, while the
// lifeline is still open.
func TestGuardExitStatusPassesThrough(t *testing.T) {
	_, _, done := runGuard(t, Guard{Argv: []string{"/bin/sh", "-c", "exit 3"}})
	if code := wait(t, done, 5*time.Second); code != 3 {
		t.Errorf("exit status %d, want 3", code)
	}
}

// A child that ignores SIGTERM gets SIGKILL after the grace.
func TestGuardKillsAfterGrace(t *testing.T) {
	lifeline, out, done := runGuard(t, Guard{
		Argv:      readyChild(`trap '' TERM`),
		KillAfter: 200 * time.Millisecond,
	})
	pid := waitReady(t, out)
	lifeline.Close()
	if code := wait(t, done, 5*time.Second); code != 128+int(syscall.SIGKILL) {
		t.Errorf("exit status %d, want %d (SIGKILL)", code, 128+int(syscall.SIGKILL))
	}
	testenv.Eventually(t, 2*time.Second, "the child is gone", func() bool { return gone(pid) })
}

func TestGuardCommandMissing(t *testing.T) {
	code, err := Guard{Argv: []string{"/nonexistent/ssh"}}.Run()
	if code != ExitStart || err == nil {
		t.Errorf("got %d, %v; want %d and an error", code, err, ExitStart)
	}
}
