package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/api"
)

// recordCmd runs cmd, feeds every message it yields back into the model
// and returns them all, batches flattened, in order.
func recordCmd(t *testing.T, m *Model, cmd tea.Cmd) []tea.Msg {
	t.Helper()
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if b, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, c := range b {
			out = append(out, recordCmd(t, m, c)...)
		}
		return out
	}
	if msg == nil {
		return nil
	}
	_, next := m.Update(msg)
	return append([]tea.Msg{msg}, recordCmd(t, m, next)...)
}

// pressRec presses k and returns the messages its commands produced.
func pressRec(t *testing.T, m *Model, k string) []tea.Msg {
	t.Helper()
	_, cmd := m.Update(kp(k))
	return recordCmd(t, m, cmd)
}

// clipboardOf is what the messages put on the clipboard (OSC 52), "" none.
func clipboardOf(msgs []tea.Msg) (string, bool) {
	for _, msg := range msgs {
		if fmt.Sprintf("%T", msg) == "tea.setClipboardMsg" {
			return fmt.Sprint(msg), true
		}
	}
	return "", false
}

func plainView(m *Model) string { return ansi.Strip(m.View().Content) }

func walkModel(t *testing.T) *Model {
	t.Helper()
	m, _ := scopeModel(t, scopeWalk, "")
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 90}) // room for every open output
	return m
}

