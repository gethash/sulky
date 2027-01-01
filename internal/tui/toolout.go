package tui

import (
	"cmp"
	"fmt"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/supervisor"
)

// O walks the tool calls of the pane's run (board 912): a cursor on the
// trail's call lines, starting on the newest. A call opens to its last
// outputTail lines under it, indented behind a dim guide; an open call
// with more opens whole in the pager. What was opened stays open while the
// pane shows, the walk or not. The daemon keeps each call's output
// (session.tool_output, capped at 200 lines); the model fetches it when a
// call opens and again, while it is open, when events of the call arrive.

// outputTail is how many of an output's last lines a call shows open.
const outputTail = 10

// selMark leads the line under the walk's cursor until renderFollowing
// has found it; it is never drawn.
const selMark = ""

// toolOut is one tool call's output as the pane has it.
type toolOut struct {
	open    bool
	loading bool
	loaded  bool
	err     string
	text    string   // the output, without escape sequences: what Y copies
	rows    []string // its lines, tabs spread
	cut     int      // lines the daemon cut before the first
	reload  bool     // a refetch is queued (events of the call arrive in bursts)
	copyOut bool     // copy the output as soon as it is here (Y)
	shut    bool     // the person closed it: a failed command's card stays closed
	card    bool     // opened for its command, though it has no output
	auto    bool     // read for a card that opens by itself: events refetch it
}

// more is how many lines an open call leaves out: those above its last
// outputTail and those the daemon cut.
func (o *toolOut) more() int { return max(0, len(o.rows)-outputTail) + o.cut }

// set takes what the daemon answered.
func (o *toolOut) set(output string, cut int) {
	o.loaded, o.loading, o.err = true, false, ""
	o.text, o.cut = cleanOutput(output), cut
	o.rows = o.rows[:0]
	if o.text != "" {
		for _, l := range strings.Split(strings.TrimRight(o.text, "\n"), "\n") {
			o.rows = append(o.rows, strings.ReplaceAll(l, "\t", "    "))
		}
	}
}

// cleanOutput keeps what can be read: escape sequences, carriage returns
// and other control characters go (a terminal program may have coloured
// its lines or drawn a progress bar), tabs and line breaks stay.
func cleanOutput(s string) string {
	s = ansi.Strip(strings.ReplaceAll(s, "\r\n", "\n"))
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || !unicode.IsControl(r) {
			return r
		}
		return -1
	}, s)
}

// lines draws the open output under its call: "… n more" first, then the
// last outputTail lines, each behind the dim "│" guide, cut at the pane's
// edge. under is what stands before the call's glyph column (the trail's
// bar).
func (o *toolOut) lines(under string, w int) []string {
	guide := sDim.Render(under + " │ ")
	row := func(s string) string { return truncate(guide+s, w) }
	switch {
	case o.err != "":
		return []string{row(sErr.Render("! " + o.err))}
	case !o.loaded:
		return []string{row(sDim.Render("loading…"))}
	case len(o.rows) == 0 && o.cut == 0:
		return nil // O opens every call: those without output stay a line
	}
	var out []string
	if n := o.more(); n > 0 {
		out = append(out, row(sDim.Render(fmt.Sprintf("… %d more", n))))
	}
	for _, l := range o.rows[max(0, len(o.rows)-outputTail):] {
		out = append(out, row(linkified(l, sDim, mdOSC8)))
	}
	return out
}

// selectedLine is a call's line under the walk's cursor: reverse video
// across the pane (">" in place of its first space without colours); the
// only reverse line of the pane.
func selectedLine(line string, w int) string {
	plain := truncate(ansi.Strip(line), w)
	if noColor() {
		return selMark + ">" + strings.TrimPrefix(plain, " ")
	}
	return selMark + sSel.Render(padRight(plain, w))
}

// ---- state ----

// toolWalk is the walk (O): the workspace whose pane it is on and the
// call the cursor stands on.
type toolWalk struct {
	ref string
	sel string // tool call id
}

