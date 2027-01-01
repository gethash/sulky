package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/store"
)

func TestArchivedEndUnknown(t *testing.T) {
	w := store.Workspace{Repos: []store.WorkspaceRepo{
		{IsWorktree: true, BranchState: "unknown"},
		{IsWorktree: true, BranchState: "kept"},
	}}
	if got := archivedEnd(w, time.Now()); !strings.HasSuffix(got, "branches kept and unknown") {
		t.Fatal(got)
	}
	r := &restoreState{repos: []api.RestoredRepo{{Repo: "site", How: api.RestoreDirect, OldBranch: "sulky/x", OldBranchUnknown: true}}}
	if got := restoreRepos(r); !strings.Contains(got, "could not check branch sulky/x") {
		t.Fatal(got)
	}
}

// archiveModel builds an archive view with the supplied projects and
// terminal dimensions.
func archiveModel(t *testing.T, ps []projSpec, w, h int) (*Model, *recConn) {
	t.Helper()
	g := &galleryConn{events: make(chan api.Event)}
	if ps == nil {
		ps = conceptDay()
	}
	g.load(ps)
	g.loadConcept()
	g.loadArchive()
	r := &recConn{galleryConn: g}
	m := newTestModel(func() (Conn, error) { return r, nil })
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	drive(t, m, m.Init(), 0)
	return m, r
}

// Each open project ends with its archived line, folded; space unfolds
// it into dim rows, newest first, and folds it again from a row; a folded
// project hides it.
func TestArchivedLine(t *testing.T) {
	m, r := archiveModel(t, nil, 140, 50)
	if p := r.find(api.MWorkspaceList); len(p) < 3 || !strings.Contains(strings.Join(p, " "), `{"project":"shop","archived":true,"limit":50}`) {
		t.Fatalf("archived lists asked %v", p)
	}
	v := plain(m)
	if !strings.Contains(v, "► archived · 7") || !strings.Contains(v, "► archived · 2") || strings.Contains(v, "Export tax per order") {
		t.Fatalf("folded archived lines:\n%s", v)
	}
	calls := len(r.find(api.MWorkspaceList))
	drive(t, m, m.fetchSnapshot(), 0) // nothing archived or restored since: not asked again
	if len(r.find(api.MWorkspaceList)) != calls {
		t.Fatal("an unchanged project's archived list was asked for again")
	}

	pickArchHead(m, "shop")
	if !strings.Contains(m.footer(), "space unfold") || !strings.Contains(plain(m), "7 archived in shop · space or enter shows them") {
		t.Fatalf("archived line selected:\n%s\nfooter %q", plain(m), m.footer())
	}
	key(t, m, "space")
	v = plain(m)
	if !strings.Contains(v, "▼ archived · 7") || !strings.Contains(v, "Export tax per order        Dec 3") || !strings.Contains(v, "Cart icons                  Nov 2") {
		t.Fatalf("unfolded:\n%s", v)
	}
	if strings.Index(v, "Export tax per order") > strings.Index(v, "Cart icons") {
		t.Fatal("archived rows are not newest first")
	}
	key(t, m, "j")
	if it, _ := m.selectedAny(); !it.archived || it.wsID != archTaxID {
		t.Fatalf("j from the archived line: %+v", it)
	}
	key(t, m, "space")
	if it, _ := m.selectedAny(); !it.archHead || strings.Contains(plain(m), "Cart icons") {
		t.Fatalf("space on a row folds the archived workspaces back to their line: %+v", it)
	}
	key(t, m, "enter")
	if !m.archOpen["shop"] || m.view != viewOverview {
		t.Fatal("enter on the archived line unfolds it")
	}
	pickHeader(m, "shop")
	key(t, m, "space")
	if strings.Contains(plain(m), "archived · 7") {
		t.Fatal("a folded project still shows its archived line")
	}
}

