package daemon_test

import (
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
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/supervisor"
	"github.com/gethash/sulky/internal/terminal"
)

// shimPIDs finds the shim processes of a session.
func shimPIDs(t *testing.T, sessionID string) []int {
	t.Helper()
	out, _ := exec.Command("pgrep", "-f", sulkyBin+" shim "+sessionID).Output()
	var pids []int
	for _, f := range strings.Fields(string(out)) {
		if pid, err := strconv.Atoi(f); err == nil {
			pids = append(pids, pid)
		}
	}
	if len(pids) == 0 {
		t.Fatalf("no shim process for %s", sessionID)
	}
	return pids
}

// shimCount counts the shim processes of this env's sessions, not those of
// the tests running beside it: every session that got a shim has a folder.
func (e *env) shimCount() int {
	e.t.Helper()
	dirs, _ := os.ReadDir(e.layout.SessionsDir())
	n := 0
	for _, d := range dirs {
		out, _ := exec.Command("pgrep", "-f", sulkyBin+" shim "+d.Name()).Output()
		n += len(strings.Fields(string(out)))
	}
	return n
}

// crash kills daemon, shim and harness of ref hard, as a power loss would.
func (e *env) crash(ref string) store.Session {
	e.t.Helper()
	s := e.session(ref)
	shims := shimPIDs(e.t, s.ID)
	e.killDaemon()
	for _, p := range shims {
		syscall.Kill(p, syscall.SIGKILL)
	}
	syscall.Kill(s.PID, syscall.SIGKILL)
	e.eventually(5*time.Second, "shim and harness still alive", func() bool {
		return !alive(s.PID) && !slices.ContainsFunc(shims, alive)
	})
	return s
}

func (e *env) countEvents(ref, method string) int {
	e.t.Helper()
	var evs api.SessionEventsResult
	e.must(api.MSessionEvents, api.SessionEventsParams{Target: api.Target{Workspace: ref}}, &evs)
	n := 0
	for _, ev := range evs.Events {
		if ev.Method == method {
			n++
		}
	}
	return n
}

