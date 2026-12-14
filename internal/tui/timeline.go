package tui

import (
	"cmp"
	"context"
	"fmt"
	"path"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/workspace"
)

// The Timeline (l in the diff view, board 109 E) shows the diff's current
// file's own history in the side column under the file list, in History's
// place (they share the slot; h and l switch, the same key again closes):
// the commits of the workspace branch that changed it (renames followed)
// mixed by time with the turns of the workspace's sessions that edited it,
// the uncommitted state on top. enter shows the entry's diff against the
// one before it at the right. It reads workspace.file_history, holds the
// workspace.watch lease like History and reloads when the refs move or a
// turn is recorded; ]/[ change the file and it follows.

const tlPage = 50 // commits per page

type ftRowKind int

const (
	trWorkTree ftRowKind = iota // the uncommitted state of the file
	trEntry                     // a commit or an edit, two lines
	trMore                      // the next page: enter loads it
	trNote                      // a line of text
)

type ftRow struct {
	kind ftRowKind
	i    int // the entry
	text string
}

func (r ftRow) selectable() bool { return r.kind != trNote }

// tlState is the Timeline while it shows.
type tlState struct {
	ref, wsID, title string
	session          string // the workspace's newest session: its turns are "of this run"
	repo, path       string // the file, as the diff names it
	archived         bool

	data    api.FileHistory
	loaded  bool
	loading bool
	err     string
	gen     int
	cancel  context.CancelFunc
	wt      *histWT // the file's uncommitted change; nil: none

	sel         string
	pane        *histPane
	paneGen     int
	scroll      int
	narrowPatch bool

	queued   bool
	watchGen int
}

type tlMsg struct {
	t    *tlState
	gen  int
	res  api.FileHistory
	err  string
	page bool
	wt   *histWT
}

type tlPaneMsg struct {
	t    *tlState
	gen  int
	pane *histPane
	err  string
}

type tlWatchMsg struct {
	t   *tlState
	gen int
}

type tlReloadMsg struct{ t *tlState }

func (m *Model) updateTimeline(msg tea.Msg) (tea.Cmd, bool) {
	t := m.tl
	switch msg := msg.(type) {
	case tlMsg:
		if t != nil && msg.t == t && msg.gen == t.gen {
			return m.applyTimeline(msg), true
		}
		return nil, true
	case tlPaneMsg:
		if t == nil || msg.t != t || msg.gen != t.paneGen {
			return nil, true
		}
		if msg.err != "" {
			return flash(msg.err, true), true
		}
		t.pane, t.scroll = msg.pane, 0
		t.narrowPatch = m.width < 100
		return nil, true
	case tlWatchMsg:
		if t != nil && msg.t == t && msg.gen == t.watchGen && !t.archived {
			return tea.Batch(m.histWatch(t.ref, true), m.tlRenew(t)), true
		}
		return nil, true
	case tlReloadMsg:
		if t == nil || msg.t != t {
			return nil, true
		}
		t.queued = false
		return m.loadTimeline(t, false), true
	}
	return nil, false
}

// ---- opening, loading, closing ----

// openTimeline is l in the diff view: the Timeline of the current file.
func (m *Model) openTimeline() tea.Cmd {
	ref := m.diffRef
	if ref == "" {
		return flash("this diff names no workspace: no timeline to show", true)
	}
	i := m.currentFile()
	if i < 0 {
		if len(m.diffFiles) == 0 {
			return flash("this diff lists no file: no timeline to show", true)
		}
		i = 0
	}
	m.diffCur = i // the file list marks the file the Timeline is of
	f := m.diffFiles[i]
	t := &tlState{ref: ref, wsID: ref, title: ref, repo: f.repo, path: f.path}
	if it, ok := m.itemByRef(ref); ok {
		t.wsID, t.title, t.archived = it.ws.ID, wsTitle(it.ws), it.ws.ArchivedAt != 0 || it.archived
		if it.session != nil {
			t.session = it.session.ID
		}
	} else if r := m.diffRail; r != nil {
		t.session = r.session
	}
	m.tl = t
	return tea.Batch(m.loadTimeline(t, false), m.histWatch(t.ref, !t.archived), m.tlRenew(t))
}

// closeTimeline hides the Timeline and gives its lease back.
func (m *Model) closeTimeline() tea.Cmd { return m.dropTimeline(true) }

