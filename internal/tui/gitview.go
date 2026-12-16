package tui

// The Git view lists each workspace repository with its branch, base,
// changes and pull request status.

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// gitSettle gathers a burst of events (a git check publishes one per
// workspace whose facts changed) into one reload: workspace.list with
// landed asks the forge, so it is not cheap.
const gitSettle = 200 * time.Millisecond

// gitState is the Git view of one scope: a project, or every project
// ("").
type gitState struct {
	project string
	// gen is the newest load asked for, applied the newest one applied: a
	// load asked for before the one shown is dropped when it comes late.
	gen, applied int
	queued       bool // a reload after events is on its way
	loaded       bool
	err          string
	sections     []gitSection
	empty        []string // every project: the projects without a workspace with a branch
	checkedAt    int64    // when the daemon last checked git (unix ms)
	interval     time.Duration
	sel          int    // index into selectable()
	selKey       string // the selected row across reloads
	top          int    // the first body line shown
}

// gitSection is a project's rows, the overlaps between its workspaces
// and the forge that serves it; failure: its workspaces could not be read.
type gitSection struct {
	id, name string
	rows     []gitRow
	pairs    []gitPair
	failure  string
	forge    *api.ForgeStatusResult
}

// gitRow is one worktree repo of a workspace, or an orphaned folder.
type gitRow struct {
	ref, projectID, project string
	ws                      store.Workspace
	repo                    store.WorkspaceRepo
	overlaps                []string // the titles of the workspaces it overlaps
	orphan                  string   // the folder's path
	rank                    int
}

func (r gitRow) key() string { return r.ref + "#" + r.repo.RepoID + "#" + r.orphan }

// gitPair is a file two workspaces of a project both change.
type gitPair struct {
	a, b, repo, file string
	same             bool
	ranges           []workspace.LineRange
}

type gitMsg struct {
	project   string
	gen       int
	err       string // nothing could be read
	loads     []gitLoad
	conflicts map[string][]workspace.Conflict
	checkedAt int64
	orphans   []string
	interval  string // [daemon] conflict_check
}

// gitLoad is what one project answered.
type gitLoad struct {
	id, name   string
	workspaces []store.Workspace
	err        string
	forge      *api.ForgeStatusResult
}

func newGitState(project string) *gitState { return &gitState{project: project} }

// loadGit asks the daemon for the scope's git facts: every project at
// once, each in its own call, so one that fails keeps its section.
func (m *Model) loadGit(g *gitState) tea.Cmd {
	g.gen++
	gen, project := g.gen, g.project
	var projects []api.ProjectSummary
	if project == "" {
		projects = slices.Clone(m.status.Projects)
	} else {
		p := api.ProjectSummary{ID: project, Name: project}
		for _, s := range m.status.Projects {
			if s.ID == project {
				p.Name = cmp.Or(s.Name, s.ID)
			}
		}
		projects = []api.ProjectSummary{p}
	}
	// The status carries the conflicts too: a daemon without
	// workspace.conflicts still shows them.
	fallback, fallbackAt := m.status.Conflicts, m.status.GitCheckedAt
	return func() tea.Msg {
		msg := gitMsg{project: project, gen: gen, loads: make([]gitLoad, len(projects))}
		var wg sync.WaitGroup
		for i, p := range projects {
			wg.Add(1)
			go func() {
				defer wg.Done()
				l := gitLoad{id: p.ID, name: cmp.Or(p.Name, p.ID)}
				if err := m.call(api.MWorkspaceList, api.WorkspaceListParams{Project: p.ID, Landed: true}, &l.workspaces); err != nil {
					l.err = err.Error()
				}
				var f api.ForgeStatusResult
				if m.call(api.MForgeStatus, api.ForgeStatusParams{Project: p.ID}, &f) == nil {
					l.forge = &f
				}
				msg.loads[i] = l
			}()
		}
		var cr api.ConflictsResult
		if m.call(api.MWorkspaceConflicts, nil, &cr) == nil {
			msg.conflicts, msg.checkedAt = cr.Conflicts, cr.CheckedAt
		} else {
			msg.conflicts, msg.checkedAt = fallback, fallbackAt
		}
		if project != "" {
			// A dry run: it lists the folders without a workspace and
			// changes nothing.
			var pr api.WorkspacePruneResult
			if m.call(api.MWorkspacePrune, api.WorkspacePruneParams{Project: project}, &pr) == nil {
				for _, o := range pr.Orphans {
					if gitOrphanProject(o) == project { // a daemon that ignores project lists them all
						msg.orphans = append(msg.orphans, o)
					}
				}
			}
			var dc api.DaemonConfig
			if m.call(api.MConfigDaemon, nil, &dc) == nil {
				msg.interval = dc.ConflictCheck
			}
		}
		wg.Wait()
		failed := 0
		for _, l := range msg.loads {
			if l.err != "" {
				failed++
				msg.err = cmp.Or(msg.err, l.err)
			}
		}
		if failed < len(msg.loads) || len(msg.loads) == 0 {
			msg.err = ""
		}
		return msg
	}
}

