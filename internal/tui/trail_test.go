package tui

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

// The step trail: calls on ┌ ├ └, a decision under its call, a failed call
// in words, a permission with ⏸, subagents as nodes with their own calls,
// a finished one as its head alone, earlier runs behind a divider; in the
// running turn the finished step folds, the decided call staying a line.
func TestStepTrail(t *testing.T) {
	m, _ := conceptModel(t, nil)
	m.Update(tea.WindowSizeMsg{Width: 200, Height: 45})
	pick(m, "inbox", "shop/round-tax")
	drive(t, m, m.afterSelection(), 0)
	v := plain(m)
	order := []string{
		"» Find out why the cart total is off by a cent.",
		"restarted · OpenCode",
		" ┌ Edit src/cart/tax.ts",
		" ├ failed Run npm test -- cart",
		"· turn ended after 1m 12s · 2 files",
		"restarted · Claude Code",
		"attached shot.png, totals.csv",
		" ┌ 1 read · 1 other tool",
		" └ Run go test ./cart/...",
		"     ✓ allowed once",
		" ├ subagent · Check the tax tests for per-line rounding · done · 4 tools · 1 file",
		" └ subagent · Find every caller of lineTax() · waits for you · 9 tools · 0 files",
		"   └ ⏸ Run grep -rn lineTax src",
	}
	at := 0
	for _, want := range order {
		i := strings.Index(v[at:], want)
		if i < 0 {
			t.Fatalf("trail misses %q after offset %d:\n%s", want, at, v)
		}
		at += i + len(want)
	}
	if strings.Count(v, "restarted ·") != 2 {
		t.Fatalf("the workspace's first run is no restart:\n%s", v)
	}
	if strings.Contains(v, "Grep \"round(\" test/cart") || strings.Contains(v, "Two tests assert per-line rounding") {
		t.Fatalf("a finished subagent is its head alone:\n%s", v)
	}
	for _, chip := range []string{"Claude Code · Opus 5.5 · sulky/checkout-v2 ↑3 +36 −7 · PR #12 passing · run :10040 · 2 subagents", "asked by a subagent: Find every caller"} {
		if !strings.Contains(v, chip) {
			t.Fatalf("pane misses %q:\n%s", chip, v)
		}
	}
}

func TestTrailCapsSubagentCalls(t *testing.T) {
	es := []attention.Entry{{Seq: 1, Kind: attention.KindSubagent, Text: "Survey", ToolCallID: "s"}}
	for i := range 9 {
		es = append(es, attention.Entry{Seq: int64(i + 2), Kind: attention.KindToolCall, Text: "step " + string(rune('a'+i)), ToolCallID: "c" + string(rune('a'+i)), Parent: "s"})
	}
	v := ansi.Strip(renderTranscript(es, 60, 20))
	if !strings.Contains(v, "… 3 earlier") || strings.Contains(v, "step a") || !strings.Contains(v, "step i") {
		t.Fatalf("inner calls not capped:\n%s", v)
	}
}

