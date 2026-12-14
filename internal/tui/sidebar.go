package tui

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/api"
)

// The person's order of the projects and their groups in Projects: the
// ungrouped projects first, then each group as a header line with its
// projects, one level only. The daemon keeps the layout in config.toml's
// [sidebar]; the TUI reads it from status.projects (in layout order, a
// group's name on each project), changes a copy here and sends the whole
// new layout (project.arrange).

// defaultGroup names a group the person gave no name.
const defaultGroup = "New Group"

// groupFoldKey is the key of a group in Model.folded; project ids hold no
// colon, so it cannot clash with one.
func groupFoldKey(name string) string { return "group:" + name }

// layoutOf reads the projects of the status as a layout: the ungrouped
// ones in order, then the groups in the order of their first project.
func layoutOf(ps []api.ProjectSummary) api.ProjectLayout {
	l := api.ProjectLayout{Projects: []string{}, Groups: []api.ProjectGroup{}}
	for _, p := range ps {
		if p.Group == "" {
			l.Projects = append(l.Projects, p.ID)
			continue
		}
		i := slices.IndexFunc(l.Groups, func(g api.ProjectGroup) bool { return g.Name == p.Group })
		if i < 0 {
			l.Groups = append(l.Groups, api.ProjectGroup{Name: p.Group})
			i = len(l.Groups) - 1
		}
		l.Groups[i].Projects = append(l.Groups[i].Projects, p.ID)
	}
	return l
}

// cloneLayout is a copy the caller may change.
func cloneLayout(l api.ProjectLayout) api.ProjectLayout {
	out := api.ProjectLayout{Projects: slices.Clone(l.Projects), Groups: make([]api.ProjectGroup, 0, len(l.Groups))}
	if out.Projects == nil {
		out.Projects = []string{}
	}
	for _, g := range l.Groups {
		out.Groups = append(out.Groups, api.ProjectGroup{Name: g.Name, Projects: slices.Clone(g.Projects)})
	}
	return out
}

// dropEmpty removes the groups without a project and returns their names.
func dropEmpty(l *api.ProjectLayout) (gone []string) {
	l.Groups = slices.DeleteFunc(l.Groups, func(g api.ProjectGroup) bool {
		if len(g.Projects) == 0 {
			gone = append(gone, g.Name)
			return true
		}
		return false
	})
	return gone
}

// groupIn names the group that holds id; "" for an ungrouped project.
func groupIn(l api.ProjectLayout, id string) string {
	for _, g := range l.Groups {
		if slices.Contains(g.Projects, id) {
			return g.Name
		}
	}
	return ""
}

// moveProject takes id one row down (dir 1) or up (dir -1) in the list as
// Projects shows it. At the edge of its list it crosses the next group
// header: down from the last ungrouped project it becomes the first of the
// first group, down from a group's last the first of the next group; up
// from a group's first it becomes the last of the group above, or the last
// ungrouped one from the first group. ok is false where there is nowhere
// to go. A group left without a project is dropped (gone).
func moveProject(l api.ProjectLayout, id string, dir int) (next api.ProjectLayout, gone []string, ok bool) {
	next = cloneLayout(l)
	// The lists in display order: the ungrouped ones, then the groups.
	lists := []*[]string{&next.Projects}
	for i := range next.Groups {
		lists = append(lists, &next.Groups[i].Projects)
	}
	li := slices.IndexFunc(lists, func(s *[]string) bool { return slices.Contains(*s, id) })
	if li < 0 {
		return l, nil, false
	}
	list := lists[li]
	i := slices.Index(*list, id)
	switch to := i + dir; {
	case to >= 0 && to < len(*list):
		(*list)[i], (*list)[to] = (*list)[to], (*list)[i]
		return next, nil, true
	case dir > 0 && li+1 < len(lists):
		*list = slices.Delete(*list, i, i+1)
		*lists[li+1] = slices.Insert(*lists[li+1], 0, id)
	case dir < 0 && li > 0:
		*list = slices.Delete(*list, i, i+1)
		*lists[li-1] = append(*lists[li-1], id)
	default:
		return l, nil, false
	}
	return next, dropEmpty(&next), true
}

// moveGroup takes a group one place among the groups.
func moveGroup(l api.ProjectLayout, name string, dir int) (api.ProjectLayout, bool) {
	i := slices.IndexFunc(l.Groups, func(g api.ProjectGroup) bool { return g.Name == name })
	to := i + dir
	if i < 0 || to < 0 || to >= len(l.Groups) {
		return l, false
	}
	next := cloneLayout(l)
	next.Groups[i], next.Groups[to] = next.Groups[to], next.Groups[i]
	return next, true
}

