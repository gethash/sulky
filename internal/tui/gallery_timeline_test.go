package tui

import (
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
)

// A file's Timeline in the diff view (l, board 923 E): src/cart/tax.ts of
// “Round tax per order”, edited by its run in turns 7 and 4, before that
// three commits, the oldest the move from src/tax.ts.

// turnTaxPatch is what turn 4 did to src/cart/tax.ts.
const turnTaxPatch = `diff --git a/src/cart/tax.ts b/src/cart/tax.ts
--- a/src/cart/tax.ts
+++ b/src/cart/tax.ts
@@ -18,7 +18,7 @@ export function lineTax(item: LineItem) {
   const rate = rates[item.region];
-  return round(item.price * rate);
+  return item.price * rate;
 }
`

// fileHistory is workspace.file_history in the gallery: tax.ts as the
// board has it, any other file of round-tax with the branch's newest commit,
// nothing in the variant "empty" or another workspace.
func (g *galleryConn) fileHistory(q api.WorkspaceFileHistoryParams) api.FileHistory {
	res := api.FileHistory{Repo: "shop/site", Path: q.Path, Entries: []api.FileHistoryEntry{}}
	if q.Workspace != "shop/round-tax" || g.histVariant == "empty" {
		return res
	}
	turns := g.turns["r1"]
	byRun := func(turn int) *api.Attribution {
		a := &api.Attribution{Session: "r1", Turn: turn, Workspace: "shop-round-tax", WorkspaceRef: "shop/round-tax",
			WorkspaceTitle: "Round tax per order", SessionTitle: "Round tax per order", Harness: "claude"}
		if turn <= len(turns) {
			a.Seq, a.StartSeq = turns[turn-1].Seq, turns[turn-1].StartSeq
		}
		return a
	}
	edit := func(turn int, ago time.Duration) api.FileHistoryEntry {
		return api.FileHistoryEntry{Kind: api.FileEntryEdit, Time: before(ago), Path: q.Path, Attribution: byRun(turn)}
	}
	commit := func(sha, subject string, ago time.Duration, a *api.Attribution) api.FileHistoryEntry {
		return api.FileHistoryEntry{Kind: api.FileEntryCommit, Time: before(ago), Path: q.Path, SHA: fullSHA(sha), Subject: subject, Author: "Mara Lind", Status: "M", Attribution: a}
	}
	if q.Path != "src/cart/tax.ts" {
		res.Entries = append(res.Entries, commit("9c4e1f2", "Round tax once per order", 12*time.Minute, byRun(7)))
		return res
	}
	other := &api.Attribution{Session: "5e7a1c02-3b9d-4f60-8a21-0c4d9e3f1b77", Turn: 2, Seq: 18, Workspace: "shop-discounts", WorkspaceRef: "shop/discounts",
		WorkspaceTitle: "Tax on discounted items", SessionTitle: "Tax on discounted items", Harness: "claude"}
	moved := commit("c41be77", "Move tax code into src/cart", 9*24*time.Hour, nil)
	moved.Status, moved.OldPath = "R", "src/tax.ts"
	res.Entries = append(res.Entries,
		edit(7, 14*time.Minute),
		edit(4, time.Hour),
		commit("6d1c0ab", "Fix rounding of zero-rated items", 3*24*time.Hour, other),
		commit("5a02c3e", "Add per-region tax rates", 5*24*time.Hour, nil),
		moved,
	)
	return res
}

// tlScene opens the Timeline of round-tax's first file in the staged
// variant, then presses keys.
func tlScene(variant string, keys ...string) func(t *testing.T, m *Model) {
	return func(t *testing.T, m *Model) {
		m.conn.(*galleryConn).histVariant = variant
		pick(m, "inbox", "shop/round-tax")
		key(t, m, append([]string{"d", "l"}, keys...)...)
	}
}

func init() {
	scenes = append(scenes,
		scene{id: "diff-timeline", group: "History", title: "l in the diff: the current file's Timeline in History's place; enter on an edit shows its turn against the previous entry (board 923 E)", cols: 120, rows: 30,
			data: rewindDay, concept: true, setup: tlScene("", "j", "enter")},
		scene{id: "diff-timeline-80", group: "History", title: "Below 100 columns the Timeline covers the patch, one line per entry", cols: 80, rows: 18,
			data: rewindDay, concept: true, setup: tlScene("")},
		scene{id: "diff-timeline-empty", group: "History", title: "A file with no commits and no edits yet", cols: 120, rows: 20,
			data: rewindDay, concept: true, setup: tlScene("empty")},
	)
}