// A request whose turn ended unanswered waits no more; a decision goes to
// the request it names.
func TestTrailRequestMarks(t *testing.T) {
	es := []attention.Entry{
		{Seq: 1, Kind: attention.KindPrompt, Text: "go"},
		{Seq: 2, Kind: attention.KindPermission, Text: "Run a", ToolCallID: "a"},
		{Seq: 3, Kind: attention.KindTurnEnd, Text: "cancelled"},
		{Seq: 4, Kind: attention.KindPrompt, Text: "again"},
		{Seq: 5, Kind: attention.KindPermission, Text: "Run b", ToolCallID: "b"},
		{Seq: 6, Kind: attention.KindPermission, Text: "Run c", ToolCallID: "c"},
		{Seq: 7, Kind: attention.KindDecision, Text: "reject_once: Run b", Approval: "s1:5"},
	}
	v := ansi.Strip(renderTranscript(es, 60, 20))
	for _, want := range []string{"└ ⏸ Run a – not answered", "┌ Run b", "│   ✓ denied", "└ ⏸ Run c"} {
		if !strings.Contains(v, want) {
			t.Fatalf("misses %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "Run c – not answered") {
		t.Fatalf("the open request is not stale:\n%s", v)
	}
}

// A decision of the harness's own reviewer (Codex's Guardian Review)
// stands on its own: it answers none of sulky's requests, so an open one
// stays open, and it names the call, how and the risk.
func TestTrailReviewerDecisions(t *testing.T) {
	es := []attention.Entry{
		{Seq: 1, Kind: attention.KindPrompt, Text: "go"},
		{Seq: 2, Kind: attention.KindPermission, Text: "Run a", ToolCallID: "a"},
		{Seq: 3, Kind: attention.KindDecision, Text: "allow_once: echo: whoami", DecidedBy: attention.DecidedByReviewer, Rule: "low"},
		{Seq: 4, Kind: attention.KindToolCall, Text: "echo: whoami", ToolCallID: "x"},
		{Seq: 5, Kind: attention.KindDecision, Text: "reject_once: echo: leak", DecidedBy: attention.DecidedByReviewer},
	}
	v := ansi.Strip(renderTranscript(es, 80, 20))
	for _, want := range []string{"⏸ Run a", "✓ echo: whoami allowed by the agent's reviewer (risk low)", "echo: whoami", "✗ echo: leak denied by the agent's reviewer"} {
		if !strings.Contains(v, want) {
			t.Fatalf("misses %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "allowed once") {
		t.Fatalf("a reviewer's decision answered sulky's request:\n%s", v)
	}
}

// A run is a session: a fork names its source in its divider and does not
// load it as an earlier run (its transcript starts with it); a new harness
// process inside a run draws no divider.
func TestRunDividers(t *testing.T) {
	m, r := conceptModel(t, forkDay())
	m.Update(tea.WindowSizeMsg{Width: 200, Height: 45})
	pick(m, "inbox", "shop/round-tax")
	drive(t, m, m.afterSelection(), 0)
	v := plain(m)
	if !regexp.MustCompile(`forked from today \d\d:\d\d · Claude Code · today \d\d:\d\d`).MatchString(v) {
		t.Fatalf("fork divider missing:\n%s", v)
	}
	if strings.Contains(v, "restarted ·") {
		t.Fatalf("a fork and a new process in it are no restart:\n%s", v)
	}
	if n := strings.Count(v, "Tax should be rounded per order"); n != 1 {
		t.Fatalf("the fork's source shows %d times:\n%s", n, v)
	}
	for _, p := range r.find(api.MSessionTranscript) {
		if strings.Contains(p, `"r-oc"`) {
			t.Fatalf("the fork's source was loaded as a run: %v", r.find(api.MSessionTranscript))
		}
	}

	// A reclaim: two processes, one run, no divider.
	es := []attention.Entry{
		{Seq: 1, Kind: attention.KindSystem, Text: "harness started (pid 1)"},
		{Seq: 2, Kind: attention.KindPrompt, Text: "go"},
		{Seq: 3, Kind: attention.KindSystem, Text: "harness started (pid 2)"},
		{Seq: 4, Kind: attention.KindMessage, Text: "back"},
	}
	if v := ansi.Strip(renderTranscript(es, 60, 10)); strings.Contains(v, "restarted") || strings.Contains(v, "harness started") {
		t.Fatalf("a reclaim draws a divider:\n%s", v)
	}

	// A fork with nothing older left: its divider stands at the top; an
	// unknown source says so.
	now := time.Now()
	src := store.Session{ID: "a", Harness: "claude", CreatedAt: now.Add(-time.Minute).UnixMilli()}
	fork := store.Session{ID: "b", Harness: "opencode", ForkedFrom: "a", CreatedAt: now.UnixMilli()}
	m2 := New(nil, nil)
	m2.history["b"] = &history{complete: true, sources: map[string]store.Session{"b": src}}
	if runs := m2.sessionRuns(&fork, es); len(runs) != 1 || !strings.HasPrefix(runs[0].divider, "forked from ") || !strings.Contains(runs[0].divider, " · OpenCode · ") || strings.Contains(runs[0].divider, "earlier run") {
		t.Fatalf("fork at the top: %+v", runs)
	}
	m2.history["b"] = &history{complete: true}
	if runs := m2.sessionRuns(&fork, es); !strings.HasPrefix(runs[0].divider, "forked from an earlier run · OpenCode · ") {
		t.Fatalf("unknown source: %q", runs[0].divider)
	}
	m2.history["b"] = &history{loading: true}
	if runs := m2.sessionRuns(&fork, es); runs[0].divider != "" {
		t.Fatalf("divider while loading: %q", runs[0].divider)
	}
	first := store.Session{ID: "c", Harness: "claude", CreatedAt: now.UnixMilli()}
	m2.history["c"] = &history{complete: true}
	if runs := m2.sessionRuns(&first, es); runs[0].divider != "" {
		t.Fatalf("the workspace's first run is no restart: %q", runs[0].divider)
	}

	// Sources that are not the run right before: s1, s2, s3 a fork of s1,
	// s4 a fork of s3. s4's transcript starts with s3's, which starts with
	// s1's, so only s2 is an earlier run of its own.
	at := func(min int) int64 { return now.Add(time.Duration(min-10) * time.Minute).UnixMilli() }
	s1 := store.Session{ID: "s1", Harness: "claude", CreatedAt: at(1)}
	s2 := store.Session{ID: "s2", Harness: "claude", CreatedAt: at(2)}
	s3 := store.Session{ID: "s3", Harness: "claude", ForkedFrom: "s1", CreatedAt: at(3)}
	s4 := store.Session{ID: "s4", Harness: "claude", ForkedFrom: "s3", CreatedAt: at(4)}
	for _, c := range []struct {
		cur     store.Session
		runs    []string
		sources map[string]string
	}{
		{s3, []string{"s2"}, map[string]string{"s3": "s1"}},
		{s4, []string{"s2"}, map[string]string{"s4": "s3", "s3": "s1"}},
	} {
		m3, r3 := conceptModel(t, nil)
		r3.runs["shop/forks"] = []store.Session{s4, s3, s2, s1}
		for _, s := range []string{"s1", "s2", "s3"} {
			r3.transcripts[s] = []attention.Entry{{Seq: 1, Kind: attention.KindPrompt, Text: "prompt of " + s}}
		}
		msg := m3.loadHistory(item{ref: "shop/forks", session: &c.cur})().(historyMsg)
		var runs []string
		for _, run := range msg.hist.runs {
			runs = append(runs, run.sess.ID)
		}
		sources := map[string]string{}
		for fork, src := range msg.hist.sources {
			sources[fork] = src.ID
		}
		if !slices.Equal(runs, c.runs) || !maps.Equal(sources, c.sources) || !msg.hist.complete {
			t.Fatalf("history of %s: runs %v sources %v complete %v", c.cur.ID, runs, sources, msg.hist.complete)
		}
		var loaded []string
		for _, p := range r3.find(api.MSessionTranscript) {
			if strings.Contains(p, `"s1"`) || strings.Contains(p, `"s3"`) {
				loaded = append(loaded, p)
			}
		}
		if len(loaded) != 0 {
			t.Fatalf("history of %s loaded a fork's source: %v", c.cur.ID, loaded)
		}
	}

	day := time.Date(2026, 12, 8, 15, 0, 0, 0, time.Local)
	for ms, want := range map[int64]string{
		time.Date(2026, 12, 8, 9, 5, 0, 0, time.Local).UnixMilli():  "today 09:05",
		time.Date(2026, 12, 7, 23, 0, 0, 0, time.Local).UnixMilli(): "Dec 7 23:00",
		time.Date(2025, 3, 1, 8, 0, 0, 0, time.Local).UnixMilli():   "Mar 1 2025 08:00",
	} {
		if got := runTime(ms, day); got != want {
			t.Fatalf("runTime = %q, want %q", got, want)
		}
	}
}