// TestRecovery covers what goes wrong around restarts and reclaims:
//   - a crash leaves a killed shim's socket and a partial log line behind;
//     reclaim must clean up and continue the log;
//   - a reclaimed session gets the project's mode again;
//   - a reclaim that fails before the harness starts leaves the session
//     ended, so the workspace can start again;
//   - an unreadable log shows in the session's error;
//   - stop and reclaim in quick succession;
//   - two concurrent starts in one workspace start one harness;
//   - an agent that cannot load sessions starts a fresh one (spec §11).
func TestRecovery(t *testing.T) {
	e := newEnv(t)
	repos := t.TempDir()
	for _, r := range []string{"p", "k", "n"} {
		gitRepo(t, filepath.Join(repos, r))
	}
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[harness.fakekey]
command = [%q]
auth    = "api_key"
key_env = "FAKE_KEY"

[harness.noload]
command = [%q]
auth    = "provider"
env     = { FAKE_NOLOAD = "1", FAKE_NORESUME = "1" }

[project.p]
harness = "fake"
mode    = "plan"
[[project.p.repo]]
name = "p"
path = %q

[project.k]
harness = "fakekey"
[[project.k.repo]]
name = "k"
path = %q

[project.n]
harness = "noload"
[[project.n.repo]]
name = "n"
path = %q
`, fakeBin, fakeBin, fakeBin, filepath.Join(repos, "p"), filepath.Join(repos, "k"), filepath.Join(repos, "n")))
	keys := filepath.Join(e.layout.Home, "keys.json")
	os.WriteFile(keys, []byte(`{"fakekey":"k1"}`), 0o600)
	e.startDaemon()

	// --- concurrent starts: exactly one wins ---
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = e.call(api.MSessionStart, api.SessionStartParams{Workspace: "p"}, nil)
		}()
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		} else if !strings.Contains(err.Error(), "active session") {
			t.Fatalf("concurrent start: %v", err)
		}
	}
	if ok != 1 {
		t.Fatalf("%d of %d concurrent starts succeeded", ok, len(errs))
	}
	if n := e.shimCount(); n != 1 {
		t.Fatalf("%d shims after concurrent starts, want 1", n)
	}
	e.waitState("p", attention.AwaitingInput)
	modeSet := e.countEvents("p", "session/set_config_option")

	// --- crash: killed shim (stale socket) and a partial log line ---
	s := e.crash("p")
	f, _ := os.OpenFile(e.layout.Events(s.ID), os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(`{"seq":999,"dir":"in","fra`)
	f.Close()
	e.startDaemon()
	if got := e.waitState("p", attention.Error); got.EndedAt == 0 || strings.Contains(got.LastError, "unreadable") {
		t.Fatalf("after crash: %+v", got)
	}
	var rc supervisor.ReclaimResult
	e.must(api.MSessionReclaim, api.Target{Workspace: "p"}, &rc)
	if !rc.Restored || rc.How != supervisor.ReclaimResume {
		t.Fatalf("reclaim after crash: %+v", rc)
	}
	e.waitState("p", attention.AwaitingInput)
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "p"}, Text: "again"}, nil)
	e.waitSummary("p", "echo: again")
	if n := e.countEvents("p", "session/set_config_option"); n <= modeSet {
		t.Fatalf("reclaim did not set the project's mode again (%d calls, %d before)", n, modeSet)
	}

	// --- stop and reclaim in quick succession ---
	for i := range 3 {
		e.must(api.MSessionStop, api.Target{Workspace: "p"}, nil)
		e.waitEnded("p")
		if err := e.call(api.MSessionReclaim, api.Target{Workspace: "p"}, &rc); err != nil {
			t.Fatalf("round %d: reclaim right after stop: %v", i, err)
		}
		e.waitState("p", attention.AwaitingInput)
	}
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "p"}, Text: "still"}, nil)
	e.waitSummary("p", "echo: still")

	// --- an unreadable log is reported, not hidden ---
	s = e.crash("p")
	b, _ := os.ReadFile(e.layout.Events(s.ID))
	first, rest, _ := strings.Cut(string(b), "\n")
	os.WriteFile(e.layout.Events(s.ID), []byte(first+"\ngarbage\n"+rest), 0o600)
	e.startDaemon()
	e.eventually(10*time.Second, "unreadable log not reported", func() bool {
		return strings.Contains(e.session("p").LastError, "event log unreadable")
	})

	// --- reclaim that fails before the harness starts ---
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "k"}, nil)
	e.waitState("k", attention.AwaitingInput)
	e.must(api.MSessionStop, api.Target{Workspace: "k"}, nil)
	e.waitEnded("k")
	os.WriteFile(keys, []byte(`{}`), 0o600)
	if err := e.call(api.MSessionReclaim, api.Target{Workspace: "k"}, nil); err == nil {
		t.Fatal("reclaim without key must fail")
	}
	if got := e.session("k"); got.EndedAt == 0 {
		t.Fatalf("failed reclaim left the session active: %+v", got)
	}
	os.WriteFile(keys, []byte(`{"fakekey":"k1"}`), 0o600)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "k"}, nil)
	e.waitState("k", attention.AwaitingInput)

	// --- agent without session/load ---
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "n", Prompt: "first"}, nil)
	e.waitSummary("n", "echo: first")
	e.must(api.MSessionStop, api.Target{Workspace: "n"}, nil)
	e.waitEnded("n")
	e.must(api.MSessionReclaim, api.Target{Workspace: "n"}, &rc)
	if rc.Restored || rc.How != supervisor.ReclaimNew || !strings.Contains(rc.Note, "fresh conversation") {
		t.Fatalf("reclaim without load: %+v", rc)
	}
	e.waitState("n", attention.AwaitingInput)
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "n"}, Text: "second"}, nil)
	e.waitSummary("n", "echo: second")
}

