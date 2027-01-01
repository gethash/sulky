package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/store"
)

// planModel is a model on the staged plan day, the plan's workspace
// selected (in Needs you where a request waits, else in Projects).
func planModel(t *testing.T, data func() []projSpec, cols, rows int) (*Model, *recConn) {
	t.Helper()
	m, c := conceptModel(t, data())
	m.Update(tea.WindowSizeMsg{Width: cols, Height: rows})
	pick(m, "inbox", "shop/cart-tax")
	if it, ok := m.selectedAny(); !ok || it.section != "inbox" || it.ref != "shop/cart-tax" {
		pick(m, "board", "shop/cart-tax")
	}
	drive(t, m, m.afterSelection(), 0)
	return m, c
}

func planScreenText(m *Model) string { return ansi.Strip(m.render()) }

// i on an Approve Plan row opens the pager with the plan and the
// request's options; the row names the plan and the keys.
func TestPlanPagerShowsPlanAndOptions(t *testing.T) {
	m, _ := planModel(t, planWindowDay, 160, 34)
	for _, want := range []string{"Approve Plan · Round tax once per order · 35 lines", "i read plan · a exit plan, keep asking · x keep planning · p prompt"} {
		if !strings.Contains(planScreenText(m), want) {
			t.Fatalf("the row misses %q:\n%s", want, planScreenText(m))
		}
	}
	if strings.Contains(planScreenText(m), "A always") {
		t.Fatalf("a plan has no always:\n%s", planScreenText(m))
	}
	key(t, m, "i")
	if m.view != viewPlan {
		t.Fatalf("i opened view %v", m.view)
	}
	v := planScreenText(m)
	for _, want := range []string{"plan · Tax on discounted items · shop", "Claude Code · Opus 5.5 · written 14:01 · approval 1m", "Round tax once per order",
		"1 Exit Plan, Keep Asking", "2 Exit Plan, Auto", "3 Exit Plan, Bypass", "4 Keep Planning", "approvals off – asks to confirm",
		"1–4 pick · x send back with a reason · j/k scroll · space/b page · g/G top/end · q/esc close", "lines 1–", "more below"} {
		if !strings.Contains(v, want) {
			t.Errorf("the pager misses %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "sulky_") {
		t.Errorf("the pager has no header:\n%s", v)
	}
	if lines := strings.Split(v, "\n"); len(lines) != 34 {
		t.Errorf("the pager is %d lines, the screen 34", len(lines))
	}
}

// q and esc close the pager and decide nothing; enter does nothing there.
func TestPlanPagerClosesWithoutDeciding(t *testing.T) {
	m, c := planModel(t, planWindowDay, 120, 34)
	for _, k := range []string{"q", "esc"} {
		key(t, m, "i", "enter")
		if m.view != viewPlan {
			t.Fatalf("enter closed the pager (view %v)", m.view)
		}
		key(t, m, k)
		if m.view != viewOverview || m.plan != nil {
			t.Fatalf("%s left view %v", k, m.view)
		}
	}
	if got := c.find(api.MApprovalDecide); len(got) != 0 {
		t.Fatalf("closing decided: %v", got)
	}
}

// 1–4 answer the request by the option's kind and id: two options turn
// approvals off, so the id tells them apart.
func TestPlanPagerPicksOptions(t *testing.T) {
	m, c := planModel(t, planWindowDay, 120, 34)
	key(t, m, "i", "1")
	got := c.find(api.MApprovalDecide)
	if len(got) != 1 || !strings.Contains(got[0], `"id":"r3:21"`) || !strings.Contains(got[0], `"decision":"allow_once"`) || !strings.Contains(got[0], `"option_id":"exit-plan-default"`) || strings.Contains(got[0], "confirm") {
		t.Fatalf("1: %v", got)
	}
	if m.view != viewOverview || !strings.Contains(m.flash, "Exit Plan, Keep Asking") {
		t.Fatalf("after 1: view %v, flash %q", m.view, m.flash)
	}

	m, c = planModel(t, planWindowDay, 120, 34)
	key(t, m, "i", "4")
	if got := c.find(api.MApprovalDecide); len(got) != 1 || !strings.Contains(got[0], `"decision":"reject_once"`) || !strings.Contains(got[0], `"option_id":"reject"`) {
		t.Fatalf("4: %v", got)
	}
	if got := c.find(api.MSessionPrompt); len(got) != 0 {
		t.Fatalf("4 sent a prompt: %v", got)
	}
}

// The options that turn approvals off ask first where the daemon wants
// it; any other key cancels and the pager stays.
func TestPlanPagerConfirmsApprovalsOff(t *testing.T) {
	m, c := planModel(t, planWindowDay, 120, 34)
	key(t, m, "i", "2")
	if m.mode != inputConfirm || m.view != viewPlan {
		t.Fatalf("2 must ask first (mode %v, view %v)", m.mode, m.view)
	}
	v := planScreenText(m)
	if !strings.Contains(v, "approvals off for this workspace – asks to confirm – go ahead?") || !strings.Contains(v, "2 Exit Plan, Auto · y go ahead   esc cancel · enter does not confirm") || strings.Contains(v, "[y/N]") {
		t.Fatalf("no question:\n%s", v)
	}
	if !m.confirmYesOnly {
		t.Fatal("an option that turns approvals off must be y only")
	}
	key(t, m, "enter")
	if m.mode != inputNone || m.view != viewPlan || len(c.find(api.MApprovalDecide)) != 1 {
		t.Fatalf("enter must cancel: mode %v, view %v, calls %v", m.mode, m.view, c.find(api.MApprovalDecide))
	}
	key(t, m, "2")
	key(t, m, "n")
	if m.mode != inputNone || m.view != viewPlan {
		t.Fatalf("n: mode %v, view %v", m.mode, m.view)
	}
	key(t, m, "3")
	key(t, m, "y")
	got := c.find(api.MApprovalDecide)
	last := got[len(got)-1]
	if !strings.Contains(last, `"option_id":"exit-plan-bypass"`) || !strings.Contains(last, `"decision":"allow_always"`) || !strings.Contains(last, `"confirm":true`) {
		t.Fatalf("3, y: %v", got)
	}
	if m.view != viewOverview {
		t.Fatalf("view %v after the answer", m.view)
	}
}

// x sends back: Keep Planning, then the reason as a prompt after the turn.
func TestPlanPagerSendsBackWithReason(t *testing.T) {
	m, c := planModel(t, planWindowDay, 120, 34)
	key(t, m, "i", "x")
	if m.mode != inputPlanReason || !strings.Contains(planScreenText(m), "send back – reason for the agent: ") {
		t.Fatalf("x opened no reason line (mode %v):\n%s", m.mode, planScreenText(m))
	}
	typeText(m, "Keep the invoice export as it is.")
	key(t, m, "enter")
	dec, pr := c.find(api.MApprovalDecide), c.find(api.MSessionPrompt)
	if len(dec) != 1 || !strings.Contains(dec[0], `"decision":"reject_once"`) || !strings.Contains(dec[0], `"option_id":"reject"`) {
		t.Fatalf("decide: %v", dec)
	}
	if len(pr) != 1 || !strings.Contains(pr[0], `"text":"Keep the invoice export as it is."`) || !strings.Contains(pr[0], `"after_turn":true`) || !strings.Contains(pr[0], `"session":"r3"`) {
		t.Fatalf("prompt: %v", pr)
	}
	if m.view != viewOverview || !strings.Contains(m.flash, "your reason") {
		t.Fatalf("view %v, flash %q", m.view, m.flash)
	}

	// esc leaves the reason line; an empty reason sends Keep Planning alone
	m, c = planModel(t, planWindowDay, 120, 34)
	key(t, m, "i", "x", "esc")
	if m.view != viewPlan || m.mode != inputNone || len(c.find(api.MApprovalDecide)) != 0 {
		t.Fatalf("esc: view %v, mode %v, calls %v", m.view, m.mode, c.calls)
	}
	key(t, m, "x", "enter")
	if len(c.find(api.MApprovalDecide)) != 1 || len(c.find(api.MSessionPrompt)) != 0 {
		t.Fatalf("an empty reason: %v", c.calls)
	}
}

// The scroll keys keep the position inside the plan.
func TestPlanPagerScrolls(t *testing.T) {
	m, _ := planModel(t, planWindowDay, 120, 24)
	key(t, m, "i", "k")
	if m.plan.scroll != 0 {
		t.Fatalf("k above the top: %d", m.plan.scroll)
	}
	key(t, m, "j", "j")
	if m.plan.scroll != 2 || !strings.Contains(planScreenText(m), "lines 3–") {
		t.Fatalf("j j: %d\n%s", m.plan.scroll, planScreenText(m))
	}
	key(t, m, "G")
	end := m.plan.scroll
	key(t, m, "space", "j")
	if m.plan.scroll != end || !strings.Contains(planScreenText(m), "100%") || strings.Contains(planScreenText(m), "more below") {
		t.Fatalf("past the end: %d, want %d\n%s", m.plan.scroll, end, planScreenText(m))
	}
	key(t, m, "b")
	if m.plan.scroll >= end || m.plan.scroll <= 0 {
		t.Fatalf("b: %d (end %d)", m.plan.scroll, end)
	}
	key(t, m, "g")
	if m.plan.scroll != 0 {
		t.Fatalf("g: %d", m.plan.scroll)
	}
}

// After the decision i reads the plan, no options, and 1–4 and x only say
// that nothing waits.
func TestPlanPagerReadOnlyAfterDecision(t *testing.T) {
	m, c := planModel(t, planDecidedDay, 120, 34)
	if v := planScreenText(m); !strings.Contains(v, "plan · Round tax once per order · 35 lines · approved 14:02") {
		t.Fatalf("no plan line:\n%s", v)
	}
	key(t, m, "i")
	v := planScreenText(m)
	if m.view != viewPlan || !strings.Contains(v, "✓ approved · Exit Plan, Keep Asking · 14:02") || strings.Contains(v, "1 Exit Plan") || !strings.Contains(v, "Claude Code · Opus 5.5 · written 14:01 · running 14s") {
		t.Fatalf("read-only pager (view %v):\n%s", m.view, v)
	}
	key(t, m, "1", "x")
	if m.mode != inputNone || m.view != viewPlan || !strings.Contains(m.flash, "no decision waits") || len(c.find(api.MApprovalDecide)) != 0 {
		t.Fatalf("1, x: mode %v, flash %q, calls %v", m.mode, m.flash, c.calls)
	}
	key(t, m, "q")
	if m.view != viewOverview {
		t.Fatalf("q: view %v", m.view)
	}

	m, _ = planModel(t, planSentBackDay, 120, 20)
	key(t, m, "i")
	if v := planScreenText(m); !strings.Contains(v, "sent back · Keep Planning · ") {
		t.Fatalf("sent back:\n%s", v)
	}
}

// Antigravity asks nothing: the foot says it waits for the reply, p closes
// the pager and opens the prompt.
func TestPlanPagerAntigravity(t *testing.T) {
	m, c := planModel(t, planAntigravityDay, 120, 34)
	key(t, m, "i")
	v := planScreenText(m)
	if !strings.Contains(v, "Antigravity waits for your reply – there is no approval to answer.") || !strings.Contains(v, "p reply (writes to the agent) · j/k scroll") || !strings.Contains(v, "waiting 2m") {
		t.Fatalf("pager:\n%s", v)
	}
	key(t, m, "1")
	if len(c.find(api.MApprovalDecide)) != 0 {
		t.Fatalf("1 decided: %v", c.calls)
	}
	key(t, m, "p")
	if m.view != viewOverview || m.mode != inputPrompt {
		t.Fatalf("p: view %v, mode %v", m.view, m.mode)
	}
}

// Where the workspace has no plan, i says so.
func TestPlanNone(t *testing.T) {
	m, _ := planModel(t, planWindowDay, 120, 34)
	pick(m, "board", "shop/facet-panel")
	key(t, m, "i")
	if m.view != viewOverview || !strings.Contains(m.flash, "no plan to read") {
		t.Fatalf("view %v, flash %q", m.view, m.flash)
	}
	openBoard(m, "shop", "shop/main")
	key(t, m, "i")
	if !strings.Contains(m.flash, "no agent here") {
		t.Fatalf("flash %q", m.flash)
	}
}

// A newer plan does not replace the text being read; the options stop
// answering until the person looks again, and an answer given elsewhere
// turns the pager read-only.
func TestPlanPagerStaleAndAnsweredElsewhere(t *testing.T) {
	m, c := planModel(t, planWindowDay, 120, 34)
	key(t, m, "i")
	it, _ := m.itemByRef("shop/cart-tax")
	it.session.LastPlan = &store.LastPlan{Markdown: "# Another plan\n\nOther steps.", At: it.session.LastPlan.At + 1000}
	v := planScreenText(m)
	if !strings.Contains(v, "Round tax once per order") || !strings.Contains(v, "a newer plan replaced this one – q closes, i shows it") || strings.Contains(v, "1 Exit Plan") {
		t.Fatalf("stale pager:\n%s", v)
	}
	key(t, m, "1")
	if len(c.find(api.MApprovalDecide)) != 0 {
		t.Fatalf("a stale pager decided: %v", c.calls)
	}
	key(t, m, "q", "i")
	if v := planScreenText(m); !strings.Contains(v, "Another plan") {
		t.Fatalf("the newer plan is not shown:\n%s", v)
	}

	m, _ = planModel(t, planWindowDay, 120, 34)
	key(t, m, "i")
	it, _ = m.itemByRef("shop/cart-tax")
	for i := range m.status.Rows {
		if m.status.Rows[i].Workspace.Ref() == "shop/cart-tax" {
			m.status.Rows[i].Approvals = nil
		}
	}
	it.session.LastPlan = &store.LastPlan{Markdown: stagedPlan, At: it.session.LastPlan.At,
		Decided: &store.PlanDecision{Kind: acp.PermAllowAlways, Name: "Yes, and use auto mode", At: it.session.LastPlan.At + 1000}}
	m.rebuild()
	if v := planScreenText(m); !strings.Contains(v, "✓ approved · Exit Plan, Auto · ") || strings.Contains(v, "1 Exit Plan") {
		t.Fatalf("answered elsewhere:\n%s", v)
	}
}

// The first line of the pane's help is the plan's keys when it is opened
// from the pager, and help closes back to it.
func TestPlanHelpFromPager(t *testing.T) {
	m, _ := planModel(t, planWindowDay, 120, 34)
	key(t, m, "i", "?")
	if lines, _ := m.helpPage(); m.view != viewHelp || !strings.Contains(lines[1], "Plan (i)") {
		t.Fatalf("help from the pager must start with its keys: %q", lines[:2])
	}
	key(t, m, "x")
	if m.view != viewPlan {
		t.Fatalf("help went back to view %v", m.view)
	}
}

// Options come in the order of their kinds and keep what the harness calls
// them where sulky has no word of its own.
func TestPlanOptions(t *testing.T) {
	a := store.Approval{Options: `[{"optionId":"revise_plan","name":"Revise","kind":"reject_once"},{"optionId":"implement_plan","name":"Yes","kind":"allow_once"}]`}
	got := planOptions(a)
	if len(got) != 2 || got[0].label != "Implement Plan" || got[0].n != 1 || got[1].label != "Keep Planning" || !got[1].keep || got[0].off {
		t.Fatalf("codex: %+v", got)
	}
	a.Options = `[{"optionId":"x","name":"Something new","kind":"allow_always"}]`
	if got := planOptions(a); len(got) != 1 || got[0].label != "Something new" || !got[0].off {
		t.Fatalf("unknown: %+v", got)
	}
}
