package daemon_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/terminal"
	"github.com/gethash/sulky/internal/testenv"
	"github.com/gethash/sulky/internal/workspace"
)

func (e *env) workspace(ref string) store.Workspace {
	e.t.Helper()
	proj, name, _ := strings.Cut(ref, "/")
	var wss []store.Workspace
	e.must(api.MWorkspaceList, api.WorkspaceListParams{Project: proj}, &wss)
	for _, w := range wss {
		if w.Name == name {
			return w
		}
	}
	e.t.Fatalf("workspace %s not found", ref)
	return store.Workspace{}
}

func (e *env) waitWS(ref, state string) store.Workspace {
	e.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	var w store.Workspace
	for time.Now().Before(deadline) {
		if w = e.workspace(ref); w.State == state {
			return w
		}
		time.Sleep(100 * time.Millisecond)
	}
	e.t.Fatalf("%s: want %s, have %s (%s)", ref, state, w.State, w.StateDetail)
	return w
}

// devServerEnv turns the test binary into a project's dev server
// (TestMain): it serves on the address the variable names, so the run
// script needs nothing installed besides the binary under test.
const devServerEnv = "SULKY_TEST_DEVSERVER"

// devServerRun is the run script that starts the dev server on the
// workspace's $PORT.
func devServerRun(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil || strings.Contains(exe, "'") {
		t.Fatalf("test binary %q: %v", exe, err)
	}
	return fmt.Sprintf("%s=127.0.0.1:$PORT exec '%s'", devServerEnv, exe)
}

// serveDev answers every request with 200 until the process is killed.
func serveDev(addr string) {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("serving on", l.Addr())
	err = http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprintln(w, "ok") }))
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

func httpOK(port int) bool {
	c := http.Client{Timeout: 500 * time.Millisecond}
	resp, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/", port))
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == 200
}

func TestStartWaitsForArchive(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "web")
	gitRepo(t, repo)
	reached := filepath.Join(e.layout.Home, "teardown-entered")
	release := filepath.Join(e.layout.Home, "teardown-release")
	teardown := fmt.Sprintf("touch %q; while [ ! -e %q ]; do sleep 0.05; done", reached, release)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth = "provider"

[project.web]
harness = "fake"
teardown = %q
[[project.web.repo]]
name = "web"
path = %q
`, fakeBin, teardown, repo))
	e.startDaemon()
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "task"}, &w)
	archived := make(chan error, 1)
	go func() { archived <- e.call(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: w.Ref()}, nil) }()
	defer os.WriteFile(release, nil, 0o600)
	e.eventually(5*time.Second, "teardown entered", func() bool {
		_, err := os.Stat(reached)
		return err == nil
	})
	c, err := api.Dial(e.layout.APISocket())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	err = c.Call(ctx, api.MSessionStart, api.SessionStartParams{Workspace: w.Ref(), Prompt: "hello"}, nil)
	c.Close()
	if err != context.DeadlineExceeded {
		t.Fatalf("start should wait for archive and respect cancellation: %v", err)
	}
	if err := os.WriteFile(release, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := <-archived; err != nil {
		t.Fatal(err)
	}
	var history api.WorkspaceSessionsResult
	e.must(api.MWorkspaceSessions, api.WorkspaceSessionsParams{Workspace: w.ID}, &history)
	if len(history.Sessions) != 0 {
		t.Fatalf("archived workspace got a session: %+v", history.Sessions)
	}
}

// TestWorkspaceRuntime covers port blocks, copy_files, setup/run/teardown,
// terminals, diff, open and archive. Acceptance: two workspaces of the same
// project run their dev server at the same time without port conflict.
func TestWorkspaceRuntime(t *testing.T) {
	e := newEnv(t)
	home := e.layout.Home
	repos := t.TempDir()
	site := filepath.Join(repos, "site")
	gitRepo(t, site)
	os.WriteFile(filepath.Join(site, ".gitignore"), []byte(".env\nsetup.txt\nsetup-env.txt\n"), 0o644)
	os.WriteFile(filepath.Join(site, "index.html"), []byte("hello\n"), 0o644)
	for _, args := range [][]string{{"add", "."}, {"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "site"}} {
		exec.Command("git", append([]string{"-C", site}, args...)...).Run()
	}
	os.WriteFile(filepath.Join(site, ".env"), []byte("TOKEN=abc\n"), 0o600)
	bad := filepath.Join(repos, "bad")
	gitRepo(t, bad)

	// Setup waits for a gate file, so the test controls how long it runs.
	gate := filepath.Join(home, "setup-gate")
	from, to := testenv.PortRange(t, 100, 10)
	cfg := fmt.Sprintf(`