// toolOutOf is the output state of one call, created on first use.
func (m *Model) toolOutOf(sid, call string) *toolOut {
	if m.toolOuts == nil {
		m.toolOuts = map[string]map[string]*toolOut{}
	}
	if m.toolOuts[sid] == nil {
		m.toolOuts[sid] = map[string]*toolOut{}
	}
	o := m.toolOuts[sid][call]
	if o == nil {
		o = &toolOut{}
		m.toolOuts[sid][call] = o
	}
	return o
}

// paneTrail is what a session's pane draws its trail from; false while
// the transcript is not loaded.
func (m *Model) paneTrail(s *store.Session) ([]run, trailCtx, bool) {
	t := m.transcripts[s.ID]
	if t == nil || (!t.loaded && len(t.entries) == 0) {
		return nil, trailCtx{}, false
	}
	entries := t.entries
	if n := len(entries); n > 0 && entries[n-1].Kind == attention.KindError && s.LastError != "" {
		entries = entries[:n-1] // the header shows it
	}
	ac := m.agentsOf(s.ID)
	ac.harness = s.Harness
	ac.beside = m.besideID(s.ID)
	if tf := m.turns[s.ID]; tf != nil {
		ac.shared, ac.sharedWith = tf.shared, m.titlesOfRefs(s.SharedWith)
	}
	ac.edits = m.editCounts(s.ID, t.entries)
	ac.folds = m.folds[s.ID]
	ac.steps = true
	return m.sessionRuns(s, entries), ac, true
}

// walkNodesOf are the nodes the walk can stand on (calls, command runs,
// steps, ended thoughts), in the trail's order.
func (m *Model) walkNodesOf(s *store.Session) []*tnode {
	runs, ac, ok := m.paneTrail(s)
	if !ok {
		return nil
	}
	var out []*tnode
	for _, b := range buildBlocks(runs, "", ac) {
		if b.thought != nil && b.thought.walkable {
			out = append(out, b.thought)
		}
		walkNodes(b.run, func(n *tnode) {
			if n.walkable {
				out = append(out, n)
			}
		})
	}
	return out
}

// outsOf are the outputs the pane has read for a session's calls, open or
// not (a failed command's card is open until the person closes it).
func (m *Model) outsOf(sid string) map[string]*toolOut { return m.toolOuts[sid] }

// sessionOf is the session of an item by its id (nil: none listed).
func (m *Model) sessionOf(sid string) *store.Session {
	for _, it := range m.items {
		if it.session != nil && it.session.ID == sid {
			return it.session
		}
	}
	return nil
}

// autoFetch reads the outputs of the failed commands whose cards open by
// themselves, so they are there when the pane draws them.
func (m *Model) autoFetch(sid string) tea.Cmd {
	s := m.sessionOf(sid)
	if s == nil {
		return nil
	}
	var calls []string
	for _, n := range m.walkNodesOf(s) {
		if !n.auto {
			continue
		}
		if o := m.toolOuts[sid][n.callID]; o == nil || (!o.loaded && !o.loading && o.err == "" && !o.shut) {
			calls = append(calls, n.callID)
		}
	}
	for _, c := range calls {
		m.toolOutOf(sid, c).auto = true
	}
	return m.fetchOuts(sid, calls)
}

// walkSel is the call the cursor stands on in the pane of it ("" none).
func (m *Model) walkSel(it item) string {
	v := m.view
	if v == viewHelp {
		v = m.helpFrom
	}
	if w := m.walk; w != nil && w.ref == it.ref && (v == viewOverview || v == viewBoard) {
		return w.sel
	}
	return ""
}

// walkOn: the walk is on the selected workspace, in a list view.
func (m *Model) walkOn() bool {
	it, ok := m.selected()
	return ok && it.session != nil && m.walkSel(it) != ""
}

// ---- keys ----

