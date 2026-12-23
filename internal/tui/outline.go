package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
)

// T opens the outline of the selected workspace's shown run over the pane,
// as z opens the rewind (board 930): the turns oldest first, each with its
// prompt, its time and files, and under it the headings of the agent's
// reply. enter reads the turn in a pager (the live pane has no scroll
// state, so there is no jump), esc goes back to the list. It is
// session.outline, which covers the whole run, however much of it the pane
// has loaded.

// outlineHeadIndent is where a first-level heading stands: the prompt's
// column (cursor mark, turn number, gap); each further level steps in two
// cells.
const outlineHeadIndent = 6

// outlinePick is the open outline (viewOutline).
type outlinePick struct {
	it        item
	sessionID string
	turns     []api.OutlineTurn // oldest first
	loaded    bool
	err       string
	// selNum is the selected turn by its number, so a refresh that adds
	// the running turn or a heading leaves the selection where it was;
	// selHead is the heading under it (-1: the turn's own row).
	selNum, selHead int
	selSet          bool
	// top is the first row shown; -1 opens at the end. The view moves it
	// to keep the selection in view (it is only a scroll offset).
	top int
	// reloading: an event asked for a fresh outline that has not come yet.
	reloading bool
}

// outlineMsg is session.outline's answer.
type outlineMsg struct {
	sessionID string
	turns     []api.OutlineTurn
	err       error
	// forRewind: the answer is for the rewind picker (its prompts older than
	// the loaded transcript), not the outline.
	forRewind bool
}

func (m *Model) openOutline(it item) tea.Cmd {
	s := it.session
	if s == nil {
		return flash("no agent has run here yet – nothing to outline", true)
	}
	m.outl = &outlinePick{it: it, sessionID: s.ID, top: -1, selHead: -1}
	m.overlayFrom, m.view = m.view, viewOutline
	return m.loadOutline(s.ID, false)
}

// loadOutline asks for the session's outline.
func (m *Model) loadOutline(sid string, forRewind bool) tea.Cmd {
	return func() tea.Msg {
		var res api.SessionOutlineResult
		if err := m.call(api.MSessionOutline, api.SessionOutlineParams{Target: api.Target{Session: sid}}, &res); err != nil {
			return outlineMsg{sessionID: sid, err: err, forRewind: forRewind}
		}
		return outlineMsg{sessionID: sid, turns: res.Turns, forRewind: forRewind}
	}
}

// outlineReloadMsg is the debounced refresh while the outline is open.
type outlineReloadMsg struct{ sessionID string }

// applyOutline takes an answer of session.outline.
func (m *Model) applyOutline(msg outlineMsg) tea.Cmd {
	if msg.forRewind {
		if r := m.rew; r != nil && r.sessionID == msg.sessionID && msg.err == nil {
			r.outline = map[int]api.OutlineTurn{}
			for _, t := range msg.turns {
				r.outline[t.Number] = t
			}
		}
		return nil
	}
	o := m.outl
	if o == nil || o.sessionID != msg.sessionID {
		return nil
	}
	o.reloading = false
	if msg.err != nil {
		if !o.loaded {
			o.err = msg.err.Error()
		}
		return nil
	}
	o.err, o.turns, o.loaded = "", msg.turns, true
	o.syncSel()
	return nil
}

// outlineOnEvent refreshes the open outline, once per burst, when its
// session's turns or messages change.
func (m *Model) outlineOnEvent(e api.Event, kind string) tea.Cmd {
	o := m.outl
	if o == nil || o.reloading || e.SessionID != o.sessionID {
		return nil
	}
	switch e.Type {
	case bus.SessionTurn, bus.SessionStateChanged:
	case bus.SessionEvent:
		switch kind {
		case attention.KindPrompt, attention.KindMessage, attention.KindTurnEnd, attention.KindPermission, attention.KindDecision, attention.KindError:
		default:
			return nil
		}
	default:
		return nil
	}
	o.reloading = true
	sid := o.sessionID
	return m.after(300*time.Millisecond, func(time.Time) tea.Msg { return outlineReloadMsg{sid} })
}

// syncSel keeps the selection on its turn: the newest one the first time,
// then the turn selNum names, or the nearest one when it is gone.
func (o *outlinePick) syncSel() {
	if len(o.turns) == 0 {
		return
	}
	if !o.selSet {
		o.selNum, o.selHead, o.selSet = o.turns[len(o.turns)-1].Number, -1, true
		return
	}
	i := o.selIndex()
	o.selNum = o.turns[i].Number
	o.selHead = min(o.selHead, len(o.turns[i].Headings)-1)
}

