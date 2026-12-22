package tui

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/api"
)

// layoutText is a layout as one line: "a b | Work: c d | Private: e".
func layoutText(l api.ProjectLayout) string {
	parts := []string{strings.Join(l.Projects, " ")}
	for _, g := range l.Groups {
		parts = append(parts, g.Name+": "+strings.Join(g.Projects, " "))
	}
	return strings.Join(parts, " | ")
}

func boardLayout() api.ProjectLayout {
	return api.ProjectLayout{
		Projects: []string{"shop", "blog", "website"},
		Groups: []api.ProjectGroup{
			{Name: "Work", Projects: []string{"infra", "api"}},
			{Name: "Private", Projects: []string{"recipes"}},
		},
	}
}

// J and K move a project one row of the list, across a group's header at
// its edge; an emptied group goes; the ends of the list stay put.
func TestMoveProject(t *testing.T) {
	for _, c := range []struct {
		id   string
		dir  int
		want string // "" where nothing moves
		gone []string
	}{
		{"blog", 1, "shop website blog | Work: infra api | Private: recipes", nil},
		{"blog", -1, "blog shop website | Work: infra api | Private: recipes", nil},
		{"shop", -1, "", nil},
		{"website", 1, "shop blog | Work: website infra api | Private: recipes", nil},
		{"infra", -1, "shop blog website infra | Work: api | Private: recipes", nil},
		{"infra", 1, "shop blog website | Work: api infra | Private: recipes", nil},
		{"api", 1, "shop blog website | Work: infra | Private: api recipes", nil},
		{"recipes", -1, "shop blog website | Work: infra api recipes", []string{"Private"}},
		{"recipes", 1, "", nil},
	} {
		got, gone, ok := moveProject(boardLayout(), c.id, c.dir)
		if c.want == "" {
			if ok {
				t.Errorf("%s %+d moved: %s", c.id, c.dir, layoutText(got))
			}
			continue
		}
		if !ok || layoutText(got) != c.want || !slices.Equal(gone, c.gone) {
			t.Errorf("%s %+d: %s (ok %v, gone %v), want %s", c.id, c.dir, layoutText(got), ok, gone, c.want)
		}
	}
	// Without groups the last project has nowhere to go; the layout asked
	// about stays as it was.
	flat := api.ProjectLayout{Projects: []string{"a", "b"}}
	if _, _, ok := moveProject(flat, "b", 1); ok {
		t.Error("J on the last project of a flat list moved")
	}
	before := layoutText(boardLayout())
	l := boardLayout()
	moveProject(l, "website", 1)
	if layoutText(l) != before {
		t.Errorf("moveProject changed its argument: %s", layoutText(l))
	}
}

func TestGroupEdits(t *testing.T) {
	l := boardLayout()
	next, ok := moveGroup(l, "Private", -1)
	if !ok || layoutText(next) != "shop blog website | Private: recipes | Work: infra api" {
		t.Errorf("move group: %s", layoutText(next))
	}
	if _, ok := moveGroup(l, "Work", -1); ok {
		t.Error("the first group moved up")
	}
	next, gone, err := groupWith(l, "blog", "Content")
	if err != nil || layoutText(next) != "shop website | Content: blog | Work: infra api | Private: recipes" || len(gone) != 0 {
		t.Errorf("group with: %s %v %v", layoutText(next), gone, err)
	}
	next, gone, err = groupWith(l, "recipes", " ")
	if err != nil || layoutText(next) != "shop blog website | New Group: recipes | Work: infra api" || !slices.Equal(gone, []string{"Private"}) {
		t.Errorf("an empty name is New Group, and the group the project left goes: %s %v %v", layoutText(next), gone, err)
	}
	if _, _, err := groupWith(l, "blog", "Work"); err == nil {
		t.Error("a second group Work")
	}
	next, ok = ungroup(l, "Work")
	if !ok || layoutText(next) != "shop blog website infra api | Private: recipes" {
		t.Errorf("ungroup: %s", layoutText(next))
	}
	next, err = renameGroup(l, "Work", "Team")
	if err != nil || layoutText(next) != "shop blog website | Team: infra api | Private: recipes" {
		t.Errorf("rename: %s %v", layoutText(next), err)
	}
	if _, err := renameGroup(l, "Work", "Private"); err == nil {
		t.Error("renamed onto another group")
	}
	if layoutText(l) != layoutText(boardLayout()) {
		t.Errorf("an edit changed the layout it was given: %s", layoutText(l))
	}
}

