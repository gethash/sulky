package daemon_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/eventlog"
	"github.com/gethash/sulky/internal/harness"
	"github.com/gethash/sulky/internal/store"
)

func (e *env) waitSummary(ref, want string) store.Session {
	e.t.Helper()
	return e.waitSummaryWithin(ref, want, 10*time.Second)
}

// waitSummaryWithin waits until ref's session is awaiting input with the
// summary want, for a turn that takes longer than the usual 10 s.
func (e *env) waitSummaryWithin(ref, want string, timeout time.Duration) store.Session {
	e.t.Helper()
	deadline := time.Now().Add(timeout)
	var s store.Session
	for time.Now().Before(deadline) {
		if s = e.sessionOrWait(ref); s.LastSummary == want && s.State == attention.AwaitingInput {
			return s
		}
		time.Sleep(50 * time.Millisecond)
	}
	e.t.Fatalf("%s: want summary %q, have %q (%s)", ref, want, s.LastSummary, s.State)
	return s
}

// TestSecondHarness checks that one workspace can run successive sessions
// with two harnesses that get the same MCP servers; approvals = "ask" is
// translated per harness; api_key comes from the keychain; badges/versions,
// warnings, harness list and instruction check.
func TestSecondHarness(t *testing.T) {
	e := newEnv(t)
	home := e.layout.Home
	repo := filepath.Join(t.TempDir(), "app")
	gitRepo(t, repo)
	os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte("Use Go.\n"), 0o644)
	os.WriteFile(filepath.Join(repo, "CLAUDE.md"), []byte("@AGENTS.md\nAlso: tabs only.\n"), 0o644)
	keyfile := filepath.Join(home, "keys.json")
	os.WriteFile(keyfile, []byte(`{"claude":"sk-test-123","Claude Code-credentials":"login"}`), 0o600)

	cfg := fmt.Sprintf(`
[notify]
macos = false

[harness.claude]
command = [%[1]q]
auth    = "api_key"

[harness.opencode]
command = [%[1]q]

[harness.ghost]
command = ["/nonexistent/agent"]
auth    = "provider"

[project.app]
harness   = "claude"
model     = "m1"
approvals = "ask"
[[project.app.repo]]
name = "app"
path = %[2]q
[[project.app.mcp]]
name    = "sulkytest"
command = ["/bin/cat"]
env     = { TEST_TOKEN = "tok-not-in-the-log" }
`, fakeBin, repo)
	e.writeConfig(cfg)
	// In the daemon's environment, never passed on: harness.list says so.
	e.extraEnv = []string{"ANTHROPIC_API_KEY=sk-from-env"}
	e.startDaemon()

	// --- Claude (api_key from the keychain, ask → ACP mode "default") ---
	var s1 store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "app", Prompt: "ENV:ANTHROPIC_API_KEY"}, &s1)
	if s1.Harness != "claude" || s1.AuthMode != "api_key" || s1.Mode != "default" || s1.Model != "m1" || s1.HarnessVersion != "fakeagent 1.0.0" {
		t.Fatalf("claude session: %+v", s1)
	}
	if len(s1.Warnings) != 1 || !strings.Contains(s1.Warnings[0], "CLAUDE.md has its own instructions") {
		t.Fatalf("warnings: %v", s1.Warnings)
	}
	e.waitSummary("app", "ANTHROPIC_API_KEY=sk-test-123")
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "app"}, Text: "MCP"}, nil)
	e.waitSummary("app", "mcp=sulkytest,sulky") // sulky's tools too: the main workspace has git
	// The agent got the server; the log keeps its token out (shim protocol 2).
	if b, _ := os.ReadFile(e.layout.Events(s1.ID)); strings.Contains(string(b), "tok-not-in-the-log") || !strings.Contains(string(b), "TEST_TOKEN") {
		t.Fatal("the MCP server's token is in events.jsonl, or its name is missing")
	}
	e.must(api.MSessionStop, api.Target{Workspace: "app"}, nil)
	e.waitState("app", attention.Stopped)
	e.waitEnded("app")

	// --- OpenCode in the same workspace: same MCP, ask via env, no key ---
	var s2 store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "app", Harness: "opencode", Prompt: "ENV:OPENCODE_CONFIG_CONTENT"}, &s2)
	if s2.Harness != "opencode" || s2.AuthMode != "provider" || s2.Model != "a" || s2.ModelName != "Fake A" || s2.Mode != "auto" { // the agent's own mode: OpenCode asks via env
		t.Fatalf("opencode session: %+v", s2)
	}
	if slices.ContainsFunc(s2.Warnings, func(w string) bool { return strings.Contains(w, "without asking") }) {
		t.Fatalf("OpenCode asks for MCP tools with a rule per server, no warning: %v", s2.Warnings)
	}
	// A rule per MCP server of the session: the project's and sulky's.
	e.waitSummary("app", `OPENCODE_CONFIG_CONTENT={"permission":{"edit":"ask","bash":"ask","webfetch":"ask","sulkytest_*":"ask","sulky_*":"ask"}}`)
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "app"}, Text: "MCP"}, nil)
	e.waitSummary("app", "mcp=sulkytest,sulky") // sulky's tools too: the main workspace has git
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "app"}, Text: "ENV:ANTHROPIC_API_KEY"}, nil)
	s2 = e.waitSummary("app", "ANTHROPIC_API_KEY=")
	if !strings.Contains(s2.ResumeHint, "opencode --session fake-") {
		t.Fatalf("resume hint %q", s2.ResumeHint)
	}

	// --- harness list, missing binary, instruction check ---
	var hs []api.HarnessInfo
	e.must(api.MHarnessList, nil, &hs)
	got := map[string]api.HarnessInfo{}
	for _, h := range hs {
		got[h.Name] = h
	}
	if !got["claude"].KeyStored || got["claude"].Ask != "mode default" || !strings.HasPrefix(got["opencode"].Ask, "env OPENCODE_CONFIG_CONTENT") || got["ghost"].Installed || got["opencode"].Version != "fakeagent 1.0.0" {
		t.Fatalf("harness list: %+v", hs)
	}
	// OpenCode asks for MCP tools through the built-in ask_mcp_env (kept
	// under the [harness.opencode] block), like Claude.
	if got["opencode"].AskSkipsMCP || got["claude"].AskSkipsMCP || got["ghost"].AskSkipsMCP {
		t.Fatalf("ask_skips_mcp: opencode %v, claude %v, ghost %v", got["opencode"].AskSkipsMCP, got["claude"].AskSkipsMCP, got["ghost"].AskSkipsMCP)
	}
	if !got["claude"].KeyInEnv || got["claude"].Login != "keychain item Claude Code-credentials" || got["opencode"].Login != "" || got["ghost"].KeyInEnv {
		t.Fatalf("login and key in env: %+v", hs)
	}
	// Whom the login belongs to comes from builtinHarness (and survives
	// a [harness.*] block that overrides other fields); OpenCode's holds
	// keys of several providers.
	if got["claude"].LoginProvider != "Claude" || got["codex"].LoginProvider != "ChatGPT" || got["antigravity"].LoginProvider != "Google" || got["opencode"].LoginProvider != "" || got["ghost"].LoginProvider != "" {
		t.Fatalf("login provider: claude %q codex %q antigravity %q opencode %q ghost %q", got["claude"].LoginProvider, got["codex"].LoginProvider, got["antigravity"].LoginProvider, got["opencode"].LoginProvider, got["ghost"].LoginProvider)
	}
	// What the harness's newest session was offered, for choices before a
	// session runs; nothing for a harness that never ran.
	var models []string
	for _, o := range got["opencode"].Options {
		if o.Kind == attention.OptionModel {
			for _, v := range o.Values {
				models = append(models, v.Value)
			}
		}
	}
	if strings.Join(models, ",") != "a,m1" || len(got["ghost"].Options) != 0 {
		t.Fatalf("options per harness: opencode %+v, ghost %+v", got["opencode"].Options, got["ghost"].Options)
	}
	// Which modes ask is the harness's ask_modes (Claude's built-in ones).
	var asking []string
	for _, o := range got["claude"].Options {
		for _, v := range o.Values {
			if v.Asks {
				asking = append(asking, v.Value)
			}
		}
	}
	if strings.Join(asking, ",") != "default,plan" {
		t.Fatalf("asking modes in claude's options: %v (%+v)", asking, got["claude"].Options)
	}
	e.must(api.MSessionStop, api.Target{Workspace: "app"}, nil)
	e.waitState("app", attention.Stopped)
	e.waitEnded("app")
	if err := e.call(api.MSessionStart, api.SessionStartParams{Workspace: "app", Harness: "ghost"}, nil); err == nil || !strings.Contains(err.Error(), "not found in PATH") {
		t.Fatalf("missing harness: %v", err)
	}
	var fs []harness.Finding
	e.must(api.MProjectCheck, api.WorkspaceRef{Workspace: "app"}, &fs)
	if len(fs) != 1 || fs[0].Level != "warn" {
		t.Fatalf("check: %+v", fs)
	}
	var upd api.HarnessUpdateResult
	e.must(api.MHarnessUpdate, api.HarnessUpdateParams{Name: "opencode"}, &upd)
	if !strings.Contains(upd.Note, "not an npx-pinned adapter") {
		t.Fatalf("update note %q", upd.Note)
	}

	// --- api_key without a stored key is refused ---
	os.WriteFile(keyfile, []byte(`{}`), 0o600)
	if err := e.call(api.MSessionStart, api.SessionStartParams{Workspace: "app"}, nil); err == nil || !strings.Contains(err.Error(), "sulky harness key set claude") {
		t.Fatalf("missing key: %v", err)
	}
}

