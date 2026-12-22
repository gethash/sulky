package tui

import (
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
)

// Steps in the running turn (board 914): a finished step's calls fold into
// one dim node under its message, a blank row stands before each step,
// interim messages are dim, an ended thought is one line, a subagent head
// one row, paths short, and line 1 says the agent waits on its subagents.

// wsRoot is where “Round tax per order” works in the staged data, as the
// trail's absolute paths name it (the staged folder is ~/.sulky/ws/…).
const wsRoot = "/Users/dev/.sulky/ws/shop/round-tax/"

// subEntry starts a subagent (unknown to session.subagents, so the entry's
// status counts) ago.
func subEntry(id, task, status string, ago time.Duration) attention.Entry {
	return attention.Entry{Kind: attention.KindSubagent, Text: task, ToolCallID: "task-" + id, Spawns: "agent-" + id, AgentStatus: status, TS: at(ago)}
}

// childCall is a call of the subagent id.
func childCall(id, call, text, kind string, ago time.Duration) attention.Entry {
	return attention.Entry{Kind: kT, Text: text, ToolCallID: call, Parent: "task-" + id, ToolKind: kind, ToolStatus: "completed", TS: at(ago)}
}

// running puts “Round tax per order” in a running turn: no approval waits.
func running(ps []projSpec) []projSpec {
	w := &ps[0].ws[0]
	s := *w.sess
	s.State, s.StateSince, s.LastSummary = attention.Running, at(6*time.Minute), "⚙ Reproduce with non-live suites"
	w.sess, w.approvals = &s, nil
	return ps
}

// turnOver puts “Round tax per order” after its turn: it waits for the
// person's next prompt.
func turnOver(ps []projSpec) []projSpec {
	w := &ps[0].ws[0]
	s := *w.sess
	s.State, s.StateSince, s.LastSummary = attention.AwaitingInput, at(time.Minute), "bd2ed5e2 is the first commit that fails."
	w.sess, w.approvals = &s, nil
	return ps
}

// stepsEntries is the board's running turn: four steps that ended, the
// newest one open with its subagent at work. failed: the step of two
// commands has a failed one.
func stepsEntries(failed bool) []attention.Entry {
	edit := attention.Entry{Kind: kT, Text: "Edit " + wsRoot + "macos/SulkyTests/TranscriptLayoutTests.swift +4 −1", ToolCallID: "e1", ToolKind: "edit", ToolStatus: "completed", TS: at(4*time.Minute + 58*time.Second)}
	cat := execEntry("s4", "cat /Users/dev/.claude/projects/-Users-dev-Development-sulky/memory/perf-review-2026-12-21.md", 2*time.Minute+35*time.Second, 200*time.Millisecond)
	loop := execEntry("s6", "for f in macos/SulkyTests/*.swift; do n=$(basename $f .swift); grep -c 'func test' $f; done", 145*time.Second-100*time.Millisecond, 300*time.Millisecond)
	es := []attention.Entry{
		{Kind: kS, Text: "harness started (pid 4711)", TS: at(7 * time.Minute)},
		{Kind: kP, Text: "The TranscriptLayout test fails on b3b3c390 for me. Find out why.", TS: at(6 * time.Minute)},
		{Kind: kM, Text: "Next I'm setting up a throwaway worktree to test b3b3c390 on its own.", TS: at(5*time.Minute + 50*time.Second)},
		execEntry("s1", "git worktree add -q ../wt b3b3c390", 5*time.Minute+45*time.Second, 2*time.Second),
		execEntry("s2", "git -C ../wt log --oneline -1", 5*time.Minute+40*time.Second, time.Second),
		subEntry("1", "Build the app in the throwaway worktree", attention.SubagentDone, 5*time.Minute+4*time.Second),
		childCall("1", "k1", "Ran make build", "execute", 5*time.Minute),
		{Kind: kM, Text: "b3b3c390 also passes in my throwaway worktree, so the user's “fails on b3b3c390” doesn't reproduce here. Next I'm checking main (bd2ed5e2) in the same worktree.", TS: at(5 * time.Minute)},
		edit,
		execEntry("s3", "git worktree add -q ../wt bd2ed5e2", 4*time.Minute+55*time.Second, time.Second),
		subEntry("2", "Check main in the throwaway worktree", attention.SubagentDone, 3*time.Minute+54*time.Second),
		childCall("2", "k2", "Ran make app-test SUITE=TranscriptLayoutTests", "execute", 3*time.Minute+50*time.Second),
		{Kind: kM, Text: "Main passes on its own in the throwaway worktree too. Next I'm running the suite in this workspace's own checkout, which is the same commit, to rule out something specific to this checkout.", TS: at(3*time.Minute + 50*time.Second)},
		subEntry("3", "Test TranscriptLayout in own worktree", attention.SubagentDone, 3*time.Minute+45*time.Second),
		childCall("3", "k3", "Ran make app-test SUITE=TranscriptLayoutTests", "execute", 3*time.Minute+40*time.Second),
		{Kind: kTh, Text: "The test passes alone on main, here and in the throwaway worktree, so the difference has to be in what runs before it in the full suite.", TS: at(2*time.Minute + 40*time.Second)},
		cat,
		{Kind: kTh, Text: "The failure only appeared in a full make app-check run (470 tests, 1 failure), so I'll list the suites and count their tests before running them together.", TS: at(2*time.Minute + 30*time.Second)},
		execEntry("s5", "ls macos/SulkyTests/ | head -100", 145*time.Second, 100*time.Millisecond),
		loop,
	}
	if failed {
		l := &es[len(es)-1]
		l.ToolStatus, l.ExitCode = "failed", exitCode(1)
		es = append(es, attention.Entry{Kind: attention.EntryToolFailed, Text: "failed " + l.Text + " – exited 1", ToolCallID: l.ToolCallID, TS: at(144 * time.Second)})
	}
	return append(es,
		attention.Entry{Kind: kM, Text: "Running all the non-live suites together to try to reproduce the failure without a full app-check.", TS: at(2*time.Minute + 20*time.Second)},
		subEntry("4", "Reproduce with non-live suites", attention.SubagentRunning, 2*time.Second),
		attention.Entry{Kind: kT, Text: "Ran make app-test SUITE=NonLive", ToolCallID: "k4", Parent: "task-4", ToolKind: "execute", ToolStatus: "in_progress", TS: at(time.Second)},
	)
}

