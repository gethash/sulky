package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
)

// runsModel is the pane of “Round tax per order” with the day's entries.
func runsModel(t *testing.T, data func() []projSpec) *Model {
	t.Helper()
	g := &galleryConn{events: make(chan api.Event)}
	g.load(data())
	g.loadConcept()
	m := newTestModel(func() (Conn, error) { return &countConn{Conn: g}, nil })
	m.Update(tea.WindowSizeMsg{Width: 150, Height: 70})
	drive(t, m, m.Init(), 0)
	pick(m, "inbox", "shop/round-tax")
	drive(t, m, m.afterSelection(), 0)
	return m
}

// trailOf draws a trail of entries and says what it shows, plain.
func trailOf(t *testing.T, es []attention.Entry, now time.Time) string {
	t.Helper()
	for i := range es {
		es[i].Seq = int64(i + 1)
	}
	ac := trailCtx{now: now}
	return ansi.Strip(renderRuns([]run{{entries: es}}, "", ac, 90, 60))
}

func prompt() attention.Entry { return attention.Entry{Kind: kP, Text: "go", TS: at(20 * time.Minute)} }

func TestFoldCountsAndWords(t *testing.T) {
	es := append([]attention.Entry{prompt()}, firstSeven(11*time.Minute)...)
	es = append(es, editEntry("e", 5*time.Minute), execEntry("x", "go test ./...", 4*time.Minute, time.Second),
		attention.Entry{Kind: attention.KindTurnEnd, Text: "end_turn", TS: at(3 * time.Minute)})
	got := trailOf(t, es, time.Time{})
	want := " ┌ Ran 4 commands · read 3 files · 12 s\n ├ Edit src/cart/tax.ts +12 −3\n └ Ran go test ./..."
	if !strings.Contains(got, want) {
		t.Fatalf("trail:\n%s", got)
	}
}

// 1 or 2 calls stay lines; an edit splits a run so each side is counted
// alone; three fold again after it.
func TestFoldNeedsThreeCalls(t *testing.T) {
	es := []attention.Entry{prompt(),
		execEntry("a", "ls", 9*time.Minute, time.Second), execEntry("b", "pwd", 8*time.Minute, time.Second),
		editEntry("e", 7*time.Minute),
		execEntry("c", "one", 6*time.Minute, time.Second), execEntry("d", "two", 5*time.Minute, time.Second), readEntry("f", "x.go", 4*time.Minute),
		attention.Entry{Kind: attention.KindTurnEnd, Text: "end_turn", TS: at(3 * time.Minute)}}
	got := trailOf(t, es, time.Time{})
	for _, want := range []string{" ┌ Ran ls\n ├ Ran pwd\n ├ Edit src/cart/tax.ts +12 −3\n", " └ Ran 2 commands · read 1 file · "} {
		if !strings.Contains(got, want) {
			t.Errorf("trail lacks %q:\n%s", want, got)
		}
	}
	// A call that names no kind cannot be counted: it stays a line.
	k := execEntry("g", "x", 2*time.Minute, time.Second)
	k.ToolKind = ""
	one, two := k, k
	one.ToolCallID, two.ToolCallID = "h", "i"
	got = trailOf(t, []attention.Entry{prompt(), k, one, two}, time.Time{})
	if strings.Contains(got, "Ran 3") || strings.Contains(got, "other") {
		t.Errorf("calls of no kind folded:\n%s", got)
	}
}

