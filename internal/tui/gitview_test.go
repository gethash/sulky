package tui

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// gitRepo is a worktree repo of project/ws for the Git view's tests.
func gitRepo(project, repo, branch string, ahead, behind, add, del int) store.WorkspaceRepo {
	return store.WorkspaceRepo{RepoID: project + "/" + repo, Path: "/h/worktrees/" + project + "/x/" + repo, Branch: branch, Base: "main",
		IsWorktree: true, IsGit: true, Ahead: ahead, BehindOrigin: behind, Added: add, Deleted: del, ForgeHost: "github.com", Forge: "github", CreatedBranch: true}
}

func gitWS(project, name, title string, repos ...store.WorkspaceRepo) store.Workspace {
	return store.Workspace{ID: project + "-" + name, ProjectID: project, Name: name, Title: title, Kind: store.KindWorktree, State: store.WSReady, Repos: repos}
}

// gitShop includes overlapping workspaces, a landed branch and the main workspace
// that the Git view omits.
func gitShop() []store.Workspace {
	facet := gitRepo("shop", "web", "sulky/search-ui", 5, 1, 41, 17)
	facet.PRNumber, facet.PRState, facet.PRChecks = 58, "draft", "pending"
	coupon := gitRepo("shop", "api", "sulky/coupon-api", 0, 0, 0, 0)
	coupon.PRNumber, coupon.PRState, coupon.Landed, coupon.LandedBy, coupon.OwnCommits = 41, "merged", true, "pr", true
	banner := gitRepo("shop", "web", "sulky/banner-fix", 0, 0, 321, 4)
	banner.Changed = 3
	promo := gitRepo("shop", "web", "sulky/promo", 2, 4, 0, 0)
	promo.PRNumber, promo.PRState = 33, "closed"
	return []store.Workspace{
		{ID: "shop-main", ProjectID: "shop", Name: "main", Kind: store.KindMain, Repos: []store.WorkspaceRepo{{RepoID: "shop/web", IsGit: true, Branch: "main"}}},
		gitWS("shop", "round-tax", "Round tax per order", gitRepo("shop", "web", "sulky/checkout-v2", 3, 1, 36, 7)),
		gitWS("shop", "facet-panel", "New facet panel", facet),
		gitWS("shop", "cart-tax", "Tax on discounted items", gitRepo("shop", "web", "sulky/cart-tax", 1, 0, 8, 2)),
		gitWS("shop", "coupon-api", "Coupon endpoint", coupon),
		gitWS("shop", "banner-fix", "Fix promo banner", banner),
		gitWS("shop", "promo", "Promo codes", promo),
	}
}

func gitConflicts() map[string][]workspace.Conflict {
	c := func(with string) workspace.Conflict {
		return workspace.Conflict{With: with, Repo: "shop/web", Files: []string{"src/cart/tax.ts"}, SameLines: []string{"src/cart/tax.ts"},
			Ranges: map[string][]workspace.LineRange{"src/cart/tax.ts": {{From: 18, To: 24}}}}
	}
	return map[string][]workspace.Conflict{"shop/facet-panel": {c("shop/cart-tax")}, "shop/cart-tax": {c("shop/facet-panel")}}
}

func gitHubForge(user string) *api.ForgeStatusResult {
	return &api.ForgeStatusResult{Name: "github", Forges: []api.ForgeAccount{{Forge: "github", APIURL: "https://api.github.com", Hosts: []string{"github.com"}, TokenSource: "keychain", User: user, CheckedAt: galleryNow.Add(-40 * time.Second).UnixMilli()}}}
}

