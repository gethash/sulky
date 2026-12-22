package tui

import (
	"cmp"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// Archived workspaces. w archives any workspace after a dry run
// (workspace.archive_check); on your folder (main) it clears the folder
// conversation. Each open project in
// Projects ends with a dim "archived · n" line; unfolded, one dim row per
// archived workspace, newest first. Its pane is read only: every run from
// the first, paged as you scroll up, d its turns' diffs, R restores it as a
// new workspace. Everything is read by the archived workspace's id: names
// repeat once a workspace is archived.

// archivedPage is how many archived workspaces one workspace.list asks
// for; the next page loads when the selection reaches the last row.
const archivedPage = 50

// archRunsPage is how many runs of an archived workspace one page loads.
const archRunsPage = 6

// archList is a project's archived workspaces as far as loaded, the most
// recently archived first.
type archList struct {
	wss     []store.Workspace
	more    bool // the last page was full: older ones may follow
	loading bool
	// sig are the project's active workspaces when the list was asked for:
	// when they change (an archive, a restore), it is asked for again.
	sig string
}

// archPane is the read-only pane of an archived workspace.
type archPane struct {
	sessions []store.Session // as loaded, newest first
	entries  map[string][]attention.Entry
	// restored are the archived workspaces the runs reach beyond this one
	// (it was restored from them), by id.
	restored map[string]store.Workspace
	more     bool // older runs are left to load
	loading  bool
	loaded   bool
	err      string
	scroll   int // lines scrolled up from the end
}

// restoreState is R: what the dry run said, and what the person changes.
type restoreState struct {
	ws     store.Workspace // the archived workspace
	name   string
	prompt string
	// place is where it works (api.PlaceNew, PlaceBranch, PlaceDirect;
	// tab cycles it as N's form does), branch the branch every repo works
	// on ("": the archived one's, else sulky/<name>; b types it).
	place  string
	branch string
	repos  []api.RestoredRepo
	taken  string // the name an active workspace holds: the small form
	// held is the branch that holds other work (the field opens again
	// with a free one); refused is the dry run's refusal of the place or
	// branch chosen, shown until they change.
	held    string
	refused string
	editing string // "", "name", "branch" or "prompt"
	// plan counts the changes to the place and branch: a dry run's answer
	// carries the count it was asked with, and one overtaken by a later
	// change (tab pressed again while it ran) is dropped.
	plan int
}

// params is workspace.restore for what R shows.
func (r *restoreState) params(dry bool) api.WorkspaceRestoreParams {
	return api.WorkspaceRestoreParams{Workspace: r.ws.ID, Name: r.name, Prompt: r.prompt, Place: r.place, Branch: r.branch, DryRun: dry}
}

type archListMsg struct {
	project, sig string
	before       int64
	wss          []store.Workspace
	err          error
}

type archPaneMsg struct {
	wsID     string
	sessions []store.Session
	entries  map[string][]attention.Entry
	restored []store.Workspace
	more     bool
	err      error
}

type archiveCheckMsg struct {
	it     item
	checks []api.ArchiveCheck
	del    bool
}

type purgedArchiveMsg struct{ id, project, title string }

// purgeManyDoneMsg is what purging the marked archives came to: the ids
// that went lose their mark and leave the lists.
type purgeManyDoneMsg struct {
	done []string
	text string
	err  bool
}

// restorePlanMsg opens or updates R's form. replan: the answer of a dry
// run for the form on screen, dropped once the form closed or changed
// again.
type restorePlanMsg struct {
	r      *restoreState
	replan bool
}

// updateArchive handles what was loaded for archived workspaces and the
// answers of the dry runs behind w and R.
func (m *Model) updateArchive(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case archListMsg:
		return m.applyArchList(msg), true
	case archPaneMsg:
		m.applyArchPane(msg)
		return nil, true
	case archiveCheckMsg:
		if m.mode != inputNone {
			return flash("archive check ready – press w again", false), true
		}
		lines, question, force := archiveBlock(msg.it, msg.checks, msg.del)
		if question == "" {
			return m.confirmBlock(lines, "", nil), true
		}
		cmd := m.confirmBlock(lines, question, func() tea.Cmd { return m.archive(msg.it, force, msg.del) })
		if force {
			m.confirmYesOnly = true
			m.confirmFoot = sBold.Render("y archive --force") + sDim.Render("   esc cancel · enter does not confirm")
		}
		return cmd, true
	case archiveManyMsg:
		if m.mode != inputNone {
			return flash("archive check ready – press w again", false), true
		}
		return m.askMany(msg), true
	case archiveManyDoneMsg:
		for _, ref := range msg.done {
			delete(m.marks, ref)
		}
		return flash(msg.text, msg.err), true
	case purgedArchiveMsg:
		reload := m.forgetArchives(msg.id)
		m.rebuild()
		return tea.Batch(reload, m.afterSelection(), flash("purged history for "+msg.title, false)), true
	case purgeManyDoneMsg:
		reload := m.forgetArchives(msg.done...)
		m.rebuild()
		return tea.Batch(reload, m.afterSelection(), flash(msg.text, msg.err)), true
	case restorePlanMsg:
		if r := m.restore; msg.replan && (r == nil || r.ws.ID != msg.r.ws.ID || msg.r.plan < r.plan) {
			return nil, true
		}
		m.restore = msg.r
		m.mode = inputRestore
		if msg.r.editing == "branch" {
			return m.editRestore("branch"), true
		}
		if msg.r.taken != "" {
			return m.editRestore("name"), true
		}
		return nil, true
	}
	return nil, false
}

// ---- the archived line in Projects ----

// refreshArchived asks for the archived workspaces of every project whose
// active workspaces changed since its list was loaded (or that has none
// loaded).
func (m *Model) refreshArchived() tea.Cmd {
	ids := map[string][]string{}
	for _, r := range m.status.Rows {
		ids[r.Project.ID] = append(ids[r.Project.ID], r.Workspace.ID)
	}
	var cmds []tea.Cmd
	for _, p := range m.projectIDs() {
		slices.Sort(ids[p])
		sig := strings.Join(ids[p], ",")
		if l := m.archived[p]; l != nil && (l.loading || l.sig == sig) {
			continue
		}
		cmds = append(cmds, m.loadArchived(p, 0, sig))
	}
	return tea.Batch(cmds...)
}

// loadArchived fetches a page of a project's archived workspaces: from
// the newest (before 0), or those archived before before.
func (m *Model) loadArchived(project string, before int64, sig string) tea.Cmd {
	l := m.archived[project]
	if l == nil {
		l = &archList{}
		m.archived[project] = l
	}
	l.loading = true
	return func() tea.Msg {
		var wss []store.Workspace
		err := m.call(api.MWorkspaceList, api.WorkspaceListParams{Project: project, Archived: true, Before: before, Limit: archivedPage}, &wss)
		return archListMsg{project: project, sig: sig, before: before, wss: wss, err: err}
	}
}

func (m *Model) applyArchList(msg archListMsg) tea.Cmd {
	l := m.archived[msg.project]
	if l == nil {
		l = &archList{}
		m.archived[msg.project] = l
	}
	l.loading = false
	if msg.before == 0 {
		l.sig = msg.sig
	}
	if msg.err != nil {
		// A daemon without archived lists: no archived line.
		if msg.before == 0 {
			l.wss, l.more = nil, false
		}
		m.rebuild()
		return nil
	}
	var wss []store.Workspace
	for _, w := range msg.wss {
		if w.ArchivedAt != 0 { // a daemon that ignores archived lists the active ones
			wss = append(wss, w)
		}
	}
	if msg.before == 0 {
		l.wss = wss
	} else {
		l.wss = append(l.wss, wss...)
	}
	l.more = len(msg.wss) == archivedPage
	if msg.before == 0 {
		m.reconcileArchMarks(msg)
	}
	m.rebuild()
	var cmds []tea.Cmd
	if m.selectArch != "" && m.archOpen[msg.project] {
		// Opened from Activity: the row may be on a later page.
		if _, ok := m.archivedItem(m.selectArch); !ok {
			if l.more {
				cmds = append(cmds, m.loadArchived(msg.project, l.wss[len(l.wss)-1].ArchivedAt, l.sig))
			} else {
				m.selectArch = ""
				cmds = append(cmds, flash("that archived workspace is no longer listed", true))
			}
		}
	}
	return tea.Batch(append(cmds, m.refreshArchived(), m.afterSelection())...)
}

