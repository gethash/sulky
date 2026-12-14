package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/bus"
)

// Fetch and "origin moved" (boards 103 and 109 of the fetch round): the
// forge's word that origin/main or a pull request's branch moved, the
// Git view's f and the status line that says what it did.

// moved stages the forge's hints on a project's workspaces: the base of
// every repo moved, and the branch of the workspaces named in branches.
func (g *galleryConn) moved(project string, origin bool, branches ...string) {
	for i, r := range g.status.Rows {
		if r.Project.ID != project {
			continue
		}
		repos := g.status.Rows[i].Workspace.Repos
		for j := range repos {
			repos[j].OriginMoved = origin
			repos[j].BranchMoved = false
			for _, ref := range branches {
				repos[j].BranchMoved = repos[j].BranchMoved || r.Workspace.Ref() == ref
			}
		}
	}
}

// fetch is project.fetch in the staged daemon: the hints are gone and the
// counts exact (round-tax is behind origin by two commits now).
func (g *galleryConn) fetch(project string) api.ProjectFetchResult {
	g.fetches = append(g.fetches, project)
	g.moved(project, false)
	for _, r := range g.status.Rows {
		if r.Workspace.Ref() == "shop/round-tax" {
			for j := range r.Workspace.Repos {
				r.Workspace.Repos[j].BehindOrigin = 2
			}
		}
	}
	return api.ProjectFetchResult{Fetched: []string{project + "/site", project + "/api"}}
}

// hinted opens the Git view with the forge's hints staged: a refresh of
// the status first, so both the overview and the view know them.
func hinted(origin bool, branches ...string) func(t *testing.T, m *Model) {
	return func(t *testing.T, m *Model) {
		m.conn.(*galleryConn).moved("shop", origin, branches...)
		drive(t, m, m.fetchSnapshot(), 0)
	}
}

// fetchEvent is what the daemon publishes after a fetch: the view reads
// the facts again.
func fetchEvent(t *testing.T, m *Model) {
	t.Helper()
	_, cmd := m.Update(eventMsg{api.Event{Type: bus.ProjectChanged, ProjectID: "shop"}})
	drive(t, m, cmd, 0)
}

func init() {
	narrowed := func(then func(t *testing.T, m *Model), keys ...string) func(t *testing.T, m *Model) {
		return func(t *testing.T, m *Model) {
			hinted(true, "shop/round-tax")(t, m)
			pick(m, "inbox", "shop/round-tax")
			key(t, m, "enter", "3")
			if then != nil {
				then(t, m)
			}
			key(t, m, keys...)
		}
	}
	scenes = append(scenes,
		scene{id: "git-shop-moved", group: "Git", title: "3 on shop with the forge's hints: origin/main moved first in the foot, a branch moved in the State column (board 103)", cols: 160, rows: 34,
			data: conceptDay, concept: true, setup: narrowed(nil)},
		scene{id: "git-all-moved", group: "Git", title: "3 across every project: origin/main moved once in the project's head line, rows keep their counts (board 103)", cols: 160, rows: 40,
			data: conceptDay, concept: true, setup: func(t *testing.T, m *Model) {
				hinted(true, "shop/round-tax")(t, m)
				key(t, m, "3")
			}},
		scene{id: "git-fetching", group: "Git", title: "f: the status line says what is under way until the answer comes (board 103)", cols: 160, rows: 34,
			data: conceptDay, concept: true, setup: narrowed(func(t *testing.T, m *Model) {
				// The key only: the answer has not come yet.
				m.Update(kp("f"))
			})},
		scene{id: "git-fetched", group: "Git", title: "f, answered: fetched repos named, the hints gone, the counts exact (board 103)", cols: 160, rows: 34,
			data: conceptDay, concept: true, setup: narrowed(func(t *testing.T, m *Model) {
				key(t, m, "f")
				fetchEvent(t, m)
			})},
		scene{id: "git-fetch-failed", group: "Git", title: "f when git fails: the error stays until the next key, the hint stays too (board 103)", cols: 160, rows: 34,
			data: conceptDay, concept: true, setup: narrowed(func(t *testing.T, m *Model) {
				m.conn.(*galleryConn).fetchErr = &api.Error{Code: api.CodeApp,
					Message: "shop/site: git fetch: exit status 128: fatal: unable to access 'https://github.com/acme/shop/': Could not resolve host: github.com"}
				key(t, m, "f")
			})},
		scene{id: "diff-history-moved", group: "History", title: "origin/main moved: a dim line after the head's facts, f fetch in the footer while it is up (board 109)", cols: 120, rows: 34,
			data: rewindDay, concept: true, setup: func(t *testing.T, m *Model) {
				m.conn.(*galleryConn).moved("shop", true)
				drive(t, m, m.fetchSnapshot(), 0)
				histScene("")(t, m)
			}},
		scene{id: "diff-history-branch-moved", group: "History", title: "An open pull request's branch has commits the local one lacks: origin/<branch> has new commits (board 109)", cols: 120, rows: 34,
			data: rewindDay, concept: true, setup: func(t *testing.T, m *Model) {
				m.conn.(*galleryConn).moved("shop", false, "shop/round-tax")
				drive(t, m, m.fetchSnapshot(), 0)
				histScene("")(t, m)
			}},
	)
}