// gitAcross includes projects on different forges and a project without a
// workspace branch.
func gitAcross() []gitLoad {
	rss := gitRepo("blog", "site", "sulky/rss-fix", 2, 0, 14, 3)
	rss.PRNumber, rss.PRState, rss.PRChecks = 12, "open", "success"
	tf := gitRepo("infra", "infra", "sulky/tf-upgrade", 0, 2, 120, 88)
	dns := gitRepo("infra", "infra", "sulky/dns-cleanup", 1, 0, 6, 2)
	dns.PRNumber, dns.PRState, dns.Forge = 7, "open", "gitlab"
	tf.ForgeHost, dns.ForgeHost = "gitlab.example.com", "gitlab.example.com"
	gitlab := &api.ForgeStatusResult{Forges: []api.ForgeAccount{{Forge: "gitlab", Host: "gitlab.example.com", Hosts: []string{"gitlab.example.com"}, TokenSource: "keychain", User: "octo", CheckedAt: galleryNow.Add(-3 * time.Minute).UnixMilli()}}}
	return []gitLoad{
		{id: "shop", name: "shop", workspaces: gitShop(), forge: gitHubForge("octo-dev")},
		{id: "blog", name: "blog", forge: gitHubForge("octo-dev"), workspaces: []store.Workspace{
			gitWS("blog", "rss-fix", "Fix RSS feed dates", rss),
			gitWS("blog", "redesign", "Blog redesign", gitRepo("blog", "site", "sulky/redesign", 0, 0, 0, 0)),
		}},
		{id: "infra", name: "infra", forge: gitlab, workspaces: []store.Workspace{
			gitWS("infra", "tf-upgrade", "Upgrade Terraform", tf),
			gitWS("infra", "dns-cleanup", "Move DNS to the new zone", dns),
		}},
		{id: "docs", name: "docs", workspaces: []store.Workspace{{ID: "docs-main", ProjectID: "docs", Name: "main", Kind: store.KindMain}}},
	}
}

func gitShopMsg(gen int) gitMsg {
	return gitMsg{project: "shop", gen: gen, loads: []gitLoad{{id: "shop", name: "shop", workspaces: gitShop(), forge: gitHubForge("octo-dev")}},
		conflicts: gitConflicts(), checkedAt: galleryNow.Add(-20 * time.Second).UnixMilli(),
		orphans: []string{"/h/worktrees/shop/tmp-1"}, interval: "30s"}
}

// checkLines fails unless lines are h lines of at most w cells.
func checkLines(t *testing.T, lines []string, w, h int) []string {
	t.Helper()
	if len(lines) != h {
		t.Fatalf("%d lines, want %d", len(lines), h)
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		if lw := lipgloss.Width(l); lw > w {
			t.Errorf("line %d is %d cells wide, more than %d: %q", i, lw, w, ansi.Strip(l))
		}
		out[i] = ansi.Strip(l)
	}
	return out
}

// inOrder fails unless each of want starts a line, in this order.
func inOrder(t *testing.T, lines []string, want ...string) {
	t.Helper()
	at := -1
	for _, w := range want {
		found := -1
		for i := at + 1; i < len(lines); i++ {
			if strings.HasPrefix(strings.TrimLeft(lines[i], "> "), w) {
				found = i
				break
			}
		}
		if found < 0 {
			t.Fatalf("no line starts with %q after line %d:\n%s", w, at, strings.Join(lines, "\n"))
		}
		at = found
	}
}

// rowLine is the line that starts with s (after the selection's gutter).
func rowLine(lines []string, s string) string {
	for _, l := range lines {
		if strings.HasPrefix(strings.TrimLeft(l, "> "), s) {
			return l
		}
	}
	return ""
}

func lineWith(lines []string, s string) string {
	for _, l := range lines {
		if strings.Contains(l, s) {
			return l
		}
	}
	return ""
}