// selIndex is the selected turn's index: the turn selNum names, else the
// first one after it, else the last.
func (o *outlinePick) selIndex() int {
	if len(o.turns) == 0 {
		return 0
	}
	if i := slices.IndexFunc(o.turns, func(t api.OutlineTurn) bool { return t.Number >= o.selNum }); i >= 0 {
		return i
	}
	return len(o.turns) - 1
}

// session is the run, as the board has it now.
func (o *outlinePick) session(m *Model) (it item) {
	if cur, ok := m.itemByRef(o.it.ref); ok && cur.session != nil && cur.session.ID == o.sessionID {
		return cur
	}
	return o.it
}

func (m *Model) outlineKey(key string) (tea.Model, tea.Cmd) {
	o := m.outl
	if o == nil {
		m.view = m.overlayFrom
		return m, m.afterSelection()
	}
	o.syncSel()
	switch key {
	case "q", "esc":
		m.view, m.outl = m.overlayFrom, nil
		return m, m.afterSelection()
	case "j", "down", "k", "up":
		if len(o.turns) == 0 {
			return m, nil
		}
		i := o.selIndex()
		if key == "j" || key == "down" {
			i++
		} else {
			i--
		}
		i = clamp(i, 0, len(o.turns)-1)
		o.selNum, o.selHead = o.turns[i].Number, -1
	case "l", "right":
		if len(o.turns) > 0 {
			if t := o.turns[o.selIndex()]; o.selHead < len(t.Headings)-1 {
				o.selHead++
			}
		}
	case "h", "left":
		o.selHead = max(-1, o.selHead-1)
	case "enter":
		if len(o.turns) == 0 {
			return m, nil
		}
		t := o.turns[o.selIndex()]
		var target *api.OutlineHeading
		if o.selHead >= 0 && o.selHead < len(t.Headings) {
			target = &t.Headings[o.selHead]
		}
		return m, m.openTurnPager(o, t, target)
	}
	return m, nil
}

// ---- the list ----

// outRow is one line of the list: the turn it belongs to (an index), and
// which part: the turn's own row, a heading (head >= 0), or a note line.
type outRow struct {
	turn int
	head int // outTurnRow, outFromRow, outMoreRow or a heading's index
}

const (
	outTurnRow = -1
	outFromRow = -2
	outMoreRow = -3
)

// outlineRows lists the lines of the list, oldest turn first.
func outlineRows(turns []api.OutlineTurn) []outRow {
	var rows []outRow
	for i, t := range turns {
		rows = append(rows, outRow{i, outTurnRow})
		if t.From != nil {
			rows = append(rows, outRow{i, outFromRow})
		}
		for h := range t.Headings {
			rows = append(rows, outRow{i, h})
		}
		if t.MoreHeadings > 0 {
			rows = append(rows, outRow{i, outMoreRow})
		}
	}
	return rows
}

// outlineView is T over the pane: the turns of the run.
func (m *Model) outlineView(w, h int) string {
	o := m.outl
	if o == nil {
		return ""
	}
	out := []string{truncate(sAccent.Render("Outline")+sDim.Render(" · "+wsTitle(o.it.ws)), w)}
	switch {
	case o.err != "":
		return fit(strings.Join(append(out, "", sErr.Render(truncate("! could not load the outline: "+o.err, w))), "\n"), w, h)
	case !o.loaded:
		return fit(strings.Join(append(out, "", sDim.Render("loading…")), "\n"), w, h)
	case len(o.turns) == 0:
		return fit(strings.Join(append(out, "", sDim.Render(wrap("no turns yet – the outline lists each prompt of the run with what the agent answered", w))), "\n"), w, h)
	}
	out = append(out, sDim.Render(truncate("the turns of this run, oldest first · ↩ reads one", w)))
	it := o.session(m)
	rows := outlineRows(o.turns)
	selTurn := o.selIndex()
	var selRow int
	if o.selHead >= 0 {
		selRow = slices.IndexFunc(rows, func(r outRow) bool { return r.turn == selTurn && r.head == o.selHead })
	} else {
		selRow = slices.IndexFunc(rows, func(r outRow) bool { return r.turn == selTurn && r.head == outTurnRow })
	}
	room := max(1, h-len(out))
	top, c := outlineWindow(len(rows), o.top, room, selRow, func(i int) bool { return rows[i].head == outTurnRow })
	o.top = top
	end := min(len(rows), top+c)
	if top > 0 {
		earlier := 0
		for _, r := range rows[:top] {
			if r.head == outTurnRow {
				earlier++
			}
		}
		out = append(out, sDim.Render(truncate("↑ "+plural(earlier, "earlier turn"), w)))
	}
	now := m.now()
	for i := top; i < end; i++ {
		out = append(out, m.outlineLine(o.turns[rows[i].turn], rows[i], w, i == selRow, it, now))
	}
	if end < len(rows) {
		later := 0
		for _, r := range rows[end:] {
			if r.head == outTurnRow {
				later++
			}
		}
		out = append(out, sDim.Render(truncate("↓ "+plural(later, "later turn"), w)))
	}
	return fit(strings.Join(out, "\n"), w, h)
}

