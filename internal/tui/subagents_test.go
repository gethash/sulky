package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
)

// v lists the run's subagents; enter shows one, esc goes back. Below 120
// columns the subagent covers the pane.
func TestSubagentViews(t *testing.T) {
	m, r := conceptModel(t, nil)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	pick(m, "inbox", "shop/round-tax")
	drive(t, m, m.afterSelection(), 0)
	key(t, m, "v")
	if m.view != viewSubagents {
		t.Fatalf("v: view %v, flash %q", m.view, m.flash)
	}
	v := plain(m)
	for _, want := range []string{"Subagents · Round tax per order", "Check the tax tests for per-line rounding", "done · 1m 05s · 4 tools · 1 file", "waits for you · 5m · 9 tools · 0 files", "tokens are not reported per subagent"} {
		if !strings.Contains(v, want) {
			t.Fatalf("list misses %q:\n%s", want, v)
		}
	}
	if a, b := strings.Index(v, "Find every caller"), strings.Index(v, "Check the tax tests"); a > b {
		t.Fatalf("the newest subagent comes first:\n%s", v)
	}
	key(t, m, "j") // the older one, which is done
	// A subagent that starts now goes to the top; the selection stays on
	// the one picked, not on its row.
	m.noteSubagent("r1", attention.Subagent{ID: "agent-new", Task: "Start late", Status: attention.SubagentRunning, StartedAt: galleryNow.UnixMilli(), Depth: 1})
	if v := plain(m); !strings.Contains(v, "> Check the tax tests") || !strings.Contains(v, "  Start late") {
		t.Fatalf("selection after an insert:\n%s", v)
	}
	key(t, m, "enter")
	if m.view != viewSubagent {
		t.Fatalf("enter: view %v", m.view)
	}
	if p := r.find(api.MSessionTranscript); !strings.Contains(p[len(p)-1], `"subagent":"agent-b"`) {
		t.Fatalf("transcript call: %v", p)
	}
	v = plain(m)
	for _, want := range []string{"Round tax per order › subagent", "task from the agent", "Read test/cart/*.test.ts", " └ Edit test/cart/cart.test.ts", "it changed test/cart/cart.test.ts", "you can't write to a subagent"} {
		if !strings.Contains(v, want) {
			t.Fatalf("focus misses %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "Run go test ./cart/...") {
		t.Fatalf("the focus shows only the subagent's entries:\n%s", v)
	}
	key(t, m, "p")
	if !m.flashErr || !strings.Contains(m.flash, "can't write to a subagent") {
		t.Fatalf("p in the focus: %q", m.flash)
	}
	key(t, m, "esc")
	if m.view != viewSubagents {
		t.Fatal("esc goes back to the list")
	}
	key(t, m, "esc")
	if m.view != viewOverview {
		t.Fatal("esc leaves the list")
	}
	pick(m, "board", "shop/cart-tax")
	drive(t, m, m.afterSelection(), 0)
	key(t, m, "v")
	if m.view != viewOverview || !strings.Contains(m.flash, "no subagents") {
		t.Fatalf("v without subagents: %v %q", m.view, m.flash)
	}
}

// x stops one subagent, in the list and in its own view, without asking
// and only where the agent can; elsewhere it says why. x on an
// approval still denies it.
func TestStopSubagent(t *testing.T) {
	m, r := conceptModel(t, nil)
	pick(m, "inbox", "shop/round-tax")
	drive(t, m, m.afterSelection(), 0)
	key(t, m, "v") // agent-a, newest, waits and is cancellable
	if v := plain(m); !strings.Contains(v, "↩ open · x stop") {
		t.Fatalf("the list's keys miss x stop:\n%s", v)
	}
	key(t, m, "x")
	p := r.find(api.MSessionCancelSubagent)
	if len(p) != 1 || p[0] != `{"session":"r1","subagent":"agent-a"}` {
		t.Fatalf("session.cancel_subagent: %v", p)
	}
	if m.mode == inputConfirm || m.flashErr || m.flash != "stopped the subagent “Find every caller of lineTax()” – the agent goes on" {
		t.Fatalf("after x: mode %v, flash %q", m.mode, m.flash)
	}
	if m.view != viewSubagents {
		t.Fatalf("x leaves the list: view %v", m.view)
	}

	// An ended one: x says so, the keys leave x out, nothing is sent.
	key(t, m, "j")
	if v := plain(m); strings.Contains(v, "x stop") {
		t.Fatalf("x stop offered on an ended subagent:\n%s", v)
	}
	key(t, m, "x")
	if !m.flashErr || m.flash != "the subagent has ended already" || len(r.find(api.MSessionCancelSubagent)) != 1 {
		t.Fatalf("x on an ended subagent: %q", m.flash)
	}

	// One the agent cannot stop alone (OpenCode, Codex, no protocol).
	m.noteSubagent("r1", attention.Subagent{ID: "agent-oc", Task: "Survey", Status: attention.SubagentRunning, StartedAt: galleryNow.UnixMilli(), Depth: 1})
	key(t, m, "k", "k") // the newest is at the top
	if v := plain(m); !strings.Contains(v, "> Survey") && !strings.Contains(v, "▶ Survey") || strings.Contains(v, "x stop") {
		t.Fatalf("a running subagent that can't be stopped alone:\n%s", v)
	}
	key(t, m, "x")
	if !m.flashErr || m.flash != "this agent can't stop one subagent alone" || len(r.find(api.MSessionCancelSubagent)) != 1 {
		t.Fatalf("x on a subagent that can't be stopped: %q", m.flash)
	}

	// In one subagent's view, with the daemon's error in the status line.
	key(t, m, "j", "enter")
	if m.view != viewSubagent || m.focus.agent.ID != "agent-a" {
		t.Fatalf("enter: view %v", m.view)
	}
	if v := plain(m); !strings.Contains(v, "x stop") {
		t.Fatalf("the focus's keys miss x stop:\n%s", v)
	}
	r.failWith(func(method, _ string) error {
		if method == api.MSessionCancelSubagent {
			return fmt.Errorf("subagent agent-a has ended (done)")
		}
		return nil
	})
	key(t, m, "x")
	if p := r.find(api.MSessionCancelSubagent); len(p) != 2 || p[1] != `{"session":"r1","subagent":"agent-a"}` {
		t.Fatalf("x in the focus: %v", p)
	}
	if !m.flashErr || m.flash != "subagent agent-a has ended (done)" {
		t.Fatalf("the daemon's error: %q", m.flash)
	}
	// The agent reports it cancelled: x stop leaves the keys.
	m.noteSubagent("r1", attention.Subagent{ID: "agent-a", Task: "Find every caller of lineTax()", Status: attention.SubagentCancelled, StartedAt: 1, EndedAt: 2, Depth: 1})
	key(t, m, "esc")
	if v := plain(m); strings.Contains(v, "x stop") || !strings.Contains(v, "cancelled") {
		t.Fatalf("a cancelled subagent:\n%s", v)
	}

	// Elsewhere x keeps its meaning: deny the pending approval.
	key(t, m, "esc")
	r.failWith(nil)
	key(t, m, "x")
	if p := r.find(api.MApprovalDecide); len(p) != 1 || !strings.Contains(p[0], `"decision":"reject_once"`) {
		t.Fatalf("x on an approval: %v", p)
	}
}

// v, enter, d, then esc three times: back through the diff, the subagent
// and the list to the overview; nothing is left that nobody can leave.
func TestSubagentDiffAndBack(t *testing.T) {
	m, r := conceptModel(t, nil)
	pick(m, "inbox", "shop/round-tax")
	drive(t, m, m.afterSelection(), 0)
	key(t, m, "v", "j", "enter", "d")
	if m.view != viewDiff || len(r.find(api.MWorkspaceDiff)) == 0 {
		t.Fatalf("d in a subagent: view %v", m.view)
	}
	for _, want := range []view{viewSubagent, viewSubagents, viewOverview} {
		key(t, m, "esc")
		if m.view != want {
			t.Fatalf("esc: view %v, want %v", m.view, want)
		}
	}
	// Even with its state gone, an overlay lets go.
	m.view, m.focus, m.subs, m.overlayFrom = viewSubagent, nil, nil, viewOverview
	key(t, m, "d")
	if m.view != viewOverview {
		t.Fatalf("a subagent view without a subagent: view %v", m.view)
	}
	m.view, m.terms = viewTerminals, nil
	key(t, m, "j")
	if m.view != viewOverview {
		t.Fatalf("a terminal picker without terminals: view %v", m.view)
	}
}

func TestSubagentListError(t *testing.T) {
	m, r := conceptModel(t, nil)
	pick(m, "inbox", "shop/round-tax")
	drive(t, m, m.afterSelection(), 0)
	r.failWith(func(method, _ string) error {
		if method == api.MSessionSubagents {
			return fmt.Errorf("session r1 not found")
		}
		return nil
	})
	m.subagents["r1"] = nil
	key(t, m, "v")
	if v := plain(m); !strings.Contains(v, "could not load the subagents: session r1 not found") {
		t.Fatalf("list error:\n%s", v)
	}
}

// The subagent list as the app orders it: top level newest first, each
// followed by what it started, newest first at every depth; a run whose
// parent is not listed is top level; a cycle neither hides nor repeats.
func TestOrderSubagents(t *testing.T) {
	in := []attention.Subagent{
		{ID: "A", StartedAt: 1}, {ID: "A1", Parent: "A", StartedAt: 2}, {ID: "B", StartedAt: 3}, {ID: "A2", Parent: "A", StartedAt: 4},
		{ID: "A1a", Parent: "A1", StartedAt: 5}, {ID: "O", Parent: "gone", StartedAt: 6}, {ID: "C1", Parent: "C2", StartedAt: 7}, {ID: "C2", Parent: "C1", StartedAt: 8},
		{ID: "S", Parent: "S", StartedAt: 9},
	}
	var got []string
	for _, a := range orderSubagents(in) {
		got = append(got, a.ID)
	}
	if want := "S O B A A2 A1 A1a C2 C1"; strings.Join(got, " ") != want {
		t.Fatalf("order %v, want %s", got, want)
	}
	if in[0].ID != "A" {
		t.Fatal("orderSubagents changed its input")
	}
}

// From 120 columns ↩ opens the subagent beside the pane: tab
// switches the side that has the keys, w widens, [ ] step in tree order, a
// subagent's own subagent opens in its place and esc steps back to it.
func TestSubagentBeside(t *testing.T) {
	m, r := conceptModel(t, nil)
	pick(m, "inbox", "shop/round-tax")
	drive(t, m, m.afterSelection(), 0)
	stageLanes(t, m, false)
	key(t, m, "v", "enter")
	if !m.beside() || m.focus.agent.ID != "agent-a" || m.focus.wsSide {
		t.Fatalf("enter: view %v, beside %v", m.view, m.beside())
	}
	v := plain(m)
	for _, want := range []string{"Round tax per order › ▶ subagent · esc closes", "Find every caller of lineTax()  waits for you",
		"tokens not reported per subagent", "subagent · Find every caller of lineTax() · beside →", "⏸ Run grep -rn lineTax src",
		"the call that waits is answered on the left: tab then a allow · x deny", "x stop · w widen · [ ] previous, next · esc close",
		"tab switches side · esc closes the subagent", "subagents ⏸"} {
		if !strings.Contains(v, want) {
			t.Fatalf("the split misses %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "Needs you") {
		t.Fatalf("the list on the left yields:\n%s", v)
	}

	// The workspace's side: a answers the call that waits, p prompts.
	key(t, m, "tab")
	if !m.focus.wsSide || !strings.Contains(plain(m), "▶ Round tax per order") {
		t.Fatalf("tab: the workspace's side has the keys:\n%s", plain(m))
	}
	key(t, m, "a")
	if p := r.find(api.MApprovalDecide); len(p) != 1 || !strings.Contains(p[0], `"decision":"allow_once"`) {
		t.Fatalf("a beside: %v", p)
	}
	key(t, m, "p")
	if m.mode != inputPrompt || m.view != viewSubagent {
		t.Fatalf("p beside: mode %v view %v", m.mode, m.view)
	}
	key(t, m, "esc") // the composer
	if m.mode != inputNone || !m.beside() {
		t.Fatalf("esc in the composer: mode %v view %v", m.mode, m.view)
	}

	// The subagent's side: x stops it, w widens.
	key(t, m, "tab", "x")
	if p := r.find(api.MSessionCancelSubagent); len(p) != 1 || p[0] != `{"session":"r1","subagent":"agent-a"}` {
		t.Fatalf("x on the subagent's side: %v", p)
	}
	key(t, m, "w")
	if v := plain(m); !m.focus.wide || strings.Contains(v, "beside →") || !strings.Contains(v, "esc back to the split") {
		t.Fatalf("w widens:\n%s", v)
	}
	key(t, m, "esc")
	if m.focus == nil || m.focus.wide || !m.beside() {
		t.Fatal("esc after w goes back to the split")
	}

	// [ ] in tree order: the subagent it started opens in its place.
	key(t, m, "[")
	if m.focus.agent.ID != "agent-a" || !strings.Contains(m.flash, "first subagent") {
		t.Fatalf("[ on the first: %s %q", m.focus.agent.ID, m.flash)
	}
	key(t, m, "]")
	if f := m.focus; f.agent.ID != "agent-c" || strings.Join(f.stack, " ") != "agent-a agent-c" {
		t.Fatalf("]: %s %v", f.agent.ID, f.stack)
	}
	if p := r.find(api.MSessionTranscript); !strings.Contains(p[len(p)-1], `"subagent":"agent-c"`) {
		t.Fatalf("its transcript: %v", p[len(p)-1])
	}
	if v := plain(m); !strings.Contains(v, "Round tax per order › Find every caller o… › ▶ subagent · esc back") || !strings.Contains(v, "subagent · Read the invoice callers · beside →") {
		t.Fatalf("a nested one:\n%s", v)
	}
	key(t, m, "esc")
	if f := m.focus; f == nil || f.agent.ID != "agent-a" || len(f.stack) != 1 {
		t.Fatalf("esc steps back to its parent: %+v", m.focus)
	}
	key(t, m, "]", "]")
	if f := m.focus; f.agent.ID != "agent-b" || len(f.stack) != 1 || m.subs.selID != "agent-b" {
		t.Fatalf("] to an unrelated one replaces the stack: %s %v", f.agent.ID, f.stack)
	}
	key(t, m, "esc")
	if m.view != viewSubagents || m.focus != nil {
		t.Fatalf("esc closes it, the list comes back: view %v", m.view)
	}
	if v := plain(m); !strings.Contains(v, "> Check the tax tests") || strings.Contains(v, "beside →") {
		t.Fatalf("the list after esc:\n%s", v)
	}
}

// Below 120 columns the subagent covers the pane as before; tab and w do
// nothing there.
func TestSubagentBesideNarrow(t *testing.T) {
	m, _ := conceptModel(t, nil)
	m.Update(tea.WindowSizeMsg{Width: 119, Height: 40})
	pick(m, "inbox", "shop/round-tax")
	drive(t, m, m.afterSelection(), 0)
	key(t, m, "v", "enter", "tab", "w")
	v := plain(m)
	if m.beside() || m.focus.wsSide || m.focus.wide || !strings.Contains(v, "Round tax per order › subagent") || strings.Contains(v, "beside →") || strings.Contains(v, "tab switches side") {
		t.Fatalf("narrow:\n%s", v)
	}
	// Made 120 columns wide it splits.
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	if !m.beside() || !strings.Contains(plain(m), "beside →") {
		t.Fatalf("at 120 columns:\n%s", plain(m))
	}
}

// The strip line: the one that waits first, then the running ones by their
// start, quiet ones say so, ended ones are counted; it leaves with the turn.
func TestStripLine(t *testing.T) {
	m, _ := conceptModel(t, nil)
	m.Update(tea.WindowSizeMsg{Width: 400, Height: 40})
	pick(m, "inbox", "shop/round-tax")
	drive(t, m, m.afterSelection(), 0)
	stageLanes(t, m, true)
	want := "subagents ⏸ Find every caller of lineTax() 5m 00s · Run grep -rn lineTax src  │  ● Map the price rules 10m 00s · quiet 1m 40s  │  ● Read the invoice callers 40s · Read src/api/invoice.ts  │  +2 done"
	if v := plain(m); !strings.Contains(v, want) {
		t.Fatalf("strip line:\n%s", v)
	}
	// The turn ends while they work on (background subagents): the strip
	// stays with the ones that run or wait, the ended ones leave.
	tr := m.transcripts["r1"]
	tr.entries = append(tr.entries, attention.Entry{Seq: 99, Kind: attention.KindTurnEnd, Text: "end_turn", TS: galleryNow.UnixMilli()})
	if v := plain(m); !strings.Contains(v, "subagents ⏸") || strings.Contains(v, "+2 done") {
		t.Fatalf("after the turn the strip keeps the running ones, without +n done:\n%s", v)
	}
}

func TestStripParts(t *testing.T) {
	now := galleryNow
	ms := func(d time.Duration) int64 { return now.Add(-d).UnixMilli() }
	list := []attention.Subagent{
		{ID: "run", Spawn: "t-run", Task: "Runs", Status: attention.SubagentRunning, StartedAt: ms(3 * time.Minute)},
		{ID: "wait", Spawn: "t-wait", Task: "Waits", Status: attention.SubagentWaits, StartedAt: ms(time.Minute)},
		{ID: "old", Task: "Earlier turn", Status: attention.SubagentRunning, StartedAt: ms(time.Hour)},
		{ID: "done", Task: "Done", Status: attention.SubagentDone, StartedAt: ms(2 * time.Minute), EndedAt: ms(time.Minute)},
		{ID: "quiet", Spawn: "t-quiet", Task: "Quiet", Status: attention.SubagentRunning, StartedAt: ms(2 * time.Minute)},
	}
	entries := []attention.Entry{
		{Kind: attention.KindToolCall, Text: "Read a", Parent: "t-run", TS: ms(50 * time.Second)},
		{Kind: attention.KindToolCall, Text: "Read b", Subagent: "run", TS: ms(10 * time.Second)},
		{Kind: attention.KindMessage, Text: "thinking", Parent: "t-run", TS: ms(5 * time.Second)},
		{Kind: attention.KindPermission, Text: "Run x", Parent: "t-wait", TS: ms(50 * time.Second)},
		{Kind: attention.KindToolCall, Text: "Read q", Parent: "t-quiet", TS: ms(100 * time.Second)},
	}
	parts, done := stripParts(list, entries, ms(5*time.Minute), now, "run")
	var got []string
	for _, p := range parts {
		got = append(got, fmt.Sprintf("%s/%v/%s/%s/%v/%v", p.task, p.waits, duration(p.ran), p.call, p.quiet, p.open))
	}
	// "Earlier turn" still runs: a subagent that outlives its turn stays.
	if want := "Waits/true/1m 00s/Run x/0s/false Earlier turn/false/1h 00m//1h0m0s/false Runs/false/3m 00s/Read b/0s/true Quiet/false/2m 00s/Read q/1m40s/false"; strings.Join(got, " ") != want || done != 1 {
		t.Fatalf("parts %v, done %d", got, done)
	}
	// No turn runs: what runs or waits still shows (a background
	// subagent outlives its turn), nothing counts as done.
	if parts, done := stripParts(list, entries, 0, now, ""); len(parts) != 4 || done != 0 {
		t.Fatalf("no turn runs: %d parts, done %d", len(parts), done)
	}
	if parts, done := stripParts(list[3:4], nil, ms(5*time.Minute), now, ""); parts != nil || done != 0 {
		t.Fatal("nothing runs or waits: no strip")
	}
}

// Narrow panes drop the newest calls first, then shorten the tasks.
func TestStripTextNarrows(t *testing.T) {
	parts := []stripPart{
		{waits: true, task: "Find every caller of lineTax()", ran: 130 * time.Second, call: "Run grep -rn lineTax src"},
		{task: "Read the invoice callers", ran: 40 * time.Second, call: "Read src/api/invoice.ts"},
		{task: "Map the price rules", ran: 10 * time.Minute, quiet: 100 * time.Second},
	}
	for _, c := range []struct {
		w    int
		want string
	}{
		{200, "subagents ⏸ Find every caller of lineTax() 2m 10s · Run grep -rn lineTax src  │  ● Read the invoice callers 40s · Read src/api/invoice.ts  │  ● Map the price rules 10m 00s · quiet 1m 40s  │  +1 done"},
		{197, "subagents ⏸ Find every caller of lineTax() 2m 10s  │  ● Read the invoice callers 40s  │  ● Map the price rules 10m 00s  │  +1 done"},
		{130, "subagents ⏸ Find every caller of lineTax() 2m 10s  │  ● Read the invoice callers 40s  │  ● Map the price rules 10m 00s  │  +1 done"},
		{125, "subagents ⏸ Find every caller of … 2m 10s  │  ● Read the invoice call… 40s  │  ● Map the price rules 10m 00s  │  +1 done"},
		{110, "subagents ⏸ Find every call… 2m 10s  │  ● Read the invoic… 40s  │  ● Map the price r… 10m 00s  │  +1 done"},
		{93, "subagents ⏸ Find every … 2m 10s  │  ● Read the in… 40s  │  ● Map the pri… 10m 00s  │  +1 done"},
		{80, "subagents ⏸ Find every …  │  ● Read the in…  │  ● Map the pri…  │  +1 done"},
		{60, "subagents ⏸ 1 waits  │  ● 2 run  │  +1 done"},
		{20, "subagents ⏸ 1 waits…"},
	} {
		if got := ansi.Strip(stripText(parts, 1, c.w)); got != c.want {
			t.Errorf("w %d:\n got %q\nwant %q", c.w, got, c.want)
		}
	}
}

func TestLaneCells(t *testing.T) {
	const s = int64(1000)
	for _, c := range []struct {
		name string
		lane tlLane
		want string
	}{
		{"open to now", tlLane{start: 0}, "━━━━━━━━━━│"},
		{"done", tlLane{start: 2 * s, end: 6 * s}, "  ━━━━○    "},
		{"failed", tlLane{start: 3 * s, end: 4 * s, failed: true}, "   ━✕      "},
		{"asked", tlLane{start: 1 * s, asks: []int64{5 * s}}, " ━━━━◆━━━━│"},
		{"quiet", tlLane{start: 0, quiet: 7 * s}, "━━━━━━━┄┄┄│"},
		{"asked, then done", tlLane{start: 0, end: 9 * s, asks: []int64{3 * s}}, "━━━◆━━━━━○ "},
	} {
		if got := laneCells(c.lane, 0, 10*s, 11); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// The axis: every 30 s or coarser so the labels fit, the end word at the
// end, a label that would run into it left out.
func TestAxisLine(t *testing.T) {
	for _, c := range []struct {
		secs int64
		cols int
		end  string
		want string
	}{
		{180, 38, "now", "0:00  0:30  1:00   1:30  2:00      now"}, // 2:30 would run into now
		{170, 38, "now", "0:00   0:30  1:00   1:30  2:00     now"},
		{720, 38, "now", "0:00     3:00      6:00     9:00   now"}, // 2 min would not fit
		{180, 20, "end", "0:00  1:00       end"},
		{7200, 38, "now", "0:00     30:00     1h00     1h30   now"},
		{20, 38, "now", "0:00                               now"}, // under 30 s: no step
	} {
		if got := axisLine(0, c.secs*1000, c.cols, c.end); got != c.want {
			t.Errorf("%ds in %d: %q, want %q", c.secs, c.cols, got, c.want)
		}
	}
}

func TestLaneOpen(t *testing.T) {
	parent := map[string]string{"a": "", "c": "a", "g": "c", "b": "", "x": "x"}
	for _, c := range []struct {
		stack []string
		id    string
		want  string
	}{
		{nil, "a", "a"},
		{[]string{"a"}, "c", "a c"},
		{[]string{"a", "c"}, "g", "a c g"},
		{[]string{"a", "c"}, "b", "b"},
		{[]string{"a", "c", "g"}, "c", "a c"},
		{[]string{"a"}, "g", "a g"},
		{[]string{"b"}, "x", "x"},
		{[]string{"a"}, "a", "a"},
	} {
		if got := strings.Join(laneOpen(c.stack, c.id, parent), " "); got != c.want {
			t.Errorf("%v + %s: %q, want %q", c.stack, c.id, got, c.want)
		}
	}
}

// t in the list shows the turn over time; ↩ opens the selected one beside
// the pane, esc comes back to the timeline, t goes back to the list.
func TestSubagentTimeline(t *testing.T) {
	m, _ := conceptModel(t, nil)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 24})
	pick(m, "inbox", "shop/round-tax")
	drive(t, m, m.afterSelection(), 0)
	stageLanes(t, m, true)
	key(t, m, "v", "t")
	v := plain(m)
	for _, want := range []string{"Subagents · this turn · 12m 00s so far  list · timeline", "0:00", "now", "  agent", "> Find every caller of li…",
		"    Read the invoice call…", "━ runs  ◆ waits for you  ┄ quiet  ○ done  ✕ failed  │ now", "↩ open · x stop · t list"} {
		if !strings.Contains(v, want) {
			t.Fatalf("timeline misses %q:\n%s", want, v)
		}
	}
	lines := strings.Split(v, "\n")
	row := func(label string) string {
		for _, l := range lines {
			if i := strings.Index(l, label); i >= 0 {
				return l[i:]
			}
		}
		t.Fatalf("no row %q:\n%s", label, v)
		return ""
	}
	if r := row("  agent"); !strings.HasSuffix(strings.TrimRight(r, " "), "│") || strings.Index(v, "  agent") > strings.Index(v, "Find every caller") {
		t.Fatalf("the agent's row comes first and runs to now: %q", r)
	}
	if r := row("Find every caller"); !strings.Contains(r, "◆") {
		t.Fatalf("the waiting one has its ask: %q", r)
	}
	if r := row("Map the price rules"); !strings.Contains(r, "┄") {
		t.Fatalf("the quiet one: %q", r)
	}
	if r := row("Explore scripts/"); !strings.Contains(r, "✕") {
		t.Fatalf("the failed one: %q", r)
	}
	if r := row("Check the tax tests"); !strings.Contains(r, "○") {
		t.Fatalf("the done one: %q", r)
	}
	key(t, m, "j", "enter")
	if !m.beside() || m.focus.agent.ID != "agent-c" {
		t.Fatalf("↩ in the timeline: view %v", m.view)
	}
	key(t, m, "esc")
	if m.view != viewSubagents || !strings.Contains(plain(m), "━ runs") {
		t.Fatalf("esc comes back to the timeline:\n%s", plain(m))
	}
	key(t, m, "esc", "v")
	if !m.subTimeline || !strings.Contains(plain(m), "━ runs") {
		t.Fatal("the choice stays")
	}
	key(t, m, "t")
	if strings.Contains(plain(m), "━ runs") || !strings.Contains(plain(m), "Subagents · Round tax per order  list · timeline") {
		t.Fatalf("t goes back to the list:\n%s", plain(m))
	}
}
