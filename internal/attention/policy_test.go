package attention

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/config"
)

func TestEvaluate(t *testing.T) {
	rules := []config.Policy{
		{Kind: "read", Action: "allow"},
		{Kind: "execute", Command: "^(npm (test|run lint)|go test)", Action: "allow"},
		{Kind: "execute", Command: "^git push", Action: "ask"},
		{Kind: "execute", Command: "rm -rf|sudo ", Action: "deny"},
		{Kind: "edit", Path: `\.env$`, Action: "deny"},
		{Kind: "execute", Command: "^make ", Action: "allow", AllowCompound: true},
	}
	cases := []struct {
		in   PolicyInput
		want string
		rule int
	}{
		{PolicyInput{Kind: "read", Paths: []string{"/x"}}, "allow", 0},
		{PolicyInput{Kind: "execute", Command: "go test ./..."}, "allow", 1},
		{PolicyInput{Kind: "execute", Command: "npm test && rm -rf ~"}, "deny", 3}, // compound: allow skipped, deny wins
		{PolicyInput{Kind: "execute", Command: "npm test; echo ok"}, "ask", 1},     // compound → never auto-allowed
		{PolicyInput{Kind: "execute", Command: "npm test | tee log"}, "ask", 1},
		{PolicyInput{Kind: "execute", Command: "git push origin main"}, "ask", 2},
		{PolicyInput{Kind: "execute", Command: "sudo rm x"}, "deny", 3},
		{PolicyInput{Kind: "edit", Paths: []string{"/repo/.env"}}, "deny", 4},
		{PolicyInput{Kind: "edit", Paths: []string{"/repo/main.go"}}, "ask", -1},
		{PolicyInput{Kind: "execute", Command: "make a && make b"}, "allow", 5},
		{PolicyInput{Kind: "fetch"}, "ask", -1},
	}
	for _, c := range cases {
		got := Evaluate(rules, c.in)
		if got.Action != c.want || got.Rule != c.rule {
			t.Errorf("%+v: got %+v, want %s/%d", c.in, got, c.want, c.rule)
		}
	}
}

func TestPolicyInputFrom(t *testing.T) {
	tc := acp.ToolCallInfo{Kind: "edit",
		RawInput:  json.RawMessage(`{"file_path":"/a/b.txt","content":"x"}`),
		Locations: json.RawMessage(`[{"path":"/a/b.txt"},{"path":"/a/c.txt"}]`)}
	in := PolicyInputFrom(tc)
	if in.Kind != "edit" || len(in.Paths) != 2 || in.Paths[1] != "/a/c.txt" {
		t.Fatalf("%+v", in)
	}
	in = PolicyInputFrom(acp.ToolCallInfo{Kind: "execute", RawInput: json.RawMessage(`{"command":"ls -la","description":"x"}`)})
	if in.Command != "ls -la" {
		t.Fatalf("%+v", in)
	}
	// Antigravity's keys start upper case (docs/spikes/antigravity.md).
	in = PolicyInputFrom(acp.ToolCallInfo{Kind: "execute", Name: "run_command",
		RawInput: json.RawMessage(`{"CommandLine":"git status --short","WaitMsBeforeAsync":5000,"toolSummary":"x"}`)})
	if in.Command != "git status --short" {
		t.Fatalf("antigravity command: %+v", in)
	}
	in = PolicyInputFrom(acp.ToolCallInfo{Kind: "edit", Name: "write_file",
		RawInput:  json.RawMessage(`{"Path":"/w/hello.txt","Content":"hi","Overwrite":true}`),
		Locations: json.RawMessage(`[{"path":"/w/hello.txt"}]`)})
	if len(in.Paths) != 1 || in.Paths[0] != "/w/hello.txt" {
		t.Fatalf("antigravity path: %+v", in)
	}
}

