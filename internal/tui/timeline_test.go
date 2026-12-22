package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/bus"
)

// The Timeline draws board 923 E: its head, the uncommitted state on top,
// edits (□) and commits (●) in two lines each, a rename's old path, the
// line ending at the file's first entry; below 100 columns one line per
// entry; a file without history says so.
func TestTimelineLooksLikeTheBoard(t *testing.T) {
	side := func(id string) []string {
		var out []string
		for _, l := range histLines(sceneView(t, id)) {
			if r := []rune(l); len(r) > 40 && r[40] == '│' {
				l = string(r[:40])
			}
			out = append(out, strings.TrimRight(l, " "))
		}
		return out
	}
	for id, want := range map[string][]string{
		"diff-timeline": {
			"diff Round tax per order · timeline · src/cart/tax.ts · turn 4 against the previous entry",
			"Timeline · src/cart/tax.ts      l closes",
			"◌ Uncommitted · tax.ts            +12 −3",
			"□ Edited in turn 7                   14m",
			"│ ·Round tax per order·Claude",
			"□ Edited in turn 4                    1h",
			"● Fix rounding of zero-rated items    3d",
			"│ ·Tax on discounted items·Clau… 6d1c0ab",
			"│ Mara Lind                      5a02c3e",
			"● Move tax code into src/cart         9d",
			"  Mara Lind · was src/tax.ts     c41be77",
			"j/k row · enter diff with previous · y copy hash · t turn · l/esc close",
		},
		"diff-timeline-empty": {
			"Timeline · src/cart/tax.ts      l closes",
			"no history yet",
		},
	} {
		lines := side(id)
		for _, w := range want {
			if !hasLine(lines, w) {
				t.Errorf("%s lacks %q:\n%s", id, w, strings.Join(lines, "\n"))
			}
		}
	}
	screen := sceneView(t, "diff-timeline")
	for _, w := range []string{"■ turn 4 · Edited in turn 4 · Round tax per order · Claude", "against the previous entry · src/cart/tax.ts", "+  return item.price * rate;", "› src/cart/tax.ts"} {
		if !strings.Contains(screen, w) {
			t.Errorf("diff-timeline lacks %q:\n%s", w, screen)
		}
	}
	narrow := histLines(sceneView(t, "diff-timeline-80"))
	for _, w := range []string{
		"Timeline · src/cart/tax.ts                                              l closes",
		"□ Edited in turn 7                 ·Round tax per order·Claude               14m",
		"● Move tax code into src/cart      Mara Lind · was src/tax.ts   c41be77       9d",
	} {
		if !hasLine(narrow, w) {
			t.Errorf("diff-timeline-80 lacks %q:\n%s", w, strings.Join(narrow, "\n"))
		}
	}
}

func timelineModel(t *testing.T, cols int) (*Model, *callLog) {
	t.Helper()
	g := &galleryConn{events: make(chan api.Event)}
	g.load(rewindDay())
	g.loadConcept()
	c := &callLog{galleryConn: g}
	m := newTestModel(func() (Conn, error) { return c, nil })
	m.Update(tea.WindowSizeMsg{Width: cols, Height: 34})
	drive(t, m, m.Init(), 0)
	pick(m, "inbox", "shop/round-tax")
	key(t, m, "d", "l")
	if m.tl == nil || !m.tl.loaded {
		t.Fatalf("l did not open the Timeline: %+v", m.tl)
	}
	return m, c
}