// harness update pins a built-in npx adapter in config.toml: into an
// existing [harness.<name>] table, with a validated version, and with npm
// asked for the latest one (a stub here, no network).
func TestHarnessUpdate(t *testing.T) {
	e := newEnv(t)
	stub := t.TempDir()
	os.WriteFile(filepath.Join(stub, "npm"), []byte("#!/bin/sh\necho 9.9.10\n"), 0o755)
	e.extraEnv = []string{"PATH=" + stub + ":" + os.Getenv("PATH")}
	e.writeConfig("[harness.claude]\nauth = \"subscription\" # keep me\n")
	e.startDaemon()
	cfg := func() string {
		b, _ := os.ReadFile(e.layout.Config())
		return string(b)
	}

	var agy api.HarnessUpdateResult
	e.must(api.MHarnessUpdate, api.HarnessUpdateParams{Name: "antigravity"}, &agy)
	if !strings.Contains(agy.Note, "`agy update`") {
		t.Fatalf("Antigravity update instructions: %+v", agy)
	}

	var res api.HarnessUpdateResult
	e.must(api.MHarnessUpdate, api.HarnessUpdateParams{Name: "claude", Version: "9.9.9"}, &res)
	if res.To != "9.9.9" || strings.Count(cfg(), "[harness.claude]") != 1 || !strings.Contains(cfg(), "@9.9.9") || !strings.Contains(cfg(), "# keep me") {
		t.Fatalf("pin into existing table: %+v\n%s", res, cfg())
	}
	if err := e.call(api.MHarnessUpdate, api.HarnessUpdateParams{Name: "claude", Version: "1.0.0\n[evil]"}, nil); err == nil || !strings.Contains(err.Error(), "invalid version") {
		t.Fatalf("version must be validated: %v", err)
	}
	e.must(api.MHarnessUpdate, api.HarnessUpdateParams{Name: "claude"}, &res)
	if res.From != "9.9.9" || res.To != "9.9.10" || !strings.Contains(cfg(), "@9.9.10") || strings.Contains(cfg(), "@9.9.9") {
		t.Fatalf("update to npm's latest: %+v\n%s", res, cfg())
	}
	if info, _ := os.Stat(e.layout.Config()); info.Mode().Perm() != 0o600 {
		t.Fatalf("config mode %v", info.Mode().Perm())
	}
}

