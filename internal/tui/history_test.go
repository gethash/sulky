package tui

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/workspace"
)

func cellsText(cells []laneCell) string {
	var b strings.Builder
	for _, c := range cells {
		b.WriteString(c.glyph + c.fill)
	}
	return b.String()
}

// The graph's cells follow workspace.GraphRow's edges: a node with its line
// on, an incoming commit whose line joins the one beside it below its node
// (where newHistGraph leaves it when the next row has no room),
// a merge's second parent opening a lane, and a second child joining a
// node from above.
func TestGraphCells(t *testing.T) {
	e := func(from, to int, kind string) workspace.GraphEdge {
		return workspace.GraphEdge{From: from, To: to, Kind: kind}
	}
	for _, c := range []struct {
		name       string
		row        workspace.GraphRow
		node       string
		top, below string
	}{
		{"linear", workspace.GraphRow{Lane: 0, Lanes: 1, Edges: []workspace.GraphEdge{e(0, 0, "merge"), e(0, 0, "fork")}}, "●", "●   ", "│   "},
		{"the branch's last, its parent left out", workspace.GraphRow{Lane: 0, Lanes: 1, Edges: []workspace.GraphEdge{e(0, 0, "merge")}}, "●", "●   ", "    "},
		{"incoming into the line beside", workspace.GraphRow{Lane: 1, Lanes: 2, Edges: []workspace.GraphEdge{e(0, 0, "pass"), e(1, 0, "fork")}}, "○", "│ ○ ", "├─╯ "},
		{"a merge opens a lane", workspace.GraphRow{Lane: 0, Lanes: 2, Edges: []workspace.GraphEdge{e(0, 0, "merge"), e(0, 0, "fork"), e(0, 1, "fork")}}, "●", "●   ", "├─╮ "},
		{"a second child joins from above", workspace.GraphRow{Lane: 0, Lanes: 2, Edges: []workspace.GraphEdge{e(0, 0, "merge"), e(1, 0, "merge"), e(0, 0, "fork")}}, "●", "●─╯ ", "│   "},
		{"a line passes a join", workspace.GraphRow{Lane: 0, Lanes: 3, Edges: []workspace.GraphEdge{e(0, 0, "merge"), e(1, 1, "pass"), e(2, 0, "merge"), e(0, 0, "fork")}}, "●", "●─┼─╯ ", "│ │   "},
	} {
		lanes := 2
		if c.row.Lanes > 2 {
			lanes = c.row.Lanes
		}
		if got := cellsText(graphTop(c.row, c.node, lanes)); got != c.top {
			t.Errorf("%s: top %q, want %q", c.name, got, c.top)
		}
		if got := cellsText(graphBelow(c.row, lanes)); got != c.below {
			t.Errorf("%s: below %q, want %q", c.name, got, c.below)
		}
	}
}

