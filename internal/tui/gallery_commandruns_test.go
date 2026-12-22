package tui

import (
	"testing"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
)

// Command runs (board 913): 3 or more consecutive calls that are not edits
// are one node of the trail; O walks it, enter opens it, an open command
// shows its $ lines, its facts and its output.

// execEntry is a finished shell call: its title (the harness words it "Ran
// <command>"), the whole command, when it began (ago) and how long it took.
func execEntry(id, command string, ago, took time.Duration) attention.Entry {
	s := at(ago)
	return attention.Entry{Kind: kT, Text: "Ran " + firstLine(command), ToolCallID: id, ToolKind: "execute", ToolStatus: "completed",
		TS: s, Command: command, StartedTS: s, EndedTS: s + took.Milliseconds()}
}

func readEntry(id, path string, ago time.Duration) attention.Entry {
	s := at(ago)
	return attention.Entry{Kind: kT, Text: "Read " + path, ToolCallID: id, ToolKind: "read", ToolStatus: "completed", TS: s, StartedTS: s, EndedTS: s + 300}
}

func editEntry(id string, ago time.Duration) attention.Entry {
	return attention.Entry{Kind: kT, Text: "Edit src/cart/tax.ts +12 −3", ToolCallID: id, ToolKind: "edit", ToolStatus: "completed", TS: at(ago),
		Files: []acp.Location{{Path: "src/cart/tax.ts"}}}
}

func exitCode(n int) *int { return &n }

// withSeqs numbers the entries and puts them on “Round tax per order”.
func withSeqs(ps []projSpec, es []attention.Entry, outs map[string]api.SessionToolOutputResult) []projSpec {
	for i := range es {
		es[i].Seq = int64(i + 1)
	}
	w := &ps[0].ws[0]
	w.transcript = es
	w.toolOuts = outs
	return ps
}

// runsStart is the prompt and the first message every run scene shares.
func runsStart() []attention.Entry {
	return []attention.Entry{
		{Kind: kS, Text: "harness started (pid 4711)", TS: at(14 * time.Minute)},
		{Kind: kP, Text: "Find where tax is rounded and make the cart round once per order. Run the cart tests.", TS: at(12 * time.Minute)},
		{Kind: kM, Text: "I'll look at the cart files first, then move the rounding into orderTotal().", TS: at(11*time.Minute + 5*time.Second)},
	}
}

// firstSeven are the 7 calls of the board's fold: 4 commands and 3 reads, 12 s
// from the first one's start to the last one's end; the first began base ago.
func firstSeven(base time.Duration) []attention.Entry {
	return []attention.Entry{
		execEntry("c1", "git ls-files | head -100", base, time.Second),
		execEntry("c2", `rg -n "roundTax|Math.round" src`, base-2*time.Second, time.Second),
		readEntry("c3", "src/cart/tax.ts", base-4*time.Second),
		readEntry("c4", "src/cart/round.ts", base-5*time.Second),
		readEntry("c5", "src/cart/total.ts", base-6*time.Second),
		execEntry("c6", "mkdir -p tmp/cache", base-8*time.Second, time.Second),
		execEntry("c7", "git status --short", base-10*time.Second, 2*time.Second),
	}
}

// commandRunsDay is the board's first screens: a run of 7 calls, an edit, the
// build; the turn is over.
func commandRunsDay() []projSpec {
	es := append(runsStart(), firstSeven(11*time.Minute)...)
	build := execEntry("c9", "npm run build", 7*time.Minute, 21*time.Second)
	build.Cwd = "web"
	es = append(es, editEntry("c8", 9*time.Minute), build,
		attention.Entry{Kind: kM, Text: "The build passes.", TS: at(6 * time.Minute)},
		attention.Entry{Kind: attention.KindTurnEnd, Text: "end_turn", TS: at(5 * time.Minute)})
	return withSeqs(conceptDay(), es, map[string]api.SessionToolOutputResult{
		"c9": {Output: "vite v5.4.2 building for production...\n✓ 312 modules transformed.\n" +
			"dist/index.html                 0.46 kB │ gzip:  0.30 kB\n" +
			"dist/assets/index-DiwrgTda.css  14.21 kB │ gzip:  3.88 kB\n" +
			"dist/assets/index-BDaN3tqK.js  211.04 kB │ gzip: 68.37 kB\n" +
			"✓ built in 20.9s\n", OutputCut: 2},
		"c1": {Output: stagedLsOutput()},
	})
}

// failedRunDay is the board's failed run: five calls with one failure, an
// edit, and three more calls; the turn is over.
func failedRunDay() []projSpec {
	failed := execEntry("d4", "npm test -- cart", 10*time.Minute-3*time.Second, 4200*time.Millisecond)
	failed.ToolStatus, failed.ExitCode, failed.Cwd = "failed", exitCode(2), "web"
	es := append(runsStart()[:2],
		attention.Entry{Kind: kM, Text: "The tests fail on the discount case. Let me look again.", TS: at(10*time.Minute + 5*time.Second)},
		execEntry("d1", "git status --short", 10*time.Minute, time.Second),
		readEntry("d2", "src/cart/tax.ts", 10*time.Minute-time.Second),
		readEntry("d3", "src/cart/tax.test.ts", 10*time.Minute-2*time.Second),
		failed,
		attention.Entry{Kind: attention.EntryToolFailed, Text: "failed Ran npm test -- cart – exited 2", ToolCallID: "d4", TS: at(10*time.Minute - 8*time.Second)},
		execEntry("d5", "git diff --stat", 10*time.Minute-9*time.Second, 2*time.Second),
		editEntry("d6", 9*time.Minute),
		execEntry("d7", "npm run lint", 8*time.Minute, 5*time.Second),
		execEntry("d8", "npm run build", 8*time.Minute-6*time.Second, 6*time.Second),
		execEntry("d9", "npm test -- cart", 8*time.Minute-13*time.Second, 3*time.Second),
		attention.Entry{Kind: attention.KindTurnEnd, Text: "end_turn", TS: at(7 * time.Minute)})
	return withSeqs(conceptDay(), es, map[string]api.SessionToolOutputResult{"d4": {Output: stagedNpmOutput()}})
}

