package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/workspace"
)

// History in the diff view (h, board 923): “Round tax per order”'s branch
// sulky/checkout-v2 with three commits of its own, two by its session; in
// the base scope main's commit by “Coupon endpoint” comes in.

// fullSHA pads a short id to a full one, so the TUI shortens it as it
// would a real one.
func fullSHA(short string) string { return short + strings.Repeat("0", 40-len(short)) }

// stagedHistory is workspace.history for shop/round-tax, by the staged
// variant and the scope asked for; a cursor asks for the base's older page.
func (g *galleryConn) history(q api.WorkspaceHistoryParams) []api.RepoHistory {
	if q.Workspace != "shop/round-tax" {
		return []api.RepoHistory{{Repo: "shop/site", State: workspace.LogStateEmpty, Branch: "main", Commits: []api.HistoryCommit{}}}
	}
	turns := g.turns["r1"]
	seq := func(n int) int64 {
		if n <= len(turns) {
			return turns[n-1].Seq
		}
		return 0
	}
	byRun := func(turn int) *api.Attribution {
		return &api.Attribution{Session: "r1", Turn: turn, Seq: seq(turn), Workspace: "shop-round-tax", WorkspaceRef: "shop/round-tax",
			WorkspaceTitle: "Round tax per order", SessionTitle: "Round tax per order", Harness: "claude"}
	}
	coupon := &api.Attribution{Session: "8c21f0aa-4d1e-4b55-9a0e-6f1f0b6f2c11", Turn: 3, Seq: 41, Workspace: "shop-coupons", WorkspaceRef: "shop/coupons",
		WorkspaceTitle: "Coupon endpoint", SessionTitle: "Coupon endpoint", Harness: "codex"}
	row := func(lane, lanes int, edges ...workspace.GraphEdge) workspace.GraphRow {
		return workspace.GraphRow{Lane: lane, Lanes: lanes, Edges: edges}
	}
	pass := func(c int) workspace.GraphEdge { return workspace.GraphEdge{From: c, To: c, Kind: "pass"} }
	merge := func(from, to int) workspace.GraphEdge { return workspace.GraphEdge{From: from, To: to, Kind: "merge"} }
	fork := func(from, to int) workspace.GraphEdge { return workspace.GraphEdge{From: from, To: to, Kind: "fork"} }
	commit := func(sha, subject string, ago time.Duration, a *api.Attribution, g workspace.GraphRow, refs ...workspace.RefChip) api.HistoryCommit {
		c := api.HistoryCommit{LogCommit: workspace.LogCommit{SHA: fullSHA(sha), Parents: []string{fullSHA("1")}, Subject: subject, Author: "Mara Lind",
			Time: before(ago), CommitTime: before(ago), Refs: refs, Graph: g}, Attribution: a}
		if a != nil {
			c.Session, c.Turn = a.Session, a.Turn
		}
		return c
	}
	head := workspace.RefChip{Name: "sulky/checkout-v2", Kind: workspace.RefHead}
	up := workspace.RefChip{Name: "origin/sulky/checkout-v2", Kind: workspace.RefUpstream}
	one, zero := 1, 0
	h := api.RepoHistory{Repo: "shop/site", Branch: "sulky/checkout-v2", Base: "main", Upstream: "origin/sulky/checkout-v2", State: workspace.LogStateOK,
		MergeBase: fullSHA("8e1f20a"), AheadBase: 3, BehindBase: 1, AheadUpstream: &one, BehindUpstream: &zero, PR: 57,
		CommitURL: "https://github.com/acme/shop/commit/",
		LandedBy:  []api.Attribution{{Session: coupon.Session, Workspace: coupon.Workspace, WorkspaceRef: coupon.WorkspaceRef, WorkspaceTitle: coupon.WorkspaceTitle, Harness: "codex"}}}
	own := []api.HistoryCommit{
		commit("9c4e1f2", "Round tax once per order", 12*time.Minute, byRun(7), row(0, 1, fork(0, 0)), head),
		commit("5b7d2e9", "Drop the line-item rounding helper", 40*time.Minute, byRun(4), row(0, 1, merge(0, 0), fork(0, 0)), up),
		commit("a41c0de", "Add a notes file for the invoice work", time.Hour, nil, row(0, 1, merge(0, 0))),
	}
	switch g.histVariant {
	case "detached":
		h.Branch, h.Upstream, h.AheadUpstream, h.BehindUpstream, h.State, h.PR, h.LandedBy, h.MergeBase = "", "", nil, nil, workspace.LogStateDetached, 0, nil, ""
		own[0].SHA = fullSHA("1a2b3c4")
		own[0].Refs = []workspace.RefChip{{Name: "HEAD", Kind: workspace.RefHead}}
		own[1].Refs = nil
		h.Commits, h.NextCursor = own[:2], "page-2"
		h.Commits[1].Graph = row(0, 1, merge(0, 0), fork(0, 0))
		return []api.RepoHistory{h}
	case "shallow":
		h.Shallow, h.MergeBase = true, ""
		first := commit("3f9d0aa", "Add the first rates table", 9*24*time.Hour, nil, row(0, 1, merge(0, 0)))
		first.Parents = nil
		h.Commits = []api.HistoryCommit{own[0], first}
		return []api.RepoHistory{h}
	case "empty":
		return []api.RepoHistory{{Repo: "shop/site", Branch: "main", State: workspace.LogStateEmpty, Commits: []api.HistoryCommit{}}}
	}
	if q.Scope == "" || q.Scope == api.HistoryBranch {
		h.Commits = own
		return []api.RepoHistory{h}
	}
	if q.Cursor != "" {
		older := commit("77e0b51", "Bump the price formatter", 3*24*time.Hour, nil, row(0, 1, merge(0, 0)))
		older.OnBase = true
		return []api.RepoHistory{{Repo: h.Repo, Branch: h.Branch, Base: h.Base, State: h.State, MergeBase: h.MergeBase, Commits: []api.HistoryCommit{older}}}
	}
	own[2].Graph = row(0, 1, merge(0, 0), fork(0, 0))
	incoming := commit("4f1a9c2", "Add coupon rate limits", 25*time.Minute, coupon, row(1, 2, pass(0), fork(1, 0)), workspace.RefChip{Name: "origin/main", Kind: workspace.RefBase})
	incoming.Incoming, incoming.OnBase = true, true
	mb := commit("8e1f20a", "Split the cart totals out of checkout", 2*24*time.Hour, nil, row(0, 1, merge(0, 0), fork(0, 0)))
	mb.OnBase = true
	promo := commit("6d2b8f3", "Fix promo banner overflow", 2*24*time.Hour+time.Hour, nil, row(0, 1, merge(0, 0), fork(0, 0)), workspace.RefChip{Name: "v1.4", Kind: workspace.RefTag})
	promo.OnBase = true
	h.Commits = append(own, incoming, mb, promo)
	h.NextCursor = "page-2"
	return []api.RepoHistory{h}
}