// A fork into a line already there runs straight down and joins on the
// next row's node line, where the board draws it: the incoming commit's
// second line keeps │ │, the next node takes the ╯. A merge's second
// parent still opens its lane below the node, a join with no room on the
// next row stays below its own node, and HEAD's line stays bold through
// the turn.
func TestGraphJoinsOnTheNextRow(t *testing.T) {
	e := func(from, to int, kind string) workspace.GraphEdge {
		return workspace.GraphEdge{From: from, To: to, Kind: kind}
	}
	row := func(lane, lanes int, edges ...workspace.GraphEdge) api.HistoryCommit {
		return api.HistoryCommit{LogCommit: workspace.LogCommit{Graph: workspace.GraphRow{Lane: lane, Lanes: lanes, Edges: edges}}}
	}
	head := workspace.RefChip{Name: "b", Kind: workspace.RefHead}
	draw := func(scope string, cs ...api.HistoryCommit) []string {
		g := newHistGraph(&histState{scope: scope, data: api.RepoHistory{Commits: cs}})
		var out []string
		for i := range cs {
			out = append(out, strings.TrimRight(cellsText(g.top[i]), " "), strings.TrimRight(cellsText(g.below[i]), " "))
		}
		return out
	}
	tipped := func(c api.HistoryCommit) api.HistoryCommit { c.Refs = []workspace.RefChip{head}; return c }
	for _, c := range []struct {
		name string
		got  []string
		want []string
	}{
		{"incoming joins on the next node", draw(api.HistoryBase,
			tipped(row(0, 1, e(0, 0, "fork"))),
			row(1, 2, e(0, 0, "pass"), e(1, 0, "fork")),
			row(0, 1, e(0, 0, "merge"), e(0, 0, "fork")),
		), []string{"●", "│", "│ ●", "│ │", "●─╯", "│"}},
		{"joins a line that passes the next row", draw(api.HistoryAll,
			row(0, 2, e(0, 0, "fork")),
			row(1, 2, e(0, 0, "pass"), e(1, 0, "fork")),
			row(2, 3, e(0, 0, "pass"), e(2, 2, "fork")),
			row(0, 3, e(0, 0, "merge"), e(2, 2, "pass"), e(0, 0, "fork")),
		), []string{"●", "│", "│ ●", "│ │", "├─╯ ●", "│   │", "●   │", "│   │"}},
		{"a merge still opens its lane below", draw(api.HistoryAll,
			row(0, 2, e(0, 0, "fork"), e(0, 1, "fork")),
			row(0, 2, e(0, 0, "merge"), e(1, 1, "pass"), e(0, 0, "fork")),
		), []string{"●", "├─╮", "● │", "│ │"}},
		{"no room on the next row", draw(api.HistoryAll,
			row(1, 2, e(0, 0, "pass"), e(1, 0, "fork")),
			row(1, 2, e(0, 0, "pass"), e(1, 1, "fork")),
		), []string{"│ ●", "├─╯", "│ ●", "│ │"}},
		{"the last row joins below its node", draw(api.HistoryAll,
			row(1, 2, e(0, 0, "pass"), e(1, 0, "fork")),
		), []string{"│ ●", "├─╯"}},
	} {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", c.name, c.got, c.want)
		}
	}

	// HEAD's line that joins another runs bold down its own column and
	// through the turn.
	g := newHistGraph(&histState{scope: api.HistoryAll, data: api.RepoHistory{Commits: []api.HistoryCommit{
		row(0, 2, e(0, 0, "fork")),
		tipped(row(1, 2, e(0, 0, "pass"), e(1, 0, "fork"))),
		row(0, 1, e(0, 0, "merge"), e(0, 0, "fork")),
	}}})
	if b := g.below[1]; b[0].bold || !b[1].bold {
		t.Errorf("below HEAD's node: bold %v %v, want the HEAD column only", b[0].bold, b[1].bold)
	}
	if top := g.top[2]; !top[0].bold || !top[1].bold || cellsText(top) != "●─╯ " {
		t.Errorf("the join of HEAD's line: %q bold %v %v", cellsText(top), top[0].bold, top[1].bold)
	}
}

// histLine finds the screen's line that starts with prefix, trailing space
// cut.
func histLines(screen string) []string {
	var out []string
	for _, l := range strings.Split(ansi.Strip(screen), "\n") {
		out = append(out, strings.TrimRight(l, " "))
	}
	return out
}

func hasLine(lines []string, want string) bool {
	for _, l := range lines {
		if l == want {
			return true
		}
	}
	return false
}