// runningRunDay is the board's running turn: the head counts the ended calls,
// its clock runs, the call in flight stands under it.
func runningRunDay() []projSpec {
	calls := firstSeven(11 * time.Second)
	last := calls[len(calls)-1]
	last.ToolStatus, last.EndedTS = "in_progress", 0
	calls[len(calls)-1] = last
	es := append(runsStart(), calls...)
	return withSeqs(conceptDay(), es, nil)
}

// longCommandDay is a call whose command runs over several lines.
func longCommandDay() []projSpec {
	long := execEntry("e3", "git diff --stat origin/main...HEAD &&\n"+
		"npm run lint -- --max-warnings=0 src/cart src/checkout src/invoice &&\n"+
		"docker compose -f compose.dev.yml run --rm web npm test -- cart checkout invoice --reporter=dot", 9*time.Minute, 38*time.Second)
	long.Text = "Ran git diff --stat origin/main...HEAD && npm run lint -- --max-warnings=0 src/cart src/checkout src/invoice && docker compose -f compose.dev.yml run --rm web npm test -- cart checkout invoice --reporter=dot"
	es := append(runsStart(), editEntry("e1", 11*time.Minute), long,
		attention.Entry{Kind: attention.KindTurnEnd, Text: "end_turn", TS: at(5 * time.Minute)})
	return withSeqs(conceptDay(), es, map[string]api.SessionToolOutputResult{"e3": {
		Output: "\n ✓ src/cart/tax.test.ts (22 tests) 14ms\n ✓ src/checkout/summary.test.tsx (9 tests) 21ms\n ✓ src/invoice/build.test.ts (7 tests) 12ms\n", OutputCut: 6}})
}

func init() {
	pickRound := func(t *testing.T, m *Model, keys ...string) {
		pick(m, "inbox", "shop/round-tax")
		key(t, m, keys...)
	}
	scenes = append(scenes,
		scene{id: "runs-fold", group: "Concept", title: "A run of 3 or more calls that are not edits is one node, “Ran 4 commands · read 3 files · 12 s”; the edit and the single call stay lines (board 913)", cols: 150, rows: 24,
			data: commandRunsDay, concept: true,
			setup: func(t *testing.T, m *Model) { pickRound(t, m) }},
		scene{id: "runs-cursor", group: "Concept", title: "O: the cursor stands on the fold as on a call; enter or → opens it, y copies its commands, one per line (board 913)", cols: 150, rows: 24,
			data: commandRunsDay, concept: true,
			setup: func(t *testing.T, m *Model) { pickRound(t, m, "O", "k", "k") }},
		scene{id: "runs-open", group: "Concept", title: "Opened: its calls hang under it as a second trail, 5 cells per row like a subagent's; ← on the head closes it (board 913)", cols: 150, rows: 24,
			data: commandRunsDay, concept: true,
			setup: func(t *testing.T, m *Model) { pickRound(t, m, "O", "k", "k", "enter") }},
		scene{id: "runs-card", group: "Concept", title: "enter on a command: its $ line, the facts, then the output under the │ guide (board 913)", cols: 150, rows: 24,
			data: commandRunsDay, concept: true,
			setup: func(t *testing.T, m *Model) { pickRound(t, m, "O", "enter") }},
		scene{id: "runs-failed", group: "Concept", title: "A failed call stays a line under its fold; in a finished turn it is closed until opened (board 913, decision 2)", cols: 150, rows: 24,
			data: failedRunDay, concept: true,
			setup: func(t *testing.T, m *Model) { pickRound(t, m) }},
		scene{id: "runs-failed-open", group: "Concept", title: "Under a fold the person opened, the failed command's card opens by itself: the $ line, “exit 2 · 4.2 s · in web/”, the output (board 913, decision 2)", cols: 150, rows: 40,
			data: failedRunDay, concept: true,
			setup: func(t *testing.T, m *Model) { pickRound(t, m, "O", "k", "k", "k", "enter") }},
		scene{id: "runs-running", group: "Concept", title: "While the turn runs the head counts the ended calls and its clock runs; the call in flight is the line under it (board 913, decision 5)", cols: 150, rows: 18,
			data: runningRunDay, concept: true,
			setup: func(t *testing.T, m *Model) { pickRound(t, m) }},
		scene{id: "runs-long", group: "Concept", title: "A multi-line command: every line under its $, a long one wrapped two cells in; the row above it is cut as always (board 913)", cols: 150, rows: 24,
			data: longCommandDay, concept: true,
			setup: func(t *testing.T, m *Model) { pickRound(t, m, "O", "enter") }},
		scene{id: "runs-no-color", group: "Concept", title: "NO_COLOR: the fold keeps its glyph and the cursor is a “>” (board 913)", cols: 150, rows: 24, noColor: true,
			data: commandRunsDay, concept: true,
			setup: func(t *testing.T, m *Model) { pickRound(t, m, "O", "k", "k", "enter") }},
	)
}
