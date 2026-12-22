package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
)

// O walks the tool calls (board 912): a cursor on the trail's call lines,
// enter opens a call's last 10 lines under it, O opens them all, enter on
// an open call with more reads it whole in the pager.

// stagedNpmOutput is 42 lines of a test run: 31 passing files, then the
// 11 lines of its end, 10 of which the call shows open.
func stagedNpmOutput() string {
	var ls []string
	for i := 1; i <= 31; i++ {
		ls = append(ls, fmt.Sprintf(" ✓ src/cart/part%02d.test.ts (%d tests) %dms", i, 3+i%7, 2+i%9))
	}
	ls = append(ls,
		" ✓ src/cart/total.test.ts (14 tests) 18ms",
		" ✓ src/cart/shipping.test.ts (9 tests) 11ms",
		" ✗ src/cart/tax.test.ts > discount on taxed shipping",
		"   AssertionError: expected 7.15 to be 7.14",
		"    ❯ src/cart/tax.test.ts:88:31",
		" ✗ src/cart/tax.test.ts > mixed cart with discount",
		"   AssertionError: expected 23.80 to be 23.79",
		"    ❯ src/cart/tax.test.ts:104:31",
		"",
		" Test Files  1 failed | 11 passed (12)",
		"      Tests  2 failed | 41 passed (43)",
	)
	return strings.Join(ls, "\n") + "\n"
}

// stagedLsOutput is 100 lines of file names.
func stagedLsOutput() string {
	var ls []string
	for i := 1; i <= 100; i++ {
		ls = append(ls, fmt.Sprintf("src/cart/file%03d.ts", i))
	}
	return strings.Join(ls, "\n") + "\n"
}

// toolOutDay is conceptDay with “Round tax per order” as Claude Code
// leaves it after a run of shell calls: their titles are the commands.
func toolOutDay() []projSpec {
	ps := conceptDay()
	w := &ps[0].ws[0]
	es := []attention.Entry{
		{Kind: kS, Text: "harness started (pid 4711)", TS: at(14 * time.Minute)},
		{Kind: kP, Text: "Find where tax is rounded and make the cart round once per order. Run the cart tests.", TS: at(12 * time.Minute)},
		{Kind: kM, Text: "I'll look at the cart files first, then move the rounding into orderTotal().", TS: at(11 * time.Minute)},
		{Kind: kT, Text: "git ls-files | head -100", ToolCallID: "c1", ToolKind: "execute", ToolStatus: "completed", TS: at(11 * time.Minute), Command: "git ls-files | head -100", StartedTS: at(11 * time.Minute), EndedTS: at(11*time.Minute) + 900},
		{Kind: kT, Text: `rg -n "roundTax|Math.round" src`, ToolCallID: "c2", ToolKind: "execute", ToolStatus: "completed", TS: at(10 * time.Minute), Command: `rg -n "roundTax|Math.round" src`, StartedTS: at(10 * time.Minute), EndedTS: at(10*time.Minute) + 1200},
		{Kind: kT, Text: "Read src/cart/tax.ts", ToolCallID: "c3", ToolKind: "read", ToolStatus: "completed", TS: at(10 * time.Minute)},
		{Kind: kT, Text: "mkdir -p tmp/cache", ToolCallID: "c4", ToolKind: "execute", ToolStatus: "completed", TS: at(9 * time.Minute), Command: "mkdir -p tmp/cache", StartedTS: at(9 * time.Minute), EndedTS: at(9*time.Minute) + 300},
		{Kind: kT, Text: "Edit src/cart/tax.ts", ToolCallID: "c5", ToolKind: "edit", ToolStatus: "completed", TS: at(8 * time.Minute), Files: []acp.Location{{Path: "src/cart/tax.ts"}}},
		{Kind: kT, Text: "npm test -- cart", ToolCallID: "c6", ToolKind: "execute", ToolStatus: "completed", TS: at(7 * time.Minute),
			Command: "npm test -- cart", Cwd: "web", StartedTS: at(7 * time.Minute), EndedTS: at(7*time.Minute) + 4200},
		{Kind: kM, Text: "Rounding happens once in orderTotal() now. Two tests still expect the old per-line totals with a discount.", TS: at(6 * time.Minute)},
		// The turn is over: its calls stay lines (a running turn would fold
		// them into a step).
		{Kind: attention.KindTurnEnd, Text: "end_turn", TS: at(6 * time.Minute)},
	}
	for i := range es {
		es[i].Seq = int64(i + 1)
	}
	w.transcript = es
	w.toolOuts = map[string]api.SessionToolOutputResult{
		"c1": {Output: stagedLsOutput()},
		"c2": {Output: "src/cart/round.ts:3:export function roundTax(value: number): number {\nsrc/cart/round.ts:4:  return Math.round(value * 100) / 100;\nsrc/cart/tax.ts:12:import { roundTax } from \"./round\";\nsrc/cart/tax.ts:27:    sum += roundTax(line.price * line.qty * rate);\nsrc/invoice/build.ts:58:  const tax = roundTax(order.tax);\n"},
		"c6": {Output: stagedNpmOutput(), OutputCut: 0},
	}
	return ps
}