// l opens the current file's Timeline with the lease, enter asks for the
// entry's diff against the previous one (a turn's, a commit's with the
// entry's path, the uncommitted state's), y copies a commit's hash, ]
// follows the next file, late answers are dropped, refs and a recorded
// turn reload once, h hands the slot and the lease to History and l
// closes, giving the lease back.
func TestTimelineKeysAndData(t *testing.T) {
	m, c := timelineModel(t, 120)
	tl := m.tl
	var w api.WorkspaceWatchParams
	if !c.last(api.MWorkspaceWatch, &w) || !w.On || w.Workspace != "shop/round-tax" {
		t.Fatalf("no lease taken: %+v", w)
	}
	var q api.WorkspaceFileHistoryParams
	if !c.last(api.MWorkspaceFileHistory, &q) || q.Workspace != "shop/round-tax" || q.Repo != "shop/site" || q.Path != "src/cart/tax.ts" || q.Limit != tlPage {
		t.Fatalf("asked %+v", q)
	}
	if tl.sel != "e:r1:7:src/cart/tax.ts" || tl.wt == nil || tl.wt.add != 12 || len(tl.data.Entries) != 5 {
		t.Fatalf("opened on %q, uncommitted %+v, %d entries", tl.sel, tl.wt, len(tl.data.Entries))
	}

	// enter on an edit: its turn's diff of the file.
	key(t, m, "enter")
	var d api.WorkspaceDiffParams
	turns := c.turns["r1"]
	if !c.last(api.MWorkspaceDiff, &d) || d.Scope != api.DiffTurn || d.Turn != turns[6].Seq || d.Session != "r1" || d.Path != "src/cart/tax.ts" || d.Repo != "shop/site" || !d.Patch {
		t.Fatalf("an edit's diff asked as %+v", d)
	}
	if tl.pane == nil || !strings.Contains(m.render(), "timeline · src/cart/tax.ts · turn 7 against the previous entry") {
		t.Fatalf("no diff at the right:\n%s", m.render())
	}
	// y on an edit: there is no hash.
	key(t, m, "y")
	if !strings.Contains(m.flash, "pick a commit") {
		t.Fatalf("y on an edit: %q", m.flash)
	}
	// The renamed commit: its diff with the path it has there.
	key(t, m, "j", "j", "j", "j", "enter")
	if !c.last(api.MWorkspaceDiff, &d) || d.Scope != api.DiffCommit || d.Commit != fullSHA("c41be77") || d.Path != "src/cart/tax.ts" || tl.pane == nil {
		t.Fatalf("a commit's diff asked as %+v", d)
	}
	if !strings.Contains(m.render(), "against its parent · src/cart/tax.ts, renamed from src/tax.ts") {
		t.Fatalf("the rename's head:\n%s", m.render())
	}
	key(t, m, "y")
	if !strings.Contains(m.flash, fullSHA("c41be77")) {
		t.Fatalf("y: %q", m.flash)
	}
	// The uncommitted state against the last commit.
	for range 6 {
		key(t, m, "k")
	}
	key(t, m, "enter")
	if tl.sel != "wt" || !c.last(api.MWorkspaceDiff, &d) || d.Scope != api.DiffUncommitted || d.Path != "src/cart/tax.ts" || !d.Patch {
		t.Fatalf("the uncommitted diff asked as %+v (sel %q)", d, tl.sel)
	}

	// A late answer for an older load changes nothing.
	m.Update(tlMsg{t: tl, gen: tl.gen - 1, res: api.FileHistory{Entries: []api.FileHistoryEntry{}}})
	if len(tl.data.Entries) != 5 {
		t.Fatal("a late answer was taken")
	}

	// The refs moved, a turn was recorded: one reload each burst;
	// another workspace's do not count.
	before := c.count(api.MWorkspaceFileHistory)
	drive(t, m, m.tlOnEvent(api.Event{Type: bus.SessionHistory, WorkspaceID: "shop-checkout-v2"}), 0)
	ev := api.Event{Type: bus.WorkspaceChanged, WorkspaceID: "shop-round-tax", Data: map[string]any{"refs": "shop/round-tax"}}
	first := m.tlOnEvent(ev)
	if again := m.tlOnEvent(api.Event{Type: bus.SessionHistory, WorkspaceID: "shop-round-tax"}); again != nil {
		t.Fatal("a second event of the burst queued another reload")
	}
	drive(t, m, first, 0)
	if c.count(api.MWorkspaceFileHistory) != before+1 || tl.sel != "wt" {
		t.Fatalf("reload: %d calls, selection %q", c.count(api.MWorkspaceFileHistory)-before, tl.sel)
	}

	// ] goes to the next file: the Timeline follows it.
	key(t, m, "]")
	if m.tl != tl || tl.path != "src/cart/total.ts" || !c.last(api.MWorkspaceFileHistory, &q) || q.Path != "src/cart/total.ts" || len(tl.data.Entries) != 1 || tl.pane != nil {
		t.Fatalf("]: path %q, asked %+v, %d entries", tl.path, q, len(tl.data.Entries))
	}

	// h: History takes the slot and keeps the lease; l back, l closes.
	watches := c.count(api.MWorkspaceWatch)
	key(t, m, "h")
	if m.tl != nil || m.hist == nil || !c.last(api.MWorkspaceWatch, &w) || !w.On {
		t.Fatalf("h: timeline %v, history %v, lease %+v", m.tl, m.hist, w)
	}
	key(t, m, "l")
	if m.hist != nil || m.tl == nil || !c.last(api.MWorkspaceWatch, &w) || !w.On || c.count(api.MWorkspaceWatch) != watches+2 {
		t.Fatalf("l from History: history %v, timeline %v, lease %+v", m.hist, m.tl, w)
	}
	key(t, m, "l")
	if m.tl != nil || m.view != viewDiff || !c.last(api.MWorkspaceWatch, &w) || w.On {
		t.Fatalf("l: timeline %v, view %v, lease %+v", m.tl, m.view, w)
	}
	if m.diffRail == nil || !strings.Contains(m.render(), "Turns") {
		t.Fatal("the turn rail did not come back")
	}
}

