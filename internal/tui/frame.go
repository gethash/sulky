package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/gethash/sulky/internal/api"
)

// The frame around the four views Inbox, Board, Git and Activity: line 1
// names them and the scope, 1–4 switch between them, [ and ] step the
// scope through the projects, esc widens and q goes back to the Inbox. A
// project is a scope, not a place: Board, Git and Activity share it, the
// Inbox is never narrowed.

// frameViews are the four views in the order of their keys.
var frameViews = []view{viewOverview, viewBoard, viewGit, viewActivity}

// viewNames are how line 1 names them.
var viewNames = map[view]string{viewOverview: "Inbox", viewBoard: "Board", viewGit: "Git", viewActivity: "Activity"}

// frameKey handles the frame's keys in the four views; nil: nothing to do.
func (m *Model) frameKey(key string) tea.Cmd {
	switch key {
	case "1", "2", "3", "4":
		return m.showView(frameViews[key[0]-'1'])
	case "[", "]":
		if m.view == viewOverview {
			return nil
		}
		return m.stepScope(map[string]int{"]": 1, "[": -1}[key])
	case "esc":
		switch {
		case m.view == viewOverview:
			return nil
		case m.scope != "":
			return m.setScope("")
		}
		return m.showView(viewOverview)
	case "q":
		return m.showView(viewOverview)
	case "g":
		if m.view == viewGit || m.view == viewActivity {
			return tea.Batch(m.fetchSnapshot(), m.enterView())
		}
		return m.fetchSnapshot()
	}
	return nil
}

// showView shows one of the four views; the scope stays.
func (m *Model) showView(v view) tea.Cmd {
	if m.view == v {
		return nil
	}
	m.view = v
	return m.enterView()
}

// setScope narrows to a project ("": every project) in the view shown.
func (m *Model) setScope(project string) tea.Cmd {
	m.scope, m.boardSel = project, 0
	m.boardSelRef = "" // the focus is pane 0 of the new scope; a stale ref would jump it back
	return m.enterView()
}

// stepScope is [ and ]: the previous or next project in the order of
// Projects, every project before the first and after the last.
func (m *Model) stepScope(dir int) tea.Cmd {
	ids := m.projectIDs()
	i := slices.Index(ids, m.scope) // -1: every project
	i += dir
	switch {
	case i >= len(ids):
		i = -1
	case i < -1:
		i = len(ids) - 1
	}
	if i < 0 {
		return m.setScope("")
	}
	return m.setScope(ids[i])
}

// projectIDs are the projects in the order of Projects.
func (m *Model) projectIDs() []string {
	var out []string
	for _, p := range m.status.Projects {
		out = append(out, p.ID)
	}
	for _, r := range m.status.Rows { // a project the summary does not have (yet)
		if !slices.Contains(out, r.Project.ID) {
			out = append(out, r.Project.ID)
		}
	}
	return out
}

// enterView readies the view shown for the scope: Git and Activity get a
// fresh state and load it, the Board and the Inbox their panes.
func (m *Model) enterView() tea.Cmd {
	switch m.view {
	case viewGit:
		m.git = newGitState(m.scope)
		return m.loadGit(m.git)
	case viewActivity:
		m.act = m.freshActivity()
		return m.loadActivity(m.act)
	case viewBoard:
		if n := min(len(m.boardItems()), 4); m.boardSel >= n {
			m.boardSel = max(0, n-1)
		}
	}
	return m.afterSelection()
}

// viewKey gives Git and Activity their own keys first; false: not taken.
func (m *Model) viewKey(key string) (tea.Cmd, bool) {
	switch m.view {
	case viewGit:
		return m.gitKey(m.gitView(), key)
	case viewActivity:
		return m.activityKey(m.actView(), key)
	}
	return nil, false
}

// viewOnEvent lets the view shown reload what an event changed.
func (m *Model) viewOnEvent(e api.Event) tea.Cmd {
	switch {
	case m.view == viewGit && m.git != nil:
		return m.gitOnEvent(m.git, e)
	case m.view == viewActivity && m.act != nil:
		return m.activityOnEvent(m.act, e)
	case m.sidePanel() && m.tl != nil:
		return m.tlOnEvent(e)
	case m.sidePanel():
		return m.histOnEvent(e)
	}
	return nil
}

