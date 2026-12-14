//go:build live

package live

import (
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/eventlog"
)

// TestOpenCodeCodeModeHyphenServer (hand test, OpenCode: Code Mode, a
// server name with `-` shows as `_` or not): a project MCP server named
// my-docs (the repo's mcpecho, tool whoami) is called through the Code Mode
// wrapper. The test records how the model wrote the call
// (tools.my_docs.whoami, tools["my-docs"].whoami, …), what sulky read from
// the code (attention.CodeModeTools) and which tool name a policy rule would
// match. It fails only where sulky's assumptions break: the call ran
// although no approval came first (the ask rule is written per server as
// {server}_*, with the name's `-` kept), or sulky read a tool out of the
// code that is not in it.
func TestOpenCodeCodeModeHyphenServer(t *testing.T) {
	mcp := buildMCPEcho(t)
	log := filepath.Join(t.TempDir(), "mcp.log")
	e := newLive(t, "opencode", opts{more: fmt.Sprintf("\n[[project.p.mcp]]\nname = \"my-docs\"\ncommand = [%q]\nenv = { MCP_LOG = %q }\n", mcp, log)})
	t.Logf("OpenCode: %s", e.harnessVersion("opencode"))
	s := e.start("", `Your execute tool can call the tools of the MCP server named "my-docs". Use it exactly once to call that server's whoami tool and return the result, then reply with the single word done.`)
	asked := e.answerAll(s.ID)

	b, _ := os.ReadFile(log)
	ran := strings.Contains(string(b), "call whoami")
	if !ran {
		t.Skipf("the model did not call my-docs' whoami (mcpecho log: %q); asked: %v", b, asked)
	}
	var codes []string
	for _, a := range asked {
		t.Logf("asked: kind %q title %q detail %q", a.ToolKind, a.Title, a.Detail)
		if strings.Contains(a.Detail, "whoami") {
			codes = append(codes, a.Detail)
		}
	}
	if len(codes) == 0 {
		t.Fatalf("my-docs' whoami ran without an approval first (asked %d): the rule my-docs_* did not apply to a name with '-'; ask_mcp_env must sanitize differently", len(asked))
	}
	for _, code := range codes {
		form := "other"
		switch {
		case strings.Contains(code, "tools.my_docs."):
			form = "tools.my_docs.whoami (the `-` shown as `_`)"
		case strings.Contains(code, `tools["my-docs"]`) || strings.Contains(code, "tools['my-docs']") || strings.Contains(code, "tools[`my-docs`]"):
			form = `tools["my-docs"].whoami (the name kept, as a string key)`
		case strings.Contains(code, "tools.my-docs."):
			form = "tools.my-docs.whoami (not valid JavaScript: an expression minus)"
		}
		raw := fmt.Sprintf("{\"code\":%q}", code)
		tc := acp.ToolCallInfo{Name: attention.CodeModeTool, RawInput: []byte(raw)}
		tools, complete := attention.CodeModeTools(tc)
		in := attention.PolicyInputFrom(tc)
		t.Logf("the model wrote %s\n  code: %s\n  sulky reads tools %v (complete %v); a rule's tool would match %q in form %q",
			form, code, tools, complete, in.Tool, in.ToolForm)
		for _, tool := range tools {
			server, name, _ := strings.Cut(tool, ".")
			if !strings.Contains(code, server) || !strings.Contains(code, name) {
				t.Errorf("sulky reads tool %q out of the code, which does not contain it", tool)
			}
		}
	}
	// The frames that show the server's name, for the spike note.
	var frames []string
	_ = eventlog.Read(e.layout.Events(s.ID), 0, func(en eventlog.Envelope) error {
		if l := string(en.Frame); strings.Contains(l, "my-docs") || strings.Contains(l, "my_docs") {
			frames = append(frames, fmt.Sprintf("seq %d %s: %.400s", en.Seq, en.Dir, l))
		}
		return nil
	})
	if len(frames) > 6 {
		frames = frames[:6]
	}
	t.Logf("frames naming the server:\n%s", strings.Join(frames, "\n"))
}

