package tui

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// History (h in the diff view, board 109) shows one repo's commit log in
// the diff view's side column, under the file list: the lane graph drawn
// in box-drawing cells, each commit with the sulky session that made it,
// and on the right the selected commit's card or a patch. It reads
// workspace.history, holds a workspace.watch lease while it shows and
// reloads when the refs move. It is the first panel the side column can
// show besides the file list; a file's Timeline (timeline.go) takes the
// same place (sidePanel), so the turn rail, whose t it would shadow, folds
// away for either.
//
// It follows the repo of the diff's current file (]/[ switch it), or the
// workspace's first git repo when the diff lists no file.

const (
	histPage = 50  // commits per page
	histMax  = 200 // the most one reload asks for (workspace.history's cap)
	// histLanes caps the graph's width in lanes; a wider row is cut.
	histLanes = 8
)

type histRowKind int

const (
	hrWorkTree  histRowKind = iota // the uncommitted changes, above the commits
	hrCommit                       // two lines: the subject and age, then who and the ref chips
	hrFile                         // a file of the open commit
	hrMergeBase                    // the merge-base: a commit of the list (base, all) or, in Branch scope (c -1), the line after the branch's last commit
	hrMore                         // the next page: enter loads it
	hrShallow                      // the end of a shallow clone
	hrNote                         // a line of text (nothing committed yet, a note)
)

// histRow is one row of the list: c indexes the commits, f the open
// commit's files.
type histRow struct {
	kind histRowKind
	c, f int
	text string
}

func (r histRow) selectable() bool {
	switch r.kind {
	case hrWorkTree, hrCommit, hrFile, hrMore:
		return true
	case hrMergeBase:
		return r.c >= 0
	}
	return false
}

type histFile struct {
	path     string
	add, del int
}

// histFiles are the files one commit changed (workspace.diff scope commit,
// without the patch).
type histFiles struct {
	files    []histFile
	add, del int
	err      string
}

// histWT is the size of the uncommitted changes.
type histWT struct{ files, add, del int }

// histPane is a patch the right side shows in place of the selection's
// card: a file of a commit (enter), a commit against the base (c), the
// uncommitted changes (enter on the working tree).
type histPane struct {
	key   string   // the row it was asked for
	head  []string // above the patch
	lines []string
	what  string // the title's words: "commit 9c4e1f2 · src/a.ts"
}

// histState is History while it shows.
type histState struct {
	ref, wsID, title string
	session          string // the workspace's newest session: its turns are "of this run"
	repo             string // the repo shown ("" until the first answer names it)
	scope            string
	archived         bool // an archived workspace: no working tree, no lease

	data    api.RepoHistory
	loaded  bool
	loading bool
	err     string
	gen     int                // the newest load asked for; older answers are dropped
	cancel  context.CancelFunc // ends the load in flight

	sel   string // the selected row's key
	open  string // the commit opened into its files
	files map[string]*histFiles
	asked map[string]bool // files asked for, by commit
	wt    *histWT

	pane        *histPane
	paneGen     int
	scroll      int  // the right side's first line
	narrowPatch bool // below 100 columns: the patch covers the list

	queued   bool // a reload after the refs moved waits for them to settle
	watchGen int  // the lease's renewal ticks; closing ends them
}

// sidePanel reports whether a panel (History or a file's Timeline) takes
// the side column's lower part in the diff view.
func (m *Model) sidePanel() bool { return m.view == viewDiff && (m.hist != nil || m.tl != nil) }

// ---- messages ----

type histMsg struct {
	h    *histState // the History it was asked for: one closed and opened again is another
	gen  int
	res  []api.RepoHistory
	err  string
	page bool    // a next page: its commits go after the ones shown
	wt   *histWT // the uncommitted changes, asked with a first page
}

type histFilesMsg struct {
	h         *histState
	repo, sha string
	files     *histFiles
}

type histPaneMsg struct {
	h    *histState
	gen  int
	pane *histPane
	err  string
}

type histWatchMsg struct {
	h   *histState
	gen int
}

type histReloadMsg struct{ h *histState }

// histSettleMsg asks for the selected commit's files once the selection
// stayed on it a moment (its card counts them).
type histSettleMsg struct {
	h   *histState
	sel string
}

// histSettle is how long the selection stays on a commit before its files
// are asked for: holding j does not ask for each commit passed.
const histSettle = 150 * time.Millisecond

func (m *Model) updateHistory(msg tea.Msg) (tea.Cmd, bool) {
	h := m.hist
	switch msg := msg.(type) {
	case histMsg:
		if h != nil && msg.h == h && msg.gen == h.gen {
			return m.applyHistory(msg), true
		}
		return nil, true
	case histFilesMsg:
		if h != nil && msg.h == h && msg.repo == h.repo {
			h.files[msg.sha] = msg.files
			if msg.files.err != "" {
				delete(h.asked, msg.sha) // asked again on the next visit
			}
		}
		return nil, true
	case histPaneMsg:
		if h == nil || msg.h != h || msg.gen != h.paneGen {
			return nil, true
		}
		if msg.err != "" {
			return flash(msg.err, true), true
		}
		h.pane, h.scroll = msg.pane, 0
		h.narrowPatch = m.width < 100
		return nil, true
	case histSettleMsg:
		if h != nil && msg.h == h && h.sel == msg.sel {
			if c, ok := h.selectedCommit(); ok {
				return m.histFilesOf(c.SHA), true
			}
		}
		return nil, true
	case histWatchMsg:
		if h != nil && msg.h == h && msg.gen == h.watchGen && !h.archived {
			return tea.Batch(m.histWatch(h.ref, true), m.histRenew(h)), true
		}
		return nil, true
	case histReloadMsg:
		if h == nil || msg.h != h {
			return nil, true
		}
		h.queued = false
		return m.loadLog(h, false), true
	}
	return nil, false
}

// ---- opening, loading, closing ----

// openHistory is h in the diff view.
func (m *Model) openHistory() tea.Cmd {
	ref := m.diffRef
	if ref == "" {
		return flash("this diff names no workspace: no history to show", true)
	}
	h := &histState{ref: ref, wsID: ref, title: ref, scope: api.HistoryBranch, files: map[string]*histFiles{}, asked: map[string]bool{}}
	if it, ok := m.itemByRef(ref); ok {
		if !it.ws.HasGit() {
			return flash(wsTitle(it.ws)+" has no git repo: no history", true)
		}
		h.wsID, h.title, h.archived = it.ws.ID, wsTitle(it.ws), it.ws.ArchivedAt != 0 || it.archived
		if it.session != nil {
			h.session = it.session.ID
		}
	} else if r := m.diffRail; r != nil {
		h.session = r.session
	}
	if i := m.currentFile(); i >= 0 {
		h.repo = m.diffFiles[i].repo
	} else if len(m.diffFiles) > 0 {
		h.repo = m.diffFiles[0].repo
	}
	m.hist = h
	return tea.Batch(m.loadLog(h, false), m.histWatch(h.ref, !h.archived), m.histRenew(h))
}

// closeHistory hides History and gives its lease back.
func (m *Model) closeHistory() tea.Cmd { return m.dropHistory(true) }

// dropHistory hides History; release false keeps the lease for the
// Timeline, which takes the slot.
func (m *Model) dropHistory(release bool) tea.Cmd {
	h := m.hist
	if h == nil {
		return nil
	}
	if h.cancel != nil {
		h.cancel()
	}
	m.hist = nil
	if h.archived || !release {
		return nil
	}
	return m.histWatch(h.ref, false)
}