// History draws board 923: the side column two lines per commit (subject
// and age, then the session's badge or the author and the chips), the
// merge-base after the branch's last commit; base scope with the incoming
// commit in its lane; below 100 columns one line per commit; the states.
func TestHistoryLooksLikeTheBoard(t *testing.T) {
	side := func(id string) []string {
		var out []string
		for _, l := range histLines(sceneView(t, id)) {
			left, _, _ := strings.Cut(l, "│")
			if r := []rune(l); len(r) > 40 && r[40] == '│' {
				left = string(r[:40])
			}
			out = append(out, strings.TrimRight(left, " "))
		}
		return out
	}
	for id, want := range map[string][]string{
		"diff-history": {
			"History · sulky/checkout-v2     h closes",
			"origin ↑1 ↓0 · main ↑3 ↓1",
			"landed on main by Coupon endpoint",
			" Branch   base   All   s scope",
			"◌ Working tree · 2 files          +30 −3",
			"● Round tax once per order           12m",
			"│ ·Round tax per order·Claude   HEAD #57",
			"● Drop the line-item rounding helper 40m",
			"│ ·Round tax per order·Claude     origin",
			"● Add a notes file for the invoice w… 1h",
			"│ Mara Lind",
			"│ merge-base main · 8e1f20a",
		},
		"diff-history-expanded": {
			"│   src/cart/total.ts              +6 −4",
			"│   src/lib/money.ts               +2 −1",
		},
		"diff-history-base": {
			"│ ○ Add coupon rate limits           25m",
			"│ │ ·Coupon endpoint·Codex   origin/main",
			"├╶╯ merge-base main · 8e1f20a",
			"●   Fix promo banner overflow         2d",
			"┊   Load 50 more · enter",
		},
		"diff-history-all": {
			" Branch   base   All   s scope",
			"│ ○ Add coupon rate limits           25m",
		},
		"diff-history-detached": {
			"History · detached at 1a2b3c4   h closes",
			"no upstream · HEAD is not on a branch",
			"│ ·Round tax per order·Claude       HEAD",
		},
		"diff-history-shallow": {
			"│ Mara Lind",
			"┴ shallow clone · ends at 3f9d0aa",
		},
		"diff-history-empty": {
			"History · main                  h closes",
			"no upstream · no commits yet",
			"no commits yet",
		},
	} {
		lines := side(id)
		for _, w := range want {
			if !hasLine(lines, w) {
				t.Errorf("%s lacks %q:\n%s", id, w, strings.Join(lines, "\n"))
			}
		}
	}
	narrow := histLines(sceneView(t, "diff-history-80"))
	for _, w := range []string{
		"History · sulky/checkout-v2 · origin ↑1 ↓0 · main ↑3 ↓1                 h closes",
		"● Round tax once per order         ·Round tax per order·Claude  HEAD #57     12m",
		"● Add a notes file for the invoic… Mara Lind                                  1h",
	} {
		if !hasLine(narrow, w) {
			t.Errorf("diff-history-80 lacks %q:\n%s", w, strings.Join(narrow, "\n"))
		}
	}
	card := histLines(sceneView(t, "diff-history-base"))
	if !strings.Contains(strings.Join(card, "\n"), "■ commit 4f1a9c2  on main, not in this branch") {
		t.Errorf("the incoming commit's card:\n%s", strings.Join(card, "\n"))
	}
}

// callLog records the calls a model makes on its staged daemon.
type callLog struct {
	*galleryConn
	mu    sync.Mutex
	calls []struct {
		method string
		params json.RawMessage
	}
}

func (c *callLog) Call(ctx context.Context, method string, params, result any) error {
	b, _ := json.Marshal(params)
	c.mu.Lock()
	c.calls = append(c.calls, struct {
		method string
		params json.RawMessage
	}{method, b})
	c.mu.Unlock()
	return c.galleryConn.Call(ctx, method, params, result)
}

func (c *callLog) count(method string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, x := range c.calls {
		if x.method == method {
			n++
		}
	}
	return n
}

// last decodes the newest call of method into v, a pointer.
func (c *callLog) last(method string, v any) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := len(c.calls) - 1; i >= 0; i-- {
		if c.calls[i].method == method {
			reflect.ValueOf(v).Elem().SetZero() // fields the call left out are not an earlier call's
			return json.Unmarshal(c.calls[i].params, v) == nil
		}
	}
	return false
}

