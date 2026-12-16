package supervisor

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/paths"
	"github.com/gethash/sulky/internal/store"
)

// A harness with mcp_config_env gets sulky's MCP server in its
// environment, with tool_timeout_sec above the wait cap, and not in
// session/new; the project's servers stay in session/new either way.
func TestSulkyServerThroughEnv(t *testing.T) {
	cfg, err := config.Parse([]byte("[harness.codex]\nauth = \"subscription\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	s := &Supervisor{Layout: paths.Layout{Home: "/h"}, Config: func() *config.Config { return cfg }, ShimCommand: []string{"/bin/sulky", "shim"}}
	p := launchPlan{
		proj: config.Project{MCP: []config.MCP{{Name: "docs", Command: []string{"docs-mcp"}}}},
		ws:   store.Workspace{Repos: []store.WorkspaceRepo{{IsGit: true}}},
	}
	names := func(srvs []acp.MCPServer) (out []string) {
		for _, x := range srvs {
			out = append(out, x.Name+" "+strings.Join(x.Args, " "))
		}
		return out
	}
	p.h = cfg.Harness["claude"]
	if got := names(s.mcpServers(p, "s1")); !slices.Equal(got, []string{"docs ", "sulky mcp --session s1 --orchestrate --max-wait 480"}) {
		t.Fatalf("claude: %q", got)
	}
	p.h = cfg.Harness["codex"]
	if got := names(s.mcpServers(p, "s1")); !slices.Equal(got, []string{"docs "}) {
		t.Fatalf("codex: %q", got)
	}
	srv, ok := s.sulkyServer(p, "s1")
	if !ok {
		t.Fatal("no sulky server")
	}
	env, warning := withMCPConfig([]string{"A=1", "Z=2"}, "CODEX_CONFIG", srv, 600)
	want := `CODEX_CONFIG={"mcp_servers":{"sulky":{"args":["mcp","--session","s1","--orchestrate","--max-wait","480"],"command":"/bin/sulky","env":{"SULKY_HOME":"/h"},"tool_timeout_sec":600}}}`
	if warning != "" || !slices.Equal(env, []string{"A=1", want, "Z=2"}) {
		t.Fatalf("new: %q %q", env, warning)
	}
	// One's own CODEX_CONFIG (harness env) keeps what it says.
	env, warning = withMCPConfig([]string{`CODEX_CONFIG={"model":"m","mcp_servers":{"other":{"command":"o"}}}`}, "CODEX_CONFIG", srv, 600)
	var got struct {
		Model   string                    `json:"model"`
		Servers map[string]map[string]any `json:"mcp_servers"`
	}
	if warning != "" || json.Unmarshal([]byte(strings.TrimPrefix(env[0], "CODEX_CONFIG=")), &got) != nil ||
		got.Model != "m" || got.Servers["other"]["command"] != "o" || got.Servers["sulky"]["tool_timeout_sec"] != float64(600) {
		t.Fatalf("merged: %q %q", env, warning)
	}
	if env, warning = withMCPConfig([]string{"CODEX_CONFIG=[1]"}, "CODEX_CONFIG", srv, 600); warning == "" || env[0] != want {
		t.Fatalf("not an object: %q %q", env, warning)
	}
	// A user's own "sulky" entry is replaced, with a warning.
	if env, warning = withMCPConfig([]string{`CODEX_CONFIG={"mcp_servers":{"sulky":{"command":"mine"}}}`}, "CODEX_CONFIG", srv, 600); !strings.Contains(warning, `"sulky"`) ||
		strings.Contains(env[0], "mine") {
		t.Fatalf("clash: %q %q", env, warning)
	}
	// A project server named "sulky" drops sulky's own, with a warning.
	own := p
	own.proj.MCP = []config.MCP{{Name: "sulky", Command: []string{"mine"}}}
	if _, ok := s.sulkyServer(own, "s1"); ok {
		t.Fatal("sulky's server next to the project's")
	}
	if w := SulkyNameWarning(own.proj); !strings.Contains(w, "rename") {
		t.Fatalf("name warning: %q", w)
	}
	if w := SulkyNameWarning(p.proj); w != "" {
		t.Fatalf("warning without a clash: %q", w)
	}
	// No git: the server without its git tools, in either place.
	p.ws.Repos = nil
	if srv, ok := s.sulkyServer(p, "s1"); !ok || !slices.Equal(srv.Args, []string{"mcp", "--session", "s1", "--no-git", "--orchestrate", "--max-wait", "480"}) {
		t.Fatalf("no git, codex: %v %q", ok, srv.Args)
	}
	p.h = cfg.Harness["claude"]
	if got := names(s.mcpServers(p, "s1")); !slices.Equal(got, []string{"docs ", "sulky mcp --session s1 --no-git --orchestrate --max-wait 480"}) {
		t.Fatalf("no git, claude: %q", got)
	}
	// sulky_tools = false: none, with git or without.
	off := false
	p.proj.SulkyTools = &off
	if _, ok := s.sulkyServer(p, "s1"); ok {
		t.Fatal("a server with sulky_tools = false")
	}
}

func TestModelChoice(t *testing.T) {
	claude := []acp.ConfigOption{{ID: "model", Category: "model", CurrentValue: json.RawMessage(`"default"`),
		Options: json.RawMessage(`[{"value":"default","name":"Default (recommended)","description":"Opus 5.5"},{"value":"haiku","name":"Haiku 5.5"}]`)}}
	if v, n := modelChoice(claude, ""); v != "default" || n != "Opus 5.5" {
		t.Fatal(v, n)
	}
	if v, n := modelChoice(claude, "haiku"); v != "haiku" || n != "Haiku 5.5" {
		t.Fatal(v, n)
	}
	if v, _ := modelChoice(claude, "nope"); v != "default" {
		t.Fatal("unknown requested model falls back to current", v)
	}
	oc := []acp.ConfigOption{{ID: "model", Category: "model", CurrentValue: json.RawMessage(`"corp/Qwen/Qwen3.6-27B"`),
		Options: json.RawMessage(`[{"value":"corp/Qwen/Qwen3.6-27B","name":"corp/Qwen 3.6 27B"}]`)}}
	if _, n := modelChoice(oc, ""); n != "Qwen 3.6 27B" {
		t.Fatal(n)
	}
}

// TestUsableModel: Codex starts on a model from its config that the
// account may not be able to use (docs/spikes/codex.md, "Model errors").
func TestUsableModel(t *testing.T) {
	codex := func(current string) acp.NewSessionResult {
		return acp.NewSessionResult{
			Models: json.RawMessage(`{"currentModelId":"` + current + `[high]","availableModels":[{"modelId":"gpt-6.2-sol[low]"},{"modelId":"gpt-6.2-sol[high]"},{"modelId":"gpt-6.2-astra[low]"}]}`),
			ConfigOptions: []acp.ConfigOption{{ID: "model", Category: "model", CurrentValue: json.RawMessage(`"` + current + `"`),
				Options: json.RawMessage(`[{"value":"gpt-5.5"},{"value":"gpt-6.2-sol"},{"value":"gpt-6.2-astra"}]`)}},
		}
	}
	for _, tc := range []struct {
		name, current, requested, model, note string
	}{
		{"default unusable", "gpt-5.5", "", "gpt-6.2-sol", `the agent's default model "gpt-5.5" is not available to this account – using gpt-6.2-sol`},
		{"default usable", "gpt-6.2-astra", "", "", ""},
		{"requested usable", "gpt-5.5", "gpt-6.2-astra", "gpt-6.2-astra", ""},
		{"requested unusable, default usable", "gpt-6.2-astra", "gpt-5.5", "", `model "gpt-5.5" is not available to this account – keeping gpt-6.2-astra`},
		{"requested unusable, default too", "gpt-5.5", "gpt-5.5", "gpt-6.2-sol", `model "gpt-5.5" is not available to this account – using gpt-6.2-sol`},
		{"requested not offered: configure warns", "gpt-5.5", "o9", "o9", ""},
	} {
		o := codex(tc.current)
		if m, n := usableModel(o.ConfigOptions, acp.UsableModels(o.Models), tc.requested); m != tc.model || n != tc.note {
			t.Errorf("%s: %q %q, want %q %q", tc.name, m, n, tc.model, tc.note)
		}
	}
	// Without the older list (Claude) or with ids the option does not use,
	// nothing changes.
	claude := acp.NewSessionResult{ConfigOptions: []acp.ConfigOption{{ID: "model", Category: "model", CurrentValue: json.RawMessage(`"default"`),
		Options: json.RawMessage(`[{"value":"default"},{"value":"haiku"}]`)}}}
	if m, n := usableModel(claude.ConfigOptions, nil, ""); m != "" || n != "" {
		t.Fatal(m, n)
	}
	if m, n := usableModel(claude.ConfigOptions, []string{"claude-opus-5-5"}, "haiku"); m != "haiku" || n != "" {
		t.Fatal(m, n)
	}
}

// Claude's weeks of one model are limits of their own under their window
// names; every window it names gets its length.
func TestPlanWindowsOfClaude(t *testing.T) {
	var rl acp.RateLimit
	if err := json.Unmarshal([]byte(`{"status":"allowed","rateLimitType":"seven_day_opus","resetsAt":7,
		"unifiedWindows":{"five_hour":{"utilization":0.4,"resetsAt":5},"seven_day":{"utilization":0.2,"resetsAt":6},
		"seven_day_sonnet":{"utilization":0.1,"resetsAt":8},"overage":{"utilization":0.3}}}`), &rl); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, w := range planWindows(&rl, 1) {
		got = append(got, w.Limit+"/"+w.LimitName+"/"+w.Window+"/"+strconv.FormatInt(w.WindowSecs, 10))
	}
	want := []string{"opus/Opus/seven_day_opus/604800", "//five_hour/18000", "//overage/0", "//seven_day/604800", "sonnet/Sonnet/seven_day_sonnet/604800"}
	if !slices.Equal(got, want) {
		t.Fatalf("windows %q, want %q", got, want)
	}
}

// With approvals = "ask", OpenCode gets an ask rule for every MCP server
// of the session, sulky's own included (also without git), so sulky's
// commit tool stays; an ask_env of one's own without ask_mcp_env gets
// none, and commit goes.
func TestAskEnvPerSession(t *testing.T) {
	s := &Supervisor{Layout: paths.Layout{Home: "/h"}, ShimCommand: []string{"/bin/sulky", "shim"}}
	p := launchPlan{
		proj: config.Project{Approvals: "ask", MCP: []config.MCP{{Name: "docs", Command: []string{"docs-mcp"}}}},
		ws:   store.Workspace{Repos: []store.WorkspaceRepo{{IsGit: true}}},
	}
	for _, c := range []struct {
		conf, env string
		commit    bool
	}{
		{"", `{"permission":{"edit":"ask","bash":"ask","webfetch":"ask","docs_*":"ask","sulky_*":"ask"}}`, true},
		{"[harness.opencode]\nask_env = { OPENCODE_CONFIG_CONTENT = '{\"permission\":{\"edit\":\"ask\"}}' }\n", `{"permission":{"edit":"ask"}}`, false},
	} {
		cfg, err := config.Parse([]byte(c.conf))
		if err != nil {
			t.Fatal(err)
		}
		s.Config = func() *config.Config { return cfg }
		p.h = cfg.Harness["opencode"]
		env, err := p.h.AskEnvFor(s.mcpNames(p))
		if err != nil || env["OPENCODE_CONFIG_CONTENT"] != c.env {
			t.Fatalf("%q: env %q %v", c.conf, env, err)
		}
		srv, ok := s.sulkyServer(p, "s1")
		if !ok || slices.Contains(srv.Args, "--no-commit") == c.commit {
			t.Fatalf("%q: sulky server %v %q", c.conf, ok, srv.Args)
		}
		if w := config.MCPWarning(p.proj, p.h, "opencode"); (w == "") != c.commit {
			t.Fatalf("%q: warning %q", c.conf, w)
		}
	}
	// Without git sulky's server stays (without its git tools), and so
	// does its ask rule.
	p.ws.Repos = nil
	if got := s.mcpNames(p); !slices.Equal(got, []string{"docs", "sulky"}) {
		t.Fatalf("no git: %q", got)
	}
	cfg, _ := config.Parse(nil)
	p.h = cfg.Harness["opencode"]
	if env, err := p.h.AskEnvFor(s.mcpNames(p)); err != nil || !strings.Contains(env["OPENCODE_CONFIG_CONTENT"], `"sulky_*":"ask"`) {
		t.Fatalf("no git: env %q %v", env, err)
	}
}