// Reloads (SIGHUP, config.reload, project add, harness update) may run
// while workspaces are created; under SULKY_RACE the daemon must stay free
// of data races.
func TestConcurrentReloadAndCreate(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "site")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf("[harness.fake]\ncommand = [%q]\nauth = \"provider\"\n[project.web]\nharness = \"fake\"\n[[project.web.repo]]\nname = \"site\"\npath = %q\n", fakeBin, repo))
	e.startDaemon()
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Add(2)
		go func() { defer wg.Done(); e.must(api.MConfigReload, nil, nil) }()
		go func() {
			defer wg.Done()
			e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: fmt.Sprintf("w%d", i)}, nil)
		}()
	}
	wg.Wait()
	var wss []store.Workspace
	e.must(api.MWorkspaceList, api.WorkspaceListParams{Project: "web"}, &wss)
	ports := map[int]bool{}
	for _, w := range wss {
		if ports[w.PortBase] {
			t.Fatalf("port %d given twice", w.PortBase)
		}
		ports[w.PortBase] = true
	}
}

// Running setup again kills the running one; the killed run must not
// report its exit over the new run's state.
func TestSetupRerun(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "site")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf("[harness.fake]\ncommand = [%q]\nauth = \"provider\"\n[project.web]\nharness = \"fake\"\nsetup = \"sleep 1\"\n[[project.web.repo]]\nname = \"site\"\npath = %q\n", fakeBin, repo))
	e.startDaemon()
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "a"}, nil)
	e.must(api.MWorkspaceSetup, api.WorkspaceRef{Workspace: "web/a"}, nil)
	deadline := time.Now().Add(5 * time.Second)
	for {
		w := e.workspace("web/a")
		if w.State == store.WSError {
			t.Fatalf("killed setup run overwrote the state: %s", w.StateDetail)
		}
		if w.State == store.WSReady {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("setup did not finish: %+v", w)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestSetupEndedWhileDaemonDown: a setup that ends while the daemon is
// stopped, which comes back while the setup's shim still lingers with the
// exit: the held start runs once, after the daemon has its context and
// its sessions back (SULKY_RACE=1 reports a start that runs before), and
// the workspace is ready.
func TestSetupEndedWhileDaemonDown(t *testing.T) {
	testSetupEndedWhileDown(t, false)
}

// TestSetupEndedAfterLinger: the daemon stays down longer than the
// setup's shim waits for it; the exit the shim left behind still makes the
// workspace ready and starts the held session.
func TestSetupEndedAfterLinger(t *testing.T) {
	testSetupEndedWhileDown(t, true)
}

func testSetupEndedWhileDown(t *testing.T, pastLinger bool) {
	e := newEnv(t)
	if pastLinger {
		e.extraEnv = []string{"SULKY_TEST_TSHIM_LINGER=200ms"}
	}
	site := filepath.Join(t.TempDir(), "site")
	gitRepo(t, site)
	gate := filepath.Join(e.layout.Home, "setup-gate")
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.web]
harness = "fake"
setup   = "while [ ! -e %s ]; do sleep 0.05; done"
[[project.web.repo]]
name = "site"
path = %q
`, fakeBin, gate, site))
	e.startDaemon()
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "s", Prompt: "hello"}, &w)
	if !w.StartPending {
		t.Fatalf("no held start: %+v", w)
	}
	var terms []terminal.Info
	e.must(api.MTerminalList, api.WorkspaceRef{Workspace: w.Ref()}, &terms)
	if len(terms) != 1 || terms[0].Name != "setup" || !terms[0].Running {
		t.Fatalf("setup terminal: %+v", terms)
	}
	e.stopDaemon()
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	e.eventually(5*time.Second, "setup still running", func() bool { return !alive(terms[0].PID) })
	if pastLinger {
		dir := filepath.Join(e.layout.RunDir(), "t")
		e.eventually(5*time.Second, "setup's shim still lingering", func() bool {
			socks, _ := filepath.Glob(filepath.Join(dir, "*.sock"))
			exits, _ := filepath.Glob(filepath.Join(dir, "*.exit"))
			return len(socks) == 0 && len(exits) == 1
		})
	}
	e.startDaemon()
	e.waitSession(w.Ref())
	e.waitSummary(w.Ref(), "echo: hello")
	if got := e.workspace(w.Ref()); got.State != store.WSReady || got.StartPending {
		t.Fatalf("after the setup: %s %q pending %v", got.State, got.StateDetail, got.StartPending)
	}
	var ss api.WorkspaceSessionsResult
	e.must(api.MWorkspaceSessions, api.WorkspaceSessionsParams{Workspace: w.Ref()}, &ss)
	if len(ss.Sessions) != 1 {
		t.Fatalf("sessions: %+v", ss.Sessions)
	}
}

// Many sessions after a restart: reattached several at a time while the API
// already serves; once version reports none left, each answers a prompt.
func TestRecoverManySessions(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "r")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[notify]
macos = false

[harness.fake]
command = [%q]
auth    = "provider"

[project.r]
harness = "fake"
[[project.r.repo]]
name = "r"
path = %q
`, fakeBin, repo))
	e.startDaemon()
	const n = 10
	ref := func(i int) string { return fmt.Sprintf("r/w%d", i) }
	for i := range n {
		e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "r", Name: fmt.Sprintf("w%d", i)}, nil)
		e.must(api.MSessionStart, api.SessionStartParams{Workspace: ref(i), Prompt: "hi"}, nil)
	}
	for i := range n {
		e.waitSummary(ref(i), "echo: hi")
	}
	e.killDaemon()
	e.startDaemon() // returns once version reports no session left to reattach
	var st api.StatusResult
	e.must(api.MStatus, nil, &st)
	if st.Recovering != 0 {
		t.Fatalf("still recovering: %d", st.Recovering)
	}
	for i := range n {
		e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: ref(i)}, Text: fmt.Sprintf("again %d", i)}, nil)
	}
	for i := range n {
		e.waitSummary(ref(i), fmt.Sprintf("echo: again %d", i))
	}
}

