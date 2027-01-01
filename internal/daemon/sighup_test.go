package daemon_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
)

// TestSIGHUPDuringStartUp: a reload signal that reaches a daemon still
// starting (systemd restarted it a moment before) waits for it instead of
// ending it. SIGHUP's default action ends a process, and Restart=on-failure
// counts that as a clean exit, so the daemon would stay down.
func TestSIGHUPDuringStartUp(t *testing.T) {
	e := newEnv(t)
	e.writeConfig("")
	cmd := exec.Command(sulkyBin, "daemon")
	cmd.Env = bins.Env(e.layout.Home)
	logf, _ := os.OpenFile(filepath.Join(e.layout.Home, "daemon-test.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	cmd.Stdout, cmd.Stderr = logf, logf
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	e.daemon = cmd
	e.exited = make(chan struct{})
	go func(done chan struct{}) { _ = cmd.Wait(); close(done) }(e.exited)

	// The lock is taken after the handler is in place: from then on, HUP
	// after HUP until the daemon serves.
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(e.layout.LockFile()); err == nil {
			break
		}
		if !e.running() || time.Now().After(deadline) {
			t.Fatal("the daemon did not take its lock; see daemon-test.log")
		}
		time.Sleep(time.Millisecond)
	}
	sent := 0
	for !serves(e) {
		if !e.running() {
			t.Fatalf("a SIGHUP during start-up ended the daemon (after %d)", sent)
		}
		if time.Now().After(deadline) {
			t.Fatal("the daemon did not come up; see daemon-test.log")
		}
		_ = cmd.Process.Signal(syscall.SIGHUP)
		sent++
		time.Sleep(2 * time.Millisecond)
	}
	e.eventually(5*time.Second, "the daemon stays up after the reloads", func() bool { return e.running() && serves(e) })
}

// serves: the daemon answers api.version and has reattached its sessions,
// as startDaemon waits for.
func serves(e *env) bool {
	c, err := api.Dial(e.layout.APISocket())
	if err != nil {
		return false
	}
	defer c.Close()
	var v api.VersionResult
	return c.Call(context.Background(), api.MVersion, nil, &v) == nil && v.Recovering == 0
}