// sidebarText is Projects as the items list it: project ids, group headers
// as [name], a folded group without its projects.
func sidebarText(m *Model) string {
	var out []string
	for _, it := range m.items {
		switch {
		case it.groupHead:
			out = append(out, "["+it.group+"]")
		case it.header:
			out = append(out, it.projectID)
		}
	}
	return strings.Join(out, " ")
}

func lastArrange(t *testing.T, r *recConn) api.ProjectArrangeParams {
	t.Helper()
	calls := r.find(api.MProjectArrange)
	if len(calls) == 0 {
		t.Fatal("no project.arrange")
	}
	var q api.ProjectArrangeParams
	if err := json.Unmarshal([]byte(calls[len(calls)-1]), &q); err != nil {
		t.Fatal(err)
	}
	return q
}

// The list shows the ungrouped projects, each group under its header, a
// group's projects two cells in; a project without a workspace has its
// line too; [ ] step in that order.
func TestProjectsListsGroups(t *testing.T) {
	ps := groupsDay()
	ps = append(ps, projSpec{id: "empty", name: "empty", group: "Private"})
	m, _ := conceptModel(t, ps)
	if got, want := sidebarText(m), "shop blog website [Work] infra api [Private] recipes empty"; got != want {
		t.Fatalf("order %q, want %q", got, want)
	}
	v := plain(m)
	for _, want := range []string{"▼ Work ───", "  ▼ infra  ● 1 stalled", "▼ Private ───", "  ▼ recipes", "  ▼ empty"} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %q:\n%s", want, v)
		}
	}
	if got, want := m.projectIDs(), []string{"shop", "blog", "website", "infra", "api", "recipes", "empty"}; !slices.Equal(got, want) {
		t.Errorf("[ ] steps %v, want %v", got, want)
	}
}

func TestMoveKeys(t *testing.T) {
	m, r := conceptModel(t, groupsDay())
	pickHeader(m, "website")
	key(t, m, "J")
	if got, want := sidebarText(m), "shop blog [Work] website infra api [Private] recipes"; got != want {
		t.Errorf("after J: %q, want %q", got, want)
	}
	if q := lastArrange(t, r); layoutText(api.ProjectLayout(q)) != "shop blog | Work: website infra api | Private: recipes" {
		t.Errorf("sent %s", layoutText(api.ProjectLayout(q)))
	}
	if it, _ := m.selectedAny(); it.projectID != "website" || m.flash != "website moved into Work" {
		t.Errorf("the project keeps the selection (%q), flash %q", it.projectID, m.flash)
	}
	// Twice in a row: the second key works on the first one's layout.
	key(t, m, "K", "K")
	if got, want := sidebarText(m), "shop website blog [Work] infra api [Private] recipes"; got != want {
		t.Errorf("after K K: %q, want %q", got, want)
	}
	// A project that leaves a group alone takes the group with it.
	pickHeader(m, "recipes")
	key(t, m, "K")
	if got, want := sidebarText(m), "shop website blog [Work] infra api recipes"; got != want {
		t.Errorf("after K on recipes: %q, want %q", got, want)
	}
	if want := "recipes moved into Work · Private had no project left and is gone"; m.flash != want {
		t.Errorf("flash %q, want %q", m.flash, want)
	}
	// Moving into a folded group opens it.
	pickGroup(m, "Work")
	key(t, m, "space")
	pickHeader(m, "blog")
	key(t, m, "J")
	if got := m.folded[groupFoldKey("Work")]; got {
		t.Error("blog went into a folded group that stays folded")
	}
	// A key on a workspace row says what to select.
	pick(m, "board", "shop/round-tax")
	key(t, m, "J")
	if !m.flashErr || !strings.Contains(m.flash, "select its line") {
		t.Errorf("J on a workspace: %q", m.flash)
	}
	// K on the first project, J on the last: nothing to send.
	n := len(r.find(api.MProjectArrange))
	pickHeader(m, "shop")
	key(t, m, "K")
	if len(r.find(api.MProjectArrange)) != n {
		t.Error("K on the first project sent a layout")
	}
}