// gitOrphanProject is the project of a folder worktrees/<project>/<workspace>.
func gitOrphanProject(path string) string {
	parts := strings.Split(path, "/")
	i := slices.Index(parts, "worktrees")
	if i < 0 || len(parts) <= i+1 {
		return ""
	}
	return parts[i+1]
}

// apply takes a load's answer; one for another scope, or asked for before
// the one shown, is dropped.
func (g *gitState) apply(msg gitMsg) {
	if msg.project != g.project || msg.gen < g.applied {
		return
	}
	g.applied = msg.gen
	if msg.gen >= g.gen {
		g.queued = false
	}
	g.loaded = true
	if msg.err != "" {
		g.err = msg.err // the rows read before stay
		return
	}
	g.err = ""
	g.checkedAt = msg.checkedAt
	g.interval = 0
	if d, err := time.ParseDuration(msg.interval); err == nil {
		g.interval = d
	}
	g.sections, g.empty = nil, nil
	for _, l := range msg.loads {
		s := gitSection{id: l.id, name: l.name, forge: l.forge, failure: l.err}
		if l.err == "" {
			s.rows = gitRows(l.id, l.name, l.workspaces, msg.conflicts)
			if g.project != "" {
				s.rows = append(s.rows, gitOrphanRows(l.id, l.name, msg.orphans)...)
			}
			s.pairs = gitPairs(s.rows, msg.conflicts, gitTitles(l.workspaces))
		}
		if l.err == "" && len(s.rows) == 0 && g.project == "" {
			g.empty = append(g.empty, l.name)
			continue
		}
		g.sections = append(g.sections, s)
	}
	rows := g.selectable()
	g.sel = clamp(g.sel, 0, max(0, len(rows)-1))
	for i, r := range rows {
		if r.key() == g.selKey {
			g.sel = i
		}
	}
	if g.sel < len(rows) {
		g.selKey = rows[g.sel].key()
	}
}

// gitTitles names each workspace of a project by its ref.
func gitTitles(wss []store.Workspace) map[string]string {
	out := map[string]string{}
	for _, w := range wss {
		out[w.Ref()] = wsTitle(w)
	}
	return out
}

// gitRows are the project's worktree repos, a workspace's repos together,
// overlaps and behind first, what landed last (the app's ProjectGit.lines).
func gitRows(projectID, project string, wss []store.Workspace, conflicts map[string][]workspace.Conflict) []gitRow {
	names := gitTitles(wss)
	name := func(ref string) string {
		if t, ok := names[ref]; ok {
			return t
		}
		_, n, _ := strings.Cut(ref, "/")
		return cmp.Or(n, ref)
	}
	var groups [][]gitRow
	for _, w := range wss {
		if w.Kind == store.KindMain || w.ArchivedAt != 0 {
			continue
		}
		ref := w.Ref()
		var group []gitRow
		for _, r := range w.Repos {
			if !r.IsWorktree {
				continue
			}
			var with []string
			for _, c := range conflicts[ref] {
				if (c.Repo == r.RepoID || c.Repo == "") && !slices.Contains(with, name(c.With)) {
					with = append(with, name(c.With))
				}
			}
			l := gitRow{ref: ref, projectID: projectID, project: project, ws: w, repo: r, overlaps: with, rank: 2}
			switch {
			case len(with) > 0:
				l.rank = 0
			case r.BehindOrigin > 0 || r.BranchMoved:
				l.rank = 1
			case gitWorkLanded(r):
				l.rank = 3
			}
			group = append(group, l)
		}
		if len(group) > 0 {
			groups = append(groups, group)
		}
	}
	rank := func(g []gitRow) int {
		n := 9
		for _, r := range g {
			n = min(n, r.rank)
		}
		return n
	}
	sort.SliceStable(groups, func(i, j int) bool { return rank(groups[i]) < rank(groups[j]) })
	var out []gitRow
	for _, g := range groups {
		out = append(out, g...)
	}
	return out
}

// gitOrphanRows are the folders under worktrees/<project>/ without a
// workspace, at the end of the narrowed table.
func gitOrphanRows(projectID, project string, orphans []string) []gitRow {
	var out []gitRow
	for _, o := range orphans {
		parts := strings.Split(o, "/")
		i := max(0, slices.Index(parts, "worktrees"))
		name, repo := parts[len(parts)-1], ""
		if len(parts) > i+2 {
			name = parts[i+2]
		}
		if len(parts) > i+3 {
			repo = parts[i+3]
		}
		out = append(out, gitRow{projectID: projectID, project: project, ws: store.Workspace{Name: name},
			repo: store.WorkspaceRepo{RepoID: repo, Path: o}, orphan: o, rank: 4})
	}
	return out
}