// groupWith makes a new group of id: it stands first among the groups. A
// group the project leaves empty is dropped (gone).
func groupWith(l api.ProjectLayout, id, name string) (next api.ProjectLayout, gone []string, err error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		name = defaultGroup
	case len([]rune(name)) > 64:
		return l, nil, errors.New("a group's name is 64 characters at most")
	}
	if slices.ContainsFunc(l.Groups, func(g api.ProjectGroup) bool { return g.Name == name }) {
		return l, nil, fmt.Errorf("there is a group %q already", name)
	}
	next = cloneLayout(l)
	next.Projects = slices.DeleteFunc(next.Projects, func(p string) bool { return p == id })
	for i := range next.Groups {
		next.Groups[i].Projects = slices.DeleteFunc(next.Groups[i].Projects, func(p string) bool { return p == id })
	}
	gone = dropEmpty(&next)
	next.Groups = slices.Insert(next.Groups, 0, api.ProjectGroup{Name: name, Projects: []string{id}})
	return next, gone, nil
}

// ungroup drops a group: its projects follow the ungrouped ones, in their
// order.
func ungroup(l api.ProjectLayout, name string) (api.ProjectLayout, bool) {
	i := slices.IndexFunc(l.Groups, func(g api.ProjectGroup) bool { return g.Name == name })
	if i < 0 {
		return l, false
	}
	next := cloneLayout(l)
	next.Projects = append(next.Projects, next.Groups[i].Projects...)
	next.Groups = slices.Delete(next.Groups, i, i+1)
	return next, true
}

// renameGroup renames a group; the new name must be free.
func renameGroup(l api.ProjectLayout, old, name string) (api.ProjectLayout, error) {
	name = strings.TrimSpace(name)
	i := slices.IndexFunc(l.Groups, func(g api.ProjectGroup) bool { return g.Name == old })
	switch {
	case i < 0:
		return l, fmt.Errorf("no group %q", old)
	case name == "":
		return l, errors.New("a group needs a name")
	case len([]rune(name)) > 64:
		return l, errors.New("a group's name is 64 characters at most")
	case name != old && slices.ContainsFunc(l.Groups, func(g api.ProjectGroup) bool { return g.Name == name }):
		return l, fmt.Errorf("there is a group %q already", name)
	}
	next := cloneLayout(l)
	next.Groups[i].Name = name
	return next, nil
}

// sidebarGroup is one group of Projects: its name and its projects in
// order.
type sidebarGroup struct {
	name     string
	projects []api.ProjectSummary
}

// sidebar is the projects of Projects in the person's order: the
// ungrouped ones, then the groups. A project that has rows but is not in
// the status's list (a daemon that does not list every project) follows
// the ungrouped ones.
func (m *Model) sidebar() (ungrouped []api.ProjectSummary, groups []sidebarGroup) {
	seen := map[string]bool{}
	for _, p := range m.status.Projects {
		seen[p.ID] = true
		if p.Group == "" {
			ungrouped = append(ungrouped, p)
			continue
		}
		i := slices.IndexFunc(groups, func(g sidebarGroup) bool { return g.name == p.Group })
		if i < 0 {
			groups = append(groups, sidebarGroup{name: p.Group})
			i = len(groups) - 1
		}
		groups[i].projects = append(groups[i].projects, p)
	}
	for _, r := range m.status.Rows {
		if !seen[r.Project.ID] {
			seen[r.Project.ID] = true
			ungrouped = append(ungrouped, api.ProjectSummary{ID: r.Project.ID, Name: r.Project.Name})
		}
	}
	return ungrouped, groups
}

// groupOfProject is the name of the group that holds a project; "" if it is
// ungrouped.
func (m *Model) groupOfProject(id string) string {
	for _, p := range m.status.Projects {
		if p.ID == id {
			return p.Group
		}
	}
	return ""
}

// unfoldProject opens a project and the group that holds it, so its rows
// are in Projects.
func (m *Model) unfoldProject(id string) {
	delete(m.folded, id)
	if g := m.groupOfProject(id); g != "" {
		delete(m.folded, groupFoldKey(g))
	}
}