// walkStart is O: the cursor goes on the newest call of the pane.
func (m *Model) walkStart(it item) tea.Cmd {
	s := it.session
	if s == nil {
		return flash("no agent here, so no tool calls to walk", true)
	}
	nodes := m.walkNodesOf(s)
	if len(nodes) == 0 {
		return flash("no tool calls in this run to walk", true)
	}
	start := nodes[len(nodes)-1]
	for i := len(nodes) - 1; i >= 0; i-- {
		if nodes[i].kind != "thought" { // a thought is a stop on the way, not the start
			start = nodes[i]
			break
		}
	}
	m.walk = &toolWalk{ref: it.ref, sel: start.callID}
	return nil
}

// foldLike reports whether a node of the walk opens in place, its calls or
// its words under it, rather than a call's output: a command run, a step, an
// ended thought.
func (n *tnode) foldLike() bool {
	return n.kind == "fold" || n.kind == "step" || n.kind == "thought"
}

// nodeWord names a node that opens in place, for the flash line.
func (n *tnode) nodeWord() string {
	switch n.kind {
	case "step":
		return "step"
	case "thought":
		return "thought"
	}
	return "run"
}

// walkKey takes the keys while the walk is on: the cursor, open and
// close, copy. Any other key goes on as usual, the cursor staying where it is.
func (m *Model) walkKey(key string) (tea.Cmd, bool) {
	it, ok := m.selected()
	if !ok || it.session == nil || m.walkSel(it) == "" {
		m.walk = nil
		return nil, false
	}
	s := it.session
	nodes := m.walkNodesOf(s)
	at := -1
	for i, n := range nodes {
		if n.callID == m.walk.sel {
			at = i
		}
	}
	if at < 0 {
		if len(nodes) == 0 {
			m.walk = nil
			return nil, false
		}
		at = len(nodes) - 1
	}
	cur := nodes[at]
	switch key {
	case "j", "down":
		m.walk.sel = nodes[min(at+1, len(nodes)-1)].callID
	case "k", "up":
		m.walk.sel = nodes[max(at-1, 0)].callID
	case "enter", "l", "right":
		m.walk.sel = cur.callID
		if cur.foldLike() {
			return m.foldOpen(s.ID, cur, key == "enter"), true
		}
		return m.callOpen(it, cur, key == "enter"), true
	case "h", "left":
		switch {
		case cur.foldLike():
			m.setFold(s.ID, cur.callID, false)
		case cur.isOpen(m.toolOuts[s.ID][cur.callID]):
			m.callClose(s.ID, cur)
		case cur.foldID != "":
			m.walk.sel = cur.foldID // a call already closed: up to its head
		}
	case "O":
		return m.allOpen(s, nodes), true
	case "y":
		if cur.kind == "thought" {
			return flash("a thought holds no commands to copy", true), true
		}
		if cur.foldLike() {
			if len(cur.fold.cmds) == 0 {
				return flash("this "+cur.nodeWord()+" holds no commands to copy", true), true
			}
			return copyFlash(strings.Join(cur.fold.cmds, "\n"), "the commands"), true
		}
		return copyFlash(cmp.Or(cur.command, cur.cmd, cur.text), "the command"), true
	case "Y":
		if cur.kind == "thought" {
			return flash("a thought has no output to copy", true), true
		}
		if cur.foldLike() {
			return flash("a "+cur.nodeWord()+" has no output of its own: open it and pick a call", true), true
		}
		return m.copyOutput(s.ID, cur.callID), true
	case "esc", "q":
		m.walk = nil
	default:
		return nil, false
	}
	return nil, true
}

// setFold opens or closes a command run.
func (m *Model) setFold(sid, id string, open bool) {
	if m.folds == nil {
		m.folds = map[string]map[string]bool{}
	}
	if m.folds[sid] == nil {
		m.folds[sid] = map[string]bool{}
	}
	if open {
		m.folds[sid][id] = true
	} else {
		delete(m.folds[sid], id)
	}
}

