package tui

import (
	"cmp"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// Archived workspaces: shop's seven archived
// workspaces and blog's two, “Export tax per order” with two runs, and
// the daemon's archive_check and restore as far as the TUI asks them.

// archTaxID is the id of the archived “Export tax per order”.
const archTaxID = "shop-arch-tax-export"

// archivedOn is a day of the staged archive, at a time.
func archivedOn(month time.Month, day, hour, min int) int64 {
	return time.Date(2026, month, day, hour, min, 0, 0, time.Local).UnixMilli()
}

// archivedWS is an archived worktree workspace with one repo, its branch
// kept or deleted.
func archivedWS(project, name, title string, at int64, state string) store.Workspace {
	return store.Workspace{ID: project + "-arch-" + name, ProjectID: project, Name: name, Title: title, Kind: store.KindWorktree, State: "archived",
		CreatedAt: at - (48 * time.Hour).Milliseconds(), ArchivedAt: at,
		Repos: []store.WorkspaceRepo{{RepoID: project + "/site", Branch: "sulky/" + name, Base: "main", IsWorktree: true, IsGit: true, CreatedBranch: true, BranchState: state}}}
}

// taxExportRuns are the archived workspace's two runs, newest first, with
// their transcripts and turns.
func taxExportRuns(wsID string) ([]store.Session, map[string][]attention.Entry, map[string][]store.Turn) {
	oc := store.Session{ID: "s-ax1", WorkspaceID: wsID, Harness: "opencode", AuthMode: "provider", ModelName: "Sonnet 5.5", State: attention.Stopped,
		CreatedAt: archivedOn(12, 2, 10, 12), EndedAt: archivedOn(12, 2, 11, 0)}
	cc := store.Session{ID: "s-ax2", WorkspaceID: wsID, Harness: "claude", AuthMode: "subscription", ModelName: "Opus 5.5", State: attention.Stopped,
		CreatedAt: archivedOn(12, 3, 9, 40), EndedAt: archivedOn(12, 3, 10, 5)}
	e1, t1 := stagedRun([]stagedTurn{
		{"Find where the accountant's export is built", []string{"Read src/export/csv.ts"}, "The export is built in src/export/csv.ts, one row per line item."},
		{"Export the tax per order as CSV for the accountant, one row per order.", []string{"Read src/export/csv.ts", "Edit src/export/tax.ts", "Run npm test -- export"},
			"The export writes one row per order with its rounded tax; the export tests pass."},
	}, 7*24*time.Hour)
	e2, t2 := stagedRun([]stagedTurn{
		{"Add the VAT id per country and a test for orders across two countries.", []string{"Edit src/export/tax.ts", "Edit test/export.test.ts", "Run npm test -- export"},
			"Each row carries the VAT id of the order's country now."},
	}, 6*24*time.Hour)
	// Claude's plan stays in the transcript of its turn: one line, also in an
	// archived run (the newest plan is read with i only while the session is
	// the workspace's current one).
	if len(e2) > 0 {
		plan := attention.Entry{Seq: e2[0].Seq, TS: e2[0].TS, Kind: attention.KindPlan, Text: "# VAT id per country\n\n1. add `vatIdOf(country)`\n2. one row per order carries it\n3. a test across two countries\n"}
		e2 = append(e2[:1], append([]attention.Entry{plan}, e2[1:]...)...)
	}
	return []store.Session{cc, oc}, map[string][]attention.Entry{"s-ax1": e1, "s-ax2": e2}, map[string][]store.Turn{"s-ax1": t1, "s-ax2": t2}
}

const taxExportPatch = `diff --git a/src/export/tax.ts b/src/export/tax.ts
--- a/src/export/tax.ts
+++ b/src/export/tax.ts
@@ -12,6 +12,9 @@ export function taxRow(order: Order) {
   return {
     order: order.id,
     tax: round(orderTax(order.items)),
+    vatId: vatIdOf(order.country),
   };
 }
diff --git a/test/export.test.ts b/test/export.test.ts
--- a/test/export.test.ts
+++ b/test/export.test.ts
@@ -30,3 +30,8 @@ describe("export", () => {
+  it("names the VAT id per country", () => {
+    const rows = exportTax([orderDE, orderAT]);
+    expect(rows.map((r) => r.vatId)).toEqual(["DE123", "ATU456"]);
+  });
`

// loadArchive adds archived workspaces to the gallery model after its
// active projects have loaded.
func (g *galleryConn) loadArchive() {
	tax := archivedWS("shop", "tax-export", "Export tax per order", archivedOn(12, 3, 18, 40), "kept")
	tax.Repos[0].PRNumber, tax.Repos[0].PRState = 63, "closed"
	g.archived["shop"] = []store.Workspace{tax,
		archivedWS("shop", "spike-x", "Try a faster cart", archivedOn(11, 28, 12, 0), "deleted"),
		archivedWS("shop", "coupon-limits", "Limit coupons per order", archivedOn(11, 26, 12, 0), "kept"),
		archivedWS("shop", "search-v1", "First search page", archivedOn(11, 20, 12, 0), "deleted"),
		archivedWS("shop", "checkout-v1", "Checkout page v1", archivedOn(11, 14, 12, 0), "deleted"),
		archivedWS("shop", "price-fix", "Fix rounded prices", archivedOn(11, 10, 12, 0), "kept"),
		archivedWS("shop", "cart-icons", "Cart icons", archivedOn(11, 2, 12, 0), "deleted"),
	}
	g.archived["blog"] = []store.Workspace{
		archivedWS("blog", "old-banner", "Old banner", archivedOn(12, 1, 12, 0), "deleted"),
		archivedWS("blog", "feed-v1", "First RSS feed", archivedOn(11, 12, 12, 0), "deleted"),
	}
	// The run counts D's block shows for the other archives marked beside it.
	for id, r := range map[string]struct {
		n   int
		day int
	}{"shop-arch-spike-x": {1, 27}, "shop-arch-coupon-limits": {3, 24}} {
		for i := range r.n {
			at := archivedOn(11, r.day+i%3, 10, 0)
			g.runs[id] = append(g.runs[id], store.Session{ID: fmt.Sprintf("%s-r%d", id, i), WorkspaceID: id, Harness: "claude", State: attention.Stopped, CreatedAt: at, EndedAt: at + 1800_000})
		}
	}
	runs, trs, turns := taxExportRuns(tax.ID)
	g.runs[tax.ID] = runs
	for id, es := range trs {
		g.transcripts[id] = es
	}
	for id, ts := range turns {
		g.turns[id] = ts
	}
	d := workspace.RepoDiff{Repo: "shop/site", Path: "~/dev/shop", Branch: "sulky/tax-export", Base: "main", MergeBase: "4be1c0d",
		Files: []string{"src/export/tax.ts", "test/export.test.ts"}, Patch: taxExportPatch}
	d.Hunks = withTurns(d.Patch, "s-ax2", []int64{turns["s-ax2"][0].Seq}, []int64{turns["s-ax2"][0].Seq})
	g.diffs[tax.ID] = []workspace.RepoDiff{d}

	// The workspace restored from it (restoredDay): its runs go on into
	// the archived one's.
	// Without a session (restoredFreshDay) it has the archived runs only.
	for i, r := range g.status.Rows {
		if r.Workspace.Ref() != "shop/tax-export" {
			continue
		}
		g.status.Rows[i].Workspace.RestoredFrom = tax.ID
		g.runs["shop/tax-export"] = runs
		if r.Session != nil {
			g.runs["shop/tax-export"] = append([]store.Session{*r.Session}, runs...)
		}
		g.restoredOf["shop/tax-export"] = []store.Workspace{tax}
	}
}

// archivedPage is workspace.list {archived}: a project's, newest first,
// before before, at most limit.
func (g *galleryConn) archivedPage(q api.WorkspaceListParams) []store.Workspace {
	out := []store.Workspace{}
	for _, w := range g.archived[q.Project] {
		if q.Before == 0 || w.ArchivedAt < q.Before {
			out = append(out, w)
		}
	}
	if n := cmp.Or(q.Limit, 50); len(out) > n {
		out = out[:n]
	}
	return out
}

// archiveChecks is workspace.archive_check as the daemon makes it: an
// active agent is a "stop" (OK with stop; mid-turn for a working one), an
// open approval or a handoff refuses; per worktree repo uncommitted changes (g.dirty;
// force passes them), a branch sulky did not make (kept), one that has
// not landed (with delete_branch).
func (g *galleryConn) archiveChecks(q api.WorkspaceArchiveParams) api.WorkspaceArchiveCheckResult {
	res := api.WorkspaceArchiveCheckResult{Checks: []api.ArchiveCheck{}}
	for _, r := range g.status.Rows {
		if r.Workspace.Ref() != q.Workspace {
			continue
		}
		if s := r.Session; s != nil && s.EndedAt == 0 {
			switch s.State {
			case attention.External:
				res.Checks = append(res.Checks, api.ArchiveCheck{Kind: "session", Reason: "session " + s.ID + " is handed off to your terminal – reclaim it first", Message: msg.New(msg.HandedOff, "session", s.ID)})
			case attention.NeedsApproval:
				res.Checks = append(res.Checks, api.ArchiveCheck{Kind: "session", Reason: "session " + s.ID + " waits for an approval – answer it first", Message: msg.New(msg.ApprovalOpen, "session", s.ID)})
			default:
				mid := slices.Contains([]string{attention.Starting, attention.Running, attention.Stalled, attention.RateLimited}, s.State)
				res.Checks = append(res.Checks, api.ArchiveCheck{Kind: "stop", OK: q.Stop, MidTurn: mid, Reason: fmt.Sprintf("session %s is active (%s)", s.ID, s.State)})
			}
		}
		for _, rp := range r.Workspace.Repos {
			if !rp.IsWorktree {
				continue
			}
			n := len(res.Checks)
			if g.dirty[q.Workspace] {
				res.Checks = append(res.Checks, api.ArchiveCheck{Repo: rp.RepoID, OK: q.Force, Kind: "changes", Reason: "uncommitted changes in " + rp.RepoID})
			}
			switch {
			case q.DeleteBranch && !rp.CreatedBranch:
				res.Checks = append(res.Checks, api.ArchiveCheck{Repo: rp.RepoID, OK: true, Kind: "branch_kept", Reason: rp.Branch + " (" + rp.RepoID + ") was not created by sulky: it stays"})
			case q.DeleteBranch && !rp.Landed:
				res.Checks = append(res.Checks, api.ArchiveCheck{Repo: rp.RepoID, OK: q.Force, Kind: "branch", Reason: rp.Branch + " (" + rp.RepoID + ") not merged into its base"})
			}
			if len(res.Checks) == n {
				res.Checks = append(res.Checks, api.ArchiveCheck{Repo: rp.RepoID, OK: true})
			}
		}
	}
	return res
}

// restore is workspace.restore: a name an active workspace has is refused
// with the next free one; a kept branch is continued, a deleted one
// starts again from its base.
func (g *galleryConn) restore(q api.WorkspaceRestoreParams) (api.WorkspaceRestoreResult, error) {
	var old store.Workspace
	for _, wss := range g.archived {
		for _, w := range wss {
			if w.ID == q.Workspace {
				old = w
			}
		}
	}
	if old.ID == "" {
		return api.WorkspaceRestoreResult{}, &api.Error{Code: api.CodeNotFound, Message: "workspace " + q.Workspace + " not found"}
	}
	name := cmp.Or(q.Name, old.Name)
	for _, r := range g.status.Rows {
		if r.Workspace.ProjectID == old.ProjectID && r.Workspace.Name == name {
			free := name + "-2"
			return api.WorkspaceRestoreResult{SuggestedName: free}, &api.Error{Code: acp.CodeInvalidParams,
				Message: fmt.Sprintf("workspace %s/%s exists: restore under another name (name), e.g. %s", old.ProjectID, name, free)}
		}
	}
	w := store.Workspace{ID: old.ProjectID + "-" + name, ProjectID: old.ProjectID, Name: name, Kind: old.Kind, Title: old.Title, RestoredFrom: old.ID, State: store.WSSettingUp}
	res := api.WorkspaceRestoreResult{Workspace: w, Repos: []api.RestoredRepo{}, Place: cmp.Or(q.Place, api.PlaceNew)}
	if q.Branch == "main" { // the default branch holds other work
		return api.WorkspaceRestoreResult{SuggestedBranch: "main-2"}, &api.Error{Code: acp.CodeInvalidParams,
			Message: "site: branch main exists and holds other work than the archived workspace's – choose another branch (branch), e.g. main-2"}
	}
	for _, r := range old.Repos {
		rr := api.RestoredRepo{Repo: r.RepoID, How: api.RestoreContinued, Branch: r.Branch, OldBranch: r.Branch, Base: r.Base, Note: "continues " + r.Branch}
		switch {
		case res.Place == api.PlaceDirect:
			rr = api.RestoredRepo{Repo: r.RepoID, How: api.RestoreDirect, OldBranch: r.Branch, Note: "works in the project folder; the archived work stays on " + r.Branch}
		case q.Branch != "" && q.Branch != r.Branch:
			rr.How, rr.Branch, rr.Note = api.RestoreBranched, q.Branch, "starts "+q.Branch+" at the archived commit: the work goes on there"
		case r.BranchState == "deleted":
			rr.How, rr.Branch, rr.Note = api.RestoreNew, "sulky/"+name, "branch "+r.Branch+" was deleted: starts sulky/"+name+" from "+r.Base
		}
		res.Repos = append(res.Repos, rr)
	}
	return res, nil
}

// openArchivedRow unfolds a project's archived line and selects the row
// of the archived workspace id, its pane loaded.
func openArchivedRow(t *testing.T, m *Model, project, id string) {
	t.Helper()
	drive(t, m, m.openArchived(project, id), 0)
	drive(t, m, m.afterSelection(), 0)
}

// pickArchHead selects a project's archived line.
func pickArchHead(m *Model, project string) {
	for i, it := range m.items {
		if it.archHead && it.projectID == project {
			m.sel = i
		}
	}
}

// restoredDay is conceptDay with “Export tax per order” restored as
// tax-export: a fresh Claude Code run, the archived runs before it.
func restoredDay() []projSpec {
	ps := conceptDay()
	s := named(sess("r9", "claude", "subscription", attention.Running, 12*time.Second, "⚙ Read src/export/tax.ts"), "Opus 5.5", time.Minute)
	repo := conceptRepo("shop", "tax-export", "sulky/tax-export", 4, 0, 0)
	repo.CreatedBranch = true
	ps[0].ws = append(ps[0].ws[:4], wsSpec{name: "tax-export", title: "Export tax per order", kind: "worktree", port: 10080,
		repos: []store.WorkspaceRepo{repo}, sess: s,
		transcript: []attention.Entry{
			{Seq: 1, Kind: kS, Text: "harness started (pid 5120)", TS: at(time.Minute)},
			{Seq: 2, Kind: kP, Text: "Pick this up again: the accountant wants the export per month.", TS: at(time.Minute)},
			{Seq: 3, Kind: kT, Text: "Read src/export/tax.ts", ToolCallID: "x1", ToolKind: "read", TS: at(12 * time.Second)},
		}}, ps[0].ws[4])
	return ps
}

// restoredFreshDay is restoredDay before its first agent: restored
// without a prompt, nothing ran in tax-export yet.
func restoredFreshDay() []projSpec {
	ps := restoredDay()
	ps[0].ws[4].sess, ps[0].ws[4].transcript = nil, nil
	return ps
}

// archiveDay is conceptDay where w has something to show: “Tax on
// discounted items” ended (its changes uncommitted, g.dirty), so the dry
// run asks for --force.
func archiveDay() []projSpec {
	ps := conceptDay()
	s := *ps[0].ws[2].sess
	s.State, s.EndedAt, s.StateSince = attention.Stopped, before(5*time.Minute), before(5*time.Minute)
	ps[0].ws[2].sess = &s
	return ps
}

// directIdleDay shows direct workspaces after one agent has finished.
func directIdleDay() []projSpec {
	ps := directDay()
	s := *ps[0].ws[0].sess
	s.State, s.EndedAt, s.StateSince = attention.Stopped, before(5*time.Minute), before(5*time.Minute)
	ps[0].ws[0].sess = &s
	return ps
}

// handoffDay is conceptDay with “New facet panel” handed off to the
// person's terminal.
func handoffDay() []projSpec {
	ps := conceptDay()
	s := *ps[0].ws[1].sess
	s.State = attention.External
	ps[0].ws[1].sess = &s
	return ps
}

// galleryOf is the staged daemon behind a test model.
func galleryOf(m *Model) *galleryConn {
	switch c := m.conn.(type) {
	case *galleryConn:
		return c
	case *recConn:
		return c.galleryConn
	case *countConn:
		return c.Conn.(*galleryConn)
	}
	return nil
}

func init() {
	arch := func(keys ...string) func(t *testing.T, m *Model) {
		return func(t *testing.T, m *Model) { openArchivedRow(t, m, "shop", archTaxID); key(t, m, keys...) }
	}
	w := func(ref string, dirty bool) func(t *testing.T, m *Model) {
		return func(t *testing.T, m *Model) {
			galleryOf(m).dirty[ref] = dirty
			pick(m, "board", ref)
			key(t, m, "w")
		}
	}
	// marked marks three workspaces of shop (“Tax on discounted items” with
	// uncommitted changes); w then asks for all of them.
	marked := func(ask bool) func(t *testing.T, m *Model) {
		return func(t *testing.T, m *Model) {
			galleryOf(m).dirty["shop/cart-tax"] = true
			for _, ref := range []string{"shop/facet-panel", "shop/cart-tax", "shop/coupon-api"} {
				pick(m, "board", ref)
				key(t, m, "M")
			}
			if ask {
				key(t, m, "w")
			}
		}
	}
	// markedArchives marks three archives of shop (board 106); ask opens
	// D's confirm, live adds a marked workspace for the footer that counts both.
	markedArchives := func(ask, live bool) func(t *testing.T, m *Model) {
		return func(t *testing.T, m *Model) {
			if live {
				pick(m, "board", "shop/facet-panel")
				key(t, m, "M")
				pick(m, "board", "shop/coupon-api")
				key(t, m, "M")
			}
			openArchivedRow(t, m, "shop", archTaxID)
			for _, id := range []string{archTaxID, "shop-arch-spike-x", "shop-arch-coupon-limits"} {
				if !live || id == archTaxID {
					markArch(t, m, id)
				}
			}
			if ask {
				key(t, m, "D")
			}
		}
	}
	scenes = append(scenes,
		scene{id: "archive-landed", group: "Archive", title: "w on a landed workspace: the dry run above the footer, the branch sulky deletes (board 105)", cols: 100, rows: 30,
			data: conceptDay, concept: true, archive: true, setup: w("shop/coupon-api", false)},
		scene{id: "archive-force", group: "Archive", title: "Something would be lost: the check says what, the question names --force", cols: 100, rows: 30,
			data: archiveDay, concept: true, archive: true, setup: w("shop/cart-tax", true)},
		scene{id: "archive-stop", group: "Archive", title: "w while the agent works: it stops mid-turn, a yellow !, the question says so (board 105)", cols: 100, rows: 30,
			data: conceptDay, concept: true, archive: true, setup: w("shop/cart-tax", false)},
		scene{id: "archive-waits", group: "Archive", title: "w while the agent waits for you: w stops it, the question stays archive?", cols: 100, rows: 30,
			data: conceptDay, concept: true, archive: true, setup: w("shop/facet-panel", false)},
		scene{id: "archive-refused", group: "Archive", title: "Refused while an approval waits: the reason and what clears it", cols: 100, rows: 30,
			data: conceptDay, concept: true, archive: true, setup: w("shop/round-tax", false)},
		scene{id: "archive-handoff", group: "Archive", title: "Refused while the agent is handed off to the terminal", cols: 100, rows: 30,
			data: handoffDay, concept: true, archive: true, setup: w("shop/facet-panel", false)},
		scene{id: "archive-main", group: "Archive", title: "w on your folder: the folders stay, the conversation is cleared", cols: 100, rows: 30,
			data: folderDay, concept: true, archive: true, setup: w("shop/main", false)},
		scene{id: "archive-marked", group: "Archive", title: "M marks workspaces (* in the accent); the footer counts them and w archives them", cols: 100, rows: 30,
			data: conceptDay, concept: true, archive: true, setup: marked(false)},
		scene{id: "archive-many", group: "Archive", title: "w with marks: one dry-run line per workspace, one question that counts what goes", cols: 100, rows: 30,
			data: conceptDay, concept: true, archive: true, setup: marked(true)},
		scene{id: "archive-marked-archives", group: "Archive", title: "M marks archived rows too (* in the accent); D then purges the marked ones (board 106)", cols: 100, rows: 30,
			data: conceptDay, concept: true, archive: true, setup: markedArchives(false, false)},
		scene{id: "archive-purge-many", group: "Archive", title: "D with marks: one line per archive, one question (board 106)", cols: 100, rows: 30,
			data: conceptDay, concept: true, archive: true, setup: markedArchives(true, false)},
		scene{id: "archive-marked-mixed", group: "Archive", title: "Marks on live and archived rows: the footer counts both, w and D each take their own (board 106)", cols: 100, rows: 30,
			data: conceptDay, concept: true, archive: true, setup: markedArchives(false, true)},
		scene{id: "archive-direct", group: "Archive", title: "A direct workspace: the folder stays", cols: 100, rows: 30,
			data: directIdleDay, concept: true, setup: w("shop/login", false)},
		scene{id: "archive-purge", group: "Archive", title: "D on an archive: purge only after confirmation (board 106)", cols: 100, rows: 30,
			data: conceptDay, concept: true, archive: true, setup: arch("D")},
		scene{id: "archived-folded", group: "Archive", title: "Every open project ends with a dim archived line; space or enter unfolds it (board 106)", cols: 100, rows: 30,
			data: conceptDay, concept: true, archive: true, setup: func(t *testing.T, m *Model) { pickArchHead(m, "shop") }},
		scene{id: "archived-pane", group: "Archive", title: "An archived workspace: its pane is read only – every run, d diff, R restore", cols: 100, rows: 30,
			data: conceptDay, concept: true, archive: true, setup: arch()},
		scene{id: "archived-pane-wide", group: "Archive", title: "The archived pane at 160 × 44: both runs from the first, the archive's divider", cols: 160, rows: 44,
			data: conceptDay, concept: true, archive: true, setup: arch()},
		scene{id: "archived-diff", group: "Archive", title: "d on an archived workspace: its last run's turns, no branch row", cols: 120, rows: 26,
			data: conceptDay, concept: true, archive: true, setup: arch("d")},
		scene{id: "archived-restore", group: "Archive", title: "R asks once, naming the branch each repo continues", cols: 100, rows: 30,
			data: conceptDay, concept: true, archive: true, setup: arch("R")},
		scene{id: "archived-restore-prompt", group: "Archive", title: "p in R's confirm: a first prompt for the fresh agent", cols: 100, rows: 30,
			data: conceptDay, concept: true, archive: true, setup: arch("R", "p")},
		scene{id: "archived-restore-taken", group: "Archive", title: "The name is taken: a small form with the next free name", cols: 100, rows: 30,
			data: restoredDay, concept: true, archive: true, setup: func(t *testing.T, m *Model) {
				openArchivedRow(t, m, "shop", archTaxID)
				key(t, m, "R")
			}},
		scene{id: "archived-restored", group: "Archive", title: "Restored: the old runs above the divider, the new agent below", cols: 120, rows: 40,
			data: restoredDay, concept: true, archive: true, setup: func(t *testing.T, m *Model) {
				pick(m, "board", "shop/tax-export")
			}},
		scene{id: "archived-restored-fresh", group: "Archive", title: "Restored without a prompt: the old runs above the divider before any agent runs", cols: 120, rows: 40,
			data: restoredFreshDay, concept: true, archive: true, setup: func(t *testing.T, m *Model) {
				pick(m, "board", "shop/tax-export")
			}},
	)
}