// applyLayout puts a layout into the status at once, so the next key
// works on it before the daemon's answer: the projects in its order with
// their group, and the rows by project in that order (a project's own rows
// keep theirs).
func (m *Model) applyLayout(l api.ProjectLayout) {
	have := map[string]api.ProjectSummary{}
	for _, p := range m.status.Projects {
		have[p.ID] = p
	}
	var out []api.ProjectSummary
	add := func(id, group string) {
		if p, ok := have[id]; ok {
			p.Group = group
			out = append(out, p)
			delete(have, id)
		}
	}
	for _, id := range l.Projects {
		add(id, "")
	}
	for _, g := range l.Groups {
		for _, id := range g.Projects {
			add(id, g.Name)
		}
	}
	for _, p := range m.status.Projects { // none the layout names: where they were, at the end
		if _, ok := have[p.ID]; ok {
			out = append(out, p)
		}
	}
	m.status.Projects = out
	order := map[string]int{}
	for i, p := range out {
		order[p.ID] = i
	}
	slices.SortStableFunc(m.status.Rows, func(a, b api.BoardRow) int {
		ia, oka := order[a.Project.ID]
		ib, okb := order[b.Project.ID]
		switch {
		case !oka && !okb:
			return 0
		case !oka:
			return 1
		case !okb:
			return -1
		}
		return ia - ib
	})
}

// arrangeMsg is the daemon's answer to project.arrange.
type arrangeMsg struct {
	note string // what to say on success; "" for none
	err  error
}

// pendingLayout is the layout the person asked for, until the status
// shows it: a snapshot fetched before the daemon wrote it must not put the
// old order back on screen for a moment, and the next key works on this
// one.
type pendingLayout struct {
	layout   api.ProjectLayout
	inFlight int       // project.arrange calls not answered yet
	until    time.Time // once answered: how long a snapshot may still be older
}

// settleLayout is a snapshot's say about the layout: where it shows the
// pending one, it is done; where it is older, the pending one stays on
// screen.
func (m *Model) settleLayout() {
	p := m.pending
	if p == nil {
		return
	}
	switch {
	case layoutKey(layoutOf(m.status.Projects)) == layoutKey(p.layout):
		if p.inFlight <= 0 {
			m.pending = nil
		}
	case p.inFlight > 0 || m.now().Before(p.until):
		m.applyLayout(p.layout)
	default:
		m.pending = nil
	}
}

// layoutKey is a layout as one string, to compare two of them.
func layoutKey(l api.ProjectLayout) string {
	var b strings.Builder
	b.WriteString(strings.Join(l.Projects, "\x00"))
	for _, g := range l.Groups {
		b.WriteString("\x01" + g.Name + "\x02" + strings.Join(g.Projects, "\x00"))
	}
	return b.String()
}

// arrange sends the whole layout. The status already shows it
// (applyLayout); a refusal puts the daemon's layout back and says why.
func (m *Model) arrange(l api.ProjectLayout, note string) tea.Cmd {
	if m.pending == nil {
		m.pending = &pendingLayout{}
	}
	m.pending.layout, m.pending.inFlight = l, m.pending.inFlight+1
	return func() tea.Msg {
		var res api.ProjectLayout
		err := m.call(api.MProjectArrange, api.ProjectArrangeParams(l), &res)
		return arrangeMsg{note: note, err: err}
	}
}

// moveKey is J and K in Projects: the selected project one row down or up,
// or a group header's group among the groups.
func (m *Model) moveKey(dir int) tea.Cmd {
	it, ok := m.selectedAny()
	if !ok || it.section != "board" || !it.header {
		return flash("J/K move a project or a group – select its line in Projects first", true)
	}
	l := layoutOf(m.status.Projects)
	if it.groupHead {
		next, ok := moveGroup(l, it.group, dir)
		if !ok {
			return nil
		}
		return m.setLayout(next, "")
	}
	from := groupIn(l, it.projectID)
	next, gone, ok := moveProject(l, it.projectID, dir)
	if !ok {
		return nil
	}
	note := ""
	switch to := groupIn(next, it.projectID); {
	case to == from:
	case to != "":
		note = it.projectID + " moved into " + to
		delete(m.folded, groupFoldKey(to)) // so the project stays in view
	default:
		note = it.projectID + " left " + from
	}
	return m.setLayout(next, note+goneNote(gone))
}

// goneNote says which groups the move left empty: " · Private had no
// project left and is gone".
func goneNote(gone []string) string {
	if len(gone) == 0 {
		return ""
	}
	return " · " + strings.Join(gone, ", ") + " had no project left and is gone"
}

// setLayout shows a layout and sends it.
func (m *Model) setLayout(l api.ProjectLayout, note string) tea.Cmd {
	m.applyLayout(l)
	m.rebuild()
	return tea.Batch(m.arrange(l, note), m.afterSelection())
}

