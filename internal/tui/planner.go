package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
)

// A planner's group in Needs you (board 929): two or more entries that wait
// for the person – a question, an approval, an error, a limit, a failed
// setup, a stall – on workspaces the same planner started stand under one
// line, drawn like a project's line in Projects: ► and the planner's title,
// then the counts by state. It sits where its most urgent entry would. The
// entries' own rows follow, two cells in, while the group is open; it is
// folded by default, and the TUI remembers which are open while it runs.
// Finished work to review (a turn, a pull request, a proposal) never groups.

// plannerGroup is one planner's entries; kids is in the inbox's order.
type plannerGroup struct {
	planner string
	kids    []plannerKid
	index   []int // kids' places in m.inbox
}

// plannerGroups maps the places in m.inbox of the grouped entries to their
// group.
type plannerGroups map[int]*plannerGroup

func (g plannerGroups) of(i int) *plannerGroup { return g[i] }

// plannerFoldKey keys a planner in Model.plannerOpen.
func plannerFoldKey(planner string) string { return planner }

// needsYou reports whether an inbox entry is one that waits for a
// decision or an answer – what groups – and not finished work.
func needsYou(e api.InboxEntry) bool {
	return e.Review == nil && e.Snoozed == nil && (attention.InInbox(e.State) || e.State == attention.SetupFailed)
}

// plannerGroups finds the planners with two or more entries.
func (m *Model) plannerGroups(rows map[string]api.BoardRow) plannerGroups {
	by := map[string]*plannerGroup{}
	for i, e := range m.inbox {
		if !needsYou(e) {
			continue
		}
		p := rows[e.Workspace].Workspace.SpawnedByWorkspace
		if p == "" {
			continue
		}
		g := by[p]
		if g == nil {
			g = &plannerGroup{planner: p}
			by[p] = g
		}
		g.kids = append(g.kids, plannerKid{"inbox|" + cmp.Or(e.ID, e.Workspace), e.State})
		g.index = append(g.index, i)
	}
	out := plannerGroups{}
	for _, g := range by {
		if len(g.kids) < 2 {
			continue
		}
		for _, i := range g.index {
			out[i] = g
		}
	}
	return out
}

// plannerItems are a group's rows: its line and, when it is open, its
// entries.
func (m *Model) plannerItems(g *plannerGroup, rows map[string]api.BoardRow) []item {
	out := []item{{section: "inbox", header: true, plannerHead: true, ref: "planner:" + g.planner, planner: g.planner, kids: g.kids}}
	if m.plannerOpen[plannerFoldKey(g.planner)] {
		for _, i := range g.index {
			it := m.inboxItem(i, rows)
			it.planner = g.planner
			out = append(out, it)
		}
	}
	return out
}

// plannerTitle is the planner's title as a workspace row says it; an
// archived planner's children still group under it.
func (m *Model) plannerTitle(ref string) string {
	for _, r := range m.status.Rows {
		if r.Workspace.Ref() == ref {
			return wsTitle(r.Workspace)
		}
	}
	for _, l := range m.archived {
		if l == nil {
			continue
		}
		for _, w := range l.wss {
			if w.Ref() == ref {
				return wsTitle(w)
			}
		}
	}
	_, name, _ := strings.Cut(ref, "/")
	return name
}

// plannerRows is a group's line, drawn like projectRows: ▼ or ► and the
// planner's title in bold, then ● and the counts by state in the colour of
// the most urgent. A long title is cut inside the title, never the counts.
func (m *Model) plannerRows(it item, w int) []string {
	counts := map[string]int{}
	for _, k := range it.kids {
		counts[k.state]++
	}
	var parts []string
	top := ""
	for _, st := range stateOrder {
		if n := counts[st]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, stateWords[st]))
			if top == "" {
				top = st
			}
		}
	}
	mark := "► "
	if m.plannerOpen[plannerFoldKey(it.planner)] {
		mark = "▼ "
	}
	tail := ""
	if len(parts) > 0 {
		tail = "  " + "● " + strings.Join(parts, " · ")
	}
	title := truncate(m.plannerTitle(it.planner), max(8, w-lipgloss.Width(mark)-lipgloss.Width(tail)))
	line := sBold.Render(mark + title)
	if tail != "" {
		line += stateStyle(top).Render(tail)
	}
	return []string{line}
}

// keptPane is the row the right pane keeps showing while a group's line is
// selected: the workspace last selected.
func (m *Model) keptPane() (item, bool) {
	if m.kept == "" {
		return item{}, false
	}
	i := slices.IndexFunc(m.items, func(it item) bool { return !it.header && it.key() == m.kept })
	if i < 0 {
		return item{}, false
	}
	return m.items[i], true
}

// setPlannerOpen opens a group or folds it and rebuilds the rows; the
// selection stays on its line or entry.
func (m *Model) setPlannerOpen(planner string, open bool) {
	if m.plannerOpen[plannerFoldKey(planner)] == open {
		return
	}
	if open {
		m.plannerOpen[plannerFoldKey(planner)] = true
	} else {
		delete(m.plannerOpen, plannerFoldKey(planner))
	}
	m.rebuild()
}

// selectPlanner selects a planner's line.
func (m *Model) selectPlanner(planner string) {
	for i, it := range m.items {
		if it.plannerHead && it.planner == planner {
			m.sel = i
			return
		}
	}
}

// plannerKey is ←, →, h, l and space on a group's line or an entry in it;
// false: the key moves as it does everywhere.
func (m *Model) plannerKey(key string) bool {
	if m.view != viewOverview {
		return false
	}
	it, ok := m.selectedAny()
	if !ok || it.planner == "" {
		return false
	}
	open := m.plannerOpen[plannerFoldKey(it.planner)]
	switch {
	case it.plannerHead && (key == "right" || key == "l") && !open:
		m.setPlannerOpen(it.planner, true)
	case it.plannerHead && key == "space":
		m.setPlannerOpen(it.planner, !open)
	case it.plannerHead && (key == "left" || key == "h") && open:
		m.setPlannerOpen(it.planner, false)
	case !it.plannerHead && (key == "left" || key == "h"):
		m.setPlannerOpen(it.planner, false)
		m.selectPlanner(it.planner)
	default:
		return false
	}
	return true
}
