package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// Rewind (z) and the diff's turn rail: “Round tax
// per order” with eight turns in its run, three of which changed files.

// stagedTurn is one turn of a staged run: its prompt, its calls (an Edit
// names its file) and its answer.
type stagedTurn struct {
	prompt string
	calls  []string
	answer string
}

var roundTaxTurns = []stagedTurn{
	{"Look at the cart and find where tax is computed", []string{"Read src/cart/tax.ts"}, "Tax is computed per line item in lineTax()."},
	{"Read the cart code and explain how totals are made", []string{"Read src/cart/total.ts"}, "orderTotal() sums the net prices and the line taxes."},
	{"Round the shipping the same way", nil, "Shipping is not taxed here, so there is nothing to round."},
	{"Show the totals in the cart", []string{"Edit src/cart/CartTotals.tsx", "Edit src/cart/total.ts"}, "The cart shows net, tax and total now."},
	{"Why does the cart total differ from the invoice?", []string{"Read src/invoice/total.ts"}, "The invoice rounds once per order; the cart per line item."},
	{"Fix the test fixture for the new totals", []string{"Edit test/fixtures/totals.json"}, "The fixture matches the new totals; the cart tests pass."},
	{"Tax should be rounded per order, not per line item. Fix it and run the tests.",
		[]string{"Edit src/cart/tax.ts", "Edit src/cart/total.ts", "Edit test/cart/cart.test.ts", "Run npm test -- cart"}, "Tax is rounded once per order now; the cart tests pass."},
	{"Run the tests again, only cart", []string{"Run npm test -- cart"}, "All 41 cart tests pass. Should I also round the shipping per order?"},
}

// stagedRun is the transcript of turns and session.context_history's
// turns for it: each ends with a turn end, whose seq names the turn.
func stagedRun(turns []stagedTurn, start time.Duration) ([]attention.Entry, []store.Turn) {
	var es []attention.Entry
	var ts []store.Turn
	add := func(e attention.Entry) int64 {
		e.Seq = int64(len(es) + 1)
		es = append(es, e)
		return e.Seq
	}
	for i, t := range turns {
		begin := start - time.Duration(i)*3*time.Minute
		promptSeq := add(attention.Entry{Kind: kP, Text: t.prompt, TS: at(begin)})
		files := 0
		for j, c := range t.calls {
			e := attention.Entry{Kind: kT, Text: c, ToolCallID: fmt.Sprintf("t%d-%d", i+1, j), ToolStatus: "completed", TS: at(begin - time.Duration(j+1)*10*time.Second)}
			verb, path, _ := strings.Cut(c, " ")
			e.ToolKind = map[string]string{"Read": "read", "Edit": "edit", "Run": "execute"}[verb]
			if verb == "Edit" {
				e.Files = []acp.Location{{Path: path}}
				files++
			}
			add(e)
		}
		add(attention.Entry{Kind: kM, Text: t.answer, TS: at(begin - 50*time.Second)})
		end := add(attention.Entry{Kind: kTE, Text: "end_turn", TS: at(begin - time.Minute)})
		ts = append(ts, store.Turn{Seq: end, StartSeq: promptSeq, TS: at(begin - time.Minute), StartedAt: at(begin), Files: files})
	}
	return es, ts
}

// roundTaxDiff is the branch of “Round tax per order”, its hunks named by
// the turns that wrote them (by their seqs in turns).
func roundTaxDiff(session string, turns []store.Turn) []workspace.RepoDiff {
	seq := func(n int) []int64 { return []int64{turns[n-1].Seq} }
	d := workspace.RepoDiff{Repo: "shop/site", Path: "~/.sulky/ws/shop/round-tax/site", Branch: "sulky/checkout-v2", Base: "main", MergeBase: "4be1c0d",
		Files: []string{"src/cart/tax.ts", "src/cart/total.ts", "src/cart/CartTotals.tsx", "test/cart/cart.test.ts", "test/fixtures/totals.json"}, Patch: roundTaxPatch}
	d.Hunks = withTurns(d.Patch, session, seq(7), seq(7), []int64{turns[3].Seq, turns[6].Seq}, seq(4), seq(7), seq(6))
	return []workspace.RepoDiff{d}
}