// TestReclaimHow: a reclaim reopens the agent's session with
// session/resume when the harness offers it, which replays nothing; it
// falls back to session/load when resume fails, and uses load when the
// harness does not offer resume or its [harness.*] says reclaim = "load".
// load's replay stays out of the session's state.
func TestReclaimHow(t *testing.T) {
	e := newEnv(t)
	repos := t.TempDir()
	for _, r := range []string{"res", "fail", "cfg", "nores"} {
		gitRepo(t, filepath.Join(repos, r))
	}
	failFile := filepath.Join(t.TempDir(), "resume-fails")
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%[1]q]
auth    = "provider"

[harness.resumefails]
command = [%[1]q]
auth    = "provider"
env     = { FAKE_RESUME_FAIL_FILE = %[2]q }

[harness.loads]
command = [%[1]q]
auth    = "provider"
reclaim = "load"

[harness.noresume]
command = [%[1]q]
auth    = "provider"
env     = { FAKE_NORESUME = "1" }

[project.res]
harness = "fake"
[[project.res.repo]]
name = "res"
path = %[3]q

[project.fail]
harness = "resumefails"
[[project.fail.repo]]
name = "fail"
path = %[4]q

[project.cfg]
harness = "loads"
[[project.cfg.repo]]
name = "cfg"
path = %[5]q