func TestGitNarrowed(t *testing.T) {
	m := newTestModel(nil)
	g := newGitState("shop")
	g.gen = 1
	g.apply(gitShopMsg(1))

	lines := checkLines(t, m.gitLines(g, 160, 32), 160, 32)
	if lines[0] != "" || !strings.HasPrefix(strings.TrimLeft(lines[1], " "), "Workspace") || !strings.Contains(lines[1], "Repo") || !strings.Contains(lines[1], "Behind") || !strings.Contains(lines[1], "Pull request") {
		t.Fatalf("header %q", lines[1])
	}
	// Overlaps and behind first, a workspace's repos together, landed
	// last, then the orphaned folder; the main workspace is not a row.
	inOrder(t, lines, "Workspace", "New facet panel", "Tax on discounted items", "Round tax per order", "Promo codes", "Fix promo banner", "Coupon endpoint", "tmp-1",
		"Overlapping changes", "New facet panel ↔ Tax on discounted items", "git checked")
	for _, want := range []struct{ row, has string }{
		{"New facet panel", "sulky/search-ui → main"},
		{"New facet panel", "#58 draft · checks running"},
		{"New facet panel", "overlaps Tax on discounted items"},
		{"Tax on discounted items", "overlaps New facet panel"},
		{"Coupon endpoint", "#41 merged"},
		{"Coupon endpoint", "landed – w cleans up"},
		{"Fix promo banner", "+321 −4"},
		{"Fix promo banner", "not committed"},
		{"Promo codes", "not merged"},
		{"Round tax per order", "ahead"},
		{"tmp-1", "folder without workspace"},
		{"tmp-1", "orphaned"},
		{"New facet panel ↔", "web · src/cart/tax.ts · same lines 18–24"},
		{"git checked", "git checked 20s ago · next check in 10s or when a turn ends · forge github.com as octo-dev, checked 40s ago"},
	} {
		if !strings.Contains(rowLine(lines, want.row), want.has) {
			t.Errorf("%s: want %q in %q", want.row, want.has, rowLine(lines, want.row))
		}
	}
	if strings.Contains(strings.Join(lines, "\n"), "main → ") {
		t.Error("the main workspace is a row")
	}
	// The board's columns at 160: Repo at 26, Branch at 32, Ahead at 59.
	row := strings.TrimPrefix(rowLine(lines, "Fix promo banner"), "  ")
	if strings.Index(row, "web") != 26 || strings.Index(row, "sulky/banner-fix") != 32 {
		t.Errorf("columns %q", row)
	}
	if strings.Contains(rowLine(lines, "Promo codes"), "checks") {
		t.Error("a closed pull request shows its checks")
	}

	// Under 120 columns Repo and Behind go, Pull request shortens; every
	// line still fits.
	narrow := checkLines(t, m.gitLines(g, 100, 32), 100, 32)
	if strings.Contains(narrow[1], "Repo") || strings.Contains(narrow[1], "Behind") {
		t.Errorf("narrow header %q", narrow[1])
	}
	inOrder(t, narrow, "Workspace", "New facet panel", "Tax on discounted items", "Round tax per order", "Promo codes", "Fix promo banner", "Coupon endpoint", "tmp-1")
	if l := rowLine(narrow, "New facet panel"); !strings.Contains(l, "#58 draft") || strings.Contains(l, "checks running") {
		t.Errorf("narrow pull request %q", l)
	}
	if l := rowLine(narrow, "Coupon endpoint"); !strings.Contains(l, "landed – w cleans up") {
		t.Errorf("narrow state %q", l)
	}

	// A short terminal: the table scrolls to the selection, the foot
	// stays.
	short := checkLines(t, m.gitLines(g, 160, 8), 160, 8)
	if !strings.HasPrefix(short[7], "git checked") || !strings.Contains(strings.Join(short, "\n"), "> New facet panel") {
		t.Fatalf("short:\n%s", strings.Join(short, "\n"))
	}
	for range 5 {
		m.gitKey(g, "j")
	}
	short = checkLines(t, m.gitLines(g, 160, 8), 160, 8)
	if !strings.Contains(strings.Join(short, "\n"), "> Coupon endpoint") {
		t.Fatalf("scrolled:\n%s", strings.Join(short, "\n"))
	}
}

