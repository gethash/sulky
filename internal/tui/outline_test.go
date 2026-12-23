package tui

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

func outlineModel(t *testing.T, ps []projSpec) (*Model, *recConn) {
	t.Helper()
	m, r := conceptModel(t, ps)
	pick(m, "inbox", "shop/round-tax")
	drive(t, m, m.afterSelection(), 0)
	return m, r
}

// T lists the turns of the run oldest first, with what the board 930 shows
// on each row, and opens on the newest.
// rightPane is the part of a split screen right of its divider, one line
// per row, each starting with a newline.
func rightPane(v string) string {
	var b strings.Builder
	for _, l := range strings.Split(v, "\n") {
		if _, r, ok := strings.Cut(l, "│"); ok {
			b.WriteString("\n" + r)
		}
	}
	return b.String()
}

func TestOutlineRows(t *testing.T) {
	m, r := outlineModel(t, outlineDay())
	m.Update(winSize(120, 30)) // the board's 120 columns
	key(t, m, "T")
	if m.view != viewOutline || m.outl == nil || len(r.find(api.MSessionOutline)) != 1 {
		t.Fatalf("T: view %v, outline %v, calls %v", m.view, m.outl, r.find(api.MSessionOutline))
	}
	v := plain(m)
	for _, want := range []string{
		"Outline · Round tax per order",
		"the turns of this run, oldest first · ↩ reads one",
		"1  Look at the cart and find where tax i…",
		"4  Tax should be rounded per order, not …",
		"1m 40s  2 files",
		"from Plan the checkout rework",
		"1m 12s  failed ✗",
		"started by the agent",
		"▶ 12  Ship it: commit and open the pull",
		"waits for you  2m ●",
		"↩ read",
		"↑/↓ turn · esc cancel",
	} {
		if !strings.Contains(v, want) {
			t.Errorf("T misses %q:\n%s", want, v)
		}
	}
	// The headings stand under their turn, two cells in per level.
	right := rightPane(v)
	for _, want := range []string{"\n      The rounding", "\n        Where it happens", "\n        Tests", "\n      Failing tests", "\n        A: round in the cart"} {
		if !strings.Contains(right, want) {
			t.Errorf("headings: %q missing:\n%s", want, right)
		}
	}
	if m.outl.selNum != 12 || m.outl.selHead != -1 {
		t.Fatalf("opens on the newest turn: %+v", m.outl)
	}
	// Eight headings, then “+n more”.
	m, _ = outlineModel(t, outlineDayLong())
	key(t, m, "T")
	if v := rightPane(plain(m)); !strings.Contains(v, "\n        +2 more") || !strings.Contains(v, "\n        Why A") {
		t.Errorf("the cap of eight headings:\n%s", v)
	}
	// The footer offers the headings while the selected turn has some.
	key(t, m, "k", "k", "k", "k")
	if v := plain(m); !strings.Contains(v, "←/→ headings") {
		t.Errorf("turn 8 has headings:\n%s", v)
	}
}

// The selection is the turn by its number: a refresh that adds a turn and
// a heading leaves it where it was, and a turn that is gone moves it to the
// next one.
func TestOutlineKeepsSelectionAcrossRefresh(t *testing.T) {
	m, r := outlineModel(t, outlineDay())
	key(t, m, "T", "k", "k", "k", "k", "k", "k", "k", "k", "l") // turn 4, its first heading
	if o := m.outl; o.selNum != 4 || o.selHead != 0 {
		t.Fatalf("turn 4, heading 0: %+v", o)
	}
	sid := m.outl.sessionID
	// The running turn ends and a new one starts: two more turns.
	g := r.galleryConn
	last := g.transcripts[sid][len(g.transcripts[sid])-1].Seq
	es := append(g.transcripts[sid],
		attention.Entry{Seq: last + 1, Kind: kD, Text: "allow_once", TS: at(time.Minute)},
		attention.Entry{Seq: last + 2, Kind: kM, Text: "# Pushed\n\nDone.", TS: at(50 * time.Second)},
		attention.Entry{Seq: last + 3, Kind: kTE, Text: "end_turn", TS: at(40 * time.Second)},
		attention.Entry{Seq: last + 4, Kind: kP, Text: "One more thing", TS: at(30 * time.Second)})
	g.transcripts[sid] = es
	turns := g.turns[sid]
	g.turns[sid] = append(turns, store.Turn{Seq: last + 3, StartSeq: turns[len(turns)-1].Seq + 1, TS: at(40 * time.Second), StartedAt: at(9 * time.Minute)})
	// session.turn: the outline is asked for again, once per burst.
	_, cmd := m.Update(eventMsg{api.Event{Type: "session.turn", SessionID: sid}})
	drive(t, m, cmd, 0)
	if !m.outl.reloading {
		t.Fatalf("an event of the session refreshes the open outline")
	}
	drive(t, m, m.loadOutline(sid, false), 0)
	if o := m.outl; len(o.turns) != 13 || o.selNum != 4 || o.selHead != 0 {
		t.Fatalf("after the refresh %d turns, selection %d/%d", len(o.turns), o.selNum, o.selHead)
	}
	if v := plain(m); !strings.Contains(v, "13  One more thing") || !strings.Contains(v, "▶     The rounding") {
		t.Fatalf("the selection stays on turn 4's heading:\n%s", v)
	}
	// The selected turn is gone (a rewind forked the run): the next one.
	o := m.outl
	o.turns = append(o.turns[:3:3], o.turns[4:]...)
	o.syncSel()
	if o.selNum != 5 || o.selHead != -1 && o.selHead >= len(o.turns[3].Headings) {
		t.Fatalf("turn 4 is gone: %d/%d", o.selNum, o.selHead)
	}
}