// historyDiff is workspace.diff for History: a staged commit's files and
// a file's patch from the branch's (scope commit), the uncommitted changes
// of shop/round-tax. ok false: not one of History's.
func (g *galleryConn) historyDiff(q api.WorkspaceDiffParams) ([]workspace.RepoDiff, bool) {
	switch q.Scope {
	case api.DiffUncommitted:
		if q.Workspace != "shop/round-tax" || g.histVariant != "" {
			return nil, true
		}
		d := workspace.RepoDiff{Repo: "shop/site"}
		for _, f := range []workspace.FileStat{{Path: "src/cart/tax.ts", Added: 12, Deleted: 3}, {Path: "src/cart/CartTotals.tsx", Added: 18}} {
			if q.Path == "" || q.Path == f.Path {
				d.Files, d.Numstat = append(d.Files, f.Path), append(d.Numstat, f)
			}
		}
		return []workspace.RepoDiff{d}, true
	case api.DiffTurn:
		if q.Path != "src/cart/tax.ts" { // the Timeline's edits: what a turn did to tax.ts
			return nil, false
		}
		return []workspace.RepoDiff{{Repo: "shop/site", Files: []string{q.Path}, Patch: turnTaxPatch}}, true
	case api.DiffCommit:
	default:
		return nil, false
	}
	files := map[string][]workspace.FileStat{
		fullSHA("9c4e1f2"): {{Path: "src/cart/total.ts", Added: 6, Deleted: 4}, {Path: "src/lib/money.ts", Added: 2, Deleted: 1}},
		fullSHA("4f1a9c2"): {{Path: "routes/coupons.go", Added: 35, Deleted: 6}, {Path: "routes/coupons_test.go", Added: 6}},
	}[q.Commit]
	if files == nil {
		files = []workspace.FileStat{{Path: "src/cart/tax.ts", Added: 3, Deleted: 1}}
	}
	d := workspace.RepoDiff{Repo: "shop/site", Base: q.Commit}
	for _, f := range files {
		if q.Path == "" || q.Path == f.Path {
			d.Files, d.Numstat = append(d.Files, f.Path), append(d.Numstat, f)
		}
	}
	if q.Patch {
		d.Patch = roundTaxPatch
		if q.Path != "" {
			d.Patch = patchOf(roundTaxPatch, q.Path)
		}
	}
	return []workspace.RepoDiff{d}, true
}