// A harness with process_dir = "session" (the built-in Claude adapter)
// starts in its session directory, so a launcher like npx never reads the
// repo's .npmrc; the agent still works in the workspace (cwd of
// session/new). A harness without it starts in the workspace and sees it.
func TestHarnessProcessDir(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "app")
	gitRepo(t, repo)
	os.WriteFile(filepath.Join(repo, ".npmrc"), []byte("before=2000-01-01\n"), 0o644)
	// Stands in for npx: refuses to start where a project .npmrc lies.
	launcher := filepath.Join(t.TempDir(), "launcher")
	os.WriteFile(launcher, []byte("#!/bin/sh\nif [ -f .npmrc ]; then echo 'npm ERR! ETARGET (project .npmrc)' >&2; exit 1; fi\nexec "+fakeBin+"\n"), 0o755)
	e.writeConfig(fmt.Sprintf(`
[notify]
macos = false

[harness.claude]
command = [%[1]q]

[harness.plain]
command = [%[1]q]
auth    = "provider"

[project.app]
harness = "claude"
[[project.app.repo]]
name = "app"
path = %[2]q
`, launcher, repo))
	e.startDaemon()

	var s store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "app", Prompt: "CWD"}, &s)
	var got store.Session
	e.eventually(10*time.Second, "CWD reply", func() bool {
		got = e.session("app")
		return strings.HasPrefix(got.LastSummary, "proc=")
	})
	proc, acpDir, _ := strings.Cut(strings.TrimPrefix(got.LastSummary, "proc="), " acp=")
	same := func(a, b string) bool {
		ra, _ := filepath.EvalSymlinks(a)
		rb, _ := filepath.EvalSymlinks(b)
		return ra != "" && ra == rb
	}
	if !same(proc, e.layout.SessionDir(s.ID)) || !same(acpDir, repo) {
		t.Fatalf("process in %q (want the session dir %q), agent in %q (want %q)", proc, e.layout.SessionDir(s.ID), acpDir, repo)
	}
	e.must(api.MSessionStop, api.Target{Workspace: "app"}, nil)
	e.waitEnded("app")

	// Started in the workspace, the launcher reads the repo's .npmrc.
	if err := e.call(api.MSessionStart, api.SessionStartParams{Workspace: "app", Harness: "plain", Prompt: "CWD"}, nil); err == nil {
		e.waitState("app", attention.Error)
	}
}