func TestOutlineMoves(t *testing.T) {
	m, _ := outlineModel(t, outlineDay())
	key(t, m, "T", "k", "k", "k", "k", "k", "k", "k", "k")
	if o := m.outl; o.selNum != 4 {
		t.Fatalf("up eight times: %+v", o)
	}
	key(t, m, "l", "l", "l", "l")
	if o := m.outl; o.selHead != 2 { // three headings: it stops on the last
		t.Fatalf("→ stops on the last heading: %+v", o)
	}
	key(t, m, "j")
	if o := m.outl; o.selNum != 5 || o.selHead != -1 {
		t.Fatalf("↓ goes to the next turn, on its own row: %+v", o)
	}
	key(t, m, "k", "l", "h", "h")
	if o := m.outl; o.selNum != 4 || o.selHead != -1 {
		t.Fatalf("← steps back up to the turn: %+v", o)
	}
	key(t, m, "esc")
	if m.view != viewOverview || m.outl != nil {
		t.Fatalf("esc closes: view %v", m.view)
	}
}

// enter reads the turn in a pager, esc goes back to the list, where the
// selection stays; esc again closes it.
func TestOutlinePager(t *testing.T) {
	m, r := outlineModel(t, outlineDay())
	m.Update(winSize(140, 16)) // a turn longer than the pager
	key(t, m, "T", "k", "k", "k", "k", "k", "k", "k", "k", "enter")
	if m.view != viewPlan || m.plan == nil || m.plan.turn == nil {
		t.Fatalf("enter opens the pager: view %v", m.view)
	}
	if q := r.find(api.MSessionTranscript); len(q) == 0 || !strings.Contains(q[len(q)-1], `"before_seq":`) {
		t.Fatalf("the turn's entries come from the end of the turn: %v", q)
	}
	v := plain(m)
	for _, want := range []string{
		"outline Round tax per order · turn 4 of 12 · read only · 14:02–14:03",
		"Tax should be rounded per order, not per line item. Fix it and run the tests.",
		"» Tax should be rounded per order, not per line item. Fix it and run the tests.",
		"Read src/cart/tax.ts",
		"The rounding",
		"j/k scroll · space/b page · g/G top/end · esc back to the outline",
	} {
		if !strings.Contains(v, want) {
			t.Errorf("pager misses %q:\n%s", want, v)
		}
	}
	// Only this turn: not the one before or after.
	for _, no := range []string{"Round the shipping the same way", "I wrote three tests", "outline Round tax per order · turn 5"} {
		if strings.Contains(v, no) {
			t.Errorf("pager shows %q of another turn:\n%s", no, v)
		}
	}
	key(t, m, "G")
	if v := plain(m); !strings.Contains(v, "all cart tests pass") || !strings.Contains(v, "turn ended after 1m 40s · 2 files") || m.plan.scroll == 0 {
		t.Fatalf("G: the end of the turn:\n%s", v)
	}
	key(t, m, "g")
	if m.plan.scroll != 0 {
		t.Fatalf("g: the top")
	}
	key(t, m, "esc")
	if m.view != viewOutline || m.plan != nil || m.outl == nil || m.outl.selNum != 4 {
		t.Fatalf("esc goes back to the list with turn 4 selected: view %v, %+v", m.view, m.outl)
	}
	key(t, m, "q")
	if m.view != viewOverview {
		t.Fatalf("q closes the list: %v", m.view)
	}
	// A turn the agent started itself has no prompt: its entries start after the turn before.
	key(t, m, "T", "k", "k", "k", "enter")
	if v := plain(m); !strings.Contains(v, "turn 9 of 12") || !strings.Contains(v, "started by the agent") || !strings.Contains(v, "I formatted the totals") || strings.Contains(v, "Why does the cart") {
		t.Fatalf("the agent's own run:\n%s", v)
	}
}

