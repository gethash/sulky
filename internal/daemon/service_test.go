package daemon_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/testenv"
)

// TestDaemonPath covers [daemon] path: a daemon started by launchd has
// a minimal PATH, so harness commands are found through the configured one,
// which also reaches the harness; config.set_path edits config.toml as text
// and applies on reload; an empty path brings the start PATH back.
func TestDaemonPath(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "app")
	gitRepo(t, repo)
	bin := filepath.Join(testenv.Home(t), "bin") // short: the reply is summarised
	os.MkdirAll(bin, 0o755)
	if err := os.Symlink(fakeBin, filepath.Join(bin, "pathagent")); err != nil {
		t.Fatal(err)
	}
	startPath := os.Getenv("PATH")
	configured := bin + ":/usr/bin:/bin" // git for the main workspace
	e.writeConfig(fmt.Sprintf(`# my settings
[daemon]
path = %q

[harness.fake]
command = ["pathagent"]
auth    = "provider"

[project.app]
harness = "fake"
[[project.app.repo]]
name = "app"
path = %q
`, configured, repo))
	e.startDaemon()

	var pr api.ConfigPathResult
	e.must(api.MConfigPath, nil, &pr)
	if pr.Configured != configured || pr.Effective != configured {
		t.Fatalf("config.path: %+v", pr)
	}
	var s store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "app", Prompt: "ENV:PATH"}, &s)
	e.waitSummary("app", "PATH="+configured)

	// Without the configured PATH the command is no longer found.
	pr = api.ConfigPathResult{} // configured is omitted when empty
	e.must(api.MConfigSetPath, api.ConfigSetPathParams{Path: ""}, &pr)
	if pr.Configured != "" || pr.Effective != startPath {
		t.Fatalf("after reset: %+v", pr)
	}
	var hs []api.HarnessInfo
	e.must(api.MHarnessList, nil, &hs)
	for _, h := range hs {
		if h.Name == "fake" && (h.Installed || !strings.Contains(h.Error, "not found in PATH")) {
			t.Fatalf("pathagent must not be found without [daemon] path: %+v", h)
		}
	}

	e.must(api.MConfigSetPath, api.ConfigSetPathParams{Path: bin}, &pr)
	if pr.Effective != bin {
		t.Fatalf("after set: %+v", pr)
	}
	b, _ := os.ReadFile(filepath.Join(e.layout.Home, "config.toml"))
	if !strings.HasPrefix(string(b), "# my settings\n[daemon]\npath = ") || strings.Count(string(b), "path = ") != 2 { // daemon + repo
		t.Fatalf("config.toml:\n%s", b)
	}
	if err := e.call(api.MConfigSetPath, api.ConfigSetPathParams{Path: "a\nb"}, nil); err == nil {
		t.Fatal("a path with a newline must be refused")
	}
}

// TestDaemonLogFlag: with --log (launchd) the daemon writes its output to
// logs/sulky.log itself instead of stdout/stderr.
func TestDaemonLogFlag(t *testing.T) {
	e := newEnv(t)
	e.args = []string{"--log"}
	e.writeConfig("")
	e.startDaemon()
	e.stopDaemon()
	logf, _ := os.ReadFile(e.layout.DaemonLog())
	if !strings.Contains(string(logf), "sulky daemon ready") || !strings.Contains(string(logf), "sulky daemon stopped") {
		t.Fatalf("logs/sulky.log:\n%s", logf)
	}
	if out, _ := os.ReadFile(filepath.Join(e.layout.Home, "daemon-test.log")); len(out) > 0 {
		t.Fatalf("stdout/stderr should stay empty, got:\n%s", out)
	}
}