// A failure, a request that waits and the other words: other kinds count as
// the app counts them.
func TestFoldKeepsFailedAndCountsKinds(t *testing.T) {
	search := readEntry("s", "x", 8*time.Minute)
	search.ToolKind, search.Text = "search", "Grep foo"
	fetch := readEntry("f", "x", 7*time.Minute)
	fetch.ToolKind, fetch.Text = "fetch", "Fetch https://example.org"
	think := readEntry("o", "x", 6*time.Minute)
	think.ToolKind, think.Text = "other", "Tool"
	bad := execEntry("b", "make", 5*time.Minute, time.Second)
	bad.ToolStatus = "failed"
	es := []attention.Entry{prompt(), search, fetch, think, bad,
		{Kind: attention.EntryToolFailed, Text: "failed Ran make – exited 2", ToolCallID: "b", TS: at(5 * time.Minute)},
		{Kind: attention.KindTurnEnd, Text: "end_turn", TS: at(3 * time.Minute)}}
	got := trailOf(t, es, time.Time{})
	if !strings.Contains(got, " ┌ 1 search · 1 fetch · 1 other tool · ") || !strings.Contains(got, " · 1 failed\n └ failed Ran make – exited 2") {
		t.Fatalf("trail:\n%s", got)
	}
}

// While the turn runs the head counts the ended calls, its clock runs to
// now, and the call in flight (or the newest) stays a line.
func TestFoldWhileTheTurnRuns(t *testing.T) {
	now := galleryNow
	calls := firstSeven(11 * time.Second)
	last := calls[len(calls)-1]
	last.ToolStatus, last.EndedTS = "in_progress", 0
	calls[len(calls)-1] = last
	got := trailOf(t, append([]attention.Entry{prompt()}, calls...), now)
	if want := " ┌ Ran 3 commands · read 3 files · 11 s\n └ Ran git status --short"; !strings.Contains(got, want) {
		t.Fatalf("running:\n%s", got)
	}
	// Two calls are lines; the third starts the fold and is the line under it.
	got = trailOf(t, append([]attention.Entry{prompt()}, calls[:2]...), now)
	if strings.Contains(got, "Ran 2 commands") {
		t.Fatalf("two calls folded:\n%s", got)
	}
	three := append([]attention.Entry{prompt()}, calls[:3]...)
	three[3].ToolStatus, three[3].EndedTS = "in_progress", 0
	got = trailOf(t, three, now)
	if want := " ┌ Ran 2 commands · "; !strings.Contains(got, want) || !strings.Contains(got, " └ Read src/cart/tax.ts") {
		t.Fatalf("the third call:\n%s", got)
	}
	// Between two calls the newest stays a line too.
	four := append([]attention.Entry{prompt()}, calls[:4]...)
	four[4].ToolStatus = "completed"
	got = trailOf(t, four, now)
	if !strings.Contains(got, " ┌ Ran 2 commands · read 1 file · ") || !strings.Contains(got, " └ Read src/cart/round.ts") {
		t.Fatalf("the newest call:\n%s", got)
	}
}

// O walks a run as one node; enter opens it, its calls are nodes, ← on a call
// goes up to the head, ← on the head closes it.
func TestFoldWalk(t *testing.T) {
	m := runsModel(t, commandRunsDay)
	key(t, m, "O")
	if m.walk.sel != "c9" {
		t.Fatalf("O stands on %s", m.walk.sel)
	}
	key(t, m, "k", "k")
	if m.walk.sel != "fold:c1" {
		t.Fatalf("on %s", m.walk.sel)
	}
	if v := plainView(m); strings.Contains(v, "│ ┌ Ran git ls-files") {
		t.Fatalf("closed run shows its calls:\n%s", v)
	}
	key(t, m, "enter")
	if v := plainView(m); !strings.Contains(v, "│ ┌ Ran git ls-files | head -100") || !strings.Contains(v, "│ └ Ran git status --short") {
		t.Fatalf("open run:\n%s", v)
	}
	key(t, m, "j", "j")
	if m.walk.sel != "c2" {
		t.Fatalf("on %s", m.walk.sel)
	}
	key(t, m, "h") // the call has no card open: up to the head
	if m.walk.sel != "fold:c1" {
		t.Fatalf("← went to %s", m.walk.sel)
	}
	key(t, m, "h")
	if v := plainView(m); strings.Contains(v, "│ ┌ Ran git ls-files") {
		t.Fatalf("← left the run open:\n%s", v)
	}
	// enter on an open one closes it, → only opens.
	key(t, m, "l", "l")
	if !m.folds["r1"]["fold:c1"] {
		t.Fatal("→ closed the run")
	}
	key(t, m, "enter")
	if m.folds["r1"]["fold:c1"] {
		t.Fatal("enter did not close the run")
	}
}

