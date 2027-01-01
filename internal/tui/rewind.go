package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

// z rewinds the selected workspace's agent to before an earlier prompt, over the pane as v opens the subagents: first the run's
// turns, newest first, then what goes back – the conversation, the files
// or both. It is session.fork, as the app's Rewind and `sulky s fork`.

// rewindTurn is a turn z can go back to before.
type rewindTurn struct {
	number int    // as the run counts it, from 1
	prompt string // the prompt that began it, which goes back into the composer
	// after is the seq that ended the turn before (session.fork's
	// after_turn); before is that turn's number.
	after  int64
	before int
	// first: the first turn – going back before it is a new run (fork's
	// before_first), the files to the snapshot from before it.
	first bool
	files int // files this turn changed
	// partial: prompt is only the first line the outline kept, for a turn
	// older than the loaded transcript; promptSeq names the whole prompt.
	partial   bool
	promptSeq int64
	// restores are the files this turn and the later ones changed: what
	// goes back with the files.
	restores int
	running  bool
	last     int // the newest turn's number: the turns from this one to it are forgotten
}

// turnKey names a turn by what session.fork sends: the seq that ended the
// turn before and whether this is the first turn. It is stable while the
// list shifts – the running turn comes and goes with the session's busy
// state – so the selection can stay on the same turn instead of an index.
type turnKey struct {
	after int64
	first bool
}

func (t rewindTurn) key() turnKey { return turnKey{after: t.after, first: t.first} }

// rewindTurns lists the turns of a run that can be rewound, newest first:
// every turn after the first and the running one, and the first too with
// beforeFirst (session.context_history's before_first: a snapshot from
// before it; going back before it is a new run). turns are
// session.context_history's, entries the run's transcript; a turn's
// prompt is the first prompt after the turn before ended.
func rewindTurns(turns []store.Turn, entries []attention.Entry, running bool, runningFiles int, beforeFirst bool) []rewindTurn {
	turns = slices.Clone(turns)
	slices.SortFunc(turns, func(a, b store.Turn) int { return cmp.Compare(a.Seq, b.Seq) })
	prompt := func(after, before int64) string {
		for _, e := range entries {
			if e.Kind == attention.KindPrompt && e.Seq > after && (before == 0 || e.Seq < before) {
				return e.Text
			}
		}
		return ""
	}
	var out []rewindTurn
	later := 0
	if running && (len(turns) > 0 || beforeFirst) {
		last := int64(0)
		if len(turns) > 0 {
			last = turns[len(turns)-1].Seq
		}
		if p := prompt(last, 0); p != "" {
			later = runningFiles
			out = append(out, rewindTurn{number: len(turns) + 1, prompt: p, after: last, before: len(turns), first: len(turns) == 0,
				files: runningFiles, restores: later, running: true})
		}
	}
	for i := len(turns) - 1; i >= 1; i-- {
		later += turns[i].Files
		out = append(out, rewindTurn{number: i + 1, prompt: prompt(turns[i-1].Seq, turns[i].Seq), after: turns[i-1].Seq, before: i,
			files: turns[i].Files, restores: later})
	}
	if beforeFirst && len(turns) > 0 {
		later += turns[0].Files
		out = append(out, rewindTurn{number: 1, prompt: prompt(0, turns[0].Seq), first: true, files: turns[0].Files, restores: later})
	}
	for i := range out {
		out[i].last = out[0].number
	}
	return out
}

// rewindChoice is what goes back.
type rewindChoice int

const (
	rewindBoth rewindChoice = iota
	rewindConversation
	rewindFiles
)

// rewindPick is the open rewind (viewRewind).
type rewindPick struct {
	it        item
	sessionID string
	turns     []store.Turn // session.context_history
	// beforeFirst: the first turn can be gone back before too
	// (session.context_history's before_first).
	beforeFirst bool
	loaded      bool
	err         string
	sel         int // the turn, in the list's order
	// selKey is the selected turn's key: the list is rebuilt whenever the
	// session's busy state changes and the running turn leads, shifting
	// every entry, so sel is kept on the same turn by this key rather
	// than by the index alone.
	selKey   turnKey
	selSet   bool // selKey names a turn, once the list has been seen
	choosing bool
	choice   int // index into choices()
	// outline is session.outline by turn number: the prompts of turns older
	// than the loaded transcript (the answer may come after the list).
	outline map[int]api.OutlineTurn
}

type rewindTurnsMsg struct {
	sessionID   string
	turns       []store.Turn
	beforeFirst bool
	err         error
}