[daemon]
port_range = [%d, %d]
port_block = 10

[notify]
macos = false

[harness.fake]
command = [%q]
auth    = "provider"

[project.web]
harness    = "fake"
copy_files = [".env"]
setup      = "while [ ! -e %s ]; do sleep 0.05; done; env > setup-env.txt; echo setup-ran > setup.txt && cat .env"
run        = %q
teardown   = "echo bye-$SULKY_WORKSPACE >> %s/teardown.log"
[[project.web.repo]]
name = "site"
path = %q

[project.bad]
harness = "fake"
setup   = "echo broken; exit 7"
[[project.bad.repo]]
name = "bad"
path = %q
`, from, to, fakeBin, gate, devServerRun(t), home, site, bad)
	e.writeConfig(cfg)
	// Secrets in the daemon's environment must not reach workspace scripts.
	e.extraEnv = []string{"ANTHROPIC_API_KEY=sk-leak", "GH_TOKEN=ghp-leak"}
	e.startDaemon()

	// --- the dry run: what workspace.create would make, nothing made ---
	var pre store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "a", DryRun: true}, &pre)
	if pre.ID != "" || pre.State != store.WSSettingUp || pre.PortBase == 0 || len(pre.Repos) != 1 || pre.Repos[0].Branch != "sulky/a" {
		t.Fatalf("dry run: %+v", pre)
	}

	// --- create two workspaces: setup, copy_files, distinct port blocks ---
	var a, b store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "a"}, &a)
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "b"}, &b)
	if a.State != store.WSSettingUp {
		t.Fatalf("state after create: %s", a.State)
	}
	if err := e.call(api.MSessionStart, api.SessionStartParams{Workspace: "web/a"}, nil); err == nil || !strings.Contains(err.Error(), "setup") {
		t.Fatalf("session start during setup must be refused: %v", err)
	}
	// ...unless it is held for the end of the setup.
	var held store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/b", Prompt: "ENV", AfterSetup: true}, &held)
	if held.ID != "" || !e.workspace("web/b").StartPending {
		t.Fatalf("held start: %+v, workspace %+v", held, e.workspace("web/b"))
	}
	os.WriteFile(gate, nil, 0o600)
	a, b = e.waitWS("web/a", store.WSReady), e.waitWS("web/b", store.WSReady)
	e.eventually(10*time.Second, "the held session's reply", func() bool {
		var s store.Session
		return e.call(api.MSessionGet, api.Target{Workspace: "web/b"}, &s) == nil &&
			s.State == attention.AwaitingInput && strings.HasPrefix(s.LastSummary, "PORT=")
	})
	if e.workspace("web/b").StartPending {
		t.Fatal("still pending after the start")
	}
	e.must(api.MSessionStop, api.Target{Workspace: "web/b"}, nil)
	e.waitEnded("web/b")
	main := e.workspace("web/main")
	if a.PortBase == 0 || b.PortBase == 0 || a.PortBase == b.PortBase || main.PortBase == a.PortBase {
		t.Fatalf("ports: main=%d a=%d b=%d", main.PortBase, a.PortBase, b.PortBase)
	}
	for _, w := range []store.Workspace{a, b} {
		if got, _ := os.ReadFile(filepath.Join(w.Path, "setup.txt")); string(got) != "setup-ran\n" {
			t.Fatalf("%s: setup did not run in the worktree", w.Ref())
		}
		if got, _ := os.ReadFile(filepath.Join(w.Path, ".env")); string(got) != "TOKEN=abc\n" {
			t.Fatalf("%s: .env not copied", w.Ref())
		}
		env, _ := os.ReadFile(filepath.Join(w.Path, "setup-env.txt"))
		if strings.Contains(string(env), "leak") || !strings.Contains(string(env), fmt.Sprintf("PORT=%d", w.PortBase)) {
			t.Fatalf("%s: setup environment:\n%s", w.Ref(), env)
		}
	}

	// --- acceptance: both dev servers at once ---
	var ia, ib terminal.Info
	e.must(api.MWorkspaceRun, api.WorkspaceRunParams{Workspace: "web/a"}, &ia)
	e.must(api.MWorkspaceRun, api.WorkspaceRunParams{Workspace: "web/b"}, &ib)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) && !(httpOK(a.PortBase) && httpOK(b.PortBase)) {
		time.Sleep(200 * time.Millisecond)
	}
	if !httpOK(a.PortBase) || !httpOK(b.PortBase) {
		// The run terminals' output says why (port taken, a failed start).
		var terms []terminal.Info
		e.call(api.MTerminalList, api.WorkspaceRef{}, &terms)
		var out strings.Builder
		for _, ti := range terms {
			if ti.Name != "run" {
				continue
			}
			exit := "-"
			if ti.ExitCode != nil {
				exit = fmt.Sprint(*ti.ExitCode)
			}
			var att api.TerminalAttachResult
			err := e.call(api.MTerminalAttach, api.TerminalID{ID: ti.ID}, &att)
			fmt.Fprintf(&out, "\n--- %s running=%v exit=%s (attach err %v):\n%s", ti.ID, ti.Running, exit, err, att.Snapshot)
		}
		t.Fatalf("dev servers not reachable on %d and %d%s", a.PortBase, b.PortBase, out.String())
	}

	// --- the agent sees the workspace port ---
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/a", Prompt: "ENV"}, nil)
	deadline = time.Now().Add(5 * time.Second)
	want := fmt.Sprintf("PORT=%d", a.PortBase)
	for time.Now().Before(deadline) && e.session("web/a").LastSummary != want {
		time.Sleep(50 * time.Millisecond)
	}
	if got := e.session("web/a").LastSummary; got != want {
		t.Fatalf("agent env: %q, want %q", got, want)
	}

	// --- interactive shell terminal ---
	c, err := api.Dial(e.layout.APISocket())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var sh terminal.Info
	if err := c.Call(ctx, api.MTerminalOpen, api.TerminalOpenParams{Workspace: "web/a"}, &sh); err != nil {
		t.Fatal(err)
	}
	var att api.TerminalAttachResult
	if err := c.Call(ctx, api.MTerminalAttach, api.TerminalID{ID: sh.ID}, &att); err != nil {
		t.Fatal(err)
	}
	if err := c.Call(ctx, api.MTerminalWrite, api.TerminalWriteParams{ID: sh.ID, Data: []byte("echo \"port:$PORT:$(pwd)\"; exit 4\n")}, nil); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	out.Write(att.Snapshot)
	exitCode := -1
	for exitCode < 0 {
		select {
		case m := <-c.Notifications:
			switch m.Method {
			case api.NTerminalOutput:
				var o api.TerminalOutput
				json.Unmarshal(m.Params, &o)
				out.Write(o.Data)
			case api.NTerminalExit:
				var x api.TerminalExit
				json.Unmarshal(m.Params, &x)
				exitCode = x.Code
			}
		case <-ctx.Done():
			t.Fatalf("terminal timeout; output %q", out.String())
		}
	}
	if exitCode != 4 || !strings.Contains(out.String(), fmt.Sprintf("port:%d:", a.PortBase)) {
		t.Fatalf("shell: exit=%d out=%q", exitCode, out.String())
	}

	// --- diff and open ---
	os.WriteFile(filepath.Join(a.Path, "index.html"), []byte("changed\n"), 0o644)
	os.WriteFile(filepath.Join(a.Path, "new.txt"), []byte("new\n"), 0o644)
	var diffs []workspace.RepoDiff
	e.must(api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: "web/a", Patch: true}, &diffs)
	if len(diffs) != 1 || strings.Join(diffs[0].Files, ",") != "index.html,new.txt" || !strings.Contains(diffs[0].Patch, "+changed") {
		t.Fatalf("diff: %+v", diffs)
	}
	var open api.WorkspaceOpenResult
	e.must(api.MWorkspaceOpen, api.WorkspaceRef{Workspace: "web/a"}, &open)
	if open.Target != a.Path {
		t.Fatalf("open target %s", open.Target)
	}
	e.must(api.MWorkspaceOpen, api.WorkspaceOpenParams{Workspace: "web/a", Path: "index.html", Line: 2}, &open)
	if open.File != filepath.Join(a.Path, "index.html") || open.Line != 2 {
		t.Fatalf("open file: %+v", open)
	}
	for _, bad := range []string{"../../../etc/passwd", "/etc/passwd", "nope.html"} {
		if err := e.call(api.MWorkspaceOpen, api.WorkspaceOpenParams{Workspace: "web/a", Path: bad}, nil); err == nil {
			t.Errorf("open %s: no error", bad)
		}
	}
	var files api.WorkspaceFilesResult
	e.must(api.MWorkspaceFiles, api.WorkspaceFilesParams{Workspace: "web/a"}, &files)
	var listed []string
	for _, f := range files.Entries {
		listed = append(listed, f.Name+":"+f.Status)
	}
	if !slices.Contains(listed, "index.html:M") || !slices.Contains(listed, "new.txt:?") {
		t.Fatalf("files: %v", listed)
	}
	if err := e.call(api.MWorkspaceFiles, api.WorkspaceFilesParams{Workspace: "web/a", Repo: "nope"}, nil); err == nil {
		t.Fatal("files of an unknown repo")
	}

	// --- archive: refused while a session is active / dirty; teardown runs ---
	if err := e.call(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/a", Force: true}, nil); err == nil {
		t.Fatal("archive with active session must fail")
	}
	e.must(api.MSessionStop, api.Target{Workspace: "web/a"}, nil)
	e.waitState("web/a", attention.Stopped)
	e.waitEnded("web/a")
	if err := e.call(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/a"}, nil); err == nil || !strings.Contains(err.Error(), "uncommitted") {
		t.Fatalf("dirty archive must fail: %v", err)
	}
	var chk api.WorkspaceArchiveCheckResult
	e.must(api.MWorkspaceArchiveCheck, api.WorkspaceArchiveParams{Workspace: "web/a"}, &chk)
	if len(chk.Checks) != 1 || chk.Checks[0].Kind != "changes" || chk.Checks[0].OK {
		t.Fatalf("dirty dry run: %+v", chk)
	}
	if m := chk.Checks[0].Message; m == nil || m.ID != msg.UncommittedChanges || m.Args["repo"] != chk.Checks[0].Repo {
		t.Fatalf("dirty check message: %+v", m)
	}
	var ar api.WorkspaceArchiveResult
	// Committed, the branch has not landed: --delete-branch is refused, and
	// still before the teardown.
	for _, args := range [][]string{{"add", "-A"}, {"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-q", "-m", "work"}} {
		if out, err := exec.Command("git", append([]string{"-C", a.Path}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	if err := e.call(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/a", DeleteBranch: true}, nil); err == nil || !strings.Contains(err.Error(), "not merged into its base") {
		t.Fatalf("unlanded branch: %v", err)
	}
	if log, _ := os.ReadFile(filepath.Join(home, "teardown.log")); len(log) != 0 {
		t.Fatalf("a dry run or refusal ran teardown: %q", log)
	}
	if !httpOK(a.PortBase) {
		t.Fatal("a refused archive stopped the dev server")
	}
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/a", Force: true}, &ar)
	if ar.Teardown != "ok" {
		t.Fatalf("teardown: %q", ar.Teardown)
	}
	if log, _ := os.ReadFile(filepath.Join(home, "teardown.log")); string(log) != "bye-web/a\n" {
		t.Fatalf("teardown log %q", log)
	}
	if httpOK(a.PortBase) {
		t.Fatal("dev server of archived workspace still running")
	}
	if !httpOK(b.PortBase) {
		t.Fatal("other workspace's dev server must keep running")
	}
	if _, err := os.Stat(a.Path); !os.IsNotExist(err) {
		t.Fatal("worktree not removed")
	}
	var again store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "a"}, &again)
	if again.PortBase != a.PortBase {
		t.Fatalf("freed port block should be reused: %d vs %d", again.PortBase, a.PortBase)
	}
	e.waitWS("web/a", store.WSReady)

	// --- failing setup ---
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "bad", Name: "x"}, nil)
	bw := e.waitWS("bad/x", store.WSError)
	if !strings.Contains(bw.StateDetail, "exit 7") {
		t.Fatalf("setup error detail %q", bw.StateDetail)
	}
	if err := e.call(api.MSessionStart, api.SessionStartParams{Workspace: "bad/x"}, nil); err == nil {
		t.Fatal("session start in failed workspace must be refused")
	}
	// Held instead, for a rerun that works (a client that starts right
	// after create must not lose the start to a setup that failed faster).
	var heldBad store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "bad/x", Prompt: "hi", AfterSetup: true}, &heldBad)
	if heldBad.ID != "" || !e.workspace("bad/x").StartPending {
		t.Fatalf("start after a failed setup: %+v, workspace %+v", heldBad, e.workspace("bad/x"))
	}
	var ti terminal.Info
	e.must(api.MTerminalOpen, api.TerminalOpenParams{Workspace: "bad/x", Name: "setup"}, &ti)
	if ti.Running || ti.ExitCode == nil || *ti.ExitCode != 7 {
		t.Fatalf("setup terminal %+v", ti)
	}
	e.must(api.MWorkspaceRun, api.WorkspaceRunParams{Workspace: "web/b", Stop: true}, nil)
}

// Terminals live in their shims: a setup that runs while the daemon is
// killed is followed again after the restart, and a dev server keeps its
// process and its output across a hard and a graceful restart.
func TestTerminalsSurviveRestart(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "web")
	gitRepo(t, repo)
	gate := filepath.Join(t.TempDir(), "gate")
	e.writeConfig(fmt.Sprintf(`
