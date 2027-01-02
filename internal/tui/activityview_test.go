package tui

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

func TestActivitySpanCells(t *testing.T) {
	const t0, t1, cols = 0, 900, 90 // 10 ms a cell
	for _, c := range []struct {
		name     string
		from, to int64
		a, b     int
		ok       bool
	}{
		{"inside", 100, 200, 10, 20, true},
		{"before the start is cut", -500, 50, 0, 5, true},
		{"past the end is cut", 850, 2000, 85, 90, true},
		{"shorter than a cell still shows", 401, 403, 40, 41, true},
		{"at the very end still shows", 899, 900, 89, 90, true},
		{"before the axis", -500, 0, 0, 0, false},
		{"after the axis", 900, 1000, 0, 0, false},
	} {
		a, b, ok := spanCells(c.from, c.to, t0, t1, cols)
		if ok != c.ok || (ok && (a != c.a || b != c.b)) {
			t.Errorf("%s: spanCells = %d, %d, %v; want %d, %d, %v", c.name, a, b, ok, c.a, c.b, c.ok)
		}
	}
	if got := axisCell(t0, t0, t1, cols); got != 0 {
		t.Errorf("axisCell(start) = %d", got)
	}
	if got := axisCell(t1, t0, t1, cols); got != cols-1 {
		t.Errorf("axisCell(end) = %d, want the last cell", got)
	}
	if got := axisCell(-100, t0, t1, cols); got != 0 {
		t.Errorf("axisCell(before) = %d", got)
	}
}

// A lane's tape: busy spans of one session merge into a turn (an approval
// in between included), the time waiting for you is no turn, the live
// span is the last one when it reaches the end of the range.
func TestActivityTape(t *testing.T) {
	to := int64(100_000)
	l := api.ActivityLane{Workspace: "shop/feat", WorkspaceID: "w2",
		Spans: []store.StateSpan{
			{Session: "s2", State: attention.Running, From: 1000, To: 5000},
			{Session: "s2", State: attention.NeedsApproval, From: 5000, To: 6000},
			{Session: "s2", State: attention.Running, From: 6500, To: 9000},
			{Session: "s2", State: attention.AwaitingInput, From: 9000, To: 20000},
			{Session: "s2", State: attention.Running, From: 20000, To: 30000},
			{Session: "s2", State: attention.AwaitingInput, From: 30000, To: to},
		},
		Commits: []workspace.CommitInfo{{SHA: "a41c2e0aa", Subject: "Round tax", Time: 8000}},
	}
	tp := newTape("shop", l, to)
	want := []actTurn{{"s2", 1000, 9000}, {"s2", 20000, 30000}}
	if len(tp.turns) != 2 || tp.turns[0] != want[0] || tp.turns[1] != want[1] {
		t.Fatalf("turns = %+v, want %+v", tp.turns, want)
	}
	if len(tp.events) != 3 || tp.events[0].turn != 0 || !tp.events[1].isCommit() || tp.events[2].turn != 1 {
		t.Fatalf("events = %+v", tp.events)
	}
	if tp.live == nil || tp.live.State != attention.AwaitingInput {
		t.Fatalf("live = %+v, want the waiting span", tp.live)
	}
	if c := tp.commitsOf(tp.turns[0]); len(c) != 1 {
		t.Errorf("the commit inside turn 1 is not its own: %+v", c)
	}
	// An archived lane, or one whose last span ended before the range,
	// has nothing live.
	l.Archived = true
	if newTape("shop", l, to).live != nil {
		t.Error("an archived lane has a live span")
	}
	l.Archived = false
	l.Spans = l.Spans[:5]
	if newTape("shop", l, to).live != nil {
		t.Error("a span that ended long ago is live")
	}
}