// An archived row's pane is read only: every run from the first behind its
// divider, the archive's own at the end; keys that would change it say so;
// pgup scrolls; d shows its last run's turns without a branch row.
func TestArchivedPane(t *testing.T) {
	m, r := archiveModel(t, nil, 160, 60)
	openArchivedRow(t, m, "shop", archTaxID)
	v := plain(m)
	for _, want := range []string{"Export tax per order  archived Dec 3", "sulky/tax-export kept · PR #63 closed · 2 runs · OpenCode, Claude Code",
		"d diff · R restore · D purge   read only", "OpenCode · Sonnet 5.5 · Dec 2 10:12", "restarted · Claude Code · Dec 3 09:40",
		"archived Dec 3 18:40 · branch kept", "Each row carries the VAT id"} {
		if !strings.Contains(v, want) {
			t.Fatalf("archived pane misses %q:\n%s", want, v)
		}
	}
	if p := r.find(api.MWorkspaceSessions); !strings.Contains(p[len(p)-1], `"workspace":"`+archTaxID+`"`) {
		t.Fatalf("runs asked by %v", p)
	}
	for _, k := range []string{"p", "s", "C", "P", "w", "e"} {
		key(t, m, k)
		if !strings.HasPrefix(m.flash, "archived – read only") || m.mode != inputNone {
			t.Fatalf("%s on an archived row: %q mode %v", k, m.flash, m.mode)
		}
	}
	if len(r.find(api.MWorkspaceArchive))+len(r.find(api.MSessionStart))+len(r.find(api.MWorkspaceCommitCheck)) != 0 {
		t.Fatal("a key reached the daemon for an archived workspace")
	}

	small, _ := archiveModel(t, nil, 140, 24)
	openArchivedRow(t, small, "shop", archTaxID)
	if strings.Contains(plain(small), "OpenCode · Sonnet 5.5") {
		t.Fatalf("the short pane should start at the end:\n%s", plain(small))
	}
	key(t, small, "pgup", "pgup", "pgup")
	if !strings.Contains(plain(small), "OpenCode · Sonnet 5.5 · Dec 2 10:12") {
		t.Fatalf("pgup did not reach the first run:\n%s", plain(small))
	}
	key(t, small, "pgdown", "pgdown", "pgdown")
	if !strings.Contains(plain(small), "archived Dec 3 18:40") {
		t.Fatalf("pgdown did not come back to the end:\n%s", plain(small))
	}

	key(t, m, "d")
	if m.view != viewDiff || m.diffRail == nil {
		t.Fatalf("d on an archived row: view %v flash %q", m.view, m.flash)
	}
	for _, row := range m.diffRail.rows {
		if row.scope == api.DiffBase {
			t.Fatal("an archived workspace's rail has a branch row")
		}
	}
	if p := r.find(api.MWorkspaceDiff); len(p) != 1 || !strings.Contains(p[0], `"workspace":"`+archTaxID+`"`) || !strings.Contains(p[0], `"scope":"session"`) {
		t.Fatalf("diff asked %v", p)
	}
	if !strings.Contains(plain(m), "diff Export tax per order (archived) · all turns") {
		t.Fatalf("diff:\n%s", plain(m))
	}
}