// A harness that exits before the daemon attached fails the start at once:
// the daemon tells the shim it saw the exit, so the shim does not linger
// (shim.Linger, 10 s) with the handshake waiting on it.
func TestHarnessExitsBeforeAttach(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "app")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[notify]
macos = false

[harness.claude]
command = ["/bin/sh", "-c", "exit 3"]

[project.app]
harness = "claude"
[[project.app.repo]]
name = "app"
path = %q
`, repo))
	e.startDaemon()

	t0 := time.Now()
	err := e.call(api.MSessionStart, api.SessionStartParams{Workspace: "app", Prompt: "hello"}, nil)
	if took := time.Since(t0); err == nil || took > 5*time.Second {
		t.Fatalf("start of a harness that exits at once: err %v after %s (want an error well before the shim's linger)", err, took)
	}
	s := e.waitState("app", attention.Error)
	if !strings.Contains(s.LastError, "code 3") {
		t.Fatalf("last error %q, want the exit code", s.LastError)
	}
	e.eventually(5*time.Second, "shim socket gone", func() bool {
		_, err := os.Stat(e.layout.ShimSocket(s.ID))
		return os.IsNotExist(err)
	})
}

// A harness that cannot even be started (its interpreter is missing) fails
// the start at once too: the shim counts it as exited, so it goes on the
// daemon's close instead of lingering.
func TestHarnessThatCannotStart(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "app")
	gitRepo(t, repo)
	broken := filepath.Join(t.TempDir(), "broken")
	os.WriteFile(broken, []byte("#!/nonexistent/interp\n"), 0o755)
	e.writeConfig(fmt.Sprintf(`
[notify]
macos = false

[harness.claude]
command = [%q]

