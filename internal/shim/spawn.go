package shim

import (
	"os"
	"os/exec"
	"slices"
	"syscall"
)

// Spawn starts argv in its own session, so the process outlives its caller:
// a shim or a terminal shim keeps running after the daemon that started it
// restarts. Its stdout and stderr go to logPath, opened append-only with
// mode 0600. Instrumented test builds (-cover, -race) of the started
// process report through GOCOVERDIR and GORACE, which Spawn passes on from
// its own environment; the caller's env slice is never written.
func Spawn(argv []string, env []string, logPath string) error {
	logf, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer logf.Close()
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = slices.Clip(env)
	for _, k := range []string{"GOCOVERDIR", "GORACE"} {
		if v, ok := os.LookupEnv(k); ok {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	cmd.Dir = "/"
	cmd.Stdout = logf
	cmd.Stderr = logf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }() // reap it if it ends while we live
	return nil
}
