package tui

import (
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

// An MCP approval is worded from its mcp field and the arguments in its
// detail: sulky's tools in sulky's words, any other server as
// "server: tool".
func TestMCPCallOf(t *testing.T) {
	tests := []struct {
		name    string
		a       store.Approval
		subject string
		args    []mcpArg
		ok      bool
	}{
		{"pull request", store.Approval{MCP: "sulky.pull_request", Detail: `{"title":"Finish the builder","draft":true,"body":"a\nb"}`},
			"propose pull request “Finish the builder”", []mcpArg{{"title", "Finish the builder"}, {"draft", "true"}, {"body", "a\nb"}}, true},
		{"commit", store.Approval{MCP: "sulky.commit", Detail: `{"message":"Round once\n\nlong body"}`},
			"commit “Round once”", []mcpArg{{"message", "Round once\n\nlong body"}}, true},
		{"start workspace", store.Approval{MCP: "sulky.start_workspace", Detail: `{"name":"tax-tests","harness":"opencode","model":"sonnet"}`},
			"start workspace tax-tests · OpenCode · sonnet", []mcpArg{{"name", "tax-tests"}, {"harness", "opencode"}, {"model", "sonnet"}}, true},
		{"wait", store.Approval{MCP: "sulky.wait", Detail: `{"workspaces":["a","b"],"timeout_s":30}`},
			"wait for 2 workspaces", []mcpArg{{"workspaces", `["a","b"]`}, {"timeout_s", "30"}}, true},
		{"no arguments", store.Approval{MCP: "sulky.harnesses"}, "list the harnesses", nil, true},
		{"unknown sulky tool", store.Approval{MCP: "sulky.teleport", Detail: `{}`}, "sulky: teleport", nil, true},
		{"another server", store.Approval{MCP: "github.create_issue", Detail: `{"repo":"acme/shop","labels":["a"],"assignee":null,"n":7}`},
			"github: create_issue", []mcpArg{{"repo", "acme/shop"}, {"labels", `["a"]`}, {"assignee", "null"}, {"n", "7"}}, true},
		{"not json", store.Approval{MCP: "github.create_issue", Detail: `run something`}, "github: create_issue", nil, true},
		{"cut json", store.Approval{MCP: "github.create_issue", Detail: `{"a":"1","b":`}, "github: create_issue", []mcpArg{{"a", "1"}}, true},
		{"not an MCP call", store.Approval{Title: "Run ls", Detail: "ls"}, "", nil, false},
		{"mcp without a tool", store.Approval{MCP: "github"}, "", nil, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c, ok := mcpCallOf(tc.a)
			if ok != tc.ok || c.Subject != tc.subject || !reflect.DeepEqual(c.Args, tc.args) {
				t.Fatalf("got %q %q %v, want %q %q %v", c.Subject, c.Args, ok, tc.subject, tc.args, tc.ok)
			}
		})
	}
}

// approvalWords reads "Approve · …" for an MCP call, else the harness's
// title.
func TestApprovalWords(t *testing.T) {
	if got := approvalWords(store.Approval{Title: "Run ls", Detail: "ls"}); got != "Run ls" {
		t.Fatalf("a command: %q", got)
	}
	got := approvalWords(store.Approval{Title: "sulky: pull_request", MCP: "sulky.pull_request", Detail: `{"title":"Add it"}`})
	if got != "Approve · propose pull request “Add it”" {
		t.Fatalf("sulky's tool: %q", got)
	}
}

