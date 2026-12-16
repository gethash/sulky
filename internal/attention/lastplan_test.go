package attention

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/acp"
)

func planPrompt(id string) step {
	return step{"out", `{"jsonrpc":"2.0","id":"` + id + `","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[]}}`}
}

func planEnd(id string) step {
	return step{"in", `{"jsonrpc":"2.0","id":"` + id + `","result":{"stopReason":"end_turn"}}`}
}

// TestFoldLastPlanClaude: Claude edits its plan file, asks to leave plan
// mode with the plan, and sends it again as an update once approved. The
// last plan takes the path of the edit, the turn and the time of the
// request, keeps the answer, and stays through everything that clears
// PlanMarkdown; only a different plan replaces it.
func TestFoldLastPlanClaude(t *testing.T) {
	edit := upd(`{"sessionUpdate":"tool_call","toolCallId":"e1","kind":"edit","title":"Preparing file","status":"pending","locations":[{"path":"/home/u/.claude/plans/rename-x.md"}]}`)
	ask := func(id int, text string) step {
		return step{"in", `{"jsonrpc":"2.0","id":` + string(rune('0'+id)) + `,"method":"session/request_permission","params":{"sessionId":"acp-1","toolCall":{"toolCallId":"p1","kind":"switch_mode","title":"Approve Plan","rawInput":{"plan":"` + text + `"}},"options":[{"optionId":"y","name":"Yes, keep going","kind":"allow_once"},{"optionId":"n","name":"No, keep planning","kind":"reject_once"}]}}`}
	}
	answer := func(id int, opt string) step {
		return step{"out", `{"jsonrpc":"2.0","id":` + string(rune('0'+id)) + `,"result":{"outcome":{"outcome":"selected","optionId":"` + opt + `"}}}`}
	}
	md := func(text string) step {
		return upd(`{"sessionUpdate":"plan_update","plan":{"type":"markdown","planId":"plan-mode","content":"` + text + `"}}`)
	}
	items := upd(`{"sessionUpdate":"plan_update","plan":{"type":"items","planId":"plan","entries":[{"content":"a","status":"pending"}]}}`)

	base := append(append([]step{}, handshake...), planPrompt("b-3"), edit, ask(7, "# One"))
	s, rs := run(t, base)
	lp := s.LastPlan
	if lp == nil || lp.Markdown != "# One" || lp.Path != "/home/u/.claude/plans/rename-x.md" || lp.Turn != 6 || lp.At != 100+int64(len(base))-1 || lp.Decided != nil {
		t.Fatalf("asked: %+v", lp)
	}
	if !rs[len(rs)-1].PlanChanged {
		t.Fatal("the request did not report a plan change")
	}

	// approved: the update repeats the text, nothing but the answer changes
	s, rs = run(t, append(append([]step{}, base...), answer(7, "y"), md("# One")))
	if d := s.LastPlan.Decided; d == nil || d.Kind != "allow_once" || d.Name != "Yes, keep going" || d.At != 100+int64(len(base)) {
		t.Fatalf("decided: %+v", d)
	}
	if rs[len(rs)-1].PlanChanged {
		t.Fatal("the repeated plan reported a change")
	}
	if s.LastPlan.At != 100+int64(len(base))-1 {
		t.Fatalf("the repeat moved the time: %d", s.LastPlan.At)
	}

	// it outlives the checklist of a later turn, the turn's end and plan_removed
	s, _ = run(t, append(append([]step{}, base...), answer(7, "y"), md("# One"), planEnd("b-3"), planPrompt("b-4"), items,
		upd(`{"sessionUpdate":"plan_removed","planId":"plan-mode"}`), planEnd("b-4")))
	if s.PlanMarkdown != "" || s.LastPlan == nil || s.LastPlan.Markdown != "# One" || s.LastPlan.Decided == nil {
		t.Fatalf("after the checklist: md %q last %+v", s.PlanMarkdown, s.LastPlan)
	}

	// a rejection is kept, a revised plan in a later turn replaces it and
	// has no answer yet
	s, _ = run(t, append(append([]step{}, base...), answer(7, "n"), planEnd("b-3"), planPrompt("b-4"), ask(8, "# Two")))
	if s.LastPlan.Markdown != "# Two" || s.LastPlan.Decided != nil || s.LastPlan.Path != "" || s.LastPlan.Turn <= 6 {
		t.Fatalf("revised: %+v", s.LastPlan)
	}
	// the same plan asked again voids the earlier answer
	s, _ = run(t, append(append([]step{}, base...), answer(7, "n"), planEnd("b-3"), planPrompt("b-4"), ask(8, "# One")))
	if s.LastPlan.Markdown != "# One" || s.LastPlan.Decided != nil || s.LastPlan.Turn != 6 {
		t.Fatalf("asked again: %+v", s.LastPlan)
	}
	s, _ = run(t, append(append([]step{}, base...), answer(7, "n"), planEnd("b-3"), planPrompt("b-4"), ask(8, "# One"), answer(8, "y")))
	if d := s.LastPlan.Decided; d == nil || d.Kind != "allow_once" {
		t.Fatalf("second answer: %+v", d)
	}

	// a subagent's plan and plan file are not the agent's
	s, _ = run(t, append(append([]step{}, handshake...), planPrompt("b-3"),
		upd(`{"sessionUpdate":"plan_update","plan":{"type":"markdown","planId":"x","content":"# sub"},"_meta":{"claudeCode":{"parentToolUseId":"t1"}}}`),
		upd(`{"sessionUpdate":"tool_call","toolCallId":"e2","kind":"edit","status":"pending","locations":[{"path":"/home/u/.claude/plans/sub.md"}],"_meta":{"claudeCode":{"parentToolUseId":"t1"}}}`)))
	if s.LastPlan != nil || s.planFile != "" {
		t.Fatalf("a subagent's plan: %+v %q", s.LastPlan, s.planFile)
	}
}

