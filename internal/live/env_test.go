//go:build live

package live

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/paths"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/testenv"
)

// What a run may spend and do, from the environment (`make live` passes
// them on):
//
//   - LIVE_HARNESS: the harnesses to test, comma-separated (empty: all that
//     are installed and logged in).
//   - LIVE_MAX_USD: the cap on what the sessions of one run report they
//     cost (default 0.50); a test that would start a session past it fails.
//   - LIVE_OPENCODE_MODEL, LIVE_AGY_MODEL, LIVE_CODEX_MODEL: the small model to use there
//     (default: the harness's own).
//   - LIVE_LONG=1: also the tests that wait many minutes (`make live-long`).
//   - LIVE_OPENCODE_BIN: the opencode binary of the OpenCode tests that name
//     it (TestOpenCodeAsksOlder, TestOpenCodeAsksWithService), an install
//     other than the one on the PATH.
//   - LIVE_OPENCODE_SERVICE=1: TestOpenCodeAsksWithService starts
//     `opencode service` (LIVE_OPENCODE_SERVICE_ARGS: its arguments).
var (
	bins     testenv.Bins
	maxUSD   = 0.50
	spentMu  sync.Mutex
	spent    float64
	harnessN = map[string]string{"claude": "haiku", "opencode": os.Getenv("LIVE_OPENCODE_MODEL"), "antigravity": os.Getenv("LIVE_AGY_MODEL"), "codex": os.Getenv("LIVE_CODEX_MODEL")}
)

func TestMain(m *testing.M) {
	if v := os.Getenv("LIVE_MAX_USD"); v != "" {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			panic("LIVE_MAX_USD: " + err.Error())
		}
		maxUSD = f
	}
	var err error
	if bins, err = testenv.Build(); err != nil {
		panic(err)
	}
	code := m.Run()
	fmt.Fprintf(os.Stderr, "live: the sessions reported %.2f USD (cap %.2f)\n", spent, maxUSD)
	bins.Remove()
	os.Exit(code)
}

// project is the id of the one project every live daemon has.
const project = "p"

// liveEnv is one daemon against real harnesses: a throwaway SULKY_HOME
// and git repo, but the person's own HOME, so the harnesses find their
// logins (sulky looks for their keychain items). It keeps the rest of
// testenv's guards: no launchd agent or systemd unit, no GitHub CLI
// login, no notifications.
type liveEnv struct {
	t       *testing.T
	harness string
	model   string
	layout  paths.Layout
	repo    string
	daemon  *exec.Cmd
	exited  chan struct{}
	started []string // session ids this test started
	// extraEnv is added to the daemon's environment, and so to every
	// harness it starts.
	extraEnv []string
}

// opts shape a live daemon's project: extra lines for [project.p], TOML
// appended after it, and harness, which leaves approvals to the harness
// instead of approvals = "ask".
type opts struct {
	project string
	more    string
	harness bool
	env     []string // KEY=VALUE for the daemon's environment
}

// newLive starts a daemon whose project runs harness with approvals =
// "ask", or skips the test when the harness is not wanted, installed or
// logged in. It fails when the run's cap is spent.
func newLive(t *testing.T, harness string, o opts) *liveEnv {
	t.Helper()
	if want := os.Getenv("LIVE_HARNESS"); want != "" && !slices.Contains(strings.Split(want, ","), harness) {
		t.Skipf("LIVE_HARNESS=%s", want)
	}
	if s := spentSoFar(); s >= maxUSD {
		t.Fatalf("the run's cap is spent: %.2f of %.2f USD (LIVE_MAX_USD)", s, maxUSD)
	}
	e := &liveEnv{t: t, harness: harness, model: harnessN[harness], layout: paths.Layout{Home: testenv.Home(t)}}
	e.extraEnv = o.env
	e.repo = filepath.Join(t.TempDir(), "repo")
	gitRepo(t, e.repo)
	e.writeConfig(o)
	t.Cleanup(e.teardown)
	e.startDaemon()
	e.needHarness(harness)
	return e
}

func (e *liveEnv) writeConfig(o opts) {
	e.t.Helper()
	cfg := fmt.Sprintf("[project.%s]\nharness = %q\n", project, e.harness)
	if !o.harness {
		cfg += "approvals = \"ask\"\n"
	}
	if e.model != "" {
		cfg += fmt.Sprintf("model = %q\n", e.model)
	}
	cfg += o.project + "\n"
	cfg += fmt.Sprintf("\n[[project.%s.repo]]\nname = \"app\"\npath = %q\n", project, e.repo)
	cfg += o.more
	if err := os.WriteFile(filepath.Join(e.layout.Home, "config.toml"), []byte(testenv.Config(cfg)), 0o600); err != nil {
		e.t.Fatal(err)
	}
}

