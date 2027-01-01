package tui

import (
	"cmp"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

// ↩ on a subagent opens it beside the workspace's pane when the
// terminal is wide enough, so the call that waits can be answered and the
// agent prompted while you watch; a strip line at the pane's foot names
// the subagents of the running turn; t in the list shows the turn over
// time.

// besideMin is the narrowest terminal that splits; below it the subagent
// covers the pane.
const besideMin = 120

// quietAfter is how long a running subagent may send nothing before the
// strip line and the timeline call it quiet.
const quietAfter = time.Minute

// beside: one subagent is open beside its workspace's pane (or widened
// over it).
func (m *Model) beside() bool {
	return m.view == viewSubagent && m.focus != nil && m.width >= besideMin
}

// besideID is the subagent open beside the pane of session sessionID ("":
// none), whose head in that pane's trail reads "beside →".
func (m *Model) besideID(sessionID string) string {
	if f := m.focus; m.beside() && !f.wide && f.sessionID == sessionID {
		return f.agent.ID
	}
	return ""
}

// currentItem is it as the last snapshot has it (its approvals answered
// since, say); it itself when the row is gone.
func (m *Model) currentItem(it item) item {
	for _, x := range m.items {
		if x.key() == it.key() {
			return x
		}
	}
	for _, x := range m.items {
		if !x.header && x.ref == it.ref && it.ref != "" {
			return x
		}
	}
	return it
}

// splitView is the screen while a subagent is open beside the pane: the
// workspace's pane on the left half, the subagent on the right; widened,
// the subagent alone.
func (m *Model) splitView(h int) string {
	f := m.focus
	if f.wide {
		return m.focusView(m.width, h)
	}
	leftW := m.width/2 - 1
	rightW := m.width - leftW - 1
	left := m.sessionPane(m.currentItem(f.it), leftW, h, f.wsSide)
	right := m.focusView(rightW, h)
	return lipgloss.JoinHorizontal(lipgloss.Top, fit(left, leftW, h), vrule(h), fit(right, rightW, h))
}

// besideFoot is the footer of the split: the workspace's keys (bold while
// its side has them), then how to switch sides and close.
func (m *Model) besideFoot() string {
	f := m.focus
	if f.wide {
		return sDim.Render(hint(scopeSubagent, "w", "or", "esc", "back", "to", "the", "split"))
	}
	it := m.currentItem(f.it)
	var keys []string
	if _, ok := questionOf(it); ok {
		keys = append(keys, hint(scopeBeside, "a", "answer"), hint(scopeBeside, "x", "skip"))
	} else if len(it.approvals) > 0 {
		keys = append(keys, hint(scopeBeside, "a"), hint(scopeBeside, "A"), hint(scopeBeside, "x"))
	}
	switch s := it.session; {
	case s == nil || s.EndedAt != 0:
		keys = append(keys, hint(scopeBeside, "p", "write"))
	case s.State == attention.AwaitingInput:
		keys = append(keys, hint(scopeBeside, "p", "answer"))
	default:
		keys = append(keys, hint(scopeBeside, "p"))
	}
	if m.canCompact(it.session) {
		keys = append(keys, hint(scopeBeside, "Z"))
	}
	style := sDim
	if f.wsSide {
		style = sBold
	}
	return style.Render(strings.Join(keys, " · ")) + sDim.Render("   "+hint(scopeBeside, "tab")+" · "+hint(scopeBeside, "esc"))
}

// besideKey takes the keys while the workspace's side of the split has
// them: answer the call that waits, prompt the agent.
func (m *Model) besideKey(key string) (tea.Model, tea.Cmd) {
	f := m.focus
	switch key {
	case "tab":
		f.wsSide = false
	case "esc":
		return m, m.subUp()
	case "q":
		m.focus, m.subs = nil, nil
		m.view = m.overlayFrom
		return m, m.afterSelection()
	case "a", "A", "x":
		return m, m.decideKey(key, m.currentItem(f.it))
	case "p", "Z":
		return m, m.agentKey(key, m.currentItem(f.it))
	}
	return m, nil
}

// openSub shows one subagent: beside the pane where the terminal is wide
// enough, else over it.
func (m *Model) openSub(it item, sessionID string, a attention.Subagent) tea.Cmd {
	m.focus = &subFocus{it: it, sessionID: sessionID, agent: a, stack: []string{a.ID}}
	m.view = viewSubagent
	return m.loadFocus()
}

// showSub puts a in the open subagent's place; the list's selection
// follows.
func (m *Model) showSub(a attention.Subagent) tea.Cmd {
	f := m.focus
	f.agent, f.entries, f.loaded, f.err, f.reloading = a, nil, false, "", false
	if m.subs != nil {
		m.subs.selID = a.ID
	}
	return m.loadFocus()
}

// stepSub is [ and ]: the previous or next subagent in tree order.
func (m *Model) stepSub(dir int) tea.Cmd {
	f := m.focus
	list := m.subagents[f.sessionID]
	i := -1
	for j, a := range list {
		if a.ID == f.agent.ID {
			i = j
		}
	}
	j := i + dir
	if i < 0 && dir < 0 {
		j = -1
	}
	if j < 0 || j >= len(list) {
		if dir < 0 {
			return flash("this is the first subagent", true)
		}
		return flash("this is the last subagent", true)
	}
	f.stack = laneOpen(f.stack, list[j].ID, parentsOf(list))
	return m.showSub(list[j])
}

// subUp is esc on a subagent: back from widened to the split, then up to
// the subagent that started it where that was open, then the list.
func (m *Model) subUp() tea.Cmd {
	f := m.focus
	if f != nil && f.wide {
		f.wide = false
		return nil
	}
	if f != nil && len(f.stack) > 1 {
		up := f.stack[len(f.stack)-2]
		for _, a := range m.subagents[f.sessionID] {
			if a.ID == up {
				f.stack = f.stack[:len(f.stack)-1]
				return m.showSub(a)
			}
		}
	}
	m.focus = nil
	if m.subs != nil {
		m.view = viewSubagents
		return nil
	}
	m.view = m.overlayFrom
	return m.afterSelection()
}

func parentsOf(list []attention.Subagent) map[string]string {
	out := make(map[string]string, len(list))
	for _, a := range list {
		out[a.ID] = a.Parent
	}
	return out
}

// laneOpen is the stack of open subagents after opening id: the open ones
// that started it (directly or further up) stay below it, so esc steps
// back to them; anything else is replaced.
func laneOpen(stack []string, id string, parent map[string]string) []string {
	anc := map[string]bool{}
	for p := parent[id]; p != "" && p != id && !anc[p]; p = parent[p] {
		anc[p] = true
	}
	var keep []string
	for _, s := range stack {
		if !anc[s] {
			break
		}
		keep = append(keep, s)
	}
	return append(keep, id)
}

// ---- the strip line ----

// stripPart is one subagent on the strip line.
type stripPart struct {
	waits   bool
	task    string
	started int64         // unix ms
	ran     time.Duration // how long it has run
	call    string        // its newest call
	quiet   time.Duration // > 0: it has sent nothing for this long
	open    bool          // beside the pane now
}

// ownEntry: e comes from subagent a – by the id the daemon gives it, else
// by the tool call that started a.
func ownEntry(e attention.Entry, a attention.Subagent) bool {
	if e.Subagent != "" {
		return e.Subagent == a.ID
	}
	return a.Spawn != "" && e.Parent == a.Spawn
}

// isCall: a tool call (failed or asking) – what the strip line names.
func isCall(e attention.Entry) bool {
	switch e.Kind {
	case attention.KindToolCall, attention.EntryToolFailed, attention.KindPermission:
		return true
	}
	return false
}

// turnStart is when the session's running turn began; 0: none runs.
// Without the daemon's word the transcript tells: a prompt with no turn
// end after it.
func turnStart(s *store.Session, entries []attention.Entry) int64 {
	if s == nil || s.EndedAt != 0 {
		return 0
	}
	if s.TurnStartedAt > 0 {
		return s.TurnStartedAt
	}
	for i := len(entries) - 1; i >= 0; i-- {
		switch entries[i].Kind {
		case attention.KindTurnEnd:
			return 0
		case attention.KindPrompt:
			return entries[i].TS
		}
	}
	return 0
}

// live: it runs or waits for you.
func live(a attention.Subagent) bool {
	return a.EndedAt == 0 && (a.Status == attention.SubagentRunning || a.Status == attention.SubagentWaits)
}

// stripParts are the subagents that run or wait, whenever they started
// (a background subagent works on after its turn and through the turns
// the agent starts itself), the ones that wait first, then by their
// start; and how many subagents ended during the turn that began at
// start (0: none runs, none counted). None while nothing runs or waits.
func stripParts(list []attention.Subagent, entries []attention.Entry, start int64, now time.Time, open string) (parts []stripPart, done int) {
	for _, a := range list {
		if !live(a) {
			if start != 0 && a.StartedAt >= start {
				done++
			}
			continue
		}
		p := stripPart{waits: a.Status == attention.SubagentWaits, task: firstLine(cmp.Or(a.Task, a.Type, a.ID)), started: a.StartedAt,
			ran: now.Sub(time.UnixMilli(a.StartedAt)), open: a.ID == open}
		last := a.StartedAt
		for _, e := range entries {
			if !ownEntry(e, a) {
				continue
			}
			last = max(last, e.TS)
			if isCall(e) {
				p.call = firstLine(e.Text)
			}
		}
		if q := now.Sub(time.UnixMilli(last)); !p.waits && q >= quietAfter {
			p.quiet = q
		}
		parts = append(parts, p)
	}
	if len(parts) == 0 {
		return nil, 0
	}
	sort.SliceStable(parts, func(i, j int) bool {
		if parts[i].waits != parts[j].waits {
			return parts[i].waits
		}
		return parts[i].started < parts[j].started
	})
	return parts, done
}

// stripText is the strip line in w cells. Narrow panes drop the newest
// calls first, then shorten the tasks, then drop the times: every
// subagent keeps its place. Where even that does not fit, the line counts
// them.
func stripText(parts []stripPart, done, w int) string {
	sep := sDim.Render("  │  ")
	build := func(calls bool, n int, times bool) string {
		var b strings.Builder
		b.WriteString(sDim.Render("subagents "))
		for i, p := range parts {
			if i > 0 {
				b.WriteString(sep)
			}
			if p.waits {
				b.WriteString(sSignal.Render("⏸"))
			} else {
				b.WriteString(sOK.Render("●"))
			}
			name := p.task
			if n > 0 {
				name = truncate(name, n)
			}
			if p.open {
				name = sBold.Render(name)
			}
			b.WriteString(" " + name)
			if times {
				b.WriteString(sDim.Render(" " + duration(p.ran)))
			}
			switch {
			case !calls:
			case p.quiet > 0:
				b.WriteString(sDim.Render(" · ") + sWarn.Render("quiet "+duration(p.quiet)))
			case p.call != "":
				b.WriteString(sDim.Render(" · " + p.call))
			}
		}
		if done > 0 {
			b.WriteString(sep + sDim.Render(fmt.Sprintf("+%d done", done)))
		}
		return b.String()
	}
	for _, step := range []struct {
		calls bool
		n     int
		times bool
	}{{true, 0, true}, {false, 0, true}, {false, 22, true}, {false, 16, true}, {false, 12, true}, {false, 12, false}} {
		if out := build(step.calls, step.n, step.times); lipgloss.Width(out) <= w {
			return out
		}
	}
	waits := 0
	for _, p := range parts {
		if p.waits {
			waits++
		}
	}
	var counts []string
	if waits > 0 {
		counts = append(counts, sSignal.Render("⏸")+sDim.Render(fmt.Sprintf(" %d %s", waits, map[bool]string{true: "waits", false: "wait"}[waits == 1])))
	}
	if n := len(parts) - waits; n > 0 {
		counts = append(counts, sOK.Render("●")+sDim.Render(fmt.Sprintf(" %d %s", n, map[bool]string{true: "runs", false: "run"}[n == 1])))
	}
	if done > 0 {
		counts = append(counts, sDim.Render(fmt.Sprintf("+%d done", done)))
	}
	return truncate(sDim.Render("subagents ")+strings.Join(counts, sep), w)
}

// stripLine is the pane's last line while subagents run or wait: those of
// its running turn, or after the turn any that work on; "" otherwise.
func (m *Model) stripLine(s *store.Session, w int) string {
	t := m.transcripts[s.ID]
	if t == nil {
		return ""
	}
	parts, done := stripParts(m.subagents[s.ID], t.entries, turnStart(s, t.entries), m.now(), m.besideID(s.ID))
	if len(parts) == 0 {
		return ""
	}
	return stripText(parts, done, w)
}

// ---- the timeline ----

// tlLane is one row of the timeline: when it ran and what marks it.
type tlLane struct {
	start, end int64   // unix ms; end 0: it still runs
	asks       []int64 // when it asked you
	quiet      int64   // since when it has sent nothing (0: not quiet)
	failed     bool
}

// laneCells draws a lane over cols cells, t0 at the first and t1 at the
// last: ━ while it runs, ┄ from where it went quiet, ◆ where it asked
// you, then ○ (✕ failed) at its end, │ at t1 while it still runs.
func laneCells(l tlLane, t0, t1 int64, cols int) string {
	if cols <= 0 {
		return ""
	}
	cells := []rune(strings.Repeat(" ", cols))
	x := tlX(t0, t1, cols)
	end := l.end
	if end == 0 {
		end = t1
	}
	for i := x(l.start); i <= x(end); i++ {
		cells[i] = '━'
	}
	if l.quiet > 0 {
		for i := x(l.quiet); i <= x(end); i++ {
			cells[i] = '┄'
		}
	}
	for _, a := range l.asks {
		cells[x(a)] = '◆'
	}
	switch {
	case l.end == 0:
		cells[x(t1)] = '│'
	case l.failed:
		cells[x(l.end)] = '✕'
	default:
		cells[x(l.end)] = '○'
	}
	return string(cells)
}

// tlX maps a time to its cell.
func tlX(t0, t1 int64, cols int) func(int64) int {
	return func(t int64) int {
		if t1 <= t0 {
			return cols - 1
		}
		return clamp(int(math.Round(float64(t-t0)/float64(t1-t0)*float64(cols-1))), 0, cols-1)
	}
}

// tlLabel: 0:30, 12:00, 1h05.
func tlLabel(sec int64) string {
	if sec < 3600 {
		return fmt.Sprintf("%d:%02d", sec/60, sec%60)
	}
	return fmt.Sprintf("%dh%02d", sec/3600, sec%3600/60)
}

// axisLine labels the timeline's axis: every 30 s or coarser, so the
// labels fit with room between them, and end at t1 with end ("now"); a
// label that would run into it is left out.
func axisLine(t0, t1 int64, cols int, end string) string {
	if cols <= 0 {
		return ""
	}
	ax := []rune(strings.Repeat(" ", cols))
	total := max(t1-t0, 1)
	x := tlX(t0, t1, cols)
	endAt := max(0, cols-len([]rune(end)))
	labelW := len(tlLabel(total / 1000))
	step := int64(0)
	for _, s := range []int64{30, 60, 120, 180, 300, 600, 900, 1800, 3600, 7200, 10800, 21600, 43200, 86400} {
		if float64(s*1000)/float64(total)*float64(cols-1) >= float64(labelW+2) {
			step = s
			break
		}
	}
	if step > 0 {
		for sec := int64(0); sec*1000 <= total; sec += step {
			s := tlLabel(sec)
			at := x(t0 + sec*1000)
			if at+len(s) >= endAt-1 {
				continue
			}
			copy(ax[at:], []rune(s))
		}
	}
	copy(ax[endAt:], []rune(end))
	return string(ax)
}

// tlLegend names the timeline's marks.
const tlLegend = "━ runs  ◆ waits for you  ┄ quiet  ○ done  ✕ failed  │ now"

// subLane is a subagent's lane from its facts and its entries.
func subLane(a attention.Subagent, entries []attention.Entry, now time.Time) tlLane {
	l := tlLane{start: a.StartedAt, end: a.EndedAt, failed: a.Status == attention.SubagentFailed}
	last := a.StartedAt
	for _, e := range entries {
		if !ownEntry(e, a) {
			continue
		}
		if l.start == 0 {
			l.start = e.TS
		}
		last = max(last, e.TS)
		if e.Kind == attention.KindPermission {
			l.asks = append(l.asks, e.TS)
		}
	}
	if l.end == 0 && !live(a) {
		l.end = last // ended, its end not reported
	}
	if a.Status == attention.SubagentRunning && l.end == 0 && now.Sub(time.UnixMilli(last)) >= quietAfter {
		l.quiet = last
	}
	return l
}

// timelineView is t in the list: the agent and each subagent as a row in
// tree order with a bar over the turn.
func (m *Model) timelineView(w, h int) string {
	l := m.subs
	list := m.subagents[l.sessionID]
	var entries []attention.Entry
	if t := m.transcripts[l.sessionID]; t != nil {
		entries = t.entries
	}
	now := m.now()
	start := turnStart(m.currentItem(l.it).session, entries)
	t0 := start
	if t0 == 0 { // the last turn
		for i := len(entries) - 1; i >= 0; i-- {
			if entries[i].Kind == attention.KindPrompt {
				t0 = entries[i].TS
				break
			}
		}
	}
	t1 := now.UnixMilli()
	for _, a := range list {
		if a.StartedAt > 0 && (t0 == 0 || a.StartedAt < t0) {
			t0 = a.StartedAt
		}
	}
	end := "now"
	agent := tlLane{start: t0}
	for _, e := range entries {
		if e.TS < t0 || e.Subagent != "" || e.Parent != "" {
			continue
		}
		switch e.Kind {
		case attention.KindPermission:
			agent.asks = append(agent.asks, e.TS)
		case attention.KindTurnEnd:
			if start == 0 {
				agent.end = e.TS
			}
		}
	}
	if start == 0 { // the turn ended: the axis ends with it
		end, t1 = "end", max(t0, agent.end)
		for _, a := range list {
			t1 = max(t1, a.EndedAt, a.StartedAt)
		}
		if agent.end == 0 {
			agent.end = t1
		}
	}
	if t0 == 0 || t1 <= t0 {
		t0 = t1 - 1000
		agent.start = t0
	}

	words := duration(time.Duration(t1-t0) * time.Millisecond)
	switch {
	case start > 0 && t0 == start:
		words = "this turn · " + words + " so far"
	case start > 0:
		words += " so far"
	}
	out := []string{truncate(sSection.Render("Subagents")+sDim.Render(" · "+words)+"  "+sDim.Render("list · ")+sBold.Render("timeline"), w), ""}
	lab := clamp(w*2/5, 12, 26)
	cols := w - lab - 1
	if cols < 8 {
		lab, cols = max(1, w-9), 8
	}
	out = append(out, strings.Repeat(" ", lab+1)+sDim.Render(axisLine(t0, t1, cols, end)))
	mark := "▶ "
	if noColor() {
		mark = "> "
	}
	out = append(out, tlRow("  agent", laneCells(agent, t0, t1, cols), sDim, false, lab, w))
	sel := l.index(list)
	for i, a := range list {
		ln := subLane(a, entries, now)
		style := sDim
		switch {
		case ln.quiet > 0:
			style = sWarn
		case a.Status == attention.SubagentRunning && ln.end == 0:
			style = sOK
		}
		lead := "  "
		if i == sel {
			lead = mark
		}
		label := lead + strings.Repeat("  ", max(0, a.Depth-1)) + firstLine(cmp.Or(a.Task, a.Type, a.ID))
		out = append(out, tlRow(label, laneCells(ln, t0, t1, cols), style, i == sel, lab, w))
	}
	switch {
	case l.err != "":
		out = append(out, sErr.Render(truncate("! could not load the subagents: "+l.err, w)))
	case len(list) == 0:
		out = append(out, sDim.Render("loading…"))
	}
	out = append(out, "", sDim.Render(truncate(tlLegend, w)))
	return fit(strings.Join(out, "\n"), w, h)
}

// tlRow is one row of the timeline: its label in lab cells, then its
// cells in the row's style with the marks in their own; the selected row
// in reverse video.
func tlRow(label, cells string, style lipgloss.Style, sel bool, lab, w int) string {
	head := cell(label, lab) + " "
	if sel {
		return sSel.Render(cell(head+cells, w))
	}
	// The marks in their own styles, the rest in the row's; a stretch of
	// one style is rendered at once.
	kind := func(r rune) int {
		switch r {
		case ' ':
			return 0
		case '◆':
			return 1
		case '│':
			return 2
		case '✕':
			return 3
		}
		return 4
	}
	styles := map[int]lipgloss.Style{1: sSignal.UnsetBold(), 2: sAccent, 3: sErr, 4: style}
	var b strings.Builder
	b.WriteString(head)
	run := []rune(cells)
	for i := 0; i < len(run); {
		k, j := kind(run[i]), i
		for j < len(run) && kind(run[j]) == k {
			j++
		}
		if k == 0 {
			b.WriteString(string(run[i:j]))
		} else {
			b.WriteString(styles[k].Render(string(run[i:j])))
		}
		i = j
	}
	return b.String()
}