// histWatch takes or renews (on) or gives back the lease on the
// workspace's refs. A daemon without workspace.watch only never reloads.
func (m *Model) histWatch(ref string, on bool) tea.Cmd {
	return func() tea.Msg {
		_ = m.call(api.MWorkspaceWatch, api.WorkspaceWatchParams{Workspace: ref, On: on}, nil)
		return nil
	}
}

// histRenew renews the lease before it runs out, as long as History shows.
func (m *Model) histRenew(h *histState) tea.Cmd {
	if h.archived {
		return nil
	}
	h.watchGen++
	gen := h.watchGen
	return m.after(api.WatchRenewSeconds*time.Second, func(time.Time) tea.Msg { return histWatchMsg{h, gen} })
}

// loadLog asks for the first page again (a scope, a repo, the refs
// moved: as many commits as are shown, up to histMax), or with page the
// next one. The load in flight is cancelled: its answer would be dropped.
func (m *Model) loadLog(h *histState, page bool) tea.Cmd {
	if h.cancel != nil {
		h.cancel()
	}
	h.gen++
	h.loading = true
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	q := api.WorkspaceHistoryParams{Workspace: h.ref, Repo: h.repo, Scope: h.scope, Limit: histPage}
	if page {
		q.Cursor = h.data.NextCursor
	} else if n := len(h.data.Commits); n > histPage && h.loaded {
		q.Limit = min(n, histMax)
	}
	gen, ref, repo, wt := h.gen, h.ref, h.repo, !page && !h.archived
	return func() tea.Msg {
		defer cancel()
		var res []api.RepoHistory
		if err := m.callCancelling(ctx, api.MWorkspaceHistory, q, &res); err != nil {
			if ctx.Err() != nil {
				return nil // replaced by a newer load
			}
			return histMsg{h: h, gen: gen, err: err.Error(), page: page}
		}
		out := histMsg{h: h, gen: gen, res: res, page: page}
		if wt {
			// The uncommitted changes, for the working tree's row; a
			// workspace whose diff cannot be had has none.
			var diffs []workspace.RepoDiff
			if m.callCancelling(ctx, api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: ref, Scope: api.DiffUncommitted, Repo: repo}, &diffs) == nil {
				out.wt = uncommittedSize(diffs, repo)
			}
		}
		return out
	}
}

// uncommittedSize is the size of the uncommitted changes of repo (the
// first repo when "").
func uncommittedSize(diffs []workspace.RepoDiff, repo string) *histWT {
	for _, d := range diffs {
		if repo != "" && d.Repo != repo {
			continue
		}
		wt := &histWT{files: len(d.Files)}
		for _, s := range d.Numstat {
			wt.add += s.Added
			wt.del += s.Deleted
		}
		return wt
	}
	return nil
}

// callCancelling is call for a read a newer one replaces: when ctx ends
// first, a connection that can (api.Client) tells the daemon to stop the
// request too, its git processes included; any other only stops waiting.
func (m *Model) callCancelling(ctx context.Context, method string, params, result any) error {
	m.connMu.Lock()
	c := m.conn
	m.connMu.Unlock()
	if c == nil {
		return fmt.Errorf("not connected")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if cc, ok := c.(interface {
		CallCancelling(context.Context, string, any, any) error
	}); ok {
		return cc.CallCancelling(ctx, method, params, result)
	}
	return c.Call(ctx, method, params, result)
}

// applyHistory takes a page in; the selection stays on its commit where
// it still is, else goes to the newest commit.
func (m *Model) applyHistory(msg histMsg) tea.Cmd {
	h := m.hist
	h.loading, h.cancel = false, nil
	if msg.err != "" {
		if len(h.data.Commits) > 0 { // a page or a reload: what shows stays
			return flash("history: "+msg.err, true)
		}
		h.err, h.loaded = msg.err, true
		return nil
	}
	var rh *api.RepoHistory
	for i := range msg.res {
		if h.repo == "" || msg.res[i].Repo == h.repo {
			rh = &msg.res[i]
			break
		}
	}
	if rh == nil {
		h.err, h.loaded = "no git repo here: no history", true
		return nil
	}
	h.err = ""
	if msg.page {
		h.data.Commits = append(h.data.Commits, rh.Commits...)
		h.data.NextCursor = rh.NextCursor
		return nil
	}
	if h.repo == "" {
		h.repo = rh.Repo
	}
	h.data, h.loaded, h.wt = *rh, true, msg.wt
	if h.data.Error != "" {
		h.err = h.data.Error
	}
	if !h.has(h.sel) {
		h.sel = h.firstKey()
		return m.histSelected()
	}
	return nil
}

// histFilesOf asks for a commit's files once.
func (m *Model) histFilesOf(sha string) tea.Cmd {
	h := m.hist
	if h == nil || h.asked[sha] || h.files[sha] != nil {
		return nil
	}
	h.asked[sha] = true
	ref, repo := h.ref, h.repo
	return func() tea.Msg {
		var diffs []workspace.RepoDiff
		err := m.call(api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: ref, Scope: api.DiffCommit, Commit: sha, Repo: repo}, &diffs)
		fs := &histFiles{}
		switch {
		case err != nil:
			fs.err = err.Error()
		case len(diffs) > 0:
			d := diffs[0]
			stats := map[string]workspace.FileStat{}
			for _, s := range d.Numstat {
				stats[s.Path] = s
			}
			for _, p := range d.Files {
				s := stats[p]
				fs.files = append(fs.files, histFile{path: p, add: s.Added, del: s.Deleted})
				fs.add += s.Added
				fs.del += s.Deleted
			}
			if d.Error != "" {
				fs.err = d.Error
			}
		}
		return histFilesMsg{h: h, repo: repo, sha: sha, files: fs}
	}
}

// histSelected follows a new selection: a commit's files are asked for
// once it settles; a patch asked for another row gives way to the card.
func (m *Model) histSelected() tea.Cmd {
	h := m.hist
	if h.pane != nil && h.pane.key != h.sel {
		h.pane, h.scroll = nil, 0
	}
	if c, ok := h.selectedCommit(); ok && h.files[c.SHA] == nil && !h.asked[c.SHA] {
		sel := h.sel
		return m.after(histSettle, func(time.Time) tea.Msg { return histSettleMsg{h, sel} })
	}
	return nil
}

// histOnEvent reloads once the refs of the workspace moved (the lease's
// workspace.changed {"refs"}), or after a resync; a burst is one reload.
func (m *Model) histOnEvent(e api.Event) tea.Cmd {
	h := m.hist
	switch e.Type {
	case bus.Resync:
	case bus.WorkspaceChanged:
		if e.WorkspaceID != h.wsID || !eventHas(e.Data, "refs") {
			return nil
		}
	default:
		return nil
	}
	if h.queued {
		return nil
	}
	h.queued = true
	return m.after(gitSettle, func(time.Time) tea.Msg { return histReloadMsg{h: h} })
}

// eventHas reports whether an event's data is an object with key.
func eventHas(data any, key string) bool {
	v, ok := decodeData[map[string]json.RawMessage](data)
	if !ok {
		return false
	}
	_, has := v[key]
	return has
}

// histFollowFile is ]/[ with History open: History follows the repo of the
// diff's current file.
func (m *Model) histFollowFile() tea.Cmd {
	h := m.hist
	i := m.currentFile()
	if h == nil || i < 0 || m.diffFiles[i].repo == h.repo {
		return nil
	}
	h.repo = m.diffFiles[i].repo
	h.data, h.loaded, h.err, h.wt = api.RepoHistory{}, false, "", nil
	h.sel, h.open, h.pane, h.scroll, h.narrowPatch = "", "", nil, 0, false
	h.files, h.asked = map[string]*histFiles{}, map[string]bool{}
	return m.loadLog(h, false)
}

