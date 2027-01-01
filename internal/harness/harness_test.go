package harness

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/keystore"
)

func TestBuildEnvWhitelistAndSecrets(t *testing.T) {
	environ := []string{"PATH=/bin", "HOME=/h", "ANTHROPIC_API_KEY=sk-x", "AWS_SECRET=y", "LC_ALL=de_DE.UTF-8"}
	env, warns := BuildEnv(config.Harness{Auth: "subscription", Env: map[string]string{"FOO": "bar"}}, environ, map[string]string{"SULKY_SESSION_ID": "s1"})
	joined := strings.Join(env, " ")
	for _, want := range []string{"PATH=/bin", "HOME=/h", "LC_ALL=de_DE.UTF-8", "FOO=bar", "SULKY_SESSION_ID=s1"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %s in %s", want, joined)
		}
	}
	if strings.Contains(joined, "ANTHROPIC_API_KEY") || strings.Contains(joined, "AWS_SECRET") {
		t.Errorf("leaked: %s", joined)
	}
	if len(warns) != 1 {
		t.Errorf("want 1 warning, got %v", warns)
	}
	// Keys never come from the daemon environment, only explicitly (config/keychain).
	env, _ = BuildEnv(config.Harness{Auth: "api_key"}, environ, nil)
	if strings.Contains(strings.Join(env, " "), "ANTHROPIC_API_KEY") {
		t.Error("api_key mode must not inherit the key from the daemon")
	}
	env, _ = BuildEnv(config.Harness{Auth: "api_key", Env: map[string]string{"ANTHROPIC_API_KEY": "k"}}, environ, nil)
	if !strings.Contains(strings.Join(env, " "), "ANTHROPIC_API_KEY=k") {
		t.Error("explicit key must be passed in api_key mode")
	}
}

// The agent's name in an Assisted-by trailer, with its model or alone.
func TestAssistedBy(t *testing.T) {
	cfg, err := config.Parse(nil)
	if err != nil {
		t.Fatal(err)
	}
	for h, want := range map[string]string{"claude": "Claude", "opencode": "OpenCode", "codex": "Codex", "antigravity": "Antigravity", "fake": "fake"} {
		if got := AgentLabel(h, cfg.Harness[h]); got != want {
			t.Errorf("AgentLabel(%s) = %s", h, got)
		}
	}
	if got := AssistedBy("claude", cfg.Harness["claude"], "haiku"); got != "Claude haiku" {
		t.Errorf("AssistedBy with a model: %q", got)
	}
	if got := AssistedBy("codex", cfg.Harness["codex"], ""); got != "Codex" {
		t.Errorf("AssistedBy without a model: %q", got)
	}
}

// A second account of a built-in agent signs as the agent, not as its name;
// one's own agent_label wins, and an unknown adapter signs with its name.
func TestAssistedByUsesHarnessLabel(t *testing.T) {
	cfg, err := config.Parse([]byte(`
[harness.claude-work]
command = ["npx", "-y", "@agentclientprotocol/claude-agent-acp@0.1.0"]

[harness.oc-work]
command = ["/opt/bin/opencode", "acp"]

[harness.named]
command = ["npx", "-y", "@agentclientprotocol/claude-agent-acp"]
agent_label = "Claude (work)"

[harness.other]
command = ["/bin/other-agent"]
`))
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"claude-work": "Claude haiku", "oc-work": "OpenCode haiku", "named": "Claude (work) haiku", "other": "other haiku"} {
		if got := AssistedBy(name, cfg.Harness[name], "haiku"); got != want {
			t.Errorf("%s: AssistedBy = %q, want %q", name, got, want)
		}
	}
	// A harness that is gone from config.toml but still named by old sessions.
	if got := AssistedBy("gone", config.Harness{}, "haiku"); got != "gone haiku" {
		t.Errorf("unknown harness: %q", got)
	}
}

func TestPinnedPackage(t *testing.T) {
	n, v := PinnedPackage([]string{"npx", "-y", "@agentclientprotocol/claude-agent-acp@0.113.0"})
	if n != "@agentclientprotocol/claude-agent-acp" || v != "0.113.0" {
		t.Fatalf("%s %s", n, v)
	}
	if n, _ := PinnedPackage([]string{"opencode", "acp"}); n != "" {
		t.Fatal("unexpected match")
	}
}