// The hints say once per project, in the narrowed view first in the foot
// and across every project in the project's head line; the row says
// "branch moved", the counts stay plain.
func TestGitMovedHints(t *testing.T) {
	narrow := histScreen(sceneView(t, "git-shop-moved"))
	lines := strings.Split(narrow, "\n")
	if foot := lineWith(lines, "forge github.com"); !strings.HasPrefix(foot, "origin/main moved · forge github.com") {
		t.Errorf("foot %q", foot)
	}
	if n := strings.Count(narrow, "origin/main moved"); n != 1 {
		t.Errorf("origin/main moved stands %d times in the narrowed view:\n%s", n, narrow)
	}
	if row := lineWith(lines, "Round tax per order"); !strings.Contains(row, "branch moved") || !strings.Contains(row, "+36 −7") {
		t.Errorf("row %q", row)
	}
	if row := lineWith(lines, "New facet panel"); strings.Contains(row, "moved") {
		t.Errorf("a row without the hint says moved: %q", row)
	}
	// The branch that moved ranks with behind, above what is only ahead.
	if strings.Index(narrow, "Round tax per order") > strings.Index(narrow, "New facet panel") {
		t.Errorf("rows:\n%s", narrow)
	}
	across := histScreen(sceneView(t, "git-all-moved"))
	if head := lineWith(strings.Split(across, "\n"), "shop · "); !strings.Contains(head, "shop · 4 workspaces") || !strings.HasSuffix(strings.TrimSpace(head), "origin/main moved") {
		t.Errorf("head %q", head)
	}
	if n := strings.Count(across, "origin/main moved"); n != 1 {
		t.Errorf("origin/main moved stands %d times across every project:\n%s", n, across)
	}
}

// histScreen is a scene as plain text.
func histScreen(v string) string { return strings.Join(histLines(v), "\n") }

// Several bases are named, each once.
func TestGitMovedSeveralBases(t *testing.T) {
	r := func(base string) gitRow {
		row := gitRow{ref: "shop/" + base, repo: gitRepo("shop", "web", "sulky/"+base, 1, 0, 1, 0)}
		row.repo.Base, row.repo.OriginMoved = base, true
		return row
	}
	s := gitSection{rows: []gitRow{r("main"), r("release"), r("main")}}
	if got, want := s.moved(), "origin/main moved · origin/release moved"; got != want {
		t.Fatalf("moved %q, want %q", got, want)
	}
	if got := (gitSection{rows: []gitRow{{repo: gitRepo("shop", "web", "x", 0, 0, 0, 0)}}}).moved(); got != "" {
		t.Fatalf("no hint, got %q", got)
	}
}

// f fetches the selected row's project: the status line says it is under
// way, then what was fetched; nothing asks first.
func TestGitFetchKey(t *testing.T) {
	m, r, g := gitOn(t, "shop/cart-tax")
	if keys, _ := gitFoot(g); !strings.Contains(keys, "f fetch") {
		t.Fatalf("foot %q", keys)
	}
	cmd, ok := m.gitKey(g, "f")
	if !ok || m.mode == inputConfirm {
		t.Fatalf("f: taken %v, mode %v", ok, m.mode)
	}
	if m.flash != "fetching shop…" || !m.flashBusy || !strings.Contains(m.footer(), "fetching shop…") {
		t.Fatalf("while it runs: flash %q busy %v", m.flash, m.flashBusy)
	}
	// A second f meanwhile asks for nothing more.
	if _, ok := m.gitKey(g, "f"); !ok || len(r.find(api.MProjectFetch)) != 0 {
		t.Fatalf("second f: %v calls", r.find(api.MProjectFetch))
	}
	drive(t, m, cmd, 0)
	if p := r.find(api.MProjectFetch); len(p) != 1 || p[0] != `{"project":"shop"}` {
		t.Fatalf("calls %v", p)
	}
	if m.flash != "fetched site, api" || m.flashErr || m.flashBusy || m.fetching["shop"] {
		t.Fatalf("flash %q err %v busy %v fetching %v", m.flash, m.flashErr, m.flashBusy, m.fetching)
	}

	// An error stays, and the next f may try again.
	r.failWith(func(method, _ string) error {
		if method == api.MProjectFetch {
			return errors.New("shop/api: git fetch: exit status 128: fatal: no route\nto host")
		}
		return nil
	})
	gitPress(t, m, g, "f")
	if m.flash != "fetch failed in api: fatal: no route to host" || !m.flashErr || m.fetching["shop"] {
		t.Fatalf("flash %q err %v", m.flash, m.flashErr)
	}

	// Narrowed without a row, f fetches the project shown; across every
	// project without one there is nothing to name.
	empty := newGitState("blog")
	empty.apply(gitMsg{project: "blog"})
	if keys, _ := gitFoot(empty); keys != "f fetch" {
		t.Fatalf("foot without rows %q", keys)
	}
	r.failWith(nil)
	gitPress(t, m, empty, "f")
	if p := r.find(api.MProjectFetch); len(p) != 3 || p[2] != `{"project":"blog"}` {
		t.Fatalf("calls %v", p)
	}
	all := newGitState("")
	all.apply(gitMsg{})
	gitPress(t, m, all, "f")
	if !m.flashErr || !strings.Contains(m.flash, "no project") {
		t.Fatalf("flash %q", m.flash)
	}
}