// foldOpen is enter or → on a command run: its calls come into view, the
// failed commands among them with their cards open. enter on an open one
// closes it.
func (m *Model) foldOpen(sid string, n *tnode, toggle bool) tea.Cmd {
	if m.folds[sid][n.callID] {
		if toggle {
			m.setFold(sid, n.callID, false)
		}
		return nil
	}
	m.setFold(sid, n.callID, true)
	return m.autoFetch(sid)
}

// callClose closes a call's card; a failed command's stays closed.
func (m *Model) callClose(sid string, n *tnode) {
	o := m.toolOutOf(sid, n.callID)
	o.open, o.shut = false, n.auto
}

// callOpen opens the call: an execute call's command and facts, then its
// output; on one that is open already it reads the whole output in the pager
// when there is more (enter or →), and enter closes one that has no more.
func (m *Model) callOpen(it item, n *tnode, toggle bool) tea.Cmd {
	sid := it.session.ID
	o := m.toolOutOf(sid, n.callID)
	if !n.isOpen(o) {
		card := n.cardWorthy(m.width)
		if o.loaded && len(o.rows)+o.cut == 0 && !card {
			return flash("this call put out nothing", true)
		}
		o.open, o.shut, o.card = true, false, card
		if o.loaded {
			return nil
		}
		return m.fetchOuts(sid, []string{n.callID})
	}
	switch {
	case o.loaded && o.more() > 0:
		return m.outPagerOpen(it, n)
	case toggle && o.loaded:
		m.callClose(sid, n)
	}
	return nil
}

// allOpen is O inside the walk: every command run and every call opens;
// when everything that has something to show is open already, they close.
func (m *Model) allOpen(s *store.Session, nodes []*tnode) tea.Cmd {
	sid := s.ID
	allOpen := true
	for _, n := range nodes {
		if n.foldLike() {
			allOpen = allOpen && m.folds[sid][n.callID]
			continue
		}
		o := m.toolOuts[sid][n.callID]
		if o == nil || (!o.loaded && o.err == "") || (len(o.rows)+o.cut > 0 && !n.isOpen(o)) {
			allOpen = false
		}
	}
	if allOpen {
		byID := map[string]*tnode{}
		for _, n := range nodes {
			byID[n.callID] = n
			if n.foldLike() {
				m.setFold(sid, n.callID, false)
			}
			if o := m.toolOuts[sid][n.callID]; o != nil {
				o.open, o.shut = false, n.auto
			}
		}
		// The cursor's run or step closes: it goes to the outermost head.
		for n := byID[m.walk.sel]; n != nil && n.foldID != ""; n = byID[n.foldID] {
			m.walk.sel = n.foldID
		}
		return nil
	}
	// A step opened shows the command runs inside it: they open too.
	for opened := true; opened; {
		opened = false
		for _, n := range nodes {
			if n.foldLike() && !m.folds[sid][n.callID] {
				m.setFold(sid, n.callID, true)
				opened = true
			}
		}
		if opened {
			nodes = m.walkNodesOf(s)
		}
	}
	var fetch []string
	for _, n := range m.walkNodesOf(s) { // the runs just opened show their calls
		if n.foldLike() {
			continue
		}
		o := m.toolOutOf(sid, n.callID)
		o.open, o.shut, o.card = true, false, n.cardWorthy(m.width)
		if !o.loaded {
			fetch = append(fetch, n.callID)
		}
	}
	return m.fetchOuts(sid, fetch)
}

// copyFlash puts text on the clipboard through the terminal (OSC 52) and
// says so.
func copyFlash(text, what string) tea.Cmd {
	return tea.Batch(tea.SetClipboard(text), flash("copied "+what+" (OSC 52: the terminal may ask first)", false))
}