// dropTimeline hides the Timeline; release false keeps the lease for
// History, which takes the slot.
func (m *Model) dropTimeline(release bool) tea.Cmd {
	t := m.tl
	if t == nil {
		return nil
	}
	if t.cancel != nil {
		t.cancel()
	}
	m.tl = nil
	if t.archived || !release {
		return nil
	}
	return m.histWatch(t.ref, false)
}

// closeSidePanel closes whichever panel the side column shows.
func (m *Model) closeSidePanel() tea.Cmd {
	return tea.Batch(m.closeHistory(), m.closeTimeline())
}

func (m *Model) tlRenew(t *tlState) tea.Cmd {
	if t.archived {
		return nil
	}
	t.watchGen++
	gen := t.watchGen
	return m.after(api.WatchRenewSeconds*time.Second, func(time.Time) tea.Msg { return tlWatchMsg{t, gen} })
}

// loadTimeline asks for the first page again (the file changed, the refs
// moved, a turn ended: as many commits as are shown, up to histMax), or
// with page the next one; the load in flight is cancelled.
func (m *Model) loadTimeline(t *tlState, page bool) tea.Cmd {
	if t.cancel != nil {
		t.cancel()
	}
	t.gen++
	t.loading = true
	ctx, cancel := context.WithCancel(context.Background())
	t.cancel = cancel
	q := api.WorkspaceFileHistoryParams{Workspace: t.ref, Repo: t.repo, Path: t.path, Limit: tlPage}
	if page {
		q.Cursor = t.data.NextCursor
	} else if n := t.commits(); n > tlPage && t.loaded {
		q.Limit = min(n, histMax)
	}
	gen, ref, repo, file, wt := t.gen, t.ref, t.repo, t.path, !page && !t.archived
	return func() tea.Msg {
		defer cancel()
		var res api.FileHistory
		if err := m.callCancelling(ctx, api.MWorkspaceFileHistory, q, &res); err != nil {
			if ctx.Err() != nil {
				return nil // replaced by a newer load
			}
			return tlMsg{t: t, gen: gen, err: err.Error(), page: page}
		}
		out := tlMsg{t: t, gen: gen, res: res, page: page}
		if wt {
			var diffs []workspace.RepoDiff
			if m.callCancelling(ctx, api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: ref, Scope: api.DiffUncommitted, Repo: repo, Path: file}, &diffs) == nil {
				out.wt = uncommittedSize(diffs, repo)
			}
		}
		return out
	}
}

// commits counts the commits shown.
func (t *tlState) commits() int {
	n := 0
	for _, e := range t.data.Entries {
		if e.Kind == api.FileEntryCommit {
			n++
		}
	}
	return n
}

func (m *Model) applyTimeline(msg tlMsg) tea.Cmd {
	t := m.tl
	t.loading, t.cancel = false, nil
	if msg.err != "" {
		if len(t.data.Entries) > 0 { // a page or a reload: what shows stays
			return flash("timeline: "+msg.err, true)
		}
		t.err, t.loaded = msg.err, true
		return nil
	}
	if msg.page {
		t.data.Entries = append(t.data.Entries, msg.res.Entries...)
		t.data.NextCursor = msg.res.NextCursor
		return nil
	}
	t.data, t.loaded, t.wt, t.err = msg.res, true, msg.wt, msg.res.Error
	if !t.has(t.sel) {
		t.sel = t.firstKey()
	}
	if t.pane != nil && t.pane.key != t.sel {
		t.pane, t.scroll = nil, 0
	}
	return nil
}

// tlFollowFile is ]/[ with the Timeline open: it shows the new current
// file's, the load for the old one cancelled.
func (m *Model) tlFollowFile() tea.Cmd {
	t := m.tl
	i := m.currentFile()
	if t == nil || i < 0 {
		return nil
	}
	f := m.diffFiles[i]
	if f.repo == t.repo && f.path == t.path {
		return nil
	}
	t.repo, t.path = f.repo, f.path
	t.data, t.loaded, t.err, t.wt = api.FileHistory{}, false, "", nil
	t.sel, t.pane, t.scroll, t.narrowPatch = "", nil, 0, false
	return m.loadTimeline(t, false)
}