// gitPairs are the files two of the section's workspaces both change, in
// the rows' order, the same lines first: they are what git will not merge.
func gitPairs(rows []gitRow, conflicts map[string][]workspace.Conflict, names map[string]string) []gitPair {
	name := func(ref string) string {
		if t, ok := names[ref]; ok {
			return t
		}
		_, n, _ := strings.Cut(ref, "/")
		return cmp.Or(n, ref)
	}
	var out []gitPair
	seen := map[string]bool{}
	var refs []string
	for _, r := range rows {
		if r.orphan == "" && !slices.Contains(refs, r.ref) {
			refs = append(refs, r.ref)
		}
	}
	for _, a := range refs {
		for _, c := range conflicts[a] {
			for _, f := range c.Files {
				ab := []string{a, c.With}
				slices.Sort(ab)
				k := strings.Join(ab, "|") + "|" + c.Repo + "|" + f
				if seen[k] {
					continue
				}
				seen[k] = true
				out = append(out, gitPair{a: name(a), b: name(c.With), repo: c.Repo, file: f, same: slices.Contains(c.SameLines, f), ranges: c.Ranges[f]})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].same && !out[j].same })
	return out
}

// gitWorkLanded is the app's workLanded: the work landed and nothing is
// left in the worktree.
func gitWorkLanded(r store.WorkspaceRepo) bool { return repoNothingLeft(r) && repoLandedWork(r) }

// selectable are the rows the selection moves over: every workspace row
// (orphaned folders have nothing to act on).
func (g *gitState) selectable() []gitRow {
	var out []gitRow
	for _, s := range g.sections {
		for _, r := range s.rows {
			if r.orphan == "" {
				out = append(out, r)
			}
		}
	}
	return out
}

func (g *gitState) selected() (gitRow, bool) {
	rows := g.selectable()
	if g.sel < 0 || g.sel >= len(rows) {
		return gitRow{}, false
	}
	return rows[g.sel], true
}

// gitOnEvent reloads after what changes branches, commits, pull requests
// or the workspaces: the git check (workspace.conflicts, and
// workspace.changed with git), a pull request's poll (workspace.changed
// with pr), a new or archived workspace, a changed project or forge
// (project.changed), and a resync. A burst becomes one reload.
func (m *Model) gitOnEvent(g *gitState, e api.Event) tea.Cmd {
	switch e.Type {
	case bus.ConflictsChanged, bus.ProjectChanged, bus.Resync:
	case bus.WorkspaceChanged, bus.WorkspaceCreated:
		if g.project != "" && e.ProjectID != "" && e.ProjectID != g.project {
			return nil
		}
		if e.Type == bus.WorkspaceChanged && gitTerminalOnly(e.Data) {
			return nil
		}
	default:
		return nil
	}
	if g.queued {
		return nil
	}
	g.queued = true
	load := m.loadGit(g)
	return m.after(gitSettle, func(time.Time) tea.Msg { return load() })
}

// gitTerminalOnly: a workspace.changed that only says a terminal changed
// (a dev server started, a shell ended) – nothing of git.
func gitTerminalOnly(data any) bool {
	b, err := json.Marshal(data)
	if err != nil {
		return false
	}
	var v map[string]json.RawMessage
	if json.Unmarshal(b, &v) != nil {
		return false
	}
	_, ok := v["terminal"]
	return ok && len(v) == 1
}

// ---- keys ----

// gitKey handles a key on the Git view; false: not one of its keys.
func (m *Model) gitKey(g *gitState, key string) (tea.Cmd, bool) {
	switch key {
	case "j", "down", "k", "up":
		if n := len(g.selectable()); n > 0 {
			d := 1
			if key == "k" || key == "up" {
				d = -1
			}
			g.sel = clamp(g.sel+d, 0, n-1)
			g.selKey = g.selectable()[g.sel].key()
		}
		return nil, true
	case "f":
		return m.gitFetchKey(g), true
	case "W":
		return m.openPrune(), true
	case "enter", "d", "P", "w", "C":
	default:
		return nil, false
	}
	r, ok := g.selected()
	if !ok {
		return flash("no workspace with a branch here", true), true
	}
	it := m.gitItem(r)
	switch key {
	case "enter":
		// The workspace in the Inbox: its row in Projects, its project
		// unfolded (rebuild does both for selectRef).
		m.view = viewOverview
		m.selectRef = r.ref
		m.rebuild()
		return m.afterSelection(), true
	case "d":
		return m.diffKey(it), true
	case "P":
		return m.pushKey(it), true
	case "w":
		return m.cleanUp(it), true
	}
	return m.workspaceKey("C", it), true
}

// gitItem is the row's workspace as the overview knows it, with the repos
// workspace.list read: they carry the forge's word on a merged pull
// request, so w agrees with what the row says.
func (m *Model) gitItem(r gitRow) item {
	it, ok := m.itemByRef(r.ref)
	if !ok {
		return item{section: "board", ref: r.ref, projectID: r.projectID, project: r.project, wsID: r.ws.ID, ws: r.ws}
	}
	it.ws.Repos = r.ws.Repos
	return it
}

// gitFoot is the footer's hints: w only for a row whose work landed.
func gitFoot(g *gitState) (keys, nav string) {
	r, ok := g.selected()
	if !ok {
		if g.project != "" { // a narrowed view fetches its project without a row
			return hint(scopeGit, "f"), ""
		}
		return "", ""
	}
	keys = hints(scopeGit, "enter", "d", "P", "f")
	if wsLanded(r.ws) {
		keys += " · " + hint(scopeGit, "w")
	}
	return keys, hint(scopeGit, "j")
}

