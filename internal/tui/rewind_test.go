package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
)

// The list goes newest first, from the second turn on (the first too with
// a snapshot from before it), with each turn's prompt and the files from
// it on; a running turn leads.
func TestRewindTurns(t *testing.T) {
	es, turns := stagedRun(roundTaxTurns, time.Hour)
	list := rewindTurns(turns, es, false, 0, false)
	if len(list) != 7 || list[0].number != 8 || list[6].number != 2 {
		t.Fatalf("turns 8 to 2, newest first: %+v", list)
	}
	seven := list[1]
	if seven.prompt != roundTaxTurns[6].prompt || seven.after != turns[5].Seq || seven.before != 6 || seven.files != 3 || seven.restores != 3 || seven.last != 8 {
		t.Fatalf("turn 7: %+v", seven)
	}
	if four := list[4]; four.number != 4 || four.restores != 6 {
		t.Fatalf("turn 4 takes back its files and the later ones': %+v", four)
	}
	// A turn runs after the eighth: it leads, counted as Session.turn_files says.
	es = append(es, attention.Entry{Seq: int64(len(es) + 1), Kind: kP, Text: "Round the shipping too"})
	list = rewindTurns(turns, es, true, 2, false)
	if r := list[0]; !r.running || r.number != 9 || r.after != turns[7].Seq || r.prompt != "Round the shipping too" || list[1].restores != 2 || r.last != 9 {
		t.Fatalf("running turn: %+v, then %+v", r, list[1])
	}
	if got := rewindTurns(turns[:1], es, false, 0, false); len(got) != 0 {
		t.Fatalf("one turn: nothing to go back before: %+v", got)
	}

	// Before the first turn: listed last, after_turn 0, every file since.
	list = rewindTurns(turns, es, false, 0, true)
	if one := list[len(list)-1]; len(list) != 8 || !one.first || one.number != 1 || one.after != 0 || one.prompt != roundTaxTurns[0].prompt || one.restores != 6 || one.last != 8 {
		t.Fatalf("turn 1: %+v", one)
	}
	if got := rewindTurns(turns[:1], es, false, 0, true); len(got) != 1 || !got[0].first {
		t.Fatalf("one turn, before it: %+v", got)
	}
	// The first turn still running: it alone.
	first := []attention.Entry{{Seq: 1, Kind: kP, Text: "Look at the cart"}}
	if got := rewindTurns(nil, first, true, 1, true); len(got) != 1 || !got[0].first || !got[0].running || got[0].after != 0 || got[0].prompt != "Look at the cart" {
		t.Fatalf("the first turn running: %+v", got)
	}
	if got := rewindTurns(nil, first, true, 1, false); len(got) != 0 {
		t.Fatalf("the first turn running, no snapshot before it: %+v", got)
	}
}

func rewindModel(t *testing.T, ps []projSpec) (*Model, *recConn) {
	t.Helper()
	m, r := conceptModel(t, ps)
	pick(m, "inbox", "shop/round-tax")
	drive(t, m, m.afterSelection(), 0)
	return m, r
}

// z, a turn, conversation and files: the footer asks, y forks after the
// turn before with the files, the prompt goes back into the composer.
func TestRewindWithFiles(t *testing.T) {
	m, r := rewindModel(t, rewindDay())
	_, turns := stagedRun(roundTaxTurns, time.Hour)
	key(t, m, "z")
	v := ansi.Strip(m.render())
	if m.view != viewRewind || !strings.Contains(v, "to before which prompt? newest first") || !strings.Contains(v, "turn 7  Tax should be rounded") || !strings.Contains(v, "turn 1  Look at the cart") {
		t.Fatalf("z: every turn, the first too:\n%s", v)
	}
	key(t, m, "j", "enter")
	v = ansi.Strip(m.render())
	for _, want := range []string{"to before turn 7:", "conversation and files  both go back to where turn 6 ended", "the agent forgets turns 7–8; files stay",
		"files only              3 files go back", "round-tax-before-rewind", "↩ rewind", "esc back to the prompts"} {
		if !strings.Contains(v, want) {
			t.Fatalf("step two misses %q:\n%s", want, v)
		}
	}
	key(t, m, "enter")
	if m.mode != inputConfirm || m.confirmText != "rewind 3 files to where turn 6 ended? the files as they are now move to round-tax-before-rewind" {
		t.Fatalf("files ask first: %v %q", m.mode, m.confirmText)
	}
	if p := r.find(api.MSessionFork); len(p) != 0 {
		t.Fatalf("forked before the confirm: %v", p)
	}
	key(t, m, "y")
	p := r.find(api.MSessionFork)
	if len(p) != 1 || !strings.Contains(p[0], fmt.Sprintf(`"after_turn":%d`, turns[5].Seq)) || !strings.Contains(p[0], `"files":true`) ||
		!strings.Contains(p[0], `"confirm":true`) || strings.Contains(p[0], "files_only") {
		t.Fatalf("fork: %v", p)
	}
	if m.view != viewOverview || m.rew != nil || m.mode != inputPrompt || m.ta.Value() != roundTaxTurns[6].prompt {
		t.Fatalf("after the fork: view %v, mode %v, composer %q", m.view, m.mode, m.ta.Value())
	}
	if !strings.Contains(m.flash, "rewound to before turn 7 · turns 7–8 stay in the earlier run · 3 files went back · the files from before are in round-tax-before-rewind") {
		t.Fatalf("result: %q", m.flash)
	}
}

