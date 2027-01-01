package daemon_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
	"github.com/gethash/sulky/internal/terminal"
	"github.com/gethash/sulky/internal/testenv"
)

var (
	bins              testenv.Bins
	sulkyBin, fakeBin string
	parallel          sync.Map // *testing.T → marked parallel by newEnv
	sessionsOf        sync.Map // session id → the test that ran it, for leftBehind
	daemonSlots       = make(chan struct{}, max(2, runtime.NumCPU()/2))
)

func TestMain(m *testing.M) {
	if addr := os.Getenv(devServerEnv); addr != "" {
		serveDev(addr)
	}
	testenv.LeaveSession()
	var err error
	if bins, err = testenv.Build(); err != nil {
		panic(err)
	}
	sulkyBin, fakeBin = bins.Sulky, bins.Fake
	// In-process code never asks the person's gh or launchd either: the test
	// hooks count only under a throwaway SULKY_HOME (testhook).
	inProcessHome, err := os.MkdirTemp("/tmp", "sk")
	if err != nil {
		panic(err)
	}
	os.Setenv("SULKY_HOME", inProcessHome)
	os.Setenv("SULKY_TEST_GH", "-")
	code := m.Run()
	os.RemoveAll(inProcessHome)
	if leaks := leftBehind(); leaks != "" {
		fmt.Fprintf(os.Stderr, "processes left behind:\n%s", leaks)
		code = 1
	}
	if r := bins.TakeRaceReports(); r != "" {
		fmt.Fprintf(os.Stderr, "data race in a sulky process after the tests ended:\n%s", r)
		code = 1
	}
	bins.Remove()
	os.Exit(code)
}

// leftBehind reports and kills what still runs from the test binaries
// after every test ended: a session or terminal a teardown could not stop.
// It runs once at the end, as tests run in parallel and a check after one
// test would see (and kill) the processes of the others.
func leftBehind() string {
	pids := func() []string {
		out, _ := exec.Command("pgrep", "-f", bins.Dir+"/").Output()
		return strings.Fields(string(out))
	}
	for deadline := time.Now().Add(3 * time.Second); len(pids()) > 0 && time.Now().Before(deadline); {
		time.Sleep(100 * time.Millisecond)
	}
	left := pids()
	if len(left) == 0 {
		return ""
	}
	ps, _ := exec.Command("ps", append([]string{"-o", "pid,command", "-p"}, strings.Join(left, ","))...).Output()
	report := string(ps)
	for line := range strings.Lines(string(ps)) {
		if _, id, ok := strings.Cut(strings.TrimSpace(line), " shim "); ok {
			if t, ok := sessionsOf.Load(strings.TrimSpace(id)); ok {
				report += fmt.Sprintf("    session %s is %s's\n", strings.TrimSpace(id), t)
			}
		}
	}
	var kill []int
	for _, p := range left {
		if pid, err := strconv.Atoi(p); err == nil {
			kill = append(kill, pid)
		}
	}
	testenv.KillTree(kill...)
	return report
}

// env is one daemon under test with its own SULKY_HOME.
type env struct {
	t        *testing.T
	layout   paths.Layout
	daemon   *exec.Cmd
	exited   chan struct{} // closed when the daemon process ended
	extraEnv []string      // KEY=VALUE added to the daemon's environment
	args     []string      // extra arguments after `sulky daemon`
	bin      string        // sulky binary to run (default sulkyBin)
}

// newEnv creates a SULKY_HOME and registers the teardown: stop every
// session, stop the daemon gracefully (so -cover builds write their
// counters), fail on data race reports, remove the home.
//
// A top-level test runs in parallel with the others from here on: each has
// its own home, daemon and ports. Subtests stay sequential, as their parent
// may check what they left behind.
func newEnv(t *testing.T) *env {
	bins.Track() // TestMain's Build is invisible to go test's result cache
	if !strings.Contains(t.Name(), "/") {
		if _, again := parallel.LoadOrStore(t, true); !again {
			t.Parallel()
			// Each test runs a daemon, shims, agents and git: more at once
			// than half the cores slows every one past its deadlines.
			daemonSlots <- struct{}{}
			t.Cleanup(func() { <-daemonSlots })
		}
	}
	e := &env{t: t, layout: paths.Layout{Home: testenv.Home(t)}}
	// The test's temp dir is removed by a cleanup registered on the first
	// t.TempDir call. Made here, before the teardown is registered, it goes
	// after the daemon stopped (cleanups run last-in first-out), so a
	// snapshot still writing into a test's repo never races its removal.
	t.TempDir()
	t.Cleanup(e.teardown)
	return e
}

