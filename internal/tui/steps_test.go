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

// stepsTrail draws entries as the session's pane does (steps on), plain.
func stepsTrail(t *testing.T, es []attention.Entry, folds map[string]bool) string {
	t.Helper()
	for i := range es {
		es[i].Seq = int64(i + 1)
	}
	ac := trailCtx{now: galleryNow, steps: true, folds: folds}
	return ansi.Strip(renderRuns([]run{{entries: es}}, "", ac, 90, 80))
}

func agentMsg(text string, ago time.Duration) attention.Entry {
	return attention.Entry{Kind: kM, Text: text, TS: at(ago)}
}

func turnEnd(ago time.Duration) attention.Entry {
	return attention.Entry{Kind: attention.KindTurnEnd, Text: "end_turn", TS: at(ago)}
}

// A finished step's calls fold into one node under its message, with a
// blank row before the next step; the newest step stays open.
func TestStepFolds(t *testing.T) {
	es := []attention.Entry{prompt(), agentMsg("First I look around.", 9*time.Minute),
		execEntry("a", "ls", 9*time.Minute, time.Second), readEntry("b", "x.go", 8*time.Minute),
		agentMsg("Now the tests.", 7*time.Minute),
		execEntry("c", "go test ./...", 6*time.Minute, time.Second), execEntry("d", "go vet ./...", 5*time.Minute, time.Second)}
	got := stepsTrail(t, es, nil)
	want := "\n\nFirst I look around.\n └ 1 read · 1 command · 1m 00s\n\nNow the tests.\n ┌ Ran go test ./...\n └ Ran go vet ./..."
	if !strings.Contains(got, want) {
		t.Fatalf("trail:\n%s\nwant:\n%s", got, want)
	}
	// Opened, its calls hang under it as a second trail.
	got = stepsTrail(t, es, map[string]bool{"step:a": true})
	if !strings.Contains(got, " └ 1 read · 1 command · 1m 00s\n   ┌ Ran ls\n   └ Read x.go\n") {
		t.Fatalf("opened step:\n%s", got)
	}
}

// A step of one call stays a line; once the turn ended nothing folds and no
// blank rows stand between the steps; outside the pane steps never fold.
func TestStepsOnlyWhileTheTurnRuns(t *testing.T) {
	one := []attention.Entry{prompt(), agentMsg("Look.", 9*time.Minute), execEntry("a", "ls", 9*time.Minute, time.Second), agentMsg("Done looking.", 8*time.Minute)}
	if got := stepsTrail(t, one, nil); !strings.Contains(got, "Look.\n └ Ran ls\n\nDone looking.") {
		t.Fatalf("a step of one call:\n%s", got)
	}
	two := []attention.Entry{prompt(), agentMsg("Look.", 9*time.Minute), execEntry("a", "ls", 9*time.Minute, time.Second),
		execEntry("b", "pwd", 9*time.Minute, time.Second), agentMsg("Done.", 8*time.Minute), turnEnd(7 * time.Minute)}
	if got := stepsTrail(t, two, nil); !strings.Contains(got, "\nLook.\n ┌ Ran ls\n └ Ran pwd\nDone.") || strings.Contains(got, "\n\n") {
		t.Fatalf("a turn that ended:\n%s", got)
	}
	running := two[:len(two)-1]
	if got := trailOf(t, running, galleryNow); !strings.Contains(got, " ┌ Ran ls\n └ Ran pwd\n") {
		t.Fatalf("steps fold outside the pane:\n%s", got)
	}
}

// A failed call, a request that waits and a subagent still at work stay
// lines under the node; the node counts every call and the failure.
func TestStepKeepsWhatNeedsSight(t *testing.T) {
	failed := execEntry("b", "npm test", 9*time.Minute, 2*time.Second)
	failed.ToolStatus, failed.ExitCode = "failed", exitCode(1)
	es := []attention.Entry{prompt(), agentMsg("Look.", 10*time.Minute),
		execEntry("a", "ls", 10*time.Minute, time.Second), failed,
		{Kind: attention.EntryToolFailed, Text: "failed Ran npm test – exited 1", ToolCallID: "b", TS: at(9 * time.Minute)},
		subEntry("s", "Survey the callers", attention.SubagentRunning, 9*time.Minute),
		agentMsg("Meanwhile, the docs.", 8*time.Minute), readEntry("c", "README.md", 7*time.Minute)}
	got := stepsTrail(t, es, nil)
	want := " ┌ 2 commands · 1 subagent · 1m 02s · 1 failed\n ├ failed Ran npm test – exited 1\n"
	if !strings.Contains(got, want) || !strings.Contains(got, " └ subagent · Survey the callers · running") || strings.Contains(got, "Ran ls") {
		t.Fatalf("trail:\n%s\nwant:\n%s", got, want)
	}
}

// The words: kinds in the turn fold's order, an edit with its +/−, the time
// from the first call's start to the last one's end; y takes the commands.
func TestStepWords(t *testing.T) {
	raw := []*tnode{
		{kind: "call", tkind: "execute", command: "go test ./...", started: 1000, ended: 2000},
		{kind: "sub", sub: &subHead{status: attention.SubagentDone}, ts: 1500},
		{kind: "call", tkind: "edit", text: "Edit a.go +12 −3", ts: 1200},
		{kind: "call", tkind: "read", text: "Read b.go", ts: 1100},
		{kind: "decision", text: "allowed"},
		{kind: "call", tkind: "edit", callID: "e2", text: "Edit c.go", ts: 1300},
	}
	plain, styled, cmds := stepWords(raw, trailCtx{edits: map[string][2]int{"e2": {1, 0}}})
	if want := "1 read · 2 edits +13 −3 · 1 command · 1 subagent · 1.0 s"; plain != want || ansi.Strip(styled) != want {
		t.Errorf("words %q (styled %q), want %q", plain, ansi.Strip(styled), want)
	}
	if len(cmds) != 1 || cmds[0] != "go test ./..." {
		t.Errorf("commands %q", cmds)
	}
}