// patchOf is one file's part of a patch.
func patchOf(patch, path string) string {
	var b strings.Builder
	in := false
	for _, l := range strings.SplitAfter(patch, "\n") {
		if strings.HasPrefix(l, "diff --git") {
			in = strings.HasSuffix(strings.TrimSpace(l), " b/"+path)
		}
		if in {
			b.WriteString(l)
		}
	}
	return b.String()
}

// histScene opens History on “Round tax per order” in the staged variant,
// then presses keys.
func histScene(variant string, keys ...string) func(t *testing.T, m *Model) {
	return func(t *testing.T, m *Model) {
		m.conn.(*galleryConn).histVariant = variant
		pick(m, "inbox", "shop/round-tax")
		key(t, m, append([]string{"d", "h"}, keys...)...)
	}
}

func init() {
	scenes = append(scenes,
		scene{id: "diff-history", group: "History", title: "h in the diff: History under the file list, the commit's card at the right; the turn rail folds away (board 923 A)", cols: 120, rows: 34,
			data: rewindDay, concept: true, setup: histScene("")},
		scene{id: "diff-history-expanded", group: "History", title: "enter opens a commit into its files, enter on a file shows its patch (board 923 B)", cols: 120, rows: 34,
			data: rewindDay, concept: true, setup: histScene("", "enter", "j", "enter")},
		scene{id: "diff-history-base", group: "History", title: "s: Branch + base – main's commit ○ comes in, the merge-base, the next page (board 923 C)", cols: 120, rows: 34,
			data: rewindDay, concept: true, setup: histScene("", "s", "j", "j", "j")},
		scene{id: "diff-history-all", group: "History", title: "s twice: All – the base's commit the branch lacks is hollow here too", cols: 120, rows: 34,
			data: rewindDay, concept: true, setup: histScene("", "s", "s")},
		scene{id: "diff-history-80", group: "History", title: "Below 100 columns History covers the patch, one line per commit (board 923 D)", cols: 80, rows: 18,
			data: rewindDay, concept: true, setup: histScene("")},
		scene{id: "diff-history-detached", group: "History", title: "A detached HEAD: no upstream, the head chip says HEAD", cols: 120, rows: 20,
			data: rewindDay, concept: true, setup: histScene("detached")},
		scene{id: "diff-history-shallow", group: "History", title: "A shallow clone ends where the clone does", cols: 120, rows: 20,
			data: rewindDay, concept: true, setup: histScene("shallow")},
		scene{id: "diff-history-empty", group: "History", title: "A repo without commits", cols: 120, rows: 20,
			data: rewindDay, concept: true, setup: histScene("empty")},
	)
}