// The selected row is in reverse video, as the overview draws it.
func TestGitSelectedReverse(t *testing.T) {
	setLook(true, colorprofile.TrueColor)
	defer setLook(true, colorprofile.ASCII)
	m := newTestModel(nil)
	g := newGitState("shop")
	g.apply(gitShopMsg(0))
	lines := m.gitLines(g, 160, 32)
	checkLines(t, lines, 160, 32)
	reverse, _, _ := strings.Cut(sSel.Render("x"), "x")
	if sel := lines[2]; !strings.HasPrefix(sel, reverse) || !strings.HasPrefix(ansi.Strip(sel), "New facet panel") || lipgloss.Width(sel) != 160 {
		t.Fatalf("selected row %q", sel)
	}
	if strings.Contains(lines[3], reverse) {
		t.Fatalf("an unselected row is reversed: %q", lines[3])
	}
}

func TestGitAcross(t *testing.T) {
	m := newTestModel(nil)
	g := newGitState("")
	g.apply(gitMsg{gen: 0, loads: gitAcross(), conflicts: gitConflicts(), checkedAt: galleryNow.Add(-20 * time.Second).UnixMilli(),
		orphans: []string{"/h/worktrees/shop/tmp-1"}})
	for _, w := range []int{160, 100} {
		lines := checkLines(t, m.gitLines(g, w, 34), w, 34)
		inOrder(t, lines, "Workspace", "shop · 6 workspaces · 2 overlap · 1 landed", "New facet panel", "Coupon endpoint",
			"blog · 2 workspaces", "Fix RSS feed dates", "Blog redesign",
			"infra · 2 workspaces · 1 behind", "Upgrade Terraform", "Move DNS to the new zone",
			"Overlapping changes · shop", "New facet panel ↔ Tax on discounted items", "git checked")
		if lineWith(lines, "tmp-1") != "" {
			t.Errorf("%d: orphaned folders across every project", w)
		}
		if l := rowLine(lines, "Blog redesign"); !strings.HasSuffix(strings.TrimRight(l, " "), "no changes") {
			t.Errorf("%d: %q", w, l)
		}
		if l := rowLine(lines, "Upgrade Terraform"); !strings.HasSuffix(strings.TrimRight(l, " "), "behind") {
			t.Errorf("%d: %q", w, l)
		}
		if l := rowLine(lines, "Move DNS"); !strings.Contains(l, "!7 open") {
			t.Errorf("%d: a GitLab merge request %q", w, l)
		}
		if l := lineWith(lines, "docs"); l != "docs: no workspaces with a branch" {
			t.Errorf("%d: the projects left out %q", w, l)
		}
	}
	lines := checkLines(t, m.gitLines(g, 160, 34), 160, 34)
	if l := rowLine(lines, "Fix RSS"); !strings.Contains(l, "#12 open · checks passing") {
		t.Errorf("pull request %q", l)
	}
	if l, want := lineWith(lines, "git checked"), "git checked 20s ago · forge github.com as octo-dev (shop, blog), checked 40s ago · gitlab.example.com as octo (infra), checked 3m ago"; l != want {
		t.Errorf("foot %q, want %q", l, want)
	}
	// ↓ moves over the rows of every section.
	for range 6 {
		m.gitKey(g, "down")
	}
	if r, _ := g.selected(); r.ref != "blog/rss-fix" {
		t.Fatalf("selected %q", r.ref)
	}
	if keys, nav := gitFoot(g); keys != "enter open · d diff · P push · f fetch" || nav != "↑/↓ row" {
		t.Fatalf("foot %q %q", keys, nav)
	}
}

func TestGitApplyIgnoresStale(t *testing.T) {
	g := newGitState("shop")
	g.gen = 2
	other := gitShopMsg(2)
	other.project = "blog"
	g.apply(other)
	if g.loaded {
		t.Fatal("applied another project's load")
	}
	g.apply(gitShopMsg(2))
	if !g.loaded || len(g.selectable()) != 6 {
		t.Fatalf("rows %d", len(g.selectable()))
	}
	// A load asked for before the one shown comes late: dropped.
	old := gitShopMsg(1)
	old.loads[0].workspaces = old.loads[0].workspaces[:2]
	g.apply(old)
	if len(g.selectable()) != 6 {
		t.Fatalf("an older load replaced the rows: %d", len(g.selectable()))
	}
	// A failed reload keeps the rows and says why.
	g.gen = 3
	g.apply(gitMsg{project: "shop", gen: 3, err: "not connected"})
	if len(g.selectable()) != 6 || g.err != "not connected" {
		t.Fatalf("failed reload: %d rows, err %q", len(g.selectable()), g.err)
	}
	// The selection stays on its row when the order changes.
	g.sel, g.selKey = 2, g.selectable()[2].key()
	ref := g.selectable()[2].ref
	g.gen = 4
	msg := gitShopMsg(4)
	msg.conflicts = nil
	g.apply(msg)
	if r, _ := g.selected(); r.ref != ref {
		t.Fatalf("selection moved to %q, want %q", r.ref, ref)
	}
}

