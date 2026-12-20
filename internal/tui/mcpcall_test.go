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

// The trail words an MCP call's permission as the approval does: no
// harness title with raw JSON under it, for a request waiting and one nobody
// answered.
func TestMCPPermissionInTrail(t *testing.T) {
	m, _ := conceptModel(t, mcpApprovalDay())
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 60})
	pick(m, "inbox", "shop/round-tax")
	drive(t, m, m.afterSelection(), 0)
	v := plain(m)
	if !strings.Contains(v, "└ ⏸ Approve · propose pull request “Round the order tax once, o") {
		t.Fatalf("the trail node is not in words:\n%s", v)
	}
	if strings.Contains(v, `{"title"`) || strings.Contains(v, "└ ⏸ sulky: pull_request") {
		t.Fatalf("raw call in the trail:\n%s", v)
	}

	e := attention.Entry{Kind: attention.KindPermission, MCP: "github.create_issue", Text: "github: create_issue\n" + `{"repo":"acme/shop"}`}
	if got := mcpPermWords(e); got != "Approve · github: create_issue" {
		t.Fatalf("other server: %q", got)
	}
	e.MCP = ""
	if got := mcpPermWords(e); got != "" {
		t.Fatalf("an entry without mcp keeps the harness's title: %q", got)
	}
	// The answer takes the words back: the call's own text stays.
	nodes := addNode(nil, attention.Entry{Kind: attention.KindToolCall, ToolCallID: "c1", Text: "github: create_issue"}, nil, trailCtx{})
	nodes = addNode(nodes, attention.Entry{Seq: 3, Kind: attention.KindPermission, ToolCallID: "c1", MCP: "github.create_issue", Text: "github: create_issue\n{}"}, nil, trailCtx{})
	if n := nodes[0]; !n.perm || n.permText != "Approve · github: create_issue" || n.text != "github: create_issue" {
		t.Fatalf("pending node: %+v", n)
	}
	nodes = addNode(nodes, attention.Entry{Kind: attention.KindDecision, Approval: "s:3", ToolCallID: "c1", Text: "allow_once: github: create_issue"}, nil, trailCtx{})
	if n := nodes[0]; n.perm || n.permText != "" {
		t.Fatalf("answered node: %+v", n)
	}
}

// A workspace row says the approval in words while an MCP call waits.
func TestSummaryWords(t *testing.T) {
	m, _ := conceptModel(t, mcpApprovalDay())
	pick(m, "inbox", "shop/round-tax")
	it, _ := m.selected()
	if got := summaryWords(it); got != "⏸ Approve · propose pull request “Round the order tax once, on the total”" {
		t.Fatalf("MCP approval: %q", got)
	}
	if v := plain(m); !strings.Contains(v, "approval      2m  ⏸ Approve · prop") || strings.Contains(v, "⏸ sulky: pull_request") {
		t.Fatalf("the sidebar row keeps the harness's title:\n%s", v)
	}
	it.approvals = []store.Approval{{Title: "Run npm test", ToolKind: "execute"}}
	it.session.LastSummary = "⏸ Run npm test"
	if got := summaryWords(it); got != "⏸ Run npm test" {
		t.Fatalf("a command keeps its summary: %q", got)
	}
}