// Argument lines are indented, cut with “…” to the width and end in a
// count after maxMCPArgLines.
func TestMCPArgLines(t *testing.T) {
	c := mcpCall{Args: []mcpArg{{"repo", "acme/shop"}, {"body", strings.Repeat("long ", 40)}}}
	got := c.argLines(30)
	if len(got) != 2 {
		t.Fatalf("lines: %q", got)
	}
	if l := ansi.Strip(got[0]); l != "  repo: acme/shop" {
		t.Fatalf("first line %q", l)
	}
	if l := ansi.Strip(got[1]); !strings.HasPrefix(l, "  body: long long") || !strings.HasSuffix(l, "…") || ansi.StringWidth(l) > 30 {
		t.Fatalf("a long value is cut to the width: %q", l)
	}
	var many mcpCall
	for _, k := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		many.Args = append(many.Args, mcpArg{k, "1"})
	}
	lines := many.argLines(40)
	if len(lines) != maxMCPArgLines+1 || ansi.Strip(lines[maxMCPArgLines]) != "  … and 2 more" {
		t.Fatalf("a count of the rest: %q", lines)
	}
}

// An MCP approval reads in words in the inbox and the pane, with its
// arguments under it; no "run" and no raw JSON.
func TestMCPApprovalInPaneAndInbox(t *testing.T) {
	m, _ := conceptModel(t, mcpApprovalDay())
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	pick(m, "inbox", "shop/round-tax")
	drive(t, m, m.afterSelection(), 0)
	v := plain(m)
	for _, want := range []string{
		"Approve · propose pull request “Round the order tax once, on the total”",
		"title: Round the order tax once, on the total",
		"draft: true",
		"Approve · github: create_issue",
		"a allow · A always · x deny",
	} {
		if !strings.Contains(v, want) {
			t.Fatalf("misses %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, `{"title"`) || strings.Contains(v, "⏸ sulky: pull_request") && !strings.Contains(v, "⏸ Approve ·") {
		t.Fatalf("raw call in the view:\n%s", v)
	}
}

// A start warning is a trail line under the run's divider; the header
// carries none. A warning no entry carries (a shim below protocol 3) stays
// in the header.
func TestStartWarningInTrail(t *testing.T) {
	m, _ := conceptModel(t, startWarningDay())
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 60})
	pick(m, "inbox", "shop/round-tax")
	drive(t, m, m.afterSelection(), 0)
	v := plain(m)
	const warn = "the agent's default model “gpt-5.5” is not available to this account – using gpt-6.3-astra"
	pane := v[strings.Index(v, "│")+1:]
	lines := strings.Split(pane, "\n")
	at := -1
	for i, l := range lines {
		if strings.Contains(l, "restarted · Codex") {
			at = i
		}
	}
	if at < 0 || !strings.Contains(lines[at+1], "! the agent's default model") {
		t.Fatalf("the warning does not follow the run's divider:\n%s", v)
	}
	if strings.Count(strings.Join(strings.Fields(v), " "), "! the agent's default model") != 1 {
		t.Fatalf("the warning shows once:\n%s", v)
	}

	// The record is missing: the header says it.
	ps := startWarningDay()
	var es []attention.Entry
	for _, e := range ps[0].ws[0].transcript {
		if e.Text != warn {
			es = append(es, e)
		}
	}
	ps[0].ws[0].transcript = es
	m, _ = conceptModel(t, ps)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 60})
	pick(m, "inbox", "shop/round-tax")
	drive(t, m, m.afterSelection(), 0)
	if v := plain(m); !strings.Contains(v, "! the agent's default model") {
		t.Fatalf("a warning without a record stays in the header:\n%s", v)
	}
}

// Only the entry whose lines are the run's warnings is drawn as one.
func TestStartWarningMatch(t *testing.T) {
	warnings := []string{"one", "two"}
	sys := func(text string) attention.Entry { return attention.Entry{Kind: attention.KindSystem, Text: text} }
	for text, want := range map[string]bool{"one": true, "one\ntwo": true, "two\none": true, "three": false, "one\nthree": false, "": false, "harness started (pid 1)": false} {
		if got := startWarning(sys(text), warnings); got != want {
			t.Errorf("startWarning(%q) = %v", text, got)
		}
	}
	if startWarning(attention.Entry{Kind: attention.KindMessage, Text: "one"}, warnings) || startWarning(sys("one"), nil) {
		t.Error("only a system entry of a run with warnings")
	}
}