// outlineWindow places the n rows in room lines: top is where the list was
// scrolled to (-1: the end), and it moves no further than keeping row sel
// in view; it never leaves a gap at the foot, and starts on a turn's own
// row (isTurn) where the selection stays in view. The lines for "↑ n
// earlier turns" and "↓ n later turns" come out of the room. It returns
// the first row and how many rows fit.
func outlineWindow(n, top, room, sel int, isTurn func(int) bool) (first, count int) {
	if n <= room {
		return 0, n
	}
	capacity := func(top int) int {
		c := room
		if top > 0 {
			c--
		}
		if top+c < n {
			c--
		}
		return max(1, c)
	}
	// lastTop is the first row of the last full window.
	lastTop := n - 1
	for lastTop > 0 && lastTop-1+capacity(lastTop-1) >= n {
		lastTop--
	}
	if top < 0 {
		top = n
	}
	top = min(clamp(top, 0, n-1), lastTop)
	for range 2 {
		switch c := capacity(top); {
		case sel < 0:
		case sel < top:
			top = sel
		case sel >= top+c:
			top = sel - c + 1
		}
	}
	top = min(clamp(top, 0, n-1), lastTop)
	if t := top; !isTurn(t) {
		for t > 0 && !isTurn(t) {
			t--
		}
		if sel < t+capacity(t) {
			top = t
		}
	}
	return top, min(capacity(top), n-top)
}

// outlineLine draws one row of the list in w cells.
func (m *Model) outlineLine(t api.OutlineTurn, r outRow, w int, selected bool, it item, now time.Time) string {
	line := func(plain string, styled string) string {
		if selected {
			return sSel.Render(cell("▶ "+plain, w))
		}
		return truncate("  "+styled, w)
	}
	switch {
	case r.head == outFromRow:
		who := truncate(cmp.Or(oneLine(t.From.Title), t.From.Workspace), max(10, w-outlineHeadIndent-5))
		return truncate(strings.Repeat(" ", outlineHeadIndent)+sDim.Render("from "+who), w)
	case r.head == outMoreRow:
		return truncate(strings.Repeat(" ", outlineHeadIndent+2)+sDim.Render(fmt.Sprintf("+%d more", t.MoreHeadings)), w)
	case r.head >= 0:
		hd := t.Headings[r.head]
		pad := strings.Repeat(" ", outlineHeadIndent-2+2*(max(1, hd.Level)-1))
		text := truncate(oneLine(hd.Text), max(4, w-len(pad)-2))
		return line(pad+text, pad+sDim.Render(text))
	}
	const tailW = 21
	pw := max(8, w-outlineHeadIndent-tailW)
	prompt := oneLine(t.Prompt)
	if t.SelfStarted {
		prompt = "started by the agent"
	}
	plainTail, tail := m.outlineTail(t, it, now)
	gap := strings.Repeat(" ", max(1, tailW-lipgloss.Width(plainTail)))
	num := fmt.Sprintf("%2d  ", t.Number)
	body := cell(prompt, pw)
	return line(num+body+gap+plainTail, num+body+gap+tail)
}