// updateViews applies what Git and Activity loaded.
func (m *Model) updateViews(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case gitMsg:
		if m.git != nil {
			m.git.apply(msg)
		}
		return nil, true
	case activityMsg:
		if m.act != nil {
			m.act.apply(msg)
		}
		return nil, true
	}
	return nil, false
}

// gitView and actView are the views' states, made for the scope when the
// view was shown some other way than through the frame.
func (m *Model) gitView() *gitState {
	if m.git == nil {
		m.git = newGitState(m.scope)
	}
	return m.git
}

func (m *Model) actView() *activityState {
	if m.act == nil {
		m.act = newActivityState(m.scope)
	}
	return m.act
}

// freshActivity is a new Activity state for the scope that keeps the range
// picked with t: a change of scope or a detour through the Inbox does not
// reset it.
func (m *Model) freshActivity() *activityState {
	a := newActivityState(m.scope)
	if m.act != nil {
		a.rng, a.shownRng = m.act.rng, m.act.rng
	}
	return a
}

// frameView is the one of the four views that is shown, or that the diff,
// help or an overlay stands over.
func (m *Model) frameView() view {
	v := m.view
	for range 3 { // help over the diff over the Board
		switch v {
		case viewHelp:
			v = m.helpFrom
		case viewDiff, viewOptions, viewPlan, viewPrune:
			v = m.prevView
		case viewTerminals, viewSubagents, viewSubagent, viewRewind, viewOutline, viewTasks, viewQuestion:
			v = m.overlayFrom
		}
	}
	if _, ok := viewNames[v]; !ok {
		return viewOverview
	}
	return v
}

// scopeWord names the scope as line 1 shows it.
func (m *Model) scopeWord() string {
	if m.scope == "" {
		return "all projects"
	}
	return m.scope
}

// viewLine is line 1 after what needs you: the four views with their
// keys, the shown one bold, then │ and the scope (Activity adds its
// range). Below 100 columns the views shrink to their keys; what still
// does not fit loses the scope.
func (m *Model) viewLine(lead string) string {
	shown := m.frameView()
	var names, keys []string
	for i, v := range frameViews {
		n := string(rune('1' + i))
		st := sDim
		if v == shown {
			st = sAccent
		}
		names = append(names, st.Render(n+" "+viewNames[v]))
		keys = append(keys, st.Render(n))
	}
	scope := sDim.Render("every project")
	if shown != viewOverview {
		scope = sBold.Render(m.scopeWord())
		if shown == viewActivity && m.act != nil {
			if r := m.act.rangeWord(); r != "" {
				scope += sDim.Render(" · " + r)
			}
		}
	}
	views := strings.Join(names, "  ")
	if m.width < 100 {
		views = strings.Join(keys, " ")
	}
	gap := sDim.Render("   ")
	line := lead + gap + views + sDim.Render("   │ ") + scope
	if lipgloss.Width(line) > m.width {
		line = lead + gap + views
	}
	return truncate(line, m.width)
}

// viewFoot is the footer of Git or Activity: the keys the view names,
// then its own navigation inside the frame's.
func (m *Model) viewFoot(sc keyScope, keys, nav string) ([]string, []string) {
	var ks, own []string
	if keys != "" {
		ks = []string{keys}
	}
	if nav != "" {
		own = []string{nav}
	}
	return ks, m.frameNav(sc, own...)
}

// frameNav is the end of the footer in Board, Git and Activity: the
// view's own navigation, then the frame's keys.
func (m *Model) frameNav(sc keyScope, own ...string) []string {
	nav := []string{hint(scopeAnyView, "?"), hint(sc, "1")}
	nav = append(nav, own...)
	nav = append(nav, hint(sc, "]"))
	if m.scope != "" {
		nav = append(nav, hint(sc, "esc"))
	} else {
		nav = append(nav, hint(sc, "esc", "Inbox"))
	}
	return append(nav, hint(sc, "q", "Inbox"))
}
