package tui

import (
	"path/filepath"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/workspace"
)

// The "+12 −3" on an edit of the step trail. ACP tool calls name files,
// not lines; the daemon counts per file and finished turn the lines that
// turn added and removed (workspace.diff with provenance, turn_lines). An
// edit gets its turn's numbers for its file only when it is that turn's
// one edit of the file and names one file: two edits of one file in one
// turn cannot be told apart, and sulky never invents (the app's
// EditHunks keeps the same rule).

// editLines are the daemon's counts for one session, fetched once per
// finished turn: the session's diff ("as the files stand now"), the same
// numbers the app shows.
type editLines struct {
	ref     string // the session's workspace
	key     string // the finished turns and edits they were fetched for
	loading bool
	stale   bool                        // a turn ended while loading: ask again
	byTurn  map[int64]map[string][2]int // turn seq → absolute path → added, deleted
}

type editLinesMsg struct {
	sessionID, key string
	byTurn         map[int64]map[string][2]int
}

// editCall is an edit whose lines can be named: the seq that ended its
// turn and its one file, cleaned.
type editCall struct {
	turn int64
	path string
}

// editCalls are the edits of a session's entries whose lines can be named,
// by tool call id: finished (a turn_end follows before the process ended
// or failed), not failed, naming one file that no other edit of the turn
// names. A turn whose start is not among the entries (a transcript that
// keeps only its newest entries) may have had other edits: none of its
// edits count.
func editCalls(entries []attention.Entry) map[string]editCall {
	type pending struct {
		id    string
		files []string
		ok    bool
	}
	out := map[string]editCall{}
	var turn []pending
	seen := map[string]bool{}
	begun := false // the current turn's start is among the entries
	end := func(seq int64, finished bool) {
		per := map[string]int{}
		for _, p := range turn {
			for _, f := range p.files {
				per[f]++
			}
		}
		for _, p := range turn {
			if finished && begun && p.ok && per[p.files[0]] == 1 {
				out[p.id] = editCall{turn: seq, path: p.files[0]}
			}
		}
		turn, begun = nil, true
	}
	for _, e := range entries {
		switch {
		case e.Kind == attention.KindPrompt:
			if len(turn) > 0 {
				end(0, false) // a turn that never ended
			}
			begun = true
		case e.Kind == attention.KindTurnEnd:
			end(e.Seq, true)
		case e.Kind == attention.KindError || isStart(e):
			end(0, false)
		case e.Kind == attention.KindToolCall && e.ToolKind == "edit" && e.ToolCallID != "" && !seen[e.ToolCallID]:
			seen[e.ToolCallID] = true
			p := pending{id: e.ToolCallID, ok: len(e.Files) == 1 && e.ToolStatus != "failed"}
			for _, f := range e.Files {
				p.files = append(p.files, filepath.Clean(f.Path))
			}
			if len(p.files) == 0 {
				p.ok = false
			}
			turn = append(turn, p)
		}
	}
	return out
}

// editKey is what the counts depend on: the newest finished turn with an
// edit that can be named, and how many there are.
func editKey(calls map[string]editCall) string {
	var last int64
	for _, c := range calls {
		last = max(last, c.turn)
	}
	return strconv.FormatInt(last, 10) + "/" + strconv.Itoa(len(calls))
}

// loadEditLines fetches the counts of a session's edits when its finished
// turns have edits whose lines can be named and they changed since the
// last fetch; ref is its workspace.
func (m *Model) loadEditLines(sessionID, ref string) tea.Cmd {
	if sessionID == "" || ref == "" {
		return nil
	}
	el := m.editLines[sessionID]
	if el == nil {
		el = &editLines{}
		m.editLines[sessionID] = el
	}
	el.ref = ref
	t := m.transcripts[sessionID]
	if t == nil || !t.loaded || el.loading {
		return nil
	}
	calls := editCalls(t.entries)
	key := editKey(calls)
	if len(calls) == 0 || key == el.key {
		return nil
	}
	el.loading = true
	return func() tea.Msg {
		var diffs []workspace.RepoDiff
		p := api.WorkspaceDiffParams{Workspace: ref, Patch: true, Scope: api.DiffSession, Session: sessionID, Provenance: true}
		if err := m.call(api.MWorkspaceDiff, p, &diffs); err != nil {
			// No snapshots (a plain folder, a session from before them):
			// no numbers, and no asking again until a turn ends.
			return editLinesMsg{sessionID: sessionID, key: key}
		}
		return editLinesMsg{sessionID: sessionID, key: key, byTurn: turnLinesOf(diffs, sessionID)}
	}
}