// TestFoldLastPlanAntigravity: Antigravity writes implementation_plan.md
// under its brain directory as a tool call and asks nothing; the completed
// write is the plan, the next write of the same file a newer one. The
// plan line (PlanMarkdown) shows it too.
func TestFoldLastPlanAntigravity(t *testing.T) {
	const file = "/Users/u/.gemini/antigravity-cli/brain/e293cee4/implementation_plan.md"
	write := func(id, status, content string) []step {
		in := `{"Path":"` + file + `","Content":"` + content + `","Overwrite":true,"ArtifactMetadata":{"UserFacing":true,"RequestFeedback":true}}`
		return []step{
			upd(`{"sessionUpdate":"tool_call","toolCallId":"` + id + `","name":"write_file","kind":"edit","status":"in_progress","title":"File ../x","locations":[{"path":"` + file + `"}],"rawInput":` + in + `}`),
			upd(`{"sessionUpdate":"tool_call_update","toolCallId":"` + id + `","name":"write_file","kind":"edit","status":"` + status + `","locations":[{"path":"` + file + `"}],"rawInput":` + in + `,"content":[{"type":"diff","path":"` + file + `","newText":"` + content + `"}]}`),
		}
	}
	steps := append(append([]step{}, handshake...), planPrompt("b-3"))
	steps = append(steps, write("w1", "completed", "# Plan\\n\\n1. one")...)
	s, rs := run(t, steps)
	lp := s.LastPlan
	if lp == nil || lp.Markdown != "# Plan\n\n1. one" || lp.Path != file || lp.Decided != nil || lp.Turn != 6 {
		t.Fatalf("written: %+v", lp)
	}
	if s.PlanMarkdown != lp.Markdown || !rs[len(rs)-1].PlanChanged {
		t.Fatalf("plan line: %q (changed %v)", s.PlanMarkdown, rs[len(rs)-1].PlanChanged)
	}

	// a plan whose write did not complete is none
	s, _ = run(t, append(append([]step{}, handshake...), append([]step{planPrompt("b-3")}, write("w1", "failed", "# Plan")...)...))
	if s.LastPlan != nil || s.PlanMarkdown != "" {
		t.Fatalf("failed write: %+v", s.LastPlan)
	}

	// the revision overwrites the file in a later turn; the checklist that
	// carries it out clears the plan line, not the last plan
	steps = append(steps, planEnd("b-3"), planPrompt("b-4"))
	steps = append(steps, write("w2", "completed", "# Plan v2")...)
	steps = append(steps, upd(`{"sessionUpdate":"plan","entries":[{"content":"a","status":"pending"}]}`), planEnd("b-4"))
	s, _ = run(t, steps)
	if s.LastPlan.Markdown != "# Plan v2" || s.LastPlan.Turn <= 6 || s.PlanMarkdown != "# Plan v2" {
		t.Fatalf("revised: %+v md %q", s.LastPlan, s.PlanMarkdown)
	}
	steps = append(steps, planPrompt("b-5"), upd(`{"sessionUpdate":"plan","entries":[{"content":"b","status":"pending"}]}`))
	s, _ = run(t, steps)
	if s.PlanMarkdown != "" || s.LastPlan == nil || s.LastPlan.Markdown != "# Plan v2" {
		t.Fatalf("later checklist: md %q last %+v", s.PlanMarkdown, s.LastPlan)
	}

	// a partial edit leaves no whole text; other files and other harnesses'
	// writes are no plan
	other := []step{
		upd(`{"sessionUpdate":"tool_call_update","toolCallId":"w3","kind":"edit","status":"completed","locations":[{"path":"` + file + `"}],"rawInput":{"Path":"` + file + `","Target":"one","Replacement":"two"},"content":[{"type":"diff","path":"` + file + `","oldText":"one","newText":"two"}]}`),
		upd(`{"sessionUpdate":"tool_call_update","toolCallId":"w4","kind":"edit","status":"completed","locations":[{"path":"/Users/u/.gemini/antigravity-cli/brain/e293cee4/task.md"}],"rawInput":{"Content":"# Tasks"}}`),
		upd(`{"sessionUpdate":"tool_call_update","toolCallId":"w5","kind":"edit","status":"completed","locations":[{"path":"/work/implementation_plan.md"}],"rawInput":{"Content":"# Mine"}}`),
	}
	s, _ = run(t, append(append([]step{}, handshake...), append([]step{planPrompt("b-3")}, other...)...))
	if s.LastPlan != nil {
		t.Fatalf("not a plan: %+v", s.LastPlan)
	}
}

