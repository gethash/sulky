package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

// The outline (T, board 930): “Round tax per order” with twelve turns,
// planner-sent, agent-started, failed and a waiting one, and replies with
// headings.

// outlineSpec is one turn of a staged run for the outline.
type outlineSpec struct {
	prompt  string
	from    string // the planner's workspace title: a prompt a planner sent
	self    bool   // the agent started the run itself: no prompt
	calls   []string
	answer  string // markdown
	took    time.Duration
	err     string // an error entry: the turn failed
	waiting bool   // the turn runs and a permission request waits
}

// stagedOutline is the transcript of the specs and their finished turns:
// turn n began (len-n)*10 minutes before the last one; the last one began
// ago before the clock.
func stagedOutline(specs []outlineSpec, ago time.Duration) ([]attention.Entry, []store.Turn) {
	var es []attention.Entry
	var ts []store.Turn
	add := func(e attention.Entry) int64 {
		e.Seq = int64(len(es) + 1)
		es = append(es, e)
		return e.Seq
	}
	for i, sp := range specs {
		begin := ago + time.Duration(len(specs)-1-i)*10*time.Minute
		start := int64(0)
		if !sp.self {
			e := attention.Entry{Kind: kP, Text: sp.prompt, TS: at(begin)}
			if sp.from != "" {
				e.From = &attention.EntryFrom{Session: "s-plan", Workspace: "shop/plan", Title: sp.from}
			}
			start = add(e)
		}
		files := 0
		for j, c := range sp.calls {
			e := attention.Entry{Kind: kT, Text: c, ToolCallID: fmt.Sprintf("o%d-%d", i+1, j), ToolStatus: "completed", TS: at(begin - time.Duration(j+1)*5*time.Second)}
			verb, path, _ := strings.Cut(c, " ")
			e.ToolKind = map[string]string{"Read": "read", "Edit": "edit", "Run": "execute"}[verb]
			if verb == "Edit" {
				e.Files = []acp.Location{{Path: path}}
				files++
			}
			add(e)
		}
		if sp.answer != "" {
			add(attention.Entry{Kind: kM, Text: sp.answer, TS: at(begin - sp.took + 5*time.Second)})
		}
		if sp.err != "" {
			add(attention.Entry{Kind: kE, Text: sp.err, TS: at(begin - sp.took + 3*time.Second)})
		}
		if sp.waiting {
			add(attention.Entry{Kind: kPm, Text: "Run git push -u origin sulky/tax-rounding", TS: at(begin - 20*time.Second)})
			continue
		}
		reason := "end_turn"
		if sp.self {
			reason = "self-started"
		}
		end := add(attention.Entry{Kind: kTE, Text: reason, TS: at(begin - sp.took)})
		ts = append(ts, store.Turn{Seq: end, StartSeq: start, TS: at(begin - sp.took), StartedAt: at(begin), Files: files})
	}
	return es, ts
}

const outlineRounding = `# The rounding

lineTax() rounded every item, so a cart of three could differ from its invoice by a cent.
orderTotal() now rounds once.

## Where it happens

src/cart/tax.ts: lineTax() returns exact values; orderTotal() rounds the sum.

## Tests

I added the three-item case from the invoice bug to tax.test.ts: all cart tests pass.`

// outlineSpecs are the twelve turns of the board: long makes the eighth
// reply's outline longer than the cap of eight headings.
func outlineSpecs(long bool) []outlineSpec {
	why := "# Cause\n\nThe cart rounds per line item, the invoice once per order.\n\n# Options\n\n## A: round in the cart\n\nSmall, but the invoice stays as it is.\n\n## B: round in the invoice\n\nTouches every customer's past invoices."
	if long {
		why = "# Cause\n\n## What the invoice does\n\nIt rounds once per order.\n\n## What the cart does\n\nIt rounds every line item.\n\n# Options\n\n## A: round in the cart\n\nSmall.\n\n## B: round in the invoice\n\nBig.\n\n# Recommendation\n\n## Why A\n\nNo past invoice changes.\n\n## Why not B\n\nIt rewrites history.\n\n## Next step\n\nI round in the cart and add the test."
	}
	return []outlineSpec{
		{prompt: "Look at the cart and find where tax is computed", calls: []string{"Read src/cart/tax.ts"}, answer: "# Where tax is computed\n\nTax is computed per line item in lineTax().", took: 40 * time.Second},
		{prompt: "Read the cart code and explain how totals are made", calls: []string{"Read src/cart/total.ts"}, answer: "orderTotal() sums the net prices and the line taxes.", took: 30 * time.Second},
		{prompt: "Round the shipping the same way", answer: "Shipping is not taxed here, so there is nothing to round.", took: 20 * time.Second},
		{prompt: "Tax should be rounded per order, not per line item. Fix it and run the tests.", calls: []string{"Read src/cart/tax.ts", "Edit src/cart/tax.ts", "Edit src/cart/total.ts", "Run npm test -- cart"},
			answer: outlineRounding, took: 100 * time.Second},
		{prompt: "Write the tax tests", from: "Plan the checkout rework", calls: []string{"Edit test/cart/tax.test.ts", "Edit test/cart/cart.test.ts", "Edit test/fixtures/totals.json"}, answer: "I wrote three tests.", took: 130 * time.Second},
		{prompt: "Fix the test fixture for the new totals", calls: []string{"Edit test/fixtures/totals.json"}, answer: "The fixture matches the new totals.", took: 38 * time.Second},
		{prompt: "Run the tests again, only cart", calls: []string{"Run npm test -- cart"}, answer: "# Failing tests\n\nTwo cart tests still expect the old totals.", err: "npm test -- cart exited 1", took: 72 * time.Second},
		{prompt: "Why does the cart total differ from the invoice?", calls: []string{"Read src/invoice/total.ts"}, answer: why, took: 110 * time.Second},
		{self: true, calls: []string{"Edit src/cart/CartTotals.tsx"}, answer: "I formatted the totals while the tests ran.", took: 20 * time.Second},
		{prompt: "Show the totals in the cart", calls: []string{"Edit src/cart/CartTotals.tsx", "Edit src/cart/total.ts"}, answer: "The cart shows net, tax and total now.", took: 160 * time.Second},
		{prompt: "Update the changelog", calls: []string{"Edit CHANGELOG.md"}, answer: "The changelog names the rounding.", took: 15 * time.Second},
		{prompt: "Ship it: commit and open the pull request", calls: []string{"Run git commit -a"}, waiting: true},
	}
}