// The cells: · where nothing ran, ━ a turn, the live span to now, ● a
// commit over its turn, ◉ the selected commit; the selected turn ═ when
// there are no colours (the tests' profile).
func TestActivityTapeCells(t *testing.T) {
	l := api.ActivityLane{Workspace: "shop/feat", WorkspaceID: "w2",
		Spans: []store.StateSpan{
			{Session: "s2", State: attention.Running, From: 100_000, To: 300_000},
			{Session: "s2", State: attention.AwaitingInput, From: 300_000, To: 700_000},
			{Session: "s2", State: attention.Running, From: 700_000, To: 800_000},
		},
		Commits: []workspace.CommitInfo{{SHA: "abc", Time: 200_000}},
	}
	// The answer covered up to 800 s; the axis ends at now, 1000 s: the
	// live span reaches it.
	tp := newTape("shop", l, 800_000)
	got := ansi.Strip(tapeCells(tp, 0, 1_000_000, 10, actKey{}, false))
	if got != "·━●····━━━" {
		t.Errorf("cells = %q", got)
	}
	sel := tp.key(tp.events[0])
	if got := ansi.Strip(tapeCells(tp, 0, 1_000_000, 10, sel, true)); got != "·═●····━━━" {
		t.Errorf("selected turn = %q", got)
	}
	if got := ansi.Strip(tapeCells(tp, 0, 1_000_000, 10, tp.key(tp.events[1]), true)); got != "·━◉····━━━" {
		t.Errorf("selected commit = %q", got)
	}
}

// activityData stages the fixture's two workspaces in shop over the last
// 4 hours of the test clock (13:57): main asks for approval after a long
// turn, feat ran twice and committed once.
func activityData() api.ProjectActivityResult {
	to := galleryNow.UnixMilli()
	return api.ProjectActivityResult{Project: "shop", From: before(4 * time.Hour), To: to, Lanes: []api.ActivityLane{
		{Workspace: "shop/feat", WorkspaceID: "w2",
			Spans: []store.StateSpan{
				{Session: "s2", State: attention.Running, From: before(3 * time.Hour), To: before(150 * time.Minute)},
				{Session: "s2", State: attention.AwaitingInput, From: before(150 * time.Minute), To: before(time.Hour)},
				{Session: "s2", State: attention.Running, From: before(time.Hour), To: to},
			},
			Commits: []workspace.CommitInfo{{Repo: "shop/site", SHA: "a41c2e0ffff", Subject: "Round tax per order", Time: before(155 * time.Minute)}}},
		{Workspace: "shop/main", WorkspaceID: "w1",
			Spans: []store.StateSpan{
				{Session: "s1", State: attention.Running, From: before(90 * time.Minute), To: before(2 * time.Minute)},
				{Session: "s1", State: attention.NeedsApproval, From: before(2 * time.Minute), To: to},
			}},
	}}
}

// activityModel is the fixture's model with the activity staged, and a
// state for shop loaded from it.
func activityModel(t *testing.T, project string) (*Model, *fakeConn, *activityState) {
	m, f := setup(t)
	f.mu.Lock()
	f.data[api.MProjectActivity] = activityData()
	f.data[api.MSessionTranscript] = api.SessionTranscriptResult{Entries: []attention.Entry{
		{Seq: 1, TS: before(90 * time.Minute), Kind: attention.KindPrompt, Text: "run the tests"},
		{Seq: 2, TS: before(80 * time.Minute), Kind: attention.KindToolCall, ToolCallID: "c1", Text: "Edit src/cart/tax.ts"},
		{Seq: 3, TS: before(70 * time.Minute), Kind: attention.KindToolCall, ToolCallID: "c2", Text: "Run npm run lint"},
		{Seq: 4, TS: before(2 * time.Minute), Kind: attention.KindPermission, ToolCallID: "c3", Text: "Run npm test"},
	}}
	f.mu.Unlock()
	a := newActivityState(project)
	loadInto(t, m, a, m.loadActivity(a))
	return m, f, a
}

func loadInto(t *testing.T, m *Model, a *activityState, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		t.Fatal("no load")
	}
	msg, ok := cmd().(activityMsg)
	if !ok {
		t.Fatal("the load did not answer an activityMsg")
	}
	a.apply(msg)
}