// archivedItems are a project's lines after its workspaces: the archived
// line, and when it is unfolded a row per archived workspace.
func (m *Model) archivedItems(project, name string) []item {
	l := m.archived[project]
	if project == "" || m.folded[project] || l == nil || len(l.wss) == 0 {
		return nil
	}
	out := []item{{section: "board", archHead: true, ref: "#" + project + "~archived", projectID: project, project: name}}
	if m.archOpen[project] {
		for _, w := range l.wss {
			out = append(out, item{section: "board", archived: true, ref: w.ID, projectID: project, project: name, wsID: w.ID, ws: w})
		}
	}
	return out
}

// archivedItem is the row of an archived workspace in Projects, if shown.
func (m *Model) archivedItem(id string) (int, bool) {
	for i, it := range m.items {
		if it.archived && it.wsID == id {
			return i, true
		}
	}
	return -1, false
}

// archCount: "7", "50+" while more may follow.
func (l *archList) count() string {
	n := fmt.Sprint(len(l.wss))
	if l.more {
		n += "+"
	}
	return n
}

// archHeadRows is the archived line: "► archived · 7", dim.
func (m *Model) archHeadRows(it item) []string {
	mark := "►"
	if m.archOpen[it.projectID] {
		mark = "▼"
	}
	return []string{sDim.Render("  " + mark + " archived · " + m.archived[it.projectID].count())}
}

// archivedRows is an archived workspace in Projects: its title and the
// day it was archived, dim.
func (m *Model) archivedRows(it item, w int) []string {
	tc := 24
	if w >= 70 {
		tc = 26
	}
	mark := "  "
	if m.marks[it.markID()] { // M: D purges the marked archives
		mark = sAccent.Render("*") + " "
	}
	row := cell(wsTitle(it.ws), tc) + fmt.Sprintf("%9s", archDay(it.ws.ArchivedAt, m.now()))
	if it.ws.ArchivedBy == store.ArchivedByAuto {
		row += " · archived automatically"
	}
	return []string{"  " + mark + sDim.Render(row)}
}

// archivedWord is what an archived workspace's head says it is: archived,
// or archived automatically when the daemon did it (the project's
// archive_landed), not the person.
func archivedWord(w store.Workspace) string {
	if w.ArchivedBy == store.ArchivedByAuto {
		return "archived automatically"
	}
	return "archived"
}

// archDay: "today", "Dec 3", "Dec 3 2025".
func archDay(ms int64, now time.Time) string {
	if ms == 0 {
		return ""
	}
	t := time.UnixMilli(ms).In(now.Location())
	switch {
	case t.Year() == now.Year() && t.YearDay() == now.YearDay():
		return "today"
	case t.Year() == now.Year():
		return t.Format("Jan 2")
	}
	return t.Format("Jan 2 2006")
}

// archHeadPane is the pane beside the archived line.
func (m *Model) archHeadPane(it item, w int) string {
	l := m.archived[it.projectID]
	what := "space or enter shows them"
	if m.archOpen[it.projectID] {
		what = "↓ picks one: its runs, d diff, R restore, D purge · space or enter folds them"
	}
	return sDim.Render(wrap(l.count()+" archived in "+it.projectID+" · "+what, w))
}

// archivedKey takes the keys of the archived line and rows in the Inbox;
// false: not taken (navigation and the frame go on as anywhere).
func (m *Model) archivedKey(key string, it item) (tea.Cmd, bool) {
	switch key {
	case "space", "enter":
		if it.archived && key == "enter" {
			return nil, false // narrows to the project, as on any row
		}
		m.archOpen[it.projectID] = !m.archOpen[it.projectID] && !it.archived
		m.rebuild()
		for i, x := range m.items {
			if x.archHead && x.projectID == it.projectID {
				m.sel = i
			}
		}
		return m.afterSelection(), true
	case "d", "R", "D":
		if it.archHead {
			return flash("pick an archived workspace first – space or enter shows them", true), true
		}
		if key == "d" {
			return m.archivedDiff(it), true
		}
		if key == "D" {
			return m.confirmPurge(it), true
		}
		return m.restorePlan(it), true
	case "pgup", "pgdown":
		if !it.archived {
			return nil, true
		}
		return m.scrollArch(it, key == "pgup"), true
	}
	return nil, false
}

func (m *Model) confirmPurge(it item) tea.Cmd {
	title := wsTitle(it.ws)
	lines := []string{"Removes its sessions, turn history and snapshots.",
		"Branches and their commits stay."}
	cmd := m.confirmBlock(lines, "Purge history for "+title+"?", func() tea.Cmd {
		return func() tea.Msg {
			var res api.WorkspacePurgeResult
			err := m.call(api.MWorkspacePurge, api.WorkspacePurgeParams{Workspace: it.wsID, Confirm: true}, &res)
			if err != nil {
				return flashMsg{"history could not be purged: " + err.Error(), true}
			}
			return purgedArchiveMsg{id: it.wsID, project: it.projectID, title: title}
		}
	})
	m.confirmYesOnly = true
	return cmd
}

// purgeLines are D's block with archives marked: a line per archive with
// the facts the row has (the day, the runs when its pane was loaded, each
// branch and whether it is kept), then what the purge removes. Past what
// fits above the footer the rest is counted.
func (m *Model) purgeLines(ws []store.Workspace) []string {
	type row struct{ title, day, runs, branch string }
	rows := make([]row, len(ws))
	titleW, dayW, runsW := 0, 0, 0
	for i, w := range ws {
		r := row{title: wsTitle(w), day: "archived " + archDay(w.ArchivedAt, m.now())}
		if p := m.archPanes[w.ID]; p != nil && p.loaded && len(p.sessions) > 0 {
			r.runs = plural(len(p.sessions), "run")
			if p.more {
				r.runs = fmt.Sprintf("%d+ runs", len(p.sessions))
			}
		}
		var branches []string
		for _, rp := range w.Repos {
			if rp.IsWorktree && rp.Branch != "" {
				branches = append(branches, strings.TrimSpace(rp.Branch+" "+rp.BranchState))
			}
		}
		r.branch = strings.Join(branches, ", ")
		rows[i] = r
		titleW = max(titleW, lipgloss.Width(r.title))
		dayW = max(dayW, lipgloss.Width(r.day))
		runsW = max(runsW, lipgloss.Width(r.runs))
	}
	titleW = min(titleW, 28, max(14, m.width/3))
	listed := max(3, (m.height-12)/2)
	shown := len(rows)
	if shown > listed {
		shown = listed - 1
	}
	lines := []string{sAccent.Render(fmt.Sprintf("purge history for %d marked %s?", len(ws), pluralWord(len(ws), "archive")))}
	for _, r := range rows[:shown] {
		fact := cell(r.day, dayW)
		switch {
		case runsW > 0 && r.runs != "":
			fact += " · " + cell(r.runs, runsW)
		case runsW > 0:
			fact += "   " + cell("", runsW) // no runs known: the branch keeps its column
		}
		if r.branch != "" {
			fact += " · " + r.branch
		}
		lines = append(lines, "  "+cell(r.title, titleW)+"  "+sDim.Render(fact))
	}
	if shown < len(rows) {
		lines = append(lines, sDim.Render(fmt.Sprintf("  … and %d more", len(rows)-shown)))
	}
	return append(lines, sDim.Render("  removes their sessions, turn history and snapshots; branches and their commits stay"))
}

