package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// The diff of a workspace with a run stands on a turn rail (the app's
// Changes lens): all turns of the current run (the default), each turn
// that changed files, newest first, and the branch against its base,
// which is what d showed before. t and T step down and up.

// railRow is one row of the rail and the workspace.diff it asks for.
type railRow struct {
	scope  string // api.DiffSession, api.DiffTurn or api.DiffBase
	number int    // the turn's number in the run (scope turn)
	seq    int64  // the seq that ended it
	prompt string
	files  int
}

// diffRail is the rail of the open diff; nil: the diff has none (no run,
// or a subagent's files).
type diffRail struct {
	ref, session, title string
	base                string // the base branch, for "the branch against main"
	rows                []railRow
	at                  int
	quiet               []int // the numbers of the turns that changed no files
	total               int   // the run's finished turns
	names               turnNames
	allFiles            int // files of all turns once shown; -1 unknown
}

// newRail builds the rail from session.context_history's turns; entries
// is the run's transcript, for each turn's prompt.
func newRail(ref, session, title, base string, turns []store.Turn, entries []attention.Entry) *diffRail {
	turns = slices.Clone(turns)
	slices.SortFunc(turns, func(a, b store.Turn) int { return cmp.Compare(a.Seq, b.Seq) })
	r := &diffRail{ref: ref, session: session, title: title, base: base, total: len(turns), names: turnNamesOf(session, turns), allFiles: -1}
	r.rows = append(r.rows, railRow{scope: api.DiffSession})
	for i := len(turns) - 1; i >= 0; i-- {
		t := turns[i]
		if t.Files == 0 {
			r.quiet = append(r.quiet, i+1)
			continue
		}
		after := int64(0)
		if i > 0 {
			after = turns[i-1].Seq
		}
		row := railRow{scope: api.DiffTurn, number: i + 1, seq: t.Seq, files: t.Files}
		for _, e := range entries {
			if e.Kind == attention.KindPrompt && e.Seq > after && e.Seq < t.Seq {
				row.prompt = oneLine(e.Text)
				break
			}
		}
		r.rows = append(r.rows, row)
	}
	slices.Sort(r.quiet)
	r.rows = append(r.rows, railRow{scope: api.DiffBase})
	return r
}

// turnNamesOf numbers a session's finished turns in the order they ended.
func turnNamesOf(session string, turns []store.Turn) turnNames {
	seqs := make([]int64, 0, len(turns))
	for _, t := range turns {
		seqs = append(seqs, t.Seq)
	}
	slices.Sort(seqs)
	out := turnNames{session: session, number: make(map[int64]int, len(seqs))}
	for i, s := range seqs {
		out.number[s] = i + 1
	}
	return out
}

// params is the workspace.diff a row asks for.
func (r *diffRail) params(row railRow) api.WorkspaceDiffParams {
	q := api.WorkspaceDiffParams{Workspace: r.ref, Patch: true, Scope: row.scope}
	switch row.scope {
	case api.DiffTurn:
		q.Session, q.Turn = r.session, row.seq
	case api.DiffSession:
		q.Session, q.Provenance = r.session, true
	default:
		q.Provenance = true
	}
	return q
}

// head says, at each repo, what is compared ("" for the branch: its base
// and branch, as before).
func (r *diffRail) head(row railRow) string {
	switch row.scope {
	case api.DiffSession:
		switch r.total {
		case 0:
			return "this run · its start → now"
		case 1:
			return "turn 1 of this run · before turn 1 → now"
		}
		return fmt.Sprintf("turns 1–%d of this run · before turn 1 → now", r.total)
	case api.DiffTurn:
		if row.number == 1 {
			return "turn 1 · before turn 1 → where turn 1 ended"
		}
		return fmt.Sprintf("turn %d · where turn %d ended → where turn %d ended", row.number, row.number-1, row.number)
	}
	return ""
}

// names are the turn names hunks get: one turn's hunks need none.
func (r *diffRail) namesFor(row railRow) turnNames {
	if row.scope == api.DiffTurn {
		return turnNames{}
	}
	return r.names
}

// word names the chosen row in the diff's title; narrow (no rail beside
// the patch) a turn says how many there are.
func (r *diffRail) word(narrow bool) string {
	row := r.rows[r.at]
	switch row.scope {
	case api.DiffSession:
		return "all turns"
	case api.DiffTurn:
		if narrow {
			return fmt.Sprintf("turn %d of %d", row.number, r.total)
		}
		return fmt.Sprintf("turn %d", row.number)
	}
	return "the branch against " + r.base
}

