package tui

import (
	"cmp"
	"slices"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/workspace"
)

// v opens the subagents of the selected workspace's run over the pane (t
// shows them over time); ↩ shows one of them – its task, its own trail,
// its report – beside the pane where the terminal is wide enough
// (sublanes.go), else over it. Nobody can write to a subagent, so there is
// no composer of its own.

// subList is the list (viewSubagents).
type subList struct {
	it        item
	sessionID string
	// selID is the selected subagent: a subagent that starts later is
	// inserted at the top (newest first), so a row index would move.
	selID string
	err   string // why the list could not be loaded
}

// index is the selected row of list: the first while none is selected or
// the selected one is gone.
func (l *subList) index(list []attention.Subagent) int {
	for i, a := range list {
		if a.ID == l.selID {
			return i
		}
	}
	return 0
}

// subFocus is one subagent's transcript (viewSubagent).
type subFocus struct {
	it        item
	sessionID string
	agent     attention.Subagent
	entries   []attention.Entry
	loaded    bool
	err       string
	reloading bool
	// stack are the open subagents, the one shown last: esc steps back to
	// the one below it, which started it.
	stack []string
	// wsSide: in the split the workspace's side has the keys; wide: the
	// subagent is widened over the whole screen.
	wsSide, wide bool
}

type subagentsMsg struct {
	sessionID string
	list      []attention.Subagent
	err       error
}

type subFocusMsg struct {
	sessionID, id string
	agent         *attention.Subagent
	entries       []attention.Entry
	err           error
}

type subReloadMsg struct{}

// loadSubagents fetches a session's subagents with their prompts and
// reports; session.subagent events keep them current after.
func (m *Model) loadSubagents(sessionID string) tea.Cmd {
	return func() tea.Msg {
		var res api.SessionSubagentsResult
		if err := m.call(api.MSessionSubagents, api.Target{Session: sessionID}, &res); err != nil {
			return subagentsMsg{sessionID: sessionID, err: err}
		}
		return subagentsMsg{sessionID: sessionID, list: res.Subagents}
	}
}

// noteSubagent takes a session.subagent event; the event leaves prompt and
// report out, so those stay as loaded.
func (m *Model) noteSubagent(sessionID string, a attention.Subagent) {
	list := m.subagents[sessionID]
	for i := range list {
		if list[i].ID == a.ID {
			a.Prompt, a.Report = cmp.Or(a.Prompt, list[i].Prompt), cmp.Or(a.Report, list[i].Report)
			list[i] = a
			m.subagents[sessionID] = list
			return
		}
	}
	m.subagents[sessionID] = orderSubagents(append(list, a))
}

// orderSubagents orders them as the app does (SubagentWords.ordered):
// top-level runs newest first, each followed by the runs it started (by
// parent), again newest first, at any depth. A run whose parent is not
// listed counts as top level; a cycle of parents neither hides nor
// repeats a run.
func orderSubagents(in []attention.Subagent) []attention.Subagent {
	newest := slices.Clone(in)
	sort.SliceStable(newest, func(i, j int) bool { return newest[i].StartedAt < newest[j].StartedAt })
	slices.Reverse(newest)
	known := map[string]bool{}
	for _, a := range newest {
		known[a.ID] = true
	}
	top := func(a attention.Subagent) bool { return a.Parent == "" || !known[a.Parent] || a.Parent == a.ID }
	kids := map[string][]attention.Subagent{}
	for _, a := range newest {
		if !top(a) {
			kids[a.Parent] = append(kids[a.Parent], a)
		}
	}
	out := make([]attention.Subagent, 0, len(newest))
	seen := map[string]bool{}
	var walk func(a attention.Subagent)
	walk = func(a attention.Subagent) {
		if seen[a.ID] {
			return
		}
		seen[a.ID] = true
		out = append(out, a)
		for _, c := range kids[a.ID] {
			walk(c)
		}
	}
	for _, a := range newest {
		if top(a) {
			walk(a)
		}
	}
	for _, a := range newest { // reachable only through a cycle
		walk(a)
	}
	return out
}