[project.nores]
harness = "noresume"
[[project.nores.repo]]
name = "nores"
path = %[6]q
`, fakeBin, failFile, filepath.Join(repos, "res"), filepath.Join(repos, "fail"), filepath.Join(repos, "cfg"), filepath.Join(repos, "nores")))
	os.WriteFile(failFile, nil, 0o600)
	e.startDaemon()

	// count counts the session's events of one kind, or sulky's requests
	// of one method.
	count := func(ref, method, kind string) int {
		var evs api.SessionEventsResult
		e.must(api.MSessionEvents, api.SessionEventsParams{Target: api.Target{Workspace: ref}}, &evs)
		n := 0
		for _, ev := range evs.Events {
			if (kind != "" && ev.Kind == kind) || (method != "" && ev.Method == method && ev.Direction == "out") {
				n++
			}
		}
		return n
	}
	for _, c := range []struct {
		ref, how, warning string
		resumes, loads    int
		replays           int
	}{
		{ref: "res", how: supervisor.ReclaimResume, resumes: 1},
		{ref: "fail", how: supervisor.ReclaimLoad, warning: "session/resume failed", resumes: 1, loads: 1, replays: 1},
		{ref: "cfg", how: supervisor.ReclaimLoad, loads: 1, replays: 1},
		{ref: "nores", how: supervisor.ReclaimLoad, loads: 1, replays: 1},
	} {
		e.must(api.MSessionStart, api.SessionStartParams{Workspace: c.ref, Prompt: "first"}, nil)
		e.waitSummary(c.ref, "echo: first")
		e.must(api.MSessionStop, api.Target{Workspace: c.ref}, nil)
		e.waitEnded(c.ref)
		var rc supervisor.ReclaimResult
		e.must(api.MSessionReclaim, api.Target{Workspace: c.ref}, &rc)
		if !rc.Restored || rc.How != c.how {
			t.Fatalf("%s: reclaim: %+v", c.ref, rc)
		}
		if c.warning != "" && !slices.ContainsFunc(rc.Session.Warnings, func(w string) bool { return strings.Contains(w, c.warning) }) {
			t.Fatalf("%s: want a warning %q, got %q", c.ref, c.warning, rc.Session.Warnings)
		}
		s := e.waitState(c.ref, attention.AwaitingInput)
		if s.LastError != "" || s.LastSummary == "replayed history" {
			t.Fatalf("%s: after reclaim: %+v", c.ref, s)
		}
		if n := count(c.ref, "session/resume", ""); n != c.resumes {
			t.Fatalf("%s: %d session/resume requests, want %d", c.ref, n, c.resumes)
		}
		if n := count(c.ref, "session/load", ""); n != c.loads {
			t.Fatalf("%s: %d session/load requests, want %d", c.ref, n, c.loads)
		}
		if n := count(c.ref, "", attention.KindReplay); n != c.replays {
			t.Fatalf("%s: %d replay events, want %d", c.ref, n, c.replays)
		}
		e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: c.ref}, Text: "again"}, nil)
		e.waitSummary(c.ref, "echo: again")
	}
}

// TestHandoffInUse: a handoff names a resume program that is not on the
// PATH, and a reclaim the harness refuses because another of its clients
// still holds the session (Codex's thread_active_writer) says what frees it
// and leaves the session ready for the next reclaim.
func TestHandoffInUse(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "app")
	gitRepo(t, repo)
	busy := filepath.Join(t.TempDir(), "busy")
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"
env     = { FAKE_LOAD_BUSY_FILE = %q }
resume  = "cd {cwd} && sulky-no-such-tool resume {id}"
resume_install = "brew install sulky-no-such-tool"
in_use_reason  = "thread_active_writer"
in_use_fix     = "sulky-no-such-tool daemon stop"

[project.app]
harness = "fake"
[[project.app.repo]]
name = "app"
path = %q
`, fakeBin, busy, repo))
	e.startDaemon()
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "app", Prompt: "hello"}, nil)
	e.waitSummary("app", "echo: hello")

	var ho supervisor.HandoffResult
	e.must(api.MSessionHandoff, api.Target{Workspace: "app"}, &ho)
	if !strings.Contains(ho.ResumeHint, "sulky-no-such-tool resume fake-") || !strings.Contains(ho.Note, "brew install sulky-no-such-tool") {
		t.Fatalf("handoff: %+v", ho)
	}
	e.killDaemon()
	e.startDaemon()
	if s := e.session("app"); s.Driver != "external" || s.EndedAt == 0 {
		t.Fatalf("a completed handoff must stay external: %+v", s)
	}

	os.WriteFile(busy, nil, 0o600)
	var failed struct {
		ErrorMessage *msg.Message `json:"error_message"`
	}
	err := e.call(api.MSessionReclaim, api.Target{Workspace: "app"}, &failed)
	if err == nil || !strings.Contains(err.Error(), "sulky-no-such-tool daemon stop") {
		t.Fatalf("reclaim of a session in use: %v", err)
	}
	if m := failed.ErrorMessage; m == nil || m.ID != msg.SessionInUse || m.Args["harness"] != "fake" || m.Args["fix"] != "sulky-no-such-tool daemon stop" {
		t.Fatalf("error message: %+v", failed.ErrorMessage)
	}
	e.waitEnded("app")

	os.Remove(busy)
	var rc supervisor.ReclaimResult
	e.must(api.MSessionReclaim, api.Target{Workspace: "app"}, &rc)
	if !rc.Restored {
		t.Fatalf("reclaim once free: %+v", rc)
	}
	e.waitState("app", attention.AwaitingInput)
}

func TestRecoverInterruptedHandoff(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "app")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth = "provider"