// TestUpdateUnderRunningSession checks that an update can replace the
// sulky binary while a session runs. The new daemon (another version)
// reattaches to the old shim, which keeps running the old code, and drives
// it; the session records which shim runs it until a reclaim starts a new
// one from the new binary.
func TestUpdateUnderRunningSession(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "app")
	gitRepo(t, repo)
	dir, err := os.MkdirTemp(bins.Dir, "app") // under bins.Dir: the leak check covers it
	if err != nil {
		t.Fatal(err)
	}
	e.bin = filepath.Join(dir, "sulky")
	if err := bins.BuildSulky(e.bin, "v1.0.0"); err != nil {
		t.Fatal(err)
	}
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
	var s store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "app", Prompt: "hello"}, &s)
	before := e.waitSummary("app", "echo: hello")
	if before.ShimVersion != "v1.0.0" {
		t.Fatalf("shim version before the update: %+v", before)
	}

	// The update: a new binary replaces the old one (a new inode, as when
	// an app bundle is replaced), then the daemon restarts.
	e.stopDaemon()
	if err := bins.BuildSulky(e.bin+".new", "v1.1.0"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(e.bin+".new", e.bin); err != nil {
		t.Fatal(err)
	}
	e.startDaemon()
	var v api.VersionResult
	e.must(api.MVersion, nil, &v)
	if v.Daemon != "v1.1.0" {
		t.Fatalf("daemon version after the update: %s", v.Daemon)
	}
	after := e.session("app")
	if after.PID != before.PID || after.ShimVersion != "v1.0.0" || after.EndedAt != 0 {
		t.Fatalf("session after the update: %+v (before %+v)", after, before)
	}
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "app"}, Text: "again"}, nil)
	e.waitSummary("app", "echo: again")
	var check api.SystemCheckResult
	e.must(api.MSystemCheck, nil, &check)
	for _, it := range check.Items {
		if it.ID == "shims" && (it.Status != api.CheckInfo || !strings.Contains(it.Detail, before.ID+" (v1.0.0)")) {
			t.Fatalf("system.check after the update: %+v", it)
		}
	}

	// Stop through the old shim; a reclaim starts a shim of the new binary.
	e.must(api.MSessionStop, api.Target{Workspace: "app"}, nil)
	e.waitEnded("app")
	e.must(api.MSessionReclaim, api.Target{Workspace: "app"}, nil)
	e.eventually(10*time.Second, "reclaimed session on the new shim", func() bool {
		x := e.session("app")
		return x.EndedAt == 0 && x.ShimVersion == "v1.1.0"
	})
}