// R asks once with the dry run's branches; e changes the name, p adds a
// first prompt, enter restores and selects the new workspace. A name an
// active workspace holds opens the small form with the next free one.
func TestRestore(t *testing.T) {
	m, r := archiveModel(t, nil, 140, 40)
	openArchivedRow(t, m, "shop", archTaxID)
	key(t, m, "R")
	foot := ansi.Strip(m.footer())
	if m.mode != inputRestore || !strings.Contains(foot, "restore Export tax per order as tax-export?") || !strings.Contains(foot, "site: continue sulky/tax-export · the earlier runs stay above a divider") ||
		!strings.Contains(foot, "enter restore   e name · b branch · tab place · p prompt · esc cancel") ||
		!strings.Contains(foot, "place ‹ new branch ›  branch the archived one's") {
		t.Fatalf("R's confirm:\n%s", foot)
	}
	if p := r.find(api.MWorkspaceRestore); len(p) != 1 || !strings.Contains(p[0], `"dry_run":true`) {
		t.Fatalf("dry run %v", p)
	}
	key(t, m, "esc")
	if m.mode != inputNone || len(r.find(api.MWorkspaceRestore)) != 1 {
		t.Fatal("esc restored")
	}

	key(t, m, "R", "e")
	if m.input.Value() != "tax-export" {
		t.Fatalf("e: name %q", m.input.Value())
	}
	for range "tax-export" {
		key(t, m, "backspace")
	}
	typeText(m, "tax-month")
	key(t, m, "enter")
	if p := r.find(api.MWorkspaceRestore); len(p) != 3 || !strings.Contains(p[2], `"name":"tax-month"`) || strings.Contains(p[2], "dry_run") {
		t.Fatalf("restore %v", p)
	}
	if !strings.HasPrefix(m.flash, "restored Export tax per order as tax-month") || m.mode != inputNone {
		t.Fatalf("flash %q mode %v", m.flash, m.mode)
	}

	key(t, m, "R", "p")
	typeText(m, "Per month, please.")
	key(t, m, "enter")
	if p := r.find(api.MWorkspaceRestore); !strings.Contains(p[len(p)-1], `"prompt":"Per month, please."`) {
		t.Fatalf("restore with a prompt %v", p)
	}

	// restoredDay has an active tax-export: the name is taken.
	m, r = archiveModel(t, restoredDay(), 140, 40)
	openArchivedRow(t, m, "shop", archTaxID)
	key(t, m, "R")
	foot = ansi.Strip(m.footer())
	if m.restore == nil || m.restore.editing != "name" || m.input.Value() != "tax-export-2" || !strings.Contains(foot, "the name tax-export is taken by an active workspace") {
		t.Fatalf("taken name:\n%s", foot)
	}
	key(t, m, "enter")
	if p := r.find(api.MWorkspaceRestore); !strings.Contains(p[len(p)-1], `"name":"tax-export-2"`) || strings.Contains(p[len(p)-1], "dry_run") {
		t.Fatalf("restore under the free name %v", p)
	}
}

// R's place and branch: tab moves the place (direct shows that the work
// stays on its branch), b types the branch and enter shows the dry run
// for it before a second enter restores; a branch that holds other work
// opens the field again with a free one.
func TestRestorePlaceAndBranch(t *testing.T) {
	m, r := archiveModel(t, nil, 140, 40)
	openArchivedRow(t, m, "shop", archTaxID)
	key(t, m, "R", "tab") // new → branch, which asks for it
	if m.restore == nil || m.restore.place != api.PlaceBranch || m.restore.editing != "branch" {
		t.Fatalf("tab to place branch: %+v", m.restore)
	}
	key(t, m, "enter")      // no branch: back to a new one
	key(t, m, "tab", "tab") // on past the branch field to direct
	foot := ansi.Strip(m.footer())
	if m.restore.place != api.PlaceDirect || !strings.Contains(foot, "place ‹ direct in the project folder ›") ||
		!strings.Contains(foot, "site: the project folder – the work stays on sulky/tax-export") {
		t.Fatalf("direct:\n%s", foot)
	}
	if p := r.find(api.MWorkspaceRestore); !strings.Contains(p[len(p)-1], `"place":"direct"`) || !strings.Contains(p[len(p)-1], `"dry_run":true`) {
		t.Fatalf("direct's dry run %v", p)
	}

	key(t, m, "tab", "b")
	typeText(m, "tax-redo")
	key(t, m, "enter")
	foot = ansi.Strip(m.footer())
	if m.restore.branch != "tax-redo" || m.restore.place != api.PlaceNew || !strings.Contains(foot, "site: tax-redo new at the archived commit") ||
		!strings.Contains(foot, "branch tax-redo") {
		t.Fatalf("a chosen branch:\n%s", foot)
	}
	n := len(r.find(api.MWorkspaceRestore))
	key(t, m, "enter")
	if p := r.find(api.MWorkspaceRestore); len(p) != n+1 || !strings.Contains(p[n], `"branch":"tax-redo"`) || !strings.Contains(p[n], `"place":"new"`) || strings.Contains(p[n], "dry_run") {
		t.Fatalf("restore onto the chosen branch %v", p)
	}

	// A branch with other work: the field again, with a free one.
	key(t, m, "R", "b")
	typeText(m, "main")
	key(t, m, "enter")
	foot = ansi.Strip(m.footer())
	if m.restore == nil || m.restore.editing != "branch" || m.input.Value() != "main-2" || !strings.Contains(foot, "branch main holds other work – take another:") {
		t.Fatalf("a branch with other work:\n%s", foot)
	}
}