func checkBox(t *testing.T, lines []string, w, h int) {
	t.Helper()
	if len(lines) != h {
		t.Fatalf("%d lines, want %d", len(lines), h)
	}
	for i, l := range lines {
		if lipgloss.Width(l) > w {
			t.Errorf("line %d is %d cells wide, more than %d: %q", i, lipgloss.Width(l), w, l)
		}
	}
}

func TestActivityNarrowed(t *testing.T) {
	m, f, a := activityModel(t, "shop")
	if got := f.find(api.MProjectActivity); len(got) != 1 || !strings.Contains(got[0], `"project":"shop"`) {
		t.Fatalf("project.activity calls: %v", got)
	}
	if a.rangeWord() != "last 4 hours" {
		t.Errorf("range = %q", a.rangeWord())
	}
	// What needs you first: main, its last event (the turn that asks) selected.
	tapes := flatTapes(a.groups)
	if len(tapes) != 2 || tapes[0].lane.Workspace != "shop/main" || a.sel.lane != "w1" || !a.sel.has {
		t.Fatalf("lanes %d, selection %+v", len(tapes), a.sel)
	}
	if _, ok := a.fetched["s1"]; !ok {
		t.Error("the selected turn's transcript was not loaded with the activity")
	}

	lines := m.activityLines(a, 160, 32)
	checkBox(t, lines, 160, 32)
	v := ansi.Strip(strings.Join(lines, "\n"))
	for _, want := range []string{"11:57", "12:57", "now", "> your folder", "approval 2m", "Add the header", "running 0s",
		"turn 1 of 1", "· at 12:27", "┌ Edit src/cart/tax.ts", "├ Run npm run lint", "└ ⏸ Run npm test", "←/→ events"} {
		if !strings.Contains(v, want) {
			t.Errorf("narrowed at 160 misses %q\n%s", want, v)
		}
	}
	// The axis: 90 cells after indent, title and state word.
	for _, l := range lines {
		if strings.Contains(l, "Add the header") {
			if cells := ansi.Strip(l)[2+26+17:]; lipgloss.Width(cells) != 90 || !strings.Contains(cells, "●") {
				t.Errorf("feat's lane = %q", cells)
			}
		}
	}

	// Under 120 columns the state word goes first, the axis takes the rest.
	lines = m.activityLines(a, 100, 24)
	checkBox(t, lines, 100, 24)
	v = ansi.Strip(strings.Join(lines, "\n"))
	if strings.Contains(v, "approval 2m") || !strings.Contains(v, "Add the header") {
		t.Errorf("narrow lanes:\n%s", v)
	}
	for _, l := range lines {
		if strings.Contains(l, "Add the header") {
			if cells := []rune(ansi.Strip(l))[2+26:]; len(cells) != 72 {
				t.Errorf("narrow axis is %d cells, want 72", len(cells))
			}
		}
	}
	// Tiny screens still get exactly what they ask for.
	checkBox(t, m.activityLines(a, 40, 5), 40, 5)
	checkBox(t, m.activityLines(a, 30, 1), 30, 1)
}

