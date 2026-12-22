package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
)

// Fetch and "origin moved" (boards 922 and 923 of the fetch round): the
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

// counted tells how many commits the forge reported behind the hints
// moved staged: originNew on every repo whose base moved, branchNew on
// every repo whose branch did. 0 is "not read yet".
func (g *galleryConn) counted(project string, originNew, branchNew int) {
	for _, r := range g.status.Rows {
		if r.Project.ID != project {
			continue
		}
		repos := r.Workspace.Repos
		for j := range repos {
			if repos[j].OriginMoved {
				repos[j].OriginNew = originNew
			}
			if repos[j].BranchMoved {
				repos[j].BranchNew = branchNew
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
	return hintedCounts(origin, 3, 2, branches...)
}

// hintedCounts is hinted with the counts the forge gave (0: not read).
func hintedCounts(origin bool, originNew, branchNew int, branches ...string) func(t *testing.T, m *Model) {
	return func(t *testing.T, m *Model) {
		c := m.conn.(*galleryConn)
		c.moved("shop", origin, branches...)
		c.counted("shop", originNew, branchNew)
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
	narrowedWith := func(hint func(t *testing.T, m *Model), then func(t *testing.T, m *Model), keys ...string) func(t *testing.T, m *Model) {
		return func(t *testing.T, m *Model) {
			hint(t, m)
			pick(m, "inbox", "shop/round-tax")
			key(t, m, "enter", "3")
			if then != nil {
				then(t, m)
			}
			key(t, m, keys...)
		}
	}
	narrowed := func(then func(t *testing.T, m *Model), keys ...string) func(t *testing.T, m *Model) {
		return narrowedWith(hinted(true, "shop/round-tax"), then, keys...)
	}
	// moreBases stages a second base on one workspace: shop's cart-tax
	// targets release, which the forge reports one commit ahead on.
	moreBases := func(t *testing.T, m *Model) {
		hintedCounts(true, 100, 2, "shop/round-tax")(t, m)
		c := m.conn.(*galleryConn)
		for _, r := range c.status.Rows {
			if r.Workspace.Ref() == "shop/cart-tax" {
				for j := range r.Workspace.Repos {
					r.Workspace.Repos[j].Base, r.Workspace.Repos[j].OriginNew = "release", 1
				}
			}
		}
		drive(t, m, m.fetchSnapshot(), 0)
	}
	scenes = append(scenes,
		scene{id: "git-shop-moved-nocount", group: "Git", title: "The forge has not said how many: origin/main moved and branch moved stand without a count (board 922)", cols: 160, rows: 34,
			data: conceptDay, concept: true, setup: narrowedWith(hintedCounts(true, 0, 0, "shop/round-tax"), nil)},
		scene{id: "git-shop-moved-bases", group: "Git", title: "Several bases, each with its own count, joined with \"; \"; 100 or more read 99+ (board 922)", cols: 160, rows: 34,
			data: conceptDay, concept: true, setup: narrowedWith(moreBases, nil)},
		scene{id: "git-all-moved-bases", group: "Git", title: "Across every project the bases stand in the project's head line (board 922)", cols: 160, rows: 40,
			data: conceptDay, concept: true, setup: func(t *testing.T, m *Model) {
				moreBases(t, m)
				key(t, m, "3")
			}},
		scene{id: "git-shop-moved", group: "Git", title: "3 on shop with the forge's hints: origin/main moved first in the foot, a branch moved in the State column (board 922)", cols: 160, rows: 34,
			data: conceptDay, concept: true, setup: narrowed(nil)},
		scene{id: "git-all-moved", group: "Git", title: "3 across every project: origin/main moved once in the project's head line, rows keep their counts (board 922)", cols: 160, rows: 40,
			data: conceptDay, concept: true, setup: func(t *testing.T, m *Model) {
				hinted(true, "shop/round-tax")(t, m)
				key(t, m, "3")
			}},
		scene{id: "git-fetching", group: "Git", title: "f: the status line says what is under way until the answer comes (board 922)", cols: 160, rows: 34,
			data: conceptDay, concept: true, setup: narrowed(func(t *testing.T, m *Model) {
				// The key only: the answer has not come yet.
				m.Update(kp("f"))
			})},
		scene{id: "git-fetched", group: "Git", title: "f, answered: fetched repos named, the hints gone, the counts exact (board 922)", cols: 160, rows: 34,
			data: conceptDay, concept: true, setup: narrowed(func(t *testing.T, m *Model) {
				key(t, m, "f")
				fetchEvent(t, m)
			})},
		scene{id: "git-fetch-failed", group: "Git", title: "f when git fails: the error stays until the next key, the hint stays too (board 922)", cols: 160, rows: 34,
			data: conceptDay, concept: true, setup: narrowed(func(t *testing.T, m *Model) {
				m.conn.(*galleryConn).fetchErr = &api.Error{Code: api.CodeApp,
					Message: "shop/site: git fetch: exit status 128: fatal: unable to access 'https://github.com/acme/shop/': Could not resolve host: github.com"}
				key(t, m, "f")
			})},
		scene{id: "diff-history-moved", group: "History", title: "origin/main moved: a dim line after the head's facts, f fetch in the footer while it is up (board 923)", cols: 120, rows: 34,
			data: rewindDay, concept: true, setup: func(t *testing.T, m *Model) {
				hintedCounts(true, 3, 0)(t, m)
				histScene("")(t, m)
			}},
		scene{id: "diff-history-moved-nocount", group: "History", title: "Without a count: origin/main moved, origin/<branch> has new commits (board 923)", cols: 120, rows: 34,
			data: rewindDay, concept: true, setup: func(t *testing.T, m *Model) {
				hintedCounts(true, 0, 0, "shop/round-tax")(t, m)
				histScene("")(t, m)
			}},
		scene{id: "diff-history-branch-moved", group: "History", title: "An open pull request's branch has commits the local one lacks: origin/<branch> has 2 new commits, the ref giving way with … in the 40-cell column (board 923)", cols: 120, rows: 34,
			data: rewindDay, concept: true, setup: func(t *testing.T, m *Model) {
				hintedCounts(false, 0, 2, "shop/round-tax")(t, m)
				histScene("")(t, m)
			}},
	)
}

// The hints say once per project, in the narrowed view first in the foot
// and across every project in the project's head line; the row says
// "branch moved", the counts stay plain. Without the forge's count the
// words stay as they were; several bases each name their own count,
// joined with "; ".
func TestGitMovedHints(t *testing.T) {
	for _, c := range []struct {
		name   string
		scene  string // the narrowed view
		foot   string // the foot's start
		state  string // the moved row's State column
		plain  bool   // the row carries no count
		plus   string // the moved row's other fact
		bad    string // a row without the hint must not say "moved"
		order  bool   // the moved row ranks above the one only ahead
		across string // the across-every-project scene
		head   string // that head line's end
	}{
		{name: "counted", scene: "git-shop-moved", foot: "origin/main moved · 3 new commits · forge github.com as you, checked 40s ago", state: "branch moved · 2 new", plus: "+36 −7", bad: "New facet panel", order: true, across: "git-all-moved", head: "origin/main moved · 3 new commits"},
		{name: "without a count", scene: "git-shop-moved-nocount", foot: "origin/main moved · forge github.com", state: "branch moved", plain: true},
		{name: "several bases", scene: "git-shop-moved-bases", foot: "origin/main moved · 99+ new commits; origin/release moved · 1 new commit · forge", across: "git-all-moved-bases", head: "origin/main moved · 99+ new commits; origin/release moved · 1 new commit"},
	} {
		t.Run(c.name, func(t *testing.T) {
			narrow := histScreen(sceneView(t, c.scene))
			lines := strings.Split(narrow, "\n")
			if foot := lineWith(lines, "forge github.com"); !strings.HasPrefix(foot, c.foot) {
				t.Errorf("foot %q", foot)
			}
			if n := strings.Count(narrow, "origin/main moved"); n != 1 {
				t.Errorf("origin/main moved stands %d times in the narrowed view:\n%s", n, narrow)
			}
			if c.state != "" {
				row := lineWith(lines, "Round tax per order")
				if !strings.Contains(row, c.state) {
					t.Errorf("row %q", row)
				}
				if c.plain && strings.Contains(row, "new") {
					t.Errorf("a row without a count says one: %q", row)
				}
				if c.plus != "" && !strings.Contains(row, c.plus) {
					t.Errorf("row %q", row)
				}
			}
			if c.bad != "" {
				if row := lineWith(lines, c.bad); strings.Contains(row, "moved") {
					t.Errorf("a row without the hint says moved: %q", row)
				}
			}
			// The branch that moved ranks with behind, above what is only
			// ahead.
			if c.order && strings.Index(narrow, "Round tax per order") > strings.Index(narrow, "New facet panel") {
				t.Errorf("rows:\n%s", narrow)
			}
			if c.across != "" {
				across := histScreen(sceneView(t, c.across))
				if head := lineWith(strings.Split(across, "\n"), "shop · "); !strings.Contains(head, "shop · 4 workspaces") || !strings.HasSuffix(strings.TrimSpace(head), c.head) {
					t.Errorf("head %q", head)
				}
				if n := strings.Count(across, "origin/main moved"); n != 1 {
					t.Errorf("origin/main moved stands %d times across every project:\n%s", n, across)
				}
			}
		})
	}
}

// histScreen is a scene as plain text.
func histScreen(v string) string { return strings.Join(histLines(v), "\n") }

// The counts' words, the State column and the foot's time per account.
func TestNewCommitsWords(t *testing.T) {
	for n, want := range map[int]string{0: "", -1: "", 1: "1 new commit", 2: "2 new commits", 99: "99 new commits", 100: "99+ new commits", 4000: "99+ new commits"} {
		if got := newCommits(n); got != want {
			t.Errorf("newCommits(%d) = %q, want %q", n, got, want)
		}
	}
	state := func(n int) string {
		rp := store.WorkspaceRepo{BranchMoved: true, BranchNew: n}
		w, _ := gitStateWords(gitRow{repo: rp})
		return w
	}
	for n, want := range map[int]string{0: "branch moved", 1: "branch moved · 1 new", 12: "branch moved · 12 new", 100: "branch moved · 99+ new"} {
		if got := state(n); got != want {
			t.Errorf("state at %d = %q, want %q", n, got, want)
		}
	}

	// An account that never answered has no time; neither has a note
	// about a missing token or an error.
	now := galleryNow
	answered := api.ForgeAccount{Forge: "github", Host: "github.com", TokenSource: "keychain", User: "octo-dev", CheckedAt: now.Add(-40 * time.Second).UnixMilli()}
	if got := gitForgeNote(answered, "github", true) + forgeChecked(answered, answered.CheckedAt, now); got != "forge github.com as octo-dev, checked 40s ago" {
		t.Errorf("answered: %q", got)
	}
	silent := answered
	silent.CheckedAt = 0
	if got := forgeChecked(silent, silent.CheckedAt, now); got != "" {
		t.Errorf("never answered: %q", got)
	}
	for _, a := range []api.ForgeAccount{
		{Forge: "github", Host: "github.com", CheckedAt: answered.CheckedAt},
		{Forge: "github", Host: "github.com", TokenSource: "keychain", User: "octo-dev", Error: "rate limited", CheckedAt: answered.CheckedAt},
	} {
		if got := forgeChecked(a, a.CheckedAt, now); got != "" {
			t.Errorf("%+v: %q", a, got)
		}
	}
}

// Several bases are named, each once.
func TestGitMovedSeveralBases(t *testing.T) {
	r := func(base string) gitRow {
		row := gitRow{ref: "shop/" + base, repo: gitRepo("shop", "web", "sulky/"+base, 1, 0, 1, 0)}
		row.repo.Base, row.repo.OriginMoved = base, true
		return row
	}
	s := gitSection{rows: []gitRow{r("main"), r("release"), r("main")}}
	if got, want := s.moved(), "origin/main moved; origin/release moved"; got != want {
		t.Fatalf("moved %q, want %q", got, want)
	}
	// Each base names its own count; two workspaces of one repo share its
	// origin/main, so it counts once.
	s.rows[0].repo.OriginNew, s.rows[1].repo.OriginNew, s.rows[2].repo.OriginNew = 2, 1, 2
	if got, want := s.moved(), "origin/main moved · 2 new commits; origin/release moved · 1 new commit"; got != want {
		t.Fatalf("moved %q, want %q", got, want)
	}
	// Repos of one base add up; one not read yet leaves the count out.
	api := r("main")
	api.repo.RepoID, api.repo.OriginNew = "shop/api", 3
	s.rows = append(s.rows, api)
	if got, want := s.moved(), "origin/main moved · 5 new commits; origin/release moved · 1 new commit"; got != want {
		t.Fatalf("moved %q, want %q", got, want)
	}
	s.rows[3].repo.OriginNew = 0
	if got, want := s.moved(), "origin/main moved; origin/release moved · 1 new commit"; got != want {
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
		// The structured message wins over the text: its repo and detail
		// need no splitting, even when the text says something else.
		{"structured", api.ProjectFetchResult{}, &api.Error{Code: api.CodeApp, Message: "shop/web: oops",
			Msg: msg.New(msg.FetchFailed, "repo", "shop/web", "detail", "git fetch: exit status 128: could not resolve host: github.com")},
			"fetch failed in web: could not resolve host: github.com", true},
		{"structured, partly", api.ProjectFetchResult{Fetched: []string{"shop/web"}}, fmt.Errorf("fetch: %w", &api.Error{Code: api.CodeApp, Message: "x",
			Msg: msg.New(msg.FetchFailed, "repo", "shop/api", "detail", "boom")}), "fetched web; api failed: boom", true},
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
	if !strings.Contains(moved, "landed on main by Coupon endpoint\norigin/main moved · 3 new commits\n Branch   base   All") {
		t.Errorf("history with origin moved:\n%s", moved)
	}
	// The 40-cell column: the ref gives way, the count never.
	branch := side("diff-history-branch-moved")
	if !strings.Contains(branch, "origin/sulky/checkout… has 2 new commits\n Branch") || strings.Contains(branch, "main moved") {
		t.Errorf("history with branch moved:\n%s", branch)
	}
	bare := side("diff-history-moved-nocount")
	if !strings.Contains(bare, "origin/main moved\norigin/sulky/checkout-v2 has new commits\n Branch") {
		t.Errorf("history without a count:\n%s", bare)
	}
	if plain := side("diff-history"); strings.Contains(plain, "moved") || strings.Contains(plain, "new commits") {
		t.Errorf("a hint without the forge's word:\n%s", plain)
	}
	for id, want := range map[string]bool{"diff-history": false, "diff-history-moved": true, "diff-history-branch-moved": true, "diff-history-moved-nocount": true} {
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
	if len(m.histHints(m.hist, 40)) != 1 {
		t.Fatalf("hints %v", m.histHints(m.hist, 40))
	}
	key(t, m, "f")
	var q api.ProjectFetchParams
	if !c.last(api.MProjectFetch, &q) || q.Project != "shop" {
		t.Fatalf("f: %+v", q)
	}
	drive(t, m, m.fetchSnapshot(), 0)
	if !strings.Contains(m.flash, "fetched") || len(m.histHints(m.hist, 40)) != 0 {
		t.Fatalf("after the fetch: %q, hints %v", m.flash, m.histHints(m.hist, 40))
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
