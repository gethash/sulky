package supervisor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/harness"
)

// ErrNotProbed: the harness cannot be started for a probe (not installed,
// or an API key it needs is not stored), so it was not.
var ErrNotProbed = errors.New("not probed")

// ProbeOptions starts the harness once to read the options it offers a new
// session (configOptions, only the models the account can use), before
// it ever ran a session: initialize and session/new, no prompt, so no
// tokens. Nothing of it is a session: no row, no log, no shim; the process
// runs as the daemon's child in its own process group and is ended as soon
// as session/new answered (or ctx ends, which bounds it).
//
// Its directory, process and session/new cwd alike, is an empty scratch
// directory under run/, removed afterwards: never a project folder, whose
// .npmrc would steer npx and whose agent config (hooks, MCP servers,
// settings) could run code from a repo nobody asked to run anything in.
// The environment is the harness's whitelist (harness.BuildEnv), with the
// API key from the keychain for auth = "api_key"; without one the harness
// is not probed (ErrNotProbed). No MCP servers are passed.
func (s *Supervisor) ProbeOptions(ctx context.Context, hname string) ([]acp.ConfigOption, error) {
	h, ok := s.Config().Harness[hname]
	if !ok {
		return nil, fmt.Errorf("%w: unknown harness %q", ErrNotProbed, hname)
	}
	path, err := harness.Executable(h)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotProbed, err)
	}
	extra := map[string]string{}
	if h.Auth == "api_key" {
		key, err := harness.APIKey(s.keychain(), hname)
		if err != nil || h.KeyEnv == "" {
			return nil, fmt.Errorf("%w: no API key for harness %s", ErrNotProbed, hname)
		}
		extra[h.KeyEnv] = key
	}
	env, _ := harness.BuildEnv(h, s.Environ(), extra)
	if err := os.MkdirAll(s.Layout.RunDir(), 0o700); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(s.Layout.RunDir(), "probe-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)

	cmd := exec.CommandContext(ctx, path, h.Command[1:]...)
	cmd.Env = env
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr := &tailWriter{n: 4096}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	conn := acp.NewConn(&acp.StdioTransport{W: stdin}, "probe")
	read := make(chan struct{})
	go func() {
		defer close(read)
		_ = acp.ReadFrames(stdout, func(f []byte) { _ = conn.Feed(f) })
		conn.Close()
	}()
	defer func() {
		// Ended at once: a probe keeps nothing the agent would save. The
		// group catches what npx or the adapter started beneath it.
		stdin.Close()
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		t := time.AfterFunc(2*time.Second, func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
		_ = cmd.Wait()
		t.Stop()
		<-read
	}()

	fail := func(err error) error {
		if ctx.Err() != nil {
			err = fmt.Errorf("no answer: %w", ctx.Err())
		}
		if line := stderr.lastLine(); line != "" {
			err = fmt.Errorf("%w (%s)", err, line)
		}
		return err
	}
	if err := conn.Call(ctx, acp.MethodInitialize, acp.InitializeParams{
		ProtocolVersion:    acp.ProtocolVersion,
		ClientCapabilities: acp.SulkyClientCapabilities(),
		ClientInfo:         &acp.Implementation{Name: "sulky", Version: Version},
	}, nil); err != nil {
		return nil, fail(fmt.Errorf("initialize: %w", err))
	}
	var ns acp.NewSessionResult
	if err := conn.Call(ctx, acp.MethodSessionNew, acp.NewSessionParams{CWD: dir, MCPServers: []acp.MCPServer{}}, &ns); err != nil {
		return nil, fail(fmt.Errorf("session/new: %w", err))
	}
	return acp.OnlyUsable(ns.ConfigOptions, acp.UsableModels(ns.Models)), nil
}

// tailWriter keeps the last n bytes written to it.
type tailWriter struct {
	mu  sync.Mutex
	n   int
	buf []byte
}

func (w *tailWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = append(w.buf, p...)
	if len(w.buf) > w.n {
		w.buf = w.buf[len(w.buf)-w.n:]
	}
	return len(p), nil
}

func (w *tailWriter) lastLine() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	lines := strings.Split(strings.TrimSpace(string(w.buf)), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