// toolOutFixedDay is conceptDay with a Codex run whose thought has a bold
// heading, whose failed calls read “failed <command>” and whose reviewer
// names the command it allowed.
func toolOutFixedDay() []projSpec {
	ps := conceptDay()
	w := &ps[0].ws[0]
	s := *w.sess
	s.Harness, s.ModelName = "codex", "GPT-6.3 Astra"
	w.sess = &s
	es := []attention.Entry{
		{Kind: kS, Text: "harness started (pid 4711)", TS: at(14 * time.Minute)},
		{Kind: kP, Text: "Find where tax is rounded and make the cart round once per order.", TS: at(12 * time.Minute)},
		{Kind: kTh, Text: "**Starting check**\n\nThe rules are at https://example.org/rounding-rules. I'm going to run the workspace checks first so I know which failures were there before my change, then look at `tax.rs` and the rounding helper it calls from the invoice builder, and only then touch the code.", TS: at(11 * time.Minute)},
		{Kind: kT, Text: "cargo fmt --check", ToolCallID: "d1", ToolKind: "execute", ToolStatus: "completed", TS: at(10 * time.Minute)},
		{Kind: kT, Text: "cargo test -p core", ToolCallID: "d2", ToolKind: "execute", ToolStatus: "failed", TS: at(10 * time.Minute)},
		{Kind: attention.EntryToolFailed, Text: "failed cargo test -p core", ToolCallID: "d2", TS: at(10 * time.Minute)},
		{Kind: kT, Text: "npm run build", ToolCallID: "d3", ToolKind: "execute", ToolStatus: "failed", TS: at(9 * time.Minute)},
		{Kind: attention.EntryToolFailed, Text: "failed npm run build – exited 2", ToolCallID: "d3", TS: at(9 * time.Minute)},
		{Kind: kD, Text: "allow: run docker compose up -d db", DecidedBy: attention.DecidedByReviewer, Rule: "medium", TS: at(8 * time.Minute)},
		{Kind: kT, Text: "docker compose up -d db", ToolCallID: "d4", ToolKind: "execute", ToolStatus: "completed", TS: at(8 * time.Minute)},
	}
	for i := range es {
		es[i].Seq = int64(i + 1)
	}
	w.transcript = es
	return ps
}

func init() {
	scenes = append(scenes,
		scene{id: "tool-walk", group: "Concept", title: "O: the trail's calls get a cursor, the newest call selected, the footer names the walk's keys (board 912)", cols: 100, rows: 30,
			data: toolOutDay, concept: true,
			setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, "O") }},
		scene{id: "tool-open", group: "Concept", title: "enter or → on the selected call: its last 10 lines under it behind a dim │ guide, “… 32 more” first (board 912)", cols: 100, rows: 30,
			data: toolOutDay, concept: true,
			setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, "O", "enter") }},
		scene{id: "tool-all", group: "Concept", title: "O again inside the walk: every call with output open, the app's ⌥⌘O; ← on one closes it (board 912)", cols: 100, rows: 44,
			data: toolOutDay, concept: true,
			setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, "O", "O") }},
		scene{id: "tool-pager", group: "Concept", title: "enter on an open call with more reads the whole kept output in the pager (board 912)", cols: 100, rows: 24,
			data: toolOutDay, concept: true,
			setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, "O", "enter", "enter") }},
		scene{id: "tool-copied", group: "Concept", title: "y copies the selected call's whole command to the clipboard through the terminal (OSC 52); the flash line says so (board 912)", cols: 100, rows: 30,
			data: toolOutDay, concept: true,
			setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, "O", "k", "y") }},
		scene{id: "tool-no-color", group: "Concept", title: "NO_COLOR: the cursor is a “>” in place of the call's first space; the guide and the glyphs stay (board 912)", cols: 100, rows: 30, noColor: true,
			data: toolOutDay, concept: true,
			setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, "O", "enter") }},
		scene{id: "tool-fixed", group: "Concept", title: "A thought's **bold** renders bold (dim italic, three rows), a failure is “failed <command>” on its call's row, a reviewer decision names its command (board 912)", cols: 100, rows: 30,
			data: toolOutFixedDay, concept: true,
			setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax") }},
	)
}
