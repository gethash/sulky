package tui

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gethash/sulky/internal/attention"
)

// Steps in the running turn (board 118): a step is an agent message or
// thought and the calls after it, up to the next message or thought. Once
// the next one arrives, the finished step's calls fold into one dim node
// under it in the turn fold's words ("1 edit +4 −1 · 1 command · 1 subagent
// · 1m 04s", "· 1 failed" when a call failed). What must stay in sight
// stays a line under the node: a failed call, a request that waits, a
// subagent still at work, a decision. A step of one call, the newest step
// and every turn that ended stay as they are. A blank row stands before a
// step's message or thought in the running turn, none inside a step.
//
// Everywhere, an agent message more calls follow in its turn is dim, and an
// ended thought is one line, "thought · <first words>…", that O opens whole.

// stepPrefix and thoughtPrefix lead the walk's ids of a step's node (named
// by its first call, so it stays while calls arrive) and of an ended
// thought (named by its entry's seq).
const (
	stepPrefix    = "step:"
	thoughtPrefix = "thought:"
)

// prose reports whether a block is an agent message or thought.
func prose(b tblock) bool {
	return b.entry != nil && (b.entry.Kind == attention.KindMessage || b.entry.Kind == attention.KindThought)
}

// turnBreak reports whether a block ends a turn or starts one.
func turnBreak(b tblock) bool {
	if b.entry == nil {
		return false
	}
	switch b.entry.Kind {
	case attention.KindPrompt, attention.KindTurnEnd, attention.KindError:
		return true
	}
	return false
}

// markProse marks the messages and thoughts of one run's blocks: an interim
// message, an ended thought (a node of the walk when walkable) and, in the
// running turn (live, the run's last turn still going) with ac.steps, the
// blank rows and the folded steps.
func markProse(blocks []tblock, live, walkable bool, ac trailCtx) {
	// callsAfter[i]: a run of calls follows block i in its turn.
	callsAfter := make([]bool, len(blocks))
	more := false
	for i := len(blocks) - 1; i >= 0; i-- {
		callsAfter[i] = more
		switch {
		case turnBreak(blocks[i]):
			more = false
		case blocks[i].run != nil:
			more = true
		}
	}
	for i := range blocks {
		b := &blocks[i]
		if b.entry == nil {
			continue
		}
		switch b.entry.Kind {
		case attention.KindMessage:
			b.interim = callsAfter[i]
		case attention.KindThought:
			if live && i == len(blocks)-1 {
				continue // still streaming: its three rows
			}
			b.thought = &tnode{kind: "thought", callID: thoughtPrefix + strconv.FormatInt(b.entry.Seq, 10), walkable: walkable}
		}
	}
	if !live || !ac.steps {
		return
	}
	start := 0
	for i := range blocks {
		if blocks[i].entry != nil && blocks[i].entry.Kind == attention.KindPrompt {
			start = i + 1
		}
	}
	// proseAfter: a message or thought follows, so the step before it ended.
	proseAfter := false
	for i := len(blocks) - 1; i >= start; i-- {
		b := &blocks[i]
		switch {
		case prose(*b):
			b.gap = true
			proseAfter = true
		case b.run != nil && proseAfter:
			b.run = foldStep(b.raw, b.run, ac)
		}
	}
}

// keptInStep reports whether a node stays a line under a folded step.
func keptInStep(n *tnode) bool {
	switch {
	case n.failed, n.perm, n.running, len(n.notes) > 0:
		return true
	case n.kind == "decision", n.kind == "plan":
		return true
	case n.kind == "sub" && n.sub != nil:
		return n.sub.status == attention.SubagentRunning || n.sub.status == attention.SubagentWaits
	}
	return false
}

// foldStep folds one finished step: raw are its nodes as they came, run the
// same after its command runs folded. Its head and the lines that stay, or,
// opened (ac.folds), the head with every node under it as a second trail;
// a step of one call, or one where nothing would fold away, comes back as
// it was.
func foldStep(raw, run []*tnode, ac trailCtx) []*tnode {
	id, calls := "", 0
	for _, n := range raw {
		if id == "" && n.callID != "" {
			id = stepPrefix + n.callID
		}
		if n.kind == "call" || n.kind == "sub" {
			calls++
		}
	}
	var kept []*tnode
	hidden := 0
	for _, n := range run {
		if keptInStep(n) {
			kept = append(kept, n)
		} else {
			hidden++
		}
	}
	if id == "" || calls < 2 || hidden == 0 {
		return run
	}
	plain, styled, cmds := stepWords(raw, ac)
	head := &tnode{kind: "step", callID: id, text: plain, fold: &foldInfo{cmds: cmds, words: styled}}
	if ac.folds[id] {
		for _, n := range run {
			if n.foldID == "" {
				n.foldID = id
			}
		}
		head.children = run
		return []*tnode{head}
	}
	return append([]*tnode{head}, kept...)
}

