package tui

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// Activity shows workspace turns and commits on a shared time axis so the
// reader can see what happened across projects.

// actRange is the window Activity shows, ending now.
type actRange int

const (
	actHour actRange = iota
	act4Hours
	actToday
	actRanges // how many there are, for t's cycle
)

var actRangeWords = [actRanges]string{"last hour", "last 4 hours", "today"}

// from is the range's start in unix ms.
func (r actRange) from(now time.Time) int64 {
	switch r {
	case actHour:
		return now.Add(-time.Hour).UnixMilli()
	case act4Hours:
		return now.Add(-4 * time.Hour).UnixMilli()
	}
	y, mo, d := now.Date()
	return time.Date(y, mo, d, 0, 0, 0, 0, now.Location()).UnixMilli()
}

// actTurn is a turn on a lane: a session's busy spans merged.
type actTurn struct {
	session  string
	from, to int64
}

// actEvent is what ←/→ step through: a turn or a commit.
type actEvent struct {
	at     int64
	turn   int // index into the tape's turns; -1: a commit
	commit workspace.CommitInfo
}

func (e actEvent) isCommit() bool { return e.turn < 0 }

// actKey names an event across reloads: by its time and what it is (a
// turn's session, a commit's sha), so two commits in one second stay
// apart.
type actKey struct {
	at     int64
	commit bool
	mark   string
}

// actTape is a lane's turns and commits, as the lane draws them (the
// app's ActivityTape).
type actTape struct {
	project string
	lane    api.ActivityLane
	turns   []actTurn
	events  []actEvent
	// live is the span the session is in now, drawn in its state's
	// colour; nil when the lane's last span ended before the range did.
	live *store.StateSpan
}

// actBusy are the states in which a turn runs; the time between turns
// (waiting for you, an error, a limit) stays empty.
var actBusy = map[string]bool{attention.Running: true, attention.Starting: true, attention.NeedsApproval: true,
	attention.Stalled: true, attention.External: true}