// The words of the status line, for the daemon's answers.
func TestFetchSummary(t *testing.T) {
	ok := api.ProjectFetchResult{Fetched: []string{"shop/web", "shop/api"}}
	skip := api.ProjectFetchResult{Fetched: []string{"shop/web"}, Skipped: []string{`shop/api: no remote "origin"`}}
	none := api.ProjectFetchResult{Skipped: []string{`shop/api: no remote "origin"`}}
	for _, c := range []struct {
		name string
		res  api.ProjectFetchResult
		err  error
		want string
		bad  bool
	}{
		{"fetched", ok, nil, "fetched web, api", false},
		{"no origin on one", skip, nil, "fetched web; api has no origin", false},
		{"no origin at all", none, nil, "nothing fetched: api has no origin", true},
		{"nothing", api.ProjectFetchResult{}, nil, "nothing to fetch in shop", true},
		{"failed", api.ProjectFetchResult{}, errors.New("shop/web: git fetch: exit status 128: could not resolve host github.com"), "fetch failed in web: could not resolve host github.com", true},
		{"partly", api.ProjectFetchResult{Fetched: []string{"shop/web"}}, errors.New("shop/api: git fetch: exit status 1: boom"), "fetched web; api failed: boom", true},
		{"unknown error", api.ProjectFetchResult{}, errors.New("not connected"), "fetch failed: not connected", true},
	} {
		got, bad := fetchSummary("shop", c.res, c.err)
		if got != c.want || bad != c.bad {
			t.Errorf("%s: %q (error %v), want %q (%v)", c.name, got, bad, c.want, c.bad)
		}
	}
}

// History says the same hints, one dim line each after its facts; f is in
// its footer only while one is up, and fetches the workspace's project.
func TestHistoryFetchHints(t *testing.T) {
	side := func(id string) string {
		var out []string
		for _, l := range histLines(sceneView(t, id)) {
			if r := []rune(l); len(r) > 40 {
				l = string(r[:40])
			}
			out = append(out, strings.TrimRight(l, " "))
		}
		return strings.Join(out, "\n")
	}
	moved := side("diff-history-moved")
	if !strings.Contains(moved, "landed on main by Coupon endpoint\norigin/main moved\n Branch   base   All") {
		t.Errorf("history with origin moved:\n%s", moved)
	}
	branch := side("diff-history-branch-moved")
	if !strings.Contains(branch, "origin/sulky/checkout-v2 has new commits\n Branch") || strings.Contains(branch, "main moved") {
		t.Errorf("history with branch moved:\n%s", branch)
	}
	if plain := side("diff-history"); strings.Contains(plain, "moved") || strings.Contains(plain, "new commits") {
		t.Errorf("a hint without the forge's word:\n%s", plain)
	}
	for id, want := range map[string]bool{"diff-history": false, "diff-history-moved": true, "diff-history-branch-moved": true} {
		foot := lineWith(histLines(sceneView(t, id)), "h/esc close")
		if strings.Contains(foot, "f fetch") != want {
			t.Errorf("%s: footer %q", id, foot)
		}
	}

	// f fetches the workspace's project (the footer offers it while a hint
	// is up); without History it stays the diff's page down.
	m, c := historyModel(t, 120)
	c.galleryConn.moved("shop", true)
	drive(t, m, m.fetchSnapshot(), 0)
	if len(m.histHints(m.hist)) != 1 {
		t.Fatalf("hints %v", m.histHints(m.hist))
	}
	key(t, m, "f")
	var q api.ProjectFetchParams
	if !c.last(api.MProjectFetch, &q) || q.Project != "shop" {
		t.Fatalf("f: %+v", q)
	}
	drive(t, m, m.fetchSnapshot(), 0)
	if !strings.Contains(m.flash, "fetched") || len(m.histHints(m.hist)) != 0 {
		t.Fatalf("after the fetch: %q, hints %v", m.flash, m.histHints(m.hist))
	}
	key(t, m, "h")
	if m.hist != nil {
		t.Fatal("h did not close History")
	}
	before := m.diffScroll
	key(t, m, "f")
	if m.diffScroll <= before && len(m.diffLines) > m.height-4 {
		t.Fatalf("f in the diff did not page down: %d", m.diffScroll)
	}
}