// O stands on the newest call; enter opens its last 10 lines under it with
// the count of the others first; h closes it.
func TestToolWalkOpensAndClosesACall(t *testing.T) {
	m := walkModel(t)
	if m.walk == nil || m.walk.sel != "c6" {
		t.Fatalf("the cursor is not on the newest call: %+v", m.walk)
	}
	if v := plainView(m); strings.Contains(v, "Tests  2 failed") || !strings.Contains(v, "↑/↓ call · enter/→ open") {
		t.Fatalf("before enter:\n%s", v)
	}
	key(t, m, "enter")
	v := plainView(m)
	for _, want := range []string{"│ … 32 more", "│     ❯ src/cart/tax.test.ts:104:31", "│       Tests  2 failed | 41 passed (43)"} {
		if !strings.Contains(v, want) {
			t.Errorf("open call lacks %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "part31.test.ts") {
		t.Errorf("more than the last 10 lines:\n%s", v)
	}
	key(t, m, "h")
	if v := plainView(m); strings.Contains(v, "Tests  2 failed") {
		t.Errorf("← left it open:\n%s", v)
	}
}

// enter on an open call with more reads all of it in the pager; q goes
// back to the walk with the call still open.
func TestToolWalkPager(t *testing.T) {
	m := walkModel(t)
	key(t, m, "enter", "enter")
	if m.view != viewPlan || m.plan == nil || m.plan.out == nil {
		t.Fatalf("no pager: view %v", m.view)
	}
	v := plainView(m)
	for _, want := range []string{"npm test -- cart · output · 42 lines", "✓ src/cart/part01.test.ts"} {
		if !strings.Contains(v, want) {
			t.Errorf("pager lacks %q:\n%s", want, v)
		}
	}
	key(t, m, "G")
	if v := plainView(m); !strings.Contains(v, "Tests  2 failed | 41 passed (43)") {
		t.Errorf("G did not reach the end:\n%s", v)
	}
	key(t, m, "q")
	if m.view != viewOverview || m.walk == nil || !m.toolOuts["r1"]["c6"].open {
		t.Fatalf("q: view %v walk %v", m.view, m.walk)
	}
}

// The daemon's cut counts with the lines above the last ten.
func TestToolOutCutCounts(t *testing.T) {
	o := &toolOut{open: true}
	var ls []string
	for i := 1; i <= 12; i++ {
		ls = append(ls, fmt.Sprintf("line %d", i))
	}
	o.set(strings.Join(ls, "\n"), 5)
	got := ansi.Strip(strings.Join(o.lines(" ", 40), "\n"))
	if !strings.HasPrefix(got, "  │ … 7 more\n  │ line 3\n") || !strings.HasSuffix(got, "  │ line 12") {
		t.Fatalf("%q", got)
	}
	o.set("a\nb\n", 0)
	if got := ansi.Strip(strings.Join(o.lines(" ", 40), "\n")); got != "  │ a\n  │ b" {
		t.Fatalf("short output: %q", got)
	}
	// Terminal programs colour their lines and draw progress bars.
	o.set("\x1b[32mok\x1b[0m\r\nprogress 50%\rprogress 100%\n\ttabbed", 0)
	if got := strings.Join(o.rows, "|"); got != "ok|progress 50%progress 100%|    tabbed" {
		t.Fatalf("cleaned rows: %q", got)
	}
}

// Lines are cut at the pane's edge, never wrapped.
func TestToolOutLinesAreNotWrapped(t *testing.T) {
	o := &toolOut{open: true}
	o.set(strings.Repeat("x", 100), 0)
	rows := o.lines(" ", 30)
	if len(rows) != 1 || len([]rune(ansi.Strip(rows[0]))) > 30 {
		t.Fatalf("%q", rows)
	}
}

// O inside the walk opens every call that has output; ← closes one; O
// again closes all.
func TestToolWalkAll(t *testing.T) {
	m := walkModel(t)
	key(t, m, "O")
	v := plainView(m)
	for _, want := range []string{"│ … 90 more", "│ src/cart/file100.ts", "│ src/invoice/build.ts:58", "│     ❯ src/cart/tax.test.ts:104:31"} {
		if !strings.Contains(v, want) {
			t.Errorf("O lacks %q:\n%s", want, v)
		}
	}
	key(t, m, "h")
	if v := plainView(m); strings.Contains(v, "Tests  2 failed") || !strings.Contains(v, "src/cart/file100.ts") {
		t.Errorf("← closed the wrong call:\n%s", v)
	}
	key(t, m, "O", "O")
	if v := plainView(m); strings.Contains(v, "file100.ts") || strings.Contains(v, "Tests  2 failed") {
		t.Errorf("O again left calls open:\n%s", v)
	}
}

// esc leaves the walk; what was opened stays open.
func TestToolWalkEscKeepsOutputs(t *testing.T) {
	m := walkModel(t)
	key(t, m, "enter", "esc")
	if m.walk != nil {
		t.Fatal("esc did not leave the walk")
	}
	v := plainView(m)
	if !strings.Contains(v, "Tests  2 failed") || strings.Contains(v, "↑/↓ call") {
		t.Errorf("after esc:\n%s", v)
	}
}

// j/k move the cursor between nodes only: the command run before the edit is
// one, and opened its calls are; the pane keeps the cursor in view.
func TestToolWalkMoves(t *testing.T) {
	m := walkModel(t)
	for _, want := range []string{"c5", "fold:c1", "fold:c1"} {
		key(t, m, "k")
		if m.walk.sel != want {
			t.Fatalf("k: on %s, want %s", m.walk.sel, want)
		}
	}
	if v := plainView(m); !strings.Contains(v, "↑/↓ node · enter/→ open · ← close · O all · y commands") || strings.Contains(v, "Y output") {
		t.Fatalf("the footer on a run:\n%s", v)
	}
	key(t, m, "O")
	key(t, m, "j")
	if m.walk.sel != "c1" || !strings.Contains(plainView(m), "↑/↓ call") {
		t.Fatalf("j: %+v", m.walk)
	}
	key(t, m, "j", "j")
	if m.walk.sel != "c3" {
		t.Fatalf("on %s", m.walk.sel)
	}
	// A call without output says so instead of opening.
	key(t, m, "h")
	if msgs := pressRec(t, m, "enter"); m.toolOuts["r1"]["c3"].open || len(msgs) == 0 {
		t.Fatalf("a call without output opened: %v", msgs)
	}
}

// y copies the command whole, Y the output, both through OSC 52.
func TestToolWalkCopy(t *testing.T) {
	m := walkModel(t)
	got, ok := clipboardOf(pressRec(t, m, "y"))
	if !ok || got != "npm test -- cart" {
		t.Fatalf("y copied %q", got)
	}
	if !strings.Contains(plainView(m), "copied the command (OSC 52") {
		t.Errorf("no flash:\n%s", plainView(m))
	}
	// The output is fetched first when the call was not opened.
	got, ok = clipboardOf(pressRec(t, m, "Y"))
	if !ok || got != stagedNpmOutput() {
		t.Fatalf("Y copied %q", got)
	}
	// Now it is here: no second fetch.
	c := m.conn.(*countConn)
	before := c.n.Load()
	if got, ok = clipboardOf(pressRec(t, m, "Y")); !ok || got != stagedNpmOutput() || c.n.Load() != before {
		t.Fatalf("second Y: %v, %d calls", ok, c.n.Load()-before)
	}
	key(t, m, "k", "k") // the run before the edit: it has no output of its own
	if _, ok := clipboardOf(pressRec(t, m, "Y")); ok {
		t.Fatal("copied the output of a run")
	}
	// In the pager, y copies the whole output.
	key(t, m, "j", "j", "enter", "enter")
	if got, ok = clipboardOf(pressRec(t, m, "y")); !ok || got != stagedNpmOutput() {
		t.Fatalf("y in the pager copied %q", got)
	}
}

// Events of a call fetch its open output again; a closed one is dropped.
func TestToolEventRefetch(t *testing.T) {
	m := walkModel(t)
	key(t, m, "enter")
	ev := func(call string) api.Event {
		return api.Event{SessionID: "r1", Data: map[string]any{"tool_call_id": call, "kind": "tool_update"}}
	}
	if m.toolEvent(ev("c1")) != nil {
		t.Fatal("an event of a call nobody read fetched")
	}
	cmd := m.toolEvent(ev("c6"))
	if cmd == nil || !m.toolOuts["r1"]["c6"].reload {
		t.Fatal("an open output was not fetched again")
	}
	if m.toolEvent(ev("c6")) != nil {
		t.Fatal("a burst of events queued twice")
	}
	drive(t, m, cmd, 0)
	if m.toolOuts["r1"]["c6"].reload {
		t.Fatal("the reload stayed queued")
	}
	key(t, m, "h")
	if m.toolEvent(ev("c6")) != nil || m.toolOuts["r1"]["c6"] != nil {
		t.Fatal("a closed output stayed cached")
	}
}

// A thought draws its inline Markdown: bold without the asterisks, still
// dim italic and on three rows at most.
func TestThoughtMarkdown(t *testing.T) {
	text := "**Starting check**\n\nI'm going to run the `workspace` checks first so I know which failures were there before my change, then look at tax.rs and the rounding helper it calls from the invoice builder, and only then touch the code"
	lines := thoughtLines(text, 40)
	if len(lines) != 3 {
		t.Fatalf("%d rows", len(lines))
	}
	plain := ansi.Strip(strings.Join(lines, " "))
	if !strings.HasPrefix(plain, "Starting check I'm going to run the `workspace`") || strings.Contains(plain, "**") {
		t.Fatalf("%q", plain)
	}
	if !strings.HasSuffix(plain, "…") {
		t.Errorf("a cut thought lacks its …: %q", plain)
	}
	if !strings.Contains(lines[0], lipgloss.NewStyle().Bold(true).Italic(true).Foreground(cDim).Render("Starting")) {
		t.Errorf("the heading is not bold: %q", lines[0])
	}
	if got := thoughtLines("\n\n  \n", 40); got != nil {
		t.Errorf("an empty thought drew %q", got)
	}
	if got := ansi.Strip(strings.Join(thoughtLines("- not a list", 40), "")); got != "- not a list" {
		t.Errorf("%q", got)
	}
}

// Bare web addresses are underlined in messages, thoughts and output, and
// links where the terminal draws OSC 8; the sentence's punctuation is not
// part of one.
func TestBareURLsAreLinks(t *testing.T) {
	withOSC8(t, true)
	msg := renderMarkdown("See https://example.org/a/b. Then go on.", 60)[0]
	if !strings.Contains(msg, "\x1b]8;;https://example.org/a/b\a") || !strings.Contains(msg, "\x1b[4") {
		t.Errorf("message: %q", msg)
	}
	th := thoughtLines("see https://example.org/x, then", 60)[0]
	if !strings.Contains(th, "\x1b]8;;https://example.org/x\a") {
		t.Errorf("thought: %q", th)
	}
	out := linkified("fetch (https://example.org/p?q=1) done.", sDim, true)
	if !strings.Contains(out, "\x1b]8;;https://example.org/p?q=1\a") || ansi.Strip(out) != "fetch (https://example.org/p?q=1) done." {
		t.Errorf("output: %q", out)
	}
	withOSC8(t, false)
	if got := linkified("see https://example.org/a.", sDim, false); !strings.Contains(got, "\x1b[4") || strings.Contains(got, "\x1b]8") {
		t.Errorf("without OSC 8: %q", got)
	}
}