// newTape builds a lane's tape; to is the end of the range its answer
// covered.
func newTape(project string, l api.ActivityLane, to int64) actTape {
	t := actTape{project: project, lane: l}
	spans := slices.Clone(l.Spans)
	slices.SortStableFunc(spans, func(a, b store.StateSpan) int { return cmp.Compare(a.From, b.From) })
	for _, s := range spans {
		if !actBusy[s.State] {
			continue
		}
		if n := len(t.turns); n > 0 && t.turns[n-1].session == s.Session && s.From-t.turns[n-1].to <= 1000 {
			t.turns[n-1].to = max(t.turns[n-1].to, s.To)
			continue
		}
		t.turns = append(t.turns, actTurn{session: s.Session, from: s.From, to: s.To})
	}
	for i, tr := range t.turns {
		t.events = append(t.events, actEvent{at: tr.from, turn: i})
	}
	for _, c := range l.Commits {
		t.events = append(t.events, actEvent{at: c.Time, turn: -1, commit: c})
	}
	slices.SortStableFunc(t.events, func(a, b actEvent) int {
		if c := cmp.Compare(a.at, b.at); c != 0 {
			return c
		}
		return cmp.Compare(boolInt(a.isCommit()), boolInt(b.isCommit())) // a turn before the commit it made
	})
	if !l.Archived && len(spans) > 0 {
		last := spans[0]
		for _, s := range spans[1:] {
			if s.To >= last.To {
				last = s
			}
		}
		if last.To >= to-1000 {
			t.live = &last
		}
	}
	return t
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// id names the lane: its workspace's id (its ref where that is missing).
func (t actTape) id() string { return cmp.Or(t.lane.WorkspaceID, t.lane.Workspace) }

// happened: a turn or a commit in the range. A workspace that only sat
// there has no lane across every project.
func (t actTape) happened() bool { return len(t.events) > 0 }

func (t actTape) key(e actEvent) actKey {
	if e.isCommit() {
		return actKey{at: e.at, commit: true, mark: e.commit.SHA}
	}
	return actKey{at: e.at, mark: t.turns[e.turn].session}
}

// event is the event k names, if the tape still has it.
func (t actTape) event(k actKey) (actEvent, int, bool) {
	for i, e := range t.events {
		if t.key(e) == k {
			return e, i, true
		}
	}
	return actEvent{}, -1, false
}

// nearest is the event closest in time to at.
func (t actTape) nearest(at int64) (actEvent, bool) {
	if len(t.events) == 0 {
		return actEvent{}, false
	}
	best := t.events[0]
	for _, e := range t.events[1:] {
		if absInt(e.at-at) < absInt(best.at-at) {
			best = e
		}
	}
	return best, true
}

func absInt(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// commitsOf are the commits made during a turn, or up to a minute after
// it.
func (t actTape) commitsOf(tr actTurn) []workspace.CommitInfo {
	var out []workspace.CommitInfo
	for _, c := range t.lane.Commits {
		if c.Time >= tr.from && c.Time <= tr.to+60_000 {
			out = append(out, c)
		}
	}
	slices.SortStableFunc(out, func(a, b workspace.CommitInfo) int { return cmp.Compare(a.Time, b.Time) })
	return out
}

// actGroup is a project's lanes in the order they show; failure says why
// its activity could not be had (and nothing came before).
type actGroup struct {
	project string
	tapes   []actTape
	failure string
}

// actSel is the selected lane and, when it has any, its selected event.
type actSel struct {
	lane string
	ev   actKey
	has  bool
}

// actFetched is a session's transcript as far as Activity fetched it, and
// when (unix ms): a turn that runs on past that is fetched again.
type actFetched struct {
	session string
	entries []attention.Entry
	upTo    int64
}

// actStates numbers the activity states, so a load for a state the frame
// has since replaced is never applied to its successor.
var actStates atomic.Int64

// activityState is what the Activity view shows and has loaded.
type activityState struct {
	project string // "" every project

	id  int64
	rng actRange // the range asked for; line 1 says it
	// shownRng is the range of the answers shown, which the axis spans
	// until the answers for rng come.
	shownRng   actRange
	gen, shown int // the newest load asked for; the one shown
	loaded     bool
	from, to   int64 // the shown answers' window
	results    map[string]api.ProjectActivityResult
	groups     []actGroup
	quiet      []string
	sel        actSel
	fetched    map[string]actFetched // by session
	asking     map[string]bool       // sessions whose transcript is on its way
	reloadAt   time.Time             // a reload is due by then: events before it need none of their own
}

func newActivityState(project string) *activityState {
	return &activityState{project: project, id: actStates.Add(1), rng: act4Hours, shownRng: act4Hours,
		results: map[string]api.ProjectActivityResult{}, fetched: map[string]actFetched{}, asking: map[string]bool{}}
}

// rangeWord is the range in line 1: "last hour", "last 4 hours", "today".
func (a *activityState) rangeWord() string { return actRangeWords[a.rng] }

// activityMsg is a load's answer: every project's activity (load), or
// only transcripts of sessions whose turns the band shows.
type activityMsg struct {
	project string
	state   int64
	gen     int
	rng     actRange
	load    bool
	from    int64
	to      int64
	order   []string // the projects in the order they show
	results map[string]api.ProjectActivityResult
	errs    map[string]string
	rank    map[string]int // by workspace id: how urgent its state is now
	fetched []actFetched
}

// activityGroups orders the answers into groups: narrowed, every lane of
// the project; across every project, only lanes where something happened,
// a project without any left out (named in quiet, if its answer came) and
// one whose call failed saying why. Lanes go in the inbox's order: what
// needs you first, then what runs, then by the last thing that happened.
func activityGroups(order []string, results map[string]api.ProjectActivityResult, errs map[string]string, rank map[string]int, across bool) (groups []actGroup, quiet []string) {
	for _, p := range order {
		r, ok := results[p]
		if !ok {
			if e := errs[p]; e != "" {
				groups = append(groups, actGroup{project: p, failure: e})
			}
			continue
		}
		var tapes []actTape
		for _, l := range r.Lanes {
			t := newTape(p, l, r.To)
			if across && !t.happened() {
				continue
			}
			tapes = append(tapes, t)
		}
		if across && len(tapes) == 0 {
			quiet = append(quiet, p)
			continue
		}
		rankOf := func(t actTape) int {
			if t.lane.Archived {
				return 1000
			}
			if v, ok := rank[t.lane.WorkspaceID]; ok {
				return v
			}
			return 1000
		}
		last := func(t actTape) int64 {
			var v int64
			for _, s := range t.lane.Spans {
				v = max(v, s.To)
			}
			for _, c := range t.lane.Commits {
				v = max(v, c.Time)
			}
			return v
		}
		slices.SortStableFunc(tapes, func(x, y actTape) int {
			if c := cmp.Compare(rankOf(x), rankOf(y)); c != 0 {
				return c
			}
			if c := cmp.Compare(last(y), last(x)); c != 0 {
				return c
			}
			return cmp.Compare(x.lane.Workspace, y.lane.Workspace)
		})
		groups = append(groups, actGroup{project: p, tapes: tapes})
	}
	return groups, quiet
}

func flatTapes(groups []actGroup) []actTape {
	var out []actTape
	for _, g := range groups {
		out = append(out, g.tapes...)
	}
	return out
}

// pickSel keeps the selection where it still exists: the same event, else
// the nearest one on the same lane, else the lane. Without it: the newest
// event of the first lane that has one, else the first lane.
func pickSel(tapes []actTape, prev actSel) actSel {
	if prev.lane != "" {
		for _, t := range tapes {
			if t.id() != prev.lane {
				continue
			}
			if prev.has {
				if _, _, ok := t.event(prev.ev); ok {
					return prev
				}
			}
			at := prev.ev.at
			if !prev.has {
				at = math.MaxInt64
			}
			if e, ok := t.nearest(at); ok {
				return actSel{lane: t.id(), ev: t.key(e), has: true}
			}
			return actSel{lane: t.id()}
		}
	}
	for _, t := range tapes {
		if n := len(t.events); n > 0 {
			return actSel{lane: t.id(), ev: t.key(t.events[n-1]), has: true}
		}
	}
	if len(tapes) > 0 {
		return actSel{lane: tapes[0].id()}
	}
	return actSel{}
}

// selected is the selected lane, its index among all lanes, and its
// event.
func (a *activityState) selected() (tape actTape, lane int, ev actEvent, hasEv bool) {
	for i, t := range flatTapes(a.groups) {
		if t.id() != a.sel.lane {
			continue
		}
		if a.sel.has {
			if e, _, ok := t.event(a.sel.ev); ok {
				return t, i, e, true
			}
		}
		return t, i, actEvent{}, false
	}
	return actTape{}, -1, actEvent{}, false
}

// selectedTurn is the selected event when it is a turn.
func selectedTurn(tapes []actTape, s actSel) (actTape, actTurn, bool) {
	if !s.has || s.ev.commit {
		return actTape{}, actTurn{}, false
	}
	for _, t := range tapes {
		if t.id() == s.lane {
			if e, _, ok := t.event(s.ev); ok && !e.isCommit() {
				return t, t.turns[e.turn], true
			}
		}
	}
	return actTape{}, actTurn{}, false
}

// apply takes a load's answer. A load for another state, project or range
// is dropped, and so is one older than what is shown; transcripts are
// kept whichever load brought them.
func (a *activityState) apply(msg activityMsg) {
	if msg.state != a.id || msg.project != a.project {
		return
	}
	for _, f := range msg.fetched {
		if old, ok := a.fetched[f.session]; !ok || f.upTo >= old.upTo {
			a.fetched[f.session] = f
		}
		delete(a.asking, f.session)
	}
	if !msg.load || msg.rng != a.rng || msg.gen <= a.shown {
		return
	}
	// A project whose call failed keeps what it showed before, if that
	// was for the same range.
	next := map[string]api.ProjectActivityResult{}
	errs := map[string]string{}
	for _, p := range msg.order {
		if r, ok := msg.results[p]; ok {
			next[p] = r
		} else if r, ok := a.results[p]; ok && a.shownRng == msg.rng {
			next[p] = r
		} else if e := msg.errs[p]; e != "" {
			errs[p] = e
		}
	}
	a.shown, a.loaded, a.shownRng = msg.gen, true, msg.rng
	a.from, a.to = msg.from, msg.to
	a.results = next
	a.groups, a.quiet = activityGroups(msg.order, next, errs, msg.rank, a.project == "")
	a.sel = pickSel(flatTapes(a.groups), a.sel)
}

// activityRanks: how urgent each workspace's state is now, by its id
// (stateOrder's order).
func (m *Model) activityRanks() map[string]int {
	out := map[string]int{}
	for _, r := range m.status.Rows {
		i := slices.Index(stateOrder, rowState(m.boardItem(r)))
		if i < 0 {
			i = 500
		}
		out[r.Workspace.ID] = i
	}
	return out
}

// loadActivity asks project.activity for every project in scope, all for
// the same window ending now, and the transcript of the turn that will be
// selected when the band needs it and does not have it.
func (m *Model) loadActivity(a *activityState) tea.Cmd {
	a.gen++
	order := []string{a.project}
	if a.project == "" {
		order = nil
		for _, p := range m.status.Projects {
			order = append(order, p.ID)
		}
	}
	msg := activityMsg{project: a.project, state: a.id, gen: a.gen, rng: a.rng, load: true, order: order, rank: m.activityRanks()}
	prev := a.sel
	have := map[string]int64{}
	for s, f := range a.fetched {
		have[s] = f.upTo
	}
	now := m.now
	return func() tea.Msg {
		t := now()
		msg.from, msg.to = msg.rng.from(t), t.UnixMilli()
		res := make([]api.ProjectActivityResult, len(order))
		errs := make([]error, len(order))
		var wg sync.WaitGroup
		for i, p := range order {
			wg.Go(func() {
				errs[i] = m.call(api.MProjectActivity, api.ProjectActivityParams{Project: p, From: msg.from, To: msg.to}, &res[i])
			})
		}
		wg.Wait()
		msg.results, msg.errs = map[string]api.ProjectActivityResult{}, map[string]string{}
		for i, p := range order {
			if errs[i] != nil {
				msg.errs[p] = errs[i].Error()
				continue
			}
			res[i].Project = cmp.Or(res[i].Project, p)
			msg.results[p] = res[i]
		}
		groups, _ := activityGroups(order, msg.results, msg.errs, msg.rank, msg.project == "")
		if _, tr, ok := selectedTurn(flatTapes(groups), pickSel(flatTapes(groups), prev)); ok && have[tr.session] < tr.to {
			if entries, err := m.turnEntries(tr); err == nil {
				msg.fetched = append(msg.fetched, actFetched{session: tr.session, entries: entries, upTo: now().UnixMilli()})
			}
		}
		return msg
	}
}

// turnEntries is a session's transcript back to the turn's start, a few
// pages at most.
func (m *Model) turnEntries(tr actTurn) ([]attention.Entry, error) {
	return m.entriesBack(tr.session, 0, 5, func(first attention.Entry) bool { return first.TS < tr.from-1000 })
}

// entriesBack pages a session's transcript back from before (0: the end;
// else the entries that start before that seq), 300 entries a page, until
// done says the oldest entry fetched is far enough back, nothing older is
// left, or pages pages have come.
func (m *Model) entriesBack(session string, before int64, pages int, done func(first attention.Entry) bool) ([]attention.Entry, error) {
	var all []attention.Entry
	for range pages {
		var res api.SessionTranscriptResult
		if err := m.call(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Session: session}, Limit: 300, BeforeSeq: before}, &res); err != nil {
			return all, err
		}
		all = append(slices.Clone(res.Entries), all...)
		if !res.More || len(res.Entries) == 0 || done(res.Entries[0]) {
			break
		}
		before = res.Entries[0].Seq
	}
	return all, nil
}

