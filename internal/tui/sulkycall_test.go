package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/supervisor"
)

// sulky's own tools are worded by what they did to the workspaces, in
// each state, with a short line of the answer under them.
func TestSulkyWords(t *testing.T) {
	start := &attention.SulkyInput{Name: "tax-tests", Harness: "opencode", Model: "Sonnet 5.5", Prompt: "Write the tax tests\nall of them"}
	cases := []struct {
		name        string
		call        attention.SulkyCall
		status      string
		failed      bool
		text, under string
	}{
		{"start running", attention.SulkyCall{Tool: "start_workspace", Input: start}, "in_progress", false,
			"Starting workspace tax-tests · OpenCode · Sonnet 5.5", "Write the tax tests"},
		{"proposed", attention.SulkyCall{Tool: "start_workspace", Input: start, Result: "Proposed (proposal p1). The person decides…"}, "completed", false,
			"Proposed workspace tax-tests · OpenCode · Sonnet 5.5", "Write the tax tests"},
		{"proposed in plan", attention.SulkyCall{Tool: "start_workspace", Input: &attention.SulkyInput{Name: "tax-tests", Harness: "opencode", Stop: "plan", Prompt: "x"},
			Result: "Proposed (proposal p1)."}, "completed", false, "Proposed workspace tax-tests · OpenCode · Plan", "x"},
		{"ask is not named", attention.SulkyCall{Tool: "start_workspace", Input: &attention.SulkyInput{Name: "tax-tests", Harness: "opencode", Stop: "ask", Prompt: "x"},
			Result: "Proposed (proposal p1)."}, "completed", false, "Proposed workspace tax-tests · OpenCode", "x"},
		{"started", attention.SulkyCall{Tool: "start_workspace", Input: start, Result: "Started workspace shop/tax-tests. Its agent begins…"}, "completed", false,
			"Started workspace shop/tax-tests · OpenCode · Sonnet 5.5", "Write the tax tests"},
		{"start failed", attention.SulkyCall{Tool: "start_workspace", Input: start, Result: "harness \"x\" is not installed"}, "failed", false,
			"start workspace tax-tests · OpenCode · Sonnet 5.5", "harness \"x\" is not installed"},
		{"start unread", attention.SulkyCall{Tool: "start_workspace"}, "", false, "Starting workspace a workspace", ""},
		{"prompted", attention.SulkyCall{Tool: "send_prompt", Input: &attention.SulkyInput{Workspace: "tax-tests", Text: "Also cover refunds"}, Result: "Sent to shop/tax-tests."}, "completed", false,
			"Prompted tax-tests", "Also cover refunds"},
		{"queued", attention.SulkyCall{Tool: "send_prompt", Input: &attention.SulkyInput{Workspace: "tax-tests", Text: "x"}, Result: "Queued for shop/tax-tests: …"}, "completed", false,
			"Queued a prompt for tax-tests", "x"},
		{"waiting", attention.SulkyCall{Tool: "wait", Input: &attention.SulkyInput{Workspaces: []string{"a", "b", "c"}}}, "in_progress", false,
			"Waiting for 3 workspaces", ""},
		{"waited", attention.SulkyCall{Tool: "wait", Input: &attention.SulkyInput{Workspaces: []string{"a", "b", "c"}}, Result: "Changed:\nshop/a: waits for input\nshop/b: ended"}, "completed", false,
			"Waited for 3 workspaces", "shop/a: waits for input · shop/b: ended"},
		{"waited one", attention.SulkyCall{Tool: "wait", Input: &attention.SulkyInput{Workspaces: []string{"docs"}}, Result: "Nothing changed within 4s. Call wait again to keep waiting."}, "completed", false,
			"Waited for docs", "Nothing changed within 4s"},
		{"waited all", attention.SulkyCall{Tool: "wait", Input: &attention.SulkyInput{}, Result: "Nothing to wait for: no agent you started is working."}, "completed", false,
			"Waited for every started workspace", "Nothing to wait for"},
		{"wait failed by entry", attention.SulkyCall{Tool: "wait", Input: &attention.SulkyInput{}, Result: "daemon not reachable"}, "in_progress", true,
			"wait for every started workspace", "daemon not reachable"},
		{"read", attention.SulkyCall{Tool: "read_answer", Input: &attention.SulkyInput{Workspace: "docs"}, Result: "shop/docs (waits for input):\nThe docs are done.\nMore."}, "completed", false,
			"Read the answer of docs", "The docs are done."},
		{"harnesses", attention.SulkyCall{Tool: "harnesses", Result: "claude: …"}, "completed", false, "Listed the harnesses", ""},
		{"commit", attention.SulkyCall{Tool: "commit", Input: &attention.SulkyInput{Message: "Round per line\n\nbody"}, Result: "shop: committed abc123 (2 files)"}, "completed", false,
			"Committed “Round per line”", "shop: committed abc123 (2 files)"},
		{"pr proposed", attention.SulkyCall{Tool: "pull_request", Input: &attention.SulkyInput{Title: "Tax"}, Result: "Proposed the pull request \"Tax\" for shop/tax."}, "completed", false,
			"Proposed a pull request “Tax”", ""},
		{"terminals", attention.SulkyCall{Tool: "read_terminal", Input: &attention.SulkyInput{}, Result: "Terminals of shop/tax:\n- run · running"}, "completed", false,
			"Listed the terminals", ""},
		{"terminal", attention.SulkyCall{Tool: "read_terminal", Input: &attention.SulkyInput{Name: "run"}, Result: "run · running · last 2 lines\nlistening"}, "completed", false,
			"Read terminal run", "run · running · last 2 lines"},
		{"terminal reading", attention.SulkyCall{Tool: "read_terminal", Input: &attention.SulkyInput{Name: "run"}}, "in_progress", false,
			"Reading terminal run", ""},
		{"several in one call", attention.SulkyCall{Tool: "send_prompt", Input: &attention.SulkyInput{Workspace: "docs", Text: "go"}, Result: "Sent to shop/docs.",
			More: []attention.SulkyCall{{Tool: "wait", Input: &attention.SulkyInput{Workspaces: []string{"docs"}}}, {Tool: "read_answer"}}}, "completed", false,
			"Prompted docs → Waited for docs → Read the answer of a workspace", "go"},
	}
	for _, c := range cases {
		text, under := sulkyWords(&c.call, c.status, c.failed, nil)
		if text != c.text || under != c.under {
			t.Errorf("%s: got %q / %q, want %q / %q", c.name, text, under, c.text, c.under)
		}
	}
}