// tlOnEvent reloads once the refs moved (the lease's workspace.changed
// {"refs"}), a turn of the workspace was recorded (its edits now have
// their turn), or after a resync; a burst is one reload.
func (m *Model) tlOnEvent(e api.Event) tea.Cmd {
	t := m.tl
	switch e.Type {
	case bus.Resync:
	case bus.WorkspaceChanged:
		if e.WorkspaceID != t.wsID || !eventHas(e.Data, "refs") {
			return nil
		}
	case bus.SessionHistory:
		if e.WorkspaceID != t.wsID {
			return nil
		}
	default:
		return nil
	}
	if t.queued {
		return nil
	}
	t.queued = true
	return m.after(gitSettle, func(time.Time) tea.Msg { return tlReloadMsg{t: t} })
}

// ---- rows and selection ----

func (t *tlState) rows() []ftRow {
	var out []ftRow
	if t.wt != nil && t.wt.files > 0 {
		out = append(out, ftRow{kind: trWorkTree})
	}
	if !t.loaded {
		return out
	}
	if t.data.Note != "" {
		out = append(out, ftRow{kind: trNote, text: t.data.Note})
	}
	for i := range t.data.Entries {
		out = append(out, ftRow{kind: trEntry, i: i})
	}
	if t.data.NextCursor != "" {
		out = append(out, ftRow{kind: trMore})
	}
	return out
}

// key names a row across reloads.
func (t *tlState) key(r ftRow) string {
	switch r.kind {
	case trWorkTree:
		return "wt"
	case trMore:
		return "more"
	case trEntry:
		e := t.data.Entries[r.i]
		if e.Kind == api.FileEntryCommit {
			return "c:" + e.SHA
		}
		if a := e.Attribution; a != nil {
			return fmt.Sprintf("e:%s:%d:%s", a.Session, a.Turn, e.Path)
		}
		return fmt.Sprintf("e:%d:%s", e.Time, e.Path)
	}
	return ""
}

func (t *tlState) has(want string) bool {
	if want == "" {
		return false
	}
	for _, r := range t.rows() {
		if r.selectable() && t.key(r) == want {
			return true
		}
	}
	return false
}

// firstKey is where the selection starts: the newest entry.
func (t *tlState) firstKey() string {
	first := ""
	for _, r := range t.rows() {
		if !r.selectable() {
			continue
		}
		if r.kind == trEntry {
			return t.key(r)
		}
		if first == "" {
			first = t.key(r)
		}
	}
	return first
}

func (t *tlState) selected() (ftRow, bool) {
	for _, r := range t.rows() {
		if r.selectable() && t.key(r) == t.sel {
			return r, true
		}
	}
	return ftRow{}, false
}

// selectedEntry is the selected commit or edit.
func (t *tlState) selectedEntry() (api.FileHistoryEntry, bool) {
	r, ok := t.selected()
	if !ok || r.kind != trEntry {
		return api.FileHistoryEntry{}, false
	}
	return t.data.Entries[r.i], true
}

func (t *tlState) move(by int) bool {
	var keys []string
	at := -1
	for _, r := range t.rows() {
		if r.selectable() {
			if t.key(r) == t.sel {
				at = len(keys)
			}
			keys = append(keys, t.key(r))
		}
	}
	if len(keys) == 0 {
		return false
	}
	next := clamp(at+by, 0, len(keys)-1)
	if at < 0 {
		next = 0
	}
	if keys[next] == t.sel {
		return false
	}
	t.sel = keys[next]
	if t.pane != nil && t.pane.key != t.sel {
		t.pane, t.scroll = nil, 0
	}
	return true
}

// ---- keys ----

// timelineKey handles a key while the Timeline shows; false: the diff's
// own (]/[ change the file, q and d leave the diff).
func (m *Model) timelineKey(key string) (tea.Cmd, bool) {
	t := m.tl
	switch key {
	case "]", "[", "q", "d":
		return nil, false
	case "l":
		return m.closeTimeline(), true
	case "h": // History takes the slot, and the lease
		return tea.Batch(m.dropTimeline(false), m.openHistory()), true
	case "esc":
		if t.narrowPatch {
			t.narrowPatch = false
			return nil, true
		}
		return m.closeTimeline(), true
	case "j", "down", "k", "up":
		by := 1
		if key == "k" || key == "up" {
			by = -1
		}
		if t.narrowPatch {
			t.scroll = clamp(t.scroll+by, 0, m.tlPaneMax())
			return nil, true
		}
		t.move(by)
		return nil, true
	case "pgdown", "pgup":
		page := max(1, m.height-3)
		if key == "pgup" {
			page = -page
		}
		t.scroll = clamp(t.scroll+page, 0, m.tlPaneMax())
		return nil, true
	case "enter":
		return m.tlEnter(), true
	case "y":
		e, ok := t.selectedEntry()
		if !ok || e.Kind != api.FileEntryCommit {
			return flash("pick a commit – y copies its hash", true), true
		}
		return tea.Batch(tea.SetClipboard(e.SHA), flash("copied "+e.SHA+" (OSC 52: the terminal may ask first)", false)), true
	case "t":
		e, ok := t.selectedEntry()
		switch {
		case !ok:
			return flash("pick a commit or an edit – t goes to its turn", true), true
		case e.Attribution == nil:
			return flash(shortSHA(e.SHA)+" names no sulky session (no Sulky-Session trailer)", true), true
		}
		return m.goToTurn(e.Attribution), true
	}
	return nil, true
}