// diffKey is d: with a run, its turns and all of them (scope session);
// without, or when the run's diff cannot be had, the branch against its
// base as before.
func (m *Model) diffKey(it item) tea.Cmd {
	ref, title, sid := it.ref, "diff "+wsTitle(it.ws), ""
	if sess := it.session; sess != nil {
		sid = sess.ID
	}
	base := "its base"
	for _, r := range it.ws.Repos {
		if r.Base != "" {
			base = r.Base
			break
		}
	}
	var entries []attention.Entry
	if t := m.transcripts[sid]; t != nil {
		entries = slices.Clone(t.entries) // the command runs beside Update
	}
	return func() tea.Msg {
		branch := func(names turnNames, rail *diffRail) tea.Msg {
			// With provenance, each hunk names the turns that wrote it.
			var diffs []workspace.RepoDiff
			if err := m.call(api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: ref, Patch: true, Provenance: sid != ""}, &diffs); err != nil {
				return flashMsg{err.Error(), true}
			}
			if rail != nil {
				rail.at = len(rail.rows) - 1
			}
			return diffMsg{title: title, ref: ref, diffs: diffs, turns: names, rail: rail}
		}
		if sid == "" {
			return branch(turnNames{}, nil)
		}
		var res api.SessionContextHistoryResult
		if m.call(api.MSessionContextHistory, api.Target{Session: sid}, &res) != nil {
			return branch(turnNames{}, nil) // a daemon without turns: no rail, no names
		}
		if entries == nil { // the pane has not loaded it: the prompts are in it
			var tr api.SessionTranscriptResult
			if m.call(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Session: sid}, Limit: 300}, &tr) == nil {
				entries = tr.Entries
			}
		}
		rail := newRail(ref, sid, title, base, res.Turns, entries)
		var diffs []workspace.RepoDiff
		if m.call(api.MWorkspaceDiff, rail.params(rail.rows[0]), &diffs) != nil {
			return branch(rail.names, rail) // no snapshot of the run (older daemon, no git)
		}
		return diffMsg{title: title, ref: ref, diffs: diffs, turns: rail.names, rail: rail, head: rail.head(rail.rows[0])}
	}
}

// stepRail is t/T: the next or previous row, wrapping, and its diff.
func (m *Model) stepRail(dir int) tea.Cmd {
	r := m.diffRail
	if r == nil || len(r.rows) == 0 {
		return flash("no turn rail here – it needs the agent's run", true)
	}
	r.at = (r.at + dir + len(r.rows)) % len(r.rows)
	m.diffGen++
	gen, row, title := m.diffGen, r.rows[r.at], r.title
	q, names, head := r.params(row), r.namesFor(row), r.head(row)
	return func() tea.Msg {
		var diffs []workspace.RepoDiff
		if err := m.call(api.MWorkspaceDiff, q, &diffs); err != nil {
			return diffMsg{title: title, step: true, gen: gen, err: err.Error()}
		}
		return diffMsg{title: title, diffs: diffs, turns: names, step: true, gen: gen, head: head}
	}
}

// applyDiff shows a diff: d opens the view, a step of the rail replaces
// what it shows (a late answer for a row left since is dropped).
func (m *Model) applyDiff(msg diffMsg) {
	if msg.step {
		if m.view != viewDiff || m.diffRail == nil || msg.gen != m.diffGen {
			return
		}
	} else {
		m.diffRail, m.diffRef = msg.rail, msg.ref
		m.prevView, m.view = m.view, viewDiff
		m.diffGen++ // a row still asked for in an earlier diff is not this one's
	}
	m.diffTitle = msg.title
	m.diffLines, m.diffFiles = renderDiff(msg.diffs, msg.turns, msg.head)
	if msg.err != "" {
		m.diffLines, m.diffFiles = []string{sErr.Render("! " + msg.err)}, nil
	}
	m.diffScroll, m.diffCur = 0, -1
	if r := m.diffRail; r != nil && r.rows[r.at].scope == api.DiffSession && msg.err == "" {
		r.allFiles = len(m.diffFiles)
	}
}

// lines is the rail above the file list: its rows, the chosen one
// bold with ▶, the quiet turns folded into one dim line.
func (r *diffRail) lines(w int) []string {
	keys := "t/T"
	out := []string{sBold.Render(cell("Turns", max(0, w-lipgloss.Width(keys)))) + sDim.Render(keys)}
	lastTurn := 0
	for i, row := range r.rows {
		if row.scope != api.DiffBase {
			lastTurn = i
		}
	}
	for i, row := range r.rows {
		var label, tail string
		switch row.scope {
		case api.DiffSession:
			label = "all turns"
			if r.allFiles >= 0 {
				tail = plural(r.allFiles, "file")
			}
		case api.DiffTurn:
			label = strings.TrimSpace("turn " + strconv.Itoa(row.number) + "  " + row.prompt)
			tail = plural(row.files, "file")
		default:
			label = "the branch against " + r.base
		}
		lw := w - 2
		if tail != "" {
			lw -= lipgloss.Width(tail) + 1
			tail = " " + tail
		}
		txt := cell(label, max(0, lw))
		switch {
		case i == r.at:
			out = append(out, truncate(sBold.Render("▶ "+txt+tail), w))
		case row.scope == api.DiffBase:
			out = append(out, truncate("  "+sDim.Render(txt+tail), w))
		default:
			out = append(out, truncate("  "+txt+sDim.Render(tail), w))
		}
		if i == lastTurn && len(r.quiet) > 0 {
			out = append(out, sDim.Render(truncate("  "+quietText(r.quiet), w)))
		}
	}
	return out
}

// quietText: "turns 1–3, 5 and 8 changed no files".
func quietText(nums []int) string {
	var parts []string
	for i := 0; i < len(nums); {
		j := i
		for j+1 < len(nums) && nums[j+1] == nums[j]+1 {
			j++
		}
		if j > i {
			parts = append(parts, fmt.Sprintf("%d–%d", nums[i], nums[j]))
		} else {
			parts = append(parts, strconv.Itoa(nums[i]))
		}
		i = j + 1
	}
	word := "turns "
	if len(nums) == 1 {
		word = "turn "
	}
	list := parts[0]
	if n := len(parts); n > 1 {
		list = strings.Join(parts[:n-1], ", ") + " and " + parts[n-1]
	}
	return word + list + " changed no files"
}
