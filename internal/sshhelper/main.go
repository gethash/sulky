package sshhelper

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

// GuardMain is `sulky ssh-guard -- <command> [args…]` with the process's own
// stdin as the lifeline, its stdout and stderr passed to the child, and
// SIGTERM, SIGINT and SIGHUP passed on. It returns the exit status.
func GuardMain(argv []string) int {
	if len(argv) > 0 && argv[0] == "--" {
		argv = argv[1:]
	}
	if len(argv) == 0 {
		fmt.Fprintln(os.Stderr, "sulky ssh-guard: usage: sulky ssh-guard -- <command> [args…]")
		return 2
	}
	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	defer signal.Stop(sigs)
	code, err := Guard{Argv: argv, Lifeline: os.Stdin, Signals: sigs, Stdout: os.Stdout, Stderr: os.Stderr}.Run()
	if err != nil {
		fmt.Fprintln(os.Stderr, "sulky ssh-guard:", err)
	}
	return code
}

// AskpassMain is `sulky ssh-askpass <prompt>` as ssh runs it: the socket,
// token and hint from the environment, SIGTERM ending a notice's wait.
func AskpassMain(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "sulky ssh-askpass: usage: sulky ssh-askpass <prompt>")
		return 1
	}
	a, err := AskpassFromEnv(args[0], os.Getenv)
	if err != nil {
		fmt.Fprintln(os.Stderr, "sulky ssh-askpass:", err)
		return 1
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	defer signal.Stop(stop)
	a.Stop = stop
	return a.Run(os.Stdout, os.Stderr)
}
