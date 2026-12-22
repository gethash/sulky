package tui

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

// i reads an agent's plan full screen (board 919): “Tax on discounted
// items” asks to leave plan mode with a plan in Markdown.

// stagedPlan is the plan the screens read: 38 lines, a heading, a list
// with inline code and a fenced snippet.
const stagedPlan = "# Round tax once per order\n" +
	"\n" +
	"## Context\n" +
	"VAT is rounded on the invoice total, not per line. `lineTax()` rounds each item today, so an order of three items can differ from its invoice by a cent (docs/accounting.md).\n" +
	"\n" +
	"## Changes\n" +
	"1. Move the rounding from `lineTax()` into `orderTotal()` in `src/cart/tax.ts`: line items stay exact, the order rounds once.\n" +
	"2. Update `src/cart/tax.test.ts` for per-order rounding and add the three-item case from the invoice bug.\n" +
	"3. Check the other callers of `lineTax()` (`CartTotals.tsx`, `src/invoice/export.ts`) for rounding of their own.\n" +
	"4. Run `npm test -- cart` and the invoice export snapshot.\n" +
	"\n" +
	"## The new total\n" +
	"```ts\n" +
	"export function orderTotal(order: Order): number {\n" +
	"  const net = sum(order.items.map(lineNet));\n" +
	"  const tax = round(sum(order.items.map(lineTax)));\n" +
	"  return net + tax;\n" +
	"}\n" +
	"```\n" +
	"\n" +
	"## Risks\n" +
	"- **Invoices already sent** keep their old totals; only new orders change.\n" +
	"- The export snapshot has three orders that differ by a cent; they are updated with the tests.\n" +
	"- `CartTotals.tsx` shows tax per line today: it keeps doing so, from the exact values.\n" +
	"\n" +
	"## Out of scope\n" +
	"> Shipping is not taxed here, so there is nothing to round.\n" +
	"\n" +
	"---\n" +
	"\n" +
	"## Order of work\n" +
	"1. Tests first: the three-item case fails today.\n" +
	"2. The change in `orderTotal()`.\n" +
	"3. The other callers.\n" +
	"4. The snapshot.\n"

// claudePlanOptions are the four options Claude's Approve Plan offers.
func claudePlanOptions() string {
	b, _ := json.Marshal([]acp.PermissionOption{
		{OptionID: "exit-plan-default", Name: "Yes, manually approve edits", Kind: acp.PermAllowOnce},
		{OptionID: "exit-plan-auto", Name: "Yes, and use auto mode", Kind: acp.PermAllowAlways},
		{OptionID: "exit-plan-bypass", Name: "Yes, and bypass permissions", Kind: acp.PermAllowAlways},
		{OptionID: "reject", Name: "No, keep planning", Kind: acp.PermRejectOnce},
	})
	return string(b)
}

// planWindowDay is conceptDay with “Tax on discounted items” asking to
// leave plan mode (fn changes that workspace further).
func planWindowDay() []projSpec { return planDayWith(nil) }

func planDayWith(fn func(w *wsSpec)) []projSpec {
	ps := conceptDay()
	for i := range ps[0].ws {
		w := &ps[0].ws[i]
		if w.name != "cart-tax" {
			continue
		}
		s := named(sess("r3", "claude", "subscription", attention.NeedsApproval, time.Minute, "⏸ Approve Plan"), "Opus 5.5", 20*time.Minute)
		s.LastPlan = &store.LastPlan{Markdown: stagedPlan, Path: "/Users/me/.claude/plans/round-tax.md", At: before(89 * time.Minute)}
		w.sess = s
		w.approvals = []store.Approval{{ID: "r3:21", SessionID: "r3", Title: "Approve Plan", ToolKind: "switch_mode", RequestedAt: before(time.Minute), Options: claudePlanOptions()}}
		w.transcript = []attention.Entry{
			{Seq: 1, Kind: kP, Text: "Tax should be rounded per order, not per line item. Plan it first.", TS: at(8 * time.Minute)},
			{Seq: 2, Kind: kT, Text: "Read src/cart/tax.ts", ToolCallID: "p1", ToolKind: "read", TS: at(7 * time.Minute)},
			{Seq: 3, Kind: kT, Text: "Read src/cart/total.ts", ToolCallID: "p2", ToolKind: "read", TS: at(6 * time.Minute)},
			{Seq: 4, Kind: kT, Text: "Grep \"lineTax\" in src/", ToolCallID: "p3", ToolKind: "search", TS: at(5 * time.Minute)},
			{Seq: 5, Kind: kM, Text: "I read the cart code. The plan is ready: round once in orderTotal(), update the tests.", TS: at(2 * time.Minute)},
		}
		if fn != nil {
			fn(w)
		}
	}
	return ps
}