// tlEnter shows the selected entry's diff against the one before it: a
// commit against its parent, an edit's turn against the state before the
// turn, the uncommitted state against the last commit; on the last row,
// the next page.
func (m *Model) tlEnter() tea.Cmd {
	t := m.tl
	r, ok := t.selected()
	if !ok {
		return nil
	}
	where := "timeline · " + t.path
	switch r.kind {
	case trMore:
		if t.loading {
			return nil
		}
		return m.loadTimeline(t, true)
	case trWorkTree:
		q := api.WorkspaceDiffParams{Workspace: t.ref, Scope: api.DiffUncommitted, Repo: t.repo, Path: t.path, Patch: true}
		return m.tlPatch(q, &histPane{key: t.sel, head: []string{sBold.Render("■ uncommitted · " + path.Base(t.path)), sDim.Render("against the last commit · " + t.path)},
			what: where + " · uncommitted against the last commit"})
	case trEntry:
		e := t.data.Entries[r.i]
		if e.Kind == api.FileEntryCommit {
			q := api.WorkspaceDiffParams{Workspace: t.ref, Scope: api.DiffCommit, Commit: e.SHA, Repo: t.repo, Path: e.Path, Patch: true}
			head := tlCommitHead(e, t.session, m.now())
			against := "against its parent · " + e.Path
			if e.OldPath != "" {
				against += ", renamed from " + e.OldPath
			}
			return m.tlPatch(q, &histPane{key: t.sel, head: append(head, sDim.Render(against)), what: where + " · commit " + shortSHA(e.SHA) + " against its parent"})
		}
		a := e.Attribution
		if a == nil || a.Seq == 0 {
			return flash(tlEditTitle(e)+" is still running: its diff comes when the turn ends", false)
		}
		q := api.WorkspaceDiffParams{Workspace: t.ref, Scope: api.DiffTurn, Turn: a.Seq, Session: a.Session, Repo: t.repo, Path: e.Path, Patch: true}
		return m.tlPatch(q, &histPane{key: t.sel, head: []string{sBold.Render(tlEditHead(e)), sDim.Render("against the previous entry · " + e.Path)},
			what: where + fmt.Sprintf(" · turn %d against the previous entry", a.Turn)})
	}
	return nil
}

func (m *Model) tlPatch(q api.WorkspaceDiffParams, p *histPane) tea.Cmd {
	t := m.tl
	t.paneGen++
	gen := t.paneGen
	return func() tea.Msg {
		var diffs []workspace.RepoDiff
		if err := m.call(api.MWorkspaceDiff, q, &diffs); err != nil {
			return tlPaneMsg{t: t, gen: gen, err: err.Error()}
		}
		p.lines = patchLines(diffs)
		return tlPaneMsg{t: t, gen: gen, pane: p}
	}
}

// ---- words ----

// tlEditTitle: "Edited in turn 7".
func tlEditTitle(e api.FileHistoryEntry) string {
	if a := e.Attribution; a != nil && a.Turn > 0 {
		return fmt.Sprintf("Edited in turn %d", a.Turn)
	}
	return "Edited in a turn"
}

// tlEditHead: "■ turn 4 · Edited in turn 4 · Round tax per order · Claude".
func tlEditHead(e api.FileHistoryEntry) string {
	a := e.Attribution
	if a == nil {
		return "■ " + tlEditTitle(e)
	}
	return "■ " + strings.Join(nonEmpty(fmt.Sprintf("turn %d", a.Turn), tlEditTitle(e), cmp.Or(a.WorkspaceTitle, a.WorkspaceRef), accountName(a.Harness)), " · ")
}

// tlBadge is "·Round tax per order·Claude" for an entry a known session
// made.
func tlBadge(a *api.Attribution) string {
	return histBadge(api.HistoryCommit{Attribution: a})
}