const roundTaxPatch = `diff --git a/src/cart/tax.ts b/src/cart/tax.ts
--- a/src/cart/tax.ts
+++ b/src/cart/tax.ts
@@ -1,6 +1,7 @@
 import { LineItem } from "./cart";
 import { round } from "./round";
+import { sum } from "./sum";

@@ -18,9 +19,15 @@ export function lineTax(item: LineItem) {
-  return round(item.price * item.rate);
+  return item.price * item.rate;
 }
+
+export function orderTax(items: LineItem[]) {
+  return round(sum(items.map(lineTax)));
+}
diff --git a/src/cart/total.ts b/src/cart/total.ts
--- a/src/cart/total.ts
+++ b/src/cart/total.ts
@@ -4,8 +4,11 @@ export function orderTotal(cart: Cart) {
   const net = sum(cart.items.map((i) => i.price));
-  const tax = sum(cart.items.map(lineTax));
+  const tax = orderTax(cart.items);
+  const shipping = cart.shipping ?? 0;
-  return net + tax;
+  return net + tax + shipping;
 }
diff --git a/src/cart/CartTotals.tsx b/src/cart/CartTotals.tsx
new file mode 100644
--- /dev/null
+++ b/src/cart/CartTotals.tsx
@@ -0,0 +1,6 @@
+import { orderTotal } from "./total";
+
+export function CartTotals({ cart }: { cart: Cart }) {
+  const t = orderTotal(cart);
+  return <dl><dt>Total</dt><dd>{t}</dd></dl>;
+}
diff --git a/test/cart/cart.test.ts b/test/cart/cart.test.ts
--- a/test/cart/cart.test.ts
+++ b/test/cart/cart.test.ts
@@ -38,7 +38,7 @@ describe("tax", () => {
   it("rounds the tax", () => {
-    expect(orderTotal(cart3)).toBe(35.71);
+    expect(orderTotal(cart3)).toBe(35.70);
   });
diff --git a/test/fixtures/totals.json b/test/fixtures/totals.json
--- a/test/fixtures/totals.json
+++ b/test/fixtures/totals.json
@@ -1,3 +1,3 @@
-{ "net": 30.00, "tax": 5.71, "total": 35.71 }
+{ "net": 30.00, "tax": 5.70, "total": 35.70 }
`

// rewindDay is conceptDay with “Round tax per order” waiting after its
// eighth turn, its files saved before the first.
func rewindDay() []projSpec {
	ps := conceptDay()
	w := &ps[0].ws[0]
	s := *w.sess
	s.State, s.StateSince, s.LastSummary = attention.AwaitingInput, before(2*time.Minute), "Should I also round the shipping per order?"
	w.sess, w.approvals = &s, nil
	w.transcript, w.turns = stagedRun(roundTaxTurns, 26*time.Minute)
	w.diff = roundTaxDiff(s.ID, w.turns)
	w.beforeFirst = true
	return ps
}

// rewoundDay is after z went back to before turn 7 with the files: a new
// run forked after turn 6, its transcript turns 1–6.
func rewoundDay() []projSpec {
	ps := rewindDay()
	w := &ps[0].ws[0]
	s := *w.sess
	s.ID, s.ForkedFrom, s.CreatedAt, s.StateSince, s.LastSummary = "r1-fork", "r1", before(5*time.Second), before(5*time.Second), ""
	w.sess = &s
	w.transcript, w.turns = stagedRun(roundTaxTurns[:6], 26*time.Minute)
	w.diff, w.beforeFirst = nil, false
	return ps
}