// TestHelperOnScriptPath covers a daemon that runs from an app
// bundle (sulky.app/Contents/Helpers/sulky) puts that folder at the end of
// the PATH of workspace scripts and shells, so `sulky` works there without
// the /usr/local/bin link.
func TestHelperOnScriptPath(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "app")
	gitRepo(t, repo)
	os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("path.txt\n"), 0o644)
	dir, err := os.MkdirTemp(bins.Dir, "bundle") // under bins.Dir: the leak check covers it
	if err != nil {
		t.Fatal(err)
	}
	helpers := filepath.Join(dir, "sulky.app", "Contents", "Helpers")
	os.MkdirAll(helpers, 0o755)
	data, err := os.ReadFile(sulkyBin)
	if err != nil {
		t.Fatal(err)
	}
	e.bin = filepath.Join(helpers, "sulky")
	if err := os.WriteFile(e.bin, data, 0o755); err != nil {
		t.Fatal(err)
	}
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.app]
harness = "fake"
setup   = "printf %%s \"$PATH\" > path.txt"
[[project.app.repo]]
name = "app"
path = %q
`, fakeBin, repo))
	e.startDaemon()
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "app", Name: "a"}, nil)
	w := e.waitWS("app/a", store.WSReady)
	got, err := os.ReadFile(filepath.Join(w.Path, "path.txt"))
	if err != nil {
		t.Fatal(err)
	}
	// Resolved: TMPDIR may lie under a symlink (/var → /private/var).
	real, _ := filepath.EvalSymlinks(helpers)
	elems := filepath.SplitList(string(got))
	if !slices.Contains(elems, real) || elems[0] == real {
		t.Fatalf("PATH of the setup script should end with %s:\n%s", real, got)
	}
}

// TestSystemCheck covers system.check: who started the daemon,
// the PATH under launchd, harnesses that are missing, not logged in or
// without a key – errors only for harnesses a project uses.
func TestSystemCheck(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "app")
	gitRepo(t, repo)
	e.extraEnv = []string{"XPC_SERVICE_NAME=io.sulky.daemon"} // as launchd sets it for the app's agent
	keyfile := filepath.Join(e.layout.Home, "keys.json")
	os.WriteFile(keyfile, []byte(`{"fake-login":"x"}`), 0o600)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%[1]q]
auth    = "subscription"
login   = ["keychain:fake-login", "file:~/.fake/login"]
resume  = "cd {cwd} && sulky-no-such-tool resume {id}"
resume_install = "brew install sulky-no-such-tool"

[harness.keyed]
command = [%[1]q]
auth    = "api_key"
resume  = "cd {cwd} && git log {id}"

[harness.ghost]
command = ["/nonexistent/agent"]
auth    = "provider"

[harness.spare]
command = ["/nonexistent/spare"]
auth    = "provider"

[project.app]
harness = "fake"
[[project.app.repo]]
name = "app"
path = %[2]q

[project.other]
harness = "ghost"
[[project.other.repo]]
name = "app"
path = %[2]q

[project.third]
harness = "keyed"
[[project.third.repo]]
name = "app"
path = %[2]q
`, fakeBin, repo))
	e.startDaemon()
	check := func() (api.SystemCheckResult, map[string]api.CheckItem) {
		var r api.SystemCheckResult
		e.must(api.MSystemCheck, nil, &r)
		items := map[string]api.CheckItem{}
		for _, it := range r.Items {
			items[it.ID] = it
		}
		return r, items
	}
	r, items := check()
	if r.Owner != "app" || r.API != api.Version || r.Daemon != "dev" {
		t.Fatalf("result: %+v", r)
	}
	// harness.list says where the login was found.
	var hs []api.HarnessInfo
	e.must(api.MHarnessList, nil, &hs)
	for _, h := range hs {
		switch h.Name {
		case "fake":
			if h.Login != "keychain item fake-login" || !h.LoginChecked {
				t.Errorf("fake's login: %+v", h)
			}
		case "keyed":
			if h.Login != "" || h.LoginChecked {
				t.Errorf("a harness without login places checks none: %+v", h)
			}
		}
	}
	want := map[string]string{
		"daemon":           api.CheckOK,
		"path":             api.CheckWarn, // launchd without [daemon] path
		"git":              api.CheckOK,
		"harness:fake":     api.CheckOK, // logged in (keychain item)
		"harness:keyed":    api.CheckError,
		"harness:ghost":    api.CheckError, // used, not installed
		"harness:spare":    api.CheckInfo,  // not installed, but unused
		"harness:claude":   "",             // depends on the machine
		"harness:opencode": "",
		"shims":            api.CheckOK,
		"handoff:fake":     api.CheckWarn, // used, its resume program is missing
		"handoff:keyed":    api.CheckOK,   // git
		"handoff:codex":    "",
	}
	for id, status := range want {
		it, ok := items[id]
		if !ok {
			t.Errorf("no item %s in %+v", id, r.Items)
			continue
		}
		if status != "" && it.Status != status {
			t.Errorf("%s: status %s, want %s (%s)", id, it.Status, status, it.Detail)
		}
	}
	if it := items["handoff:fake"]; it.Fix != "brew install sulky-no-such-tool" || !strings.Contains(it.Detail, "sulky-no-such-tool") {
		t.Errorf("handoff:fake: %+v", it)
	}
	if _, ok := items["handoff:ghost"]; ok {
		t.Error("a harness without resume template gets no handoff item")
	}
	if items["path"].Fix == "" || items["harness:keyed"].Fix != "sulky harness key set keyed" {
		t.Errorf("fixes: path %q, keyed %q", items["path"].Fix, items["harness:keyed"].Fix)
	}

	// Without the login the used harness warns; [daemon] path clears the
	// PATH warning.
	os.WriteFile(keyfile, []byte(`{"keyed":"sk-1"}`), 0o600)
	e.must(api.MConfigSetPath, api.ConfigSetPathParams{Path: os.Getenv("PATH")}, nil)
	_, items = check()
	if it := items["harness:fake"]; it.Status != api.CheckWarn || !strings.Contains(it.Detail, "no login found") {
		t.Errorf("harness:fake without login: %+v", it)
	}
	if it := items["harness:keyed"]; it.Status != api.CheckOK {
		t.Errorf("harness:keyed with key: %+v", it)
	}
	if it := items["path"]; it.Status != api.CheckOK {
		t.Errorf("path with [daemon] path: %+v", it)
	}
}