// A marked start-warning entry is the record whatever its text; an
// unmarked one still matches by its lines. Several warnings in one marked
// record leave none for the header.
func TestStartWarningMarked(t *testing.T) {
	sys := attention.Entry{Kind: attention.KindSystem, Text: "one\ntwo", Warning: true}
	if !startWarning(sys, nil) || !startWarning(sys, []string{"zzz"}) {
		t.Error("a marked entry is the record without the session's warnings")
	}
	if startWarning(attention.Entry{Kind: attention.KindMessage, Text: "one", Warning: true}, nil) || startWarning(attention.Entry{Kind: attention.KindSystem, Warning: true}, nil) {
		t.Error("only a system entry with text")
	}
	if !carriesWarning(sys, "two") || carriesWarning(sys, "three") {
		t.Error("a marked record carries the warnings among its lines")
	}
	if carriesWarning(attention.Entry{Kind: attention.KindSystem, Text: "one\ntwo"}, "one") {
		t.Error("an unmarked record of two warnings is not one of them (the old rule)")
	}

	ps := startWarningDay()
	w := &ps[0].ws[0]
	w.sess.Warnings = []string{"one", "two"}
	for i := range w.transcript {
		if w.transcript[i].Warning {
			w.transcript[i].Text = "one\ntwo"
		}
	}
	m, _ := conceptModel(t, ps)
	pick(m, "inbox", "shop/round-tax")
	drive(t, m, m.afterSelection(), 0)
	it, _ := m.selected()
	if len(it.session.Warnings) != 2 {
		t.Fatalf("the session's warnings: %q", it.session.Warnings)
	}
	if got := m.untrailedWarnings(it.session); len(got) != 0 {
		t.Fatalf("both warnings are in the record: %q", got)
	}
}

// I opens the call's arguments whole in the pager; q closes it, and a call
// that is no MCP approval says so.
func TestMCPArgsPager(t *testing.T) {
	m, _ := conceptModel(t, mcpApprovalDay())
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 14})
	pick(m, "inbox", "shop/round-tax")
	drive(t, m, m.afterSelection(), 0)
	key(t, m, "I")
	if m.view != viewPlan || m.plan == nil || m.plan.args == nil {
		t.Fatalf("I did not open the pager: view %v", m.view)
	}
	v := plain(m)
	for _, want := range []string{"arguments · Round tax per order", "Approve · propose pull request", "title:", "  Round the order tax once, on the total", "lines 1–", "more below", "j/k scroll"} {
		if !strings.Contains(v, want) {
			t.Fatalf("misses %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "…") {
		t.Fatalf("a value is cut:\n%s", v)
	}
	key(t, m, "G")
	v = plain(m)
	if !strings.Contains(v, "  main") || strings.Contains(v, "more below") || !strings.Contains(v, "100%") {
		t.Fatalf("the end of the arguments:\n%s", v)
	}
	key(t, m, "x", "a", "1") // read-only: nothing answers from here
	if m.view != viewPlan || m.mode != inputNone {
		t.Fatalf("the pager answers a request: view %v mode %v", m.view, m.mode)
	}
	key(t, m, "q")
	if m.view == viewPlan || m.plan != nil {
		t.Fatalf("q did not close the pager: view %v", m.view)
	}

	pick(m, "inbox", "shop/facet-panel")
	key(t, m, "I", "G")
	all := ansi.Strip(strings.Join(m.plan.args.call.argsLines(80), "\n"))
	if m.view != viewPlan || !strings.Contains(all, "labels:\n  [\"search\",\"tech-debt\"]") || !strings.Contains(all, "assignee:\n  null") || !strings.Contains(plain(m), "is dropped.") {
		t.Fatalf("another server's call, values as JSON:\n%s\n%s", all, plain(m))
	}
	key(t, m, "q")

	c := mcpCall{Args: []mcpArg{{"body", "one\n\n" + strings.Repeat("word ", 30)}}}
	lines := c.argsLines(40)
	if len(lines) < 5 || lines[0] != sBold.Render("body")+sDim.Render(":") || lines[2] != "" || ansi.StringWidth(lines[3]) > 40 {
		t.Fatalf("line breaks kept, long lines wrapped: %q", lines)
	}

	m, _ = conceptModel(t, nil)
	pick(m, "inbox", "shop/round-tax")
	key(t, m, "I")
	if m.view == viewPlan || !strings.Contains(m.flash, "no MCP call") {
		t.Fatalf("I on a command's approval: view %v flash %q", m.view, m.flash)
	}
	openBoard(m, "shop", "shop/main")
	key(t, m, "I")
	if m.view == viewPlan || !strings.Contains(m.flash, "no pending approval") {
		t.Fatalf("I without an approval: view %v flash %q", m.view, m.flash)
	}
}