// ---- drawing ----

// gitCols allocates space for the Git table. As the terminal narrows,
// Repo and Behind disappear first.
type gitCols struct{ ws, repo, branch, ahead, behind, changes, pr, state int }

const gitStateMin = 20 // "landed – w cleans up"

func gitLayout(w int, rows []gitRow) gitCols {
	c := gitBaseLayout(w)
	branchWant, stateWant := 0, lipgloss.Width("State")
	for _, r := range rows {
		if r.orphan != "" {
			continue
		}
		branchWant = max(branchWant, lipgloss.Width(r.repo.Branch+" → "+cmp.Or(r.repo.Base, "–"))+2)
		words, _ := gitStateWords(r)
		stateWant = max(stateWant, lipgloss.Width(words))
	}
	if grow := min(branchWant-c.branch, c.state-stateWant); grow > 0 {
		c.branch += grow
		c.state -= grow
	}
	return c
}

func gitBaseLayout(w int) gitCols {
	c := gitCols{ws: 26, repo: 6, branch: 27, ahead: 6, behind: 7, changes: 11, pr: 28}
	if w < 120 {
		c.repo, c.behind = 0, 0
	}
	fixed := func() int { return c.ws + c.repo + c.branch + c.ahead + c.behind + c.changes + c.pr }
	for _, s := range []struct {
		col *int
		min int
	}{{&c.pr, 12}, {&c.branch, 16}, {&c.ws, 14}} {
		if short := gitStateMin - (w - fixed()); short > 0 {
			*s.col = max(s.min, *s.col-short)
		}
	}
	c.state = max(0, w-fixed())
	return c
}

func gitPlain(s ...string) string { return strings.Join(s, "") }

// gitCol is s in a column of w cells with a space before the next; nothing
// when the column is gone.
func gitCol(s string, w int, style func(...string) string) string {
	if w <= 0 {
		return ""
	}
	t := truncate(s, w-1)
	return style(t) + strings.Repeat(" ", w-lipgloss.Width(t))
}

func (c gitCols) header() string {
	pr := "Pull request"
	if c.pr < 14 {
		pr = "PR"
	}
	return sDim.Render(gitCol("Workspace", c.ws, gitPlain) + gitCol("Repo", c.repo, gitPlain) + gitCol("Branch → base", c.branch, gitPlain) +
		gitCol("Ahead", c.ahead, gitPlain) + gitCol("Behind", c.behind, gitPlain) + gitCol("Changes", c.changes, gitPlain) +
		gitCol(pr, c.pr, gitPlain) + truncate("State", c.state))
}

// gitRepoName is a repo without its project's prefix ("shop/web" → "web").
func gitRepoName(repoID, projectID string) string { return strings.TrimPrefix(repoID, projectID+"/") }

func (c gitCols) row(r gitRow) string {
	repo := gitRepoName(r.repo.RepoID, r.projectID)
	if r.orphan != "" {
		gap := c.branch + c.ahead + c.behind + c.changes + c.pr
		return sDim.Render(gitCol(r.ws.Name, c.ws, gitPlain) + gitCol(repo, c.repo, gitPlain) +
			gitCol("folder without workspace", gap, gitPlain) + truncate("orphaned", c.state))
	}
	rp := r.repo
	out := gitCol(wsTitle(r.ws), c.ws, sBold.Render) + gitCol(repo, c.repo, sDim.Render) + gitCol(gitBranchBase(rp, c.branch-1), c.branch, gitPlain) +
		gitCol(fmt.Sprint(rp.Ahead), c.ahead, gitPlain) + gitCol(fmt.Sprint(rp.BehindOrigin), c.behind, gitPlain)
	if add, del := fmt.Sprintf("+%d", rp.Added), fmt.Sprintf("−%d", rp.Deleted); (rp.Added > 0 || rp.Deleted > 0) && lipgloss.Width(add+" "+del) < c.changes {
		out += sOK.Render(add) + " " + sErr.Render(del) + strings.Repeat(" ", c.changes-lipgloss.Width(add+" "+del))
	} else {
		out += gitCol("–", c.changes, sDim.Render)
	}
	if words := gitPRWords(rp, c.pr-1); words == "–" {
		out += gitCol(words, c.pr, sDim.Render)
	} else {
		out += gitCol(words, c.pr, gitPlain)
	}
	text, style := gitStateWords(r)
	return out + style(truncate(text, c.state))
}

// gitBranchBase is "sulky/search-ui → main" in w cells: the branch shortens,
// the base stays.
func gitBranchBase(r store.WorkspaceRepo, w int) string {
	base := " → " + cmp.Or(r.Base, "–")
	if s := r.Branch + base; lipgloss.Width(s) <= w {
		return s
	}
	if room := w - lipgloss.Width(base); room >= 6 {
		return truncate(r.Branch, room) + base
	}
	return truncate(r.Branch+base, w)
}