// activityEntries fetches the selected turn's transcript when the band
// does not have it (or the turn ran on past it).
func (m *Model) activityEntries(a *activityState) tea.Cmd {
	_, tr, ok := selectedTurn(flatTapes(a.groups), a.sel)
	if !ok || a.asking[tr.session] {
		return nil
	}
	if f, ok := a.fetched[tr.session]; ok && f.upTo >= tr.to {
		return nil
	}
	a.asking[tr.session] = true
	id, project, now := a.id, a.project, m.now
	return func() tea.Msg {
		msg := activityMsg{project: project, state: id}
		entries, _ := m.turnEntries(tr)
		// Even a failed fetch answers, so it is not asked for again and
		// again; the band then says there are no calls.
		msg.fetched = []actFetched{{session: tr.session, entries: entries, upTo: now().UnixMilli()}}
		return msg
	}
}

// actReload is how long events gather before Activity loads again.
const actReload = time.Second

// activityOnEvent reloads, at most once a second, when a session's state
// or turn changes, a session starts, or a workspace changes (its git
// facts after a commit, its state, its archive) or is created; a resync
// reloads too. Events of other projects are ignored while narrowed.
func (m *Model) activityOnEvent(a *activityState, e api.Event) tea.Cmd {
	switch e.Type {
	case bus.SessionStateChanged, bus.SessionTurn, bus.SessionStarted, bus.WorkspaceChanged, bus.WorkspaceCreated, bus.Resync:
	default:
		return nil
	}
	if a.project != "" && e.ProjectID != "" && e.ProjectID != a.project {
		return nil
	}
	now := time.Now()
	if now.Before(a.reloadAt) {
		return nil // the reload already on its way sees this event too
	}
	a.reloadAt = now.Add(actReload)
	load := m.loadActivity(a)
	return m.after(actReload, func(time.Time) tea.Msg { return load() })
}