func TestGroupKeys(t *testing.T) {
	m, r := conceptModel(t, groupsDay())
	// J and K on a header move the group.
	pickGroup(m, "Work")
	key(t, m, "J")
	if got, want := sidebarText(m), "shop blog website [Private] recipes [Work] infra api"; got != want {
		t.Errorf("group after J: %q, want %q", got, want)
	}
	if it, _ := m.selectedAny(); !it.groupHead || it.group != "Work" {
		t.Errorf("the group keeps the selection: %+v", it)
	}
	key(t, m, "K")

	// G on a project asks for a name; enter makes the group first.
	pickHeader(m, "blog")
	key(t, m, "G")
	if m.mode != inputGroupNew || !strings.Contains(plain(m), "group name (empty: New Group): ") {
		t.Fatalf("G did not ask for a name (mode %v)", m.mode)
	}
	typeText(m, "Content")
	key(t, m, "enter")
	if got, want := sidebarText(m), "shop website [Content] blog [Work] infra api [Private] recipes"; got != want {
		t.Errorf("after G: %q, want %q", got, want)
	}
	if m.flash != "group Content made with blog" {
		t.Errorf("flash %q", m.flash)
	}
	if it, _ := m.selectedAny(); it.projectID != "blog" {
		t.Errorf("the project stays selected: %+v", it)
	}

	// esc asks nothing; an empty name is New Group.
	pickHeader(m, "website")
	key(t, m, "G", "esc")
	if m.mode != inputNone || len(r.find(api.MProjectArrange)) != 3 {
		t.Errorf("esc made a group (mode %v, %d arranges)", m.mode, len(r.find(api.MProjectArrange)))
	}
	key(t, m, "G", "enter")
	if !strings.Contains(sidebarText(m), "[New Group] website") {
		t.Errorf("empty name: %q", sidebarText(m))
	}

	// e renames, with the old name in the field; a fold goes with it.
	pickGroup(m, "Work")
	key(t, m, "space")
	key(t, m, "e")
	if m.mode != inputGroupRename || m.input.Value() != "Work" {
		t.Fatalf("e on a header: mode %v, field %q", m.mode, m.input.Value())
	}
	for range "Work" {
		key(t, m, "backspace")
	}
	typeText(m, "Team")
	key(t, m, "enter")
	if !strings.Contains(sidebarText(m), "[Team] [Private]") || !m.folded[groupFoldKey("Team")] || m.folded[groupFoldKey("Work")] {
		t.Errorf("renamed: %q, folded %v", sidebarText(m), m.folded)
	}
	if q := lastArrange(t, r); layoutText(api.ProjectLayout(q)) != "shop | New Group: website | Content: blog | Team: infra api | Private: recipes" {
		t.Errorf("sent %s", layoutText(api.ProjectLayout(q)))
	}
	// A name another group has is refused before the daemon is asked.
	n := len(r.find(api.MProjectArrange))
	key(t, m, "e")
	for range "Team" {
		key(t, m, "backspace")
	}
	typeText(m, "Private")
	key(t, m, "enter")
	if !m.flashErr || !strings.Contains(m.flash, "already") || len(r.find(api.MProjectArrange)) != n {
		t.Errorf("a taken name: flash %q", m.flash)
	}

	// G on a header ungroups.
	pickGroup(m, "Team")
	key(t, m, "G")
	if strings.Contains(sidebarText(m), "[Team]") || m.flash != "Team ungrouped · infra, api now follow the other projects" {
		t.Errorf("after G on a header: %q, flash %q", sidebarText(m), m.flash)
	}
	if got, want := sidebarText(m), "shop infra api [New Group] website [Content] blog [Private] recipes"; got != want {
		t.Errorf("the ungrouped projects follow the others: %q, want %q", got, want)
	}
	if it, _ := m.selectedAny(); it.projectID != "infra" {
		t.Errorf("the first of its projects is selected: %+v", it)
	}
}

// space on a group folds it away with its projects, the header keeps the
// selection, enter does the same; a workspace in a folded group is opened
// when something wants it shown.
func TestFoldGroup(t *testing.T) {
	m, _ := conceptModel(t, groupsDay())
	pickHeader(m, "infra")
	key(t, m, "k") // Work's header
	if it, _ := m.selectedAny(); !it.groupHead {
		t.Fatalf("k does not reach the header: %+v", it)
	}
	key(t, m, "space")
	if got, want := sidebarText(m), "shop blog website [Work] [Private] recipes"; got != want {
		t.Errorf("folded: %q, want %q", got, want)
	}
	if v := plain(m); !strings.Contains(v, "► Work ───") || strings.Contains(v, "Move DNS") {
		t.Errorf("a folded group shows ►, no projects:\n%s", v)
	}
	if it, _ := m.selectedAny(); !it.groupHead || it.group != "Work" {
		t.Errorf("the header keeps the selection: %+v", it)
	}
	key(t, m, "enter") // a group does not narrow: it opens again
	if m.view != viewOverview || !strings.Contains(sidebarText(m), "infra api") {
		t.Errorf("enter on a header: view %v, %q", m.view, sidebarText(m))
	}
	// The selected row inside a group that folds elsewhere moves to the
	// header.
	pickHeader(m, "infra")
	m.folded[groupFoldKey("Work")] = true
	m.rebuild()
	if it, _ := m.selectedAny(); !it.groupHead || it.group != "Work" {
		t.Errorf("the selection of a hidden project goes to its group: %+v", it)
	}
	// Asking for a hidden workspace opens its group.
	m.selectRef = "infra/dns"
	m.rebuild()
	if m.folded[groupFoldKey("Work")] {
		t.Error("the group of a selected workspace stays folded")
	}
	if it, _ := m.selected(); it.ref != "infra/dns" {
		t.Errorf("selected %+v", it)
	}
	// Keys that act on a workspace or a project do nothing on a header.
	pickGroup(m, "Work")
	n := len(m.status.Rows)
	for _, k := range []string{"m", "p", "N", "t", "d", "w", "x"} {
		key(t, m, k)
	}
	if m.mode != inputNone && m.mode != inputNewForm || len(m.status.Rows) != n {
		t.Errorf("a key on a header did something: mode %v", m.mode)
	}
}