// gitConn answers the Git view's calls per project.
type gitConn struct {
	mu    sync.Mutex
	calls []call
	loads map[string]gitLoad
}

func (c *gitConn) Call(_ context.Context, method string, params, result any) error {
	p, _ := json.Marshal(params)
	c.mu.Lock()
	c.calls = append(c.calls, call{method, string(p)})
	c.mu.Unlock()
	var q struct {
		Project string `json:"project"`
	}
	_ = json.Unmarshal(p, &q)
	var res any
	switch method {
	case api.MWorkspaceList:
		res = c.loads[q.Project].workspaces
	case api.MForgeStatus:
		res = c.loads[q.Project].forge
	case api.MWorkspaceConflicts:
		res = api.ConflictsResult{CheckedAt: galleryNow.Add(-20 * time.Second).UnixMilli(), Conflicts: gitConflicts()}
	case api.MWorkspacePrune:
		res = api.WorkspacePruneResult{Orphans: []string{"/h/worktrees/shop/tmp-1", "/h/worktrees/blog/old"}}
	case api.MConfigDaemon:
		res = api.DaemonConfig{ConflictCheck: "30s"}
	}
	b, _ := json.Marshal(res)
	return json.Unmarshal(b, result)
}
func (c *gitConn) Events() <-chan api.Event { return nil }
func (c *gitConn) Close() error             { return nil }

func (c *gitConn) find(method string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, x := range c.calls {
		if x.method == method {
			out = append(out, x.params)
		}
	}
	return out
}

func TestGitLoad(t *testing.T) {
	loads := map[string]gitLoad{}
	for _, l := range gitAcross() {
		loads[l.id] = l
	}
	c := &gitConn{loads: loads}
	m := newTestModel(nil)
	m.setConn(c)
	m.status.Projects = []api.ProjectSummary{{ID: "shop", Name: "shop"}, {ID: "blog", Name: "blog"}, {ID: "infra", Name: "infra"}, {ID: "docs", Name: "docs"}}

	g := newGitState("shop")
	msg := m.loadGit(g)().(gitMsg)
	g.apply(msg)
	if p := c.find(api.MWorkspaceList); len(p) != 1 || p[0] != `{"project":"shop","landed":true}` {
		t.Fatalf("workspace.list %v", p)
	}
	if p := c.find(api.MWorkspacePrune); len(p) != 1 || strings.Contains(p[0], "apply") {
		t.Fatalf("prune must only report: %v", p)
	}
	lines := checkLines(t, m.gitLines(g, 160, 32), 160, 32)
	if lineWith(lines, "tmp-1") == "" || lineWith(lines, "  old ") != "" {
		t.Fatalf("orphans: only the project's\n%s", strings.Join(lines, "\n"))
	}
	if l := lineWith(lines, "git checked"); !strings.Contains(l, "next check in 10s") {
		t.Fatalf("foot %q", l)
	}

	all := newGitState("")
	all.apply(m.loadGit(all)().(gitMsg))
	if n := len(c.find(api.MWorkspaceList)); n != 5 {
		t.Fatalf("workspace.list calls %d, want 1 + one per project", n)
	}
	if len(all.sections) != 3 || len(all.empty) != 1 || len(c.find(api.MWorkspacePrune)) != 1 {
		t.Fatalf("sections %d, empty %v", len(all.sections), all.empty)
	}
}