// TestOpenCodeLongWait (hand test, OpenCode: a wait beyond 620 s with a
// longer stalled_after; LIVE_LONG=1, about 13 minutes): OpenCode logs nothing
// while an MCP call runs, so the session would be stalled after the default
// 10 minutes. With stalled_after 25m and wait_max 700 the planner's wait of
// 700 s must complete (the longest call probed so far was 620 s) without
// the session turning stalled.
func TestOpenCodeLongWait(t *testing.T) {
	needLong(t)
	const timeoutS = 700
	e := newLive(t, "opencode", longWaitConfig("opencode", timeoutS, "25m"))
	t.Logf("OpenCode: %s", e.harnessVersion("opencode"))
	s := e.start("", `Use your execute tool exactly twice, as two separate calls. `+
		`First call, with this code: return await tools.sulky.start_workspace({harness: "fake", name: "idle", prompt: "HANG"}); `+
		`second call, with this code: return await tools.sulky.wait({timeout_s: 700}); `+
		`When the second returns, reply with the single word done. Never call wait a second time.`)
	call, status, held := e.holdWait(s.ID, timeoutS)
	e.checkHeld(s.ID, call, status, held, timeoutS)
}

// openCodeBin is the binary LIVE_OPENCODE_BIN names ("" when unset), as a
// config.toml override of the harness's command; the test skips when it
// cannot be run.
func openCodeBin(t *testing.T) (bin, config string) {
	t.Helper()
	bin = os.Getenv("LIVE_OPENCODE_BIN")
	if bin == "" {
		t.Skip("LIVE_OPENCODE_BIN names the opencode binary to test (an install older than 2.5.1)")
	}
	p, err := exec.LookPath(bin)
	if err != nil {
		t.Skipf("LIVE_OPENCODE_BIN: %v", err)
	}
	return p, fmt.Sprintf("\n[harness.opencode]\ncommand = [%q, \"acp\"]\n", p)
}

// TestOpenCodeAsksOlder (hand test, OpenCode: on a version before 2.5.1
// under approvals=ask it asks before MCP tools): TestOpenCodeAsks on the
// binary LIVE_OPENCODE_BIN names, which should be an install older than
// 2.5.1. It records the version it ran and fails where that version
// does not ask before an edit, a command, a fetch or sulky's own tool.
//
//	LIVE_OPENCODE_BIN=/path/to/old/opencode make live HARNESS=opencode RUN=TestOpenCodeAsksOlder
func TestOpenCodeAsksOlder(t *testing.T) {
	_, cfg := openCodeBin(t)
	e := newLive(t, "opencode", opts{more: cfg})
	if v := e.harnessInfo("opencode").Version; v == "" {
		t.Log("harness.list reports no version for this opencode: check by hand that it is older than 2.5.1")
	} else if before, ok := versionBefore(v, "2.5.1"); ok && !before {
		t.Logf("NOTE: opencode %s is not older than 2.5.1; TestOpenCodeAsks covers that already", v)
	}
	openCodeAsks(t, e)
}