// reload rewrites config.toml and makes the daemon read it.
func (e *liveEnv) reload(o opts) {
	e.t.Helper()
	e.writeConfig(o)
	e.must(api.MConfigReload, nil, nil)
}

// needHarness skips the test unless the daemon finds the harness installed
// and, where it can tell, logged in.
func (e *liveEnv) needHarness(name string) {
	e.t.Helper()
	var hs []api.HarnessInfo
	e.must(api.MHarnessList, nil, &hs)
	for _, h := range hs {
		if h.Name != name {
			continue
		}
		switch {
		case !h.Installed:
			e.t.Skipf("%s is not installed: %s", name, h.Error)
		case h.LoginChecked && h.Login == "":
			e.t.Skipf("%s is not logged in", name)
		}
		return
	}
	e.t.Skipf("no harness %s", name)
}

func (e *liveEnv) env() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		e.t.Fatal(err)
	}
	// Bins.Env's entries come first; these win. An empty
	// SULKY_TEST_KEYFILE is the keychain again: a harness's login item is
	// looked up there (only whether it exists; no live test stores a key).
	return bins.Env(e.layout.Home, append([]string{"HOME=" + home, "SHELL=" + os.Getenv("SHELL"), "USER=" + os.Getenv("USER"), "LOGNAME=" + os.Getenv("LOGNAME"),
		"SULKY_TEST_KEYFILE="}, e.extraEnv...)...)
}

func (e *liveEnv) startDaemon() {
	e.t.Helper()
	cmd := exec.Command(bins.Sulky, "daemon", "--debug")
	cmd.Env = e.env()
	logf, _ := os.OpenFile(e.logPath(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	cmd.Stdout, cmd.Stderr = logf, logf
	if err := cmd.Start(); err != nil {
		e.t.Fatal(err)
	}
	e.daemon, e.exited = cmd, make(chan struct{})
	go func(done chan struct{}) { _ = cmd.Wait(); close(done) }(e.exited)
	e.eventually(20*time.Second, "the daemon did not come up", func() bool {
		var v api.VersionResult
		return e.call(api.MVersion, nil, &v) == nil && v.Recovering == 0
	})
}

func (e *liveEnv) logPath() string { return filepath.Join(e.layout.Home, "daemon-live.log") }

func (e *liveEnv) running() bool {
	if e.daemon == nil {
		return false
	}
	select {
	case <-e.exited:
		return false
	default:
		return true
	}
}

// killDaemon kills the daemon hard, as a crash would; the shims stay.
func (e *liveEnv) killDaemon() {
	e.t.Helper()
	_ = e.daemon.Process.Signal(syscall.SIGKILL)
	<-e.exited
}

func (e *liveEnv) teardown() {
	if e.running() {
		var st api.StatusResult
		if e.call(api.MStatus, nil, &st) == nil {
			for _, r := range st.Rows {
				if r.Session != nil && !slices.Contains(e.started, r.Session.ID) {
					e.started = append(e.started, r.Session.ID)
				}
			}
		}
		cost := 0.0
		for _, id := range e.started {
			var s store.Session
			if e.call(api.MSessionGet, api.Target{Session: id}, &s) == nil {
				cost += s.Cost
			}
		}
		spentMu.Lock()
		spent += cost
		spentMu.Unlock()
		e.t.Logf("the sessions reported %.3f USD", cost)
		for _, id := range e.started {
			_ = e.call(api.MSessionStop, api.Target{Session: id}, nil)
		}
		e.eventually(30*time.Second, "sessions still running at teardown", func() bool {
			for _, id := range e.started {
				var s store.Session
				if e.call(api.MSessionGet, api.Target{Session: id}, &s) == nil && s.EndedAt == 0 {
					return false
				}
			}
			return true
		})
		_ = e.daemon.Process.Signal(syscall.SIGTERM)
		select {
		case <-e.exited:
		case <-time.After(15 * time.Second):
			e.killDaemon()
		}
	}
	if e.t.Failed() {
		if b, err := os.ReadFile(e.logPath()); err == nil {
			lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
			e.t.Logf("daemon log (tail):\n%s", strings.Join(lines[max(0, len(lines)-40):], "\n"))
		}
	}
}

func spentSoFar() float64 {
	spentMu.Lock()
	defer spentMu.Unlock()
	return spent
}

func (e *liveEnv) call(method string, params, result any) error {
	c, err := api.Dial(e.layout.APISocket())
	if err != nil {
		return err
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	return c.Call(ctx, method, params, result)
}

func (e *liveEnv) must(method string, params, result any) {
	e.t.Helper()
	if err := e.call(method, params, result); err != nil {
		e.t.Fatalf("%s: %v", method, err)
	}
}

func (e *liveEnv) eventually(timeout time.Duration, msg string, cond func() bool) {
	e.t.Helper()
	testenv.Eventually(e.t, timeout, msg, cond)
}

// start starts a session in ws (the project's main workspace when empty)
// with prompt and returns it.
func (e *liveEnv) start(ws, prompt string) store.Session {
	e.t.Helper()
	return e.startWith(api.SessionStartParams{Workspace: ws, Prompt: prompt})
}

func (e *liveEnv) startWith(p api.SessionStartParams) store.Session {
	e.t.Helper()
	if p.Workspace == "" {
		p.Workspace = project
	}
	var s store.Session
	e.must(api.MSessionStart, p, &s)
	e.started = append(e.started, s.ID)
	return s
}

func (e *liveEnv) prompt(id, text string) {
	e.t.Helper()
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Session: id}, Text: text}, nil)
}