// rewindSharedDay shows two workspaces sharing a folder when one requests a
// rewind.
func rewindSharedDay() []projSpec {
	ps := directDay()
	for i := range ps[0].ws {
		if w := &ps[0].ws[i]; w.name == "invoice" {
			w.transcript, w.turns = stagedRun([]stagedTurn{
				{"Look at the invoice module and list its helpers", []string{"Read src/invoice/index.ts"}, "There are six helpers, all in index.ts."},
				{"Split the invoice helpers into their own module, keep the exports.", []string{"Edit src/invoice/helpers.ts", "Edit src/invoice/index.ts"},
					"The helpers are in helpers.ts and re-exported from the index. Should I also move their tests?"},
			}, 6*time.Minute)
			w.turns[1].Shared = true
		}
	}
	return ps
}

// scopedDiff is workspace.diff with a scope: a turn's or the run's hunks
// (by the provenance the staged diff carries), else the branch.
func (g *galleryConn) scopedDiff(q api.WorkspaceDiffParams) []workspace.RepoDiff {
	if d, ok := g.historyDiff(q); ok {
		return d
	}
	diffs := g.diffs[q.Workspace]
	if q.Scope != api.DiffSession && q.Scope != api.DiffTurn {
		return diffs
	}
	sid := q.Session
	for _, r := range g.status.Rows {
		if r.Workspace.Ref() == q.Workspace && r.Session != nil && sid == "" {
			sid = r.Session.ID
		}
	}
	keep := func(h workspace.Hunk) bool {
		for _, r := range h.TurnRefs {
			if r.Session == sid && (q.Scope == api.DiffSession || r.Seq == q.Turn) {
				return true
			}
		}
		return false
	}
	var out []workspace.RepoDiff
	for _, d := range diffs {
		out = append(out, onlyHunks(d, keep))
	}
	return out
}

// onlyHunks keeps the hunks of d that keep takes, and the files they are in.
func onlyHunks(d workspace.RepoDiff, keep func(workspace.Hunk) bool) workspace.RepoDiff {
	kept := map[hunkKey]bool{}
	var hunks []workspace.Hunk
	for _, h := range d.Hunks {
		if keep(h) {
			kept[hunkKey{h.Path, h.OldStart, h.NewStart}] = true
			hunks = append(hunks, h)
		}
	}
	var b strings.Builder
	var files, head []string
	path, inHead, in, wrote := "", false, false, false
	for _, l := range strings.SplitAfter(d.Patch, "\n") {
		switch {
		case strings.HasPrefix(l, "diff --git"):
			path, head, inHead, in, wrote = strings.TrimSpace(l[strings.LastIndex(l, " b/")+3:]), []string{l}, true, false, false
		case strings.HasPrefix(l, "@@"):
			o, n, _ := hunkStarts(l)
			inHead, in = false, kept[hunkKey{path, o, n}]
			if in && !wrote {
				b.WriteString(strings.Join(head, ""))
				files, wrote = append(files, path), true
			}
			if in {
				b.WriteString(l)
			}
		case inHead:
			head = append(head, l)
		case in:
			b.WriteString(l)
		}
	}
	d.Files, d.Patch, d.Hunks, d.Numstat, d.Stat = files, b.String(), hunks, nil, ""
	return d
}