// ---- keys ----

func (m *Model) activityKey(a *activityState, key string) (tea.Cmd, bool) {
	switch key {
	case "j", "down":
		a.moveLane(1)
		return m.activityEntries(a), true
	case "k", "up":
		a.moveLane(-1)
		return m.activityEntries(a), true
	case "l", "right":
		a.step(1)
		return m.activityEntries(a), true
	case "h", "left":
		a.step(-1)
		return m.activityEntries(a), true
	case "t":
		a.rng = (a.rng + 1) % actRanges
		return m.loadActivity(a), true
	case "enter":
		return m.activityOpen(a), true
	case "d":
		return m.activityDiff(a), true
	}
	return nil, false
}

// moveLane is ↑/↓: the next lane, its event nearest in time to the one
// selected.
func (a *activityState) moveLane(by int) {
	tapes := flatTapes(a.groups)
	if len(tapes) == 0 {
		return
	}
	_, i, ev, has := a.selected()
	at := int64(math.MaxInt64)
	if has {
		at = ev.at
	}
	j := clamp(i+by, 0, len(tapes)-1)
	if i < 0 {
		j = 0
	}
	t := tapes[j]
	if e, ok := t.nearest(at); ok {
		a.sel = actSel{lane: t.id(), ev: t.key(e), has: true}
		return
	}
	a.sel = actSel{lane: t.id()}
}

// step is ←/→: the lane's previous or next event.
func (a *activityState) step(by int) {
	t, i, ev, has := a.selected()
	if i < 0 || len(t.events) == 0 {
		return
	}
	j := len(t.events) - 1
	if has {
		_, k, _ := t.event(t.key(ev))
		j = clamp(k+by, 0, len(t.events)-1)
	}
	a.sel = actSel{lane: t.id(), ev: t.key(t.events[j]), has: true}
}

// activityOpen is enter: the lane's workspace in the Inbox, its row
// selected.
func (m *Model) activityOpen(a *activityState) tea.Cmd {
	t, i, _, _ := a.selected()
	if i < 0 {
		return nil
	}
	ref := t.lane.Workspace
	if t.lane.Archived && t.lane.WorkspaceID != "" {
		// Its read-only pane, under the project's archived line.
		project, _, _ := strings.Cut(ref, "/")
		return m.openArchived(project, t.lane.WorkspaceID)
	}
	if _, ok := m.itemByRef(ref); !ok || t.lane.Archived {
		return flash(shortName(ref)+" is archived – nothing to open", true)
	}
	m.view = viewOverview
	m.selectRef = ref
	m.rebuild()
	return m.afterSelection()
}