// A dry run's answer that arrives after tab moved on, or after esc closed
// the form, does not bring its place or the form back.
func TestRestoreLateDryRun(t *testing.T) {
	m, _ := archiveModel(t, nil, 140, 40)
	openArchivedRow(t, m, "shop", archTaxID)
	key(t, m, "R")
	late := m.replanRestore(m.restore)() // asked with place new
	key(t, m, "tab", "tab")              // branch, then on past its field to direct
	m.updateArchive(late)
	if m.restore == nil || m.restore.place != api.PlaceDirect {
		t.Fatalf("an overtaken dry run took the place back: %+v", m.restore)
	}
	late = m.replanRestore(m.restore)()
	key(t, m, "esc")
	m.updateArchive(late)
	if m.restore != nil || m.mode == inputRestore {
		t.Fatalf("a dry run reopened the cancelled form: %+v", m.restore)
	}
}

// A restored workspace's pane shows the archived runs above the
// "restored from archive" divider, its own run below.
func TestRestoredDivider(t *testing.T) {
	m, _ := archiveModel(t, restoredDay(), 160, 50)
	pick(m, "board", "shop/tax-export")
	drive(t, m, m.afterSelection(), 0)
	v := plain(m)
	div, own, old := strings.Index(v, "restored from archive · archived Dec 3"), strings.Index(v, "Pick this up again"), strings.Index(v, "Each row carries the VAT id")
	if div < 0 || own < div || old > div || old < 0 {
		t.Fatalf("restored divider:\n%s", v)
	}
}