// ---- rows and selection ----

func (h *histState) rows() []histRow {
	var out []histRow
	if h.wt != nil && h.wt.files > 0 {
		out = append(out, histRow{kind: hrWorkTree})
	}
	d := h.data
	if !h.loaded || d.State == workspace.LogStateEmpty {
		return out
	}
	if d.Note != "" {
		out = append(out, histRow{kind: hrNote, text: d.Note})
	}
	branch := h.scope == api.HistoryBranch
	if branch && len(d.Commits) == 0 && d.Note == "" && d.Error == "" {
		out = append(out, histRow{kind: hrNote, text: "nothing committed since " + cmp.Or(d.Base, "its base") + " · s shows more"})
	}
	for i, c := range d.Commits {
		kind := hrCommit
		if !branch && d.MergeBase != "" && c.SHA == d.MergeBase {
			kind = hrMergeBase
		}
		out = append(out, histRow{kind: kind, c: i})
		if fs := h.files[c.SHA]; h.open == c.SHA && fs != nil {
			for j := range fs.files {
				out = append(out, histRow{kind: hrFile, c: i, f: j})
			}
		}
	}
	if branch && d.MergeBase != "" && d.NextCursor == "" && d.State == workspace.LogStateOK {
		out = append(out, histRow{kind: hrMergeBase, c: -1})
	}
	n := len(d.Commits)
	switch {
	case d.NextCursor != "":
		out = append(out, histRow{kind: hrMore})
	case d.Shallow && n > 0 && len(d.Commits[n-1].Parents) == 0:
		out = append(out, histRow{kind: hrShallow}) // a shallow clone's last commit has no parent it knows
	}
	return out
}

// key names a row across reloads: its commit (and file), not its place.
func (h *histState) key(r histRow) string {
	switch r.kind {
	case hrWorkTree:
		return "wt"
	case hrCommit, hrMergeBase:
		if r.c < 0 {
			return ""
		}
		return "c:" + h.data.Commits[r.c].SHA
	case hrFile:
		return "f:" + h.data.Commits[r.c].SHA + ":" + h.files[h.data.Commits[r.c].SHA].files[r.f].path
	case hrMore:
		return "more"
	}
	return ""
}

func (h *histState) has(want string) bool {
	if want == "" {
		return false
	}
	for _, r := range h.rows() {
		if r.selectable() && h.key(r) == want {
			return true
		}
	}
	return false
}

// firstKey is where the selection starts: the newest commit.
func (h *histState) firstKey() string {
	first := ""
	for _, r := range h.rows() {
		if !r.selectable() {
			continue
		}
		if r.kind == hrCommit || r.kind == hrMergeBase {
			return h.key(r)
		}
		if first == "" {
			first = h.key(r)
		}
	}
	return first
}

// selected is the selected row.
func (h *histState) selected() (histRow, bool) {
	for _, r := range h.rows() {
		if r.selectable() && h.key(r) == h.sel {
			return r, true
		}
	}
	return histRow{}, false
}

// selectedCommit is the commit of the selected row (a file's too).
func (h *histState) selectedCommit() (api.HistoryCommit, bool) {
	r, ok := h.selected()
	if !ok || r.c < 0 || (r.kind != hrCommit && r.kind != hrMergeBase && r.kind != hrFile) {
		return api.HistoryCommit{}, false
	}
	return h.data.Commits[r.c], true
}

func (h *histState) move(by int) bool {
	k := nextKey(h.rows(), h.key, histRow.selectable, h.sel, by)
	if k == "" || k == h.sel {
		return false
	}
	h.sel = k
	return true
}

// ---- keys ----

// historyKey handles a key while History shows; false: the diff's own (]/[
// change the file, q and d leave the diff). Every other key stays here: t
// means the commit's turn, not the rail's.
func (m *Model) historyKey(key string) (tea.Cmd, bool) {
	h := m.hist
	switch key {
	case "]", "[", "q", "d":
		return nil, false
	case "h":
		return m.closeHistory(), true
	case "l": // the current file's Timeline takes the slot, and the lease
		return tea.Batch(m.dropHistory(false), m.openTimeline()), true
	case "esc":
		if h.narrowPatch {
			h.narrowPatch = false
			return nil, true
		}
		return m.closeHistory(), true
	case "j", "down", "k", "up":
		by := 1
		if key == "k" || key == "up" {
			by = -1
		}
		if h.narrowPatch {
			h.scroll = clamp(h.scroll+by, 0, m.histPaneMax())
			return nil, true
		}
		if h.move(by) {
			return m.histSelected(), true
		}
		return nil, true
	case "pgdown", "pgup":
		page := max(1, m.height-3)
		if key == "pgup" {
			page = -page
		}
		h.scroll = clamp(h.scroll+page, 0, m.histPaneMax())
		return nil, true
	case "enter":
		return m.histEnter(), true
	case "s":
		next := map[string]string{api.HistoryBranch: api.HistoryBase, api.HistoryBase: api.HistoryAll, api.HistoryAll: api.HistoryBranch}[h.scope]
		h.scope = next
		h.data.Commits, h.data.NextCursor, h.loaded = nil, "", false
		h.open, h.pane, h.scroll, h.narrowPatch = "", nil, 0, false
		return m.loadLog(h, false), true
	case "y":
		c, ok := h.selectedCommit()
		if !ok {
			return flash("pick a commit – y copies its hash", true), true
		}
		return tea.Batch(tea.SetClipboard(c.SHA), flash("copied "+c.SHA+" (OSC 52: the terminal may ask first)", false)), true
	case "o":
		return m.histRemote(), true
	case "c":
		return m.histVsBase(), true
	case "t":
		return m.histTurn(), true
	case "f":
		return m.histFetch(h), true
	}
	return nil, true
}

// histEnter opens what the selected row holds: a commit's files (again:
// closes them), a file's patch in the commit, the uncommitted changes, the
// next page.
func (m *Model) histEnter() tea.Cmd {
	h := m.hist
	r, ok := h.selected()
	if !ok {
		return nil
	}
	switch r.kind {
	case hrMore:
		if h.loading {
			return nil
		}
		return m.loadLog(h, true)
	case hrCommit, hrMergeBase:
		c := h.data.Commits[r.c]
		if h.open == c.SHA {
			h.open = ""
			return nil
		}
		h.open = c.SHA
		return m.histFilesOf(c.SHA)
	case hrFile:
		c := h.data.Commits[r.c]
		f := h.files[c.SHA].files[r.f]
		q := api.WorkspaceDiffParams{Workspace: h.ref, Scope: api.DiffCommit, Commit: c.SHA, Repo: h.repo, Path: f.path, Patch: true}
		return m.histPatch(q, &histPane{key: h.sel, head: histCardHead(c, h, m.now()),
			what: "commit " + shortSHA(c.SHA) + " · " + f.path})
	case hrWorkTree:
		q := api.WorkspaceDiffParams{Workspace: h.ref, Scope: api.DiffUncommitted, Repo: h.repo, Patch: true}
		return m.histPatch(q, &histPane{key: h.sel, head: []string{sBold.Render("■ working tree  uncommitted changes of " + cmp.Or(h.data.Branch, "HEAD"))},
			what: "working tree"})
	}
	return nil
}

// histPatch asks for a patch and shows it at the right once it comes.
func (m *Model) histPatch(q api.WorkspaceDiffParams, p *histPane) tea.Cmd {
	h := m.hist
	h.paneGen++
	gen := h.paneGen
	return func() tea.Msg {
		lines, err := sidePatch(m, q)
		if err != nil {
			return histPaneMsg{h: h, gen: gen, err: err.Error()}
		}
		p.lines = lines
		return histPaneMsg{h: h, gen: gen, pane: p}
	}
}