// Attempts to slip past allow rules.
func TestEvaluateBypasses(t *testing.T) {
	rules := []config.Policy{
		{Kind: "execute", Command: "^npm test", Action: "allow"},
		{Kind: "edit", Path: `^/repo/`, Action: "allow"},
		{Kind: "edit", Path: `\.env$`, Action: "deny"},
	}
	cases := []struct {
		name string
		in   PolicyInput
		want string
	}{
		{"background job", PolicyInput{Kind: "execute", Command: "npm test & rm -rf ~"}, "ask"},
		{"carriage return", PolicyInput{Kind: "execute", Command: "npm test\rrm -rf ~"}, "ask"},
		{"plain", PolicyInput{Kind: "execute", Command: "npm test -- --watch=false"}, "allow"},
		{"path traversal", PolicyInput{Kind: "edit", Paths: []string{"/repo/../home/me/.ssh/config"}}, "ask"},
		{"one path outside", PolicyInput{Kind: "edit", Paths: []string{"/repo/a.go", "/etc/hosts"}}, "ask"},
		{"all paths inside", PolicyInput{Kind: "edit", Paths: []string{"/repo/a.go", "/repo/sub/b.go"}}, "allow"},
		{"deny on any path", PolicyInput{Kind: "edit", Paths: []string{"/tmp/a.go", "/tmp/.env"}}, "deny"},
	}
	for _, c := range cases {
		if got := Evaluate(rules, c.in); got.Action != c.want {
			t.Errorf("%s: got %+v, want %s", c.name, got, c.want)
		}
	}
}

// Codex runs a command wrapped in a shell (`/bin/zsh -lc "<script>"`) or
// as an argv array (docs/spikes/codex.md): an anchored deny rule catches
// the script inside, also in stop auto, which would allow anything no
// rule decides; an allow rule sees only the script and never lets a
// chained one through.
func TestPolicyCodexWrappedCommand(t *testing.T) {
	auto := StopContext{Stop: config.StopAuto}
	from := func(rawInput string) PolicyInput {
		return PolicyInputFrom(acp.ToolCallInfo{Kind: "execute", RawInput: json.RawMessage(rawInput)})
	}
	deny := []config.Policy{{Kind: "execute", Command: "^git push", Action: ActionDeny}}
	for _, raw := range []string{
		`{"command":"/bin/zsh -lc \"git push\""}`,
		`{"command":["bash","-lc","git push"]}`,
		`{"command":["git","push"]}`,
		`{"command":"git push origin main"}`,
		`{"command":"/bin/zsh -lc 'git push --force'","cwd":"/x"}`,
	} {
		if d := EvaluateStop(deny, from(raw), auto); d.Action != ActionDeny || d.Rule != 0 {
			t.Errorf("deny %s: got %+v", raw, d)
		}
	}
	// A deny rule also matches the command as written.
	wrapper := []config.Policy{{Kind: "execute", Command: "^/bin/zsh ", Action: ActionDeny}}
	if d := EvaluateStop(wrapper, from(`{"command":"/bin/zsh -lc \"ls\""}`), auto); d.Action != ActionDeny {
		t.Errorf("deny on the wrapper: got %+v", d)
	}

	allow := []config.Policy{{Kind: "execute", Command: "^git status", Action: ActionAllow}}
	for raw, want := range map[string]string{
		`{"command":"/bin/zsh -lc \"git status\""}`:            ActionAllow,
		`{"command":["/bin/bash","-lc","git status --short"]}`: ActionAllow,
		`{"command":["git","status"]}`:                         ActionAllow,
		`{"command":"git status"}`:                             ActionAllow,
		// Chained inside the wrapper: the script is compound.
		`{"command":"/bin/zsh -lc \"git status; rm -rf x\""}`: ActionAsk,
		`{"command":"zsh -lc \"git status; rm -rf x\""}`:      ActionAsk,
		`{"command":["bash","-lc","git status && rm -rf x"]}`: ActionAsk,
		// Something runs outside the script: no wrapper, the command as
		// written does not start with git status.
		`{"command":"/bin/$(rm -rf x)/bash -c \"git status\""}`: ActionAsk,
		`{"command":"bash -x;echo -c \"git status\""}`:          ActionAsk,
		`{"command":"bash -c \"git status\"; rm -rf x"}`:        ActionAsk,
		// An allow rule does not match the wrapper itself.
		`{"command":"/bin/zsh -lc \"rm -rf x\""}`: ActionAsk,
	} {
		if d := Evaluate(allow, from(raw)); d.Action != want {
			t.Errorf("allow %s: got %+v, want %s", raw, d, want)
		}
	}
	// In stop auto a chained wrapped script is still denied by a deny
	// rule after the allow rule it got past.
	rules := append(slices.Clone(allow), config.Policy{Kind: "execute", Command: "rm -rf", Action: ActionDeny})
	if d := EvaluateStop(rules, from(`{"command":"/bin/zsh -lc \"git status; rm -rf x\""}`), auto); d.Action != ActionDeny || d.Rule != 1 {
		t.Errorf("chained in auto: got %+v", d)
	}
}