func TestGitOnEvent(t *testing.T) {
	c := &gitConn{loads: map[string]gitLoad{"shop": {id: "shop", workspaces: gitShop()}}}
	m := newTestModel(nil)
	m.setConn(c)
	g := newGitState("shop")
	for _, e := range []api.Event{
		{Type: bus.SessionStateChanged, ProjectID: "shop"},
		{Type: bus.WorkspaceChanged, ProjectID: "blog", Data: map[string]any{"git": "blog/x"}},
		{Type: bus.WorkspaceChanged, ProjectID: "shop", Data: map[string]any{"terminal": map[string]any{"id": "t1"}}},
	} {
		if m.gitOnEvent(g, e) != nil {
			t.Fatalf("%s %s reloads", e.Type, e.ProjectID)
		}
	}
	for _, e := range []api.Event{
		{Type: bus.ConflictsChanged},
		{Type: bus.WorkspaceChanged, ProjectID: "shop", Data: map[string]any{"git": "shop/promo"}},
		{Type: bus.WorkspaceChanged, ProjectID: "shop", Data: map[string]any{"pr": "shop/promo"}},
		{Type: bus.WorkspaceCreated, ProjectID: "shop"},
		{Type: bus.ProjectChanged},
		{Type: bus.Resync},
	} {
		cmd := m.gitOnEvent(g, e)
		if cmd == nil {
			t.Fatalf("%s does not reload", e.Type)
		}
		// A burst is one reload.
		if m.gitOnEvent(g, api.Event{Type: bus.ConflictsChanged}) != nil {
			t.Fatal("a second event in a burst reloads again")
		}
		msg, ok := cmd().(gitMsg)
		if !ok {
			t.Fatalf("%s: not a gitMsg", e.Type)
		}
		g.apply(msg)
		if g.queued || !g.loaded {
			t.Fatalf("%s: queued %v loaded %v", e.Type, g.queued, g.loaded)
		}
	}
}

// gitOn opens the Git view on the shop project with ref selected.
func gitOn(t *testing.T, ref string) (*Model, *recConn, *gitState) {
	t.Helper()
	m, r := conceptModel(t, nil)
	var wss []store.Workspace
	for _, row := range m.status.Rows {
		if row.Project.ID == "shop" {
			wss = append(wss, row.Workspace)
		}
	}
	g := newGitState("shop")
	g.apply(gitMsg{project: "shop", loads: []gitLoad{{id: "shop", name: "shop", workspaces: wss}}})
	for i, row := range g.selectable() {
		if row.ref == ref {
			g.sel = i
		}
	}
	if s, _ := g.selected(); s.ref != ref {
		t.Fatalf("no row %s", ref)
	}
	return m, r, g
}

func gitPress(t *testing.T, m *Model, g *gitState, key string) {
	t.Helper()
	cmd, ok := m.gitKey(g, key)
	if !ok {
		t.Fatalf("%s not taken", key)
	}
	drive(t, m, cmd, 0)
}