// outlineTail is a turn row's facts, plain and in colour: "1m 40s  2 files",
// "1m 12s  failed ✗", "waits for you  2m ●", "running  40s".
func (m *Model) outlineTail(t api.OutlineTurn, it item, now time.Time) (plain, styled string) {
	switch {
	case t.EndSeq == 0 && t.Waiting:
		since := ""
		if s := it.session; s != nil && s.StateSince > 0 {
			since = "  " + ago(s.StateSince, now)
		}
		plain = "waits for you" + since + " ●"
		return plain, sSignal.Render(plain)
	case t.EndSeq == 0:
		plain = "running"
		if t.StartedAt > 0 {
			plain += "  " + duration(max(0, now.Sub(time.UnixMilli(t.StartedAt))))
		}
		return plain, sDim.Render(plain)
	}
	var parts []string
	if t.EndedAt > t.StartedAt && t.StartedAt > 0 {
		parts = append(parts, duration(time.Duration(t.EndedAt-t.StartedAt)*time.Millisecond))
	}
	if t.Files > 0 {
		parts = append(parts, plural(t.Files, "file"))
	}
	if t.Failed {
		parts = append(parts, "failed")
	}
	plain = strings.Join(parts, "  ")
	styled = sDim.Render(plain)
	if t.Failed {
		plain += " ✗"
		styled += sDim.Render(" ") + sErr.Render("✗")
	}
	return plain, styled
}

// ---- the turn pager ----

// turnPager is the pager over one turn (↩ in the outline), the plan's
// pager in a planPager: the turn's entries, read only. The entries are a
// snapshot taken when it opened.
type turnPager struct {
	sid     string
	turn    api.OutlineTurn
	count   int // turns in the run
	entries []attention.Entry
	loaded  bool
	err     string
	// target is the heading the pager scrolls to once it is drawn.
	target *api.OutlineHeading
	// lines are the turn drawn at width lineW, and heads the line of each
	// message by its seq.
	lines []string
	lineW int
	heads map[int64]int
}

// turnPagerMsg is the turn's entries.
type turnPagerMsg struct {
	sid     string
	number  int
	entries []attention.Entry
	err     error
}

// openTurnPager is enter in the outline: the pager over the turn, its
// entries fetched by paging back from the turn's end.
func (m *Model) openTurnPager(o *outlinePick, t api.OutlineTurn, target *api.OutlineHeading) tea.Cmd {
	m.plan = &planPager{ref: o.it.ref, turn: &turnPager{sid: o.sessionID, turn: t, count: len(o.turns), target: target}}
	m.prevView, m.view = m.view, viewPlan
	// A turn begins at its prompt, or, for the agent's own run, after the
	// turn before.
	lo := int64(0)
	switch {
	case t.PromptSeq > 0:
		lo = t.PromptSeq - 1
	default:
		for _, p := range o.turns {
			if p.Number == t.Number-1 {
				lo = p.EndSeq
			}
		}
	}
	sid, hi, n := o.sessionID, t.EndSeq, t.Number
	return func() tea.Msg {
		before := int64(0)
		if hi > 0 {
			before = hi + 1
		}
		entries, err := m.entriesBack(sid, before, 12, func(first attention.Entry) bool { return first.Seq <= lo+1 })
		var in []attention.Entry
		for _, e := range entries {
			if e.Seq > lo && (hi == 0 || e.Seq <= hi) {
				in = append(in, e)
			}
		}
		return turnPagerMsg{sid: sid, number: n, entries: in, err: err}
	}
}

func (m *Model) applyTurnPager(msg turnPagerMsg) {
	p := m.plan
	if p == nil || p.turn == nil || p.turn.sid != msg.sid || p.turn.turn.Number != msg.number {
		return
	}
	tp := p.turn
	tp.loaded, tp.entries, tp.lineW = true, msg.entries, 0
	if msg.err != nil {
		tp.err = msg.err.Error()
	}
}

// turnLines draws the turn in w cells: the trail renderer's blocks, with
// every step shown, and the line each message starts at.
func (m *Model) turnLines(tp *turnPager, w int) []string {
	if tp.lineW == w && tp.lines != nil {
		return tp.lines
	}
	ac := m.agentsOf(tp.sid)
	ac.edits = m.editCounts(tp.sid, tp.entries)
	var lines []string
	heads := map[int64]int{}
	for _, b := range buildBlocksOf([]run{{entries: tp.entries}}, "", ac) {
		ls := renderBlock(b, ac, w)
		if len(ls) == 0 {
			continue
		}
		if b.entry != nil && b.entry.Kind == attention.KindMessage {
			start := len(lines)
			if b.gap {
				start++
			}
			heads[b.entry.Seq] = start
		}
		lines = append(lines, ls...)
	}
	tp.lines, tp.lineW, tp.heads = lines, w, heads
	return lines
}