func (e *liveEnv) session(id string) store.Session {
	e.t.Helper()
	var s store.Session
	e.must(api.MSessionGet, api.Target{Session: id}, &s)
	return s
}

// turnTimeout bounds one turn of a tiny prompt on a small model.
const turnTimeout = 3 * time.Minute

// waitTurn waits until the session's turn ended (awaiting input) and
// fails at once on an error.
func (e *liveEnv) waitTurn(id string) store.Session {
	e.t.Helper()
	var s store.Session
	e.eventually(turnTimeout, id+": the turn did not end", func() bool {
		s = e.session(id)
		if s.State == attention.Error || s.State == attention.Stopped {
			e.t.Fatalf("%s: %s (%s)", id, s.State, s.LastError)
		}
		return s.State == attention.AwaitingInput
	})
	return s
}

// waitApproval waits for an open approval of the session that matches.
func (e *liveEnv) waitApproval(id string, match func(store.Approval) bool) store.Approval {
	e.t.Helper()
	var out store.Approval
	e.eventually(turnTimeout, id+": no matching approval", func() bool {
		var aps []store.Approval
		if e.call(api.MApprovalList, api.ApprovalListParams{Session: id}, &aps) != nil {
			return false
		}
		for _, a := range aps {
			if match == nil || match(a) {
				out = a
				return true
			}
		}
		if s := e.session(id); s.State == attention.AwaitingInput || s.State == attention.Error {
			e.t.Fatalf("%s: the turn ended without the approval: %s %q", id, s.State, s.LastSummary)
		}
		return false
	})
	return out
}

func (e *liveEnv) decide(a store.Approval, decision string) {
	e.t.Helper()
	e.must(api.MApprovalDecide, api.ApprovalDecideParams{ID: a.ID, Decision: decision}, nil)
}

// answerAll allows every approval of the session until its turn ends
// (approvals = "ask" asks even for small steps), and returns the ones it
// allowed.
func (e *liveEnv) answerAll(id string) []store.Approval {
	e.t.Helper()
	var allowed []store.Approval
	e.eventually(turnTimeout, id+": the turn did not end", func() bool {
		var aps []store.Approval
		if e.call(api.MApprovalList, api.ApprovalListParams{Session: id}, &aps) == nil {
			for _, a := range aps {
				e.decide(a, "allow_once")
				allowed = append(allowed, a)
			}
		}
		s := e.session(id)
		if s.State == attention.Error {
			e.t.Fatalf("%s: %s", id, s.LastError)
		}
		return s.State == attention.AwaitingInput && len(aps) == 0
	})
	return allowed
}

// denyAll rejects every approval of the session until its turn ends, for
// a turn whose writes must not happen (a publish); it returns them.
func (e *liveEnv) denyAll(id string) []store.Approval {
	e.t.Helper()
	var denied []store.Approval
	e.eventually(turnTimeout, id+": the turn did not end", func() bool {
		var aps []store.Approval
		if e.call(api.MApprovalList, api.ApprovalListParams{Session: id}, &aps) == nil {
			for _, a := range aps {
				e.decide(a, "reject_once")
				denied = append(denied, a)
			}
		}
		s := e.session(id)
		if s.State == attention.Error {
			e.t.Fatalf("%s: %s", id, s.LastError)
		}
		return s.State == attention.AwaitingInput && len(aps) == 0
	})
	return denied
}

func (e *liveEnv) subagents(id string) []api.Subagent {
	e.t.Helper()
	var r api.SessionSubagentsResult
	e.must(api.MSessionSubagents, api.Target{Session: id}, &r)
	return r.Subagents
}

func (e *liveEnv) transcript(id, subagent string) api.SessionTranscriptResult {
	e.t.Helper()
	var r api.SessionTranscriptResult
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Session: id}, Limit: 500, Subagent: subagent}, &r)
	return r
}

// said is everything the agent (or the subagent) said in the transcript.
func said(r api.SessionTranscriptResult) string {
	var b strings.Builder
	for _, en := range r.Entries {
		if en.Kind == attention.KindMessage {
			b.WriteString(en.Text + "\n")
		}
	}
	return b.String()
}

func gitRepo(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("live test repo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "."}, {"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-q", "-m", "init"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}