func TestBuiltinsAndResume(t *testing.T) {
	cfg, err := config.Load(t.TempDir() + "/none.toml")
	if err != nil {
		t.Fatal(err)
	}
	oc := cfg.Harness["opencode"]
	if oc.Auth != "provider" || oc.AskEnv["OPENCODE_CONFIG_CONTENT"] == "" {
		t.Fatalf("opencode builtin: %+v", oc)
	}
	if got := ResumeHint(oc, "/tmp/x", "ses_1"); got != "cd /tmp/x && opencode --session ses_1" {
		t.Fatal(got)
	}
	if got := ResumeHint(cfg.Harness["claude"], "/a b", "u"); got != "cd '/a b' && claude --resume u" {
		t.Fatal(got)
	}
	for name, want := range map[string]string{"opencode": "opencode", "claude": "claude", "codex": "codex", "antigravity": "agy"} {
		if got := ResumeProgram(cfg.Harness[name]); got != want || cfg.Harness[name].ResumeInstall == "" {
			t.Errorf("%s: resume program %q, install %q", name, got, cfg.Harness[name].ResumeInstall)
		}
	}
	if got := ResumeProgram(config.Harness{}); got != "" {
		t.Fatal(got)
	}
	if cx := cfg.Harness["codex"]; cx.InUseReason != "thread_active_writer" || cx.InUseFix == "" {
		t.Fatalf("codex in use: %+v", cx)
	}
	if w := ModelWarnings("opencode", oc, "anthropic/claude-sonnet-5"); len(w) != 1 {
		t.Fatal("expected billing warning")
	}
	if w := ModelWarnings("claude", cfg.Harness["claude"], "sonnet"); len(w) != 0 {
		t.Fatal("no warning for claude")
	}
	// A second OpenCode account warns like the first.
	two, err := config.Parse([]byte("[harness.oc2]\ncommand = [\"/x/opencode\", \"acp\"]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if w := ModelWarnings("oc2", two.Harness["oc2"], "anthropic/claude-sonnet-5"); len(w) != 1 {
		t.Fatal("expected billing warning for a second OpenCode account")
	}
}

func TestVersionDetection(t *testing.T) {
	dir := t.TempDir()
	bin := dir + "/fakeharness"
	os.WriteFile(bin, []byte("#!/bin/sh\necho 'fakeharness v3.4.5 (build x)'\n"), 0o755)
	if v := Version(config.Harness{Command: []string{bin, "acp"}}); v != "fakeharness 3.4.5" {
		t.Fatalf("version %q", v)
	}
	if v := Version(config.Harness{Command: []string{"npx", "-y", "@x/y@1.2.3"}}); v != "@x/y@1.2.3" {
		t.Fatal(v)
	}
}

// TestVersionDoesNotHangOnGrandchild: a launcher that leaves a child
// holding its output pipe does not keep Version waiting for that child,
// and `--version` runs with the harness's environment, not the daemon's.
func TestVersionDoesNotHangOnGrandchild(t *testing.T) {
	t.Setenv("SULKY_TEST_NOT_WHITELISTED", "leak")
	dir := t.TempDir()
	bin := filepath.Join(dir, "x")
	script := "#!/bin/sh\nenv > \"$0.env\"\nsleep 60 &\necho $! > \"$0.pid\"\necho 'x 1.2.3'\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if b, err := os.ReadFile(bin + ".pid"); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
				syscall.Kill(pid, syscall.SIGKILL)
			}
		}
	})
	start := time.Now()
	if v := Version(config.Harness{Command: []string{bin}}); v != "x 1.2.3" {
		t.Fatalf("version %q", v)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("Version waited %v for the launcher's child", d)
	}
	env, err := os.ReadFile(bin + ".env")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(env), "SULKY_TEST_NOT_WHITELISTED") {
		t.Fatal("--version got the daemon's whole environment")
	}
}

// TestVersionTimeoutNotCached: a `--version` that timed out is asked again
// next time; an answer is kept.
func TestVersionTimeoutNotCached(t *testing.T) {
	old := versionTimeout
	versionTimeout = 200 * time.Millisecond
	t.Cleanup(func() { versionTimeout = old })
	dir := t.TempDir()
	bin := filepath.Join(dir, "y")
	// It hangs until the test lets it answer.
	script := "#!/bin/sh\nif [ ! -e \"$0.answer\" ]; then exec sleep 60; fi\necho 'y 2.0.0'\necho run >> \"$0.runs\"\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	h := config.Harness{Command: []string{bin}}
	if v := Version(h); v != "" {
		t.Fatalf("a timed-out run gave %q", v)
	}
	if err := os.WriteFile(bin+".answer", nil, 0o644); err != nil {
		t.Fatal(err)
	}
	versionTimeout = 5 * time.Second
	for range 2 {
		if v := Version(h); v != "y 2.0.0" {
			t.Fatalf("after a timeout: %q (the timeout was cached)", v)
		}
	}
	if b, _ := os.ReadFile(bin + ".runs"); strings.Count(string(b), "run") != 1 {
		t.Fatalf("answering runs: %q, want one (an answer is cached)", b)
	}
}