// writeConfig writes config.toml with macOS notifications forced off.
func (e *env) writeConfig(cfg string) {
	e.t.Helper()
	if err := os.WriteFile(filepath.Join(e.layout.Home, "config.toml"), []byte(testenv.Config(cfg)), 0o600); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) startDaemon() {
	e.t.Helper()
	bin := sulkyBin
	if e.bin != "" {
		bin = e.bin
	}
	cmd := exec.Command(bin, append([]string{"daemon"}, e.args...)...)
	cmd.Env = bins.Env(e.layout.Home, e.extraEnv...)
	logf, _ := os.OpenFile(filepath.Join(e.layout.Home, "daemon-test.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	cmd.Stdout, cmd.Stderr = logf, logf
	if err := cmd.Start(); err != nil {
		e.t.Fatal(err)
	}
	e.daemon = cmd
	e.exited = make(chan struct{})
	go func(done chan struct{}) { _ = cmd.Wait(); close(done) }(e.exited)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		// Up once it serves and has reattached its sessions (the API
		// serves while it does; older daemons report nothing).
		if c, err := api.Dial(e.layout.APISocket()); err == nil {
			var v api.VersionResult
			err := c.Call(context.Background(), api.MVersion, nil, &v)
			c.Close()
			if err == nil && v.Recovering == 0 {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	e.t.Fatal("daemon did not come up; see " + filepath.Join(e.layout.Home, "daemon-test.log"))
}

func (e *env) running() bool {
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

// killDaemon kills the daemon hard (SIGKILL), as a crash would.
func (e *env) killDaemon() {
	e.t.Helper()
	_ = e.daemon.Process.Signal(syscall.SIGKILL)
	<-e.exited
}

// stopDaemon stops the daemon gracefully, falling back to SIGKILL.
func (e *env) stopDaemon() {
	_ = e.daemon.Process.Signal(syscall.SIGTERM)
	select {
	case <-e.exited:
	case <-time.After(10 * time.Second):
		e.t.Errorf("daemon ignored SIGTERM for 10s; killing it")
		e.killDaemon()
	}
}

// stopSessions stops every active session and waits until the daemon has
// seen each harness exit, so the shims are told to go instead of lingering.
// A workspace still setting up (one an agent started) gets its session
// only afterwards: it is waited for, and its session stopped as well.
func (e *env) stopSessions() {
	var settingUp []string
	active := func() []string {
		var st api.StatusResult
		if e.call(api.MStatus, nil, &st) != nil {
			return nil
		}
		var refs []string
		settingUp = settingUp[:0]
		for _, r := range st.Rows {
			if r.Session != nil && r.Session.EndedAt == 0 {
				refs = append(refs, r.Workspace.Ref())
			}
			if r.Workspace.State == store.WSSettingUp {
				settingUp = append(settingUp, r.Workspace.Ref())
			}
		}
		return refs
	}
	stopped := map[string]bool{}
	stop := func() []string {
		refs := active()
		for _, ref := range refs {
			if !stopped[ref] {
				stopped[ref] = e.call(api.MSessionStop, api.Target{Workspace: ref}, nil) == nil
			}
		}
		return refs
	}
	stop()
	// Terminals outlive the daemon in their shims: end them too.
	terms := func() (running []string) {
		var ts []terminal.Info
		_ = e.call(api.MTerminalList, api.WorkspaceRef{}, &ts)
		for _, t := range ts {
			if t.Running {
				running = append(running, t.ID)
			}
		}
		return running
	}
	for _, id := range terms() {
		_ = e.call(api.MTerminalKill, api.TerminalID{ID: id}, nil)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if len(stop()) == 0 && len(settingUp) == 0 && len(terms()) == 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	e.t.Errorf("still running 10s into the teardown: sessions %v, setting up %v, terminals %v", stop(), settingUp, terms())
}

// killLeftShims ends this env's shims, session and terminal ones, that
// still run once its daemon is gone, with everything they started. After
// a teardown that stopped every session and terminal (stopped), any shim
// still there is a leak and fails its test right here, not only at the end
// of the whole run (leftBehind), far from it. A daemon the test killed, or
// one that exited on its own, stopped nothing: its sessions and terminals
// still run by design (they outlive the daemon) and are only ended.
func (e *env) killLeftShims(stopped bool) {
	if stopped {
		// Stopped sessions' shims go once the daemon told them to close.
		for deadline := time.Now().Add(5 * time.Second); len(testenv.Shims(bins.Dir, e.layout.Home)) > 0 && time.Now().Before(deadline); {
			time.Sleep(100 * time.Millisecond)
		}
	}
	found, survivors := testenv.KillShims(bins.Dir, e.layout.Home)
	if stopped && len(found) > 0 {
		e.t.Errorf("shims left behind after the teardown stopped every session and terminal:\n%s", strings.Join(found, "\n"))
	}
	if len(survivors) > 0 {
		e.t.Errorf("shims still running after SIGKILL:\n%s", strings.Join(survivors, "\n"))
	}
}

func (e *env) teardown() {
	// With every test in parallel, a shim left behind does not say whose
	// teardown missed it: note whose sessions these were.
	if dirs, err := os.ReadDir(e.layout.SessionsDir()); err == nil {
		for _, d := range dirs {
			sessionsOf.Store(d.Name(), e.t.Name())
		}
	}
	stopped := e.running()
	if stopped {
		e.stopSessions()
		e.stopDaemon()
	}
	e.killLeftShims(stopped)
	if r := bins.TakeRaceReports(); r != "" {
		e.t.Errorf("data race in a sulky process:\n%s", r)
	}
	if e.t.Failed() {
		if b, err := os.ReadFile(filepath.Join(e.layout.Home, "daemon-test.log")); err == nil {
			e.t.Logf("daemon log (tail):\n%s", tail(string(b), 40))
		}
	}
}

func tail(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func (e *env) call(method string, params, result any) error {
	c, err := api.Dial(e.layout.APISocket())
	if err != nil {
		return err
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return c.Call(ctx, method, params, result)
}

func (e *env) must(method string, params, result any) {
	e.t.Helper()
	if err := e.call(method, params, result); err != nil {
		e.t.Fatalf("%s: %v", method, err)
	}
}

func (e *env) session(ref string) store.Session {
	e.t.Helper()
	var s store.Session
	e.must(api.MSessionGet, api.Target{Workspace: ref}, &s)
	return s
}

// sessionOrWait is session for a workspace whose agent may not have begun:
// a workspace an agent started (sulky.start_workspace) has no session
// until its workspace is ready, so "no session yet" is a state to wait
// out, not a failure.
func (e *env) sessionOrWait(ref string) store.Session {
	e.t.Helper()
	var s store.Session
	if err := e.call(api.MSessionGet, api.Target{Workspace: ref}, &s); err != nil {
		var ae *api.Error
		if !errors.As(err, &ae) || ae.Code != api.CodeNotFound {
			e.t.Fatalf("%s: %v", api.MSessionGet, err)
		}
	}
	return s
}

func (e *env) waitState(ref, state string) store.Session {
	e.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	var s store.Session
	for time.Now().Before(deadline) {
		s = e.sessionOrWait(ref)
		if s.State == state {
			return s
		}
		time.Sleep(50 * time.Millisecond)
	}
	e.t.Fatalf("%s: want state %s, have %s (%s)", ref, state, s.State, s.LastError)
	return s
}

func (e *env) eventually(timeout time.Duration, msg string, cond func() bool) {
	e.t.Helper()
	testenv.Eventually(e.t, timeout, msg, cond)
}

// waitEnded waits until the daemon has recorded the end of ref's session.
func (e *env) waitEnded(ref string) {
	e.t.Helper()
	e.eventually(10*time.Second, ref+": session did not end", func() bool { return e.session(ref).EndedAt != 0 })
}

func gitRepo(t *testing.T, dir string) {
	t.Helper()
	os.MkdirAll(dir, 0o755)
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "init"}} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		// One date for every repo's empty first commit, so they are the
		// same commit (TestWorkspaceCommits diffs it in two repos), even
		// when the repos are made in different seconds.
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE=@1767225600 +0000", "GIT_COMMITTER_DATE=@1767225600 +0000")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git: %v %s", err, out)
		}
	}
}

// alive reports whether pid runs. A zombie (killed, not yet reaped, as
// under a PID 1 that does not reap) counts as dead.
func alive(pid int) bool {
	if pid <= 0 || syscall.Kill(pid, 0) != nil {
		return false
	}
	out, err := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
	return err == nil && !strings.HasPrefix(strings.TrimSpace(string(out)), "Z")
}

// TestTeardownEndsShimsOfDeadDaemon: a test that leaves its daemon dead
// (killed, or exited on its own) still leaves no session or terminal
// running. Its teardown has no daemon to stop them, so it ends both shims
// and what they run itself.
func TestTeardownEndsShimsOfDeadDaemon(t *testing.T) {
	t.Parallel()
	var pids []int
	t.Run("killed", func(t *testing.T) {
		e := newEnv(t)
		repo := filepath.Join(t.TempDir(), "app")
		gitRepo(t, repo)
		e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.app]
harness = "fake"
[[project.app.repo]]
name = "app"
path = %q
`, fakeBin, repo))
		e.startDaemon()
		e.must(api.MSessionStart, api.SessionStartParams{Workspace: "app", Prompt: "hello"}, nil)
		s := e.waitState("app", attention.AwaitingInput)
		var term terminal.Info
		e.must(api.MTerminalOpen, api.TerminalOpenParams{Workspace: "app", Name: "sleeper", Command: "sleep 600"}, &term)
		shims := testenv.Shims(bins.Dir, e.layout.Home)
		if len(shims) != 2 || !alive(s.PID) || !alive(term.PID) {
			t.Fatalf("want a session shim, a terminal shim and their processes running: shims %v, harness %d, terminal %d", shims, s.PID, term.PID)
		}
		pids = append(shims, s.PID, term.PID)
		e.killDaemon()
	})
	testenv.Eventually(t, 5*time.Second, "the killed daemon's shims and their processes end with its test", func() bool {
		return !slices.ContainsFunc(pids, alive)
	})
}

// TestDaemonKillKeepsSessions checks daemon recovery: three sessions in
// two projects survive a SIGKILL of the daemon, including a permission
// request that arrives while the daemon is down.
func TestDaemonKillKeepsSessions(t *testing.T) {
	e := newEnv(t)
	repos := t.TempDir()
	gitRepo(t, filepath.Join(repos, "web"))
	gitRepo(t, filepath.Join(repos, "theme"))
	gitRepo(t, filepath.Join(repos, "api"))
	cfg := fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.p1]
harness = "fake"
[[project.p1.repo]]
name = "web"
path = %q
[[project.p1.repo]]
name = "theme"
path = %q

[project.p2]
harness = "fake"
model = "a"
mode = "default"
[[project.p2.repo]]
name = "api"
path = %q
`, fakeBin, filepath.Join(repos, "web"), filepath.Join(repos, "theme"), filepath.Join(repos, "api"))
	e.writeConfig(cfg)
	e.startDaemon()

	var ws store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "p1", Name: "feat"}, &ws)
	if ws.Path != e.layout.WorkspaceDir("p1", "feat") {
		t.Fatalf("ws path %s", ws.Path)
	}

	var s1, s2, s3 store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "p1/feat", Prompt: "hello"}, &s1)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "p1", Prompt: "PERMIT"}, &s2)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "p2"}, &s3)
	e.waitState("p1/feat", attention.AwaitingInput)
	e.waitState("p1", attention.NeedsApproval)
	s3 = e.waitState("p2", attention.AwaitingInput)
	if s3.AdapterVersion != "fakeagent@1.0.0" || s3.ACPSessionID == "" || s3.AuthMode != "provider" || s3.Mode != "default" {
		t.Fatalf("session info: %+v", s3)
	}
	if err := e.call(api.MSessionStart, api.SessionStartParams{Workspace: "p2"}, nil); err == nil {
		t.Fatal("second active session in a workspace must be refused")
	}

	pids := map[string]int{}
	for _, ref := range []string{"p1/feat", "p1", "p2"} {
		pids[ref] = e.session(ref).PID
		if !alive(pids[ref]) {
			t.Fatalf("%s harness not alive (pid %d)", ref, pids[ref])
		}
	}

	// Permission request arrives while the daemon is dead.
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "p2"}, Text: "DELAY PERMIT"}, nil)
	p2 := e.waitState("p2", attention.Running)
	e.killDaemon()
	e.eventually(5*time.Second, "permission request did not reach the log", func() bool {
		b, _ := os.ReadFile(e.layout.Events(p2.ID))
		return strings.Count(string(b), "session/request_permission") >= 1
	})
	for ref, pid := range pids {
		if !alive(pid) {
			t.Fatalf("%s harness died with the daemon", ref)
		}
	}
	e.startDaemon()

	e.waitState("p1/feat", attention.AwaitingInput)
	e.waitState("p1", attention.NeedsApproval)
	e.waitState("p2", attention.NeedsApproval)
	for ref, pid := range pids {
		if got := e.session(ref).PID; got != pid {
			t.Fatalf("%s pid changed %d → %d", ref, pid, got)
		}
	}
	var status api.StatusResult
	e.must(api.MStatus, nil, &status)
	var refs []string
	for _, r := range status.Rows {
		refs = append(refs, r.Workspace.Ref())
	}
	if fmt.Sprint(refs) != "[p1/main p1/feat p2/main]" || status.Rev == 0 {
		t.Fatalf("board rows: %v rev %d", refs, status.Rev)
	}

	var open []store.Approval
	e.must(api.MApprovalList, api.ApprovalListParams{}, &open)
	if len(open) != 2 {
		t.Fatalf("want 2 open approvals, got %d", len(open))
	}
	for _, a := range open {
		var res store.Approval
		e.must(api.MApprovalDecide, api.ApprovalDecideParams{ID: a.ID, Decision: "allow_once"}, &res)
		if res.Decision != "allow_once" {
			t.Fatalf("decision %+v", res)
		}
	}
	e.waitState("p1", attention.AwaitingInput)
	got := e.waitState("p2", attention.AwaitingInput)
	if got.LastSummary != "permission: allow-once" {
		t.Fatalf("summary %q", got.LastSummary)
	}

	// Rate limit, crash and stop.
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "p1/feat"}, Text: "RATELIMIT"}, nil)
	e.waitState("p1/feat", attention.RateLimited)
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "p2"}, Text: "CRASH"}, nil)
	crashed := e.waitState("p2", attention.Error)
	if crashed.ExitCode == nil || *crashed.ExitCode != 3 {
		t.Fatalf("crash exit code: %+v", crashed.ExitCode)
	}
	e.must(api.MSessionStop, api.Target{Workspace: "p1"}, nil)
	stopped := e.waitState("p1", attention.Stopped)
	e.waitEnded("p1")
	e.eventually(2*time.Second, "harness still alive after stop", func() bool { return !alive(stopped.PID) })

	// Index rows exist and carry normalized kinds.
	var evs api.SessionEventsResult
	e.must(api.MSessionEvents, api.SessionEventsParams{Target: api.Target{Workspace: "p2"}}, &evs)
	kinds := map[string]bool{}
	for _, ev := range evs.Events {
		kinds[ev.Kind] = true
	}
	for _, k := range []string{attention.KindPrompt, attention.KindPermission, attention.KindDecision, attention.KindMessage, attention.KindSystem} {
		if !kinds[k] {
			t.Errorf("missing event kind %s in %v", k, kinds)
		}
	}
}