// rewoundMsg is session.fork's answer: what it did, and the prompt that
// goes back into the composer (empty: the conversation stayed).
type rewoundMsg struct {
	ref, text, prompt string
}

func (m *Model) openRewind(it item) tea.Cmd {
	s := it.session
	switch {
	case s == nil:
		return flash("no agent has run here yet – nothing to rewind", true)
	case s.State == attention.External:
		return flash("handed off to the terminal – R takes it back into sulky first", true)
	}
	m.rew = &rewindPick{it: it, sessionID: s.ID}
	m.overlayFrom, m.view = m.view, viewRewind
	sid := s.ID
	return tea.Batch(m.loadTranscript(sid), m.loadOutline(sid, true), func() tea.Msg {
		var res api.SessionContextHistoryResult
		if err := m.call(api.MSessionContextHistory, api.Target{Session: sid}, &res); err != nil {
			return rewindTurnsMsg{sessionID: sid, err: err}
		}
		return rewindTurnsMsg{sessionID: sid, turns: res.Turns, beforeFirst: res.BeforeFirst}
	})
}

// session is the run being rewound, as the board has it now.
func (r *rewindPick) session(m *Model) store.Session {
	if cur, ok := m.itemByRef(r.it.ref); ok && cur.session != nil && cur.session.ID == r.sessionID {
		return *cur.session
	}
	return *r.it.session
}

func (m *Model) rewindList() []rewindTurn {
	r := m.rew
	if r == nil || !r.loaded {
		return nil
	}
	s := r.session(m)
	var entries []attention.Entry
	if t := m.transcripts[r.sessionID]; t != nil {
		entries = t.entries
	}
	list := rewindTurns(r.turns, entries, s.EndedAt == 0 && busy(&s), s.TurnFiles, r.beforeFirst)
	for i := range list {
		if o, ok := r.outline[list[i].number]; ok && list[i].prompt == "" && o.Prompt != "" {
			list[i].prompt, list[i].partial, list[i].promptSeq = o.Prompt, true, o.PromptSeq
		}
	}
	return list
}

// keyIndex is the index of the turn r.selKey names in list, or -1 when the
// key is not set or its turn is gone. The list shifts when the session's
// busy state changes, so the selection is kept by this key, not by index.
func (r *rewindPick) keyIndex(list []rewindTurn) int {
	if !r.selSet {
		return -1
	}
	return slices.IndexFunc(list, func(t rewindTurn) bool { return t.key() == r.selKey })
}

// syncSel keeps r.sel on the turn r.selKey names: the list is rebuilt
// whenever the session's busy state changes and the running turn leads, so
// the index alone shifts under the selection. A key not yet set takes the
// turn at r.sel. The key handler calls this before it moves or reads the
// selection; the view only reads.
func (r *rewindPick) syncSel(list []rewindTurn) {
	r.sel = clamp(r.sel, 0, max(0, len(list)-1))
	if len(list) == 0 {
		return
	}
	if !r.selSet {
		r.selKey, r.selSet = list[r.sel].key(), true
		return
	}
	if i := r.keyIndex(list); i >= 0 {
		r.sel = i
	}
}

// selIndex is the selected turn's index in list for the view: the turn
// r.selKey names when it is in the list, else r.sel clamped. It reads only
// – the key handler keeps r.sel in step with the key.
func (r *rewindPick) selIndex(list []rewindTurn) int {
	if i := r.keyIndex(list); i >= 0 {
		return i
	}
	return clamp(r.sel, 0, max(0, len(list)-1))
}

// noFiles says why only the conversation can go back ("": the files can
// too): another workspace works in the same folder (its edits would go
// back as well), or there is no git and so no snapshot.
func (m *Model) rewindNoFiles() string {
	r := m.rew
	s := r.session(m)
	if len(s.SharedWith) > 0 {
		return sharedRewind(m.titlesOfRefs(s.SharedWith))
	}
	if !r.it.ws.HasGit() {
		return "rewind is for the conversation only: without git there are no snapshots of the files"
	}
	return ""
}

// sharedRewind explains why only the conversation can be rewound in a shared
// folder.
func sharedRewind(with string) string {
	return "rewind is for the conversation only while " + with + " works in this folder: its edits would go too"
}

// choices are what can go back: only the conversation where the files
// cannot; not the files alone while a turn runs (the agent could write
// while they go back, and the daemon refuses it).
func (m *Model) rewindChoices(t rewindTurn) []rewindChoice {
	if m.rewindNoFiles() != "" {
		return []rewindChoice{rewindConversation}
	}
	s := m.rew.session(m)
	if t.running || (s.EndedAt == 0 && busy(&s)) {
		return []rewindChoice{rewindBoth, rewindConversation}
	}
	return []rewindChoice{rewindBoth, rewindConversation, rewindFiles}
}