// memKeys is a key store in memory.
type memKeys map[string]string

func (m memKeys) Get(_, u string) (string, error) {
	if v, ok := m[u]; ok {
		return v, nil
	}
	return "", keystore.ErrNotFound
}
func (m memKeys) Set(_, u, p string) error { m[u] = p; return nil }
func (m memKeys) Delete(_, u string) error { delete(m, u); return nil }

func TestAPIKeyFromKeyStore(t *testing.T) {
	kc := memKeys{}
	if _, err := APIKey(kc, "claude"); err == nil || !strings.Contains(err.Error(), "sulky harness key set claude") {
		t.Fatalf("missing key error: %v", err)
	}
	kc.Set(KeychainService, "claude", "sk-test")
	if k, err := APIKey(kc, "claude"); err != nil || k != "sk-test" {
		t.Fatal(k, err)
	}
	// A store that cannot answer is not "no key": its error comes through.
	if _, err := APIKey(failingKeys{}, "claude"); err == nil || strings.Contains(err.Error(), "harness key set") {
		t.Fatalf("store error: %v", err)
	}
}

type failingKeys struct{ memKeys }

func (failingKeys) Get(_, _ string) (string, error) { return "", errors.New("store is locked") }

// Where no keychain can be read, a keychain place is no place: a harness
// that keeps its login only there is not reported as logged out.
func TestLoginWithoutKeychain(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	old := keychainReadable
	t.Cleanup(func() { keychainReadable = old })
	keychainReadable = func() bool { return false }
	if where, checked := Login(config.Harness{Login: []string{"keychain:gemini"}}); where != "" || checked {
		t.Fatalf("keychain only: %q %v", where, checked)
	}
	h := config.Harness{Login: []string{"keychain:Claude Code-credentials", "file:~/.claude/.credentials.json"}}
	if where, checked := Login(h); where != "" || !checked {
		t.Fatalf("file not there: %q %v", where, checked)
	}
	os.MkdirAll(home+"/.claude", 0o700)
	os.WriteFile(home+"/.claude/.credentials.json", []byte("{}"), 0o600)
	if where, checked := Login(h); where != "~/.claude/.credentials.json" || !checked {
		t.Fatalf("file: %q %v", where, checked)
	}
	// Antigravity on Linux: its token file, where no keyring holds it.
	c, err := config.Parse(nil)
	if err != nil {
		t.Fatal(err)
	}
	agy := c.Harness["antigravity"]
	if where, checked := Login(agy); where != "" || !checked {
		t.Fatalf("antigravity without its file: %q %v", where, checked)
	}
	os.MkdirAll(home+"/.gemini/antigravity-cli", 0o700)
	os.WriteFile(home+"/.gemini/antigravity-cli/antigravity-oauth-token", []byte("{}"), 0o600)
	if where, checked := Login(agy); where != "~/.gemini/antigravity-cli/antigravity-oauth-token" || !checked {
		t.Fatalf("antigravity file: %q %v", where, checked)
	}
}

func TestCheckInstructions(t *testing.T) {
	root := t.TempDir()
	mk := func(name string, files map[string]string) string {
		d := root + "/" + name
		os.MkdirAll(d, 0o755)
		for f, c := range files {
			os.WriteFile(d+"/"+f, []byte(c), 0o644)
		}
		return d
	}
	repos := map[string]string{
		"good":   mk("good", map[string]string{"AGENTS.md": "x", "CLAUDE.md": "@AGENTS.md\n"}),
		"only":   mk("only", map[string]string{"AGENTS.md": "x"}),
		"split":  mk("split", map[string]string{"AGENTS.md": "x", "CLAUDE.md": "@AGENTS.md\nUse tabs.\n"}),
		"claude": mk("claude", map[string]string{"CLAUDE.md": "rules"}),
		"none":   mk("none", nil),
	}
	want := map[string]string{"good": "ok", "only": "ok", "split": "warn", "claude": "warn", "none": "info"}
	for _, f := range CheckInstructions(repos) {
		if want[f.Repo] != f.Level {
			t.Errorf("%s: %s (%s)", f.Repo, f.Level, f.Message)
		}
	}
}