// ↩ on a heading reads the turn scrolled to the message that holds it.
func TestOutlineHeadingJump(t *testing.T) {
	m, _ := outlineModel(t, outlineDay())
	m.Update(winSize(100, 12))
	key(t, m, "T", "k", "k", "k", "k", "k", "k", "k", "k", "l", "l", "enter")
	v := plain(m)
	lines := strings.Split(v, "\n")
	// The pager's body starts below the head (title, prompt, rule), with the
	// blank line above the heading's message.
	if len(lines) < 5 || strings.TrimSpace(lines[3]) != "" || strings.TrimSpace(lines[4]) != "Where it happens" || m.plan.scroll == 0 {
		t.Fatalf("the pager opens on “Where it happens” (scroll %d):\n%s", m.plan.scroll, v)
	}
	// Free scrolling goes on from there.
	key(t, m, "k")
	if !strings.Contains(plain(m), "orderTotal() now rounds once.") {
		t.Fatalf("k scrolls up from the heading:\n%s", plain(m))
	}
	// The first heading of the turn lands on its message too, below the prompt.
	key(t, m, "esc", "h", "h", "enter")
	if v := plain(m); m.plan == nil || !strings.Contains(v, "» Tax should be rounded") || m.plan.scroll != 0 {
		t.Fatalf("the turn row opens at the top:\n%s", v)
	}
}

func TestOutlineWithoutAgent(t *testing.T) {
	m, r := conceptModel(t, nil)
	pick(m, "board", "shop/old-banner")
	if it, ok := m.selected(); !ok || it.session != nil {
		t.Skipf("no workspace without an agent here: %+v", it)
	}
	key(t, m, "T")
	if m.view == viewOutline || len(r.find(api.MSessionOutline)) != 0 || !strings.Contains(m.flash, "no agent has run here yet") {
		t.Fatalf("T without an agent flashes: view %v flash %q", m.view, m.flash)
	}
}

// An archived workspace is read only.
func TestOutlineArchived(t *testing.T) {
	m, _ := archiveModel(t, nil, 140, 50)
	openArchivedRow(t, m, "shop", archTaxID)
	key(t, m, "T")
	if m.view == viewOutline || !strings.Contains(m.flash, "archived") {
		t.Fatalf("T on an archived row: view %v flash %q", m.view, m.flash)
	}
}

func TestOutlineWindow(t *testing.T) {
	turnAt := func(rows ...int) func(int) bool {
		return func(i int) bool {
			for _, r := range rows {
				if r == i {
					return true
				}
			}
			return false
		}
	}
	// Ten rows, turns at 0, 3, 6 and 8; room for six.
	isTurn := turnAt(0, 3, 6, 8)
	if top, n := outlineWindow(10, -1, 6, 9, isTurn); top != 5 || n != 5 { // the end: one line is the ↑
		t.Errorf("at the end: %d, %d", top, n)
	}
	if top, n := outlineWindow(10, 6, 6, 3, isTurn); top != 3 || n != 4 { // up to the selection, ↑ and ↓ out of the room
		t.Errorf("selection above: %d, %d", top, n)
	}
	if top, _ := outlineWindow(10, 0, 6, 8, isTurn); top < 4 { // down to it
		t.Errorf("selection below: %d", top)
	}
	if top, n := outlineWindow(5, -1, 6, 4, isTurn); top != 0 || n != 5 {
		t.Errorf("everything fits: %d, %d", top, n)
	}
}

// pagedConn answers session.transcript the way the daemon does: the last
// limit entries before a seq.
type pagedConn struct{ *recConn }

func (p pagedConn) Call(ctx context.Context, method string, params, result any) error {
	if method != api.MSessionTranscript {
		return p.recConn.Call(ctx, method, params, result)
	}
	b, _ := json.Marshal(params)
	var q api.SessionTranscriptParams
	json.Unmarshal(b, &q)
	p.recConn.Call(ctx, method, params, &api.SessionTranscriptResult{})
	var all []attention.Entry
	for _, e := range p.recConn.transcripts[q.Session] {
		if q.BeforeSeq == 0 || e.Seq < q.BeforeSeq {
			all = append(all, e)
		}
	}
	more := false
	if limit := cmp.Or(q.Limit, 200); len(all) > limit {
		all, more = all[len(all)-limit:], true
	}
	out, _ := json.Marshal(api.SessionTranscriptResult{Entries: all, More: more, LastSeq: int64(len(p.recConn.transcripts[q.Session]))})
	return json.Unmarshal(out, result)
}