// TestNotificationClaim checks that every notification is published
// on the topic "notify" with what a client can do right in it; while a
// connection holds notify.claim, Notification Center is left to it, and it
// comes back when the claim ends with the connection.
func TestNotificationClaim(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "app")
	gitRepo(t, repo)
	posted := filepath.Join(e.layout.Home, "osascript.log")
	fake := filepath.Join(e.layout.Home, "osascript")
	os.WriteFile(fake, []byte("#!/bin/sh\necho \"$@\" >> "+posted+"\n"), 0o755)
	e.extraEnv = []string{"SULKY_TEST_OSASCRIPT=" + fake, "SULKY_TEST_NOTIFY_SETTLE=300ms"}
	e.writeConfig(fmt.Sprintf(`
[notify]
macos        = true
min_interval = "0s"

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

	c, err := api.Dial(e.layout.APISocket())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	var claim api.NotifyClaimResult
	if err := c.Call(ctx, api.MSubscribe, api.SubscribeParams{Topics: []string{"notify"}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Call(ctx, api.MNotifyClaim, nil, &claim); err != nil || claim.Claims != 1 {
		t.Fatalf("claim: %+v %v", claim, err)
	}
	if err := c.Call(ctx, api.MNotifyClaim, nil, &claim); err != nil || claim.Claims != 1 { // idempotent per connection
		t.Fatalf("second claim: %+v %v", claim, err)
	}
	next := func(state string) api.Notification {
		t.Helper()
		timeout := time.After(10 * time.Second)
		for {
			select {
			case ev := <-c.Events:
				if ev.Type != bus.Notification {
					t.Fatalf("topic notify delivered %s", ev.Type)
				}
				var n api.Notification
				b, _ := json.Marshal(ev.Data)
				json.Unmarshal(b, &n)
				if n.State == state {
					return n
				}
			case <-timeout:
				t.Fatalf("no %s notification", state)
			}
		}
	}

	var s store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "app", Prompt: "PERMIT"}, &s)
	n := next(attention.NeedsApproval)
	if n.SessionID != s.ID || n.Workspace != "app/main" || n.ApprovalID == "" || n.Priority != "high" ||
		!slices.Contains(n.Actions, "allow_once") || !slices.Contains(n.Actions, "reject_once") {
		t.Fatalf("approval notification: %+v", n)
	}
	// The client acts on it like a notification button would.
	if err := c.Call(ctx, api.MApprovalDecide, api.ApprovalDecideParams{ID: n.ApprovalID, Decision: "allow_once"}, nil); err != nil {
		t.Fatal(err)
	}
	if n := next(attention.AwaitingInput); !slices.Equal(n.Actions, []string{api.ActionReply}) {
		t.Fatalf("input notification: %+v", n)
	}
	// The senders run right after the event, so a post of these two may
	// still come; the count at the end catches it.
	if b, err := os.ReadFile(posted); err == nil {
		t.Fatalf("Notification Center was used despite the claim:\n%s", b)
	}

	// The claim ends with the connection: Notification Center again.
	c.Close()
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "app"}, Text: "PERMIT"}, nil)
	e.eventually(10*time.Second, "notification via osascript after the claim ended", func() bool {
		b, _ := os.ReadFile(posted)
		return strings.Contains(string(b), "display notification") && strings.Contains(string(b), "Approval needed")
	})
	// Posted a settle time after the claim ended, so any post during the
	// claim is in the log before it.
	if b, _ := os.ReadFile(posted); strings.Count(string(b), "display notification") != 1 {
		t.Fatalf("Notification Center was used despite the claim:\n%s", b)
	}
}

// A daemon inside sulky.app posts to Notification Center through the app's
// poster, so it shows as sulky; when macOS says no for sulky, nothing goes
// out and `sulky notify test` says why.
func TestNotificationThroughApp(t *testing.T) {
	e := newEnv(t)
	stdin := filepath.Join(e.layout.Home, "poster.json")
	code := filepath.Join(e.layout.Home, "poster.code")
	posted := filepath.Join(e.layout.Home, "osascript.log")
	poster := filepath.Join(e.layout.Home, "Sulky")
	osa := filepath.Join(e.layout.Home, "osascript")
	os.WriteFile(poster, []byte("#!/bin/sh\ncat > "+stdin+"\nexit $(cat "+code+")\n"), 0o755)
	os.WriteFile(osa, []byte("#!/bin/sh\necho \"$@\" >> "+posted+"\n"), 0o755)
	os.WriteFile(code, []byte("0"), 0o644)
	e.extraEnv = []string{"SULKY_TEST_OSASCRIPT=" + osa, "SULKY_TEST_APP_POSTER=" + poster}
	e.writeConfig("[notify]\nmacos = true\n")
	e.startDaemon()

	send := func() api.NotifySend {
		t.Helper()
		var r api.NotifyTestResult
		e.must(api.MNotifyTest, api.NotifyTestParams{Sender: "macos"}, &r)
		if len(r.Sent) != 1 {
			t.Fatalf("notify test: %+v", r)
		}
		return r.Sent[0]
	}
	if r := send(); r.Status != "sent" {
		t.Fatalf("through the app: %+v", r)
	}
	var n api.Notification
	if b, err := os.ReadFile(stdin); err != nil || json.Unmarshal(b, &n) != nil || !n.Test || len(n.Lines) == 0 {
		t.Fatalf("poster's stdin: %+v %v", n, err)
	}
	os.WriteFile(code, []byte("4"), 0o644)
	if r := send(); r.Status != "skipped" || !strings.Contains(r.Detail, "System Settings") {
		t.Fatalf("denied for sulky: %+v", r)
	}
	if _, err := os.Stat(posted); err == nil {
		t.Fatal("osascript posted around the poster")
	}
}