// gitPRWords is the pull request in words: "#58 draft · checks running",
// "!7 open" on GitLab, "#41 merged"; checks only while it is open or a
// draft. Shortened to w, the checks go first.
func gitPRWords(r store.WorkspaceRepo, w int) string {
	if r.PRNumber == 0 {
		return "–"
	}
	mark := "#"
	if r.Forge == "gitlab" {
		mark = "!"
	}
	s := fmt.Sprintf("%s%d %s", mark, r.PRNumber, r.PRState)
	if r.PRState == "open" || r.PRState == "draft" {
		checks := map[string]string{"success": "checks passing", "pending": "checks running", "failure": "checks failing"}[r.PRChecks]
		if full := s + " · " + checks; checks != "" && lipgloss.Width(full) <= w {
			return full
		}
	}
	return s
}

// gitStateWords is a row's State column, most telling first, with its
// colour: overlaps and behind in yellow, landed in green, no changes dim.
func gitStateWords(r gitRow) (string, func(...string) string) {
	rp := r.repo
	switch {
	case r.orphan != "":
		return "orphaned", sDim.Render
	case gitWorkLanded(rp):
		if wsLanded(r.ws) {
			return "landed – w cleans up", sOK.Render
		}
		return "landed", sOK.Render
	case len(r.overlaps) > 0:
		return "overlaps " + gitAndList(r.overlaps), sWarn.Render
	case rp.PRState == "closed":
		return "not merged", gitPlain
	case rp.BranchMoved:
		// A fact of the branch (an open pull request's branch has commits
		// the local one lacks), per row; ranked with behind.
		if c := newCount(rp.BranchNew); c != "" {
			return "branch moved · " + c + " new", gitPlain
		}
		return "branch moved", gitPlain
	case rp.BehindOrigin > 0 && rp.Ahead == 0:
		return "behind", sWarn.Render
	case rp.Ahead > 0:
		return "ahead", gitPlain
	case rp.Added > 0 || rp.Deleted > 0 || rp.Changed > 0:
		return "not committed", gitPlain
	}
	return "no changes", sDim.Render
}

// gitAndList is "a", "a and b", "a, b and c".
func gitAndList(s []string) string {
	if len(s) < 2 {
		return strings.Join(s, "")
	}
	return strings.Join(s[:len(s)-1], ", ") + " and " + s[len(s)-1]
}

// facts are a section's counts after its workspaces, the non-zero ones:
// "6 workspaces · 2 overlap · 1 landed". They count workspaces by what
// the State column says of their rows.
func (s gitSection) facts() string {
	count := func(match func(gitRow) bool) int {
		refs := map[string]bool{}
		for _, r := range s.rows {
			if r.orphan == "" && match(r) {
				refs[r.ref] = true
			}
		}
		return len(refs)
	}
	is := func(word string) func(gitRow) bool {
		return func(r gitRow) bool { t, _ := gitStateWords(r); return strings.HasPrefix(t, word) }
	}
	n := count(func(gitRow) bool { return true })
	parts := []string{fmt.Sprintf("%d workspaces", n)}
	if n == 1 {
		parts[0] = "1 workspace"
	}
	for _, f := range []struct{ word, label string }{{"overlaps", "overlap"}, {"behind", "behind"}, {"landed", "landed"}} {
		if k := count(is(f.word)); k > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", k, f.label))
		}
	}
	return strings.Join(parts, " · ")
}

// gitPairLine is one overlap: "New facet panel ↔ Tax on discounted items ·
// web · src/cart/tax.ts · same lines 18–24".
func gitPairLine(p gitPair, projectID string) string {
	lines := "different lines – likely merges cleanly"
	if p.same {
		lines = "same lines"
		var rs []string
		for _, r := range p.ranges {
			if r.From == r.To {
				rs = append(rs, fmt.Sprint(r.From))
			} else {
				rs = append(rs, fmt.Sprintf("%d–%d", r.From, r.To))
			}
		}
		if len(rs) > 0 {
			lines += " " + gitAndList(rs)
		}
	}
	return p.a + " ↔ " + p.b + sDim.Render(" · "+gitRepoName(p.repo, projectID)+" · "+p.file+" · "+lines)
}

// gitLines draws the view between line 1 and the footer: exactly h lines
// of at most w cells.
func (m *Model) gitLines(g *gitState, w, h int) []string {
	out := m.gitScreen(g, w, h)
	for i, l := range out {
		out[i] = truncate(l, w)
	}
	for len(out) < h {
		out = append(out, "")
	}
	return out[:max(0, h)]
}