func (m *Model) agentsOf(sessionID string) trailCtx {
	ac := trailCtx{agents: map[string]attention.Subagent{}, now: m.now(), model: m.modelLabel, paths: m.pathsOf(sessionID)}
	for _, a := range m.subagents[sessionID] {
		ac.agents[a.ID] = a
	}
	return ac
}

// waitingOn is how many subagents the agent of a workspace waits on while
// it does nothing else (0: it works itself, or none runs): the newest
// entry of its own in the running turn starts a subagent, and subagents
// run or wait.
func (m *Model) waitingOn(it item) int {
	s := it.session
	if s == nil {
		return 0
	}
	t := m.transcripts[s.ID]
	if t == nil {
		return 0
	}
	spawns := map[string]bool{}
	var last *attention.Entry
	for i := range t.entries {
		e := &t.entries[i]
		if e.Kind == attention.KindSubagent && e.ToolCallID != "" {
			spawns[e.ToolCallID] = true
		}
		if e.Parent != "" && spawns[e.Parent] {
			continue // a subagent's own entry
		}
		switch e.Kind {
		case attention.KindDecision, attention.KindSystem:
			continue
		}
		last = e
	}
	if last == nil || last.Kind != attention.KindSubagent {
		return 0
	}
	n := 0
	if agents := m.subagents[s.ID]; len(agents) > 0 {
		for _, a := range agents {
			if a.Parent == "" && (a.Status == attention.SubagentRunning || a.Status == attention.SubagentWaits) {
				n++
			}
		}
		return n
	}
	for _, e := range t.entries {
		if e.Kind == attention.KindSubagent && (e.Parent == "" || !spawns[e.Parent]) &&
			(e.AgentStatus == "" || e.AgentStatus == attention.SubagentRunning || e.AgentStatus == attention.SubagentWaits) {
			n++
		}
	}
	return n
}

// pathsOf is what a session's paths are worded against: its workspace's
// folder, the agent's working directory.
func (m *Model) pathsOf(sessionID string) pathCtx {
	p := pathCtx{home: userHome()}
	for _, it := range m.items {
		if it.session != nil && it.session.ID == sessionID {
			p.root = it.ws.Path
			break
		}
	}
	return p
}

// subagentCount is how many subagents a run has: the loaded list, else
// the subagent entries of its transcript.
func (m *Model) subagentCount(sessionID string) int {
	if n := len(m.subagents[sessionID]); n > 0 {
		return n
	}
	n := 0
	if t := m.transcripts[sessionID]; t != nil {
		for _, e := range t.entries {
			if e.Kind == attention.KindSubagent {
				n++
			}
		}
	}
	return n
}

func (m *Model) openSubagents(it item) tea.Cmd {
	if it.session == nil {
		return flash("no agent has run here yet", true)
	}
	if m.subagentCount(it.session.ID) == 0 {
		return flash("no subagents in this run", true)
	}
	m.subs = &subList{it: it, sessionID: it.session.ID}
	m.overlayFrom, m.view = m.view, viewSubagents
	return m.loadSubagents(it.session.ID)
}

func (m *Model) subsKey(key string) (tea.Model, tea.Cmd) {
	l := m.subs
	if l == nil {
		m.view = m.overlayFrom
		return m, m.afterSelection()
	}
	list := m.subagents[l.sessionID]
	sel := l.index(list)
	switch key {
	case "esc", "q", "v":
		m.view, m.subs = m.overlayFrom, nil
		return m, m.afterSelection()
	case "t":
		m.subTimeline = !m.subTimeline
	case "j", "down", "k", "up":
		if len(list) == 0 {
			return m, nil
		}
		if key == "j" || key == "down" {
			sel = min(sel+1, len(list)-1)
		} else {
			sel = max(sel-1, 0)
		}
		l.selID = list[sel].ID
	case "enter", "right", "l":
		if sel >= len(list) {
			return m, nil
		}
		return m, m.openSub(l.it, l.sessionID, list[sel])
	case "x":
		if sel >= len(list) {
			return m, nil
		}
		return m, m.stopSubagent(l.sessionID, list[sel])
	}
	return m, nil
}