[project.app]
harness = "claude"
[[project.app.repo]]
name = "app"
path = %q
`, broken, repo))
	e.startDaemon()

	t0 := time.Now()
	err := e.call(api.MSessionStart, api.SessionStartParams{Workspace: "app", Prompt: "hello"}, nil)
	if took := time.Since(t0); err == nil || took > 5*time.Second {
		t.Fatalf("start of a harness that cannot start: err %v after %s (want an error well before the shim's linger)", err, took)
	}
	s := e.waitState("app", attention.Error)
	e.eventually(5*time.Second, "shim socket gone", func() bool {
		_, err := os.Stat(e.layout.ShimSocket(s.ID))
		return os.IsNotExist(err)
	})
}

// Antigravity is built in: a Google login (subscription), so a
// GEMINI_API_KEY in the daemon's environment stays out; resumed with
// `agy --conversation`, asked through its mode default.
func TestAntigravityHarness(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "app")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[notify]
macos = false

[harness.antigravity]
command = [%q]
limits_command = []

[project.app]
harness = "antigravity"
approvals = "ask"
[[project.app.repo]]
name = "app"
path = %q
`, fakeBin, repo))
	e.extraEnv = []string{"GEMINI_API_KEY=gemini-test-key"}
	e.startDaemon()
	var s store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "app", Prompt: "ENV:GEMINI_API_KEY"}, &s)
	if s.Harness != "antigravity" || s.AuthMode != "subscription" || !slices.ContainsFunc(s.Warnings, func(w string) bool { return strings.Contains(w, "GEMINI_API_KEY is set in the daemon environment") }) {
		t.Fatalf("antigravity session: %+v", s)
	}
	s = e.waitSummary("app", "GEMINI_API_KEY=") // empty: the key stays out
	if !strings.Contains(s.ResumeHint, "agy --conversation fake-") {
		t.Fatalf("resume hint %q", s.ResumeHint)
	}
	var hs []api.HarnessInfo
	e.must(api.MHarnessList, nil, &hs)
	i := slices.IndexFunc(hs, func(h api.HarnessInfo) bool { return h.Name == "antigravity" })
	if i < 0 || hs[i].Ask != "mode default" || !hs[i].KeyInEnv || hs[i].Auth != "subscription" || hs[i].LoginProvider != "Google" {
		t.Fatalf("antigravity in harness.list: %+v", hs)
	}
}

// Codex is built in: a ChatGPT login (subscription), so an OPENAI_API_KEY
// in the daemon's environment stays out; resumed with `codex resume`.
func TestCodexHarness(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "app")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[notify]
macos = false

[harness.codex]
command = [%q]

[project.app]
harness = "codex"
[[project.app.repo]]
name = "app"
path = %q
`, fakeBin, repo))
	e.extraEnv = []string{"OPENAI_API_KEY=sk-openai-test"}
	e.startDaemon()
	var s store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "app", Prompt: "ENV:OPENAI_API_KEY"}, &s)
	if s.Harness != "codex" || s.AuthMode != "subscription" || !slices.ContainsFunc(s.Warnings, func(w string) bool { return strings.Contains(w, "OPENAI_API_KEY is set in the daemon environment") }) {
		t.Fatalf("codex session: %+v", s)
	}
	s = e.waitSummary("app", "OPENAI_API_KEY=")
	if !strings.Contains(s.ResumeHint, "codex resume --disable daemon_auto_start fake-") {
		t.Fatalf("resume hint %q", s.ResumeHint)
	}
	var hs []api.HarnessInfo
	e.must(api.MHarnessList, nil, &hs)
	i := slices.IndexFunc(hs, func(h api.HarnessInfo) bool { return h.Name == "codex" })
	if i < 0 || hs[i].Ask != "mode read-only" || !hs[i].KeyInEnv || hs[i].Auth != "subscription" {
		t.Fatalf("codex in harness.list: %+v", hs)
	}
}

// A project MCP server named "sulky" costs the session sulky's own tools:
// the start and project check say so.
func TestSulkyNameClashWarns(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "app")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[notify]
macos = false

[harness.claude]
command = [%[1]q]
auth    = "subscription"

[project.app]
harness = "claude"
[[project.app.repo]]
name = "app"
path = %[2]q
[[project.app.mcp]]
name    = "sulky"
command = ["/bin/cat"]
`, fakeBin, repo))
	e.startDaemon()
	var fs []harness.Finding
	e.must(api.MProjectCheck, api.WorkspaceRef{Workspace: "app"}, &fs)
	if !slices.ContainsFunc(fs, func(f harness.Finding) bool { return f.Level == "warn" && strings.Contains(f.Message, "sulky's name") }) {
		t.Fatalf("check: %+v", fs)
	}
	var s store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "app", Prompt: "hi"}, &s)
	if !slices.ContainsFunc(s.Warnings, func(w string) bool { return strings.Contains(w, "sulky's name") }) {
		t.Fatalf("start warnings: %v", s.Warnings)
	}
}

// harnessByName is one entry of harness.list.
func (e *env) harnessByName(name string) api.HarnessInfo {
	e.t.Helper()
	var hs []api.HarnessInfo
	e.must(api.MHarnessList, nil, &hs)
	for _, h := range hs {
		if h.Name == name {
			return h
		}
	}
	e.t.Fatalf("no harness %q in %+v", name, hs)
	return api.HarnessInfo{}
}