// activityDiff is d: the diff of the selected turn (of the turn a selected
// commit came from) on the turn rail: the rail of the turn's
// run, the row of the turn that ended in it; all turns of the run when it
// changed no files or still runs.
func (m *Model) activityDiff(a *activityState) tea.Cmd {
	t, i, ev, has := a.selected()
	if i < 0 || !has {
		return flash("pick a turn with ←/→ – d shows its diff", true)
	}
	var tr actTurn
	if ev.isCommit() {
		found := false
		for _, x := range t.turns {
			if ev.commit.Time >= x.from && ev.commit.Time <= x.to+60_000 {
				tr, found = x, true
			}
		}
		if !found {
			return flash("this commit came from no turn in the range – pick a turn with ←/→", true)
		}
	} else {
		tr = t.turns[ev.turn]
	}
	ref := t.lane.Workspace
	title, base := "diff "+shortName(ref), "its base"
	if it, ok := m.itemByRef(ref); ok {
		title = "diff " + wsTitle(it.ws)
		for _, r := range it.ws.Repos {
			if r.Base != "" {
				base = r.Base
				break
			}
		}
	}
	var entries []attention.Entry
	if f, ok := a.fetched[tr.session]; ok {
		entries = slices.Clone(f.entries) // the command runs beside Update
	}
	return func() tea.Msg {
		var res api.SessionContextHistoryResult
		if err := m.call(api.MSessionContextHistory, api.Target{Session: tr.session}, &res); err != nil {
			return flashMsg{err.Error(), true}
		}
		rail := newRail(ref, tr.session, title, base, res.Turns, entries)
		ended := map[int64]int64{}
		for _, x := range res.Turns {
			ended[x.Seq] = x.TS
		}
		for i, row := range rail.rows { // newest first: the last turn that ended in it
			if ts := ended[row.seq]; row.scope == api.DiffTurn && ts >= tr.from-1000 && ts <= tr.to+5000 {
				rail.at = i
				break
			}
		}
		row := rail.rows[rail.at]
		var diffs []workspace.RepoDiff
		if err := m.call(api.MWorkspaceDiff, rail.params(row), &diffs); err != nil {
			return flashMsg{err.Error(), true}
		}
		return diffMsg{title: title, ref: ref, diffs: diffs, turns: rail.namesFor(row), rail: rail, head: rail.head(row)}
	}
}

func activityFoot() (keys, nav string) {
	return hints(scopeActivity, "enter", "d"), hints(scopeActivity, "j", "t")
}

// ---- drawing ----

// actAxisMax is the axis at 160 columns: 4 hours make 2m 40s a cell.
const actAxisMax = 90

// actLayout splits a line: the indent of 2, the title, the state word and
// the axis. The axis takes what is left up to 90 cells; under 120 columns
// the state word goes first, then the title shrinks.
func actLayout(w int) (titleW, wordW, ax int) {
	titleW, wordW = 26, 17
	if w < 120 {
		wordW = 0
	}
	ax = min(actAxisMax, w-2-titleW-wordW)
	if ax < 24 {
		titleW = max(8, w-2-wordW-24)
		ax = max(1, w-2-titleW-wordW)
	}
	return titleW, wordW, ax
}

// axisCell maps a time to its cell of an axis of cols cells from t0 to t1.
func axisCell(t, t0, t1 int64, cols int) int {
	if t1 <= t0 || cols <= 0 {
		return max(0, cols-1)
	}
	return clamp(int(math.Round(float64(t-t0)/float64(t1-t0)*float64(cols))), 0, cols-1)
}

// spanCells are the cells [a, b) a span covers; a span shorter than a cell
// still takes one. ok is false for a span outside the axis.
func spanCells(from, to, t0, t1 int64, cols int) (a, b int, ok bool) {
	if to <= t0 || from >= t1 || cols <= 0 || t1 <= t0 {
		return 0, 0, false
	}
	x := func(t int64) int {
		return int(math.Round(float64(t-t0) / float64(t1-t0) * float64(cols)))
	}
	a = clamp(x(from), 0, cols-1)
	b = min(cols, max(a+1, x(to)))
	return a, b, true
}

// cell kinds of a lane, each in its own style.
const (
	actNone   = iota // · dim
	actTurnK         // ━ dim
	actSelK          // ━ ink, the selected turn
	actLiveK         // ━ the current state's colour
	actCommit        // ● bold
)

