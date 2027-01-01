package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

func restingItem(repos ...store.WorkspaceRepo) item {
	return item{ws: store.Workspace{Kind: store.KindWorktree, Name: "w", Repos: repos}}
}

// A resting row says the first fact that applies, in the app's order:
// overlaps, an open pull request with its checks, landed, the size of the
// change; nothing else leaves the age alone.
func TestRowFactPriority(t *testing.T) {
	pr := store.WorkspaceRepo{IsWorktree: true, PRNumber: 44, PRState: "open", PRChecks: "success", Added: 5, Deleted: 1}
	cases := []struct {
		name string
		it   item
		want string
	}{
		{"nothing", restingItem(store.WorkspaceRepo{IsWorktree: true}), ""},
		{"diff", restingItem(store.WorkspaceRepo{IsWorktree: true, Added: 212, Deleted: 40}), "+212 −40"},
		{"diff over two repos", restingItem(store.WorkspaceRepo{IsWorktree: true, Added: 2, Deleted: 1}, store.WorkspaceRepo{IsWorktree: true, Added: 3}), "+5 −1"},
		{"pr ok", restingItem(pr), "#44 ok"},
		{"pr failing", restingItem(withPR(pr, 45, "open", "failure")), "#45 failing"},
		{"pr pending", restingItem(withPR(pr, 46, "open", "pending")), "#46 pending"},
		{"pr without checks", restingItem(withPR(pr, 47, "open", "")), "#47"},
		{"draft", restingItem(withPR(pr, 48, "draft", "success")), "#48 draft"},
		{"a merged pr is no open pr", restingItem(withPR(landed_(), 9, "merged", "")), "landed"},
		{"landed", restingItem(landed_()), "landed"},
	}
	for _, c := range cases {
		if got, _ := rowFact(c.it); got != c.want {
			t.Errorf("%s: fact %q, want %q", c.name, got, c.want)
		}
	}
	// overlaps outrank the pull request.
	it := restingItem(pr)
	it.conflicts = []workspace.Conflict{{With: "shop/other"}, {With: "shop/third"}}
	if got, _ := rowFact(it); got != "overlaps 2" {
		t.Errorf("overlaps: %q", got)
	}
}

// landed_ is a worktree whose work landed in its base.
func landed_() store.WorkspaceRepo {
	return landed(store.WorkspaceRepo{IsWorktree: true, IsGit: true})
}

// Last activity is the latest of the session's state and end, the
// workspace's state and creation and the pull request's last change; seven
// days of none dim the row.
func TestLastActivityAndStale(t *testing.T) {
	now := galleryNow
	ms := func(d time.Duration) int64 { return now.Add(-d).UnixMilli() }
	it := item{ws: store.Workspace{CreatedAt: ms(10 * 24 * time.Hour), StateSince: ms(9 * 24 * time.Hour)}}
	if got := lastActivity(it); got != ms(9*24*time.Hour) {
		t.Fatalf("workspace alone: %d", got)
	}
	if !stale(it, now) {
		t.Fatal("nine days without anything is stale")
	}
	it.session = &store.Session{StateSince: ms(8 * 24 * time.Hour), EndedAt: ms(30 * time.Hour)}
	if got := lastActivity(it); got != ms(30*time.Hour) || stale(it, now) {
		t.Fatalf("a session's end counts: %d stale %v", got, stale(it, now))
	}
	it.session = nil
	it.ws.Repos = []store.WorkspaceRepo{{PRSince: ms(2 * time.Hour)}}
	if got := lastActivity(it); got != ms(2*time.Hour) || stale(it, now) {
		t.Fatalf("a pull request's change counts: %d", got)
	}
	// exactly seven days is stale, a minute less is not
	it = item{ws: store.Workspace{CreatedAt: ms(7 * 24 * time.Hour)}}
	if !stale(it, now) {
		t.Fatal("seven days is stale")
	}
	it.ws.CreatedAt = ms(7*24*time.Hour - time.Minute)
	if stale(it, now) {
		t.Fatal("a minute short of seven days is not")
	}
	if stale(item{}, now) {
		t.Fatal("a row without any time is not stale")
	}
}