// stoppable: x stops it – the harness can cancel this subagent alone
// (Subagent.Cancellable: Claude with the child-session protocol) and it
// still runs or waits.
func stoppable(a attention.Subagent) bool { return a.Cancellable && !a.Ended() }

// stopSubagent is x: session.cancel_subagent for one subagent. It does
// not ask: nothing is lost, the agent's turn goes on and the
// agent answers the stop itself. The row reads cancelled once the agent
// reports it (session.subagent).
func (m *Model) stopSubagent(sessionID string, a attention.Subagent) tea.Cmd {
	switch {
	case a.Ended():
		return flash("the subagent has ended already", true)
	case !a.Cancellable:
		return flash("this agent can't stop one subagent alone", true)
	}
	done := "stopped the subagent “" + trunc(cmp.Or(a.Task, a.ID), 40) + "” – the agent goes on"
	return m.action(done, api.MSessionCancelSubagent, api.SessionCancelSubagentParams{Target: api.Target{Session: sessionID}, Subagent: a.ID})
}

func (m *Model) loadFocus() tea.Cmd {
	f := m.focus
	if f == nil {
		return nil
	}
	sid, id := f.sessionID, f.agent.ID
	return func() tea.Msg {
		var res api.SessionTranscriptResult
		err := m.call(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Session: sid}, Limit: 300, Subagent: id}, &res)
		return subFocusMsg{sessionID: sid, id: id, agent: res.Subagent, entries: res.Entries, err: err}
	}
}

func (m *Model) applyFocus(msg subFocusMsg) {
	f := m.focus
	if f == nil || f.sessionID != msg.sessionID || f.agent.ID != msg.id {
		return
	}
	f.loaded, f.reloading, f.err = true, false, ""
	if msg.err != nil {
		f.err = msg.err.Error()
		return
	}
	if msg.agent != nil {
		f.agent = *msg.agent
	}
	f.entries = msg.entries
}

func (m *Model) focusKey(key string) (tea.Model, tea.Cmd) {
	f := m.focus
	if f == nil {
		key = "esc"
	} else if m.beside() && f.wsSide && !f.wide {
		return m.besideKey(key)
	}
	switch key {
	case "esc", "h", "left":
		return m, m.subUp()
	case "tab":
		if m.beside() && !f.wide {
			f.wsSide = true
		}
	case "w":
		if m.beside() {
			f.wide = !f.wide
		}
	case "[", "]":
		return m, m.stepSub(map[string]int{"[": -1, "]": 1}[key])
	case "q":
		m.focus, m.subs = nil, nil
		m.view = m.overlayFrom
		return m, m.afterSelection()
	case "p":
		return m, flash("you can't write to a subagent – esc goes back to its agent", true)
	case "x":
		return m, m.stopSubagent(f.sessionID, f.agent)
	case "d":
		files := f.agent.Files
		if len(files) == 0 {
			return m, flash("this subagent changed no files", false)
		}
		ref, title := f.it.ref, "files of subagent · "+trunc(f.agent.Task, 40)
		return m, func() tea.Msg {
			var diffs []workspace.RepoDiff
			if err := m.call(api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: ref, Patch: true}, &diffs); err != nil {
				return flashMsg{err.Error(), true}
			}
			return diffMsg{title: title, ref: ref, diffs: onlyFiles(diffs, files)}
		}
	}
	return m, nil
}