// Restored without a prompt, before its first agent: the pane loads the
// archive's runs by the workspace (no session to hang them on) and shows
// them down to the "restored from archive" divider; a workspace that was
// not restored loads nothing; once a session appears it loads them anew
// as the runs before it.
func TestRestoredWithoutAgent(t *testing.T) {
	m, r := archiveModel(t, restoredFreshDay(), 160, 50)
	pick(m, "board", "shop/tax-export")
	drive(t, m, m.afterSelection(), 0)
	it, _ := m.selected()
	if it.session != nil || historyKey(it) != "ws:"+it.wsID {
		t.Fatalf("history key %q (session %v)", historyKey(it), it.session)
	}
	asked := func() []string {
		var out []string
		for _, p := range r.find(api.MWorkspaceSessions) {
			if strings.Contains(p, `"workspace":"shop/tax-export"`) {
				out = append(out, p)
			}
		}
		return out
	}
	if p := asked(); len(p) != 1 || strings.Contains(p[0], "before") {
		t.Fatalf("workspace.sessions %v", p)
	}
	v := plain(m)
	div, old, first := strings.Index(v, "restored from archive · archived Dec 3"), strings.Index(v, "Each row carries the VAT id"), strings.Index(v, "Find where the accountant's export is built")
	if div < 0 || old < 0 || first < 0 || old > div || first > old || !strings.Contains(v, "restarted · Claude Code") {
		t.Fatalf("restored without an agent:\n%s", v)
	}
	drive(t, m, m.afterSelection(), 0)
	if p := asked(); len(p) != 1 {
		t.Fatalf("loaded again: %v", p)
	}

	// Its first agent: the session's key, loaded again; the workspace's
	// runs give way to the session's.
	s := store.Session{ID: "r9", WorkspaceID: it.wsID, Harness: "claude", CreatedAt: time.Now().UnixMilli()}
	live := it
	live.session = &s
	if historyKey(live) != "r9" || m.loadHistory(live) == nil || m.restoredRuns(live) != nil {
		t.Fatalf("a session's history after the restored one: key %q", historyKey(live))
	}

	// Not restored, or not a workspace's pane: nothing to load.
	for _, other := range []item{{wsID: "w", ws: store.Workspace{ID: "w"}}, {header: true, ws: store.Workspace{RestoredFrom: "x"}},
		{archived: true, wsID: "a", ws: store.Workspace{ID: "a", RestoredFrom: "x"}}, {setup: true, wsID: "b", ws: store.Workspace{ID: "b", RestoredFrom: "x"}}} {
		if historyKey(other) != "" || m.loadHistory(other) != nil || m.restoredRuns(other) != nil {
			t.Fatalf("history for %+v", other)
		}
	}

	// More archived runs than a pane loads: the newest maxEarlierRuns.
	runs := r.runs["shop/tax-export"]
	extra := store.Session{ID: "s-ax0", WorkspaceID: archTaxID, Harness: "claude", CreatedAt: runs[len(runs)-1].CreatedAt - 1000}
	r.runs["shop/tax-export"] = append(runs, extra)
	msg := m.loadHistory(item{ref: "shop/tax-export", wsID: "fresh", ws: store.Workspace{ID: "fresh", RestoredFrom: archTaxID}})().(historyMsg)
	if len(msg.hist.runs) != maxEarlierRuns || msg.hist.complete || msg.hist.runs[0].sess.ID != "s-ax1" {
		t.Fatalf("capped history: %+v", msg.hist)
	}
}

// w on a workspace with uncommitted changes asks again with --force and
// keeps its branch; on a direct one the folder stays.
func TestArchiveForceAndDirect(t *testing.T) {
	m, r := archiveModel(t, archiveDay(), 140, 40)
	r.dirty["shop/cart-tax"] = true
	pick(m, "board", "shop/cart-tax")
	key(t, m, "w")
	foot := ansi.Strip(m.footer())
	if !strings.Contains(foot, "! site: uncommitted changes – archiving discards them") || !strings.Contains(foot, "archive anyway (--force)?") || !strings.Contains(foot, "y archive --force   esc cancel · enter does not confirm") {
		t.Fatalf("w with changes:\n%s", foot)
	}
	key(t, m, "y")
	if p := r.find(api.MWorkspaceArchive); len(p) != 1 || !strings.Contains(p[0], `"force":true`) || strings.Contains(p[0], "delete_branch") {
		t.Fatalf("archive %v", p)
	}

	m, r = archiveModel(t, directIdleDay(), 140, 40)
	pick(m, "board", "shop/login")
	key(t, m, "w")
	if foot := ansi.Strip(m.footer()); !strings.Contains(foot, "the folder and its branch stay as they are") || !strings.Contains(foot, "y/enter archive   esc cancel") {
		t.Fatalf("w on a direct workspace:\n%s", foot)
	}
	key(t, m, "y")
	if p := r.find(api.MWorkspaceArchive); len(p) != 1 || strings.Contains(p[0], "force") || strings.Contains(p[0], "delete_branch") {
		t.Fatalf("archive %v", p)
	}
}