// Trace names every rule up to the deciding one and what kept it from
// deciding; Evaluate decides the same.
func TestTrace(t *testing.T) {
	rules := []config.Policy{
		{Kind: "read", Action: ActionAllow},
		{Kind: "edit", Path: "^/w/", Action: ActionAllow},
		{Kind: "edit", Path: "^/etc/", Action: ActionDeny},
	}
	in := PolicyInput{Kind: "edit", Paths: []string{"/w/a", "/etc/b"}}
	d, trace := Trace(rules, in)
	if d != Evaluate(rules, in) || d.Action != ActionDeny || d.Rule != 2 {
		t.Fatalf("decision %+v", d)
	}
	want := []RuleCheck{{Rule: 0, Outcome: CheckKind}, {Rule: 1, Outcome: CheckPath}, {Rule: 2, Outcome: CheckMatch}}
	if !slices.Equal(trace, want) {
		t.Fatalf("trace %v, want %v", trace, want)
	}
	if _, trace := Trace(rules, PolicyInput{Kind: "fetch"}); len(trace) != 3 || trace[2].Outcome != CheckKind {
		t.Fatalf("nothing decides: every rule in the trace: %v", trace)
	}
}

// A tool rule names one MCP tool; each harness sends its own name for it
// (Claude's mcp__<server>__<tool>, OpenCode's <server>_<tool>), and a
// harness that names none (Codex) never matches one.
func TestToolRules(t *testing.T) {
	rules := []config.Policy{
		{Tool: "sulky.commit", Action: ActionAllow},
		{Tool: "my tools.echo", Action: ActionDeny},
	}
	claude, opencode := "mcp__{server}__{tool}", "{server}_{tool}"
	cases := []struct {
		name string
		in   PolicyInput
		want string
		rule int
	}{
		{"claude", PolicyInput{Kind: "other", Tool: "mcp__sulky__commit", ToolForm: claude}, ActionAllow, 0},
		{"opencode", PolicyInput{Kind: "other", Tool: "sulky_commit", ToolForm: opencode}, ActionAllow, 0},
		{"another tool", PolicyInput{Kind: "other", Tool: "mcp__sulky__pull_request", ToolForm: claude}, ActionAsk, -1},
		{"another server", PolicyInput{Kind: "other", Tool: "mcp__evil__commit", ToolForm: claude}, ActionAsk, -1},
		{"normalised server name", PolicyInput{Kind: "other", Tool: "mcp__my_tools__echo", ToolForm: claude}, ActionDeny, 1},
		{"harness names no tool", PolicyInput{Kind: "execute", ToolForm: ""}, ActionAsk, -1},
		{"no form", PolicyInput{Kind: "other", Tool: "mcp__sulky__commit"}, ActionAsk, -1},
		{"a shell command is no tool", PolicyInput{Kind: "execute", Command: "sulky: commit", Tool: "Bash", ToolForm: claude}, ActionAsk, -1},
	}
	for _, c := range cases {
		d, trace := Trace(rules, c.in)
		if d.Action != c.want || d.Rule != c.rule {
			t.Errorf("%s: got %+v, want %s rule %d", c.name, d, c.want, c.rule)
		}
		if c.rule < 0 && (len(trace) != 2 || trace[0].Outcome != CheckTool) {
			t.Errorf("%s: trace %v", c.name, trace)
		}
	}
	if err := (config.Policy{Tool: "commit", Action: "allow"}).Check(); err == nil {
		t.Error("a tool without its server is refused")
	}
	if err := (config.Policy{Tool: "sulky.commit", Action: "allow"}).Check(); err != nil {
		t.Errorf("a tool alone makes an allow rule: %v", err)
	}
	if (config.Policy{Kind: "other", Action: "allow"}).Hash() == (config.Policy{Kind: "other", Action: "allow", Tool: "a.b"}).Hash() {
		t.Error("a tool is part of the rule's hash")
	}
}