// An agent message more calls follow in its turn is dim; the last answer
// is not. An ended thought is one line, a streaming one its three rows.
func TestInterimMessagesAndThoughts(t *testing.T) {
	long := strings.Repeat("I weigh the options carefully. ", 12)
	es := []attention.Entry{prompt(), agentMsg("Looking first.", 9*time.Minute),
		{Kind: kTh, Text: long, TS: at(9 * time.Minute)},
		execEntry("a", "ls", 9*time.Minute, time.Second), agentMsg("All done.", 8*time.Minute), turnEnd(8 * time.Minute)}
	for i := range es {
		es[i].Seq = int64(i + 1)
	}
	blocks := buildBlocks([]run{{entries: es}}, "", trailCtx{now: galleryNow})
	interim := map[string]bool{}
	for _, b := range blocks {
		if b.entry != nil && b.entry.Kind == kM {
			interim[b.entry.Text] = b.interim
		}
	}
	if !interim["Looking first."] || interim["All done."] {
		t.Errorf("interim: %v", interim)
	}
	got := stepsTrail(t, es, nil)
	if !strings.Contains(got, "\nthought · I weigh the options carefully. I weigh") || strings.Count(got, "I weigh") > 12 ||
		!strings.Contains(got, "…\n ┌ Ran ls") && !strings.Contains(got, "…\n └ Ran ls") {
		t.Errorf("ended thought:\n%s", got)
	}
	if got := stepsTrail(t, es, map[string]bool{"thought:3": true}); strings.Count(got, "carefully.") != 12 {
		t.Errorf("opened thought:\n%s", got)
	}
	streaming := []attention.Entry{prompt(), {Kind: kTh, Text: long, TS: at(time.Minute)}}
	got = stepsTrail(t, streaming, nil)
	if strings.Contains(got, "thought ·") || strings.Count(got, "\n") != 4 { // prompt, blank, three rows
		t.Errorf("streaming thought:\n%q", got)
	}
}

// stepsModel is the pane of “Round tax per order” in the board's running
// turn.
func stepsModel(t *testing.T, data func() []projSpec) *Model {
	t.Helper()
	g := &galleryConn{events: make(chan api.Event)}
	g.load(data())
	m := newTestModel(func() (Conn, error) { return &countConn{Conn: g}, nil })
	m.Update(tea.WindowSizeMsg{Width: 170, Height: 60})
	drive(t, m, m.Init(), 0)
	pick(m, "board", "shop/round-tax")
	drive(t, m, m.afterSelection(), 0)
	return m
}

// O visits a step as a node: enter opens it, h closes it, y copies its
// commands; an ended thought opens whole; O inside opens every step.
func TestStepWalk(t *testing.T) {
	m := stepsModel(t, stepsDay)
	v := plainView(m)
	if !strings.Contains(v, "Round tax per order  running 6m · waiting on 1 subagent") {
		t.Fatalf("line 1:\n%s", v)
	}
	key(t, m, "O", "k")
	if m.walk == nil || m.walk.sel != "step:s5" {
		t.Fatalf("k from the newest call: %+v", m.walk)
	}
	if v := plainView(m); !strings.Contains(v, "↑/↓ node · enter/→ open · ← close · O all · y commands · esc") {
		t.Fatalf("footer on a step:\n%s", v)
	}
	if text, ok := clipboardOf(pressRec(t, m, "y")); !ok || !strings.Contains(text, "ls macos/SulkyTests/ | head -100\nfor f in") {
		t.Fatalf("y copied %q", text)
	}
	key(t, m, "enter")
	if v := plainView(m); !strings.Contains(v, " └ 2 commands · 0.4 s\n") && !strings.Contains(v, "   ┌ Ran ls macos/SulkyTests/ | head -100") {
		t.Fatalf("enter did not open the step:\n%s", v)
	}
	key(t, m, "h")
	if v := plainView(m); strings.Contains(v, "Ran ls macos/SulkyTests/") {
		t.Fatalf("h did not close the step:\n%s", v)
	}
	key(t, m, "k")
	if !strings.HasPrefix(m.walk.sel, thoughtPrefix) {
		t.Fatalf("k from the step: %q", m.walk.sel)
	}
	key(t, m, "enter")
	if v := plainView(m); !strings.Contains(v, "count their tests before running them together.") {
		t.Fatalf("enter did not open the thought:\n%s", v)
	}
	key(t, m, "O")
	v = plainView(m)
	for _, want := range []string{"   ┌ Ran git worktree add -q ../wt b3b3c390", "   ┌ Ran ls macos/SulkyTests/", "difference has to be in what runs before it in the full suite."} {
		if !strings.Contains(v, want) {
			t.Errorf("O inside left %q closed:\n%s", want, v)
		}
	}
}

// Line 1 says the agent waits on its subagents only while it does nothing
// else.
func TestWaitingOnSubagents(t *testing.T) {
	busy := func() []projSpec {
		ps := stepsDay()
		w := &ps[0].ws[0]
		w.transcript = append(w.transcript, attention.Entry{Seq: 99, Kind: kT, Text: "Ran ls", ToolCallID: "z", ToolKind: "execute", ToolStatus: "in_progress", TS: at(time.Second)})
		return ps
	}
	if v := plainView(stepsModel(t, busy)); strings.Contains(v, "waiting on") {
		t.Fatalf("the agent works, yet line 1 waits:\n%s", v)
	}
}