[notify]
macos = false

[harness.fake]
command = [%q]
auth    = "provider"

[project.web]
harness = "fake"
setup   = "while [ ! -e %s ]; do sleep 0.05; done; echo setup-done"
run     = "echo server-started; while true; do sleep 1; done"
[[project.web.repo]]
name = "web"
path = %q
`, fakeBin, gate, repo))
	e.startDaemon()
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "a"}, nil)
	e.waitWS("web/a", store.WSSettingUp)

	e.killDaemon()
	e.startDaemon()
	if w := e.workspace("web/a"); w.State != store.WSSettingUp {
		t.Fatalf("a running setup must survive the restart: %s %s", w.State, w.StateDetail)
	}
	os.WriteFile(gate, nil, 0o600)
	e.waitWS("web/a", store.WSReady)

	var run terminal.Info
	e.must(api.MWorkspaceRun, api.WorkspaceRunParams{Workspace: "web/a"}, &run)
	output := func() string {
		var r api.TerminalReadResult
		e.must(api.MTerminalRead, api.TerminalID{ID: run.ID}, &r)
		return string(r.Output)
	}
	e.eventually(10*time.Second, "server output", func() bool { return strings.Contains(output(), "server-started") })
	for _, restart := range []func(){e.killDaemon, e.stopDaemon} {
		restart()
		e.startDaemon()
		var ts []terminal.Info
		e.must(api.MTerminalList, api.WorkspaceRef{Workspace: "web/a"}, &ts)
		i := slices.IndexFunc(ts, func(x terminal.Info) bool { return x.ID == run.ID })
		if i < 0 || !ts[i].Running || ts[i].PID != run.PID || !strings.Contains(output(), "server-started") {
			t.Fatalf("dev server after a restart: %+v (pid before %d), output %q", ts, run.PID, output())
		}
	}
	e.must(api.MTerminalKill, api.TerminalID{ID: run.ID}, nil)
	e.eventually(10*time.Second, "server ended", func() bool {
		var ts []terminal.Info
		e.must(api.MTerminalList, api.WorkspaceRef{Workspace: "web/a"}, &ts)
		i := slices.IndexFunc(ts, func(x terminal.Info) bool { return x.ID == run.ID })
		return i >= 0 && !ts[i].Running
	})
}

// TestNamedTerminals: terminal.open with a new name opens a login shell of
// that name (the drawer's +), with a command runs it there and ends with
// its exit code (the composer's !), and opens it afresh once it ended; the
// scripts' names and a name still running refuse a command.
func TestNamedTerminals(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "web")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.web]
harness = "fake"
run     = "echo server"
[[project.web.repo]]
name = "web"
path = %q
`, fakeBin, repo))
	e.startDaemon()
	info := func(id string) terminal.Info {
		var ts []terminal.Info
		e.must(api.MTerminalList, api.WorkspaceRef{Workspace: "web"}, &ts)
		for _, x := range ts {
			if x.ID == id {
				return x
			}
		}
		return terminal.Info{}
	}
	output := func(id string) string {
		var r api.TerminalReadResult
		e.must(api.MTerminalRead, api.TerminalID{ID: id}, &r)
		return string(r.Output)
	}
	ended := func(id string, code int) {
		t.Helper()
		e.eventually(10*time.Second, id+" ended", func() bool { x := info(id); return !x.Running && x.ExitCode != nil })
		if x := info(id); *x.ExitCode != code {
			t.Fatalf("%s: exit %d, want %d", id, *x.ExitCode, code)
		}
	}

	var npm terminal.Info
	e.must(api.MTerminalOpen, api.TerminalOpenParams{Workspace: "web", Name: "npm", Command: "echo out-$((6*7)); exit 7"}, &npm)
	if npm.Name != "npm" || !strings.HasSuffix(npm.ID, ":npm") {
		t.Fatalf("named terminal: %+v", npm)
	}
	ended(npm.ID, 7)
	if !strings.Contains(output(npm.ID), "out-42") {
		t.Fatalf("command output: %q", output(npm.ID))
	}
	// Ended: the same name runs the next command.
	e.must(api.MTerminalOpen, api.TerminalOpenParams{Workspace: "web", Name: "npm", Command: "echo again"}, &npm)
	ended(npm.ID, 0)
	if out := output(npm.ID); !strings.Contains(out, "again") || strings.Contains(out, "out-42") {
		t.Fatalf("second command's output: %q", out)
	}

	// A new terminal reaches the rows (workspace.changed), as an exit does.
	c, err := api.Dial(e.layout.APISocket())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Call(context.Background(), api.MSubscribe, api.SubscribeParams{Topics: []string{"all"}}, nil); err != nil {
		t.Fatal(err)
	}
	var logs terminal.Info
	e.must(api.MTerminalOpen, api.TerminalOpenParams{Workspace: "web", Name: "logs"}, &logs)
	if !info(logs.ID).Running {
		t.Fatalf("a shell named logs: %+v", info(logs.ID))
	}
	timeout := time.After(5 * time.Second)
	for seen := false; !seen; {
		select {
		case ev := <-c.Events:
			var x struct{ Terminal terminal.Info }
			seen = ev.Type == bus.WorkspaceChanged && decode(ev.Data, &x) == nil && x.Terminal.ID == logs.ID && x.Terminal.Running
		case <-timeout:
			t.Fatal("no workspace.changed for the new terminal")
		}
	}
	var again terminal.Info
	e.must(api.MTerminalOpen, api.TerminalOpenParams{Workspace: "web", Name: "logs"}, &again)
	if again.ID != logs.ID || again.PID != logs.PID {
		t.Fatalf("opening a running name again: %+v, want %+v", again, logs)
	}
	for name, q := range map[string]api.TerminalOpenParams{
		"a command in a running terminal": {Workspace: "web", Name: "logs", Command: "true"},
		"run with a command":              {Workspace: "web", Name: "run", Command: "true"},
		"setup with a command":            {Workspace: "web", Name: "setup", Command: "true"},
		"setup not there":                 {Workspace: "web", Name: "setup"},
		"a name with a space":             {Workspace: "web", Name: "a b"},
		"a name with a colon":             {Workspace: "web", Name: "a:b"},
	} {
		if err := e.call(api.MTerminalOpen, q, nil); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	e.must(api.MTerminalKill, api.TerminalID{ID: logs.ID}, nil)
	e.eventually(10*time.Second, "logs ended", func() bool { return !info(logs.ID).Running })
}
