package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/supervisor"
)

const nodePlan = "# Round tax once per order\n\n1. move the rounding into `Order.Total`\n2. drop the per-line rounding\n"

// A plan entry is one line in the trail, its heading; none of its markdown
// body reaches the trail.
func TestPlanNodeInTrail(t *testing.T) {
	es := []attention.Entry{
		{Seq: 1, Kind: attention.KindPrompt, Text: "plan the tax fix"},
		{Seq: 2, Kind: attention.KindToolCall, ToolCallID: "c1", Text: "Read order.go"},
		{Seq: 3, Kind: attention.KindPlan, Text: nodePlan},
		{Seq: 3, Kind: attention.KindPermission, ToolCallID: "p1", Text: "Approve Plan"},
	}
	v := ansi.Strip(renderRuns([]run{{entries: es}}, "", trailCtx{}, 100, 30))
	if !strings.Contains(v, "├ ▤ plan · Round tax once per order") {
		t.Fatalf("no plan node:\n%s", v)
	}
	if strings.Contains(v, "Order.Total") || strings.Contains(v, "per-line") {
		t.Fatalf("the plan's markdown is in the trail:\n%s", v)
	}
	if n := strings.Count(v, "plan ·"); n != 1 {
		t.Fatalf("%d plan lines:\n%s", n, v)
	}
	if n := addNode(nil, es[2], nil, trailCtx{}); len(n) != 1 || n[0].kind != "plan" || n[0].text != "plan · Round tax once per order" {
		t.Fatalf("node: %+v", n)
	}
}

// A decision of an MCP call that finds no request to sit under words the
// call as the permission node does.
func TestMCPDecisionInTrail(t *testing.T) {
	d := attention.Entry{Seq: 9, Kind: attention.KindDecision, Approval: "s:8", MCP: "sulky.pull_request", Text: "allow_once: sulky: pull_request"}
	if n := addNode(nil, d, nil, trailCtx{}); len(n) != 1 || n[0].text != "allowed once: propose pull request" {
		t.Fatalf("sulky's tool: %+v", n)
	}
	d.MCP, d.Text = "github.create_issue", "reject_once: github: create_issue"
	if n := addNode(nil, d, nil, trailCtx{}); len(n) != 1 || n[0].text != "denied: github: create_issue" {
		t.Fatalf("other server: %+v", n)
	}
	d.MCP, d.Text = "", "allow_once: Run npm test"
	if n := addNode(nil, d, nil, trailCtx{}); len(n) != 1 || n[0].text != "allowed once: Run npm test" {
		t.Fatalf("no MCP: %+v", n)
	}
}

// Live: the plan event adds the plan entry before the request that shares
// its seq (which is still taken), a changed plan of the turn replaces its
// text, a plan of another turn adds one, a replayed event changes nothing.
func TestLivePlanEvents(t *testing.T) {
	m, _ := setup(t)
	m.Update(transcriptMsg{sessionID: "s1", entries: []attention.Entry{{Seq: 2, Kind: attention.KindPrompt, Text: "plan it"}}, lastSeq: 10})
	ev := func(d supervisor.SessionEventData) {
		m.Update(eventMsg{api.Event{Type: bus.SessionEvent, SessionID: "s1", Data: d}})
	}
	kinds := func() string {
		var ks []string
		for _, e := range m.transcripts["s1"].entries {
			ks = append(ks, e.Kind)
		}
		return strings.Join(ks, " ")
	}
	ev(supervisor.SessionEventData{Seq: 12, Kind: attention.KindPlan, Text: "# One", Turn: 11})
	ev(supervisor.SessionEventData{Seq: 12, Kind: attention.KindPermission, Summary: "Approve Plan"})
	if got := kinds(); got != "prompt plan permission" {
		t.Fatalf("entries: %s", got)
	}
	ev(supervisor.SessionEventData{Seq: 14, Kind: attention.KindPlan, Text: "# One, revised", Turn: 11})
	es := m.transcripts["s1"].entries
	if len(es) != 3 || es[1].Text != "# One, revised" || es[1].Seq != 12 {
		t.Fatalf("revised in place: %+v", es)
	}
	ev(supervisor.SessionEventData{Seq: 14, Kind: attention.KindPlan, Text: "# One, revised", Turn: 11}) // replay
	ev(supervisor.SessionEventData{Seq: 20, Kind: attention.KindPlan, Text: "# Two", Turn: 18})
	if got := kinds(); got != "prompt plan permission plan" {
		t.Fatalf("second turn: %s", got)
	}
	ev(supervisor.SessionEventData{Seq: 21, Kind: attention.KindPlan}) // the checklist's frame: no text
	if got := kinds(); got != "prompt plan permission plan" {
		t.Fatalf("checklist: %s", got)
	}
}