func (m *Model) rewindKey(key string) (tea.Model, tea.Cmd) {
	r := m.rew
	if r == nil {
		m.view = m.overlayFrom
		return m, m.afterSelection()
	}
	list := m.rewindList()
	r.syncSel(list) // keep the selection on the same turn, and clamp it
	if len(list) == 0 {
		r.choosing = false
	} else if r.choosing {
		r.choice = clamp(r.choice, 0, len(m.rewindChoices(list[r.sel]))-1)
	}
	switch key {
	case "q":
		m.view, m.rew = m.overlayFrom, nil
		return m, m.afterSelection()
	case "esc":
		if r.choosing {
			r.choosing = false
			return m, nil
		}
		m.view, m.rew = m.overlayFrom, nil
		return m, m.afterSelection()
	case "j", "down", "k", "up":
		dir := 1
		if key == "k" || key == "up" {
			dir = -1
		}
		if r.choosing {
			r.choice = clamp(r.choice+dir, 0, len(m.rewindChoices(list[r.sel]))-1)
		} else if len(list) > 0 {
			r.sel = clamp(r.sel+dir, 0, len(list)-1)
			r.selKey, r.selSet = list[r.sel].key(), true
		}
		return m, nil
	case "enter":
		if len(list) == 0 {
			return m, nil
		}
		if !r.choosing {
			r.choosing, r.choice = true, 0
			return m, nil
		}
		// Send the turn the key names, looked up again in the current
		// list: it may have shifted, and a turn that is gone must not be
		// sent to – a conversation-only rewind needs no confirm.
		i := r.keyIndex(list)
		if i < 0 {
			return m, flash("the turn list changed – pick a turn again", true)
		}
		t := list[i]
		cs := m.rewindChoices(t)
		return m, m.rewind(t, cs[clamp(r.choice, 0, len(cs)-1)])
	}
	return m, nil
}

// rewind sends session.fork; a choice with files asks first, in the
// footer, since what the files hold now moves to another workspace.
func (m *Model) rewind(t rewindTurn, c rewindChoice) tea.Cmd {
	r := m.rew
	s := r.session(m)
	ref, name := r.it.ref, r.it.ws.Name
	files := c != rewindConversation
	q := api.SessionForkParams{Target: api.Target{Session: s.ID}, AfterTurn: t.after, BeforeFirst: t.first, Files: files, FilesOnly: c == rewindFiles}
	var send func(confirm bool) tea.Cmd
	send = func(confirm bool) tea.Cmd {
		p := q
		p.Confirm = confirm
		return func() tea.Msg {
			var res api.SessionForkResult
			err := m.call(api.MSessionFork, p, &res)
			if why, ok := isConfirm(err); ok && !confirm {
				return confirmMsg{label: why, verb: "rewind", fn: func() tea.Cmd { return send(true) }}
			}
			if err != nil {
				return flashMsg{err.Error(), true}
			}
			out := rewoundMsg{ref: ref, text: rewoundText(res, t, c, name)}
			if c != rewindFiles {
				out.prompt = t.prompt
				if t.partial && t.promptSeq > 0 {
					// Only the outline's first line is known here: the
					// composer gets the whole prompt.
					var tr api.SessionTranscriptResult
					if m.call(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Session: s.ID}, Limit: 1, BeforeSeq: t.promptSeq + 1}, &tr) == nil &&
						len(tr.Entries) == 1 && tr.Entries[0].Seq == t.promptSeq && tr.Entries[0].Kind == attention.KindPrompt {
						out.prompt = tr.Entries[0].Text
					}
				}
			}
			return out
		}
	}
	if !files {
		return send(false)
	}
	what := "the files"
	if t.restores > 0 {
		what = plural(t.restores, "file")
	}
	return m.confirm(fmt.Sprintf("rewind %s to %s? the files as they are now move to %s-before-rewind", what, t.filesTo(), name),
		"rewind", func() tea.Cmd { return send(true) })
}

// filesTo is where the files go back to: "where turn 6 ended", "before
// turn 1".
func (t rewindTurn) filesTo() string {
	if t.first {
		return "before turn 1"
	}
	return fmt.Sprintf("where turn %d ended", t.before)
}