// tapeCells draws a tape over cols cells from t0 to t1; now (t1) is where
// the live span ends. sel is the selected event on this lane, if any.
func tapeCells(t actTape, t0, t1 int64, cols int, sel actKey, hasSel bool) string {
	kinds := make([]int, cols)
	glyph := make([]string, cols)
	for i := range glyph {
		glyph[i] = "·"
	}
	paint := func(a, b, k int, g string) {
		for x := a; x < b; x++ {
			kinds[x], glyph[x] = k, g
		}
	}
	for _, e := range t.events {
		if e.isCommit() {
			continue
		}
		tr := t.turns[e.turn]
		a, b, ok := spanCells(tr.from, tr.to, t0, t1, cols)
		if !ok {
			continue
		}
		if hasSel && t.key(e) == sel {
			// Without colours ink and dim look alike: the selected turn
			// takes a glyph of its own.
			g := "━"
			if noColor() {
				g = "═"
			}
			paint(a, b, actSelK, g)
			continue
		}
		paint(a, b, actTurnK, "━")
	}
	if l := t.live; l != nil {
		if a, b, ok := spanCells(l.From, max(l.To, t1), t0, t1, cols); ok {
			paint(a, b, actLiveK, "━")
		}
	}
	for _, e := range t.events {
		if !e.isCommit() || e.at < t0 || e.at > t1 {
			continue
		}
		x := axisCell(e.at, t0, t1, cols)
		g := "●"
		if hasSel && t.key(e) == sel {
			g = "◉"
		}
		kinds[x], glyph[x] = actCommit, g
	}
	live := sDim
	if t.live != nil {
		live = stateStyle(t.live.State)
	}
	styles := map[int]lipgloss.Style{actNone: sDim, actTurnK: sDim, actLiveK: live, actCommit: sAccent}
	var b strings.Builder
	for i := 0; i < cols; {
		j := i
		var run strings.Builder
		for j < cols && kinds[j] == kinds[i] {
			run.WriteString(glyph[j])
			j++
		}
		if kinds[i] == actSelK {
			b.WriteString(run.String())
		} else {
			b.WriteString(styles[kinds[i]].Render(run.String()))
		}
		i = j
	}
	return b.String()
}

// actAxis labels the axis: clock times from its start at a step that
// leaves room between them (a quarter of the last hour or 4 hours, whole
// hours today), and "now" at its end.
func actAxis(rng actRange, t0, t1 int64, cols int, loc *time.Location) string {
	if cols <= 0 {
		return ""
	}
	ax := []rune(strings.Repeat(" ", cols))
	end := "now"
	endAt := max(0, cols-len(end))
	span := max(t1-t0, 1)
	step := span / 4
	if rng == actToday {
		step = time.Hour.Milliseconds()
	}
	for step > 0 && float64(step)/float64(span)*float64(cols) < 8 {
		step *= 2
	}
	last := -2
	for t := t0; step > 0 && t < t1; t += step {
		s := time.UnixMilli(t).In(loc).Format("15:04")
		x := axisCell(t, t0, t1, cols)
		if x <= last+1 || x+len(s) >= endAt {
			continue
		}
		copy(ax[x:], []rune(s))
		last = x + len(s)
	}
	copy(ax[endAt:], []rune(end))
	return strings.TrimRight(string(ax), " ")
}

// shortName is a workspace ref without its project.
func shortName(ref string) string {
	if _, ws, ok := strings.Cut(ref, "/"); ok {
		return ws
	}
	return ref
}

// laneTitle is what a lane is called: its workspace's title, else its
// name.
func (m *Model) laneTitle(t actTape) string {
	if it, ok := m.itemByRef(t.lane.Workspace); ok && (it.wsID == t.lane.WorkspaceID || t.lane.WorkspaceID == "") {
		return wsTitle(it.ws)
	}
	return shortName(t.lane.Workspace)
}

// laneWord is a lane's state word with its age ("approval 2m") and its
// style: "archived" for an archived workspace's lane.
func (m *Model) laneWord(t actTape) (string, lipgloss.Style) {
	if t.lane.Archived {
		return "archived", sDim
	}
	it, ok := m.itemByRef(t.lane.Workspace)
	if !ok || (t.lane.WorkspaceID != "" && it.wsID != t.lane.WorkspaceID) {
		return "idle", sDim
	}
	st := rowState(it)
	return strings.TrimSpace(rowWord(it, st) + " " + ago(rowSince(it), m.now())), stateStyle(st)
}

// laneLine is a lane: the indent, title and state word, then the tape.
func (m *Model) laneLine(t actTape, selected bool, sel actSel, t0, t1 int64, w int) string {
	titleW, wordW, ax := actLayout(w)
	title := cell(m.laneTitle(t), titleW-1) + " "
	word, ws := m.laneWord(t)
	if wordW > 0 {
		word = cell(word, wordW-1) + " "
	} else {
		word = ""
	}
	cells := tapeCells(t, t0, t1, ax, sel.ev, selected && sel.has)
	lead := 2 + titleW + wordW
	switch {
	case selected && noColor():
		return truncate("> "+title+word+cells, w)
	case selected:
		return truncate(sSel.Render(cell("  "+title+word, lead))+cells, w)
	}
	return truncate("  "+title+ws.Render(word)+cells, w)
}

// actFacts: "4 workspaces · 9 turns · 3 commits"; commits only when there
// are any.
func actFacts(tapes []actTape) string {
	turns, commits := 0, 0
	for _, t := range tapes {
		turns += len(t.turns)
		commits += len(t.lane.Commits)
	}
	parts := []string{plural(len(tapes), "workspace"), plural(turns, "turn")}
	if commits > 0 {
		parts = append(parts, plural(commits, "commit"))
	}
	return strings.Join(parts, " · ")
}