// Live: a request and the decision on an MCP call carry its name and the
// request its arguments, so the trail words them before the transcript is
// fetched again.
func TestLiveMCPEvents(t *testing.T) {
	m, _ := setup(t)
	m.Update(transcriptMsg{sessionID: "s1", entries: []attention.Entry{{Seq: 2, Kind: attention.KindPrompt, Text: "open it"}}, lastSeq: 10})
	ev := func(d supervisor.SessionEventData) {
		m.Update(eventMsg{api.Event{Type: bus.SessionEvent, SessionID: "s1", Data: d}})
	}
	ev(supervisor.SessionEventData{Seq: 11, Kind: attention.KindPermission, Summary: "sulky: pull_request", Text: "sulky: pull_request\n" + `{"title":"Fix login"}`, MCP: "sulky.pull_request"})
	ev(supervisor.SessionEventData{Seq: 12, Kind: attention.KindDecision, Summary: "allow_once: sulky: pull_request", MCP: "sulky.pull_request"})
	ev(supervisor.SessionEventData{Seq: 13, Kind: attention.KindPermission, Summary: "Run npm test"})
	es := m.transcripts["s1"].entries
	if len(es) != 4 {
		t.Fatalf("entries: %+v", es)
	}
	if p := es[1]; p.MCP != "sulky.pull_request" || !strings.Contains(p.Text, `"title":"Fix login"`) {
		t.Fatalf("request: %+v", p)
	}
	if d := es[2]; d.MCP != "sulky.pull_request" || d.Text != "allow_once: sulky: pull_request" {
		t.Fatalf("decision: %+v", d)
	}
	if p := es[3]; p.MCP != "" || p.Text != "Run npm test" {
		t.Fatalf("other request: %+v", p)
	}
	if got := mcpPermWords(es[1]); got != "Approve · propose pull request “Fix login”" {
		t.Fatalf("worded: %q", got)
	}
}

// A tool update's title renames its call live, as the daemon's transcript
// does (Claude opens a Bash call as "Terminal"); its failure names the
// call by the event's summary.
func TestLiveToolTitle(t *testing.T) {
	m, _ := setup(t)
	m.Update(transcriptMsg{sessionID: "s1", entries: []attention.Entry{{Seq: 2, Kind: attention.KindPrompt, Text: "list"}}, lastSeq: 10})
	ev := func(d supervisor.SessionEventData) {
		m.Update(eventMsg{api.Event{Type: bus.SessionEvent, SessionID: "s1", Data: d}})
	}
	ev(supervisor.SessionEventData{Seq: 11, Kind: attention.KindToolCall, ToolCallID: "toolu_1", Summary: "Terminal", ToolKind: "execute", ToolStatus: "pending"})
	ev(supervisor.SessionEventData{Seq: 12, Kind: attention.KindToolUpdate, ToolCallID: "toolu_1", Summary: "git ls-files", ToolTitle: "git ls-files"})
	ev(supervisor.SessionEventData{Seq: 13, Kind: attention.KindToolUpdate, ToolCallID: "toolu_1", Summary: "failed git ls-files", ToolStatus: "failed"})
	es := m.transcripts["s1"].entries
	if len(es) != 3 || es[1].Text != "git ls-files" || es[2].Kind != attention.EntryToolFailed || es[2].Text != "failed git ls-files" {
		t.Fatalf("entries: %+v", es)
	}
}