// t goes to the turn of the selected edit; the load in flight is cancelled
// when the file changes.
func TestTimelineTurnAndCancel(t *testing.T) {
	m, c := timelineModel(t, 120)
	key(t, m, "t")
	it, ok := m.selected()
	if m.view != viewOverview || m.tl != nil || !ok || it.ref != "shop/round-tax" || !strings.Contains(m.flash, "turn 7") {
		t.Fatalf("t: view %v, row %q, flash %q", m.view, it.ref, m.flash)
	}
	var w api.WorkspaceWatchParams
	if !c.last(api.MWorkspaceWatch, &w) || w.On {
		t.Fatal("leaving through t kept the lease")
	}

	m, _ = timelineModel(t, 120)
	tl := m.tl
	load := m.loadTimeline(tl, false) // in flight, not run yet
	called := false
	inFlight := tl.cancel
	tl.cancel = func() { called = true; inFlight() }
	key(t, m, "]")
	if !called {
		t.Fatal("changing the file left the load in flight running")
	}
	// Its answer, had it come, is the old file's: dropped.
	m.Update(load())
	if tl.path != "src/cart/total.ts" || len(tl.data.Entries) != 1 {
		t.Fatalf("the old file's answer was taken: %s, %d entries", tl.path, len(tl.data.Entries))
	}
}

// Below 100 columns the Timeline covers the patch; an entry's diff covers
// the Timeline, esc takes it off, esc again closes.
func TestTimelineNarrow(t *testing.T) {
	m, _ := timelineModel(t, 80)
	key(t, m, "enter")
	if !m.tl.narrowPatch || !strings.Contains(m.render(), "+  return item.price * rate;") {
		t.Fatalf("the diff does not cover the list:\n%s", m.render())
	}
	key(t, m, "esc")
	if m.tl == nil || m.tl.narrowPatch {
		t.Fatal("esc did not take the diff off")
	}
	key(t, m, "esc")
	if m.tl != nil {
		t.Fatal("esc did not close the Timeline")
	}
}