// rewoundText says what session.fork did: how the conversation went on
// and where the files from before are.
func rewoundText(res api.SessionForkResult, t rewindTurn, c rewindChoice, name string) string {
	var parts []string
	if c != rewindFiles {
		switch res.Method {
		case api.ForkMethodTranscript:
			parts = append(parts, fmt.Sprintf("the agent cannot fork: a new run with the conversation up to turn %d", t.before))
		case api.ForkMethodWhole:
			parts = append(parts, "the agent forked the whole conversation")
		case api.ForkMethodNew:
			parts = append(parts, fmt.Sprintf("a new run, as before turn 1 · %s stay in the earlier run", turnSpan(1, t.last)))
		default:
			parts = append(parts, fmt.Sprintf("rewound to before turn %d · %s stay in the earlier run", t.number, turnSpan(t.number, t.last)))
		}
		if res.Note != "" {
			parts = append(parts, res.Note)
		}
	}
	if c != rewindConversation {
		n := 0
		for _, ps := range res.Restored {
			n += len(ps)
		}
		parts = append(parts, plural(n, "file")+" went back")
		w := name + "-before-rewind"
		if res.Workspace != nil {
			w = res.Workspace.Name
		}
		parts = append(parts, "the files from before are in "+w)
	}
	return strings.Join(parts, " · ")
}

// turnSpan: "turn 7", "turns 7–8".
func turnSpan(from, to int) string {
	if to <= from {
		return fmt.Sprintf("turn %d", from)
	}
	return fmt.Sprintf("turns %d–%d", from, to)
}

func (m *Model) applyRewound(msg rewoundMsg) tea.Cmd {
	m.rew = nil
	m.view = m.overlayFrom
	if m.view == viewOverview {
		m.selectRef = msg.ref // the workspace's row, with its new run
	}
	cmds := []tea.Cmd{m.fetchSnapshot(), flash(msg.text, false)}
	if msg.prompt != "" {
		if it, ok := m.itemByRef(msg.ref); ok {
			cmds = append(cmds, m.startInput(inputPrompt, it, ""))
			m.ta.SetValue(msg.prompt)
			m.ta.CursorEnd()
			m.resizeComposer()
		}
	}
	return tea.Batch(cmds...)
}

// rewindView is z over the pane: the turns, or what goes back.
func (m *Model) rewindView(w, h int) string {
	r := m.rew
	if r == nil {
		return ""
	}
	title := wsTitle(r.it.ws)
	out := []string{truncate(sAccent.Render("Rewind")+sDim.Render(" · "+title), w)}
	list := m.rewindList()
	switch {
	case r.err != "":
		return fit(strings.Join(append(out, "", sErr.Render(truncate("! could not load the turns: "+r.err, w))), "\n"), w, h)
	case !r.loaded:
		return fit(strings.Join(append(out, "", sDim.Render("loading…")), "\n"), w, h)
	case len(list) == 0:
		out = append(out, "", sDim.Render(wrap("nothing to rewind yet – a rewind goes back to before a turn after the first, or before the first where its files were saved before it", w)))
		return fit(strings.Join(out, "\n"), w, h)
	}
	sel := r.selIndex(list) // the view reads the selection, it does not set it
	if r.choosing {
		out = append(out, m.rewindChoiceLines(list, w)...)
		return fit(strings.Join(out, "\n"), w, h)
	}
	out = append(out, sDim.Render(truncate("to before which prompt? newest first", w)), "")
	rows := make([]string, len(list))
	for i, t := range list {
		rows[i] = rewindRow(t, w, i == sel)
	}
	// Keep the selected turn in view: two lines above the rows, two below.
	room := max(1, h-len(out)-2)
	top := clamp(sel-room+1, 0, max(0, len(rows)-room))
	out = append(out, rows[top:min(len(rows), top+room)]...)
	out = append(out, "", sDim.Render(truncate("the run so far is never lost: it stops and stays readable", w)))
	return fit(strings.Join(out, "\n"), w, h)
}

// rewindRow: "▶ turn 7  Tax should be rounded per order…   3 files".
func rewindRow(t rewindTurn, w int, selected bool) string {
	tail := plural(t.files, "file")
	switch {
	case t.running:
		tail = "now"
	case t.files == 0:
		tail = "no files"
	}
	const numW, tailW = 8, 8
	pw := max(4, w-2-numW-2-tailW)
	prompt := oneLine(t.prompt)
	num := fmt.Sprintf("turn %d", t.number)
	right := strings.Repeat(" ", max(0, tailW-len(tail))) + tail
	if selected {
		plain := "▶ " + cell(num, numW) + cell(prompt, pw) + "  " + right
		if noColor() {
			return truncate("> "+strings.TrimPrefix(plain, "▶ "), w)
		}
		return sSel.Render(cell(plain, w))
	}
	return truncate("  "+sDim.Render(cell(num, numW))+cell(prompt, pw)+"  "+sDim.Render(right), w)
}