// The facts line under a project: the folder's branch and what changed.
func TestFolderFacts(t *testing.T) {
	repo := func(branch string, changed int) store.WorkspaceRepo {
		return store.WorkspaceRepo{IsGit: true, Branch: branch, Changed: changed}
	}
	main := func(rs ...store.WorkspaceRepo) *item {
		return &item{ws: store.Workspace{Kind: store.KindMain, Repos: rs}}
	}
	cases := []struct {
		name string
		it   *item
		want string
	}{
		{"no main row", nil, ""},
		{"clean", main(repo("main", 0)), "on main · clean"},
		{"changed", main(repo("main", 3)), "on main · 3 changed"},
		{"two repos on one branch", main(repo("dev", 1), repo("dev", 2)), "on dev · 3 changed"},
		{"two branches", main(repo("main", 1), repo("release", 3)), "on 2 branches · 4 changed"},
		{"two branches, clean", main(repo("main", 0), repo("release", 0)), "on 2 branches · clean"},
		{"detached", main(repo("", 0)), "on detached · clean"},
		{"no git", main(store.WorkspaceRepo{Path: "/x"}), "no git"},
	}
	for _, c := range cases {
		if got := folderFacts(c.it); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// Projects leaves out a main nothing ran in and lists it once it has a
// session; the Board keeps it either way. The project line carries the
// folder's facts.
func TestFreshMainHiddenInProjects(t *testing.T) {
	m, _ := conceptModel(t, nil)
	for _, it := range m.items {
		if it.section == "board" && it.ref == "shop/main" {
			t.Fatalf("a fresh main is a row in Projects: %+v", it.ref)
		}
	}
	v := plain(m)
	if strings.Contains(v, "your folder   ") || !strings.Contains(v, "on main · 3 changed · PR 1 · run :10040") {
		t.Fatalf("project line misses the folder's facts:\n%s", v)
	}
	openBoard(m, "shop", "shop/main")
	if its := m.boardItems(); len(its) != 5 {
		t.Fatalf("the Board has %d workspaces, want all 5 of shop with the fresh folder", len(its))
	}
	if it, ok := m.selected(); !ok || it.ws.Kind != store.KindMain || wsTitle(it.ws) != "your folder" {
		t.Fatalf("the Board's selection: %+v", it.ws)
	}

	m, _ = conceptModel(t, folderDay())
	found := false
	for _, it := range m.items {
		found = found || (it.section == "board" && it.ref == "shop/main" && !it.header)
	}
	if !found || !strings.Contains(plain(m), "on main · 3 changed") {
		t.Fatalf("a main with a session is no row:\n%s", plain(m))
	}
}

// Moving down through Projects never lands on a hidden main.
func TestNavigationSkipsHiddenMain(t *testing.T) {
	m, _ := conceptModel(t, nil)
	pickHeader(m, "shop")
	for i := 0; i < 12; i++ {
		key(t, m, "j")
		if it, ok := m.selectedAny(); ok && it.ws.Kind == store.KindMain {
			t.Fatalf("the selection reached a main after %d steps: %s", i+1, it.ref)
		}
	}
}

// A resting row names its fact in the word's column and the age of the
// last activity in the age's; a row untouched for a week dims its title.
func TestRestingRowsRender(t *testing.T) {
	m, _ := conceptModel(t, factsDay())
	v := plain(m)
	// The project's line carries the folder's facts.
	if !strings.Contains(v, "on main · 4 changed · PR 3") {
		t.Errorf("the project's facts line:\n%s", v)
	}
	// Every resting row says the priority's first fact that applies (the
	// running row says its state instead) and the age of its last
	// activity after it.
	for _, it := range m.items {
		if it.section != "board" || it.header || it.archived || rowState(it) != stateIdle {
			continue
		}
		fact, _ := rowFact(it)
		row := ansi.Strip(m.boardRows(it, 60)[0])
		if fact != "" && !strings.Contains(row, fact) {
			t.Errorf("%s: the row misses its fact %q: %q", it.ref, fact, row)
		}
		if age := ago(lastActivity(it), galleryNow); !strings.Contains(row, age) {
			t.Errorf("%s: the row misses the age %q: %q", it.ref, age, row)
		}
	}
	var rows []string
	for _, l := range strings.Split(v, "\n") {
		left, _, _ := strings.Cut(l, "│")
		rows = append(rows, left)
	}
	for _, r := range rows {
		if strings.Contains(r, "Spike: cart cache") && (strings.Contains(r, "idle") || !strings.Contains(r, "2d")) {
			t.Errorf("a quiet row says its age alone: %q", r)
		}
		if strings.Contains(r, "Tax on gift cards") && strings.Contains(r, "idle") {
			t.Errorf("a row still reads idle: %q", r)
		}
	}
	for _, it := range m.items {
		if it.ref != "shop/stale" && it.ref != "shop/quiet" {
			continue
		}
		row := m.boardRows(it, 60)[0]
		dim := strings.Contains(row, sDim.Render(cell(wsTitle(it.ws), 23)))
		if dim != (it.ref == "shop/stale") {
			t.Errorf("%s: dim title %v in %q", it.ref, dim, row)
		}
	}
}

// w on your folder asks to clear the folder conversation, and what it
// answers says so.
func TestClearFolderConversation(t *testing.T) {
	m, r := archiveModel(t, folderDay(), 140, 40)
	pick(m, "board", "shop/main")
	key(t, m, "w")
	foot := ansi.Strip(m.footer())
	for _, want := range []string{"clear the folder conversation in shop?", "clear?", "y/enter clear   esc cancel"} {
		if !strings.Contains(foot, want) {
			t.Fatalf("confirm misses %q:\n%s", want, foot)
		}
	}
	key(t, m, "y")
	if p := r.find(api.MWorkspaceArchive); len(p) != 1 {
		t.Fatalf("archive calls %v", p)
	}
	msg := m.archive(item{ws: store.Workspace{Kind: store.KindMain}, projectID: "shop", ref: "shop/main"}, false, false)()
	f, ok := msg.(flashMsg)
	if !ok || !strings.HasPrefix(f.text, "cleared the folder conversation in shop") {
		t.Fatalf("flash %#v", msg)
	}
}

// An archived workspace the daemon archived says so in its row and head.
func TestArchivedAutomatically(t *testing.T) {
	w := store.Workspace{Title: "Coupon endpoint", ArchivedAt: before(time.Hour), ArchivedBy: store.ArchivedByAuto}
	m, _ := conceptModel(t, nil)
	row := ansi.Strip(strings.Join(m.archivedRows(item{archived: true, ws: w}, 80), ""))
	if !strings.Contains(row, "archived automatically") {
		t.Errorf("row: %q", row)
	}
	w.ArchivedBy = ""
	if row := ansi.Strip(strings.Join(m.archivedRows(item{archived: true, ws: w}, 80), "")); strings.Contains(row, "automatically") {
		t.Errorf("a person's archive reads automatic: %q", row)
	}
	if archivedWord(store.Workspace{ArchivedBy: store.ArchivedByAuto}) != "archived automatically" || archivedWord(w) != "archived" {
		t.Error("archivedWord")
	}
}

// The project's options show archive_landed once it is set.
func TestProjectOptionsShowArchiveLanded(t *testing.T) {
	m, _ := conceptModel(t, nil)
	m.width = 100
	m.picker = newProjectPicker(api.ProjectConfig{ID: "shop", Name: "shop", ArchiveLanded: "7d"})
	if v := ansi.Strip(m.projectFormView()); !strings.Contains(v, `archive_landed = "7d"`) {
		t.Errorf("options:\n%s", v)
	}
	m.picker = newProjectPicker(api.ProjectConfig{ID: "shop", Name: "shop", ArchiveLanded: "never"})
	if v := ansi.Strip(m.projectFormView()); strings.Contains(v, "archive_landed") {
		t.Errorf("never is the default and stays out:\n%s", v)
	}
}

// A direct workspace that shares the folder with main names main's agent,
// not "your folder", which would say the folder shares itself; a titled
// main keeps its title.
func TestSharerNames(t *testing.T) {
	row := func(name, kind, title string) api.BoardRow {
		return api.BoardRow{BoardRow: store.BoardRow{Workspace: store.Workspace{ProjectID: "shop", Name: name, Kind: kind, Title: title}}}
	}
	m := &Model{status: api.StatusResult{Rows: []api.BoardRow{
		row("main", store.KindMain, ""),
		row("fix", store.KindDirect, "Fix the cart"),
	}}}
	got := strings.Join(m.sharerNames([]string{"shop/main", "shop/fix", "shop/gone"}), ", ")
	if want := "your folder's agent, Fix the cart, shop/gone"; got != want {
		t.Errorf("names %q, want %q", got, want)
	}
	m.status.Rows[0].Workspace.Title = "Ops"
	if got := m.sharerNames([]string{"shop/main"}); got[0] != "Ops" {
		t.Errorf("titled main %q", got[0])
	}
}