// TestHarnessListFollowsLog: harness.list's options follow the newest
// session's log as it grows (the fold continues from where it stopped)
// and equal a fold of the whole log, with the harness's asking modes.
func TestHarnessListFollowsLog(t *testing.T) {
	e := optionsEnv(t)
	optionOf := func(opts []attention.SessionOption, kind string) attention.SessionOption {
		for _, o := range opts {
			if o.Kind == kind {
				return o
			}
		}
		return attention.SessionOption{}
	}
	// what a fold of the whole log of the harness's newest session offers
	fullFold := func(s store.Session) []attention.SessionOption {
		st := attention.New(s.ID, s.CreatedAt)
		if err := eventlog.Read(e.layout.Events(s.ID), 0, func(env eventlog.Envelope) error { st.Fold(env); return nil }); err != nil {
			t.Fatal(err)
		}
		return attention.Views(st.Options, func(m string) bool { return m == "default" || m == "plan" })
	}

	var s store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "free"}, &s)
	e.eventually(5*time.Second, "effort recorded", func() bool { return e.session("free").Effort == "low" })
	if o := optionOf(e.harnessByName("fake").Options, attention.OptionMode); o.Current != "auto" {
		t.Fatalf("mode after start: %+v", o)
	}
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "free"}, Text: "hi"}, nil)
	e.waitSummary("free", "echo: hi")
	e.must(api.MSessionConfigure, api.SessionConfigureParams{Target: api.Target{Workspace: "free"}, Mode: "plan", Effort: "max"}, nil)
	h := e.harnessByName("fake")
	mode := optionOf(h.Options, attention.OptionMode)
	if mode.Current != "plan" || optionOf(h.Options, attention.OptionModel).Current != "m1" {
		t.Fatalf("options after configure: %+v", h.Options)
	}
	for _, v := range mode.Values {
		if v.Asks != (v.Value == "default" || v.Value == "plan") {
			t.Fatalf("asking modes: %+v", mode.Values)
		}
	}
	if want := fullFold(e.session("free")); !slices.EqualFunc(h.Options, want, func(a, b attention.SessionOption) bool {
		return fmt.Sprintf("%+v", a) == fmt.Sprintf("%+v", b)
	}) {
		t.Fatalf("harness.list differs from a full fold:\n%+v\n%+v", h.Options, want)
	}
	// a second call with nothing appended gives the same
	if again := e.harnessByName("fake").Options; fmt.Sprintf("%+v", again) != fmt.Sprintf("%+v", h.Options) {
		t.Fatalf("second call: %+v", again)
	}
}

// TestHarnessListKeychainCached: harness.list keeps what the keychain said
// about stored keys and login items for a while (each look runs
// /usr/bin/security on macOS), while a key stored or removed through the
// daemon shows at once.
func TestHarnessListKeychainCached(t *testing.T) {
	e := newEnv(t)
	keyfile := filepath.Join(e.layout.Home, "keys.json")
	os.WriteFile(keyfile, []byte(`{"keyed":"sk-test-1","keyed-login":"x"}`), 0o600)
	e.writeConfig(fmt.Sprintf(`
[harness.keyed]
command = [%q]
auth    = "api_key"
login   = ["keychain:keyed-login"]
`, fakeBin))
	e.startDaemon()
	if h := e.harnessByName("keyed"); !h.KeyStored || h.Login != "keychain item keyed-login" {
		t.Fatalf("before: %+v", h)
	}
	// Changed behind sulky's back (the CLI writes the keychain itself, a
	// harness's own login tool its item): the answers stay for a while.
	os.WriteFile(keyfile, []byte(`{}`), 0o600)
	if h := e.harnessByName("keyed"); !h.KeyStored || h.Login != "keychain item keyed-login" {
		t.Fatalf("cached: %+v", h)
	}
	var info api.HarnessInfo
	e.must(api.MHarnessDeleteKey, api.HarnessKeyParams{Name: "keyed"}, &info)
	if info.KeyStored || e.harnessByName("keyed").KeyStored {
		t.Fatalf("a removed key still shows: %+v", info)
	}
	e.must(api.MHarnessSetKey, api.HarnessKeyParams{Name: "keyed", Key: "sk-test-2"}, &info)
	if !info.KeyStored || !e.harnessByName("keyed").KeyStored {
		t.Fatalf("a stored key does not show: %+v", info)
	}
}