// longRun is eight turns of many tool calls each: more than a page of the
// transcript (the TUI loads 300 entries) holds.
func longRun(calls int) []projSpec {
	ps := conceptDay()
	w := &ps[0].ws[0]
	var specs []outlineSpec
	for i := range 8 {
		sp := outlineSpec{prompt: fmt.Sprintf("Step %d of the migration\nwith a second line that stays out of the outline", i+1), answer: fmt.Sprintf("# Result %d\n\ndone", i+1), took: time.Minute}
		for j := range calls {
			sp.calls = append(sp.calls, fmt.Sprintf("Read src/m%d/f%d.ts", i+1, j))
		}
		specs = append(specs, sp)
	}
	w.transcript, w.turns = stagedOutline(specs, 5*time.Minute)
	w.beforeFirst = true
	return ps
}

// A turn older than the loaded transcript is read by paging back from its
// end, and only its own entries are shown.
func TestOutlinePagerPagesBack(t *testing.T) {
	g := &galleryConn{events: make(chan api.Event)}
	g.load(longRun(350))
	g.loadConcept()
	r := &recConn{galleryConn: g}
	m := newTestModel(func() (Conn, error) { return pagedConn{r}, nil })
	m.Update(winSize(140, 40))
	drive(t, m, m.Init(), 0)
	pick(m, "inbox", "shop/round-tax")
	drive(t, m, m.afterSelection(), 0)
	key(t, m, "T")
	if m.outl == nil || len(m.outl.turns) != 8 {
		t.Fatalf("outline: %+v", m.outl)
	}
	if n := len(m.transcripts[m.outl.sessionID].entries); n > 300 {
		t.Fatalf("the pane loaded only the tail, got %d entries", n)
	}
	before := len(r.find(api.MSessionTranscript))
	key(t, m, "k", "k", "k", "k", "k", "k", "enter") // turn 2
	v := plain(m)
	if !strings.Contains(v, "turn 2 of 8") || !strings.Contains(v, "» Step 2 of the migration") || !strings.Contains(v, "with a second line") {
		t.Fatalf("turn 2:\n%s", v)
	}
	if got := len(r.find(api.MSessionTranscript)) - before; got < 2 {
		t.Fatalf("turn 2 is longer than a page: %d page(s) back", got)
	}
	key(t, m, "G")
	if v := plain(m); !strings.Contains(v, "Result 2") || strings.Contains(v, "Step 3 of the migration") {
		t.Fatalf("the end of turn 2:\n%s", v)
	}
	if n := len(m.plan.turn.entries); n != 350+3 { // prompt, calls, answer, turn end
		t.Fatalf("turn 2 has %d entries", n)
	}
}

// Rewind names the turns older than the loaded transcript by the outline's
// prompts, and still puts the whole prompt back into the composer.
func TestRewindPromptsFromOutline(t *testing.T) {
	g := &galleryConn{events: make(chan api.Event)}
	g.load(longRun(120))
	g.loadConcept()
	r := &recConn{galleryConn: g}
	m := newTestModel(func() (Conn, error) { return pagedConn{r}, nil })
	m.Update(winSize(140, 40))
	drive(t, m, m.Init(), 0)
	pick(m, "inbox", "shop/round-tax")
	drive(t, m, m.afterSelection(), 0)
	key(t, m, "z")
	if len(r.find(api.MSessionOutline)) != 1 {
		t.Fatalf("one outline call when the rewind opens: %v", r.find(api.MSessionOutline))
	}
	v := plain(m)
	// The newest turns are in the loaded transcript (whole prompt); the
	// oldest come from the outline (its first line).
	if !strings.Contains(v, "turn 8  Step 8 of the migration with a second line") || !strings.Contains(v, "turn 2  Step 2 of the migration  ") ||
		!strings.Contains(v, "turn 1  Step 1 of the migration  ") {
		t.Fatalf("the oldest turns carry their prompts' first lines:\n%s", v)
	}
	// turn 8 is the newest, turn 1 the eighth row (before the first).
	key(t, m, "j", "j", "j", "j", "j", "j", "j", "enter")
	if v := plain(m); !strings.Contains(v, "to before turn 1") {
		t.Fatalf("before turn 1:\n%s", v)
	}
	key(t, m, "j", "enter") // conversation only: no confirm
	drive(t, m, nil, 0)
	if got := m.ta.Value(); !strings.Contains(got, "Step 1 of the migration\nwith a second line that stays out of the outline") {
		t.Fatalf("the composer gets the whole prompt: %q", got)
	}
}

// winSize is a window size message.
func winSize(w, h int) tea.WindowSizeMsg { return tea.WindowSizeMsg{Width: w, Height: h} }