// copyOutput is Y: the call's output, fetched first when it is not here.
func (m *Model) copyOutput(sid, call string) tea.Cmd {
	o := m.toolOutOf(sid, call)
	switch {
	case o.loaded && o.text == "":
		return flash("this call put out nothing", true)
	case o.loaded:
		return copyFlash(o.text, "the output")
	}
	o.copyOut = true
	return m.fetchOuts(sid, []string{call})
}

// ---- fetching ----

// toolOutMsg is what session.tool_output answered for some calls.
type toolOutMsg struct {
	sid  string
	outs map[string]api.SessionToolOutputResult
	errs map[string]string
}

// toolOutReloadMsg asks for one call's output again.
type toolOutReloadMsg struct{ sid, call string }

// fetchOuts asks the daemon for the outputs of calls, one after the
// other, and answers them in one message.
func (m *Model) fetchOuts(sid string, calls []string) tea.Cmd {
	if len(calls) == 0 {
		return nil
	}
	for _, c := range calls {
		if o := m.toolOutOf(sid, c); !o.loaded {
			o.loading = true
		}
	}
	return func() tea.Msg {
		msg := toolOutMsg{sid: sid, outs: map[string]api.SessionToolOutputResult{}, errs: map[string]string{}}
		for _, c := range calls {
			var res api.SessionToolOutputResult
			if err := m.call(api.MSessionToolOutput, api.SessionToolOutputParams{Target: api.Target{Session: sid}, ToolCallID: c}, &res); err != nil {
				msg.errs[c] = err.Error()
				continue
			}
			msg.outs[c] = res
		}
		return msg
	}
}

// applyToolOut stores what arrived; a Y that waited for it copies now.
func (m *Model) applyToolOut(msg toolOutMsg) tea.Cmd {
	var cmds []tea.Cmd
	for c, res := range msg.outs {
		o := m.toolOutOf(msg.sid, c)
		o.set(res.Output, res.OutputCut)
		if len(msg.outs)+len(msg.errs) == 1 && o.open && o.text == "" && !o.copyOut && !o.card {
			o.open = false // opened alone, and nothing to show
			cmds = append(cmds, flash("this call put out nothing", true))
		}
		if o.copyOut {
			o.copyOut = false
			if o.text == "" {
				cmds = append(cmds, flash("this call put out nothing", true))
			} else {
				cmds = append(cmds, copyFlash(o.text, "the output"))
			}
		}
	}
	for c, e := range msg.errs {
		o := m.toolOutOf(msg.sid, c)
		if o.loaded {
			continue // keep what was read
		}
		o.loading, o.err = false, "no output: "+e
		if o.copyOut {
			o.copyOut = false
			cmds = append(cmds, flash("no output: "+e, true))
		}
	}
	return tea.Batch(cmds...)
}

// toolEvent is what a live event of a call does to the outputs the model
// has: an open output is fetched again once the burst of events is over,
// a closed one is dropped (it would be stale when it opens next).
func (m *Model) toolEvent(e api.Event) tea.Cmd {
	byCall := m.toolOuts[e.SessionID]
	if len(byCall) == 0 {
		return nil
	}
	d, ok := decodeData[supervisor.SessionEventData](e.Data)
	if !ok || d.ToolCallID == "" {
		return nil
	}
	o := byCall[d.ToolCallID]
	switch {
	case o == nil:
		return nil
	case !o.open && !o.copyOut && !(o.auto && !o.shut):
		if o.shut { // the person closed a card that opens by itself: keep that
			o.loaded, o.text, o.rows = false, "", nil
		} else {
			delete(byCall, d.ToolCallID)
		}
		return nil
	case o.reload:
		return nil
	}
	o.reload = true
	sid, call := e.SessionID, d.ToolCallID
	return m.after(150*time.Millisecond, func(time.Time) tea.Msg { return toolOutReloadMsg{sid, call} })
}

// ---- the pager ----

// outPager is the pager over one call's whole output (enter on an open
// call with more): the plan's pager, read from the model each time so a
// call that is still running shows what it put out since.
type outPager struct {
	sid, call string
	title     string // the command
}