// onlyFiles keeps the parts of the diffs that change one of files
// (absolute paths, as the agent named them).
func onlyFiles(diffs []workspace.RepoDiff, files []string) []workspace.RepoDiff {
	match := func(repoPath, rel string) bool {
		for _, f := range files {
			if f == rel || strings.HasSuffix(f, "/"+rel) || (repoPath != "" && f == strings.TrimSuffix(repoPath, "/")+"/"+rel) {
				return true
			}
		}
		return false
	}
	var out []workspace.RepoDiff
	for _, d := range diffs {
		var keep []string
		var b strings.Builder
		in := false
		for _, l := range strings.SplitAfter(d.Patch, "\n") {
			if strings.HasPrefix(l, "diff --git") {
				rel := strings.TrimSpace(l)
				if i := strings.LastIndex(rel, " b/"); i >= 0 {
					rel = rel[i+3:]
				}
				in = match(d.Path, rel)
				if in {
					keep = append(keep, rel)
				}
			}
			if in {
				b.WriteString(l)
			}
		}
		if len(keep) == 0 {
			continue
		}
		d.Files, d.Patch, d.Numstat = keep, b.String(), nil
		out = append(out, d)
	}
	return out
}

// subsView is the list: two rows per subagent – the task, then its status
// in words with time, tools and files – nested two cells per level; with
// t, the timeline instead.
func (m *Model) subsView(w, h int) string {
	if m.subTimeline {
		return m.timelineView(w, h)
	}
	l := m.subs
	list := m.subagents[l.sessionID]
	gutter := noColor()
	out := []string{truncate(sSection.Render("Subagents")+sDim.Render(" · "+wsTitle(l.it.ws))+"  "+sBold.Render("list")+sDim.Render(" · timeline"), w), ""}
	tokens := false
	sel := l.index(list)
	paths := m.pathsOf(l.sessionID)
	for i, a := range list {
		ind := strings.Repeat("  ", max(0, a.Depth-1))
		meta := subMeta(a, m.now())
		mark := " "
		if i == sel {
			mark = "▶"
		}
		l1 := mark + " " + ind + paths.shortPaths(firstLine(cmp.Or(a.Task, a.Type, a.ID)))
		st := subStatusWord(a.Status) // its time follows in meta
		if a.Tokens != nil {
			tokens = true
		}
		switch {
		case i == sel && gutter:
			out = append(out, truncate("> "+ind+paths.shortPaths(firstLine(cmp.Or(a.Task, a.ID))), w), truncate("  "+ind+ansi.Strip(st)+" · "+meta, w))
		case i == sel:
			out = append(out, sSel.Render(padRight(ansi.Strip(truncate(l1, w)), w)), sSel.Render(padRight(ansi.Strip(truncate("  "+ind+ansi.Strip(st)+" · "+meta, w)), w)))
		default:
			out = append(out, truncate(l1, w), truncate(sDim.Render("  "+ind)+st+sDim.Render(" · "+meta), w))
		}
	}
	switch {
	case l.err != "":
		out = append(out, sErr.Render(truncate("! could not load the subagents: "+l.err, w)))
	case len(list) == 0:
		out = append(out, sDim.Render("loading…"))
	}
	if !tokens {
		out = append(out, "", sDim.Render("tokens are not reported per subagent"))
	}
	return fit(strings.Join(out, "\n"), w, h)
}

// subStatusWord is the status alone, styled as subStatus does.
func subStatusWord(status string) string {
	switch status {
	case attention.SubagentRunning:
		return sDim.Render("running")
	case attention.SubagentDone:
		return sDim.Render("done")
	}
	return subStatus(status, 0, 0, time.Time{})
}

// subMeta: "2m · 9 tools · 0 files", with tokens where the harness reports
// them.
func subMeta(a attention.Subagent, now time.Time) string {
	var parts []string
	switch {
	case a.EndedAt > a.StartedAt && a.StartedAt > 0:
		parts = append(parts, duration(time.Duration(a.EndedAt-a.StartedAt)*time.Millisecond))
	case a.StartedAt > 0 && a.EndedAt == 0:
		parts = append(parts, ago(a.StartedAt, now))
	}
	parts = append(parts, plural(a.Tools, "tool"), plural(len(a.Files), "file"))
	if a.Tokens != nil {
		if n := a.Tokens.InputTokens + a.Tokens.OutputTokens; n > 0 {
			parts = append(parts, tokens(n)+" tokens")
		}
	}
	return strings.Join(parts, " · ")
}