func TestActivityEveryProject(t *testing.T) {
	m, f, a := activityModel(t, "")
	_ = f
	// Stage a second project with a lane and a quiet one, as the answers
	// of one load for every project.
	blog := api.ProjectActivityResult{Project: "blog", From: before(4 * time.Hour), To: galleryNow.UnixMilli(), Lanes: []api.ActivityLane{
		{Workspace: "blog/rss", WorkspaceID: "w9", Archived: true, Spans: []store.StateSpan{
			{Session: "s9", State: attention.Running, From: before(3 * time.Hour), To: before(2 * time.Hour)}}},
		{Workspace: "blog/sat", WorkspaceID: "w8"}, // only sat there: no lane
	}}
	notes := api.ProjectActivityResult{Project: "notes", From: blog.From, To: blog.To}
	a.gen++
	a.apply(activityMsg{project: "", state: a.id, gen: a.gen, rng: a.rng, load: true, from: blog.From, to: blog.To,
		order:   []string{"shop", "blog", "notes"},
		results: map[string]api.ProjectActivityResult{"shop": activityData(), "blog": blog, "notes": notes},
		rank:    m.activityRanks()})
	for _, w := range []int{160, 100} {
		lines := m.activityLines(a, w, 32)
		checkBox(t, lines, w, 32)
		v := ansi.Strip(strings.Join(lines, "\n"))
		for _, want := range []string{"shop · 2 workspaces · 3 turns · 1 commit", "blog · 1 workspace · 1 turn", "rss", "notes: nothing in the last 4 hours", "turn 1 of 1 · ←/→ events"} {
			if !strings.Contains(v, want) {
				t.Errorf("every project at %d misses %q\n%s", w, want, v)
			}
		}
		if strings.Contains(v, "sat") {
			t.Errorf("a workspace where nothing happened has a lane at %d:\n%s", w, v)
		}
		if w == 160 && !strings.Contains(v, "archived") {
			t.Errorf("the archived lane does not say so:\n%s", v)
		}
		if !strings.Contains(v, "your folder · shop · at 12:27") {
			t.Errorf("the band does not name the project at %d:\n%s", w, v)
		}
	}
}

// apply drops loads for another state, project or range and loads older
// than the one shown; transcripts it keeps.
func TestActivityApplyIgnoresStale(t *testing.T) {
	_, _, a := activityModel(t, "shop")
	shown := a.shown
	other := newActivityState("shop")
	base := activityMsg{project: "shop", state: a.id, gen: a.gen + 1, rng: a.rng, load: true, order: []string{"shop"},
		results: map[string]api.ProjectActivityResult{"shop": {Project: "shop"}}}
	for name, msg := range map[string]activityMsg{
		"another state":   func() activityMsg { x := base; x.state = other.id; return x }(),
		"another project": func() activityMsg { x := base; x.project = "blog"; return x }(),
		"another range":   func() activityMsg { x := base; x.rng = actToday; return x }(),
		"an older load":   func() activityMsg { x := base; x.gen = shown; return x }(),
	} {
		a.apply(msg)
		if a.shown != shown || len(flatTapes(a.groups)) != 2 {
			t.Fatalf("%s was applied: shown %d, lanes %d", name, a.shown, len(flatTapes(a.groups)))
		}
	}
	// A transcript comes whatever load brought it.
	a.apply(activityMsg{project: "shop", state: a.id, fetched: []actFetched{{session: "s7", upTo: 1}}})
	if _, ok := a.fetched["s7"]; !ok {
		t.Error("a transcript was dropped")
	}
	// The newest load is shown.
	a.apply(base)
	if a.shown != base.gen || len(flatTapes(a.groups)) != 0 {
		t.Errorf("the newest load was not shown: shown %d, lanes %d", a.shown, len(flatTapes(a.groups)))
	}
}

func TestActivityRangeCycles(t *testing.T) {
	m, f, a := activityModel(t, "shop")
	for _, want := range []struct {
		word string
		from int64
	}{
		{"today", time.Date(2026, 12, 9, 0, 0, 0, 0, time.Local).UnixMilli()},
		{"last hour", before(time.Hour)},
		{"last 4 hours", before(4 * time.Hour)},
	} {
		cmd, ok := m.activityKey(a, "t")
		if !ok || a.rangeWord() != want.word {
			t.Fatalf("t: taken %v, range %q, want %q", ok, a.rangeWord(), want.word)
		}
		loadInto(t, m, a, cmd)
		calls := f.find(api.MProjectActivity)
		var p api.ProjectActivityParams
		if err := json.Unmarshal([]byte(calls[len(calls)-1]), &p); err != nil || p.From != want.from || p.To != galleryNow.UnixMilli() {
			t.Errorf("%s asked for %+v (err %v), want from %d", want.word, p, err, want.from)
		}
		if a.shownRng != a.rng {
			t.Errorf("%s: the load for it was not shown", want.word)
		}
	}
	if len(f.find(api.MProjectActivity)) != 4 {
		t.Errorf("project.activity calls: %d, want one per t and the first", len(f.find(api.MProjectActivity)))
	}
	if _, ok := m.activityKey(a, "x"); ok {
		t.Error("a key Activity does not have was taken")
	}
}