// groupKey is G in Projects: on a project's line a new group made of it,
// the name asked for in the footer's place; on a group's header, ungroup it.
func (m *Model) groupKey() tea.Cmd {
	it, ok := m.selectedAny()
	if !ok || it.section != "board" || !it.header {
		return flash("G makes a group of a project, or ungroups a group – select its line in Projects first", true)
	}
	if !it.groupHead {
		return m.startInput(inputGroupNew, it, "group name (empty: "+defaultGroup+"): ")
	}
	l := layoutOf(m.status.Projects)
	var members []string
	for _, g := range l.Groups {
		if g.Name == it.group {
			members = g.Projects
		}
	}
	next, ok := ungroup(l, it.group)
	if !ok {
		return nil
	}
	delete(m.folded, groupFoldKey(it.group))
	note := it.group + " ungrouped"
	if len(members) > 0 {
		note += " · " + strings.Join(members, ", ") + " now follow the other projects"
	}
	cmd := m.setLayout(next, note)
	if len(members) > 0 {
		m.selectProject(members[0])
	}
	return cmd
}

// renameGroupKey is e on a group's header: the name asked for, the old
// one in the field.
func (m *Model) renameGroupKey(it item) tea.Cmd {
	cmd := m.startInput(inputGroupRename, it, "rename group: ")
	m.input.SetValue(it.group)
	m.input.CursorEnd()
	return cmd
}

// submitGroup runs the name typed for a new group (inputGroupNew) or a
// renamed one.
func (m *Model) submitGroup(mode inputMode, it item, text string) tea.Cmd {
	l := layoutOf(m.status.Projects)
	if mode == inputGroupRename {
		if strings.TrimSpace(text) == it.group {
			return nil
		}
		next, err := renameGroup(l, it.group, text)
		if err != nil {
			return flash(err.Error(), true)
		}
		name := strings.TrimSpace(text)
		if m.folded[groupFoldKey(it.group)] {
			m.folded[groupFoldKey(name)] = true
		}
		delete(m.folded, groupFoldKey(it.group))
		cmd := m.setLayout(next, it.group+" renamed to "+name)
		for i, x := range m.items { // the same group under its new name
			if x.groupHead && x.group == name {
				m.sel = i
			}
		}
		return cmd
	}
	next, gone, err := groupWith(l, it.projectID, text)
	if err != nil {
		return flash(err.Error(), true)
	}
	name := cmp.Or(strings.TrimSpace(text), defaultGroup)
	m.selectProject(it.projectID)
	return m.setLayout(next, "group "+name+" made with "+it.projectID+goneNote(gone))
}

// groupRows is a group's header line: ▼ or ► and its name in bold, a rule
// to the edge, so it cannot be taken for a project (which carries its ●
// and counts).
func (m *Model) groupRows(it item, w int) []string {
	mark := "▼ "
	if m.folded[groupFoldKey(it.group)] {
		mark = "► "
	}
	head := mark + it.group + " "
	if ansi.StringWidth(head) >= w {
		return []string{sBold.Render(truncate(head, w))}
	}
	return []string{sBold.Render(head) + lipgloss.NewStyle().Foreground(cBorder).Render(strings.Repeat("─", w-ansi.StringWidth(head)))}
}

// groupPane is what the pane shows for a group's header.
func (m *Model) groupPane(it item, w int) string {
	var ps []api.ProjectSummary
	for _, p := range m.status.Projects {
		if p.Group == it.group {
			ps = append(ps, p)
		}
	}
	lines := []string{sBold.Render(truncate(it.group, w-16)) + sDim.Render(" · group of "+plural(len(ps), "project")), ""}
	for _, p := range ps {
		lines = append(lines, truncate("  "+cell(p.ID, 24)+sDim.Render(plural(len(m.projectItems(p.ID)), "workspace")), w))
	}
	lines = append(lines, "", sDim.Render(wrap("e renames the group · J/K move it among the groups · G ungroups it, its projects follow the other ones · space folds it", w)))
	return strings.Join(lines, "\n")
}

// foldGroup is space on a group's header: fold the group or open it. The
// header keeps the selection.
func (m *Model) foldGroup(name string) tea.Cmd {
	k := groupFoldKey(name)
	m.folded[k] = !m.folded[k]
	m.rebuild()
	for i, it := range m.items {
		if it.groupHead && it.group == name {
			m.sel = i
		}
	}
	return m.afterSelection()
}