func (m *Model) gitScreen(g *gitState, w, h int) []string {
	top := []string{""}
	shown := false // a row or a section that says why it has none
	for _, s := range g.sections {
		shown = shown || len(s.rows) > 0 || s.failure != ""
	}
	switch {
	case !g.loaded:
		return append(top, sDim.Render("reading git…"))
	case g.err != "" && !shown:
		return append(top, sErr.Render("! "+g.err))
	case !shown && g.project != "":
		return append(top, sDim.Render("no workspaces with a branch in "+g.project), "", sDim.Render(m.gitFootText(g)))
	case !shown:
		return append(top, sDim.Render("no workspaces with a branch in any project"), "", sDim.Render(m.gitFootText(g)))
	}
	// Without colours reverse video is gone too: a gutter marks the
	// selection, as in the overview.
	gutter := noColor()
	tw := w
	if gutter {
		tw -= 2
	}
	var rows []gitRow
	for _, s := range g.sections {
		rows = append(rows, s.rows...)
	}
	c := gitLayout(tw, rows)
	mark := func(l string, sel bool) string {
		if !gutter {
			return l
		}
		if sel {
			return "> " + l
		}
		return "  " + l
	}
	top = append(top, mark(c.header(), false))

	selKey := ""
	if r, ok := g.selected(); ok {
		selKey = r.key()
	}
	var body []string
	heads := map[int]bool{} // the body lines that name a project
	selLine := -1
	for _, s := range g.sections {
		if g.project == "" {
			heads[len(body)] = true
			if s.failure != "" {
				body = append(body, mark(sBold.Render(s.name)+sDim.Render(" · could not be read: "+oneLine(s.failure)), false))
				continue
			}
			head := " · " + s.facts()
			if mv := s.moved(); mv != "" {
				head += " · " + mv
			}
			body = append(body, mark(sBold.Render(s.name)+sDim.Render(head), false))
		}
		for _, r := range s.rows {
			l := c.row(r)
			if r.orphan == "" && r.key() == selKey {
				selLine = len(body)
				l = sSel.Render(padRight(ansi.Strip(l), tw))
			}
			body = append(body, mark(l, r.orphan == "" && r.key() == selKey))
		}
	}

	var ovl []string
	for _, s := range g.sections {
		if len(s.pairs) == 0 {
			continue
		}
		head := sBold.Render("Overlapping changes")
		if g.project == "" {
			head += sDim.Render(" · " + s.name)
		}
		ovl = append(ovl, head)
		for _, p := range s.pairs {
			ovl = append(ovl, gitPairLine(p, s.id))
		}
	}
	foot := []string{sDim.Render(m.gitFootText(g))}
	if len(g.empty) > 0 {
		foot = append(foot, sDim.Render(gitAndList(g.empty)+": no workspaces with a branch"))
	}
	if g.err != "" {
		foot = append(foot, sErr.Render("! "+g.err))
	}

	// The rows keep at least a few lines; the overlaps give way first.
	bodyMin := min(len(body), max(3, h/2))
	if room := h - len(top) - bodyMin - 1 - len(foot) - 1; len(ovl) > max(0, room) {
		if room < 2 {
			ovl = nil
		} else {
			more := len(ovl) - room + 1
			ovl = append(ovl[:room-1], sDim.Render(fmt.Sprintf("+%d more overlapping changes", more)))
		}
	}
	tail := []string{""}
	if len(ovl) > 0 {
		tail = append(append(tail, ovl...), "")
	}
	tail = append(tail, foot...)

	avail := max(1, h-len(top)-len(tail))
	if len(body) > avail {
		if selLine >= 0 {
			if selLine < g.top {
				g.top = selLine
				if heads[selLine-1] {
					g.top-- // keep the section's name above its first row
				}
			}
			if selLine >= g.top+avail {
				g.top = selLine - avail + 1
			}
		}
		g.top = clamp(g.top, 0, len(body)-avail)
		body = body[g.top : g.top+avail]
	} else {
		g.top = 0
	}
	return append(append(top, body...), tail...)
}

// gitFootText says when git was checked, when it is checked next
// (narrowed) and which forge account answers: "git checked 20s ago ·
// next check in 10s or when a turn ends · forge github.com as octo-dev,
// checked 40s ago"; across every project each account once, with the
// projects it serves. The hint "origin/main moved · 3 new commits" leads
// when narrowed.
func (m *Model) gitFootText(g *gitState) string {
	var parts []string
	now := m.now()
	if g.project != "" {
		// Narrowed, the project's hint has no section head: it comes first.
		for _, s := range g.sections {
			if mv := s.moved(); mv != "" {
				parts = append(parts, mv)
			}
		}
	}
	if at := max(g.checkedAt, m.status.GitCheckedAt); at > 0 {
		parts = append(parts, "git checked "+ago(at, now)+" ago")
		if g.project != "" && g.interval > 0 {
			next := max(0, g.interval-now.Sub(time.UnixMilli(at)))
			parts = append(parts, "next check in "+gitDuration(next)+" or when a turn ends")
		}
	}
	if g.project != "" {
		for _, s := range g.sections {
			if s.forge != nil {
				for _, a := range gitForgeAccounts(*s.forge, s.hosts()) {
					if n := gitForgeNote(a, s.forge.Name, true); n != "" {
						parts = append(parts, n+forgeChecked(a, a.CheckedAt, now))
					}
				}
			}
		}
		return strings.Join(parts, " · ")
	}
	return strings.Join(append(parts, gitForgeNotesAcross(g.sections, now)...), " · ")
}

func gitDuration(d time.Duration) string {
	s := int(d.Round(time.Second).Seconds())
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s%60 == 0:
		return fmt.Sprintf("%dm", s/60)
	}
	return fmt.Sprintf("%dm%ds", s/60, s%60)
}