// planDecidedDay: the request was answered and the agent works on.
func planDecidedDay() []projSpec {
	return planDayWith(func(w *wsSpec) {
		s := *w.sess
		s.State, s.StateSince, s.LastSummary = attention.Running, before(14*time.Second), "⚙ Edit src/cart/tax.ts"
		s.LastPlan = &store.LastPlan{Markdown: stagedPlan, At: before(89 * time.Minute),
			Decided: &store.PlanDecision{Kind: acp.PermAllowOnce, Name: "Yes, manually approve edits", At: before(88 * time.Minute)}}
		w.sess, w.approvals = &s, nil
	})
}

// planSentBackDay: sent back, the agent plans again.
func planSentBackDay() []projSpec {
	return planDayWith(func(w *wsSpec) {
		s := *w.sess
		s.State, s.StateSince, s.LastSummary = attention.Running, before(5*time.Second), "plan kept"
		s.LastPlan = &store.LastPlan{Markdown: stagedPlan, At: before(89 * time.Minute),
			Decided: &store.PlanDecision{Kind: acp.PermRejectOnce, Name: "No, keep planning", At: before(time.Minute)}}
		w.sess, w.approvals = &s, nil
	})
}

// planAntigravityDay: Antigravity wrote implementation_plan.md and waits
// for the reply; it asks nothing.
func planAntigravityDay() []projSpec {
	return planDayWith(func(w *wsSpec) {
		s := named(sess("r3", "antigravity", "subscription", attention.AwaitingInput, 2*time.Minute, "Review it with /artifact and reply to approve."), "Gemini 3.1 Pro", 20*time.Minute)
		s.LastPlan = &store.LastPlan{Markdown: stagedPlan, Path: "/Users/me/.gemini/antigravity-cli/brain/r3/implementation_plan.md", At: before(89 * time.Minute)}
		w.sess, w.approvals = s, nil
	})
}

func init() {
	open := func(keys ...string) func(t *testing.T, m *Model) {
		return func(t *testing.T, m *Model) {
			pick(m, "inbox", "shop/cart-tax") // a request that waits is in Needs you
			if it, ok := m.selectedAny(); !ok || it.section != "inbox" || it.ref != "shop/cart-tax" {
				pick(m, "board", "shop/cart-tax")
			}
			key(t, m, append([]string{"i"}, keys...)...)
		}
	}
	scenes = append(scenes,
		scene{id: "plan-ask", group: "Plan", title: "An Approve Plan row: the plan's heading and length under the ask, i reads it, a is the first option that keeps approvals on, x keeps planning (board 919)",
			cols: 140, rows: 30, data: planWindowDay, concept: true, setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/cart-tax") }},
		scene{id: "plan-pager", group: "Plan", title: "i: the plan full screen, the request's options at the foot (board 919)", cols: 120, rows: 34,
			data: planWindowDay, concept: true, setup: open()},
		scene{id: "plan-pager-scrolled", group: "Plan", title: "space: a page further; the position line says where", cols: 120, rows: 34,
			data: planWindowDay, concept: true, setup: open("space")},
		scene{id: "plan-pager-confirm", group: "Plan", title: "2 in a project that asks for approvals: the daemon wants a yes first", cols: 120, rows: 34,
			data: planWindowDay, concept: true, setup: open("2")},
		scene{id: "plan-pager-reason", group: "Plan", title: "x: the reason in one line, enter sends Keep Planning and the words", cols: 120, rows: 34,
			data: planWindowDay, concept: true, setup: func(t *testing.T, m *Model) {
				open("x")(t, m)
				typeText(m, "Keep the invoice export as it is.")
			}},
		scene{id: "plan-pager-decided", group: "Plan", title: "i after the decision: the same pager, read-only, how it ended", cols: 120, rows: 34,
			data: planDecidedDay, concept: true, setup: open()},
		scene{id: "plan-pager-sent-back", group: "Plan", title: "A plan that was sent back stays readable too", cols: 120, rows: 20,
			data: planSentBackDay, concept: true, setup: open()},
		scene{id: "plan-pager-antigravity", group: "Plan", title: "Antigravity: no approval to answer, p replies", cols: 120, rows: 34,
			data: planAntigravityDay, concept: true, setup: open()},
		scene{id: "plan-pager-80", group: "Plan", title: "At 80 × 24 the pager keeps its foot", cols: 80, rows: 24,
			data: planWindowDay, concept: true, setup: open()},
		scene{id: "plan-help", group: "Plan", title: "? in the pager: the pager's keys first, over the plan (board 906)", cols: 120, rows: 34,
			data: planWindowDay, concept: true, setup: open("?")},
		scene{id: "plan-line", group: "Plan", title: "A kept plan under the header of a workspace that goes on: i reads it again", cols: 140, rows: 30,
			data: planDecidedDay, concept: true, setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/cart-tax") }},
	)
}