// CLIVersion reads the bundled agent's version from the installation of the
// pinned adapter version in npm's npx cache, not from another version's.
func TestCLIVersion(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("npm_config_cache", cache)
	install := func(dir, adapter, cli string) {
		nm := filepath.Join(cache, "_npx", dir, "node_modules")
		os.MkdirAll(filepath.Join(nm, "@x/adapter"), 0o755)
		os.MkdirAll(filepath.Join(nm, "@x/sdk"), 0o755)
		os.WriteFile(filepath.Join(nm, "@x/adapter/package.json"), []byte(`{"version":"`+adapter+`"}`), 0o644)
		os.WriteFile(filepath.Join(nm, "@x/sdk/package.json"), []byte(`{"version":"0.3","cliVersion":"`+cli+`"}`), 0o644)
	}
	install("aaa", "1.0.0", "2.1.100")
	install("bbb", "1.1.0", "2.1.200")
	h := config.Harness{Command: []string{"npx", "-y", "@x/adapter@1.1.0"}, CLIVersion: "@x/sdk/package.json:cliVersion"}
	if v := CLIVersion(h); v != "2.1.200" {
		t.Fatalf("cli version %q", v)
	}
	h.Command[2] = "@x/adapter@1.2.0" // pinned, not installed yet
	if v := CLIVersion(h); v != "" {
		t.Fatalf("not installed: %q", v)
	}
	h.Command[2], h.CLIVersion = "@x/adapter@1.1.0", "../../etc/passwd:x"
	if v := CLIVersion(h); v != "" {
		t.Fatalf("a path out of node_modules: %q", v)
	}
}

// CLIVersion is cached per package@version for cliVersionTTL: harness.list
// asks at every client connect, and the answer needs a glob of the npx
// cache. A version npx installs later shows after the TTL.
func TestCLIVersionCached(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("npm_config_cache", cache)
	now := time.Unix(1000, 0)
	cliNow = func() time.Time { return now }
	t.Cleanup(func() { cliNow = time.Now })
	install := func(dir, adapter, cli string) {
		nm := filepath.Join(cache, "_npx", dir, "node_modules")
		os.MkdirAll(filepath.Join(nm, "@y/adapter"), 0o755)
		os.MkdirAll(filepath.Join(nm, "@y/sdk"), 0o755)
		os.WriteFile(filepath.Join(nm, "@y/adapter/package.json"), []byte(`{"version":"`+adapter+`"}`), 0o644)
		os.WriteFile(filepath.Join(nm, "@y/sdk/package.json"), []byte(`{"version":"0.3","cliVersion":"`+cli+`"}`), 0o644)
	}
	h := config.Harness{Command: []string{"npx", "-y", "@y/adapter@2.0.0"}, CLIVersion: "@y/sdk/package.json:cliVersion"}
	if v := CLIVersion(h); v != "" {
		t.Fatalf("not installed: %q", v)
	}
	install("ccc", "2.0.0", "3.0.1")
	if v := CLIVersion(h); v != "" {
		t.Fatalf("within the TTL: %q", v)
	}
	other := config.Harness{Command: []string{"npx", "-y", "@y/adapter@2.0.1"}, CLIVersion: h.CLIVersion}
	install("ddd", "2.0.1", "3.0.2")
	if v := CLIVersion(other); v != "3.0.2" {
		t.Fatalf("another version has its own entry: %q", v)
	}
	now = now.Add(cliVersionTTL)
	if v := CLIVersion(h); v != "3.0.1" {
		t.Fatalf("after the TTL: %q", v)
	}
}

// A subscription harness's env must not copy a key under another name; a
// harness billed by key or provider may reference what it wants.
func TestEnvExpansionKeepsSecretsOut(t *testing.T) {
	environ := []string{"HOME=/h", "ANTHROPIC_API_KEY=sk-x", "GH_TOKEN=ghp", "REGION=eu"}
	h := config.Harness{Auth: "subscription", Env: map[string]string{"X": "$ANTHROPIC_API_KEY", "T": "${GH_TOKEN}", "R": "$REGION/$HOME"}}
	env, warns := BuildEnv(h, environ, nil)
	joined := strings.Join(env, " ")
	if strings.Contains(joined, "sk-x") || strings.Contains(joined, "ghp") || !strings.Contains(joined, "R=eu//h") || len(warns) != 3 {
		t.Fatalf("subscription: %s %v", joined, warns)
	}
	h.Auth = "provider"
	env, _ = BuildEnv(h, environ, nil)
	if joined := strings.Join(env, " "); !strings.Contains(joined, "X=sk-x") || !strings.Contains(joined, "T=ghp") {
		t.Fatalf("provider: %s", joined)
	}
}