func historyModel(t *testing.T, cols int) (*Model, *callLog) {
	t.Helper()
	g := &galleryConn{events: make(chan api.Event)}
	g.load(rewindDay())
	g.loadConcept()
	c := &callLog{galleryConn: g}
	m := newTestModel(func() (Conn, error) { return c, nil })
	m.Update(tea.WindowSizeMsg{Width: cols, Height: 34})
	drive(t, m, m.Init(), 0)
	pick(m, "inbox", "shop/round-tax")
	key(t, m, "d", "h")
	if m.hist == nil || !m.hist.loaded {
		t.Fatalf("h did not open History: %+v", m.hist)
	}
	return m, c
}

// h opens History with a lease on the workspace's refs, keys move, open,
// scope and page it, a late answer is dropped, a refs event reloads once,
// and h gives the lease back.
func TestHistoryKeysAndData(t *testing.T) {
	m, c := historyModel(t, 120)
	h := m.hist
	var w api.WorkspaceWatchParams
	if !c.last(api.MWorkspaceWatch, &w) || !w.On || w.Workspace != "shop/round-tax" {
		t.Fatalf("no lease taken: %+v", w)
	}
	if h.sel != "c:"+fullSHA("9c4e1f2") || h.repo != "shop/site" || h.wt == nil || h.wt.files != 2 {
		t.Fatalf("opened on %q in %q, working tree %+v", h.sel, h.repo, h.wt)
	}
	if h.files[fullSHA("9c4e1f2")] == nil {
		t.Fatal("the selected commit's files were not asked for once it settled")
	}

	// enter opens the commit into its files, j goes to the first, enter
	// shows its patch in that commit.
	key(t, m, "enter", "j", "enter")
	var d api.WorkspaceDiffParams
	if !c.last(api.MWorkspaceDiff, &d) || d.Scope != api.DiffCommit || d.Commit != fullSHA("9c4e1f2") || d.Path != "src/cart/total.ts" || !d.Patch || d.Repo != "shop/site" {
		t.Fatalf("a file's patch asked as %+v", d)
	}
	if h.pane == nil || !strings.Contains(m.render(), "commit 9c4e1f2 · src/cart/total.ts · lines 1–14 of 14") {
		t.Fatalf("no patch at the right:\n%s", m.render())
	}
	// c: the commit against the merge-base with the base.
	key(t, m, "k", "c")
	if !c.last(api.MWorkspaceDiff, &d) || d.Against != api.AgainstBase || d.Commit != fullSHA("9c4e1f2") {
		t.Fatalf("c asked %+v", d)
	}
	// y copies the hash, o names the forge's page (no browser in tests).
	key(t, m, "y")
	if !strings.Contains(m.flash, fullSHA("9c4e1f2")) {
		t.Fatalf("y: %q", m.flash)
	}
	key(t, m, "o")
	if m.flash != "https://github.com/acme/shop/commit/"+fullSHA("9c4e1f2") {
		t.Fatalf("o: %q", m.flash)
	}

	// s: the base scope, with the incoming commit and a next page.
	before := c.count(api.MWorkspaceHistory)
	key(t, m, "s")
	if h.scope != api.HistoryBase || c.count(api.MWorkspaceHistory) != before+1 || len(h.data.Commits) != 6 || h.data.NextCursor == "" {
		t.Fatalf("s: scope %s, %d commits", h.scope, len(h.data.Commits))
	}
	// A late answer for the load s replaced changes nothing.
	m.Update(histMsg{gen: h.gen - 1, res: []api.RepoHistory{{Repo: "shop/site", State: workspace.LogStateEmpty}}})
	if len(h.data.Commits) != 6 {
		t.Fatal("a late answer was taken")
	}
	// The next page: enter on “Load 50 more”.
	for range 20 {
		key(t, m, "j")
	}
	if h.sel != "more" {
		t.Fatalf("the last row is %q, not the next page", h.sel)
	}
	key(t, m, "enter")
	var q api.WorkspaceHistoryParams
	if !c.last(api.MWorkspaceHistory, &q) || q.Cursor != "page-2" || q.Repo != "shop/site" || len(h.data.Commits) != 7 || h.data.NextCursor != "" {
		t.Fatalf("the next page: %+v, %d commits", q, len(h.data.Commits))
	}

	// The refs moved: one reload of as many commits as shown, after the
	// burst settles; another workspace's refs are not this one's.
	before = c.count(api.MWorkspaceHistory)
	other := api.Event{Type: bus.WorkspaceChanged, WorkspaceID: "shop-checkout-v2", Data: map[string]any{"refs": "shop/checkout-v2"}}
	drive(t, m, m.histOnEvent(other), 0)
	ev := api.Event{Type: bus.WorkspaceChanged, WorkspaceID: "shop-round-tax", Data: map[string]any{"refs": "shop/round-tax"}}
	first := m.histOnEvent(ev)
	if again := m.histOnEvent(ev); again != nil {
		t.Fatal("a second event of the burst queued another reload")
	}
	drive(t, m, first, 0)
	if c.count(api.MWorkspaceHistory) != before+1 || !c.last(api.MWorkspaceHistory, &q) || q.Cursor != "" || q.Scope != api.HistoryBase || q.Limit != histPage {
		t.Fatalf("reload after the refs moved: %d calls, %+v", c.count(api.MWorkspaceHistory)-before, q)
	}

	// h closes History and gives the lease back; t/T are the rail's again.
	key(t, m, "h")
	if m.hist != nil || m.view != viewDiff || !c.last(api.MWorkspaceWatch, &w) || w.On {
		t.Fatalf("h: history %v, view %v, lease %+v", m.hist, m.view, w)
	}
	if m.diffRail == nil || !strings.Contains(m.render(), "Turns") {
		t.Fatal("the turn rail did not come back")
	}
}