// y on a run copies its commands, one per line; Y has nothing to take.
func TestFoldCopy(t *testing.T) {
	m := runsModel(t, commandRunsDay)
	key(t, m, "O", "k", "k")
	got, ok := clipboardOf(pressRec(t, m, "y"))
	want := "git ls-files | head -100\nrg -n \"roundTax|Math.round\" src\nmkdir -p tmp/cache\ngit status --short"
	if !ok || got != want {
		t.Fatalf("y copied %q", got)
	}
	if _, ok := clipboardOf(pressRec(t, m, "Y")); ok {
		t.Fatal("Y copied from a run")
	}
}

// O inside opens every run and every call; again closes them all.
func TestFoldWalkAll(t *testing.T) {
	m := runsModel(t, commandRunsDay)
	key(t, m, "O", "O")
	v := plainView(m)
	for _, want := range []string{"│ ┌ Ran git ls-files | head -100", "│ │ │ src/cart/file100.ts", "│ vite v5.4.2"} {
		if !strings.Contains(v, want) {
			t.Errorf("O lacks %q:\n%s", want, v)
		}
	}
	// A short command with no output stays a line.
	if strings.Contains(v, "$ mkdir -p tmp/cache") {
		t.Errorf("a command with no output opened:\n%s", v)
	}
	key(t, m, "O")
	if v := plainView(m); strings.Contains(v, "file100.ts") || strings.Contains(v, "│ ┌ Ran git ls-files") {
		t.Errorf("O again left things open:\n%s", v)
	}
}