// TestFoldLastPlanCaps: an oversized plan is cut like PlanMarkdown, and a
// blank one is no plan.
func TestFoldLastPlanCaps(t *testing.T) {
	big := strings.Repeat("x", MaxPlanMarkdown+10)
	s, _ := run(t, append(append([]step{}, handshake...), planPrompt("b-3"),
		upd(`{"sessionUpdate":"plan_update","plan":{"type":"markdown","planId":"p","content":"`+big+`"}}`)))
	if s.LastPlan == nil || len(s.LastPlan.Markdown) > MaxPlanMarkdown+len("…") {
		t.Fatalf("not capped: %d", len(s.LastPlan.Markdown))
	}
	s, _ = run(t, append(append([]step{}, handshake...), planPrompt("b-3"),
		upd(`{"sessionUpdate":"plan_update","plan":{"type":"markdown","planId":"p","content":"  \n"}}`)))
	if s.LastPlan != nil {
		t.Fatalf("blank plan kept: %+v", s.LastPlan)
	}
}

// TestPlanSummary: a plan request's detail is the plan's first heading
// (else its first line) and its length; a switch_mode call without a plan
// keeps the general rules.
func TestPlanSummary(t *testing.T) {
	long := strings.Repeat("x", 70)
	for _, c := range []struct{ md, want string }{
		{"# Round tax once per order\n\n## Context\n\nVAT.", "Round tax once per order · 5 lines"},
		{"\n\n  ## Steps  \n1. a\n\n", "Steps · 2 lines"},
		{"Just do it", "Just do it · 1 line"},
		{"#\n\nFirst words\nmore", "First words · 4 lines"},
		{"# " + long, strings.Repeat("x", 59) + "… · 1 line"},
	} {
		if got := planSummary(c.md); got != c.want {
			t.Errorf("planSummary(%q) = %q, want %q", c.md, got, c.want)
		}
	}
	call := func(kind, raw string) acp.ToolCallInfo {
		return acp.ToolCallInfo{Kind: kind, RawInput: json.RawMessage(raw)}
	}
	for _, c := range []struct {
		tc   acp.ToolCallInfo
		want string
	}{
		{call("switch_mode", `{"plan":"# Write hi\n\n1. write"}`), "Write hi · 3 lines"},
		{call("switch_mode", `{"plan":"  \n"}`), `{"plan":" \n"}`}, // oneLine folds the spaces
		{call("switch_mode", `{"mode":"default"}`), `{"mode":"default"}`},
		{call("execute", `{"command":"npm test","plan":"# not a plan request"}`), "npm test"},
		{call("other", `{"plan":"# Write hi"}`), `{"plan":"# Write hi"}`},
	} {
		if got := approvalDetail(c.tc); got != c.want {
			t.Errorf("approvalDetail(%s %s) = %q, want %q", c.tc.Kind, c.tc.RawInput, got, c.want)
		}
	}
}