// rangeWhen: "in the last 4 hours", "today".
func rangeWhen(rng actRange) string {
	if rng == actToday {
		return "today"
	}
	return "in the " + actRangeWords[rng]
}

// nothingIn: "notes, infra: nothing in the last 4 hours".
func nothingIn(projects []string, rng actRange) string {
	return strings.Join(projects, ", ") + ": nothing " + rangeWhen(rng)
}

// activityLines is everything between line 1 and the footer: the axis,
// the lanes (grouped by project across every project), and the band of
// the selected event at the bottom. Exactly h lines, none wider than w.
func (m *Model) activityLines(a *activityState, w, h int) []string {
	out := make([]string, 0, h)
	if h <= 0 {
		return out
	}
	finish := func(lines []string) []string {
		for i, l := range lines {
			lines[i] = truncate(l, w)
		}
		for len(lines) < h {
			lines = append(lines, "")
		}
		return lines[:h]
	}
	now := m.now()
	titleW, wordW, ax := actLayout(w)
	lead := 2 + titleW + wordW
	t1 := max(a.to, now.UnixMilli())
	t0 := a.shownRng.from(now)
	if !a.loaded {
		return finish(append(out, "", sDim.Render("loading the activity of the "+actRangeWords[a.rng]+"…")))
	}
	tapes := flatTapes(a.groups)
	if len(tapes) == 0 {
		var why []string
		for _, g := range a.groups {
			if g.failure != "" {
				why = append(why, sErr.Render("! "+g.project+": "+g.failure))
			}
		}
		switch {
		case a.project == "" && len(m.status.Projects) == 0:
			out = append(out, "", sDim.Render("no projects yet"))
		case len(why) > 0:
			out = append(append(out, ""), why...)
		case a.project != "":
			out = append(out, "", sDim.Render(nothingIn([]string{a.project}, a.shownRng)))
		default:
			out = append(out, "", sDim.Render("nothing happened "+rangeWhen(a.shownRng)))
		}
		return finish(out)
	}

	// The band: a rule, the event's head, its trail.
	trailN := clamp((h-8)/3, 1, 4)
	var band []string
	if h >= 8 {
		band = m.actBand(a, w, trailN)
	}
	top := []string{"", strings.Repeat(" ", lead) + sDim.Render(actAxis(a.shownRng, t0, t1, ax, now.Location()))}
	avail := h - len(top) - len(band)

	var body []string
	selFrom, selTo := -1, -1
	for _, g := range a.groups {
		if a.project == "" {
			head := sBold.Render(g.project) + sDim.Render(" · "+actFacts(g.tapes))
			if g.failure != "" {
				head = sBold.Render(g.project) + sErr.Render(" · "+g.failure)
			}
			body = append(body, head)
		} else if g.failure != "" {
			body = append(body, sErr.Render("! "+g.failure))
		}
		for _, t := range g.tapes {
			on := t.id() == a.sel.lane
			if on {
				selFrom = len(body)
			}
			body = append(body, m.laneLine(t, on, a.sel, t0, t1, w))
			if on {
				selTo = len(body) - 1
			}
			if a.project != "" {
				body = append(body, "") // narrowed: a lane has room to breathe
			}
		}
	}
	if a.project == "" && len(a.quiet) > 0 {
		body = append(body, "", sDim.Render(nothingIn(a.quiet, a.shownRng)))
	}
	// Scroll so the selected lane shows, its group's head where it can.
	start := 0
	if selTo >= avail {
		start = selTo - avail + 1
	}
	if selFrom >= 0 {
		start = min(start, selFrom)
	}
	end := min(len(body), start+max(0, avail))
	out = append(out, top...)
	out = append(out, body[start:end]...)
	for len(out) < h-len(band) {
		out = append(out, "")
	}
	out = append(out, band...)
	return finish(out)
}