// An open command: its $ line, its facts (exit only when not 0, the time,
// the folder), then the output under the guide.
func TestCommandCard(t *testing.T) {
	m := runsModel(t, commandRunsDay)
	key(t, m, "O", "enter")
	v := plainView(m)
	for _, want := range []string{"│   $ npm run build", "│   21 s · in web/", "│   │ … 2 more"} {
		if !strings.Contains(v, want) {
			t.Errorf("card lacks %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "│   exit") {
		t.Errorf("a success says its exit:\n%s", v)
	}
}

func TestCommandFacts(t *testing.T) {
	two := 2
	zero := 0
	for _, c := range []struct {
		n    tnode
		want string
	}{
		{tnode{}, ""},
		{tnode{exit: &zero}, ""},
		{tnode{exit: &two}, "exit 2"},
		{tnode{exit: &two, started: 1000, ended: 5200, cwd: "web"}, "exit 2 · 4.2 s · in web/"},
		{tnode{started: 1000, ended: 22000}, "21 s"},
		{tnode{started: 1000, ended: 66000, cwd: "web/"}, "1m 05s · in web/"},
		{tnode{cwd: "/srv/app"}, "in /srv/app/"},
	} {
		if got := ansi.Strip(c.n.facts(pathCtx{})); got != c.want {
			t.Errorf("%+v: %q, want %q", c.n, got, c.want)
		}
	}
}

// A multi-line command: every line behind its $, a wrapped one continuing two
// cells in.
func TestCommandLines(t *testing.T) {
	n := tnode{command: "a &&\nb --long " + strings.Repeat("x", 30), tkind: "execute"}
	got := ansi.Strip(strings.Join(n.commandLines("  ", 30), "\n"))
	want := "   $ a &&\n   $ b --long\n     xxxxxxxxxxxxxxxxxxxxxxxxx\n     xxxxx"
	if got != want {
		t.Fatalf("%q\nwant %q", got, want)
	}
	// Without a command the title stands in.
	n = tnode{cmd: "Ran make all", tkind: "execute"}
	if got := ansi.Strip(strings.Join(n.commandLines("  ", 30), "\n")); got != "   $ Ran make all" {
		t.Fatalf("%q", got)
	}
}

// A failed command's card opens by itself in the running turn and under a
// run the person opened; in a finished turn the kept row stays closed; a card
// the person closed stays closed.
func TestFailedCardOpensByItself(t *testing.T) {
	m := runsModel(t, failedRunDay)
	if v := plainView(m); !strings.Contains(v, "failed Ran npm test -- cart – exited 2") || strings.Contains(v, "$ npm test -- cart") {
		t.Fatalf("finished turn, run closed:\n%s", v)
	}
	key(t, m, "O", "k", "k", "k")
	if m.walk.sel != "fold:d1" {
		t.Fatalf("on %s", m.walk.sel)
	}
	key(t, m, "enter")
	v := plainView(m)
	for _, want := range []string{"$ npm test -- cart", "exit 2 · 4.2 s · in web/", "│ … 32 more"} {
		if !strings.Contains(v, want) {
			t.Errorf("open run lacks %q:\n%s", want, v)
		}
	}
	if m.toolEvent(api.Event{SessionID: "r1", Data: map[string]any{"tool_call_id": "d4", "kind": "tool_update"}}) == nil {
		t.Fatal("an event of an open failed command did not fetch its output again")
	}
	// ← on the failed call closes its card; it stays closed through a refetch.
	key(t, m, "j", "j", "j", "j")
	if m.walk.sel != "d4" {
		t.Fatalf("on %s", m.walk.sel)
	}
	key(t, m, "h")
	if v := plainView(m); strings.Contains(v, "$ npm test -- cart") {
		t.Fatalf("← left the card open:\n%s", v)
	}
	m.toolEvent(api.Event{SessionID: "r1", Data: map[string]any{"tool_call_id": "d4", "kind": "tool_update"}})
	if v := plainView(m); strings.Contains(v, "$ npm test -- cart") {
		t.Fatalf("an event opened a closed card:\n%s", v)
	}
	key(t, m, "enter")
	if v := plainView(m); !strings.Contains(v, "$ npm test -- cart") {
		t.Fatalf("enter did not open it:\n%s", v)
	}
}

// In the running turn a failed command's card is open, run or no run.
func TestFailedCardWhileRunning(t *testing.T) {
	failed := execEntry("f", "npm test", 5*time.Second, time.Second)
	failed.ToolStatus, failed.ExitCode = "failed", exitCode(1)
	es := []attention.Entry{prompt(), failed, {Kind: attention.EntryToolFailed, Text: "failed Ran npm test – exited 1", ToolCallID: "f", TS: at(4 * time.Second)}}
	for i := range es {
		es[i].Seq = int64(i + 1)
	}
	runs := []run{{entries: es}}
	var auto bool
	for _, b := range buildBlocks(runs, "", trailCtx{now: galleryNow}) {
		walkNodes(b.run, func(n *tnode) { auto = auto || n.auto })
	}
	if !auto {
		t.Fatal("the failed command's card is not open in the running turn")
	}
	es = append(es, attention.Entry{Kind: attention.KindTurnEnd, Text: "end_turn", TS: at(2 * time.Second), Seq: 4})
	auto = false
	for _, b := range buildBlocks([]run{{entries: es}}, "", trailCtx{now: galleryNow}) {
		walkNodes(b.run, func(n *tnode) { auto = auto || n.auto })
	}
	if auto {
		t.Fatal("the card stays open after the turn")
	}
}

// A short command with no output has nothing to open; a multi-line one opens
// for its lines.
func TestCommandWithNothingToOpen(t *testing.T) {
	short := tnode{tkind: "execute", text: "Ran ls", command: "ls"}
	if short.cardWorthy(80) {
		t.Error("a short command is worth a card")
	}
	if !(&tnode{tkind: "execute", command: "a\nb"}).cardWorthy(80) {
		t.Error("a multi-line command has no card")
	}
	if !short.cardWorthy(5) {
		t.Error("a command its row cuts has no card")
	}
	if !(&tnode{tkind: "execute", failed: true}).cardWorthy(80) {
		t.Error("a failure has no card")
	}
	if (&tnode{tkind: "read", failed: true}).cardWorthy(80) {
		t.Error("a read has a command card")
	}
}