func stepsDay() []projSpec {
	return withSeqs(running(conceptDay()), stepsEntries(false), map[string]api.SessionToolOutputResult{
		"s5": {Output: "AboutInfoTests.swift\nComposerModelTests.swift\nDiffModelTests.swift\nTranscriptLayoutTests.swift\n"},
	})
}

func stepsFailedDay() []projSpec {
	return withSeqs(running(conceptDay()), stepsEntries(true), map[string]api.SessionToolOutputResult{
		"s6": {Output: "grep: macos/SulkyTests/*.swift: No such file or directory\n"},
	})
}

// stepsHeadsDay is three subagents in the newest step: one at work, one
// done, one failed with its report.
func stepsHeadsDay() []projSpec {
	es := []attention.Entry{
		{Kind: kS, Text: "harness started (pid 4711)", TS: at(7 * time.Minute)},
		{Kind: kP, Text: "Check why the invoice tests fail.", TS: at(6 * time.Minute)},
		{Kind: kM, Text: "I'll have three subagents look at it from different sides.", TS: at(5 * time.Minute)},
		subEntry("r", "Reproduce with non-live suites", attention.SubagentRunning, 4*time.Second),
		childCall("r", "k1", "Ran make app-test SUITE=NonLive", "execute", 3*time.Second),
		subEntry("d", "Test TranscriptLayout in own worktree", attention.SubagentDone, 4*time.Minute),
		childCall("d", "k2", "Ran make app-test SUITE=TranscriptLayoutTests", "execute", 3*time.Minute),
		subEntry("f", "Check the invoice fixtures", attention.SubagentFailed, 4*time.Minute),
		childCall("f", "k3", "Read test/fixtures/invoice.json", "read", 3*time.Minute),
		childCall("f", "k4", "Ran npm test -- invoice", "execute", 3*time.Minute),
		{Kind: kM, Text: "exit 1: test/fixtures/invoice.json is missing", Parent: "task-f", TS: at(3 * time.Minute)},
	}
	es[len(es)-2].ToolStatus = "failed"
	return withSeqs(running(conceptDay()), es, nil)
}

