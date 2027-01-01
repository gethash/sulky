package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadDefaultsAndValidate(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.toml")
	c, err := Load(p) // missing file
	if err != nil {
		t.Fatal(err)
	}
	if c.Harness["claude"].Auth != "subscription" || len(c.Harness["claude"].Command) == 0 {
		t.Fatalf("default claude harness missing: %+v", c.Harness)
	}
	if c.Harness["claude"].ProcessDir != ProcessDirSession || c.Harness["opencode"].ProcessDir != ProcessDirWorkspace {
		t.Fatalf("process_dir defaults: claude %q, opencode %q", c.Harness["claude"].ProcessDir, c.Harness["opencode"].ProcessDir)
	}
	// An override of the built-in keeps process_dir; a harness of its own
	// starts in the workspace.
	os.WriteFile(p, []byte("[harness.claude]\ncommand = [\"x\"]\n[harness.mine]\ncommand = [\"y\"]\n"), 0o600)
	if c, err = Load(p); err != nil || c.Harness["claude"].ProcessDir != ProcessDirSession || c.Harness["mine"].ProcessDir != ProcessDirWorkspace {
		t.Fatalf("process_dir after overrides: %v %+v", err, c.Harness)
	}
	// The built-in OpenCode skips MCP tools unless asked per server, which
	// its built-in ask_mcp_env does.
	if oc := c.Harness["opencode"]; oc.AskSkipsMCP == nil || !*oc.AskSkipsMCP || oc.SkipsMCP() || c.Harness["claude"].SkipsMCP() {
		t.Fatalf("built-in opencode: %+v", oc)
	}
	// An ask_env of one's own does not get the built-in rule: MCP tools
	// run unasked, unless one's own ask_mcp_env makes them ask or
	// ask_skips_mcp = false says one's own ask_env covers them.
	for conf, skips := range map[string]bool{
		"ask_env = { OPENCODE_CONFIG_CONTENT = \"{}\" }":                                                                                          true,
		"ask_env = { OPENCODE_CONFIG_CONTENT = \"{}\" }\nask_skips_mcp = false":                                                                   false,
		"ask_env = { OPENCODE_CONFIG_CONTENT = \"{}\" }\nask_mcp_env = { OPENCODE_CONFIG_CONTENT = '{\"permission\":{\"{server}_*\":\"ask\"}}' }": false,
		"ask_mcp_env = { OPENCODE_CONFIG_CONTENT = '[1]' }":                                                                                       true,
	} {
		os.WriteFile(p, []byte("[harness.opencode]\n"+conf+"\n"), 0o600)
		if c, err = Load(p); err != nil || c.Harness["opencode"].SkipsMCP() != skips {
			t.Fatalf("%s: %v %+v", conf, err, c.Harness["opencode"])
		}
	}
	os.WriteFile(p, []byte(`
[project.blog]
harness = "nope"
[[project.blog.repo]]
name = "web"
path = "~/x"
`), 0o600)
	if _, err := Load(p); err == nil || !strings.Contains(err.Error(), `unknown harness "nope"`) {
		t.Fatalf("want harness error, got %v", err)
	}
}