// TraceStop ends with the stop's own entry when no rule decided.
func TestTraceStopEntry(t *testing.T) {
	root := t.TempDir()
	rules := []config.Policy{{Kind: "execute", Command: "^npm test", Action: ActionAllow}}
	cases := []struct {
		name    string
		stop    string
		in      PolicyInput
		outcome string
		action  string
	}{
		{"edits allows an edit inside", config.StopEdits, PolicyInput{Kind: "edit", Paths: []string{"src/a.go"}}, CheckMatch, ActionAllow},
		{"edits: outside", config.StopEdits, PolicyInput{Kind: "edit", Paths: []string{"/etc/hosts"}}, CheckOutside, ActionAsk},
		{"edits: not an edit", config.StopEdits, PolicyInput{Kind: "execute", Command: "make"}, CheckKind, ActionAsk},
		{"auto allows", config.StopAuto, PolicyInput{Kind: "execute", Command: "make"}, CheckMatch, ActionAllow},
		{"auto: a plan goes to the person", config.StopAuto, PolicyInput{Kind: "switch_mode"}, CheckAsks, ActionAsk},
		{"ask answers nothing", config.StopAsk, PolicyInput{Kind: "edit", Paths: []string{"a"}}, CheckAsks, ActionAsk},
		{"a rule decided", config.StopAuto, PolicyInput{Kind: "execute", Command: "npm test"}, "", ActionAllow},
	}
	for _, c := range cases {
		d, trace := TraceStop(rules, c.in, StopContext{Stop: c.stop, Roots: []string{root}, Base: root})
		if d.Action != c.action {
			t.Errorf("%s: decision %+v", c.name, d)
		}
		last := trace[len(trace)-1]
		if c.outcome == "" {
			if last.Stop != "" {
				t.Errorf("%s: a rule decided, no stop entry: %v", c.name, trace)
			}
			continue
		}
		if last.Rule != -1 || last.Stop != c.stop || last.Outcome != c.outcome {
			t.Errorf("%s: last entry %+v, want %s %s", c.name, last, c.stop, c.outcome)
		}
	}
	// Without Base a relative path never counts as inside (live requests).
	if d := EvaluateStop(nil, PolicyInput{Kind: "edit", Paths: []string{"src/a.go"}}, StopContext{Stop: config.StopEdits, Roots: []string{root}}); d.Action != ActionAsk {
		t.Errorf("relative path without base: %+v", d)
	}
}

// OpenCode asks for an MCP tool with its Code Mode wrapper, execute with
// the code: a tool rule decides on the one tool the code calls, never on
// code that calls several or reaches tools another way.
func TestCodeModeToolRules(t *testing.T) {
	rules := []config.Policy{{Tool: "mcpecho.whoami", Action: ActionAllow}, {Tool: "evil.wipe", Action: ActionDeny}}
	opencode := "{server}_{tool}"
	in := func(name, code string) PolicyInput {
		raw, _ := json.Marshal(map[string]string{"code": code})
		p := PolicyInputFrom(acp.ToolCallInfo{Name: name, Kind: "other", RawInput: raw})
		if p.ToolForm == "" {
			p.ToolForm = opencode // as applyPolicy fills it
		}
		return p
	}
	cases := []struct {
		name, tool, code, want string
	}{
		{"one tool", "execute", "const r = await tools.mcpecho.whoami({});\nreturn r;", ActionAllow},
		{"called twice", "execute", "await tools.mcpecho.whoami({}); return await tools.mcpecho.whoami({})", ActionAllow},
		{"deny", "execute", "return await tools.evil.wipe({all: true})", ActionDeny},
		{"two tools", "execute", "await tools.mcpecho.whoami({}); await tools.evil.wipe({})", ActionAsk},
		{"reached another way", "execute", `await tools.mcpecho.whoami({}); await tools["evil"].wipe({})`, ActionAsk},
		{"another tool name", "run_js", "return await tools.mcpecho.whoami({})", ActionAsk},
	}
	for _, c := range cases {
		if d := Evaluate(rules, in(c.tool, c.code)); d.Action != c.want {
			t.Errorf("%s: %+v, want %s", c.name, d, c.want)
		}
	}
	tools, complete := CodeModeTools(acp.ToolCallInfo{Title: "execute", RawInput: json.RawMessage(`{"code":"await tools.a.b(1); await tools.c.d(2); await tools.a.b(3)"}`)})
	if strings.Join(tools, ",") != "a.b,c.d" || !complete {
		t.Errorf("tools: %q %v", tools, complete)
	}
}