// stepsPathsDay is a finished turn whose calls name long paths and one
// command that changes into a folder first.
func stepsPathsDay() []projSpec {
	cd := execEntry("p3", "git checkout -q --detach bd2ed5e2 && git log --oneline -3", 3*time.Minute, time.Second)
	cd.Text = "Ran cd /private/tmp/claude-501/-Users-dev--sulky-worktrees-app-sulky-hallo-sulky/5fcb781a-71b3-402c-9628-e21565ba0eb6/scratchpad/bisect && git checkout -q --detach bd2ed5e2 && git log --oneline -3"
	cd.Cwd = "/private/tmp/claude-501/-Users-dev--sulky-worktrees-app-sulky-hallo-sulky/5fcb781a-71b3-402c-9628-e21565ba0eb6/scratchpad/bisect"
	es := []attention.Entry{
		{Kind: kS, Text: "harness started (pid 4711)", TS: at(7 * time.Minute)},
		{Kind: kP, Text: "Read the notes, then bisect the layout failure.", TS: at(6 * time.Minute)},
		{Kind: kM, Text: "I'll read the notes first.", TS: at(5 * time.Minute)},
		readEntry("p1", "/Users/dev/.claude/projects/-Users-dev-Development-sulky/memory/sulky-foreground-runs.md", 4*time.Minute),
		{Kind: kT, Text: "Edit " + wsRoot + "macos/SulkyTests/TranscriptLayoutTests.swift", ToolCallID: "p2", ToolKind: "edit", ToolStatus: "completed", TS: at(3*time.Minute + 30*time.Second)},
		cd,
		readEntry("p4", "/Users/dev/.sulky/worktrees/app-sulky/hallo/sulky/docs/MAP.md", 2*time.Minute),
		{Kind: kM, Text: "bd2ed5e2 is the first commit that fails.", TS: at(time.Minute)},
		{Kind: attention.KindTurnEnd, Text: "end_turn", TS: at(time.Minute)},
	}
	return withSeqs(turnOver(conceptDay()), es, nil)
}

func init() {
	pickRound := func(t *testing.T, m *Model, keys ...string) {
		pick(m, "board", "shop/round-tax")
		drive(t, m, m.afterSelection(), 0) // the transcript, before O walks it
		key(t, m, keys...)
	}
	scenes = append(scenes,
		scene{id: "steps-pane", group: "Concept", title: "The running turn: older steps are one dim node under their message, the newest is open; a blank row before each step; line 1 “waiting on 1 subagent” (board 914)", cols: 170, rows: 40,
			data:  stepsDay,
			setup: func(t *testing.T, m *Model) { pickRound(t, m) }},
		scene{id: "steps-cursor", group: "Concept", title: "O: the cursor stands on a step as on a command run; enter or → opens it, y copies its commands (board 914)", cols: 170, rows: 40,
			data:  stepsDay,
			setup: func(t *testing.T, m *Model) { pickRound(t, m, "O", "k", "k", "k", "k", "k") }},
		scene{id: "steps-open", group: "Concept", title: "Opened: its calls hang under it as a second trail; ← closes it (board 914)", cols: 170, rows: 40,
			data:  stepsDay,
			setup: func(t *testing.T, m *Model) { pickRound(t, m, "O", "k", "k", "k", "k", "k", "enter") }},
		scene{id: "steps-thought", group: "Concept", title: "enter on an ended thought opens it whole (board 914)", cols: 170, rows: 40,
			data:  stepsDay,
			setup: func(t *testing.T, m *Model) { pickRound(t, m, "O", "k", "k", "enter") }},
		scene{id: "steps-failed", group: "Concept", title: "A call failed: the node counts it, the failed call stays a line, open by itself (board 914)", cols: 170, rows: 40,
			data:  stepsFailedDay,
			setup: func(t *testing.T, m *Model) { pickRound(t, m) }},
		scene{id: "steps-heads", group: "Concept", title: "A subagent head is one row; the failed one keeps its report line, in red (board 914)", cols: 150, rows: 18,
			data:  stepsHeadsDay,
			setup: func(t *testing.T, m *Model) { pickRound(t, m) }},
		scene{id: "steps-paths", group: "Concept", title: "Paths: relative to the workspace, ~/ under home, no /private, cut in the middle; a dim “in dir” after a cd command (board 914)", cols: 150, rows: 18,
			data:  stepsPathsDay,
			setup: func(t *testing.T, m *Model) { pickRound(t, m) }},
		scene{id: "steps-no-color", group: "Concept", title: "NO_COLOR: the steps keep their glyphs and the cursor is a “>” (board 914)", cols: 170, rows: 40, noColor: true,
			data:  stepsDay,
			setup: func(t *testing.T, m *Model) { pickRound(t, m, "O", "k", "k", "k", "k", "k") }},
	)
}