func pluralWord(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

// confirmPurgeMarked is D with archives marked: one question for all of
// them; y purges them one after the other.
func (m *Model) confirmPurgeMarked() tea.Cmd {
	ws := m.markedArchives()
	cmd := m.confirmBlock(m.purgeLines(ws), fmt.Sprintf("purge %d?", len(ws)), func() tea.Cmd { return m.purgeMarked(ws) })
	m.confirmYesOnly = true
	return cmd
}

// purgeMarked is workspace.purge for each of ws in turn: one that fails
// does not stop the others and stays marked.
func (m *Model) purgeMarked(ws []store.Workspace) tea.Cmd {
	return func() tea.Msg {
		var done, failed []string
		for _, w := range ws {
			var res api.WorkspacePurgeResult
			if err := m.call(api.MWorkspacePurge, api.WorkspacePurgeParams{Workspace: w.ID, Confirm: true}, &res); err != nil {
				failed = append(failed, wsTitle(w)+": "+err.Error())
				continue
			}
			done = append(done, w.ID)
		}
		var parts []string
		if len(done) > 0 {
			parts = append(parts, fmt.Sprintf("purged history for %d %s", len(done), pluralWord(len(done), "archive")))
		}
		if len(failed) > 0 {
			parts = append(parts, "not purged: "+strings.Join(failed, "; "))
		}
		return purgeManyDoneMsg{done: done, text: strings.Join(parts, " · "), err: len(failed) > 0}
	}
}

// archivedRowsMore asks for the next page of a project's archived
// workspaces once the selection reaches the last one loaded.
func (m *Model) archivedRowsMore(it item) tea.Cmd {
	l := m.archived[it.projectID]
	if l == nil || !l.more || l.loading || len(l.wss) == 0 || l.wss[len(l.wss)-1].ID != it.wsID {
		return nil
	}
	return m.loadArchived(it.projectID, l.wss[len(l.wss)-1].ArchivedAt, l.sig)
}

// openArchived shows an archived workspace's row in the Inbox, its
// project and archived line unfolded (Activity's enter on its lane).
func (m *Model) openArchived(project, id string) tea.Cmd {
	m.view = viewOverview
	delete(m.folded, project)
	m.archOpen[project] = true
	m.selectArch = id
	m.rebuild()
	if _, ok := m.archivedItem(id); ok {
		return m.afterSelection()
	}
	l := m.archived[project]
	switch {
	case l == nil || (!l.loading && len(l.wss) == 0):
		return m.loadArchived(project, 0, "")
	case l.loading:
		return nil // its answer selects it
	case l.more:
		return m.loadArchived(project, l.wss[len(l.wss)-1].ArchivedAt, l.sig)
	}
	m.selectArch = ""
	return flash("that archived workspace is no longer listed", true)
}

// ---- the read-only pane ----

// loadArchPane fetches an archived workspace's runs: the newest first, or
// (older) the page before those loaded.
func (m *Model) loadArchPane(id string, older bool) tea.Cmd {
	p := m.archPanes[id]
	if p == nil {
		p = &archPane{entries: map[string][]attention.Entry{}, restored: map[string]store.Workspace{}}
		m.archPanes[id] = p
	}
	if p.loading || (!older && (p.loaded || p.err != "")) || (older && (!p.more || len(p.sessions) == 0)) {
		return nil
	}
	p.loading = true
	before := int64(0)
	if older {
		before = p.sessions[len(p.sessions)-1].CreatedAt
	}
	return func() tea.Msg {
		var res api.WorkspaceSessionsResult
		if err := m.call(api.MWorkspaceSessions, api.WorkspaceSessionsParams{Workspace: id, Before: before, Limit: archRunsPage}, &res); err != nil {
			return archPaneMsg{wsID: id, err: err}
		}
		out := archPaneMsg{wsID: id, sessions: res.Sessions, restored: res.RestoredFrom, more: res.More, entries: map[string][]attention.Entry{}}
		for _, s := range res.Sessions {
			var tr api.SessionTranscriptResult
			if err := m.call(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Session: s.ID}, Limit: 300}, &tr); err != nil {
				return archPaneMsg{wsID: id, err: err}
			}
			out.entries[s.ID] = tr.Entries
		}
		return out
	}
}

func (m *Model) applyArchPane(msg archPaneMsg) {
	p := m.archPanes[msg.wsID]
	if p == nil {
		return
	}
	p.loading = false
	if msg.err != nil {
		p.err = msg.err.Error()
		return
	}
	for _, s := range msg.sessions {
		if !slices.ContainsFunc(p.sessions, func(x store.Session) bool { return x.ID == s.ID }) {
			p.sessions = append(p.sessions, s)
		}
	}
	for id, es := range msg.entries {
		p.entries[id] = es
	}
	for _, w := range msg.restored {
		p.restored[w.ID] = w
	}
	p.more, p.loaded = msg.more, true
}

// archRuns are the pane's runs, oldest first. As in a live pane, a fork's
// source is no run of its own (the fork's transcript starts with it) but
// is named in the fork's divider; where the runs cross into a workspace
// this one was restored from, the divider says so.
func (m *Model) archRuns(p *archPane) []run {
	now := m.now()
	byID := map[string]store.Session{}
	for _, s := range p.sessions {
		byID[s.ID] = s
	}
	copied := map[string]bool{}
	var shown []store.Session // newest first
	for _, s := range p.sessions {
		if s.ForkedFrom != "" {
			copied[s.ForkedFrom] = true
		}
		if !copied[s.ID] {
			shown = append(shown, s)
		}
	}
	slices.Reverse(shown)
	var runs []run
	for i, s := range shown {
		var src *store.Session
		if x, ok := byID[s.ForkedFrom]; ok && s.ForkedFrom != "" {
			src = &x
		}
		div := runDivider(s, src, now)
		switch {
		case i == 0 && p.more:
			div = "" // its start may be on the page before
		case i == 0 && s.ForkedFrom == "":
			div = firstRunDivider(s, now)
		case i > 0 && shown[i-1].WorkspaceID != s.WorkspaceID && s.WorkspaceID != "":
			div = restoredDivider(p.restored[shown[i-1].WorkspaceID], now)
		}
		runs = append(runs, run{entries: p.entries[s.ID], divider: div, warnings: s.Warnings})
	}
	return runs
}

// firstRunDivider is the divider above a workspace's first run: "OpenCode
// · Sonnet 5.5 · Dec 2 10:12".
func firstRunDivider(s store.Session, now time.Time) string {
	parts := []string{agentName(s.Harness)}
	if model := modelName(s); model != "" {
		parts = append(parts, model)
	}
	return strings.Join(append(parts, runTime(s.CreatedAt, now)), " · ")
}

// restoredDivider stands where a restored workspace's runs begin, after
// those of the archived workspace it came from: "restored from archive ·
// archived Dec 3".
func restoredDivider(from store.Workspace, now time.Time) string {
	if from.ArchivedAt == 0 {
		return "restored from archive"
	}
	return "restored from archive · archived " + archDay(from.ArchivedAt, now)
}

// archivedEnd is the divider under an archived workspace's last run:
// "archived Dec 3 18:40 · branch kept".
func archivedEnd(w store.Workspace, now time.Time) string {
	text := "archived " + runTime(w.ArchivedAt, now)
	var states []string
	for _, r := range w.Repos {
		if r.IsWorktree && r.BranchState != "" {
			states = append(states, r.BranchState)
		}
	}
	slices.Sort(states)
	switch c := slices.Compact(slices.Clone(states)); {
	case len(states) == 1:
		text += " · branch " + states[0]
	case len(c) == 1:
		text += " · branches " + c[0]
	case len(c) > 1:
		// Put the known, present branches first.
		if c[0] == "deleted" && c[1] == "kept" {
			c[0], c[1] = c[1], c[0]
		}
		text += " · branches " + strings.Join(c[:len(c)-1], ", ") + " and " + c[len(c)-1]
	}
	return text
}