// tlCommit is an entry as History's commit, for its card's words.
func tlCommit(e api.FileHistoryEntry) api.HistoryCommit {
	return api.HistoryCommit{LogCommit: workspace.LogCommit{SHA: e.SHA, Subject: e.Subject, Author: e.Author, Time: e.Time}, Attribution: e.Attribution}
}

// tlCommitHead is a commit's first lines, as History's card has them.
func tlCommitHead(e api.FileHistoryEntry, session string, now time.Time) []string {
	return []string{sBold.Render(fmt.Sprintf("■ commit %s  %s", shortSHA(e.SHA), e.Subject)), sDim.Render(histMeta(tlCommit(e), session, now))}
}

// ---- drawing ----

func (m *Model) tlHead(t *tlState, w int) []string {
	return []string{spread(sBold.Render("Timeline")+sDim.Render(" · "+t.path), sDim.Render("l closes"), w)}
}

// tlRowLines draws the rows w wide: a commit (●) or an edit (□) in two
// lines, or one below 100 columns; the selected row's lines are from
// selFrom up to selTo.
func (m *Model) tlRowLines(t *tlState, w int, narrow bool) (out []string, selFrom, selTo int) {
	const gw = 2
	tw := max(1, w-gw)
	now := m.now()
	selFrom, selTo = -1, -1
	n := len(t.data.Entries)
	for _, r := range t.rows() {
		isSel := r.selectable() && t.key(r) == t.sel
		start := len(out)
		switch r.kind {
		case trWorkTree:
			stat := fmt.Sprintf("+%d −%d", t.wt.add, t.wt.del)
			styled := sOK.Render(fmt.Sprintf("+%d", t.wt.add)) + " " + sErr.Render(fmt.Sprintf("−%d", t.wt.del))
			sw := lipgloss.Width(stat)
			name := padRight(truncate("Uncommitted · "+path.Base(t.path), max(1, tw-sw-1)), tw-sw)
			if isSel {
				out = append(out, sBold.Render("◌")+" "+histSel(name+stat, tw, true))
			} else {
				out = append(out, sBold.Render("◌")+" "+name+styled)
			}
		case trEntry:
			e := t.data.Entries[r.i]
			glyph, subject, who, badge, chips := sBold.Render("●")+" ", e.Subject, e.Author, tlBadge(e.Attribution), ""
			if e.Kind == api.FileEntryCommit {
				chips = shortSHA(e.SHA)
				if e.OldPath != "" {
					who += " · was " + e.OldPath
				}
			} else {
				glyph, subject, who = sDim.Render("□")+" ", tlEditTitle(e), ""
			}
			age := ago(e.Time, now)
			if narrow {
				out = append(out, glyph+histWideText(subject, badge, who, chips, age, tw, isSel))
				break
			}
			below := sBold.Render("│") + " "
			if r.i == n-1 && t.data.NextCursor == "" {
				below = "  " // the file's first entry: its line ends here
			}
			out = append(out, twoLineRow(glyph, below, subject, age, cmp.Or(badge, who), badge != "", chips, tw, isSel)...)
		case trMore:
			text := "Load " + fmt.Sprint(tlPage) + " more · enter"
			if t.loading {
				text = "loading…"
			}
			if isSel {
				out = append(out, sDim.Render("┊")+" "+histSel(text, tw, true))
			} else {
				out = append(out, sDim.Render("┊ "+truncate(text, tw)))
			}
		case trNote:
			out = append(out, sDim.Render(truncate(r.text, w)))
		}
		if isSel {
			selFrom, selTo = start, len(out)
		}
	}
	return out, selFrom, selTo
}

// tlBody is the Timeline below its head: the rows, scrolled so the
// selected one shows, or a state in words.
func (m *Model) tlBody(t *tlState, w, height int, narrow bool) []string {
	switch {
	case t.err != "" && len(t.data.Entries) == 0 && t.wt == nil:
		return []string{sErr.Render(truncate("! "+t.err, w))}
	case !t.loaded:
		return []string{sDim.Render("loading…")}
	}
	lines, from, to := m.tlRowLines(t, w, narrow)
	if t.err != "" {
		lines = append([]string{sErr.Render(truncate("! "+t.err, w))}, lines...)
		from, to = from+1, to+1
	}
	if len(t.data.Entries) == 0 && t.data.Note == "" && t.err == "" {
		lines = append(lines, "", sDim.Render("no history yet"))
	}
	if height > 0 && to > height {
		top := min(to-height, from)
		lines = lines[top:]
	}
	return lines
}