// actBand is the selected event under the lanes: a rule, its head ("Round
// tax per order · at 13:15 · turn 4 of 6 · ←/→ events", across every
// project with the project), then n lines of its trail: the turn's calls
// and the commits it made, or the commit.
func (m *Model) actBand(a *activityState, w, n int) []string {
	rule := lipgloss.NewStyle().Foreground(cBorder).Render(strings.Repeat("─", w))
	t, i, ev, has := a.selected()
	if i < 0 {
		return []string{rule, sDim.Render("↑/↓ pick a lane")}
	}
	when := m.now().Location()
	clock := func(ms int64) string { return time.UnixMilli(ms).In(when).Format("15:04") }
	proj := ""
	if a.project == "" {
		proj = " · " + t.project
	}
	title := m.laneTitle(t)
	if !has {
		head := truncate(sBold.Render(title)+sDim.Render(proj+" · nothing "+rangeWhen(a.shownRng)+" · enter opens it"), w)
		return []string{rule, head}
	}
	var what string
	var trail []actNode
	if ev.isCommit() {
		what = fmt.Sprintf("at %s · commit %d of %d", clock(ev.at), commitNumber(t, ev), len(t.lane.Commits))
		trail = []actNode{commitNode(ev.commit, clock, false)}
	} else {
		tr := t.turns[ev.turn]
		what = fmt.Sprintf("at %s · %s · turn %d of %d", clock(tr.from), duration(time.Duration(max(0, tr.to-tr.from))*time.Millisecond), ev.turn+1, len(t.turns))
		f, ok := a.fetched[tr.session]
		switch {
		case !ok:
			trail = []actNode{{text: sDim.Render("loading the turn's calls…"), plain: true}}
		default:
			trail = turnNodes(f.entries, tr, m.modelLabel)
			if len(trail) == 0 {
				trail = []actNode{{text: sDim.Render("no calls in this turn"), plain: true}}
			}
		}
		for _, c := range t.commitsOf(tr) {
			trail = append(trail, commitNode(c, clock, true))
		}
	}
	head := truncate(sBold.Render(title)+sDim.Render(proj+" · "+what+" · ←/→ events"), w)
	return append([]string{rule, head}, renderActTrail(trail, n, w)...)
}

func commitNumber(t actTape, ev actEvent) int {
	n := 0
	for _, e := range t.events {
		if e.isCommit() {
			n++
			if t.key(e) == t.key(ev) {
				return n
			}
		}
	}
	return n
}

// actNode is one step of the band's trail, styled.
type actNode struct {
	text  string
	plain bool // a note, not a step: no glyph
}

// commitNode: "13:15 commit a41c2e0 Round tax per order · from this turn".
func commitNode(c workspace.CommitInfo, clock func(int64) string, fromTurn bool) actNode {
	sha := c.SHA
	if len(sha) > 7 {
		sha = sha[:7]
	}
	s := sDim.Render(clock(c.Time)+" ") + "commit " + sha + " " + oneLine(c.Subject)
	if fromTurn {
		s += sDim.Render(" · from this turn")
	}
	return actNode{text: s}
}

// turnNodes are a turn's calls, as the transcript's step trail groups
// them: a permission on its call, a decision beside the request it
// answered. A call that failed in this turn but started in an earlier one
// (a background command) is taken from before the turn, so its failure
// has a name.
func turnNodes(entries []attention.Entry, tr actTurn, label func(harness, model string) string) []actNode {
	inTurn := func(e attention.Entry) bool { return e.TS >= tr.from-1000 && e.TS <= tr.to+1000 }
	called, failedEarlier := map[string]bool{}, map[string]bool{}
	for _, e := range entries {
		if !inTurn(e) || e.ToolCallID == "" {
			continue
		}
		switch e.Kind {
		case attention.KindToolCall:
			called[e.ToolCallID] = true
		case attention.EntryToolFailed:
			if !called[e.ToolCallID] {
				failedEarlier[e.ToolCallID] = true
			}
		}
	}
	var in []attention.Entry
	for _, e := range entries {
		if inTurn(e) || (e.Kind == attention.KindToolCall && failedEarlier[e.ToolCallID]) {
			in = append(in, e)
		}
	}
	var out []actNode
	for _, b := range buildBlocks([]run{{entries: in}}, "", trailCtx{model: label}) {
		for _, n := range b.run {
			if n.failed && strings.TrimSpace(n.text) == "" {
				n.text = "a call from an earlier turn" // its start is further back than the fetched pages
			}
			out = append(out, actNode{text: nodeText(n)})
		}
	}
	return out
}

// nodeText words a step of the trail in one line.
func nodeText(n *tnode) string {
	var s string
	switch {
	case n.kind == "sub" && n.sub != nil:
		s = "subagent · " + oneLine(n.sub.task)
	case n.perm && n.stale:
		s = sDim.Render("⏸ " + n.text + " – not answered")
	case n.perm:
		s = sSignal.Render("⏸ " + n.text)
	case n.failed:
		s = sErr.Render("failed " + n.text)
	case n.kind == "decision":
		s = sOK.Render("✓ " + n.text)
	default:
		s = n.text
	}
	for _, note := range n.notes {
		s += sDim.Render(" · ") + note
	}
	return s
}

// renderActTrail draws at most n lines of the trail on "┌ ├ └"; when it is
// longer, its start is counted on the first line.
func renderActTrail(nodes []actNode, n, w int) []string {
	if n <= 0 || len(nodes) == 0 {
		return nil
	}
	var out []string
	if len(nodes) > n {
		cut := len(nodes) - (n - 1)
		out = append(out, sDim.Render(fmt.Sprintf(" ┆ %d earlier", cut)))
		nodes = nodes[cut:]
	}
	for i, nd := range nodes {
		if nd.plain {
			out = append(out, truncate(" "+nd.text, w))
			continue
		}
		g := "├"
		switch {
		case i == len(nodes)-1:
			g = "└"
		case i == 0 && len(out) == 0:
			g = "┌"
		}
		out = append(out, truncate(sDim.Render(" "+g+" ")+nd.text, w))
	}
	return out
}