// archChips are an archived workspace's facts, all dim: each branch and
// whether it is kept, its pull request, the runs and their agents.
func archChips(it item, p *archPane) []chip {
	var out []chip
	if it.ws.Kind == store.KindDirect {
		out = append(out, chip{text: "direct"})
	}
	for _, r := range it.ws.Repos {
		if r.IsWorktree && r.Branch != "" {
			out = append(out, chip{text: strings.TrimSpace(r.Branch + " " + r.BranchState)})
		}
	}
	if pr := prChip(it.ws); pr != "" {
		out = append(out, chip{text: pr})
	}
	if p != nil && p.loaded {
		var agents []string
		for i := len(p.sessions) - 1; i >= 0; i-- {
			if a := agentName(p.sessions[i].Harness); !slices.Contains(agents, a) {
				agents = append(agents, a)
			}
		}
		runs := plural(len(p.sessions), "run")
		if p.more {
			runs = fmt.Sprintf("%d+ runs", len(p.sessions))
		}
		out = append(out, chip{text: runs})
		if len(agents) > 0 {
			out = append(out, chip{text: strings.Join(agents, ", ")})
		}
	}
	return out
}

// archPaneParts are the pane's head (title, chips, keys) and its whole
// body, the runs from the first loaded to the archive's divider.
func (m *Model) archPaneParts(it item, w int) (head, body []string) {
	p := m.archPanes[it.wsID]
	title := sBold.Render(truncate(wsTitle(it.ws), max(8, w-20))) + "  " + sDim.Bold(true).Render(archivedWord(it.ws)) + sDim.Render(" "+archDay(it.ws.ArchivedAt, m.now()))
	head = append([]string{truncate(title, w)}, chipLines(archChips(it, p), w)...)
	head = append(head, truncate(sBold.Render(hints(scopeArchived, "d", "R", "D"))+sDim.Render("   read only"), w))
	switch {
	case p == nil || (!p.loaded && p.err == ""):
		return head, []string{sDim.Render("loading…")}
	case p.err != "":
		return head, []string{sErr.Render(truncate("! "+p.err, w))}
	}
	if p.more {
		body = append(body, sDim.Render(truncate("… earlier runs – "+hint(scopeArchived, "pgup", "loads", "them"), w)))
	}
	if runs := m.archRuns(p); len(runs) > 0 {
		body = append(body, strings.Split(renderRuns(runs, "", trailCtx{now: m.now(), model: m.modelLabel, paths: pathCtx{root: it.ws.Path, home: userHome()}}, w, 1<<20), "\n")...)
	} else {
		body = append(body, sDim.Render("no runs – no agent ever started here"))
	}
	return head, append(body, divider(archivedEnd(it.ws, m.now()), w))
}

// archPaneView is the read-only pane of an archived workspace, h lines
// high, scrolled as far as the person scrolled up.
func (m *Model) archPaneView(it item, w, h int) string {
	head, body := m.archPaneParts(it, w)
	bodyH := max(1, h-len(head)-1)
	scroll := 0
	if p := m.archPanes[it.wsID]; p != nil {
		scroll = clamp(p.scroll, 0, max(0, len(body)-bodyH))
	}
	start := max(0, len(body)-bodyH-scroll)
	body = body[start:min(len(body), start+bodyH)]
	return strings.Join(head, "\n") + "\n" + rule(w) + "\n" + strings.Join(body, "\n")
}

// paneSize is the width and height the pane beside the list has.
func (m *Model) paneSize() (w, h int) {
	w = m.width
	if m.width >= 100 {
		w = m.width - m.width*45/100 - 1
	}
	return w, max(1, m.height-2)
}

// scrollArch is pgup and pgdown on an archived row: half a pane up or
// down its runs; at the top, the runs before load.
func (m *Model) scrollArch(it item, up bool) tea.Cmd {
	p := m.archPanes[it.wsID]
	if p == nil {
		return nil
	}
	w, h := m.paneSize()
	head, body := m.archPaneParts(it, w)
	bodyH := max(1, h-len(head)-1)
	top := max(0, len(body)-bodyH)
	page := max(1, bodyH/2)
	if !up {
		p.scroll = max(0, min(p.scroll, top)-page)
		return nil
	}
	p.scroll = min(p.scroll+page, top)
	if p.scroll == top && p.more {
		return m.loadArchPane(it.wsID, true)
	}
	return nil
}

// confirmBlockView is a confirm with lines above its question (w's dry
// run), in place of the footer.
func (m *Model) confirmBlockView() string {
	lines := []string{rule(m.width)}
	for _, l := range m.confirmLines {
		lines = append(lines, truncate(l, m.width))
	}
	if m.confirmFn != nil {
		lines = append(lines, truncate(sAccent.Render(m.confirmText)+sDim.Render("  [y/N]"+m.confirmAltText), m.width))
	}
	if m.confirmFoot != "" {
		lines = append(lines, truncate(m.confirmFoot, m.width))
	}
	return strings.Join(lines, "\n")
}

// rule is the pane's thin line under its head.
func rule(w int) string {
	return lipgloss.NewStyle().Foreground(cBorder).Render(strings.Repeat("─", w))
}

// ---- d: the turns of its last run ----

// archivedDiff is d on an archived workspace: its last run's turns on the
// turn rail, without the branch row (its worktree is gone; the daemon
// reads its snapshots in the project's repos).
func (m *Model) archivedDiff(it item) tea.Cmd {
	id, title := it.wsID, "diff "+wsTitle(it.ws)+" (archived)"
	var last *store.Session
	var entries []attention.Entry
	if p := m.archPanes[id]; p != nil && len(p.sessions) > 0 {
		s := p.sessions[0]
		last, entries = &s, slices.Clone(p.entries[s.ID])
	}
	return func() tea.Msg {
		if last == nil {
			var res api.WorkspaceSessionsResult
			if err := m.call(api.MWorkspaceSessions, api.WorkspaceSessionsParams{Workspace: id, Limit: 1}, &res); err != nil {
				return flashMsg{err.Error(), true}
			}
			if len(res.Sessions) == 0 {
				return flashMsg{wsTitle(it.ws) + " had no agent: no turns to show", true}
			}
			last = &res.Sessions[0]
		}
		var turns api.SessionContextHistoryResult
		if err := m.call(api.MSessionContextHistory, api.Target{Session: last.ID}, &turns); err != nil {
			return flashMsg{err.Error(), true}
		}
		if entries == nil {
			var tr api.SessionTranscriptResult
			if m.call(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Session: last.ID}, Limit: 300}, &tr) == nil {
				entries = tr.Entries
			}
		}
		rail := newRail(id, last.ID, title, "", turns.Turns, entries)
		rail.rows = rail.rows[:len(rail.rows)-1] // no branch against its base
		var diffs []workspace.RepoDiff
		if err := m.call(api.MWorkspaceDiff, rail.params(rail.rows[0]), &diffs); err != nil {
			return flashMsg{"no diff of " + wsTitle(it.ws) + ": " + err.Error(), true}
		}
		return diffMsg{title: title, ref: id, diffs: diffs, turns: rail.names, rail: rail, head: rail.head(rail.rows[0])}
	}
}

// ---- w: archive after a dry run ----

// archiveKey is w in the Inbox and the Board: any workspace, main too,
// after a confirm that shows workspace.archive_check's dry run (with
// stop: an agent that waits stops, one mid-turn stops after a warning).
// A landed worktree also deletes the branch sulky made for it.
func (m *Model) archiveKey(it item) tea.Cmd {
	title := wsTitle(it.ws)
	return func() tea.Msg {
		checks, del, err := m.archiveDryRun(it)
		if err != nil {
			return flashMsg{"can't archive " + title + ": " + err.Error(), true}
		}
		return archiveCheckMsg{it: it, checks: checks, del: del}
	}
}

// archiveDryRun is workspace.archive_check for one workspace, with stop;
// a landed worktree asks with delete_branch, and the daemon's word on a
// branch that has not landed takes it back.
func (m *Model) archiveDryRun(it item) ([]api.ArchiveCheck, bool, error) {
	del := it.ws.Kind == store.KindWorktree && wsLanded(it.ws)
	check := func(del bool) ([]api.ArchiveCheck, error) {
		var res api.WorkspaceArchiveCheckResult
		err := m.call(api.MWorkspaceArchiveCheck, api.WorkspaceArchiveParams{Workspace: it.ref, DeleteBranch: del, Stop: true}, &res)
		return res.Checks, err
	}
	checks, err := check(del)
	if err == nil && del && slices.ContainsFunc(checks, func(c api.ArchiveCheck) bool { return c.Kind == "branch" && !c.OK }) {
		// The daemon does not count the branch as landed: it stays,
		// and force never deletes it.
		del = false
		checks, err = check(false)
	}
	return checks, del, err
}