// On the trail: the words instead of the harness's title, the answer
// under the call, a failure in words; live updates bring the answer.
func TestSulkyTrail(t *testing.T) {
	wait := &attention.SulkyCall{Tool: "wait", Input: &attention.SulkyInput{Workspaces: []string{"a", "b"}}}
	entries := []attention.Entry{
		{Seq: 1, Kind: attention.KindPrompt, Text: "Split the work"},
		{Seq: 2, Kind: attention.KindToolCall, ToolCallID: "c1", Text: "sulky: start_workspace", ToolStatus: "completed",
			Sulky: &attention.SulkyCall{Tool: "start_workspace", Input: &attention.SulkyInput{Name: "a", Prompt: "Do a"}, Result: "Started workspace go/a. Its agent…"}},
		{Seq: 3, Kind: attention.KindToolCall, ToolCallID: "c2", Text: "sulky: send_prompt", ToolStatus: "failed",
			Sulky: &attention.SulkyCall{Tool: "send_prompt", Input: &attention.SulkyInput{Workspace: "b", Text: "Do b"}, Result: "no workspace b"}},
		{Seq: 4, Kind: attention.EntryToolFailed, ToolCallID: "c2", Text: "failed sulky: send_prompt"},
		{Seq: 5, Kind: attention.KindToolCall, ToolCallID: "c3", Text: "execute", ToolStatus: "in_progress", Sulky: wait},
	}
	v := ansi.Strip(renderTranscript(entries, 100, 40))
	for _, want := range []string{"┌ Started workspace go/a", "│   Do a", "├ failed prompt b", "│   no workspace b", "└ Waiting for 2 workspaces"} {
		if !strings.Contains(v, want) {
			t.Fatalf("trail misses %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "sulky: ") || strings.Contains(v, "execute") {
		t.Fatalf("the harness's titles stay out:\n%s", v)
	}

	m := &Model{transcripts: map[string]*transcript{"s1": {entries: entries[:4], lastSeq: 4, loaded: true}}}
	ev := func(d supervisor.SessionEventData) { m.applySessionEvent(api.Event{SessionID: "s1", Data: d}) }
	ev(supervisor.SessionEventData{Seq: 5, Kind: attention.KindToolCall, ToolCallID: "c3", Summary: "execute", ToolStatus: "pending"})
	if got := m.transcripts["s1"].entries[4]; got.Sulky != nil {
		t.Fatalf("an execute that has not said what it runs is no sulky call: %+v", got)
	}
	done := *wait
	done.Result = "Changed:\ngo/a: waits for input"
	ev(supervisor.SessionEventData{Seq: 6, Kind: attention.KindToolUpdate, ToolCallID: "c3", ToolStatus: "completed", Sulky: &done})
	v = ansi.Strip(renderTranscript(m.transcripts["s1"].entries, 100, 40))
	if !strings.Contains(v, "└ Waited for 2 workspaces") || !strings.Contains(v, "    go/a: waits for input") {
		t.Fatalf("a live update words the wait's end:\n%s", v)
	}
}

// The start call names the model as its harness lists it, not as the
// planner passed it; an unlisted one loses its provider prefix.
func TestSulkyModelLabel(t *testing.T) {
	m := newTestModel(nil)
	m.harnesses = stagedHarnesses()
	start := func(harness, model string) string {
		c := attention.SulkyCall{Tool: "start_workspace", Input: &attention.SulkyInput{Name: "a", Harness: harness, Model: model}}
		text, _ := sulkyWords(&c, "completed", false, m.modelLabel)
		return text
	}
	for _, c := range []struct{ harness, model, want string }{
		{"opencode", "sonnet-5.5", "Started workspace a · OpenCode · Sonnet 5.5"},
		{"opencode", "anthropic/other-1", "Started workspace a · OpenCode · other-1"},
		{"opencode", "", "Started workspace a · OpenCode"},
	} {
		if got := start(c.harness, c.model); got != c.want {
			t.Errorf("%s %q: got %q, want %q", c.harness, c.model, got, c.want)
		}
	}
	entries := []attention.Entry{{Seq: 1, Kind: attention.KindToolCall, ToolCallID: "c1", ToolStatus: "completed",
		Sulky: &attention.SulkyCall{Tool: "start_workspace", Input: &attention.SulkyInput{Name: "a", Harness: "opencode", Model: "sonnet-5.5"}}}}
	nodes := addNode(nil, entries[0], nil, trailCtx{model: m.modelLabel})
	if len(nodes) != 1 || !strings.HasSuffix(nodes[0].text, "OpenCode · Sonnet 5.5") {
		t.Fatalf("the trail shows the listed name: %+v", nodes)
	}
	if strings.Contains(nodes[0].text, "sonnet-5.5") {
		t.Fatalf("the trail names the model by its id: %+v", nodes)
	}
}

// A live tool call and its updates carry the facts of the command they run
// (cumulative: where set they replace); the entry takes them as a loaded
// transcript has them.
func TestApplyCommandFacts(t *testing.T) {
	m := &Model{transcripts: map[string]*transcript{"s1": {lastSeq: 1, loaded: true}}}
	ev := func(d supervisor.SessionEventData) { m.applySessionEvent(api.Event{SessionID: "s1", Data: d}) }
	ev(supervisor.SessionEventData{Seq: 2, TS: 1000, Kind: attention.KindToolCall, ToolCallID: "c1", Summary: "execute", ToolKind: "execute",
		ToolStatus: "pending", Command: "make test", Cwd: "sub", StartedTS: 1000})
	got := m.transcripts["s1"].entries[0]
	if got.Command != "make test" || got.Cwd != "sub" || got.StartedTS != 1000 || got.ExitCode != nil || got.EndedTS != 0 {
		t.Fatalf("a call's own event: %+v", got)
	}
	two := 2
	ev(supervisor.SessionEventData{Seq: 3, TS: 3000, Kind: attention.KindToolUpdate, ToolCallID: "c1", ToolStatus: "failed", Summary: "completed",
		Command: "make test", Cwd: "sub", ExitCode: &two, StartedTS: 1200, EndedTS: 3000})
	entries := m.transcripts["s1"].entries
	got = entries[0]
	if got.Command != "make test" || got.Cwd != "sub" || got.ExitCode == nil || *got.ExitCode != 2 || got.StartedTS != 1200 || got.EndedTS != 3000 || got.ToolStatus != "failed" {
		t.Fatalf("its update: %+v", got)
	}
	// an update without facts (another call's, a title) leaves them alone
	ev(supervisor.SessionEventData{Seq: 4, Kind: attention.KindToolUpdate, ToolCallID: "c1", ToolTitle: "make test"})
	if got = m.transcripts["s1"].entries[0]; got.Command != "make test" || got.EndedTS != 3000 {
		t.Fatalf("an update without facts: %+v", got)
	}
}