// fork is session.fork as the daemon answers it: files need a confirm and
// a folder of their own; the files back are those of the later turns.
func (g *galleryConn) fork(q api.SessionForkParams) (api.SessionForkResult, error) {
	var row api.BoardRow
	for _, r := range g.status.Rows {
		if r.Session != nil && r.Session.ID == q.Session {
			row = r
		}
	}
	if row.Session == nil {
		return api.SessionForkResult{}, fmt.Errorf("no session %s", q.Session)
	}
	files := q.Files || q.FilesOnly
	switch {
	case files && len(row.Session.SharedWith) > 0:
		return api.SessionForkResult{}, fmt.Errorf("another workspace works in this folder: its files cannot go back")
	case files && !q.Confirm:
		return api.SessionForkResult{}, &api.Error{Code: api.CodeConfirm, Message: fmt.Sprintf("the files of %s go back to the end of turn %d – confirm to go ahead", row.Workspace.Ref(), q.AfterTurn)}
	}
	res := api.SessionForkResult{Method: api.ForkMethodTurn}
	if !q.FilesOnly {
		s := *row.Session
		s.ID, s.ForkedFrom = s.ID+"-fork", s.ID
		res.Session = &s
	}
	if files {
		res.Workspace = &store.Workspace{ProjectID: row.Workspace.ProjectID, Name: row.Workspace.Name + "-before-rewind"}
		res.Restored = map[string][]string{}
		for _, d := range g.diffs[row.Workspace.Ref()] {
			seen := map[string]bool{}
			for _, h := range d.Hunks {
				for _, r := range h.TurnRefs {
					if r.Session == q.Session && r.Seq > q.AfterTurn && !seen[h.Path] {
						seen[h.Path] = true
						res.Restored[d.Repo] = append(res.Restored[d.Repo], h.Path)
					}
				}
			}
		}
	}
	return res, nil
}

func init() {
	rw := func(keys ...string) func(t *testing.T, m *Model) {
		return func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, keys...) }
	}
	scenes = append(scenes,
		scene{id: "rewind", group: "Rewind and turns", title: "z: the run's prompts, newest first, with the files each turn changed (board 920)", cols: 120, rows: 20,
			data: rewindDay, concept: true, setup: rw("z", "j")},
		scene{id: "rewind-choose", group: "Rewind and turns", title: "↩ on a prompt: what goes back, each choice in words", cols: 120, rows: 20,
			data: rewindDay, concept: true, setup: rw("z", "j", "enter")},
		scene{id: "rewind-confirm", group: "Rewind and turns", title: "A choice with files asks first, in the footer", cols: 120, rows: 20,
			data: rewindDay, concept: true, setup: rw("z", "j", "enter", "enter")},
		scene{id: "rewind-done", group: "Rewind and turns", title: "After y: a new run after turn 6, turn 7's prompt in the composer, what happened above it", cols: 100, rows: 30,
			data: rewindDay, concept: true, setup: rw("z", "j", "enter", "enter", "y"), after: rewoundDay},
		scene{id: "rewind-first", group: "Rewind and turns", title: "Before turn 1: no conversation to fork – a new run, the files from before the first prompt", cols: 120, rows: 22,
			data: rewindDay, concept: true, setup: rw("z", "j", "j", "j", "j", "j", "j", "j", "enter")},
		scene{id: "rewind-shared", group: "Rewind and turns", title: "In a folder another workspace works in, only the conversation (board 908's words)", cols: 100, rows: 22,
			data: rewindSharedDay, concept: true, setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/invoice"); key(t, m, "z", "enter") }},
		scene{id: "rewind-80", group: "Rewind and turns", title: "z at 80 × 24: over the whole screen", cols: 80, rows: 24,
			data: rewindDay, concept: true, setup: rw("z")},
		scene{id: "diff-turns", group: "Rewind and turns", title: "d: all turns of the run, the turn rail above the files (board 921)", cols: 120, rows: 36,
			data: rewindDay, concept: true, setup: rw("d")},
		scene{id: "diff-turn", group: "Rewind and turns", title: "t: one turn, only what it changed; the file list follows", cols: 120, rows: 26,
			data: rewindDay, concept: true, setup: rw("d", "t")},
		scene{id: "diff-turn-90", group: "Rewind and turns", title: "Below 100 columns no rail: the title says which turn", cols: 90, rows: 14,
			data: rewindDay, concept: true, setup: rw("d", "t")},
		scene{id: "diff-branch", group: "Rewind and turns", title: "T from all turns wraps to the branch against main, what d showed before", cols: 120, rows: 26,
			data: rewindDay, concept: true, setup: rw("d", "T")},
	)
}