func TestGitKeys(t *testing.T) {
	m, r, g := gitOn(t, "shop/cart-tax")
	for _, k := range []string{"1", "]", "esc", "q", "g", "?", "x"} {
		if _, ok := m.gitKey(g, k); ok {
			t.Errorf("%s taken: the frame's", k)
		}
	}

	gitPress(t, m, g, "enter")
	if it, ok := m.selected(); m.view != viewOverview || !ok || it.ref != "shop/cart-tax" || it.section != "board" {
		t.Fatalf("enter: view %v, selected %q", m.view, it.ref)
	}

	gitPress(t, m, g, "d")
	if p := r.find(api.MWorkspaceDiff); len(p) == 0 || !strings.Contains(p[len(p)-1], `"workspace":"shop/cart-tax"`) {
		t.Fatalf("d: %v", p)
	}
	if m.view != viewDiff {
		t.Fatalf("d: view %v", m.view)
	}
	m.view = viewOverview

	gitPress(t, m, g, "P")
	if m.mode != inputConfirm || !strings.HasPrefix(m.confirmText, "push site of Tax on discounted items") {
		t.Fatalf("P: %v %q", m.mode, m.confirmText)
	}
	key(t, m, "y")
	if p := r.find(api.MWorkspacePR); len(p) != 1 || !strings.Contains(p[0], `"workspace":"shop/cart-tax"`) {
		t.Fatalf("P y: %v", p)
	}

	gitPress(t, m, g, "C")
	if m.mode != inputCommit || m.inputTarget.ref != "shop/cart-tax" {
		t.Fatalf("C: %v %q", m.mode, m.inputTarget.ref)
	}
	key(t, m, "esc")

	// w on a row that has not landed refuses; on the landed one it asks.
	gitPress(t, m, g, "w")
	if m.mode == inputConfirm || !strings.Contains(m.flash, "has not landed") {
		t.Fatalf("w on cart-tax: %q", m.flash)
	}
	if keys, _ := gitFoot(g); strings.Contains(keys, "w clean up") {
		t.Fatalf("foot offers w: %q", keys)
	}
	m, r, g = gitOn(t, "shop/coupon-api")
	if keys, _ := gitFoot(g); keys != "enter open · d diff · P push · f fetch · w clean up" {
		t.Fatalf("foot %q", keys)
	}
	gitPress(t, m, g, "w")
	if want := "clean up Coupon endpoint (landed in main): archive it and delete sulky/coupon-api?"; m.mode != inputConfirm || m.confirmText != want {
		t.Fatalf("w: %q", m.confirmText)
	}
	key(t, m, "y")
	if p := r.find(api.MWorkspaceArchive); len(p) != 1 || !strings.Contains(p[0], `"workspace":"shop/coupon-api"`) {
		t.Fatalf("w y: %v", p)
	}

	// j/k move and stop at the ends.
	g.sel = 0
	gitPress(t, m, g, "k")
	if g.sel != 0 {
		t.Fatalf("k at the top: %d", g.sel)
	}
	gitPress(t, m, g, "j")
	if g.sel != 1 {
		t.Fatalf("j: %d", g.sel)
	}

	// No rows: the keys say so.
	empty := newGitState("blog")
	empty.apply(gitMsg{project: "blog"})
	if cmd, ok := m.gitKey(empty, "d"); !ok || cmd == nil {
		t.Fatal("d without rows")
	}
	if keys, nav := gitFoot(empty); keys != "f fetch" || nav != "" { // the project shown can still be fetched
		t.Fatalf("foot without rows %q %q", keys, nav)
	}
	lines := checkLines(t, m.gitLines(empty, 100, 5), 100, 5)
	if lines[1] != "no workspaces with a branch in blog" {
		t.Fatalf("empty %q", lines[1])
	}
}

// Branch gets what State does not need of its room, as far as the longest
// branch wants it.
func TestGitLayoutGivesBranchRoom(t *testing.T) {
	row := gitRow{repo: store.WorkspaceRepo{Branch: "sulky/can-you-span-the-whole-project", Base: "main", Ahead: 1}}
	want := lipgloss.Width(row.repo.Branch+" → main") + 2
	for _, w := range []int{160, 90} {
		base, c := gitBaseLayout(w), gitLayout(w, []gitRow{row})
		if c.branch != min(want, base.branch+base.state-len("State")) || c.state < len("ahead") {
			t.Errorf("%d columns: branch %d state %d (base %d/%d), want branch up to %d", w, c.branch, c.state, base.branch, base.state, want)
		}
		if c.ws+c.repo+c.branch+c.ahead+c.behind+c.changes+c.pr+c.state != w {
			t.Errorf("%d columns: the columns add up to %+v", w, c)
		}
		if w == 160 && !strings.Contains(ansi.Strip(c.row(row)), "sulky/can-you-span-the-whole-project → main") {
			t.Errorf("%d columns: row %q", w, ansi.Strip(c.row(row)))
		}
	}
	if c := gitLayout(160, nil); c != gitBaseLayout(160) {
		t.Errorf("without rows: %+v, want %+v", c, gitBaseLayout(160))
	}
}