[project.app]
harness = "fake"
[[project.app.repo]]
name = "app"
path = %q
`, fakeBin, repo))
	e.startDaemon()
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "app", Prompt: "HANG"}, nil)
	before := e.waitState("app", attention.Running)
	shims := shimPIDs(t, before.ID)
	t.Cleanup(func() {
		if t.Failed() {
			for _, pid := range shims {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
			if before.PID > 0 {
				_ = syscall.Kill(before.PID, syscall.SIGKILL)
			}
		}
	})
	handoff := make(chan error, 1)
	go func() { handoff <- e.call(api.MSessionHandoff, api.Target{Session: before.ID}, nil) }()
	e.eventually(5*time.Second, "handoff waits for the turn", func() bool {
		return e.session("app").Driver == "external"
	})
	e.killDaemon()
	if err := <-handoff; err == nil {
		t.Fatal("an interrupted handoff must not report success")
	}
	e.startDaemon()
	after := e.waitState("app", attention.Running)
	if after.Driver != "sulky" || after.PID != before.PID || after.EndedAt != 0 {
		t.Fatalf("expected the original harness under sulky's control: %+v", after)
	}
	e.must(api.MSessionCancel, api.Target{Session: before.ID}, nil)
	e.waitState("app", attention.AwaitingInput)
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Session: before.ID}, Text: "back"}, nil)
	e.waitSummary("app", "echo: back")
}

// TestReclaimAfterShimKilledMidTurn: a shim killed while its turn waits on
// an approval logs no harness_exit. The reclaimed process's start ends
// that turn and closes the approval in the fold, so the session awaits
// input, nothing of the dead process stays open, and a prompt goes through.
func TestReclaimAfterShimKilledMidTurn(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "app")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth = "provider"

[project.app]
harness = "fake"
[[project.app.repo]]
name = "app"
path = %q
`, fakeBin, repo))
	e.startDaemon()
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "app", Prompt: "PERMIT"}, nil)
	s := e.waitState("app", attention.NeedsApproval)
	e.waitApproval("app")

	shims := shimPIDs(t, s.ID)
	for _, p := range shims {
		_ = syscall.Kill(p, syscall.SIGKILL)
	}
	_ = syscall.Kill(s.PID, syscall.SIGKILL)
	e.eventually(5*time.Second, "shim and harness still alive", func() bool {
		return !alive(s.PID) && !slices.ContainsFunc(shims, alive)
	})
	e.waitEnded("app")

	var rc supervisor.ReclaimResult
	e.must(api.MSessionReclaim, api.Target{Workspace: "app"}, &rc)
	if !rc.Restored {
		t.Fatalf("reclaim: %+v", rc)
	}
	e.waitState("app", attention.AwaitingInput)
	var open []store.Approval
	e.must(api.MApprovalList, api.ApprovalListParams{Session: s.ID}, &open)
	if len(open) != 0 {
		t.Fatalf("the killed process's approvals are still open: %+v", open)
	}
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Session: s.ID}, Text: "back"}, nil)
	e.waitSummary("app", "echo: back")
}