// outPagerOpen is enter on an open call with more.
func (m *Model) outPagerOpen(it item, n *tnode) tea.Cmd {
	m.plan = &planPager{ref: it.ref, out: &outPager{sid: it.session.ID, call: n.callID, title: cmp.Or(n.command, n.cmd, n.text)}}
	m.prevView, m.view = m.view, viewPlan
	return nil
}

// lines are the output as the pager shows it: the daemon's cut first.
func (p *outPager) lines(o *toolOut, w int) []string {
	var out []string
	if o == nil {
		return out
	}
	if o.cut > 0 {
		out = append(out, sDim.Render(fmt.Sprintf("… %d lines cut", o.cut)))
	}
	for _, l := range o.rows {
		out = append(out, linkified(truncate(l, w), sPlain, mdOSC8))
	}
	return out
}

// walkFoot is the footer while the walk is on: a command run is a node, y
// takes its commands, Y nothing.
func (m *Model) walkFoot() string {
	switch {
	case m.walk != nil && strings.HasPrefix(m.walk.sel, thoughtPrefix):
		return hint(scopeWalk, "j", "node") + " · " + hints(scopeWalk, "enter", "h", "O") + " · " + hint(scopeWalk, "esc")
	case m.walk != nil && (strings.HasPrefix(m.walk.sel, foldPrefix) || strings.HasPrefix(m.walk.sel, stepPrefix)):
		return hint(scopeWalk, "j", "node") + " · " + hints(scopeWalk, "enter", "h", "O") + " · " + hint(scopeWalk, "y", "commands") + " · " + hint(scopeWalk, "esc")
	}
	return hints(scopeWalk, "j", "enter", "h", "O", "y", "Y", "esc")
}

// sPlain draws text in the terminal's own ink.
var sPlain = lipgloss.NewStyle()

func (m *Model) outLive(p *outPager) *toolOut { return m.toolOuts[p.sid][p.call] }

// outFoot is the output pager's foot, below the rule.
func (m *Model) outFoot(w int) []string {
	return []string{fitHint(hints(scopeOutput, "j", "space", "g", "y", "esc"), "j/k scroll · y copy · q close", w)}
}

// outScreen is the pager over a call's output, w cells wide.
func (m *Model) outScreen(w int) string {
	p := m.plan.out
	cw := min(w, planWidth)
	rule := lipgloss.NewStyle().Foreground(cBorder).Render(strings.Repeat("─", cw))
	o := m.outLive(p)
	lines := p.lines(o, cw)
	count := ""
	if o != nil && o.loaded {
		count = fmt.Sprintf(" · output · %d lines", len(o.rows)+o.cut)
	}
	where := ""
	if it, ok := m.itemByRef(m.plan.ref); ok {
		where = wsTitle(it.ws) + " · " + cmp.Or(it.project, it.projectID)
	}
	foot := m.outFoot(cw)
	if m.flash != "" && m.mode == inputNone {
		foot[len(foot)-1] = truncate(m.flashText(), cw)
	}
	bodyH := m.planBodyHeight(len(foot))
	top := clamp(m.plan.scroll, 0, max(0, len(lines)-bodyH))
	end := min(len(lines), top+bodyH)
	out := []string{truncate(sBold.Render(firstLine(p.title))+sDim.Render(count), cw), truncate(sDim.Render(where), cw), rule}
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

// outKey takes the keys in the output pager.
func (m *Model) outKey(key string) (tea.Model, tea.Cmd) {
	pg := m.plan
	p := pg.out
	cw := min(m.width, planWidth)
	bodyH := m.planBodyHeight(len(m.outFoot(cw)))
	last := max(0, len(p.lines(m.outLive(p), cw))-bodyH)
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
	case "y":
		return m, m.copyOutput(p.sid, p.call)
	}
	pg.scroll = clamp(pg.scroll, 0, last)
	return m, nil
}