// stepCategories are what a step's head counts, in the turn fold's order
// (the app's ToolCategory): the words for one and for more.
var stepCategories = []struct{ one, many string }{
	{"read", "reads"}, {"search", "searches"}, {"edit", "edits"}, {"command", "commands"},
	{"fetch", "fetches"}, {"subagent", "subagents"}, {"other tool", "other tools"},
}

// stepCategory is the index in stepCategories a node counts as (-1: none).
func stepCategory(n *tnode) int {
	switch {
	case n.kind == "sub":
		return 5
	case n.kind != "call":
		return -1
	case n.sulky != nil:
		return 6
	}
	switch n.tkind {
	case "read":
		return 0
	case "search":
		return 1
	case "edit", "delete", "move":
		return 2
	case "execute":
		return 3
	case "fetch":
		return 4
	}
	return 6
}

// stepWords are a step's head words, plain and styled ("1 edit +4 −1 · 1
// command · 1 subagent · 1m 04s · 1 failed"), and the commands it holds,
// for y. Every call counts, the ones that stay lines too; the time runs
// from the first call's start to the last one's end.
func stepWords(raw []*tnode, ac trailCtx) (plain, styled string, cmds []string) {
	var counts [7]int
	var lines [2]int
	var first, last int64
	failed := 0
	for _, n := range raw {
		c := stepCategory(n)
		if c < 0 {
			continue
		}
		counts[c]++
		if n.failed {
			failed++
		}
		if c == 2 {
			if l, ok := editCounts(n, ac); ok {
				lines[0] += l[0]
				lines[1] += l[1]
			}
		}
		if c == 3 {
			cmds = append(cmds, cmp.Or(n.command, n.cmd, n.text))
		}
		start := cmp.Or(n.started, n.ts)
		if start > 0 && (first == 0 || start < first) {
			first = start
		}
		last = max(last, cmp.Or(n.ended, n.ts))
	}
	var ps, ss []string
	for c, k := range counts {
		if k == 0 {
			continue
		}
		w := stepCategories[c].many
		if k == 1 {
			w = stepCategories[c].one
		}
		p := strconv.Itoa(k) + " " + w
		s := sDim.Render(p)
		if c == 2 {
			if lc := lineCounts(lines); lc != "" {
				p += " " + plainCounts(lines)
				s += sDim.Render(" ") + lc
			}
		}
		ps, ss = append(ps, p), append(ss, s)
	}
	more := func(p string) {
		ps, ss = append(ps, p), append(ss, sDim.Render(p))
	}
	if first > 0 && last > first {
		more(clock(time.Duration(last-first)*time.Millisecond, true))
	}
	if failed > 0 {
		more(fmt.Sprintf("%d failed", failed))
	}
	return strings.Join(ps, " · "), strings.Join(ss, sDim.Render(" · ")), cmds
}

// editCounts are the lines an edit added and removed: the daemon's counts
// where it has them (a finished turn's), else the ones its title ends in.
func editCounts(n *tnode, ac trailCtx) ([2]int, bool) {
	if c, ok := ac.edits[n.callID]; ok && n.callID != "" {
		return c, true
	}
	var c [2]int
	f := strings.Fields(n.text)
	found := false
	for i := len(f) - 1; i >= 0; i-- {
		w := f[i]
		sign, rest := "", w
		for _, s := range []string{"+", "-", "−"} {
			if r, ok := strings.CutPrefix(w, s); ok {
				sign, rest = s, r
				break
			}
		}
		v, err := strconv.Atoi(rest)
		if sign == "" || err != nil {
			break
		}
		if sign == "+" {
			c[0] += v
		} else {
			c[1] += v
		}
		found = true
	}
	return c, found
}

// plainCounts are an edit's counts without colours: "+4 −1".
func plainCounts(n [2]int) string {
	var parts []string
	if n[0] > 0 {
		parts = append(parts, "+"+strconv.Itoa(n[0]))
	}
	if n[1] > 0 {
		parts = append(parts, "−"+strconv.Itoa(n[1]))
	}
	return strings.Join(parts, " ")
}

// thoughtNode draws an ended thought: one line, "thought · <first
// words>…", cut at the pane's edge; opened (O), the whole thought.
func thoughtNode(b tblock, ac trailCtx, w int) []string {
	n := b.thought
	limit := 1
	if ac.folds[n.callID] {
		limit = 0
	}
	lines := thoughtRows(b.entry.Text, "thought · ", w, limit)
	if len(lines) == 0 {
		return nil
	}
	if n.walkable && ac.sel == n.callID {
		lines[0] = selectedLine(lines[0], w)
		if ac.selOut != nil {
			*ac.selOut = len(lines) - 1
		}
	}
	return lines
}