// newCount is a commit count the forge gave, as it reads in a hint: the
// number, "99+" from a hundred on, "" for 0 (the forge has not said, so
// the words stay without a count).
func newCount(n int) string {
	switch {
	case n <= 0:
		return ""
	case n >= 100:
		return "99+"
	}
	return strconv.Itoa(n)
}

// newCommits is "1 new commit", "3 new commits", "99+ new commits"; ""
// when the forge has not said how many.
func newCommits(n int) string {
	switch c := newCount(n); {
	case c == "":
		return ""
	case n == 1:
		return "1 new commit"
	default:
		return c + " new commits"
	}
}

// moved is the project's hint that the forge's base branch is ahead of the
// local origin/<base>: "origin/main moved · 3 new commits", each base once
// with its own count, joined with "; " so that a count never reads as
// another base's. A base's count adds up its repos, each repo once however
// many workspaces show it (their worktrees share one origin/<base>); a repo
// not read yet leaves the count out, since a partial sum would say too
// little. It stands once per project; the
// rows keep their plain counts.
func (s gitSection) moved() string {
	var bases []string
	counts := map[string]int{}
	unread := map[string]bool{}
	counted := map[[2]string]bool{}
	for _, r := range s.rows {
		if r.orphan != "" || !r.repo.OriginMoved || r.repo.Base == "" {
			continue
		}
		if !slices.Contains(bases, r.repo.Base) {
			bases = append(bases, r.repo.Base)
		}
		k := [2]string{r.repo.RepoID, r.repo.Base}
		if counted[k] {
			continue
		}
		counted[k] = true
		if r.repo.OriginNew <= 0 {
			unread[r.repo.Base] = true
		}
		counts[r.repo.Base] += max(0, r.repo.OriginNew)
	}
	for b := range unread {
		counts[b] = 0
	}
	var parts []string
	for _, b := range bases {
		p := "origin/" + b + " moved"
		if c := newCommits(counts[b]); c != "" {
			p += " · " + c
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, "; ")
}

// hosts are the origin hosts of the section's repos.
func (s gitSection) hosts() map[string]bool {
	out := map[string]bool{}
	for _, r := range s.rows {
		if h := strings.ToLower(r.repo.ForgeHost); h != "" {
			out[h] = true
		}
	}
	return out
}

// gitForgeAccounts are the accounts forge.status names that serve one of
// hosts (all of them when no host is known); a daemon before the forges
// list names GitHub alone.
func gitForgeAccounts(f api.ForgeStatusResult, hosts map[string]bool) []api.ForgeAccount {
	accounts := f.Forges
	if len(accounts) == 0 && f.APIURL != "" {
		accounts = []api.ForgeAccount{{Forge: "github", APIURL: f.APIURL, Hosts: f.Hosts, TokenSource: f.TokenSource, User: f.User, Error: f.Error}}
	}
	if len(hosts) == 0 {
		return accounts
	}
	var out []api.ForgeAccount
	for _, a := range accounts {
		serves := hosts[strings.ToLower(a.Host)]
		for _, h := range a.Hosts {
			serves = serves || hosts[strings.ToLower(h)]
		}
		if serves {
			out = append(out, a)
		}
	}
	return out
}

// gitForgeNote is one account in words: "forge github.com as octo-dev"
// (without "forge" when lead is false), why there is no token, or the
// forge's error; "" when there is nothing to say.
func gitForgeNote(a api.ForgeAccount, name string, lead bool) string {
	host := a.Host
	if host == "" && len(a.Hosts) > 0 {
		host = a.Hosts[0]
	}
	host = cmp.Or(host, name)
	switch {
	case a.TokenSource == "" && a.Forge == "github":
		return "no GitHub token – sulky forge login github"
	case a.TokenSource == "":
		return "no token for " + host + " – sulky forge login " + a.Forge + " --host " + host
	case a.Error != "":
		return host + ": " + oneLine(a.Error)
	case a.User == "":
		return ""
	case lead:
		return "forge " + host + " as " + a.User
	}
	return host + " as " + a.User
}

// forgeChecked is the time an account's last successful read is told with,
// ", checked 40s ago". It belongs to an account that answers (a user, no
// error) and has answered once; every other note stands without a time.
func forgeChecked(a api.ForgeAccount, checkedAt int64, now time.Time) string {
	if a.TokenSource == "" || a.Error != "" || a.User == "" || checkedAt <= 0 {
		return ""
	}
	return ", checked " + ago(checkedAt, now) + " ago"
}

// gitForgeNotesAcross names each account once with the projects it serves
// and when it was last read: "forge github.com as octo-dev (shop, blog),
// checked 40s ago", then "gitlab.example.com as octo (infra), checked 3m
// ago" – the leading "forge" only once.
func gitForgeNotesAcross(sections []gitSection, now time.Time) []string {
	type acct struct {
		a         api.ForgeAccount
		name      string
		projects  []string
		checkedAt int64
	}
	var order []string
	byKey := map[string]*acct{}
	for _, s := range sections {
		if s.forge == nil || s.failure != "" {
			continue
		}
		for _, a := range gitForgeAccounts(*s.forge, s.hosts()) {
			k := gitForgeNote(a, s.forge.Name, true)
			if k == "" {
				continue
			}
			if byKey[k] == nil {
				order = append(order, k)
				byKey[k] = &acct{a: a, name: s.forge.Name}
			}
			if !slices.Contains(byKey[k].projects, s.name) {
				byKey[k].projects = append(byKey[k].projects, s.name)
			}
			byKey[k].checkedAt = max(byKey[k].checkedAt, a.CheckedAt)
		}
	}
	var out []string
	led := false
	for _, k := range order {
		e := byKey[k]
		note := gitForgeNote(e.a, e.name, !led)
		if e.a.User != "" && e.a.TokenSource != "" && e.a.Error == "" {
			led = true
		}
		out = append(out, note+" ("+strings.Join(e.projects, ", ")+")"+forgeChecked(e.a, e.checkedAt, now))
	}
	return out
}

// ---- fetch ----

// gitFetchKey is f: fetch the project of the selected row (narrowed, the
// project shown). Nothing asks first: a fetch moves only remote-tracking
// refs.
func (m *Model) gitFetchKey(g *gitState) tea.Cmd {
	id, name := g.project, g.project
	if r, ok := g.selected(); ok {
		id, name = r.projectID, r.project
	} else if id == "" {
		return flash("no project here to fetch", true)
	}
	for _, s := range g.sections {
		if s.id == id {
			name = s.name
		}
	}
	return m.fetchProject(id, name)
}

// fetchProject runs project.fetch. The status line says "fetching shop…"
// until the answer comes; a second f for the project meanwhile only says
// so.
func (m *Model) fetchProject(id, name string) tea.Cmd {
	if m.fetching[id] {
		return flash("already fetching "+name+"…", false)
	}
	if m.fetching == nil {
		m.fetching = map[string]bool{}
	}
	m.fetching[id] = true
	m.flash, m.flashErr, m.flashBusy, m.flashAt = "fetching "+name+"…", false, true, time.Now()
	return func() tea.Msg {
		var res api.ProjectFetchResult
		err := m.call(api.MProjectFetch, api.ProjectFetchParams{Project: id}, &res)
		text, isErr := fetchSummary(id, res, err)
		return fetchedMsg{project: id, text: text, err: isErr}
	}
}

// fetchedMsg is project.fetch's answer, worded for the status line.
type fetchedMsg struct {
	project string
	text    string
	err     bool
}

// fetchGitOutput matches what the daemon puts before the fetch's own words
// in a failed fetch's text: "git fetch: exit status 128: ".
var fetchGitOutput = regexp.MustCompile(`^(git fetch: )?(exit status \d+: )?`)

// fetchSummary words a project.fetch answer for the status line: "fetched
// web, api", "fetched web; api has no origin", "fetch failed in web: could
// not resolve host github.com", "fetched web; api failed: …". The TUI
// words everything in English; a failure's repo and git's own words come
// from the structured fetch_failed message the client delivers, and from
// splitting "id: rest" in the text for a daemon that sends none.
func fetchSummary(projectID string, res api.ProjectFetchResult, err error) (string, bool) {
	repo := func(id string) string { return gitRepoName(id, projectID) }
	var fetched, skipped []string
	for _, f := range res.Fetched {
		fetched = append(fetched, repo(f))
	}
	for i, s := range res.Skipped {
		id, _, _ := strings.Cut(s, ": ")
		if i < len(res.SkippedMessages) {
			id = cmp.Or(res.SkippedMessages[i].Args["repo"], id)
		}
		skipped = append(skipped, repo(id)+" has no origin")
	}
	var failed, detail string
	var ae *api.Error
	if errors.As(err, &ae) && ae.Msg != nil && ae.Msg.ID == msg.FetchFailed && ae.Msg.Args["repo"] != "" {
		// The structured message names the repo and git's own words.
		failed = repo(ae.Msg.Args["repo"])
		detail = oneLine(fetchGitOutput.ReplaceAllString(ae.Msg.Args["detail"], ""))
	} else if err != nil {
		id, rest, ok := strings.Cut(err.Error(), ": ")
		if ok && strings.HasPrefix(id, projectID+"/") {
			failed, detail = repo(id), oneLine(fetchGitOutput.ReplaceAllString(rest, ""))
		} else {
			detail = oneLine(err.Error())
		}
	}
	done := ""
	if len(fetched) > 0 {
		done = "fetched " + strings.Join(fetched, ", ")
	}
	switch {
	case err != nil && done != "":
		return strings.Join(append(append([]string{done}, skipped...), cmp.Or(failed, projectID)+" failed: "+detail), "; "), true
	case err != nil && failed != "":
		return strings.Join(append([]string{"fetch failed in " + failed + ": " + detail}, skipped...), "; "), true
	case err != nil:
		return "fetch failed: " + detail, true
	case done != "":
		return strings.Join(append([]string{done}, skipped...), "; "), false
	case len(skipped) > 0:
		return "nothing fetched: " + strings.Join(skipped, "; "), true
	}
	return "nothing to fetch in " + projectID, true
}