func TestPurgeArchive(t *testing.T) {
	m, r := archiveModel(t, nil, 100, 30)
	openArchivedRow(t, m, "shop", archTaxID)
	key(t, m, "D")
	footer := ansi.Strip(m.footer())
	if !strings.Contains(footer, "y purge   esc cancel · enter does not confirm") || !strings.Contains(footer, "Branches and their commits stay") {
		t.Fatalf("purge confirmation: %s", footer)
	}
	key(t, m, "enter")
	if len(r.find(api.MWorkspacePurge)) != 0 {
		t.Fatal("Enter confirmed a purge")
	}
	key(t, m, "D", "y")
	calls := r.find(api.MWorkspacePurge)
	if len(calls) != 1 || !strings.Contains(calls[0], `"workspace":"`+archTaxID+`"`) || !strings.Contains(calls[0], `"confirm":true`) {
		t.Fatalf("purge calls %v", calls)
	}
	if _, found := m.archivedItem(archTaxID); found {
		t.Fatal("purged workspace still in the tree")
	}
}

// A dry run that lands while another input is open must not hijack it: the
// confirmation is dropped with a flash, the composer keeps its text, and the
// next y types into the composer instead of confirming an archive.
func TestLateArchiveCheckKeepsComposer(t *testing.T) {
	m, r := archiveModel(t, archiveDay(), 140, 40)
	pick(m, "board", "shop/cart-tax")
	it, ok := m.selectedAny()
	if !ok {
		t.Fatal("nothing selected")
	}
	cmd := m.archiveKey(it) // the dry run, held until the composer is open
	landed := cmd()
	am, ok := landed.(archiveCheckMsg)
	if !ok {
		t.Fatalf("dry run returned %T", landed)
	}
	key(t, m, "p")
	typeText(m, "draft text")
	if !m.composing() {
		t.Fatalf("composer not open: mode %v", m.mode)
	}
	_, next := m.Update(am) // the check lands while the person types
	drive(t, m, next, 0)
	if m.mode == inputConfirm || !m.composing() {
		t.Fatalf("the late check hijacked the composer: mode %v", m.mode)
	}
	if !strings.Contains(m.flash, "press w again") {
		t.Fatalf("flash %q", m.flash)
	}
	key(t, m, "y")
	if len(r.find(api.MWorkspaceArchive)) != 0 {
		t.Fatal("the late check issued an archive")
	}
	if !m.composing() || !strings.Contains(m.ta.Value(), "draft text") {
		t.Fatalf("composer lost: mode %v text %q", m.mode, m.ta.Value())
	}
}

// A force-archive confirmation is y only: enter cancels it without archiving,
// y archives with --force.
func TestForceArchiveIsYOnly(t *testing.T) {
	m, r := archiveModel(t, archiveDay(), 140, 40)
	r.dirty["shop/cart-tax"] = true
	pick(m, "board", "shop/cart-tax")
	key(t, m, "w")
	if m.mode != inputConfirm || !m.confirmYesOnly {
		t.Fatalf("force confirmation not y only: mode %v yesOnly %v", m.mode, m.confirmYesOnly)
	}
	key(t, m, "enter")
	if len(r.find(api.MWorkspaceArchive)) != 0 {
		t.Fatal("enter confirmed a force-archive")
	}
	if m.mode != inputNone {
		t.Fatalf("enter should cancel the confirmation: mode %v", m.mode)
	}
	key(t, m, "w", "y")
	if p := r.find(api.MWorkspaceArchive); len(p) != 1 || !strings.Contains(p[0], `"force":true`) {
		t.Fatalf("archive %v", p)
	}
}

// A plain archive confirmation still takes enter.
func TestArchiveEnterStillConfirms(t *testing.T) {
	m, r := archiveModel(t, directIdleDay(), 140, 40)
	pick(m, "board", "shop/login")
	key(t, m, "w")
	if m.mode != inputConfirm || m.confirmYesOnly {
		t.Fatalf("plain confirmation should not be y only: mode %v yesOnly %v", m.mode, m.confirmYesOnly)
	}
	key(t, m, "enter")
	if p := r.find(api.MWorkspaceArchive); len(p) != 1 || strings.Contains(p[0], "force") {
		t.Fatalf("archive %v", p)
	}
}