// archiveVerdict is what a dry run says, sorted.
type archiveVerdict struct {
	stops, midTurn bool
	refused        []string        // what archive cannot do (even with force)
	lost           []string        // per repo: what archiving discards (force archives anyway)
	dirty          map[string]bool // repos with uncommitted changes
	kept           map[string]bool // repos whose branch sulky did not make
}

// judge sorts a workspace's checks. short names a repo without its project.
func judge(it item, checks []api.ArchiveCheck, short func(string) string) archiveVerdict {
	v := archiveVerdict{dirty: map[string]bool{}, kept: map[string]bool{}}
	for _, c := range checks {
		switch {
		case c.Kind == "branch_kept":
			v.kept[c.Repo] = true
		case c.Kind == "stop" && c.OK:
			v.stops, v.midTurn = true, c.MidTurn
		case c.OK:
		case c.Kind == "session":
			v.refused = append(v.refused, sessionRefusal(it, c))
		case c.Kind == "changes":
			v.dirty[c.Repo] = true
			what := "uncommitted changes – archiving discards them"
			if c.Message != nil && c.Message.ID == msg.StatusUnreadable {
				what = "its status can't be read – archiving may discard changes"
			}
			v.lost = append(v.lost, short(c.Repo)+": "+what)
		default:
			v.refused = append(v.refused, c.Reason)
		}
	}
	return v
}

// lostSome: the dry run says something would be lost.
func (v archiveVerdict) lostSome() bool { return len(v.lost) > 0 }

// agentPass is the first passing item of a dry run: what becomes of the
// agent. A yellow ! for one that stops mid-turn.
func (v archiveVerdict) agentPass(many bool) string {
	switch {
	case v.stops && v.midTurn && many:
		return sWarn.Render("!") + " agent working – stops mid-turn"
	case v.stops && v.midTurn:
		return sWarn.Render("!") + " agent working – w stops it mid-turn"
	case v.stops:
		return sOK.Render("✓") + " agent waits – w stops it"
	}
	return sOK.Render("✓") + " agent idle"
}

// archiveBlock is the dry run above the footer: a line per check, then the
// question; question "" for a refusal, which any key closes. force: y
// archives with --force (something would be lost).
func archiveBlock(it item, checks []api.ArchiveCheck, del bool) (lines []string, question string, force bool) {
	title := wsTitle(it.ws)
	short := func(repo string) string { return strings.TrimPrefix(repo, it.projectID+"/") }
	v := judge(it, checks, short)
	if len(v.refused) > 0 {
		lines = []string{sAccent.Render("can't archive " + title + ":")}
		for _, r := range v.refused {
			lines = append(lines, "  "+sBold.Render("✕")+" "+r)
		}
		return append(lines, sDim.Render("  any key closes")), "", false
	}
	ok := func(s string) string { return sOK.Render("✓") + " " + s }
	direct := it.ws.Kind != store.KindWorktree
	switch {
	case it.ws.Kind == store.KindMain:
		lines = []string{sAccent.Render("clear the folder conversation in "+it.projectID+"?") + sDim.Render("  nothing in the folder is touched:"),
			"  " + v.agentPass(false) + "   " + ok(folders(it.ws)+" stay as they are")}
	case direct:
		lines = []string{sAccent.Render("archive "+title+"?") + sDim.Render("  it works direct in "+it.ws.Path+":"), "  " + v.agentPass(false)}
	default:
		lines = []string{sAccent.Render("archive "+title+"?") + sDim.Render("  dry run, nothing changed yet:")}
		passes := []string{v.agentPass(false)}
		for _, r := range it.ws.Repos {
			if r.IsWorktree && !v.dirty[r.RepoID] {
				passes = append(passes, ok(short(r.RepoID)+" clean"))
			}
		}
		lines = append(lines, "  "+strings.Join(passes, "   "))
	}
	for _, l := range v.lost {
		lines = append(lines, "  "+sBold.Render("!")+" "+l)
	}
	switch {
	case it.ws.Kind == store.KindMain:
		lines = append(lines, sDim.Render("  its runs move to archived; your next prompt starts a fresh conversation"))
	case direct:
		lines = append(lines, sDim.Render("  the folder and its branch stay as they are; only the workspace goes, its history stays"))
	default:
		if b := branchFates(it, del, v.kept, short); b != "" {
			lines = append(lines, sDim.Render("  "+b))
		}
	}
	verb := "archive"
	if it.ws.Kind == store.KindMain {
		verb = "clear"
	}
	if v.midTurn {
		verb = "stop and " + verb
	}
	if len(v.lost) > 0 {
		return lines, verb + " anyway (--force)?", true
	}
	return lines, verb + "?", false
}

// folders names a workspace's folders, ~ for the home.
func folders(w store.Workspace) string {
	var out []string
	for _, r := range w.Repos {
		out = append(out, tilde(r.Path))
	}
	if len(out) == 0 {
		out = append(out, tilde(w.Path))
	}
	return strings.Join(out, ", ")
}

// tilde writes a path under the person's home as ~/….
func tilde(p string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" && (p == home || strings.HasPrefix(p, home+"/")) {
		return "~" + strings.TrimPrefix(p, home)
	}
	return p
}

// sessionRefusal says why archive cannot stop an active agent and what
// clears it: an open approval, a handoff.
func sessionRefusal(it item, c api.ArchiveCheck) string {
	s := it.session
	switch {
	case c.Message != nil && c.Message.ID == msg.ApprovalOpen, s != nil && s.State == attention.NeedsApproval:
		return "an approval waits – answer it first, then w again"
	case c.Message != nil && c.Message.ID == msg.HandedOff, s != nil && s.State == attention.External:
		return "handed off to your terminal – reclaim it first"
	}
	return cmp.Or(c.Reason, "an agent is still active – stop it first, then w again")
}

// branchFates: which branch sulky deletes and which stay, one clause per
// worktree repo.
func branchFates(it item, del bool, kept map[string]bool, short func(string) string) string {
	var parts []string
	for _, r := range it.ws.Repos {
		if !r.IsWorktree || r.Branch == "" {
			continue
		}
		name := short(r.RepoID) + ": " + r.Branch
		switch {
		case del && r.CreatedBranch && !kept[r.RepoID]:
			where := ""
			if r.PRNumber > 0 && r.PRState == "merged" {
				where = fmt.Sprintf(" in PR #%d", r.PRNumber)
			}
			parts = append(parts, name+" landed"+where+", sulky deletes it")
		case r.CreatedBranch && !repoNothingLeft(r):
			parts = append(parts, name+" is not merged – it stays")
		default:
			parts = append(parts, name+" stays")
		}
	}
	return strings.Join(parts, " · ")
}

// archive is the confirmed w: it stops the agent first (the daemon does,
// under the workspace's lock, and checks again).
func (m *Model) archive(it item, force, del bool) tea.Cmd {
	title := wsTitle(it.ws)
	return func() tea.Msg {
		res, err := m.archiveOne(it, force, del)
		if err != nil {
			return flashMsg{"not archived: " + err.Error(), true}
		}
		text := "archived " + title + " – its history stays under archived"
		if it.ws.Kind == store.KindMain {
			text = "cleared the folder conversation in " + it.projectID + " – see archived"
		}
		if res.Stopped != "" {
			text += " · agent stopped"
		}
		if res.Main != "" {
			text += " · a fresh one starts with your next prompt"
		}
		return flashMsg{text + teardownText(res), teardownFailed(res)}
	}
}

// archiveOne is workspace.archive with stop.
func (m *Model) archiveOne(it item, force, del bool) (api.WorkspaceArchiveResult, error) {
	var res api.WorkspaceArchiveResult
	err := m.call(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: it.ref, Force: force, DeleteBranch: del, Stop: true}, &res)
	return res, err
}

func teardownText(res api.WorkspaceArchiveResult) string {
	switch {
	case res.Teardown == "ok":
		return " · teardown ok"
	case res.Teardown != "":
		return " · teardown " + res.Teardown
	}
	return ""
}