// sidePatch asks for a diff and renders it as the side panels' patch
// lines: History and the Timeline load their patch the same way, only the
// message that carries it back differs.
func sidePatch(m *Model, q api.WorkspaceDiffParams) ([]string, error) {
	var diffs []workspace.RepoDiff
	if err := m.call(api.MWorkspaceDiff, q, &diffs); err != nil {
		return nil, err
	}
	return patchLines(diffs), nil
}

// patchLines are renderDiff's lines without its repo heads: History names
// what it compares above them.
func patchLines(diffs []workspace.RepoDiff) []string {
	var out []string
	for _, d := range diffs {
		if d.Error != "" {
			out = append(out, sErr.Render("! "+d.Error))
			continue
		}
		if len(d.Files) == 0 {
			continue
		}
		lines, _ := renderDiff([]workspace.RepoDiff{d}, turnNames{}, "")
		out = append(out, lines[1:]...)
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	if len(out) == 0 {
		out = []string{sDim.Render("no changes")}
	}
	return out
}

// histVsBase is c: the commit against the merge-base with the base, all
// the branch did up to it; an incoming commit against the branch's
// merge-base, what the base gained up to it.
func (m *Model) histVsBase() tea.Cmd {
	h := m.hist
	c, ok := h.selectedCommit()
	if !ok {
		return flash("pick a commit – c compares it with the base", true)
	}
	base := h.data.Base
	if base == "" {
		return flash("this branch has no base to compare with", true)
	}
	q := api.WorkspaceDiffParams{Workspace: h.ref, Scope: api.DiffCommit, Commit: c.SHA, Against: api.AgainstBase, Repo: h.repo, Patch: true}
	what := "against the merge-base with " + base
	if c.Incoming && h.data.MergeBase != "" {
		q.Against = h.data.MergeBase
		what = "against the merge-base " + shortSHA(h.data.MergeBase) + ": what " + base + " gained up to it"
	}
	head := []string{sBold.Render(fmt.Sprintf("■ commit %s  %s", shortSHA(c.SHA), what)), sDim.Render(c.Subject)}
	return m.histPatch(q, &histPane{key: h.sel, head: head, what: "commit " + shortSHA(c.SHA) + " vs " + base})
}

// histRemote is o: the commit's page on the forge of the repo's origin.
func (m *Model) histRemote() tea.Cmd {
	h := m.hist
	c, ok := h.selectedCommit()
	if !ok {
		return flash("pick a commit – o opens it on the remote", true)
	}
	if h.data.CommitURL == "" {
		return flash("no web page for "+shortSHA(c.SHA)+": the repo has no origin on a forge sulky knows", false)
	}
	url := h.data.CommitURL + c.SHA
	if m.exec == nil { // no terminal to hand a browser from: say where
		return flash(url, false)
	}
	return func() tea.Msg {
		opener := "xdg-open"
		if runtime.GOOS == "darwin" {
			opener = "open"
		}
		if err := exec.Command(opener, url).Run(); err != nil {
			return flashMsg{"could not open " + url + ": " + err.Error(), true}
		}
		return flashMsg{"opened " + url, false}
	}
}

// histTurn is t: the turn of the session that made the commit (goToTurn).
func (m *Model) histTurn() tea.Cmd {
	h := m.hist
	c, ok := h.selectedCommit()
	if !ok {
		return flash("pick a commit – t goes to the turn that made it", true)
	}
	if c.Attribution == nil {
		return flash(shortSHA(c.SHA)+" names no sulky session (no Sulky-Session trailer)", true)
	}
	return m.goToTurn(c.Attribution)
}

// goToTurn is t in History and the Timeline: the workspace of the session
// a, in the Inbox (its pane shows the session's transcript), or an archived
// one's read-only pane; the side panel closes. The pane cannot scroll to a
// turn; the flash names it.
func (m *Model) goToTurn(a *api.Attribution) tea.Cmd {
	if a.Unknown {
		return flash("session "+shortID(a.Session)+" is not known here (another machine's, or purged)", true)
	}
	title := cmp.Or(a.WorkspaceTitle, a.WorkspaceRef)
	turn := "its session"
	if a.Turn > 0 {
		turn = fmt.Sprintf("turn %d", a.Turn)
		if a.Seq == 0 {
			turn += " (still running)"
		}
	}
	if a.Archived {
		project, _, _ := strings.Cut(a.WorkspaceRef, "/")
		closing := m.closeSidePanel()
		return tea.Batch(closing, m.openArchived(project, a.Workspace), flash(title+" is archived: its runs are here · "+turn, false))
	}
	it, ok := m.itemByRef(a.WorkspaceRef)
	if !ok {
		return flash(title+" is not on the board", true)
	}
	text := title + " · " + turn
	if it.session == nil || it.session.ID != a.Session {
		text += " of an earlier run"
	}
	closing := m.closeSidePanel()
	m.view = viewOverview
	m.selectRef = a.WorkspaceRef
	m.rebuild()
	return tea.Batch(closing, m.afterSelection(), flash(text, false))
}

// ---- drawing: the graph ----

// laneCell is one lane of one line of the graph: its glyph and the filler
// cell after it; bold where HEAD's line runs.
type laneCell struct {
	glyph, fill string
	bold        bool
}

func blankCells(lanes int) []laneCell {
	out := make([]laneCell, lanes)
	for i := range out {
		out[i] = laneCell{glyph: " ", fill: " "}
	}
	return out
}

// graphTop is a commit's node line: the node, the lines that pass it, and
// the lines of other children that join the node from above (╯ ╰).
func graphTop(g workspace.GraphRow, node string, lanes int) []laneCell {
	cells := blankCells(lanes)
	pass, ends := map[int]bool{}, map[int]bool{}
	lo, hi := g.Lane, g.Lane
	for _, e := range g.Edges {
		switch e.Kind {
		case "pass":
			pass[e.From] = true
		case "merge":
			if e.From != g.Lane {
				ends[e.From] = true
				lo, hi = min(lo, e.From), max(hi, e.From)
			}
		}
	}
	for c := range cells {
		switch {
		case c == g.Lane:
			cells[c].glyph = node
		case ends[c] && c > g.Lane:
			cells[c].glyph = "╯"
		case ends[c]:
			cells[c].glyph = "╰"
		case c > lo && c < hi && pass[c]:
			cells[c].glyph = "┼"
		case c > lo && c < hi:
			cells[c].glyph = "─"
		case pass[c]:
			cells[c].glyph = "│"
		}
		if c >= lo && c < hi {
			cells[c].fill = "─"
		}
	}
	return cells
}

// graphBelow is the line under a commit's node: the lines that go on down,
// and the node's lines to parents in other columns (├─╮ to a merge's
// second parent, ├─╯ into a line already there).
func graphBelow(g workspace.GraphRow, lanes int) []laneCell {
	cells := blankCells(lanes)
	down, pass, ends := map[int]bool{}, map[int]bool{}, map[int]bool{}
	lo, hi := g.Lane, g.Lane
	for _, e := range g.Edges {
		switch e.Kind {
		case "pass":
			pass[e.To], down[e.To] = true, true
		case "fork":
			down[e.To] = true
			if e.To != g.Lane {
				ends[e.To] = true
				lo, hi = min(lo, e.To), max(hi, e.To)
			}
		}
	}
	for c := range cells {
		left, right := lo < c, hi > c
		switch {
		case c == g.Lane && !left && !right:
			if down[c] {
				cells[c].glyph = "│"
			}
		case c == g.Lane:
			cells[c].glyph = map[[3]bool]string{
				{true, true, true}: "┼", {true, false, true}: "├", {true, true, false}: "┤",
				{false, true, true}: "┴", {false, false, true}: "╰", {false, true, false}: "╯",
			}[[3]bool{down[c], left, right}]
		case ends[c] && pass[c] && c < g.Lane:
			cells[c].glyph = "├"
		case ends[c] && pass[c]:
			cells[c].glyph = "┤"
		case ends[c] && c > g.Lane:
			cells[c].glyph = "╮"
		case ends[c]:
			cells[c].glyph = "╭"
		case c > lo && c < hi && pass[c]:
			cells[c].glyph = "┼"
		case c > lo && c < hi:
			cells[c].glyph = "─"
		case down[c]:
			cells[c].glyph = "│"
		}
		if c >= lo && c < hi {
			cells[c].fill = "─"
		}
	}
	return cells
}

// drawCells renders a line of the graph: HEAD's lane bold, the rest dim.
func drawCells(cells []laneCell) string {
	var b strings.Builder
	for _, c := range cells {
		s := c.glyph + c.fill
		switch {
		case strings.TrimSpace(s) == "":
			b.WriteString(s)
		case c.bold:
			b.WriteString(sBold.Render(s))
		default:
			b.WriteString(sDim.Render(s))
		}
	}
	return b.String()
}

// histGraph is the list's graph, two lines per commit (the node line and
// the one below), with HEAD's line marked: it starts at the commit with
// the head chip and follows first parents until the base's history.
type histGraph struct {
	lanes      int
	top, below [][]laneCell
	tipLane    int
}

func newHistGraph(h *histState) histGraph {
	d := h.data
	lanes := 1
	for _, c := range d.Commits {
		lanes = max(lanes, c.Graph.Lanes)
	}
	lanes = min(lanes, histLanes)
	g := histGraph{lanes: lanes, top: make([][]laneCell, len(d.Commits)), below: make([][]laneCell, len(d.Commits))}
	head := -1
	tip := -1
	for i, c := range d.Commits {
		for _, r := range c.Refs {
			if r.Kind == workspace.RefHead && tip < 0 {
				tip = i
			}
		}
	}
	if tip < 0 && h.scope == api.HistoryBranch && len(d.Commits) > 0 {
		tip = 0
	}
	if tip >= 0 {
		g.tipLane = d.Commits[tip].Graph.Lane
	}
	// deferred[i]: row i's node line draws the join of the line from row
	// i-1 (from, to); joinHead[i]: that line is HEAD's.
	deferred, joinHead := map[int][2]int{}, map[int]bool{}
	for i, c := range d.Commits {
		if i == tip {
			head = c.Graph.Lane
		}
		node := "●"
		if c.Incoming {
			node = "○"
		}
		top := graphTop(c.Graph, node, lanes)
		if j, ok := deferred[i]; ok {
			addJoin(top, j[0], j[1], joinHead[i])
		}
		onHead := head >= 0 && c.Graph.Lane == head
		if head >= 0 && head < lanes && (head != c.Graph.Lane || !c.OnBase) {
			top[head].bold = true
		}
		next := head
		if onHead {
			next = -1
			if !c.OnBase {
				for _, e := range c.Graph.Edges {
					if e.Kind == "fork" {
						next = e.To
						break
					}
				}
			}
		}
		below := graphBelow(c.Graph, lanes)
		if from, to, ok := joinsLine(c.Graph); ok && i+1 < len(d.Commits) {
			// The node's line runs straight down and joins the line it
			// meets on the next commit's node line (├╶╯ on the
			// merge-base), as long as nothing there is in its way.
			nc := d.Commits[i+1]
			nextTop := graphTop(nc.Graph, "●", lanes)
			if canJoin(nextTop, from, to) {
				deferred[i+1] = [2]int{from, to}
				below = graphBelow(withoutFork(c.Graph, from, to), lanes)
				if onHead && next == to {
					next = from
					joinHead[i+1] = true
				}
			}
		}
		if next >= 0 && next < lanes {
			below[next].bold = true
		}
		g.top[i], g.below[i] = top, below
		head = next
		if j, ok := deferred[i+1]; ok && joinHead[i+1] {
			head = j[1]
		}
	}
	return g
}

// joinsLine reports a row's fork that ends in a line already there (the
// target column has a line passing the row) while nothing else goes on
// down in the node's column: the line could as well run straight down
// and join on the next row.
func joinsLine(g workspace.GraphRow) (from, to int, ok bool) {
	to = -1
	for _, e := range g.Edges {
		switch {
		case e.Kind == "fork" && e.To != g.Lane:
			if to >= 0 {
				return 0, 0, false
			}
			to = e.To
		case e.To == g.Lane && (e.Kind == "fork" || e.Kind == "pass"):
			return 0, 0, false
		}
	}
	if to < 0 || !slices.ContainsFunc(g.Edges, func(e workspace.GraphEdge) bool { return e.Kind == "pass" && e.To == to }) {
		return 0, 0, false
	}
	return g.Lane, to, true
}

// withoutFork is g with its fork from column from to column to turned
// into a line that runs on down in column from.
func withoutFork(g workspace.GraphRow, from, to int) workspace.GraphRow {
	edges := make([]workspace.GraphEdge, 0, len(g.Edges))
	for _, e := range g.Edges {
		if e.Kind == "fork" && e.To == to {
			e.To = from
		}
		edges = append(edges, e)
	}
	g.Edges = edges
	return g
}

// canJoin reports whether a node line has room for a line coming down in
// column from to turn into column to: from is free, to holds a line or
// the node, and the cells between hold nothing but passing lines.
func canJoin(cells []laneCell, from, to int) bool {
	if from < 0 || to < 0 || from >= len(cells) || to >= len(cells) || cells[from].glyph != " " {
		return false
	}
	lo, hi := min(from, to), max(from, to)
	for c := lo; c <= hi; c++ {
		if c < hi && cells[c].fill != " " {
			return false
		}
		if c != from && c != to && cells[c].glyph != " " && cells[c].glyph != "│" {
			return false
		}
	}
	return cells[to].glyph != " " && cells[to].glyph != "─"
}

// addJoin draws on a node line a line that comes down in column from and
// turns into column to (checked with canJoin): ╯ or ╰ where it turns, ├
// or ┤ where it meets a line, the node left as it is.
func addJoin(cells []laneCell, from, to int, bold bool) {
	lo, hi := min(from, to), max(from, to)
	for c := lo; c <= hi; c++ {
		switch {
		case c == from && from > to:
			cells[c].glyph = "╯"
		case c == from:
			cells[c].glyph = "╰"
		case c == to && cells[c].glyph == "│" && from > to:
			cells[c].glyph = "├"
		case c == to && cells[c].glyph == "│":
			cells[c].glyph = "┤"
		case c == to:
		case cells[c].glyph == "│":
			cells[c].glyph = "┼"
		default:
			cells[c].glyph = "─"
		}
		if c < hi {
			cells[c].fill = "─"
		}
		if bold && c != to {
			cells[c].bold = true
		}
	}
}

func (g histGraph) width() int { return 2 * g.lanes }

// at is a line of cells with one glyph at lane (bold or dim).
func (g histGraph) at(lane int, glyph string, bold bool) []laneCell {
	cells := blankCells(g.lanes)
	if lane >= 0 && lane < g.lanes {
		cells[lane] = laneCell{glyph: glyph, fill: " ", bold: bold}
	}
	return cells
}

// continuing is the lines that go on below commit i, drawn with glyph
// (┊ before the next page).
func (g histGraph) continuing(i int, glyph string) []laneCell {
	cells := blankCells(g.lanes)
	for c, x := range g.below[i] {
		if x.glyph != " " {
			cells[c] = laneCell{glyph: glyph, fill: " "}
		}
	}
	return cells
}

// ---- drawing: the side column ----

// histHead is History's head: the branch, where it stands against its
// upstream and base, who landed what the base gained, the scope.
func (m *Model) histHead(h *histState, w int, narrow bool) []string {
	d := h.data
	branch := d.Branch
	switch {
	case !h.loaded && branch == "":
		branch = h.title
	case d.State == workspace.LogStateDetached:
		short := ""
		if len(d.Commits) > 0 {
			short = shortSHA(d.Commits[0].SHA)
		}
		branch = strings.TrimSpace("detached at " + short)
	}
	where := histPosition(d)
	if !h.loaded {
		where = ""
	}
	closes := sDim.Render("h closes")
	var out []string
	if narrow {
		left := sBold.Render("History") + sDim.Render(" · "+strings.Join(nonEmpty(branch, where), " · "))
		out = append(out, spread(left, closes, w))
	} else {
		out = append(out, spread(sBold.Render("History")+sDim.Render(" · "+branch), closes, w))
		if where != "" {
			out = append(out, sDim.Render(truncate(where, w)))
		}
		if len(d.LandedBy) > 0 && d.Base != "" {
			var names []string
			for _, a := range d.LandedBy {
				names = append(names, cmp.Or(a.WorkspaceTitle, a.WorkspaceRef))
			}
			out = append(out, sDim.Render(truncate("landed on "+d.Base+" by "+andList(names), w)))
		}
	}
	for _, hint := range m.histHints(h, w) {
		out = append(out, sDim.Render(hint))
	}
	if d.State == workspace.LogStateEmpty {
		return out // nothing to scope
	}
	var seg []string
	for _, s := range []struct{ scope, label string }{{api.HistoryBranch, "Branch"}, {api.HistoryBase, "base"}, {api.HistoryAll, "All"}} {
		if s.scope == h.scope {
			seg = append(seg, sSel.Render(" "+s.label+" "))
		} else {
			seg = append(seg, sDim.Render(" "+s.label+" "))
		}
	}
	out = append(out, truncate(strings.Join(seg, " ")+sDim.Render("  s scope"), w))
	return out
}

// histHints are the forge's word that a fetch is worth it, one dim line
// each: "origin/main moved · 3 new commits" (the base's tip there is newer
// than the local origin/main) and "origin/<branch> has 2 new commits" (an
// open pull request's branch has commits the local one lacks); without a
// count "origin/main moved" and "has new commits". They come from the
// workspace's repo facts, not from git, and are empty without a forge
// token and after a fetch. Within w cells the branch line gives its ref
// way with "…"; the count is never cut.
func (m *Model) histHints(h *histState, w int) []string {
	r, ok := m.histRepo(h)
	if !ok {
		return nil
	}
	var out []string
	if r.OriginMoved && r.Base != "" {
		line := "origin/" + r.Base + " moved"
		if c := newCommits(r.OriginNew); c != "" {
			line += " · " + c
		}
		out = append(out, truncate(line, w))
	}
	if r.BranchMoved && r.Branch != "" {
		has := " has new commits"
		if c := newCommits(r.BranchNew); c != "" {
			has = " has " + c
		}
		if room := w - lipgloss.Width(has); room >= 2 {
			out = append(out, truncate("origin/"+r.Branch, room)+has)
		} else {
			out = append(out, truncate("origin/"+r.Branch+has, w))
		}
	}
	return out
}

// histRepo is the repo History shows, as the workspace's facts name it;
// an archived workspace has none.
func (m *Model) histRepo(h *histState) (store.WorkspaceRepo, bool) {
	if h.archived {
		return store.WorkspaceRepo{}, false
	}
	it, ok := m.itemByRef(h.ref)
	if !ok {
		return store.WorkspaceRepo{}, false
	}
	for _, r := range it.ws.Repos {
		if r.RepoID == h.repo {
			return r, true
		}
	}
	return store.WorkspaceRepo{}, false
}

// histFetch is f: fetch the workspace's project. The footer offers it
// only while a hint is up; it does no harm without one.
func (m *Model) histFetch(h *histState) tea.Cmd {
	it, ok := m.itemByRef(h.ref)
	if !ok {
		return nil
	}
	return m.fetchProject(it.projectID, it.project)
}

// histPosition: "origin ↑1 ↓0 · main ↑3 ↓1", "no upstream · HEAD is not
// on a branch".
func histPosition(d api.RepoHistory) string {
	up := "no upstream"
	if d.AheadUpstream != nil && d.BehindUpstream != nil {
		remote, _, _ := strings.Cut(d.Upstream, "/")
		up = fmt.Sprintf("%s ↑%d ↓%d", cmp.Or(remote, d.Upstream), *d.AheadUpstream, *d.BehindUpstream)
	}
	switch {
	case d.State == workspace.LogStateDetached:
		return up + " · HEAD is not on a branch"
	case d.State == workspace.LogStateEmpty:
		return up + " · no commits yet"
	case d.Base != "":
		return up + fmt.Sprintf(" · %s ↑%d ↓%d", d.Base, d.AheadBase, d.BehindBase)
	}
	return up
}

func nonEmpty(ss ...string) []string {
	var out []string
	for _, s := range ss {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// spread puts right at the right edge of a line w wide, after left.
func spread(left, right string, w int) string {
	gap := w - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return truncate(left, max(0, w-lipgloss.Width(right)-1)) + " " + right
	}
	return left + strings.Repeat(" ", gap) + right
}

// histChips are a commit's ref chips as text: "HEAD #57", "origin",
// "v1.4".
func histChips(c api.HistoryCommit, pr int) string {
	var out []string
	for _, r := range c.Refs {
		switch r.Kind {
		case workspace.RefHead:
			s := "HEAD"
			if pr > 0 {
				s += fmt.Sprintf(" #%d", pr)
			}
			out = append([]string{s}, out...)
		case workspace.RefUpstream:
			remote, _, _ := strings.Cut(r.Name, "/")
			out = append(out, remote)
		default:
			out = append(out, r.Name)
		}
	}
	return strings.Join(out, " ")
}

// histBadge is "·Round tax per order·Claude": the workspace and agent of
// the session that made the commit; "" for a commit no known session made.
func histBadge(c api.HistoryCommit) string {
	a := c.Attribution
	if a == nil || a.Unknown {
		return ""
	}
	s := "·" + cmp.Or(a.WorkspaceTitle, a.WorkspaceRef)
	if a.Harness != "" {
		s += "·" + accountName(a.Harness)
	}
	return s
}

// histRowLines draws the rows w wide; the selected row's lines are from
// selFrom up to selTo.
func (m *Model) histRowLines(h *histState, w int, narrow bool) (out []string, selFrom, selTo int) {
	g := newHistGraph(h)
	gw := g.width()
	tw := max(1, w-gw)
	now := m.now()
	rows := h.rows()
	selFrom, selTo = -1, -1
	sel := func(text string) string { return histSel(text, tw, true) }
	stat := func(add, del int) (plain, styled string) {
		var p, s []string
		if add > 0 || del == 0 {
			p, s = append(p, fmt.Sprintf("+%d", add)), append(s, sOK.Render(fmt.Sprintf("+%d", add)))
		}
		if del > 0 {
			p, s = append(p, fmt.Sprintf("−%d", del)), append(s, sErr.Render(fmt.Sprintf("−%d", del)))
		}
		return strings.Join(p, " "), strings.Join(s, " ")
	}
	for ri, r := range rows {
		isSel := r.selectable() && h.key(r) == h.sel
		start := len(out)
		switch r.kind {
		case hrWorkTree:
			p, s := stat(h.wt.add, h.wt.del)
			name := "Working tree · " + plural(h.wt.files, "file")
			gr := drawCells(g.at(g.tipLane, "◌", true))
			if isSel {
				out = append(out, gr+sel(padRight(truncate(name, tw-len([]rune(p))-1), tw-len([]rune(p)))+p))
			} else {
				out = append(out, gr+padRight(truncate(name, tw-len([]rune(p))-1), tw-len([]rune(p)))+s)
			}
		case hrCommit, hrMergeBase:
			if r.c < 0 { // Branch scope: where the branch left its base
				last := len(h.data.Commits) - 1
				lane := 0
				if last >= 0 {
					lane = h.data.Commits[last].Graph.Lane
				}
				out = append(out, drawCells(g.at(lane, "│", true))+sDim.Render(truncate("merge-base "+h.data.Base+" · "+shortSHA(h.data.MergeBase), tw)))
				break
			}
			c := h.data.Commits[r.c]
			if r.kind == hrMergeBase {
				top := g.top[r.c]
				lane := c.Graph.Lane
				if lane < g.lanes {
					// The branch's line ends here: drawn as it came in, a
					// line that joins it from the right meets it at ├╶.
					top = append([]laneCell(nil), top...)
					top[lane].bold = r.c > 0 && g.below[r.c-1][lane].bold
					top[lane].glyph = "│"
					if top[lane].fill == "─" {
						top[lane].glyph, top[lane].fill = "├", "╶"
					} else if lane > 0 && top[lane-1].fill == "─" {
						top[lane].glyph = "┤"
					}
				}
				text := "merge-base " + h.data.Base + " · " + shortSHA(c.SHA)
				if isSel {
					out = append(out, drawCells(top)+sel(text))
				} else {
					out = append(out, drawCells(top)+sDim.Render(truncate(text, tw)))
				}
				break
			}
			below := g.below[r.c]
			if next := ri + 1; next < len(rows) && ((rows[next].kind == hrMergeBase && rows[next].c < 0) || rows[next].kind == hrShallow) &&
				c.Graph.Lane < g.lanes && below[c.Graph.Lane].glyph == " " {
				// On to the merge-base the Branch scope leaves out, or to
				// where the shallow clone ends.
				below = append([]laneCell(nil), below...)
				below[c.Graph.Lane] = laneCell{glyph: "│", fill: " ", bold: true}
			}
			age := ago(c.Time, now)
			badge, chips := histBadge(c), histChips(c, h.data.PR)
			if narrow {
				out = append(out, drawCells(g.top[r.c])+histWideText(c.Subject, badge, c.Author, chips, age, tw, isSel))
				break
			}
			out = append(out, twoLineRow(drawCells(g.top[r.c]), drawCells(below), c.Subject, age, cmp.Or(badge, c.Author), badge != "", chips, tw, isSel)...)
		case hrFile:
			c := h.data.Commits[r.c]
			f := h.files[c.SHA].files[r.f]
			p, s := stat(f.add, f.del)
			nw := max(1, tw-2-len([]rune(p))-1)
			name := padRight(truncateLeft(f.path, nw), tw-2-len([]rune(p)))
			if isSel {
				out = append(out, drawCells(g.below[r.c])+"  "+histSel(name+p, tw-2, true))
			} else {
				out = append(out, drawCells(g.below[r.c])+"  "+name+s)
			}
		case hrMore:
			cells := g.at(0, "┊", false)
			if n := len(h.data.Commits); n > 0 {
				cells = g.continuing(n-1, "┊")
			}
			text := "Load " + fmt.Sprint(histPage) + " more · enter"
			if h.loading {
				text = "loading…"
			}
			if isSel {
				out = append(out, drawCells(cells)+sel(text))
			} else {
				out = append(out, drawCells(cells)+sDim.Render(truncate(text, tw)))
			}
		case hrShallow:
			last := h.data.Commits[len(h.data.Commits)-1]
			out = append(out, drawCells(g.at(last.Graph.Lane, "┴", true))+sDim.Render(truncate("shallow clone · ends at "+shortSHA(last.SHA), tw)))
		case hrNote:
			out = append(out, sDim.Render(truncate(r.text, w)))
		}
		if isSel {
			selFrom, selTo = start, len(out)
		}
	}
	return out, selFrom, selTo
}

// twoLineRow is a commit (or a Timeline's edit) in two lines tw wide
// after the graph's cells top and below: the subject and its age, then who
// made it (the session's badge in the accent, else dim) and the chips.
func twoLineRow(top, below, subject, age, who string, accent bool, chips string, tw int, sel bool) []string {
	room := max(1, tw-lipgloss.Width(age)-1)
	l1 := padRight(truncate(subject, room), room) + " "
	room2 := tw
	if chips != "" {
		room2 = max(1, tw-lipgloss.Width(chips)-1)
	}
	who = truncate(who, room2)
	gap := strings.Repeat(" ", max(0, tw-lipgloss.Width(who)-lipgloss.Width(chips)))
	if sel {
		return []string{top + histSel(l1+age, tw, true), below + histSel(who+gap+chips, tw, false)}
	}
	whoS := sDim.Render(who)
	if accent {
		whoS = sAccent.Render(who)
	}
	return []string{top + l1 + sDim.Render(age), below + whoS + gap + sBold.Render(chips)}
}

// histSel is a selected row's text w wide in reverse video; without
// colours (NO_COLOR) "> " marks its first line instead. The rows pad
// between their left part and the age or chips at the right edge, so the
// marker takes its room from that padding: cutting the end would cut the
// age and turn HEAD into "H…".
func histSel(text string, w int, first bool) string {
	if noColor() {
		lead := "  "
		if first {
			lead = "> "
		}
		if over := lipgloss.Width(text) - (w - 2); over > 0 {
			text = squeezeGap(text, over)
		}
		return lead + padRight(truncate(text, max(0, w-2)), max(0, w-2))
	}
	return sSel.Render(padRight(truncate(text, w), w))
}

// squeezeGap removes n spaces from text's longest run of spaces, keeping
// at least one; it leaves text alone when no run is long enough.
func squeezeGap(text string, n int) string {
	r := []rune(text)
	best, bestLen := -1, 0
	for i := 0; i < len(r); {
		if r[i] != ' ' {
			i++
			continue
		}
		j := i
		for j < len(r) && r[j] == ' ' {
			j++
		}
		if j-i > bestLen {
			best, bestLen = i, j-i
		}
		i = j
	}
	if best < 0 || bestLen <= n {
		return text
	}
	return string(r[:best]) + string(r[best+n:])
}

// histWideText is a commit's one line below 100 columns: the subject, who
// made it, its chips, its age at the right edge (board 109 D).
func histWideText(subject, badge, author, chips, age string, w int, sel bool) string {
	const badgeW, chipsW = 28, 12
	ageW := max(4, lipgloss.Width(age)+1)
	subW := min(34, w-badgeW-chipsW-ageW-2)
	bw := badgeW
	if subW < 12 { // too narrow for who made it
		bw, subW = 0, min(34, w-chipsW-ageW-1)
	}
	subW = max(1, subW)
	who := cmp.Or(badge, author)
	txt := padRight(truncate(subject, subW), subW)
	var parts []string
	if bw > 0 {
		parts = append(parts, padRight(truncate(who, bw), bw))
	}
	parts = append(parts, padRight(truncate(chips, chipsW), chipsW))
	used := subW + 1 + lipgloss.Width(strings.Join(parts, " "))
	right := fmt.Sprintf("%*s", max(0, w-used), age)
	if sel {
		return histSel(txt+" "+strings.Join(parts, " ")+right, w, true)
	}
	whoS := ""
	if bw > 0 {
		if badge != "" {
			whoS = sAccent.Render(parts[0]) + " "
		} else {
			whoS = sDim.Render(parts[0]) + " "
		}
	}
	return txt + " " + whoS + sBold.Render(parts[len(parts)-1]) + sDim.Render(right)
}

// histBody is History below its head: the rows, scrolled so the selected
// one shows, or a state in words.
func (m *Model) histBody(h *histState, w, height int, narrow bool) []string {
	switch {
	case h.err != "" && len(h.data.Commits) == 0:
		return []string{sErr.Render(truncate("! "+h.err, w))}
	case !h.loaded:
		return []string{sDim.Render("loading…")}
	case h.data.State == workspace.LogStateEmpty:
		out, _, _ := m.histRowLines(h, w, narrow)
		return append(out, "", sDim.Render("no commits yet"))
	}
	lines, from, to := m.histRowLines(h, w, narrow)
	if h.err != "" {
		lines = append([]string{sErr.Render(truncate("! "+h.err, w))}, lines...)
		from, to = from+1, to+1
	}
	if height > 0 && to > height {
		top := min(to-height, from)
		lines = lines[top:]
	}
	return lines
}

// histSide is the side column with History: the file list on top (a third
// of the height at most), a blank line, then History.
func (m *Model) histSide(w, height int) []string {
	var side []string
	if len(m.diffFiles) > 0 {
		files := m.diffSidebar(w, max(2, height/3))
		if len(files) > max(2, height/3) {
			files = files[:max(2, height/3)]
		}
		side = append(files, "")
	}
	head := m.histHead(m.hist, w, false)
	side = append(side, head...)
	return append(side, m.histBody(m.hist, w, height-len(side), false)...)
}

// histNarrow is History over the whole width (below 100 columns), or the
// patch it shows over it.
func (m *Model) histNarrow(w, height int) []string {
	h := m.hist
	if h.narrowPatch && h.pane != nil {
		lines := m.histPaneLines(w)
		top := clamp(h.scroll, 0, max(0, len(lines)-height))
		return lines[top:min(len(lines), top+height)]
	}
	head := m.histHead(h, w, true)
	return append(head, m.histBody(h, w, height-len(head), true)...)
}

// ---- drawing: the right side ----

// histCardHead is a commit's first lines: id and subject, then who made it
// when, in which turn.
func histCardHead(c api.HistoryCommit, h *histState, now time.Time) []string {
	head := fmt.Sprintf("■ commit %s  %s", shortSHA(c.SHA), c.Subject)
	if c.Incoming {
		head = fmt.Sprintf("■ commit %s  on %s, not in this branch", shortSHA(c.SHA), cmp.Or(h.data.Base, "the base"))
	}
	return []string{sBold.Render(head), sDim.Render(histMeta(c, h.session, now))}
}

// histMeta: "Round tax per order · Claude Code · 12m ago · turn 7 of this
// run" (session: the workspace's newest), or the author and the age.
func histMeta(c api.HistoryCommit, session string, now time.Time) string {
	age := ago(c.Time, now) + " ago"
	a := c.Attribution
	switch {
	case a == nil:
		return c.Author + " · " + age
	case a.Unknown:
		return c.Author + " · " + age + " · session " + shortID(a.Session) + ", not known here"
	}
	parts := nonEmpty(cmp.Or(a.WorkspaceTitle, a.WorkspaceRef), agentName(a.Harness), age)
	if a.Turn > 0 {
		t := fmt.Sprintf("turn %d", a.Turn)
		if a.Session == session && a.Session != "" {
			t += " of this run"
		}
		parts = append(parts, t)
	}
	return strings.Join(parts, " · ")
}

// histCard is the selected row's card: a commit's head, its trailers, the
// size of its change and what enter does.
func (m *Model) histCard(h *histState) []string {
	r, ok := h.selected()
	if !ok {
		return nil
	}
	now := m.now()
	switch r.kind {
	case hrWorkTree:
		return []string{sBold.Render("■ working tree  " + plural(h.wt.files, "file") + fmt.Sprintf(" · +%d −%d", h.wt.add, h.wt.del)),
			sDim.Render("uncommitted changes of " + cmp.Or(h.data.Branch, "HEAD")), "", sDim.Render("enter shows them here")}
	case hrMore:
		return []string{sDim.Render("enter loads the next " + fmt.Sprint(histPage) + " commits")}
	}
	if r.c < 0 {
		return nil
	}
	c := h.data.Commits[r.c]
	out := histCardHead(c, h, now)
	trailer := ""
	if a := c.Attribution; a != nil {
		trailer = "Sulky-Session: " + shortID(a.Session)
		if a.Turn > 0 {
			trailer += fmt.Sprintf(" · Sulky-Turn: %d", a.Turn)
		}
	}
	size := "enter opens its files, then enter on a file shows its patch here"
	if fs := h.files[c.SHA]; fs != nil {
		switch {
		case fs.err != "":
			size = "files: " + fs.err
		default:
			size = fmt.Sprintf("%s · +%d −%d", plural(len(fs.files), "file"), fs.add, fs.del)
			if !c.Incoming {
				size += " · enter opens them, then enter on a file shows its patch here"
			}
		}
	}
	if c.Incoming {
		out = append(out[:1], c.Subject, "", out[1])
		if trailer != "" {
			out = append(out, sDim.Render(trailer))
		}
		return append(out, "", sDim.Render(size), "", sDim.Render("enter on the commit opens its files; c compares it with the base"))
	}
	if r.kind == hrMergeBase {
		out = append(out, sDim.Render("where "+cmp.Or(h.data.Branch, "HEAD")+" left "+h.data.Base))
	}
	if trailer != "" {
		out = append(out, sDim.Render(trailer))
	}
	return append(out, "", sDim.Render(size))
}

// histPaneLines is what the right side shows: the patch asked for the
// selected row, else its card.
func (m *Model) histPaneLines(w int) []string {
	h := m.hist
	var lines []string
	if p := h.pane; p != nil && p.key == h.sel {
		lines = append(append(append(lines, p.head...), ""), p.lines...)
	} else {
		lines = m.histCard(h)
	}
	for i, l := range lines {
		lines[i] = truncate(l, w)
	}
	return lines
}

// histPaneMax is the farthest the right side scrolls.
func (m *Model) histPaneMax() int {
	return max(0, len(m.histPaneLines(m.width))-max(1, m.height-3)) // under the header, the title and above the footer
}

// histWhere is the title's words while History shows.
func (m *Model) histWhere(h int) string {
	hs := m.hist
	scope := ""
	if hs.scope != api.HistoryBranch {
		scope = " · " + hs.scope
	}
	if p := hs.pane; p != nil && p.key == hs.sel {
		n := len(m.histPaneLines(m.width))
		return fmt.Sprintf("%s · lines %d–%d of %d", p.what, hs.scroll+1, min(n, hs.scroll+h), n)
	}
	if r, ok := hs.selected(); ok {
		switch {
		case r.kind == hrWorkTree:
			return "history" + scope + " · working tree"
		case r.c >= 0 && r.kind != hrMore:
			c := hs.data.Commits[r.c]
			s := "history" + scope + " · commit " + shortSHA(c.SHA)
			if c.Incoming {
				s += ", incoming from " + hs.data.Base
			}
			return s
		}
	}
	return "history" + scope
}

func shortSHA(sha string) string { return sha[:min(7, len(sha))] }

// shortID is the start of a session id, as the card names it.
func shortID(id string) string { return id[:min(13, len(id))] }