// TestEndedWithSystem: a shutdown or logout takes every harness down
// without sulky asking, which the log shows as an unexpected exit. Within
// the window before such a record (SULKY_TEST_SYSTEM_ENDS stands in for the
// system's own) the next daemon settles them as stopped, whether the exit
// was logged (the daemon watched) or the shim went down with it; an end
// outside the window stays an error.
func TestEndedWithSystem(t *testing.T) {
	e := newEnv(t)
	repos := t.TempDir()
	cfg := fmt.Sprintf("[harness.fake]\ncommand = [%q]\nauth = \"provider\"\n", fakeBin)
	for _, p := range []string{"a", "b", "c", "d"} {
		gitRepo(t, filepath.Join(repos, p))
		cfg += fmt.Sprintf("\n[project.%s]\nharness = \"fake\"\n[[project.%s.repo]]\nname = %q\npath = %q\n", p, p, p, filepath.Join(repos, p))
	}
	e.writeConfig(cfg)
	e.startDaemon()

	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "a", Prompt: "CRASH"}, nil)
	crashed := e.waitState("a", attention.Error)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "b"}, nil)
	e.waitState("b", attention.AwaitingInput)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "c"}, nil)
	e.waitState("c", attention.AwaitingInput)
	e.must(api.MSessionStop, api.Target{Workspace: "c"}, nil)
	e.waitEnded("c")
	e.crash("b") // daemon, shim and harness at once: no harness_exit in b's log

	e.extraEnv = []string{fmt.Sprintf("SULKY_TEST_SYSTEM_ENDS=shutdown@%d", time.Now().UnixMilli()+2000)}
	e.startDaemon()
	for _, ref := range []string{"a", "b"} {
		got := e.session(ref)
		if got.State != attention.Stopped || got.EndedAt == 0 || got.LastErrorMessage == nil ||
			got.LastErrorMessage.ID != msg.EndedWithSystem || got.LastErrorMessage.Args["event"] != "shutdown" {
			t.Fatalf("%s after the shutdown: %+v", ref, got)
		}
	}
	if got := e.session("a"); got.EndedAt != crashed.EndedAt || got.StateSince != crashed.StateSince {
		t.Fatalf("a's end moved: %d/%d, was %d/%d", got.EndedAt, got.StateSince, crashed.EndedAt, crashed.StateSince)
	}
	if got := e.session("c"); got.State != attention.Stopped || got.LastErrorMessage != nil {
		t.Fatalf("c, stopped by the person, changed: %+v", got)
	}
	for _, en := range e.inbox() {
		if en.Workspace == "a/main" || en.Workspace == "b/main" {
			t.Fatalf("ended with the system, still in the inbox: %+v", en)
		}
	}

	// An exit more than EndSlack after the record is the agent's own.
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "d", Prompt: "CRASH"}, nil)
	d := e.waitState("d", attention.Error)
	e.stopDaemon()
	e.extraEnv = []string{fmt.Sprintf("SULKY_TEST_SYSTEM_ENDS=logout@%d", d.StateSince-6000)}
	e.startDaemon()
	if got := e.session("d"); got.State != attention.Error || got.LastErrorMessage == nil || got.LastErrorMessage.ID != msg.HarnessExited {
		t.Fatalf("d, crashed after the logout: %+v", got)
	}
	if !slices.ContainsFunc(e.inbox(), func(en api.InboxEntry) bool { return en.Workspace == "d/main" }) {
		t.Fatalf("d's error is not in the inbox: %+v", e.inbox())
	}
}

// TestFirstPromptLostInRestart: a daemon that ends between the handshake
// and the first prompt leaves the session starting for a prompt that will
// not come. The next daemon sees that and lets the session wait for input.
func TestFirstPromptLostInRestart(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "app")
	gitRepo(t, repo)
	hold := filepath.Join(t.TempDir(), "hold")
	if err := os.WriteFile(hold, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"
env     = { FAKE_NEW_HOLD_FILE = %q }

[project.app]
harness = "fake"
[[project.app.repo]]
name = "app"
path = %q
`, fakeBin, hold, repo))
	e.startDaemon()
	started := make(chan struct{})
	go func() {
		defer close(started)
		_ = e.call(api.MSessionStart, api.SessionStartParams{Workspace: "app", Prompt: "lost"}, nil)
	}()
	e.eventually(10*time.Second, "session/new on its way", func() bool {
		var evs api.SessionEventsResult
		if e.call(api.MSessionEvents, api.SessionEventsParams{Target: api.Target{Workspace: "app"}}, &evs) != nil {
			return false
		}
		return slices.ContainsFunc(evs.Events, func(ev store.Event) bool { return ev.Method == "session/new" })
	})
	s := e.session("app")
	e.killDaemon()
	<-started
	if err := os.Remove(hold); err != nil {
		t.Fatal(err)
	}
	// The shim logs the agent's answer with nobody attached.
	e.eventually(10*time.Second, "the answer in the log", func() bool {
		b, _ := os.ReadFile(e.layout.Events(s.ID))
		return strings.Contains(string(b), "available_commands_update")
	})

	e.startDaemon()
	e.waitState("app", attention.AwaitingInput)
	if n := e.countEvents("app", "session/prompt"); n != 0 {
		t.Fatalf("%d prompts went out after the restart", n)
	}
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "app"}, Text: "again"}, nil)
	e.waitSummary("app", "echo: again")
}