func teardownFailed(res api.WorkspaceArchiveResult) bool {
	return strings.HasPrefix(res.Teardown, "failed") || res.Teardown == "timed out"
}

// ---- M: marks, w on several workspaces ----

// archMarkPrefix keys the marks of archived rows in Model.marks, so they
// never meet a workspace ref.
const archMarkPrefix = "archived:"

// projMarkPrefix keys the marks of project lines in Model.marks: N opens
// the new-workspace form on the marked projects. Project ids hold no
// colon, so a key cannot meet a workspace ref.
const projMarkPrefix = "project:"

// projectMarkable: a project's line (not a group's) in Projects.
func (it item) projectMarkable() bool {
	return it.section == "board" && it.header && !it.groupHead && it.projectID != ""
}

// markedProjects are the marked project lines in the order of Projects.
func (m *Model) markedProjects() []string {
	var out []string
	for _, id := range m.projectIDs() {
		if m.marks[projMarkPrefix+id] {
			out = append(out, id)
		}
	}
	return out
}

// markable reports whether M marks the row: a workspace or an archived
// workspace in Projects.
func (it item) markable() bool {
	return it.section == "board" && !it.header && !it.archHead && it.ref != "" && it.ws.ID != ""
}

// markID is the row's key in Model.marks.
func (it item) markID() string {
	if it.archived {
		return archMarkPrefix + it.wsID
	}
	return it.ref
}

// markKey is M: mark the selected workspace or archived row in Projects,
// or take its mark back. The marks are refs (archived rows: ids), so they
// hold across refreshes.
func (m *Model) markKey() tea.Cmd {
	it, ok := m.selectedAny()
	if m.view == viewOverview && ok && it.projectMarkable() {
		id := projMarkPrefix + it.projectID
		if m.marks[id] {
			delete(m.marks, id)
		} else {
			m.marks[id] = true
		}
		return nil
	}
	if m.view != viewOverview || !ok || !it.markable() {
		return flash("M marks a workspace, an archive or a project in Projects", true)
	}
	id := it.markID()
	if m.marks[id] {
		delete(m.marks, id)
		delete(m.archMarked, it.wsID)
		return nil
	}
	m.marks[id] = true
	if it.archived {
		m.archMarked[it.wsID] = it.ws
	}
	return nil
}

// clearMarks is esc: every mark, live and archived.
func (m *Model) clearMarks() {
	clear(m.marks)
	clear(m.archMarked)
}

// markedItems are the marked workspaces w archives: the rows in order,
// then those a folded project hides. A mark whose workspace is gone falls
// away. Marked archives are markedArchives'.
func (m *Model) markedItems() []item {
	var out []item
	seen := map[string]bool{}
	for _, it := range m.items {
		if it.markable() && !it.archived && m.marks[it.ref] && !seen[it.ref] {
			seen[it.ref] = true
			out = append(out, it)
		}
	}
	for _, r := range m.status.Rows {
		if it := m.boardItem(r); m.marks[it.ref] && !seen[it.ref] {
			seen[it.ref] = true
			out = append(out, it)
		}
	}
	return out
}

// markedArchives are the marked archived workspaces D purges: by project
// in the order of Projects, newest archived first.
func (m *Model) markedArchives() []store.Workspace {
	var out []store.Workspace
	for id, w := range m.archMarked {
		if m.marks[archMarkPrefix+id] {
			out = append(out, w)
		}
	}
	order := m.projectIDs()
	slices.SortFunc(out, func(a, b store.Workspace) int {
		return cmp.Or(
			cmp.Compare(slices.Index(order, a.ProjectID), slices.Index(order, b.ProjectID)),
			cmp.Compare(b.ArchivedAt, a.ArchivedAt),
			cmp.Compare(a.ID, b.ID))
	})
	return out
}

// pruneMarks drops the marks of workspaces the status no longer has.
// Marks of archived rows are reconcileArchMarks'.
func (m *Model) pruneMarks() {
	if len(m.marks) == 0 {
		return
	}
	have := map[string]bool{}
	for _, r := range m.status.Rows {
		have[r.Workspace.Ref()] = true
	}
	projects := m.projectIDs()
	for ref := range m.marks {
		if id, ok := strings.CutPrefix(ref, projMarkPrefix); ok {
			if !slices.Contains(projects, id) {
				delete(m.marks, ref)
			}
		} else if !strings.HasPrefix(ref, archMarkPrefix) && !have[ref] {
			delete(m.marks, ref)
		}
	}
}

// reconcileArchMarks follows a project's first page of archived
// workspaces: a marked archive the page lists is refreshed; one it covers
// but does not list is gone (purged or restored elsewhere) and loses its
// mark. A page that was full says nothing about rows older than its last,
// so those keep their mark even though no list holds them now.
func (m *Model) reconcileArchMarks(msg archListMsg) {
	listed := map[string]store.Workspace{}
	for _, w := range msg.wss {
		listed[w.ID] = w
	}
	var bound int64
	if len(msg.wss) == archivedPage {
		bound = msg.wss[len(msg.wss)-1].ArchivedAt
	}
	for id, w := range m.archMarked {
		if w.ProjectID != msg.project {
			continue
		}
		if fresh, ok := listed[id]; ok {
			m.archMarked[id] = fresh
		} else if bound == 0 || w.ArchivedAt > bound {
			delete(m.archMarked, id)
			delete(m.marks, archMarkPrefix+id)
		}
	}
}

// forgetArchives drops purged archived workspaces: their marks, panes and
// rows; the project's list is asked for again.
func (m *Model) forgetArchives(ids ...string) tea.Cmd {
	var cmds []tea.Cmd
	for _, id := range ids {
		delete(m.marks, archMarkPrefix+id)
		delete(m.archMarked, id)
		delete(m.archPanes, id)
	}
	for project, l := range m.archived {
		n := len(l.wss)
		l.wss = slices.DeleteFunc(l.wss, func(w store.Workspace) bool { return slices.Contains(ids, w.ID) })
		if len(l.wss) != n && !l.loading {
			cmds = append(cmds, m.loadArchived(project, 0, l.sig))
		}
	}
	return tea.Batch(cmds...)
}

// archiveMarked is w with marks: workspace.archive_check with stop for
// every marked workspace, then one question.
func (m *Model) archiveMarked() tea.Cmd {
	its := m.markedItems()
	if len(its) == 0 {
		if len(m.markedArchives()) > 0 {
			return flash("only archives are marked – D purges them, w archives workspaces", true)
		}
		if len(m.markedProjects()) > 0 {
			return flash("only projects are marked – N starts a workspace in them, w archives marked workspaces", true)
		}
		return flash("nothing marked – M marks a workspace", true)
	}
	return func() tea.Msg {
		out := archiveManyMsg{}
		for _, it := range its {
			checks, del, err := m.archiveDryRun(it)
			if err != nil {
				return flashMsg{"can't archive " + wsTitle(it.ws) + ": " + err.Error(), true}
			}
			out.its, out.checks, out.dels = append(out.its, it), append(out.checks, checks), append(out.dels, del)
		}
		return out
	}
}

// archiveManyMsg is the dry runs of the marked workspaces, in row order.
type archiveManyMsg struct {
	its    []item
	checks [][]api.ArchiveCheck
	dels   []bool
}

// archiveManyDoneMsg is what archiving the marked ones came to: the refs
// that went lose their mark.
type archiveManyDoneMsg struct {
	done []string
	text string
	err  bool
}