// t goes to the workspace of the session that made the commit; a commit no
// session made says so.
func TestHistoryTurn(t *testing.T) {
	m, c := historyModel(t, 120)
	key(t, m, "j", "j", "t") // the author's commit
	if m.view != viewDiff || !strings.Contains(m.flash, "no sulky session") {
		t.Fatalf("t on a commit without a session: view %v, %q", m.view, m.flash)
	}
	key(t, m, "k", "k", "t")
	it, ok := m.selected()
	if m.view != viewOverview || m.hist != nil || !ok || it.ref != "shop/round-tax" || !strings.Contains(m.flash, "turn 7") {
		t.Fatalf("t: view %v, row %q, flash %q", m.view, it.ref, m.flash)
	}
	var w api.WorkspaceWatchParams
	if !c.last(api.MWorkspaceWatch, &w) || w.On {
		t.Fatal("leaving through t kept the lease")
	}
}

// Below 100 columns History covers the patch; a file's patch covers
// History, esc takes it off, esc again closes.
func TestHistoryNarrow(t *testing.T) {
	m, _ := historyModel(t, 80)
	if !strings.Contains(m.render(), "● Drop the line-item rounding hel… ·Round tax per order·Claude  origin       40m") {
		t.Fatalf("narrow list:\n%s", m.render())
	}
	key(t, m, "enter", "j", "enter")
	if !m.hist.narrowPatch || !strings.Contains(m.render(), "+  const shipping = cart.shipping ?? 0;") {
		t.Fatalf("the patch does not cover the list:\n%s", m.render())
	}
	key(t, m, "esc")
	if m.hist == nil || m.hist.narrowPatch {
		t.Fatal("esc did not take the patch off")
	}
	key(t, m, "esc")
	if m.hist != nil {
		t.Fatal("esc did not close History")
	}
}

// Without colours the "> " marker takes its room from the padding, so a
// selected commit keeps its age and its chips whole.
func TestHistorySelectedWithoutColour(t *testing.T) {
	setLook(true, colorprofile.ASCII)
	defer setLook(true, colorprofile.ASCII)
	lines := twoLineRow("", "", "Round tax once per order", "12m", "·Round tax per order·Claude", true, "HEAD #57", 38, true)
	if want := "> Round tax once per order         12m"; lines[0] != want {
		t.Errorf("first line %q, want %q", lines[0], want)
	}
	if want := "  ·Round tax per order·Claude HEAD #57"; lines[1] != want {
		t.Errorf("second line %q, want %q", lines[1], want)
	}
}