func TestActivityStepsEvents(t *testing.T) {
	m, _, a := activityModel(t, "shop")
	// main has one turn: ←/→ stay on it.
	if _, ok := m.activityKey(a, "left"); !ok || a.sel.lane != "w1" || a.sel.ev.mark != "s1" {
		t.Fatalf("left on main: %+v", a.sel)
	}
	// ↓ to feat: its event nearest in time, the turn that runs.
	m.activityKey(a, "j")
	if a.sel.lane != "w2" || a.sel.ev.commit || a.sel.ev.at != before(time.Hour) {
		t.Fatalf("down: %+v", a.sel)
	}
	m.activityKey(a, "h")
	if !a.sel.ev.commit || a.sel.ev.mark != "a41c2e0ffff" {
		t.Fatalf("left: the commit, got %+v", a.sel)
	}
	if v := ansi.Strip(strings.Join(m.activityLines(a, 160, 32), "\n")); !strings.Contains(v, "commit 1 of 1") || !strings.Contains(v, "└ 11:22 commit a41c2e0 Round tax per order") {
		t.Errorf("the band for the commit:\n%s", v)
	}
	m.activityKey(a, "h")
	if a.sel.ev.commit || a.sel.ev.at != before(3*time.Hour) {
		t.Fatalf("left again: the first turn, got %+v", a.sel)
	}
	m.activityKey(a, "h") // stays at the first
	if a.sel.ev.at != before(3*time.Hour) {
		t.Fatalf("left at the start moved: %+v", a.sel)
	}
	m.activityKey(a, "right")
	m.activityKey(a, "l")
	if a.sel.ev.at != before(time.Hour) {
		t.Fatalf("right twice: %+v", a.sel)
	}
	m.activityKey(a, "l") // stays at the last
	m.activityKey(a, "down")
	if a.sel.lane != "w2" || a.sel.ev.at != before(time.Hour) {
		t.Fatalf("down at the last lane moved: %+v", a.sel)
	}
	m.activityKey(a, "k")
	if a.sel.lane != "w1" {
		t.Fatalf("up: %+v", a.sel)
	}
}

func TestActivityReloadsOnEvents(t *testing.T) {
	m, f, a := activityModel(t, "shop")
	fired := 0
	m.after = func(d time.Duration, fn func(time.Time) tea.Msg) tea.Cmd {
		fired++
		return func() tea.Msg { return fn(time.Now()) }
	}
	for _, e := range []api.Event{{Type: bus.SessionEvent, ProjectID: "shop"}, {Type: bus.ApprovalOpened, ProjectID: "shop"},
		{Type: bus.SessionStateChanged, ProjectID: "blog"}} {
		if cmd := m.activityOnEvent(a, e); cmd != nil {
			t.Errorf("%s of %s reloads", e.Type, e.ProjectID)
		}
	}
	cmd := m.activityOnEvent(a, api.Event{Type: bus.SessionStateChanged, ProjectID: "shop", SessionID: "s1"})
	if cmd == nil || fired != 1 {
		t.Fatal("a state change does not reload")
	}
	if m.activityOnEvent(a, api.Event{Type: bus.WorkspaceChanged, ProjectID: "shop"}) != nil {
		t.Error("a second event within the second reloads again")
	}
	n := len(f.find(api.MProjectActivity))
	loadInto(t, m, a, cmd)
	if len(f.find(api.MProjectActivity)) != n+1 || a.shown != a.gen {
		t.Error("the reload did not load")
	}
	a.reloadAt = time.Time{}
	for _, typ := range []string{bus.SessionTurn, bus.SessionStarted, bus.WorkspaceChanged, bus.WorkspaceCreated, bus.Resync} {
		a.reloadAt = time.Time{}
		if m.activityOnEvent(a, api.Event{Type: typ}) == nil {
			t.Errorf("%s does not reload", typ)
		}
	}
}