// manyBlock is the dry run of the marked workspaces above the footer: a
// line per workspace, then one question that counts what goes. y archives
// what passes; F everything that is not refused, with --force. What is
// refused stays marked. A block without a question (question "") is a
// refusal of every one of them.
func manyBlock(its []item, checks [][]api.ArchiveCheck, dels []bool) (lines []string, question, alt string, pass, forced []int) {
	vs := make([]archiveVerdict, len(its))
	titleW := 0
	for i, it := range its {
		short := func(repo string) string { return strings.TrimPrefix(repo, it.projectID+"/") }
		vs[i] = judge(it, checks[i], short)
		titleW = max(titleW, lipgloss.Width(wsTitle(it.ws)))
	}
	titleW = min(titleW, 28)
	lines = []string{sAccent.Render(fmt.Sprintf("archive %d marked workspaces?", len(its))) + sDim.Render("  dry run, nothing changed yet:")}
	var keep []string
	for i, it := range its {
		v := vs[i]
		short := func(repo string) string { return strings.TrimPrefix(repo, it.projectID+"/") }
		row := "  " + cell(wsTitle(it.ws), titleW) + "  "
		switch {
		case len(v.refused) > 0:
			row += sBold.Render("✕") + " " + strings.Join(v.refused, "; ")
			keep = append(keep, wsTitle(it.ws))
		default:
			parts := []string{v.agentPass(true)}
			for _, r := range it.ws.Repos {
				if r.IsWorktree && !v.dirty[r.RepoID] {
					parts = append(parts, sOK.Render("✓")+" "+short(r.RepoID)+" clean")
				}
			}
			for _, l := range v.lost {
				parts = append(parts, sBold.Render("!")+" "+strings.Replace(l, " – archiving discards them", "", 1))
			}
			row += strings.Join(parts, "   ")
			if f := branchDeleted(it, dels[i], v.kept); f != "" {
				row += "   " + sDim.Render(f)
			}
			if len(v.lost) > 0 {
				forced = append(forced, i)
				keep = append(keep, wsTitle(it.ws))
			} else {
				pass = append(pass, i)
			}
		}
		lines = append(lines, row)
	}
	switch {
	case len(pass) == 0 && len(forced) == 0:
		return append(lines, sDim.Render("  any key closes")), "", "", nil, nil
	case len(pass) == 0:
		// Only what would be lost is left: y archives it anyway.
		return lines, fmt.Sprintf("archive %s anyway (--force)?", countWord(len(forced), len(its))), "", nil, forced
	case len(keep) == 0:
		return lines, fmt.Sprintf("archive %s?", countWord(len(pass), len(its))), "", pass, nil
	}
	question = fmt.Sprintf("archive %d, keep %s?", len(pass), strings.Join(keep, ", "))
	if len(forced) > 0 {
		alt = fmt.Sprintf(" · F all %d (--force)", len(pass)+len(forced))
	}
	return lines, question, alt, pass, forced
}

// countWord is "all 3" when n is every one of total, else n.
func countWord(n, total int) string {
	if n == total && total > 1 {
		return fmt.Sprintf("all %d", n)
	}
	return fmt.Sprint(n)
}

// branchDeleted is the dry run's short word on a branch sulky deletes.
func branchDeleted(it item, del bool, kept map[string]bool) string {
	var parts []string
	for _, r := range it.ws.Repos {
		if del && r.IsWorktree && r.Branch != "" && r.CreatedBranch && !kept[r.RepoID] {
			parts = append(parts, r.Branch+" landed, deleted")
		}
	}
	return strings.Join(parts, " · ")
}

// askMany shows manyBlock's dry run and arms y and F.
func (m *Model) askMany(msg archiveManyMsg) tea.Cmd {
	lines, question, alt, pass, forced := manyBlock(msg.its, msg.checks, msg.dels)
	if question == "" {
		return m.confirmBlock(lines, "", nil)
	}
	// y: what passes; with nothing passing the question already says
	// "anyway", and y archives the forced ones with force.
	yes, withForce := pass, false
	if len(pass) == 0 {
		yes, withForce = forced, true
	}
	run := func(idx []int, force bool) tea.Cmd { return m.archiveMany(msg, idx, force) }
	cmd := m.confirmBlock(lines, question, func() tea.Cmd { return run(yes, withForce) })
	if withForce {
		m.confirmYesOnly = true
		m.confirmFoot = sBold.Render("y archive --force") + sDim.Render("   esc cancel · enter does not confirm")
	}
	if alt != "" {
		all := append(slices.Clone(pass), forced...)
		slices.Sort(all)
		m.confirmAlt, m.confirmAltText = func() tea.Cmd { return run(all, true) }, alt
	}
	return cmd
}

// archiveMany archives the workspaces idx one after the other, each under
// the daemon's lock for it; one that fails does not stop the others. Force
// applies to those whose dry run said something would be lost.
func (m *Model) archiveMany(msg archiveManyMsg, idx []int, force bool) tea.Cmd {
	return func() tea.Msg {
		var done, failed []string
		var refs []string
		var stopped, bad int
		for _, i := range idx {
			it := msg.its[i]
			f := force && judge(it, msg.checks[i], func(s string) string { return s }).lostSome()
			res, err := m.archiveOne(it, f, msg.dels[i])
			if err != nil {
				failed = append(failed, wsTitle(it.ws)+": "+err.Error())
				continue
			}
			done, refs = append(done, wsTitle(it.ws)), append(refs, it.ref)
			if res.Stopped != "" {
				stopped++
			}
			if teardownFailed(res) {
				bad++
			}
		}
		text := "archived " + plural(len(done), "workspace")
		if stopped > 0 {
			text += " · " + plural(stopped, "agent") + " stopped"
		}
		if left := len(msg.its) - len(done); left > 0 && len(failed) == 0 {
			var names []string
			for i, it := range msg.its {
				if !slices.Contains(refs, it.ref) {
					names = append(names, wsTitle(msg.its[i].ws))
				}
			}
			text += " – " + strings.Join(names, ", ") + " stays marked"
		}
		if len(failed) > 0 {
			text += " · not archived: " + strings.Join(failed, "; ")
		}
		if bad > 0 {
			text += fmt.Sprintf(" · teardown failed in %d", bad)
		}
		return archiveManyDoneMsg{done: refs, text: text, err: len(failed) > 0 || bad > 0}
	}
}

// ---- R: restore ----

// restorePlan is R: workspace.restore's dry run, under the archived
// workspace's name, else (taken by an active workspace) the next free one.
func (m *Model) restorePlan(it item) tea.Cmd {
	ws := it.ws
	return func() tea.Msg {
		plan := func(name string) (api.WorkspaceRestoreResult, error) {
			var res api.WorkspaceRestoreResult
			err := m.call(api.MWorkspaceRestore, api.WorkspaceRestoreParams{Workspace: ws.ID, Name: name, DryRun: true}, &res)
			return res, err
		}
		res, err := plan("")
		taken := ""
		if err != nil && res.SuggestedName != "" {
			taken = ws.Name
			res, err = plan(res.SuggestedName)
		}
		if err != nil {
			return flashMsg{"can't restore " + wsTitle(ws) + ": " + err.Error(), true}
		}
		return restorePlanMsg{r: &restoreState{ws: ws, name: cmp.Or(res.Workspace.Name, ws.Name), place: res.Place, repos: res.Repos, taken: taken}}
	}
}

// replanRestore asks the dry run again for the place and branch now
// chosen: its repos replace the shown ones, a refusal stays in view
// until they change.
func (m *Model) replanRestore(r *restoreState) tea.Cmd {
	r.plan++
	next := *r
	next.editing, next.refused, next.held, next.taken = "", "", "", ""
	return func() tea.Msg {
		var res api.WorkspaceRestoreResult
		if err := m.call(api.MWorkspaceRestore, next.params(true), &res); err != nil {
			next.refused = err.Error()
			if res.SuggestedBranch != "" {
				next.held, next.branch, next.editing = next.branch, res.SuggestedBranch, "branch"
			}
			return restorePlanMsg{r: &next, replan: true}
		}
		next.repos, next.place = res.Repos, cmp.Or(res.Place, next.place)
		return restorePlanMsg{r: &next, replan: true}
	}
}

// nextRestorePlace is the place tab moves R to: new, branch, direct, as
// in N's form; place branch opens the branch for typing when none is set,
// and direct takes none.
func (m *Model) nextRestorePlace() tea.Cmd {
	r := m.restore
	i := 0
	for j, p := range placeOrder {
		if p == r.place {
			i = j
		}
	}
	r.place = placeOrder[(i+1)%len(placeOrder)]
	r.plan++
	if r.place == api.PlaceDirect {
		r.branch = ""
	}
	if r.place == api.PlaceBranch && r.branch == "" {
		r.repos, r.refused = nil, ""
		return m.editRestore("branch")
	}
	return m.replanRestore(r)
}