// Before turn 1 (the last row): no conversation to fork, so the choices
// say a new run; with the files the footer asks, then session.fork goes
// with before_first and no after_turn, and turn 1's prompt goes back.
func TestRewindBeforeFirst(t *testing.T) {
	m, r := rewindModel(t, rewindDay())
	key(t, m, "z", "j", "j", "j", "j", "j", "j", "j", "enter")
	v := ansi.Strip(m.render())
	for _, want := range []string{"to before turn 1:", "new run and files       a new run; the files go back too",
		"new run only            a new run without turns 1–8; files stay", "files only              6 files go back", "a new run starts here without the conversation"} {
		if !strings.Contains(v, want) {
			t.Fatalf("before turn 1 misses %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "conversation only") || strings.Contains(v, "where turn 0 ended") {
		t.Fatalf("before turn 1 offers a fork:\n%s", v)
	}
	key(t, m, "enter")
	if m.mode != inputConfirm || m.confirmText != "rewind 6 files to before turn 1? the files as they are now move to round-tax-before-rewind" {
		t.Fatalf("files ask first: %v %q", m.mode, m.confirmText)
	}
	key(t, m, "y")
	p := r.find(api.MSessionFork)
	if len(p) != 1 || !strings.Contains(p[0], `"before_first":true`) || strings.Contains(p[0], "after_turn") || !strings.Contains(p[0], `"files":true`) {
		t.Fatalf("fork: %v", p)
	}
	if m.mode != inputPrompt || m.ta.Value() != roundTaxTurns[0].prompt {
		t.Fatalf("turn 1's prompt goes back: mode %v, %q", m.mode, m.ta.Value())
	}
	if got := rewoundText(api.SessionForkResult{Method: api.ForkMethodNew}, rewindTurn{number: 1, first: true, last: 8}, rewindConversation, "round-tax"); got != "a new run, as before turn 1 · turns 1–8 stay in the earlier run" {
		t.Fatalf("result: %q", got)
	}
}

// Conversation only goes without a confirm; files only keeps the
// conversation and opens no composer; esc steps back, then closes.
func TestRewindChoices(t *testing.T) {
	m, r := rewindModel(t, rewindDay())
	key(t, m, "z", "j", "enter", "j", "enter")
	p := r.find(api.MSessionFork)
	if m.mode != inputPrompt || len(p) != 1 || strings.Contains(p[0], "files") || strings.Contains(p[0], "confirm") {
		t.Fatalf("conversation only: mode %v, %v", m.mode, p)
	}
	key(t, m, "esc")

	m, r = rewindModel(t, rewindDay())
	key(t, m, "z", "j", "enter", "j", "j", "enter", "y")
	if p := r.find(api.MSessionFork); len(p) != 1 || !strings.Contains(p[0], `"files_only":true`) || m.mode != inputNone {
		t.Fatalf("files only: mode %v, %v", m.mode, p)
	}
	if !strings.HasPrefix(m.flash, "3 files went back") {
		t.Fatalf("files only says no word of the conversation: %q", m.flash)
	}

	m, _ = rewindModel(t, rewindDay())
	key(t, m, "z", "enter", "esc")
	if m.view != viewRewind || m.rew.choosing {
		t.Fatal("esc in step two goes back to the prompts")
	}
	key(t, m, "esc")
	if m.view != viewOverview || m.rew != nil {
		t.Fatal("esc on the prompts closes rewind")
	}
}

// While a turn runs, the files alone are not offered.
func TestRewindWhileRunning(t *testing.T) {
	ps := rewindDay()
	s := *ps[0].ws[0].sess
	s.State = attention.Running
	ps[0].ws[0].sess = &s
	m, _ := conceptModel(t, ps)
	pick(m, "board", "shop/round-tax")
	drive(t, m, m.afterSelection(), 0)
	key(t, m, "z", "j", "enter")
	list := m.rewindList()
	if cs := m.rewindChoices(list[m.rew.sel]); len(cs) != 2 || cs[1] != rewindConversation {
		t.Fatalf("choices while a turn runs: %v", cs)
	}
	if v := ansi.Strip(m.render()); strings.Contains(v, "files only") {
		t.Fatalf("files only is offered while a turn runs:\n%s", v)
	}
}

// startRunningTurn makes the run's session start a turn while the rewind
// is open, the way a busy change would: the session runs (with files) and
// a prompt lands after the last turn, so rewindList gains a running turn
// at the top and every entry shifts by one.
func startRunningTurn(t *testing.T, m *Model) {
	t.Helper()
	r := m.rew
	ref, sid := r.it.ref, r.sessionID
	found := false
	for i := range m.status.Rows {
		if s := m.status.Rows[i].Session; s != nil && s.ID == sid && m.status.Rows[i].Workspace.Ref() == ref {
			s.State, s.TurnFiles = attention.Running, 2
			found = true
		}
	}
	if !found {
		t.Fatalf("the board has no row for session %s", sid)
	}
	tr := m.transcripts[sid]
	if tr == nil {
		t.Fatal("the transcript is not loaded")
	}
	last := int64(0)
	for _, tn := range r.turns {
		if tn.Seq > last {
			last = tn.Seq
		}
	}
	tr.entries = append(tr.entries, attention.Entry{Seq: last + 1, Kind: attention.KindPrompt, Text: "Round the shipping too"})
}

// Selecting a turn and then the session starting one: the list gains a
// running turn at the top and every entry shifts by one, but the confirm
// still targets the turn that was selected, not its new neighbour.
func TestRewindKeepsSelectionByTurn(t *testing.T) {
	m, r := rewindModel(t, rewindDay())
	_, turns := stagedRun(roundTaxTurns, time.Hour)
	key(t, m, "z") // the run's turns, newest first
	key(t, m, "j") // turn 7
	startRunningTurn(t, m)
	if list := m.rewindList(); len(list) != 9 || !list[0].running {
		t.Fatalf("a running turn should lead a list of nine now: %+v", list)
	}
	key(t, m, "enter") // choose what goes back
	key(t, m, "j")     // conversation only: files are not offered while a turn runs
	key(t, m, "enter") // send it
	p := r.find(api.MSessionFork)
	if len(p) != 1 || !strings.Contains(p[0], fmt.Sprintf(`"after_turn":%d`, turns[5].Seq)) {
		t.Fatalf("the fork should go back before turn 7 (after_turn %d), not its neighbour: %v", turns[5].Seq, p)
	}
}

// The view reads the selection, it does not write it: rendering with an
// out-of-range r.sel leaves it alone; the key handler clamps it.
func TestRewindViewLeavesSelection(t *testing.T) {
	m, _ := rewindModel(t, rewindDay())
	key(t, m, "z")
	m.rew.sel = 99 // out of range: the list has eight turns
	m.render()
	if m.rew.sel != 99 {
		t.Fatalf("rendering clamped r.sel: %d", m.rew.sel)
	}
	key(t, m, "j")
	if m.rew.sel != 7 {
		t.Fatalf("the key handler clamps r.sel to the last turn: %d", m.rew.sel)
	}
}

// When another workspace shares the folder, both the rewind menu and
// the pane offer conversation-only rewind.
func TestRewindShared(t *testing.T) {
	m, r := conceptModel(t, rewindSharedDay())
	pick(m, "inbox", "shop/invoice")
	drive(t, m, m.afterSelection(), 0)
	if v := ansi.Strip(m.render()); !strings.Contains(strings.Join(strings.Fields(v), " "), "rewind is for the conversation only while Fix login") {
		t.Fatalf("the pane misses the warning:\n%s", v)
	}
	key(t, m, "z", "enter")
	v := ansi.Strip(m.render())
	if !strings.Contains(v, "conversation only       the agent forgets turn 2") || strings.Contains(v, "conversation and files") || strings.Contains(v, "files only") ||
		!strings.Contains(v, "the folder stays as it is, for both workspaces") {
		t.Fatalf("shared folder:\n%s", v)
	}
	key(t, m, "enter")
	if p := r.find(api.MSessionFork); len(p) != 1 || strings.Contains(p[0], "files") {
		t.Fatalf("fork: %v", p)
	}
}

// z with nothing to go back to says so.
func TestRewindNothing(t *testing.T) {
	m, _ := conceptModel(t, busyDay())
	pick(m, "board", "shop/old-banner")
	key(t, m, "z")
	if m.view == viewRewind || !strings.Contains(m.flash, "nothing to rewind") {
		t.Fatalf("no run: view %v, %q", m.view, m.flash)
	}
	pick(m, "board", "shop/checkout-v2") // three turns; the transcript has only the first one's prompt
	key(t, m, "z")
	if v := ansi.Strip(m.render()); m.view != viewRewind || !strings.Contains(v, "turn 3") {
		t.Fatalf("checkout-v2:\n%s", v)
	}
}

// d with a run: all turns first, t/T walk the rail (wrapping), each row
// asks its scope; below 100 columns the title counts the turns.
func TestDiffRail(t *testing.T) {
	m, r := rewindModel(t, rewindDay())
	_, turns := stagedRun(roundTaxTurns, time.Hour)
	pane := len(r.find(api.MWorkspaceDiff)) // the pane's own: its edits' line counts
	key(t, m, "d")
	rail := m.diffRail
	if m.view != viewDiff || rail == nil || rail.at != 0 {
		t.Fatalf("d: view %v, rail %+v", m.view, rail)
	}
	var rows []string
	for _, row := range rail.rows {
		rows = append(rows, fmt.Sprintf("%s%d", row.scope, row.number))
	}
	if got := strings.Join(rows, " "); got != "session0 turn7 turn6 turn4 base0" || fmt.Sprint(rail.quiet) != "[1 2 3 5 8]" {
		t.Fatalf("rail %s, quiet %v", got, rail.quiet)
	}
	if p := r.find(api.MWorkspaceDiff)[pane:]; len(p) != 1 || !strings.Contains(p[0], `"scope":"session"`) || !strings.Contains(p[0], `"session":"r1"`) {
		t.Fatalf("d asks %v", p)
	}
	v := ansi.Strip(m.render())
	for _, want := range []string{"all turns · 5 files", "▶ all turns", "turn 7  Tax should", "turns 1–3, 5 and 8 changed no files", "the branch against main", "turns 1–8 of this run", "t/T turn"} {
		if !strings.Contains(v, want) {
			t.Fatalf("all turns misses %q:\n%s", want, v)
		}
	}
	key(t, m, "t")
	p := r.find(api.MWorkspaceDiff)[pane:]
	if len(p) != 2 || !strings.Contains(p[1], `"scope":"turn"`) || !strings.Contains(p[1], fmt.Sprintf(`"turn":%d`, turns[6].Seq)) {
		t.Fatalf("t asks %v", p)
	}
	if v := ansi.Strip(m.render()); !strings.Contains(v, "turn 7 · 3 files") || !strings.Contains(v, "▶ turn 7") || strings.Contains(v, "CartTotals") {
		t.Fatalf("turn 7:\n%s", v)
	}
	m.Update(tea.WindowSizeMsg{Width: 90, Height: 20})
	if v := ansi.Strip(m.render()); !strings.Contains(v, "turn 7 of 8") || strings.Contains(v, "Turns") {
		t.Fatalf("90 columns:\n%s", v)
	}
	key(t, m, "T", "T")
	if rail.at != len(rail.rows)-1 || !strings.Contains(ansi.Strip(m.render()), "the branch against main") {
		t.Fatalf("T from all turns wraps to the branch: at %d", rail.at)
	}
	// An answer for a row left since is dropped.
	m.Update(diffMsg{title: "old", step: true, gen: m.diffGen - 1})
	if m.diffTitle == "old" {
		t.Fatal("a stale row's diff replaced the current one")
	}
	key(t, m, "esc")
	if m.view != viewOverview {
		t.Fatalf("esc: view %v", m.view)
	}
}

// Without a run there is no rail: the branch as before, t says why.
func TestDiffWithoutRun(t *testing.T) {
	m, r := conceptModel(t, busyDay())
	pick(m, "board", "shop/old-banner")
	key(t, m, "d")
	if m.view != viewDiff || m.diffRail != nil {
		t.Fatalf("view %v, rail %v", m.view, m.diffRail)
	}
	if p := r.find(api.MWorkspaceDiff); len(p) != 1 || strings.Contains(p[0], "scope") {
		t.Fatalf("d asks %v", p)
	}
	key(t, m, "t")
	if !strings.Contains(m.flash, "no turn rail") || m.view != viewDiff {
		t.Fatalf("t without a rail: %q", m.flash)
	}
}

func TestQuietText(t *testing.T) {
	for in, want := range map[string]string{
		"5":         "turn 5 changed no files",
		"1 2 3 5 8": "turns 1–3, 5 and 8 changed no files",
		"2 3":       "turns 2–3 changed no files",
		"1 3":       "turns 1 and 3 changed no files",
	} {
		var nums []int
		for _, f := range strings.Fields(in) {
			var n int
			fmt.Sscan(f, &n)
			nums = append(nums, n)
		}
		if got := quietText(nums); got != want {
			t.Errorf("%v: %q, want %q", nums, got, want)
		}
	}
}

// overlay replaces cells by visible width and leaves the styles on either
// side whole.
func TestOverlay(t *testing.T) {
	red := lipgloss.NewStyle().Foreground(cRed)
	bg := []string{red.Render("0123456789"), "abcdefghij", "short"}
	out := overlay(bg, []string{sBold.Render("XY"), "Z", "QQ"}, 0, 3)
	for i, want := range []string{"012XY56789", "abcZefghij", "shoQQ"} {
		if got := ansi.Strip(out[i]); got != want {
			t.Errorf("line %d: %q, want %q", i, got, want)
		}
	}
	out = overlay(bg, []string{"--"}, 2, 7)
	if got := ansi.Strip(out[2]); got != "short  --" {
		t.Errorf("past a short line: %q", got)
	}
	if got := overlay(bg, []string{"x"}, 5, 0); strings.Join(got, "") != strings.Join(bg, "") {
		t.Error("a box below the screen changed it")
	}
}

// Help stands over the view it came from from 80 columns on, behind it
// the view's text; below 80 it takes the screen; keys only scroll or
// close it.
func TestHelpOverlay(t *testing.T) {
	m, r := conceptModel(t, nil)
	pick(m, "inbox", "shop/round-tax")
	drive(t, m, m.afterSelection(), 0)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 45})
	key(t, m, "?")
	v := ansi.Strip(m.render())
	lines := strings.Split(v, "\n")
	if !strings.Contains(lines[2], "┌") || !strings.Contains(v, "sulky ui – keys") || !strings.Contains(v, "Inbox keys first") ||
		!strings.Contains(v, "Needs you") || !strings.Contains(lines[0], "needs you") || !strings.Contains(lines[len(lines)-1], "? or esc closes") {
		t.Fatalf("help over the Inbox:\n%s", v)
	}
	if !strings.Contains(v, "Navigation") || !strings.Contains(v, "Workspace") || strings.Index(lines[4], "Navigation") > 30 {
		t.Fatalf("two columns at 160:\n%s", v)
	}
	before := len(r.find(api.MApprovalDecide))
	key(t, m, "a")
	if m.view != viewOverview || len(r.find(api.MApprovalDecide)) != before {
		t.Fatal("a key in help reached the view behind")
	}
	m.Update(tea.WindowSizeMsg{Width: 78, Height: 16})
	key(t, m, "?")
	if v := ansi.Strip(m.render()); strings.Contains(v, "┌") || !strings.HasPrefix(strings.Split(v, "\n")[1], "sulky ui – keys") {
		t.Fatalf("below 80 columns help takes the screen:\n%s", v)
	}
}

// The model's clock pins what it shows: a reset time and ages.
func TestPinnedClock(t *testing.T) {
	m, _ := conceptModel(t, busyDay())
	pick(m, "inbox", "shop/fix-tax")
	drive(t, m, m.afterSelection(), 0)
	at := galleryNow.Add(23 * time.Minute).Format("15:04")
	if v := ansi.Strip(m.render()); !strings.Contains(v, "resets in 23m ("+at+")") || !strings.Contains(v, "fix-tax") {
		t.Fatalf("reset time from the pinned clock:\n%s", v)
	}
	m.now = func() time.Time { return galleryNow.Add(10 * time.Minute) }
	if v := ansi.Strip(m.render()); !strings.Contains(v, "resets in 13m ("+at+")") {
		t.Fatalf("ten minutes on:\n%s", v)
	}
	if got := ago(before(3*time.Minute), galleryNow); got != "3m" {
		t.Fatalf("ago: %q", got)
	}
}