// TestOpenCodeAsksWithService (hand test, OpenCode: with `opencode service`
// running, approvals=ask asks before MCP tools): the test starts
// `opencode service` itself and stops it when it ends, then runs
// TestOpenCodeAsks's steps while it is up. Opt-in, since what the service
// writes and registers is not known from the spike notes:
//
//	LIVE_OPENCODE_SERVICE=1 make live HARNESS=opencode RUN=TestOpenCodeAsksWithService
//
// LIVE_OPENCODE_BIN picks the binary (default: opencode on the PATH),
// LIVE_OPENCODE_SERVICE_ARGS the service's arguments (default "service"),
// LIVE_OPENCODE_SERVICE_STOP_ARGS a command that stops a service which
// daemonizes itself and exits at once (run at the end, with the binary).
// The service and the harness run with XDG_DATA_HOME, XDG_CONFIG_HOME,
// XDG_STATE_HOME and XDG_CACHE_HOME in a temporary directory (the person's
// auth.json is copied there, mode 0600, and removed with it), so the
// person's own OpenCode data stays out of it as far as OpenCode honours
// the XDG variables; LIVE_OPENCODE_SERVICE_REAL=1 leaves them out.
func TestOpenCodeAsksWithService(t *testing.T) {
	if os.Getenv("LIVE_OPENCODE_SERVICE") == "" {
		t.Skip("LIVE_OPENCODE_SERVICE=1 starts `opencode service` for this test")
	}
	bin := os.Getenv("LIVE_OPENCODE_BIN")
	cfg := ""
	if bin != "" {
		bin, cfg = openCodeBin(t)
	} else if p, err := exec.LookPath("opencode"); err != nil {
		t.Skipf("opencode is not installed: %v", err)
	} else {
		bin = p
	}
	env := os.Environ()
	var xdg []string
	if os.Getenv("LIVE_OPENCODE_SERVICE_REAL") == "" {
		root := t.TempDir()
		for _, d := range []struct{ env, dir string }{{"XDG_DATA_HOME", "data"}, {"XDG_CONFIG_HOME", "config"}, {"XDG_STATE_HOME", "state"}, {"XDG_CACHE_HOME", "cache"}} {
			p := filepath.Join(root, d.dir)
			if err := os.MkdirAll(filepath.Join(p, "opencode"), 0o700); err != nil {
				t.Fatal(err)
			}
			xdg = append(xdg, d.env+"="+p)
		}
		home, _ := os.UserHomeDir()
		if b, err := os.ReadFile(filepath.Join(home, ".local", "share", "opencode", "auth.json")); err == nil {
			if err := os.WriteFile(filepath.Join(root, "data", "opencode", "auth.json"), b, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		env = append(env, xdg...)
	}

	svc := startService(t, bin, strings.Fields(cmp.Or(os.Getenv("LIVE_OPENCODE_SERVICE_ARGS"), "service")), env)
	t.Cleanup(func() {
		svc.stop()
		if stop := strings.Fields(os.Getenv("LIVE_OPENCODE_SERVICE_STOP_ARGS")); len(stop) > 0 {
			cmd := exec.Command(bin, stop...)
			cmd.Env = env
			out, err := cmd.CombinedOutput()
			t.Logf("service stop (%v): %v\n%s", stop, err, out)
		}
	})
	e := newLive(t, "opencode", opts{more: cfg, env: xdg})
	if svc.running() {
		t.Logf("`opencode service` is running (pid %d) beside the session", svc.cmd.Process.Pid)
	} else {
		t.Logf("`opencode service` is not running as a child any more (it may have daemonized): %s", svc.output())
	}
	openCodeAsks(t, e)
}

// service is a child process the test started and stops.
type service struct {
	t      *testing.T
	cmd    *exec.Cmd
	exited chan struct{}
	mu     sync.Mutex
	buf    strings.Builder
}

func (s *service) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *service) output() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.buf.String()
	return out[max(0, len(out)-2000):]
}

func (s *service) running() bool {
	select {
	case <-s.exited:
		return false
	default:
		return true
	}
}

// startService starts bin with args in its own process group and gives it
// a few seconds to come up.
func startService(t *testing.T, bin string, args, env []string) *service {
	t.Helper()
	s := &service{t: t, cmd: exec.Command(bin, args...), exited: make(chan struct{})}
	s.cmd.Env = env
	s.cmd.Stdout, s.cmd.Stderr = s, s
	s.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := s.cmd.Start(); err != nil {
		t.Fatalf("%s %v: %v", bin, args, err)
	}
	go func() { _ = s.cmd.Wait(); close(s.exited) }()
	select {
	case <-s.exited:
		t.Logf("%s %v exited at once: %s", bin, args, s.output())
	case <-time.After(5 * time.Second):
	}
	return s
}

// stop ends the service's process group: SIGTERM, then SIGKILL.
func (s *service) stop() {
	if s.running() {
		_ = syscall.Kill(-s.cmd.Process.Pid, syscall.SIGTERM)
		select {
		case <-s.exited:
		case <-time.After(10 * time.Second):
			_ = syscall.Kill(-s.cmd.Process.Pid, syscall.SIGKILL)
			<-s.exited
		}
	}
	s.t.Logf("the service's output (tail): %s", s.output())
}