func TestAppendProjectKeepsComments(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.toml")
	os.WriteFile(p, []byte("# my comment\n[daemon]\nstalled_after = \"5m\"\n"), 0o600)
	err := AppendProject(p, "blog", Project{Name: `Mein "Blog"`, Harness: "claude", Mode: "default",
		Repo: []Repo{{Name: "web", Path: "/tmp/web"}, {Name: "theme", Path: "/tmp/theme"}}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if !strings.HasPrefix(string(b), "# my comment") {
		t.Fatal("comment lost")
	}
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	pr := c.Project["blog"]
	if pr.Name != `Mein "Blog"` || len(pr.Repo) != 2 || pr.Mode != "default" || c.StalledAfterDuration().String() != "5m0s" {
		t.Fatalf("roundtrip: %+v", pr)
	}
	if err := AppendProject(p, "blog", pr); err == nil {
		t.Fatal("duplicate must fail")
	}
}

// max_agent_workspaces: 3 when unset, 0 is no limit and stays 0.
func TestMaxAgentWorkspaces(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	for _, c := range []struct {
		line string
		want int
	}{{"", DefaultMaxAgentWorkspaces}, {"max_agent_workspaces = 0\n", 0}, {"max_agent_workspaces = 5\n", 5}} {
		os.WriteFile(p, []byte("[project.p]\nharness = \"claude\"\n"+c.line+"[[project.p.repo]]\nname = \"r\"\npath = \"/tmp\"\n"), 0o600)
		cfg, err := Load(p)
		if err != nil {
			t.Fatal(err)
		}
		if got := cfg.Project["p"].MaxAgentWorkspacesOrDefault(); got != c.want {
			t.Errorf("%q: %d, want %d", c.line, got, c.want)
		}
	}
}

// archive_landed: never when unset, "now" waits for nothing, an age waits
// that long; the age rule is the one of workspace.prune.
func TestArchiveLanded(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	const day = 24 * time.Hour
	for _, c := range []struct {
		line   string
		want   string
		after  time.Duration
		active bool
	}{
		{"", "never", 0, false},
		{"archive_landed = \"never\"\n", "never", 0, false},
		{"archive_landed = \"now\"\n", "now", 0, true},
		{"archive_landed = \"7d\"\n", "7d", 7 * day, true},
		{"archive_landed = \"36h\"\n", "36h", 36 * time.Hour, true},
	} {
		os.WriteFile(p, []byte("[project.p]\nharness = \"claude\"\n"+c.line+"[[project.p.repo]]\nname = \"r\"\npath = \"/tmp\"\n"), 0o600)
		cfg, err := Load(p)
		if err != nil {
			t.Fatalf("%q: %v", c.line, err)
		}
		pr := cfg.Project["p"]
		after, ok := pr.ArchiveLandedAfter()
		if pr.ArchiveLandedOrDefault() != c.want || after != c.after || ok != c.active {
			t.Errorf("%q: %q %v %v, want %q %v %v", c.line, pr.ArchiveLandedOrDefault(), after, ok, c.want, c.after, c.active)
		}
	}
}

func TestParseAge(t *testing.T) {
	const day = 24 * time.Hour
	for in, want := range map[string]time.Duration{
		"0d": 0, "1d": day, "14d": 14 * day, "090d": 90 * day, "106751d": 106751 * day,
		"36h": 36 * time.Hour, "90m": 90 * time.Minute, "1.5h": 90 * time.Minute,
	} {
		if got, err := ParseAge(in); err != nil || got != want {
			t.Errorf("ParseAge(%q) = %v, %v, want %v", in, got, err, want)
		}
	}
	for _, in := range []string{
		"", "d", "-1d", "-12h", "+1d", " 1d", "1 d", "0.5d", "1.5d", "0oopsd", "1weekd", "1d2d",
		"106752d", "213504d", "18446744073709551616d", "soon", "x", "-3h", "1w",
	} {
		if got, err := ParseAge(in); err == nil {
			t.Errorf("accepted %q as %v", in, got)
		}
	}
}

func TestValidateRejectsOptionLikeBranch(t *testing.T) {
	for _, b := range []string{"--output=/tmp/x", "a..b", "main branch"} {
		c := &Config{Harness: map[string]Harness{"h": {Command: []string{"x"}}}, Project: map[string]Project{
			"p": {Harness: "h", Repo: []Repo{{Name: "r", Path: "/tmp", DefaultBranch: b}}}}}
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "default_branch") {
			t.Errorf("%q: %v", b, err)
		}
	}
}

// Each kind of mistake in config.toml is reported with where it is.
func TestValidateErrors(t *testing.T) {
	base := func() *Config {
		return &Config{
			Harness: map[string]Harness{"h": {Command: []string{"x"}, Auth: "provider"}},
			Project: map[string]Project{"p": {Harness: "h", Repo: []Repo{{Name: "r", Path: "/tmp"}}}},
		}
	}
	if err := base().Validate(); err != nil {
		t.Fatalf("valid config: %v", err)
	}
	for _, c := range []struct {
		name string
		mod  func(*Config)
		want string
	}{
		{"empty command", func(c *Config) { c.Harness["h"] = Harness{Auth: "provider"} }, "harness.h: command is empty"},
		{"unknown auth", func(c *Config) { c.Harness["h"] = Harness{Command: []string{"x"}, Auth: "magic"} }, `unknown auth "magic"`},
		{"process dir", func(c *Config) {
			c.Harness["h"] = Harness{Command: []string{"x"}, Auth: "provider", ProcessDir: "home"}
		}, `process_dir must be "workspace" or "session"`},
		{"reclaim", func(c *Config) {
			c.Harness["h"] = Harness{Command: []string{"x"}, Auth: "provider", Reclaim: "replay"}
		}, `reclaim must be "resume" or "load", not "replay"`},
		{"project id", func(c *Config) { c.Project["Bad"] = c.Project["p"] }, "project.Bad: id must match"},
		{"unknown harness", func(c *Config) { p := c.Project["p"]; p.Harness = "nope"; c.Project["p"] = p }, `unknown harness "nope"`},
		{"no repo", func(c *Config) { p := c.Project["p"]; p.Repo = nil; c.Project["p"] = p }, "at least one"},
		{"repo name", func(c *Config) { p := c.Project["p"]; p.Repo = []Repo{{Name: "A B", Path: "/tmp"}}; c.Project["p"] = p }, `repo name "A B" invalid`},
		{"duplicate repo", func(c *Config) { p := c.Project["p"]; p.Repo = append(p.Repo, p.Repo[0]); c.Project["p"] = p }, `duplicate repo "r"`},
		{"repo path", func(c *Config) { p := c.Project["p"]; p.Repo = []Repo{{Name: "r"}}; c.Project["p"] = p }, "project.p.repo.r: path missing"},
		{"approvals", func(c *Config) { p := c.Project["p"]; p.Approvals = "never"; c.Project["p"] = p }, "approvals must be ask or harness"},
		{"policy action", func(c *Config) { p := c.Project["p"]; p.Policy = []Policy{{Action: "maybe"}}; c.Project["p"] = p }, "policy[0]: action"},
		{"policy regex", func(c *Config) {
			p := c.Project["p"]
			p.Policy = []Policy{{Action: "allow", Command: "(("}}
			c.Project["p"] = p
		}, "policy[0]: error parsing regexp"},
		{"mcp", func(c *Config) { p := c.Project["p"]; p.MCP = []MCP{{Name: "m", Type: "http"}}; c.Project["p"] = p }, `mcp "m" incomplete`},
		{"editor name", func(c *Config) { c.Editor.Name = "nope" }, `editor.name: unknown editor "nope" (auto, vscode,`},
		{"editor name from before Grok Build", func(c *Config) { c.Editor.Name = "cursor" }, `editor.name: unknown editor "cursor" (auto, vscode, grokbuild,`},
		{"editor command without a name", func(c *Config) { c.Editor.Command = "code-insiders" }, "editor.command needs an editor.name"},
		{"editor remote unknown", func(c *Config) { c.Editor.Remote = "nope" }, `editor.remote: "nope" is neither an editor that can open files on another machine nor auto or off (auto, off, vscode, grokbuild, windsurf, zed)`},
		{"editor remote without a form", func(c *Config) { c.Editor.Remote = "sublime" }, `editor.remote: "sublime"`},
		{"archive landed", func(c *Config) { p := c.Project["p"]; p.ArchiveLanded = "soon"; c.Project["p"] = p }, `archive_landed must be "never", "now" or an age like 7d or 36h, not "soon"`},
		{"archive landed negative", func(c *Config) { p := c.Project["p"]; p.ArchiveLanded = "-1d"; c.Project["p"] = p }, "archive_landed must be"},
		{"max agent workspaces", func(c *Config) { p := c.Project["p"]; n := -1; p.MaxAgentWorkspaces = &n; c.Project["p"] = p }, "max_agent_workspaces must be 0 (no limit) or more, not -1"},
	} {
		cfg := base()
		c.mod(cfg)
		if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
}

// TestValidateDaemonSettings: a hand-edited [daemon] or [notify] value the
// daemon would replace by its default is refused, as the API refuses it.
func TestValidateDaemonSettings(t *testing.T) {
	for bad, want := range map[string]string{
		"[daemon]\nstalled_after = \"10 minutes\"\n": "daemon.stalled_after",
		"[daemon]\nstalled_after = \"-5m\"\n":        "daemon.stalled_after",
		"[daemon]\nconflict_check = \"-5s\"\n":       "daemon.conflict_check",
		"[daemon]\nconflict_check = \"often\"\n":     "daemon.conflict_check",
		"[daemon]\nport_range = [30000, 20000]\n":    "daemon.port_range",
		"[daemon]\nport_range = [80, 9000]\n":        "daemon.port_range",
		"[daemon]\nport_range = [20000]\n":           "daemon.port_range",
		"[daemon]\nport_range = [20000, 70000]\n":    "daemon.port_range",
		"[daemon]\nport_block = 5000\n":              "daemon.port_block",
		"[daemon]\nport_block = -1\n":                "daemon.port_block",
		"[daemon]\nport_range = [20000, 20004]\n":    "smaller than one block",
		"[notify]\nmin_interval = \"soon\"\n":        "notify.min_interval",
		"[notify]\nntfy_url = \"ntfy.sh/topic\"\n":   "notify.ntfy_url",
	} {
		if _, err := Parse([]byte(bad)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err %v, want %q", bad, err, want)
		}
	}
	for _, good := range []string{
		"[daemon]\nstalled_after = \"20m\"\nconflict_check = \"0\"\nport_range = [30000, 30099]\nport_block = 20\n",
		"[daemon]\nconflict_check = \"5s\"\nport_range = []\n",
		"[notify]\nmin_interval = \"0s\"\nntfy_url = \"https://ntfy.sh/my-topic\"\n",
	} {
		if _, err := Parse([]byte(good)); err != nil {
			t.Errorf("%q: %v", good, err)
		}
	}
}

func TestCloneDir(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home folder")
	}
	for in, want := range map[string]string{"": filepath.Join(home, "src"), "~/code": filepath.Join(home, "code"), "/srv/git/": "/srv/git", " ~/x ": filepath.Join(home, "x")} {
		if got, err := (Daemon{CloneDir: in}).CloneDirOrDefault(); err != nil || got != want {
			t.Errorf("clone_dir %q: %q, %v; want %q", in, got, err, want)
		}
	}
	// A relative folder would depend on where the daemon was started.
	if _, err := Parse([]byte("[daemon]\nclone_dir = \"code\"\n")); err == nil || !strings.Contains(err.Error(), "daemon.clone_dir") {
		t.Fatalf("a relative clone_dir: %v", err)
	}
}

func TestDurations(t *testing.T) {
	for in, want := range map[string]time.Duration{"": 5 * time.Minute, "5s": 5 * time.Second, "0": 0, "bad": 5 * time.Minute, "-1s": 5 * time.Minute} {
		if got := (Daemon{ConflictCheck: in}).ConflictCheckInterval(); got != want {
			t.Errorf("conflict_check %q: %v, want %v", in, got, want)
		}
	}
	for in, want := range map[string]time.Duration{"": time.Minute, "0s": 0, "2m": 2 * time.Minute, "x": time.Minute} {
		if got := (Notify{MinInterval: in}).MinIntervalDuration(); got != want {
			t.Errorf("min_interval %q: %v, want %v", in, got, want)
		}
	}
}

// Parse never panics on any input.
func FuzzParse(f *testing.F) {
	f.Add([]byte("[project.p]\nharness = \"claude\"\n[[project.p.repo]]\nname = \"r\"\npath = \"/tmp\"\n"))
	f.Add([]byte("[harness.x]\ncommand = []\n"))
	f.Add([]byte("= = ="))
	f.Fuzz(func(t *testing.T, b []byte) {
		_, _ = Parse(b)
	})
}

func TestSetKeyKeepsComments(t *testing.T) {
	home, _ := os.UserHomeDir()
	cases := []struct{ name, in, want string }{
		{"missing file", "", "[daemon]\npath = '/a:/b'\n"},
		{"no table", "# mine\n[notify]\nmacos = false\n", "# mine\n[notify]\nmacos = false\n\n[daemon]\npath = '/a:/b'\n"},
		{"table without key", "[daemon] # tuning\nstalled_after = \"5m\"\n\n[notify]\n", "[daemon] # tuning\npath = '/a:/b'\nstalled_after = \"5m\"\n\n[notify]\n"},
		{"replace", "[daemon]\n  path = \"/old\" # old\nport_block = 5\n", "[daemon]\npath = '/a:/b'\nport_block = 5\n"},
		{"key in another table stays", "[notify]\npath = \"x\"\n[daemon]\n", "[notify]\npath = \"x\"\n[daemon]\npath = '/a:/b'\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "config.toml")
			if tc.in != "" {
				os.WriteFile(p, []byte(tc.in), 0o600)
			}
			if err := SetKey(p, "daemon", "path", "/a:/b"); err != nil {
				t.Fatal(err)
			}
			got, _ := os.ReadFile(p)
			if string(got) != tc.want {
				t.Fatalf("got:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
	p := filepath.Join(t.TempDir(), "config.toml")
	os.WriteFile(p, []byte("[daemon]\npath = \"~/bin:/usr/bin\"\n"), 0o600)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Daemon.SearchPath(); got != home+"/bin:/usr/bin" {
		t.Fatalf("SearchPath = %q", got)
	}
	if (Daemon{}).SearchPath() != "" {
		t.Fatal("unset path must stay empty")
	}
	// A broken file is never made worse.
	os.WriteFile(p, []byte("[daemon\n"), 0o600)
	if err := SetKey(p, "daemon", "path", "/x"); err == nil {
		t.Fatal("want an error for an unparsable config")
	}
}

// A rule's hash follows its text, not its place; Check refuses what would
// not load or never match.
func TestPolicyHashAndCheck(t *testing.T) {
	a := Policy{Kind: "execute", Command: "^npm test", Action: "allow"}
	b := a
	if a.Hash() != b.Hash() || len(a.Hash()) != 16 {
		t.Fatalf("hash: %q %q", a.Hash(), b.Hash())
	}
	b.AllowCompound = true
	if a.Hash() == b.Hash() {
		t.Fatal("allow_compound does not change the hash")
	}
	if (Policy{Kind: "*", Action: "deny"}).Hash() != (Policy{Action: "deny"}).Hash() {
		t.Fatal(`kind "*" and "" hash differently`)
	}
	for _, ok := range []Policy{a, {Action: "deny"}, {Kind: "*", Path: "^/w/", Action: "ask"}, {Kind: "*", Action: "allow"}} {
		if err := ok.Check(); err != nil {
			t.Errorf("%+v: %v", ok, err)
		}
	}
	for _, bad := range []Policy{{Kind: "read"}, {Action: "allow"}, {Kind: "exec", Action: "allow"}, {Command: "(", Action: "allow"}, {Path: "[", Action: "deny"}} {
		if err := bad.Check(); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
}

func TestStopsAndBuiltinEnv(t *testing.T) {
	c, err := Parse([]byte(`
[harness.claude]
env = { CLAUDE_CODE_ENABLE_TASKS = "0", OTHER = "x" }

[harness.mine]
command = ["mine"]
stops = { ask = ["default"], plan = ["collaboration_mode=plan", "read-only"] }

[project.p]
stop = "edits"
[[project.p.repo]]
name = "r"
path = "/tmp/r"
`))
	if err != nil {
		t.Fatal(err)
	}
	env := c.Harness["claude"].Env
	if env["CLAUDE_CODE_ENABLE_TODO_TOOLS"] != "1" || env["CLAUDE_CODE_ENABLE_TASKS"] != "0" || env["CLAUDE_CODE_ARTIFACT"] != "1" || env["OTHER"] != "x" {
		t.Errorf("claude env: %v", env)
	}
	if builtinHarness["claude"].Env["OTHER"] != "" {
		t.Error("the built-in env was changed")
	}
	if got := c.Harness["claude"].StopSettings(StopEdits); len(got) != 1 || got[0] != (StopSetting{"", "acceptEdits"}) {
		t.Errorf("claude edits: %v", got)
	}
	if got := c.Harness["mine"].StopSettings(StopPlan); len(got) != 2 || got[0] != (StopSetting{"collaboration_mode", "plan"}) || got[1] != (StopSetting{"", "read-only"}) {
		t.Errorf("mine plan: %v", got)
	}
	if c.Project["p"].Stop != StopEdits || !StopAsks(StopPlan) || StopAsks(StopAuto) {
		t.Error("stop")
	}
	for _, bad := range []string{
		"[harness.x]\ncommand = [\"x\"]\nstops = { yolo = [\"a\"] }\n",
		"[harness.x]\ncommand = [\"x\"]\nstops = { ask = [\"mode=\"] }\n",
		"[project.p]\nstop = \"yolo\"\n[[project.p.repo]]\nname = \"r\"\npath = \"/tmp/r\"\n",
	} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("accepted: %s", bad)
		}
	}
}

// A tool rule's name in each harness's form; the built-in harnesses bring
// theirs, and a harness of one's own keeps its own.
func TestMCPToolName(t *testing.T) {
	for _, c := range []struct{ form, rule, want string }{
		{"mcp__{server}__{tool}", "sulky.commit", "mcp__sulky__commit"},
		{"{server}_{tool}", "sulky.pull_request", "sulky_pull_request"},
		{"mcp__{server}__{tool}", "my tools.do.it", "mcp__my_tools__do_it"},
		{"", "sulky.commit", ""},
		{"mcp__{server}__{tool}", "commit", ""},
	} {
		if got := MCPToolName(c.form, c.rule); got != c.want {
			t.Errorf("MCPToolName(%q, %q) = %q, want %q", c.form, c.rule, got, c.want)
		}
	}
	cfg, err := Parse([]byte("[harness.claude]\nmodel = \"x\"\n[harness.mine]\ncommand = [\"x\"]\nmcp_tool_name = \"{tool}@{server}\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Harness["claude"].MCPToolName; got != "mcp__{server}__{tool}" {
		t.Errorf("claude: %q", got)
	}
	for _, name := range []string{"codex", "antigravity"} {
		if got := cfg.Harness[name].MCPToolName; got != "{server}.{tool}" {
			t.Errorf("%s: sulky names its MCP tools in the neutral form: %q", name, got)
		}
	}
	if got := cfg.Harness["mine"].MCPToolName; got != "{tool}@{server}" {
		t.Errorf("own harness: %q", got)
	}
}

// The cap of the tool wait per harness: the built-in ones bring theirs,
// Codex takes sulky's server through CODEX_CONFIG, an own harness falls
// back to DefaultWaitMax, and stalled_after bounds every cap.
func TestWaitMax(t *testing.T) {
	cfg, err := Parse([]byte("[harness.codex]\nauth = \"subscription\"\n[harness.mine]\ncommand = [\"x\"]\n[harness.slow]\ncommand = [\"x\"]\nwait_max = 900\n"))
	if err != nil {
		t.Fatal(err)
	}
	// Antigravity fails an MCP call after 180 s (docs/spikes/antigravity.md).
	for name, want := range map[string]int{"claude": 480, "opencode": 480, "codex": 480, "antigravity": 120, "mine": DefaultWaitMax, "slow": 480} {
		if got := cfg.WaitMax(cfg.Harness[name]); got != want {
			t.Errorf("%s: %d, want %d", name, got, want)
		}
	}
	if got := cfg.Harness["codex"].MCPConfigEnv; got != "CODEX_CONFIG" {
		t.Errorf("codex mcp_config_env: %q", got)
	}
	if got := cfg.Harness["claude"].MCPConfigEnv + cfg.Harness["opencode"].MCPConfigEnv + cfg.Harness["antigravity"].MCPConfigEnv + cfg.Harness["mine"].MCPConfigEnv; got != "" {
		t.Errorf("only codex takes its server through the environment: %q", got)
	}
	cfg.Daemon.StalledAfter = "1h"
	if got := cfg.WaitMax(cfg.Harness["slow"]); got != 900 {
		t.Errorf("slow under stalled_after 1h: %d", got)
	}
	cfg.Daemon.StalledAfter = "5m"
	if got := cfg.WaitMax(cfg.Harness["claude"]); got != 300-WaitMargin {
		t.Errorf("claude under stalled_after 5m: %d", got)
	}
	cfg.Daemon.StalledAfter = "1m"
	if got := cfg.WaitMax(cfg.Harness["claude"]); got != MinWait {
		t.Errorf("claude under stalled_after 1m: %d", got)
	}
	if _, err := Parse([]byte("[harness.mine]\ncommand = [\"x\"]\nwait_max = -1\n")); err == nil || !strings.Contains(err.Error(), "wait_max") {
		t.Errorf("negative wait_max: %v", err)
	}
}

// Codex' plan windows come from its app-server: the built-in harness
// brings the arguments, an own codex section keeps them, limits_args = []
// turns them off, and no other harness has them.
func TestLimitsArgs(t *testing.T) {
	cfg, err := Parse([]byte("[harness.codex]\nauth = \"subscription\"\n[harness.codex2]\ncommand = [\"x\"]\nlimits_args = [\"cli\", \"app-server\"]\n[harness.mine]\ncommand = [\"x\"]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(cfg.Harness["codex"].LimitsArgs, " "); got != "cli app-server" {
		t.Errorf("codex: %q", got)
	}
	if got := strings.Join(cfg.Harness["codex2"].LimitsArgs, " "); got != "cli app-server" {
		t.Errorf("own codex: %q", got)
	}
	for _, name := range []string{"claude", "opencode", "antigravity", "mine"} {
		if got := cfg.Harness[name].LimitsArgs; len(got) != 0 {
			t.Errorf("%s: %q", name, got)
		}
	}
	cfg, err = Parse([]byte("[harness.codex]\nlimits_args = []\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Harness["codex"].LimitsArgs; len(got) != 0 {
		t.Errorf("limits_args = [] keeps %q", got)
	}
}

// Antigravity's plan windows come from `agy usage --json`: the built-in
// harness brings the command, limits_command = [] turns it off, and no
// other built-in harness has one.
func TestLimitsCommand(t *testing.T) {
	cfg, err := Parse([]byte("[harness.mine]\ncommand = [\"x\"]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(cfg.Harness["antigravity"].LimitsCommand, " "); got != "agy usage --json" || !cfg.Harness["antigravity"].HasLimits() {
		t.Errorf("antigravity: %q", got)
	}
	for _, name := range []string{"claude", "opencode", "codex", "mine"} {
		if got := cfg.Harness[name].LimitsCommand; len(got) != 0 {
			t.Errorf("%s: %q", name, got)
		}
	}
	if !cfg.Harness["codex"].HasLimits() || cfg.Harness["claude"].HasLimits() {
		t.Error("HasLimits: codex through limits_args, claude not at all")
	}
	cfg, err = Parse([]byte("[harness.antigravity]\nlimits_command = []\n"))
	if err != nil {
		t.Fatal(err)
	}
	if h := cfg.Harness["antigravity"]; len(h.LimitsCommand) != 0 || h.HasLimits() {
		t.Errorf("limits_command = [] keeps %q", h.LimitsCommand)
	}
}

// A harness of one's own that runs a built-in adapter is another account of
// that agent: it inherits what describes the adapter (not the settings),
// whatever the version pin or the path of the command; the person's own
// agent_label wins.
func TestInheritAdapter(t *testing.T) {
	cfg, err := Parse([]byte(`
[harness.claude-work]
command = ["npx", "-y", "@agentclientprotocol/claude-agent-acp@0.1.0"]
[harness.claude-loose]
command = ["npx", "--yes", "@agentclientprotocol/claude-agent-acp"]
agent_label = "Mine"
[harness.agy-two]
command = ["/home/x/.local/bin/agy", "acp"]
[harness.oc-two]
command = ["/opt/opencode", "acp"]
[harness.other]
command = ["other-agent"]
`))
	if err != nil {
		t.Fatal(err)
	}
	cw := cfg.Harness["claude-work"]
	if cw.AgentLabel != "Claude" || !cw.ReportsLimits || cw.AccountOrder != 1 || cw.Resume != "" || cw.Stops != nil {
		t.Errorf("claude-work: %+v", cw)
	}
	if h := cfg.Harness["claude-loose"]; h.AgentLabel != "Mine" || !h.ReportsLimits {
		t.Errorf("claude-loose: %+v", h)
	}
	if h := cfg.Harness["agy-two"]; h.AgentLabel != "Antigravity" || h.AccountOrder != 3 || h.UpdateCommand != "agy update" || h.HasLimits() {
		t.Errorf("agy-two: %+v", h)
	}
	if h := cfg.Harness["oc-two"]; h.AgentLabel != "OpenCode" || !h.WarnAnthropicModels || h.AccountOrder != 0 {
		t.Errorf("oc-two: %+v", h)
	}
	if h := cfg.Harness["other"]; h.AgentLabel != "" || h.ReportsLimits || h.AccountOrder != 0 || h.UpdateCommand != "" {
		t.Errorf("other: %+v", h)
	}
}

// AskEnvFor merges a rule per MCP server into ask_env, keeping the order
// of what is there (the last matching rule wins in OpenCode).
func TestAskEnvFor(t *testing.T) {
	c, err := Parse(nil)
	if err != nil {
		t.Fatal(err)
	}
	oc := c.Harness["opencode"]
	env, err := oc.AskEnvFor([]string{"docs", "my.srv", "sulky", "docs"})
	want := `{"permission":{"edit":"ask","bash":"ask","webfetch":"ask","docs_*":"ask","my_srv_*":"ask","sulky_*":"ask"}}`
	if err != nil || env["OPENCODE_CONFIG_CONTENT"] != want {
		t.Fatalf("object: %v %q", err, env)
	}
	if env, err = oc.AskEnvFor(nil); err != nil || env["OPENCODE_CONFIG_CONTENT"] != oc.AskEnv["OPENCODE_CONFIG_CONTENT"] {
		t.Fatalf("no servers: %v %q", err, env)
	}
	// The permissions array is appended to.
	h := Harness{AskEnv: map[string]string{"X": `{"permissions":[{"action":"*","resource":"*","effect":"allow"}],"k":1}`},
		AskMCPEnv: map[string]string{"X": `{"permissions":[{"action":"{server}_*","resource":"*","effect":"ask"}]}`}}
	env, err = h.AskEnvFor([]string{"a"})
	if want := `{"permissions":[{"action":"*","resource":"*","effect":"allow"},{"action":"a_*","resource":"*","effect":"ask"}],"k":1}`; err != nil || env["X"] != want {
		t.Fatalf("array: %v %q", err, env)
	}
	// A variable ask_env leaves out starts empty; one that is no object is
	// an error and stays as it was.
	h.AskEnv = nil
	if env, err = h.AskEnvFor([]string{"a"}); err != nil || env["X"] != `{"permissions":[{"action":"a_*","resource":"*","effect":"ask"}]}` {
		t.Fatalf("new: %v %q", err, env)
	}
	h.AskEnv = map[string]string{"X": "nope"}
	if env, err = h.AskEnvFor([]string{"a"}); err == nil || env["X"] != "nope" {
		t.Fatalf("not an object: %v %q", err, env)
	}
	// The original stays untouched.
	if oc.AskEnv["OPENCODE_CONFIG_CONTENT"] != `{"permission":{"edit":"ask","bash":"ask","webfetch":"ask"}}` {
		t.Fatalf("built-in changed: %q", oc.AskEnv)
	}
}

func TestEditorSection(t *testing.T) {
	c, err := Parse([]byte(""))
	if err != nil || c.Editor.Name != "auto" || c.Editor.Command != "" {
		t.Fatalf("default: %v %+v", err, c.Editor)
	}
	c, err = Parse([]byte("[editor]\nname = \"vscode\"\ncommand = \"code-insiders\"\n"))
	if err != nil || c.Editor.Name != "vscode" || c.Editor.Command != "code-insiders" {
		t.Fatalf("set: %v %+v", err, c.Editor)
	}
	if c.Editor.Remote != "auto" {
		t.Fatalf("remote default: %q", c.Editor.Remote)
	}
	for _, v := range []string{"auto", "off", "zed", "vscode"} {
		c, err = Parse([]byte("[editor]\nremote = \"" + v + "\"\n"))
		if err != nil || c.Editor.Remote != v || c.Editor.Name != "auto" {
			t.Fatalf("remote %s: %v %+v", v, err, c.Editor)
		}
	}
	for _, v := range []string{"sublime", "cursor", "nope"} {
		if _, err := Parse([]byte("[editor]\nremote = \"" + v + "\"\n")); err == nil || !strings.Contains(err.Error(), "editor.remote") {
			t.Fatalf("remote %s: %v", v, err)
		}
	}
	if _, err := Parse([]byte("[editor]\nname = \"nope\"\n")); err == nil || !strings.Contains(err.Error(), "editor.name") {
		t.Fatalf("unknown editor: %v", err)
	}
}