// focusView is one subagent: the breadcrumb, its task, its own trail and
// what it changed. Beside the pane the breadcrumb says how it
// closes, the status follows the task, and its keys stand at its foot.
func (m *Model) focusView(w, h int) string {
	f := m.focus
	a := f.agent
	bes := m.beside()
	var head []string
	var chips []chip
	if s := f.it.session; s != nil {
		chips = append(chips, chip{text: agentName(s.Harness)})
	}
	if a.Model != "" {
		chips = append(chips, chip{text: cmp.Or(a.ModelName, a.Model)})
	}
	if bes {
		head = append(head, m.besideCrumb(w))
		st := subStatus(a.Status, a.StartedAt, a.EndedAt, m.now())
		if a.Status == attention.SubagentRunning || a.Status == attention.SubagentDone {
			st = subStatusWord(a.Status) // its time is a chip
		}
		task := truncate(firstLine(cmp.Or(a.Task, a.ID)), max(10, w-2-lipgloss.Width(st)))
		head = append(head, truncate(sBold.Render(task)+"  "+st, w))
		if t := subTime(a, m.now()); t != "" {
			chips = append(chips, chip{text: t})
		}
		chips = append(chips, chip{text: plural(a.Tools, "tool")})
		if len(a.Files) > 0 {
			chips = append(chips, chip{text: plural(len(a.Files), "file")})
		}
		if a.Tokens != nil && a.Tokens.InputTokens+a.Tokens.OutputTokens > 0 {
			chips = append(chips, chip{text: tokens(a.Tokens.InputTokens+a.Tokens.OutputTokens) + " tokens"})
		} else {
			chips = append(chips, chip{text: "tokens not reported per subagent"})
		}
	} else {
		head = append(head, truncate(sDim.Render(wsTitle(f.it.ws)+" ›")+sBold.Render(" subagent"), w))
		head = append(head, sBold.Render(wrap(firstLine(cmp.Or(a.Task, a.ID)), w)))
		st := ansi.Strip(subStatus(a.Status, a.StartedAt, a.EndedAt, m.now()))
		chips = append(chips, chip{text: st}, chip{text: plural(a.Tools, "tool")}, chip{text: plural(len(a.Files), "file")})
	}
	head = append(head, chipLines(chips, w)...)
	rule := lipgloss.NewStyle().Foreground(cBorder).Render(strings.Repeat("─", w))
	head = append(head, rule)
	if p := strings.TrimSpace(a.Prompt); p != "" {
		ls := strings.Split(wrap(p, w), "\n")
		if len(ls) > 4 {
			ls = append(ls[:3], truncate(ls[3]+" …", w))
		}
		head = append(head, sDim.Render("task from the agent"))
		head = append(head, ls...)
		head = append(head, rule)
	}
	var foot []string
	switch a.Status {
	case attention.SubagentDone, attention.SubagentFailed, attention.SubagentCancelled:
		end := "subagent " + a.Status
		if a.EndedAt > a.StartedAt && a.StartedAt > 0 {
			end += " after " + duration(time.Duration(a.EndedAt-a.StartedAt)*time.Millisecond)
		}
		foot = append(foot, sDim.Render("· "+end))
	}
	if bes && !f.wide && a.Status == attention.SubagentWaits && len(m.currentItem(f.it).approvals) > 0 {
		foot = append(foot, "", sDim.Render(truncate("the call that waits is answered on the left: "+hint(scopeBeside, "tab", "then")+" "+
			hint(scopeBeside, "a")+" · "+hint(scopeBeside, "x"), w)))
	}
	if len(a.Files) > 0 {
		names := make([]string, 0, len(a.Files))
		for _, p := range a.Files {
			names = append(names, relPath(p, f.it.ws.Path))
		}
		foot = append(foot, "", sDim.Render(truncate("it changed "+strings.Join(names, ", "), w)))
		if !bes { // beside, d is in its keys
			foot = append(foot, sDim.Render("d shows its files"))
		}
	}
	keys := ""
	if bes {
		keys = m.besideSubKeys(w)
	}
	bodyH := h - lipgloss.Height(strings.Join(head, "\n")) - len(foot) // a wrapped task takes several lines
	if keys != "" {
		bodyH -= 2
	}
	body := ""
	switch {
	case f.err != "":
		body = sErr.Render(wrap("! "+f.err, w))
	case !f.loaded:
		body = sDim.Render("loading…")
	case bodyH > 0:
		entries := f.entries
		if len(entries) == 0 && a.Report != "" {
			entries = []attention.Entry{{Kind: attention.KindMessage, Text: a.Report}}
		}
		body = renderRuns([]run{{entries: entries}}, a.Spawn, m.agentsOf(f.sessionID), w, bodyH)
	}
	parts := append(head, body)
	parts = append(parts, foot...)
	if keys != "" { // at the pane's foot
		out := strings.Split(strings.Join(parts, "\n"), "\n")
		for len(out) < h-1 {
			out = append(out, "")
		}
		return fit(strings.Join(append(out[:max(0, h-1)], keys), "\n"), w, h)
	}
	return fit(strings.Join(parts, "\n"), w, h)
}