var rewindWords = map[rewindChoice]string{rewindBoth: "conversation and files", rewindConversation: "conversation only", rewindFiles: "files only"}

// rewindFirstWords name the choices before the first turn: there is no
// conversation to fork, the agent starts a new run.
var rewindFirstWords = map[rewindChoice]string{rewindBoth: "new run and files", rewindConversation: "new run only", rewindFiles: "files only"}

// rewindChoiceLines is the second step: the prompt gone back to, the
// choices with what each does, then what happens in words.
func (m *Model) rewindChoiceLines(list []rewindTurn, w int) []string {
	r := m.rew
	t := list[r.selIndex(list)]
	cs := m.rewindChoices(t)
	choice := clamp(r.choice, 0, len(cs)-1) // the view reads the choice, it does not set it
	quoted := "“" + truncate(oneLine(t.prompt), max(4, w-21)) + "”"
	if t.prompt == "" {
		quoted = ""
	}
	out := []string{truncate(sDim.Render(fmt.Sprintf("to before turn %d: ", t.number))+quoted, w), ""}
	files := plural(t.restores, "file")
	if t.restores == 0 {
		files = "the files"
	}
	words := rewindWords
	what := map[rewindChoice]string{
		rewindBoth:         fmt.Sprintf("both go back to where turn %d ended", t.before),
		rewindConversation: "the agent forgets " + turnSpan(t.number, t.last) + "; files stay",
		rewindFiles:        files + " go back; the agent remembers",
	}
	if t.first {
		words = rewindFirstWords
		what[rewindBoth] = "a new run; the files go back too"
		what[rewindConversation] = "a new run without " + turnSpan(t.number, t.last) + "; files stay"
	}
	noFiles := m.rewindNoFiles()
	if noFiles != "" {
		what[rewindConversation] = strings.TrimSuffix(what[rewindConversation], "; files stay")
	}
	const wordW = 24
	for i, c := range cs {
		if i == choice {
			plain := "▶ " + cell(words[c], wordW) + what[c]
			if noColor() {
				out = append(out, truncate("> "+cell(words[c], wordW)+what[c], w))
			} else {
				out = append(out, sSel.Render(cell(plain, w)))
			}
			continue
		}
		out = append(out, truncate("  "+cell(words[c], wordW)+sDim.Render(what[c]), w))
	}
	out = append(out, "")
	bullet := func(s string) []string {
		var ls []string
		for i, l := range strings.Split(ansi.Wrap(s, max(10, w-2), ""), "\n") {
			l = strings.TrimSpace(l)
			if i == 0 {
				ls = append(ls, sDim.Render("· "+l))
			} else {
				ls = append(ls, sDim.Render("  "+l))
			}
		}
		return ls
	}
	name := r.it.ws.Name + "-before-rewind"
	prompt := fmt.Sprintf("turn %d’s prompt goes back into the composer", t.number)
	// Before the first turn the agent has nothing to fork: a new run.
	fresh := "a new run starts here without the conversation"
	if noFiles != "" {
		for i, l := range strings.Split(ansi.Wrap(noFiles, max(10, w-2), ""), "\n") {
			l = strings.TrimSpace(l)
			if i == 0 {
				out = append(out, sWarn.Render("⚠")+" "+l)
			} else {
				out = append(out, "  "+l)
			}
		}
		out = append(out, "")
		out = append(out, bullet(prompt)...)
		if t.first {
			out = append(out, bullet(fresh)...)
		}
		stays := "the files stay as they are"
		if len(r.session(m).SharedWith) > 0 {
			stays = "the folder stays as it is, for both workspaces"
		}
		return append(out, bullet(stays)...)
	}
	out = append(out, sBold.Render("what happens"))
	moved := fmt.Sprintf("%s go back to %s; the files as they are now stay in a new workspace, %s", files, t.filesTo(), name)
	switch cs[choice] {
	case rewindBoth:
		out = append(out, bullet(prompt+", to send or change")...)
		if t.first {
			out = append(out, bullet(fresh)...)
		}
		out = append(out, bullet(moved)...)
		out = append(out, bullet("the run so far stops and stays readable under earlier runs")...)
	case rewindConversation:
		out = append(out, bullet(prompt+", to send or change")...)
		if t.first {
			out = append(out, bullet(fresh)...)
		}
		out = append(out, bullet("the files stay as they are")...)
		out = append(out, bullet("the run so far stops and stays readable under earlier runs")...)
	case rewindFiles:
		out = append(out, bullet(moved)...)
		out = append(out, bullet("the conversation goes on in this run")...)
	}
	return out
}