// headingLine is the line of a heading: where its text stands in its
// message, else the message's first line.
func (tp *turnPager) headingLine(h api.OutlineHeading) int {
	start, ok := tp.heads[h.Seq]
	if !ok {
		return 0
	}
	for i := start; i < len(tp.lines); i++ {
		if strings.TrimSpace(ansi.Strip(tp.lines[i])) == h.Text {
			return i
		}
		if i > start+400 {
			break
		}
	}
	return start
}

// turnTimes words when the turn ran: "14:02–14:04", "since 14:02".
func turnTimes(t api.OutlineTurn, loc *time.Location) string {
	at := func(ms int64) string { return time.UnixMilli(ms).In(loc).Format("15:04") }
	switch {
	case t.StartedAt == 0:
		return ""
	case t.EndSeq == 0:
		return "since " + at(t.StartedAt)
	}
	return at(t.StartedAt) + "–" + at(cmp.Or(t.EndedAt, t.StartedAt))
}

func (m *Model) turnFoot(w int) []string {
	return []string{fitHint(hints(scopeTurn, "j", "space", "g", "esc"), "j/k scroll · g/G top/end · esc back", w)}
}

// turnScreen is the pager over a turn, w cells wide.
func (m *Model) turnScreen(w int) string {
	tp := m.plan.turn
	cw := min(w, planWidth)
	rule := lipgloss.NewStyle().Foreground(cBorder).Render(strings.Repeat("─", cw))
	where := "outline"
	if it, ok := m.itemByRef(m.plan.ref); ok {
		where += " " + wsTitle(it.ws)
	}
	meta := []string{fmt.Sprintf("turn %d of %d", tp.turn.Number, tp.count), "read only"}
	if t := turnTimes(tp.turn, m.now().Location()); t != "" {
		meta = append(meta, t)
	}
	prompt := oneLine(tp.turn.Prompt)
	if tp.turn.SelfStarted {
		prompt = "started by the agent"
	}
	head := []string{truncate(sBold.Render("outline")+sDim.Render(" "+strings.TrimPrefix(where, "outline ")+" · "+strings.Join(meta, " · ")), cw),
		truncate(sDim.Render(prompt), cw), rule}
	foot := m.turnFoot(cw)
	if m.flash != "" && m.mode == inputNone {
		foot[len(foot)-1] = truncate(m.flashText(), cw)
	}
	bodyH := m.planBodyHeight(len(foot))
	var lines []string
	switch {
	case tp.err != "":
		lines = []string{sErr.Render(truncate("! could not load the turn: "+tp.err, cw))}
	case !tp.loaded:
		lines = []string{sDim.Render("loading…")}
	default:
		lines = m.turnLines(tp, cw)
		if tp.target != nil { // land on the heading once, then scroll freely
			m.plan.scroll = max(0, tp.headingLine(*tp.target)-1)
			tp.target = nil
		}
	}
	top := clamp(m.plan.scroll, 0, max(0, len(lines)-bodyH))
	end := min(len(lines), top+bodyH)
	out := append([]string{}, head...)
	out = append(out, lines[top:end]...)
	for len(out) < 3+bodyH {
		out = append(out, "")
	}
	pos := fmt.Sprintf("lines %d–%d of %d · %d%%", min(top+1, len(lines)), end, len(lines), 100*end/max(1, len(lines)))
	more := ""
	if end < len(lines) {
		more = "more below"
	}
	out = append(out, sDim.Render(pos)+strings.Repeat(" ", max(1, cw-lipgloss.Width(pos)-lipgloss.Width(more)))+sDim.Render(more), rule)
	out = append(out, foot...)
	return strings.Join(out, "\n")
}

// turnKey takes the keys in the turn pager.
func (m *Model) turnKey(key string) (tea.Model, tea.Cmd) {
	pg := m.plan
	tp := pg.turn
	cw := min(m.width, planWidth)
	bodyH := m.planBodyHeight(len(m.turnFoot(cw)))
	last := 0
	if tp.loaded && tp.err == "" {
		last = max(0, len(m.turnLines(tp, cw))-bodyH)
	}
	switch key {
	case "q", "esc":
		m.planClose()
		return m, nil
	case "j", "down":
		pg.scroll++
	case "k", "up":
		pg.scroll--
	case "pgdown", "space", "f":
		pg.scroll += bodyH
	case "pgup", "b":
		pg.scroll -= bodyH
	case "g":
		pg.scroll = 0
	case "G":
		pg.scroll = last
	}
	pg.scroll = clamp(pg.scroll, 0, last)
	return m, nil
}