// tlSide is the side column with the Timeline: the file list on top (a
// third of the height at most), a blank line, then the Timeline.
func (m *Model) tlSide(w, height int) []string {
	var side []string
	if len(m.diffFiles) > 0 {
		files := m.diffSidebar(w, max(2, height/3))
		if len(files) > max(2, height/3) {
			files = files[:max(2, height/3)]
		}
		side = append(files, "")
	}
	side = append(side, m.tlHead(m.tl, w)...)
	return append(side, m.tlBody(m.tl, w, height-len(side), false)...)
}

// tlNarrow is the Timeline over the whole width (below 100 columns), or
// the patch it shows over it.
func (m *Model) tlNarrow(w, height int) []string {
	t := m.tl
	if t.narrowPatch && t.pane != nil {
		lines := m.tlPaneLines(w)
		top := clamp(t.scroll, 0, max(0, len(lines)-height))
		return lines[top:min(len(lines), top+height)]
	}
	head := m.tlHead(t, w)
	return append(head, m.tlBody(t, w, height-len(head), true)...)
}

// tlCard is the selected row's card at the right.
func (m *Model) tlCard(t *tlState) []string {
	r, ok := t.selected()
	if !ok {
		return nil
	}
	now := m.now()
	switch r.kind {
	case trWorkTree:
		return []string{sBold.Render(fmt.Sprintf("■ uncommitted · %s · +%d −%d", path.Base(t.path), t.wt.add, t.wt.del)),
			sDim.Render("changed since the last commit"), "", sDim.Render("enter shows the change here")}
	case trMore:
		return []string{sDim.Render("enter loads the next " + fmt.Sprint(tlPage) + " commits")}
	case trNote:
		return nil
	}
	e := t.data.Entries[r.i]
	if e.Kind == api.FileEntryCommit {
		out := tlCommitHead(e, t.session, now)
		if a := e.Attribution; a != nil {
			trailer := "Sulky-Session: " + shortID(a.Session)
			if a.Turn > 0 {
				trailer += fmt.Sprintf(" · Sulky-Turn: %d", a.Turn)
			}
			out = append(out, sDim.Render(trailer))
		}
		if e.OldPath != "" {
			out = append(out, sDim.Render("renamed from "+e.OldPath))
		}
		return append(out, "", sDim.Render("enter shows its diff against the previous entry here"))
	}
	out := []string{sBold.Render(tlEditHead(e))}
	meta := []string{ago(e.Time, now) + " ago"}
	if a := e.Attribution; a != nil {
		meta = append(meta, agentName(a.Harness))
		switch {
		case a.Seq == 0:
			meta = append(meta, "still running")
		case a.Session == t.session && a.Session != "":
			meta = append(meta, "this run")
		}
		out = append(out, sDim.Render(strings.Join(nonEmpty(meta...), " · ")), sDim.Render("Sulky-Session: "+shortID(a.Session)))
		if a.Seq == 0 {
			return append(out, "", sDim.Render("its diff comes when the turn ends"))
		}
	}
	return append(out, "", sDim.Render("enter shows what the turn did to the file here"))
}

// tlPaneLines is what the right side shows: the diff asked for the
// selected row, else its card.
func (m *Model) tlPaneLines(w int) []string {
	t := m.tl
	var lines []string
	if p := t.pane; p != nil && p.key == t.sel {
		lines = append(append(append(lines, p.head...), ""), p.lines...)
	} else {
		lines = m.tlCard(t)
	}
	for i, l := range lines {
		lines[i] = truncate(l, w)
	}
	return lines
}

func (m *Model) tlPaneMax() int {
	return max(0, len(m.tlPaneLines(m.width))-max(1, m.height-3))
}

// tlWhere is the title's words while the Timeline shows.
func (m *Model) tlWhere() string {
	t := m.tl
	where := "timeline · " + t.path
	if p := t.pane; p != nil && p.key == t.sel {
		return p.what
	}
	r, ok := t.selected()
	switch {
	case !ok:
	case r.kind == trWorkTree:
		where += " · uncommitted"
	case r.kind == trEntry:
		e := t.data.Entries[r.i]
		if e.Kind == api.FileEntryCommit {
			where += " · commit " + shortSHA(e.SHA)
		} else if a := e.Attribution; a != nil {
			where += fmt.Sprintf(" · turn %d", a.Turn)
		}
	}
	return where
}