func TestActivityEnterOpensInbox(t *testing.T) {
	m, _, a := activityModel(t, "shop")
	m.activityKey(a, "j") // feat
	m.view = viewDiff     // stands in for the frame's Activity view
	if _, ok := m.activityKey(a, "enter"); !ok {
		t.Fatal("enter not taken")
	}
	if it, ok := m.selected(); m.view != viewOverview || !ok || it.ref != "shop/feat" || it.section != "board" {
		t.Fatalf("enter: view %v, selected %+v", m.view, it.ref)
	}
}

func TestActivityDiffOfTheTurn(t *testing.T) {
	m, f, a := activityModel(t, "shop")
	m.activityKey(a, "j") // feat's running turn
	m.activityKey(a, "h") // its commit: d shows the turn it came from
	f.mu.Lock()
	f.data[api.MSessionContextHistory] = api.SessionContextHistoryResult{Turns: []store.Turn{
		{Seq: 10, TS: before(150 * time.Minute), Files: 2},
		{Seq: 20, TS: before(30 * time.Minute), Files: 1},
	}}
	f.mu.Unlock()
	cmd, ok := m.activityKey(a, "d")
	if !ok || cmd == nil {
		t.Fatal("d not taken")
	}
	msg, ok := cmd().(diffMsg)
	if !ok || msg.rail == nil {
		t.Fatalf("d answered %T", msg)
	}
	m.Update(msg)
	if m.view != viewDiff || m.diffRail == nil || m.diffRail.rows[m.diffRail.at].number != 1 {
		t.Fatalf("view %v, rail %+v", m.view, m.diffRail)
	}
	calls := f.find(api.MWorkspaceDiff)
	if last := calls[len(calls)-1]; !strings.Contains(last, `"session":"s2"`) || !strings.Contains(last, `"turn":10`) || !strings.Contains(last, `"workspace":"shop/feat"`) {
		t.Errorf("workspace.diff: %s", last)
	}
}

// A background command started in an earlier turn and failed in this one:
// the band names it from before the turn; one whose start is not in the
// fetched pages still says what it is.
func TestActivityTurnNodesEarlierCall(t *testing.T) {
	tr := actTurn{session: "s1", from: before(10 * time.Minute), to: before(5 * time.Minute)}
	entries := []attention.Entry{
		{Seq: 1, TS: before(30 * time.Minute), Kind: attention.KindToolCall, ToolCallID: "bg", Text: "Run for i in $(seq 1 150)"},
		{Seq: 2, TS: before(9 * time.Minute), Kind: attention.KindToolCall, ToolCallID: "c1", Text: "Edit src/cart/tax.ts"},
		{Seq: 3, TS: before(8 * time.Minute), Kind: attention.EntryToolFailed, ToolCallID: "bg"},
		{Seq: 4, TS: before(7 * time.Minute), Kind: attention.EntryToolFailed, ToolCallID: "gone"},
	}
	var got []string
	for _, n := range turnNodes(entries, tr, nil) {
		got = append(got, ansi.Strip(n.text))
	}
	want := []string{"failed Run for i in $(seq 1 150)", "Edit src/cart/tax.ts", "failed a call from an earlier turn"}
	if !slices.Equal(got, want) {
		t.Errorf("trail %q, want %q", got, want)
	}
}

// Activity's lanes and a project's line rank states as the inbox does: the
// states attention.Priority knows keep its order in stateOrder.
func TestStateOrderFollowsInbox(t *testing.T) {
	var known []string
	for _, st := range stateOrder {
		if _, ok := attention.Priority[st]; ok {
			known = append(known, st)
		}
	}
	if !slices.IsSortedFunc(known, func(a, b string) int { return attention.Priority[a] - attention.Priority[b] }) {
		t.Fatalf("stateOrder %v is not in attention.Priority's order", known)
	}
	for st := range attention.Priority {
		if st != attention.Stopped && !slices.Contains(stateOrder, st) {
			t.Errorf("stateOrder lacks %s", st)
		}
	}
}