// The footers show the keys that act on the selection: J/K, G and m on a
// project's line, e, J/K and G on a group's header. The words after the
// keys belong to keys.go, not to this test.
func TestHeaderFooters(t *testing.T) {
	// The footer's key hints, by their keys: the bold part before the
	// nav's "   ".
	keysOf := func(f string) []string {
		var out []string
		for _, h := range strings.Split(strings.SplitN(f, "   ", 2)[0], " · ") {
			if k, _, ok := strings.Cut(h, " "); ok {
				out = append(out, k)
			}
		}
		return out
	}
	m, _ := conceptModel(t, groupsDay())
	pickHeader(m, "blog")
	if got := keysOf(ansi.Strip(m.footer())); !slices.Equal(got, []string{"J/K", "G", "m"}) {
		t.Errorf("a project's line: %q", got)
	}
	pickGroup(m, "Work")
	if got := keysOf(ansi.Strip(m.footer())); !slices.Equal(got, []string{"e", "J/K", "G"}) {
		t.Errorf("a group's header: %q", got)
	}
}

// The daemon refuses: its layout comes back and the reason stays.
func TestArrangeRefused(t *testing.T) {
	m, r := conceptModel(t, groupsDay())
	r.arrangeErr = errors.New("arrange_group_name_taken")
	pickHeader(m, "website")
	key(t, m, "J")
	if !m.flashErr || !strings.Contains(m.flash, "arrange_group_name_taken") {
		t.Errorf("flash %q (error %v)", m.flash, m.flashErr)
	}
	if got, want := sidebarText(m), "shop blog website [Work] infra api [Private] recipes"; got != want {
		t.Errorf("the daemon's layout is back: %q, want %q", got, want)
	}
}

// What an agent started stands under its starter, newest first, as the
// daemon's order of the workspaces holds among the siblings.
func TestTreeRowsKeepNewestFirst(t *testing.T) {
	row := func(name, by string) api.BoardRow {
		r := api.BoardRow{}
		r.Project.ID = "p"
		r.Workspace.ProjectID, r.Workspace.Name, r.Workspace.SpawnedByWorkspace = "p", name, by
		return r
	}
	rows := []api.BoardRow{row("main", ""), row("plan", ""), row("c3", "p/plan"), row("c2", "p/plan"), row("c1", "p/plan"), row("old", "")}
	out, nested := treeRows(rows)
	var names []string
	for _, r := range out {
		names = append(names, r.Workspace.Name)
	}
	if got, want := strings.Join(names, " "), "main plan c3 c2 c1 old"; got != want {
		t.Errorf("order %q, want %q", got, want)
	}
	if !nested["p/c3"] || nested["p/plan"] {
		t.Errorf("nested %v", nested)
	}
}

// A snapshot fetched before the daemon wrote the layout does not put the
// old order back on screen; once the status shows the new one, it is done.
func TestStaleSnapshotKeepsTheLayout(t *testing.T) {
	m, _ := conceptModel(t, groupsDay())
	old := m.status
	pickHeader(m, "website")
	key(t, m, "J")
	want := "shop blog [Work] website infra api [Private] recipes"
	m.Update(snapshotMsg{old, m.inbox, m.usage, m.editor})
	if got := sidebarText(m); got != want {
		t.Fatalf("a stale snapshot: %q, want %q", got, want)
	}
	drive(t, m, m.fetchSnapshot(), 0)
	if got := sidebarText(m); got != want || m.pending != nil {
		t.Errorf("the daemon's own layout: %q (pending %v), want %q", got, m.pending, want)
	}
	// With nothing pending the status wins again.
	m.Update(snapshotMsg{old, m.inbox, m.usage, m.editor})
	if got := sidebarText(m); got != "shop blog website [Work] infra api [Private] recipes" {
		t.Errorf("without a pending layout the status wins: %q", got)
	}
}