// editRestore opens the name, the branch or the first prompt for typing.
func (m *Model) editRestore(field string) tea.Cmd {
	r := m.restore
	r.editing = field
	m.input.Prompt = ""
	switch field {
	case "name":
		m.input.SetWidth(32)
		m.input.SetValue(r.name)
	case "branch":
		m.input.SetWidth(40)
		m.input.SetValue(r.branch)
	default:
		m.input.SetWidth(max(10, m.width-4))
		m.input.SetValue(r.prompt)
	}
	m.input.CursorEnd()
	return m.input.Focus()
}

// restoreKey takes the keys of R's confirm: enter restores, e and p open
// the name and the first prompt, esc cancels; while one is open the keys
// type into it.
func (m *Model) restoreKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	r := m.restore
	if r == nil {
		m.closeInput()
		return m, nil
	}
	key := k.String()
	switch key {
	case "esc":
		m.restore = nil
		m.closeInput()
		return m, flash("cancelled", false)
	case "enter":
		switch r.editing {
		case "name":
			r.name = cmp.Or(strings.TrimSpace(m.input.Value()), r.ws.Name)
		case "prompt":
			r.prompt = strings.TrimSpace(m.input.Value())
		case "branch":
			// The branch changes what happens to every repo: the dry run
			// shows it before a second enter restores.
			r.branch = strings.TrimSpace(m.input.Value())
			if r.branch == "" && r.place == api.PlaceBranch {
				r.place = api.PlaceNew
			}
			r.editing = ""
			m.input.Blur()
			return m, m.replanRestore(r)
		}
		if r.refused != "" {
			return m, flash("not restored: "+r.refused, true)
		}
		m.restore = nil
		m.closeInput()
		return m, m.doRestore(r)
	}
	if r.editing == "branch" && key == "tab" && r.place == api.PlaceBranch && strings.TrimSpace(m.input.Value()) == "" {
		// tab goes on to the next place, as in N's branch list.
		r.editing = ""
		m.input.Blur()
		return m, m.nextRestorePlace()
	}
	if r.editing != "" {
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(k)
		return m, cmd
	}
	switch key {
	case "e":
		return m, m.editRestore("name")
	case "p":
		return m, m.editRestore("prompt")
	case "b":
		if r.place == api.PlaceDirect {
			return m, flash("a direct workspace works on what the project folder has checked out: tab to a worktree place first", false)
		}
		return m, m.editRestore("branch")
	case "tab":
		return m, m.nextRestorePlace()
	}
	return m, nil
}

// doRestore restores for real; a name taken in the meantime opens the
// small form again with the next free one, a branch that holds other work
// the branch with a free one.
func (m *Model) doRestore(r *restoreState) tea.Cmd {
	return func() tea.Msg {
		var res api.WorkspaceRestoreResult
		err := m.call(api.MWorkspaceRestore, r.params(false), &res)
		if err != nil && res.SuggestedName != "" {
			next := *r
			next.taken, next.name, next.editing = r.name, res.SuggestedName, ""
			return restorePlanMsg{r: &next}
		}
		if err != nil && res.SuggestedBranch != "" {
			next := *r
			next.held, next.branch, next.editing, next.refused = r.branch, res.SuggestedBranch, "branch", err.Error()
			return restorePlanMsg{r: &next}
		}
		if err != nil {
			return flashMsg{"not restored: " + err.Error(), true}
		}
		text := "restored " + wsTitle(r.ws) + " as " + res.Workspace.Name
		if r.prompt != "" {
			text += " – the agent starts after the setup"
		}
		return createdMsg{res.Workspace.Ref(), text}
	}
}

// restoreRepos: "web, api: continue sulky/tax-export · docs: deleted when
// archived – new from main", repos with the same fate together.
func restoreRepos(r *restoreState) string {
	type fate struct{ repos, what string }
	var out []fate
	for _, x := range r.repos {
		var what string
		switch x.How {
		case api.RestoreContinued:
			what = "continue " + x.Branch
		case api.RestoreFromRemote:
			what = "continue " + x.Branch + " from its remote"
		case api.RestoreNew:
			what = "deleted when archived – " + x.Branch + " new from " + cmp.Or(x.Base, "its base")
			if r.branch != "" || x.OldBranch == "" {
				what = x.Branch + " new from " + cmp.Or(x.Base, "its base")
			}
		case api.RestoreBranched:
			what = x.Branch + " new at the archived commit"
		case api.RestoreDirect:
			what = "the project folder again"
			switch {
			case x.OldBranchUnknown:
				what = "the project folder – could not check branch " + x.OldBranch
			case x.OldBranchDeleted:
				what = "the project folder – " + x.OldBranch + " was deleted: the work is on no branch"
			case x.OldBranch != "":
				what = "the project folder – the work stays on " + x.OldBranch
			}
		default:
			what = x.Note
		}
		name := strings.TrimPrefix(x.Repo, r.ws.ProjectID+"/")
		if n := len(out); n > 0 && out[n-1].what == what {
			out[n-1].repos += ", " + name
			continue
		}
		out = append(out, fate{name, what})
	}
	var parts []string
	for _, f := range out {
		parts = append(parts, f.repos+": "+f.what)
	}
	return strings.Join(parts, " · ")
}

// restorePlaceWord names a restore's place as N's form does.
func restorePlaceWord(place string) string {
	switch place {
	case api.PlaceBranch:
		return "existing branch"
	case api.PlaceDirect:
		return "direct in the project folder"
	}
	return "new branch"
}

// restoreView shows the confirmation, name, branch or first-prompt field
// for a workspace being restored.
func (m *Model) restoreView() string {
	r := m.restore
	if r == nil {
		return ""
	}
	title := wsTitle(r.ws)
	repos := restoreRepos(r)
	keys := func(k ...string) string {
		return sBold.Render(hint(scopeRestore, "enter")) + sDim.Render("   "+hints(scopeRestore, k...))
	}
	lines := []string{rule(m.width)}
	switch r.editing {
	case "name":
		head := "restore " + title + " as:"
		if r.taken != "" {
			head = "the name " + r.taken + " is taken by an active workspace"
		}
		lines = append(lines, sAccent.Render(head), "  name "+m.input.View()+sDim.Render("   "+repos), keys("esc"))
	case "prompt":
		lines = append(lines, sAccent.Render("restore "+title+" as "+r.name+" – the fresh agent starts with:"), "  "+m.input.View(), keys("esc"))
	case "branch":
		head := "restore " + title + " on the branch (every repo; empty: the archived one's):"
		if r.held != "" {
			head = "branch " + r.held + " holds other work – take another:"
		}
		lines = append(lines, sAccent.Render(head), "  branch "+m.input.View()+sDim.Render("   "+restorePlaceWord(r.place)), keys("esc"))
	default:
		lines = append(lines, sAccent.Render("restore "+title+" as "+r.name+"?")+sDim.Render("  a new workspace, a fresh agent:"))
		pl := sDim.Render("  place ") + sBold.Render("‹ "+restorePlaceWord(r.place)+" ›")
		if r.place != api.PlaceDirect {
			pl += sDim.Render("  branch ") + sBold.Render(cmp.Or(r.branch, "the archived one's"))
		}
		lines = append(lines, pl+sDim.Render("   tab: new branch · existing branch · direct"))
		if repos != "" {
			repos += " · "
		}
		lines = append(lines, sDim.Render("  "+repos+"the earlier runs stay above a divider"))
		if r.refused != "" {
			lines = append(lines, sErr.Render("  ! "+r.refused))
		}
		if r.prompt != "" {
			lines = append(lines, sDim.Render("  first prompt: ")+oneLine(r.prompt))
		}
		lines = append(lines, keys("e", "b", "tab", "p", "esc"))
	}
	for i := range lines {
		lines[i] = truncate(lines[i], m.width)
	}
	return strings.Join(lines, "\n")
}