func outlineDayOf(long bool) []projSpec {
	ps := conceptDay()
	w := &ps[0].ws[0]
	w.transcript, w.turns = stagedOutline(outlineSpecs(long), 8*time.Minute)
	return ps
}

func outlineDay() []projSpec     { return outlineDayOf(false) }
func outlineDayLong() []projSpec { return outlineDayOf(true) }

// outline is session.outline for a staged session: what the daemon folds
// from its log (attention.Outline), the running turn after the last
// finished one.
func (g *galleryConn) outline(sid string) []attention.OutlineTurn {
	var turns []attention.Turn
	last := int64(0)
	for _, t := range g.turns[sid] {
		turns = append(turns, attention.Turn{Seq: t.Seq, TS: t.TS, StartedAt: t.StartedAt, StartSeq: t.StartSeq, Files: t.Files})
		last = t.Seq
	}
	var open *attention.Turn
	for _, e := range g.transcripts[sid] {
		if e.Seq > last && e.Kind == attention.KindPrompt {
			open = &attention.Turn{StartSeq: e.Seq, StartedAt: e.TS}
			break
		}
	}
	return attention.Outline(g.transcripts[sid], turns, open)
}

func init() {
	ol := func(keys ...string) func(t *testing.T, m *Model) {
		return func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, keys...) }
	}
	up := func(n int, rest ...string) []string {
		return append(append([]string{"T"}, strings.Split(strings.Repeat("k,", n), ",")[:n]...), rest...)
	}
	scenes = append(scenes,
		scene{id: "930-outline", group: "Outline", title: "T: the run's turns, oldest first; the reverse line is the turn ↩ reads (board 930)", cols: 120, rows: 26,
			data: outlineDay, concept: true, setup: ol(up(8)...)},
		scene{id: "930-outline-newest", group: "Outline", title: "It opens on the newest turn: here it waits for you, after the planner's turn and the agent's own", cols: 120, rows: 26,
			data: outlineDay, concept: true, setup: ol("T")},
		scene{id: "930-outline-heading", group: "Outline", title: "→ steps into the turn's headings; ↩ on one reads the turn at that message", cols: 120, rows: 26,
			data: outlineDay, concept: true, setup: ol(up(8, "l", "l")...)},
		scene{id: "930-outline-scrolled", group: "Outline", title: "A long run in a short window: the list scrolls with the selection and counts the turns out of sight", cols: 120, rows: 16,
			data: outlineDay, concept: true, setup: ol(up(3)...)},
		scene{id: "930-outline-turn", group: "Outline", title: "↩ reads the turn read-only in a pager, as the plan is read (board 919); esc goes back to the list", cols: 100, rows: 20,
			data: outlineDay, concept: true, setup: ol(up(8, "enter")...)},
		scene{id: "930-outline-turn-heading", group: "Outline", title: "↩ on a heading: the pager opens scrolled to that message", cols: 100, rows: 12,
			data: outlineDay, concept: true, setup: ol(up(8, "l", "l", "enter")...)},
		scene{id: "930-outline-nocolor", group: "Outline", title: "With colours off the marks and words still say it (✗, ●, “from …”, “started by the agent”)", cols: 65, rows: 22, noColor: true,
			data: outlineDayLong, concept: true, setup: ol(up(5)...)},
	)
}