// besideCrumb is the breadcrumb of a subagent beside the pane: the
// workspace, the open subagents that started it, then ▶ where its side has
// the keys, and how it closes.
func (m *Model) besideCrumb(w int) string {
	f := m.focus
	crumb := wsTitle(f.it.ws) + " › "
	for _, id := range f.stack[:max(0, len(f.stack)-1)] {
		for _, a := range m.subagents[f.sessionID] {
			if a.ID == id {
				crumb += truncate(firstLine(cmp.Or(a.Task, a.ID)), 20) + " › "
			}
		}
	}
	word := sBold.Render("subagent")
	if !f.wsSide || f.wide {
		word = sAccent.Render("▶ subagent")
	}
	how := " · esc closes"
	switch {
	case f.wide:
		how = " · esc back to the split"
	case len(f.stack) > 1:
		how = " · esc back" // to the one that started it, which the crumb names
	}
	return truncate(sDim.Render(crumb)+word+sDim.Render(how), w)
}

// besideSubKeys is the foot of a subagent beside the pane: its keys, bold
// while its side has them.
func (m *Model) besideSubKeys(w int) string {
	f := m.focus
	var keys []string
	if stoppable(f.agent) {
		keys = append(keys, hint(scopeSubagent, "x"))
	}
	if !f.wide { // widened, the footer says how it goes back
		keys = append(keys, hint(scopeSubagent, "w"))
	}
	keys = append(keys, hint(scopeSubagent, "]"))
	if len(f.agent.Files) > 0 {
		keys = append(keys, hint(scopeSubagent, "d"))
	}
	if !f.wide {
		keys = append(keys, hint(scopeSubagent, "esc", "close"))
	}
	style := sDim
	if !f.wsSide || f.wide {
		style = sBold
	}
	return style.Render(truncate(strings.Join(keys, " · "), w))
}

// subTime is how long it has run: "2m 10s", up to its end.
func subTime(a attention.Subagent, now time.Time) string {
	switch {
	case a.StartedAt == 0:
		return ""
	case a.EndedAt > a.StartedAt:
		return duration(time.Duration(a.EndedAt-a.StartedAt) * time.Millisecond)
	case a.EndedAt == 0:
		return duration(now.Sub(time.UnixMilli(a.StartedAt)))
	}
	return ""
}

// relPath shows an absolute path inside the workspace relative to it.
func relPath(p, root string) string {
	if root != "" {
		if rest, ok := strings.CutPrefix(p, strings.TrimSuffix(root, "/")+"/"); ok {
			return rest
		}
	}
	return p
}