// turnLinesOf are a session's counts from its diff: other sessions' turns
// (their seqs count on their own) are left out.
func turnLinesOf(diffs []workspace.RepoDiff, sessionID string) map[int64]map[string][2]int {
	out := map[int64]map[string][2]int{}
	for _, d := range diffs {
		for _, tl := range d.TurnLines {
			if tl.Session != sessionID {
				continue
			}
			if out[tl.Turn] == nil {
				out[tl.Turn] = map[string][2]int{}
			}
			// The edit names its file as the harness does: under the repo's
			// path or, behind a symlink, under its resolved one.
			roots := []string{d.Path}
			if d.RealPath != "" {
				roots = append(roots, d.RealPath)
			}
			for _, root := range roots {
				path := tl.Path
				if !filepath.IsAbs(path) {
					path = filepath.Join(root, path)
				}
				out[tl.Turn][filepath.Clean(path)] = [2]int{tl.Added, tl.Deleted}
			}
		}
	}
	return out
}

// applyEditLines keeps what was fetched; a turn that ended meanwhile asks
// again.
func (m *Model) applyEditLines(msg editLinesMsg) tea.Cmd {
	el := m.editLines[msg.sessionID]
	if el == nil {
		return nil
	}
	el.loading, el.key, el.byTurn = false, msg.key, msg.byTurn
	if el.stale {
		el.stale, el.key = false, ""
		return m.loadEditLines(msg.sessionID, el.ref)
	}
	return nil
}

// reloadEditLines asks for a session's counts again after a turn ended
// (turnsReloadMsg): its end snapshot, which names the turn, lands only
// after the event.
func (m *Model) reloadEditLines(sessionID string) tea.Cmd {
	el := m.editLines[sessionID]
	if el == nil {
		return nil
	}
	if el.loading {
		el.stale = true
		return nil
	}
	el.key = ""
	return m.loadEditLines(sessionID, el.ref)
}

// editCounts are the added and removed lines of a session's edits, by
// tool call id: only for edits whose lines can be named, and only where
// the daemon counted their turn and file.
func (m *Model) editCounts(sessionID string, entries []attention.Entry) map[string][2]int {
	el := m.editLines[sessionID]
	if el == nil || len(el.byTurn) == 0 {
		return nil
	}
	out := map[string][2]int{}
	for id, c := range editCalls(entries) {
		if n, ok := el.byTurn[c.turn][c.path]; ok {
			out[id] = n
		}
	}
	return out
}

// lineCounts is "+12 −3" in the diff colours; a count of 0 is left out.
func lineCounts(n [2]int) string {
	var parts []string
	if n[0] > 0 {
		parts = append(parts, sOK.Render("+"+strconv.Itoa(n[0])))
	}
	if n[1] > 0 {
		parts = append(parts, sErr.Render("−"+strconv.Itoa(n[1])))
	}
	return strings.Join(parts, " ")
}

// hasCounts reports whether a tool's title already ends in counts ("Edit
// a.go +3 −1", as some harnesses word it): it gets none of ours.
func hasCounts(text string) bool {
	f := strings.Fields(text)
	if len(f) == 0 {
		return false
	}
	last := f[len(f)-1]
	last = strings.TrimLeft(last, "+-−")
	if last == f[len(f)-1] || last == "" {
		return false
	}
	_, err := strconv.Atoi(last)
	return err == nil
}
