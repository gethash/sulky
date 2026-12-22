package tui

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// A command run (board 913): 3 or more consecutive calls that are not edits
// are one node of the trail, "Ran 4 commands · read 3 files · 12 s", with
// the words and counts of the app's head. A message, a thought, an edit, a
// subagent or a decision ends the stretch. A failed call, a request that
// waits and, while the turn runs, a call still in flight or the newest one
// stay lines of the trail; the head counts the others. Opened, the calls
// hang under it as a second trail.

// maxCardCommand is how many lines of a command an open call shows; the
// rest is counted (y copies it whole).
const maxCardCommand = 20

// foldPrefix leads a fold node's id. The first call of its stretch names it,
// so it stays while more calls arrive.
const foldPrefix = "fold:"

// foldable reports whether a node can be part of a command run: a call of
// the agent's, not an edit, not one of sulky's own tools (those have words of
// their own).
func foldable(n *tnode) bool {
	// A call that names no kind (a log from before the daemon kept kinds)
	// cannot be counted as anything: it stays a line.
	if n.kind != "call" || n.sulky != nil || n.tkind == "" {
		return false
	}
	switch n.tkind {
	case "edit", "delete", "move":
		return false
	}
	return true
}

// foldRuns replaces the stretches of 3 or more foldable calls of a run of
// steps by fold nodes. live: the turn goes on after the run; tail: nothing
// came after it, so its newest call stays a line.
func foldRuns(nodes []*tnode, live, tail bool, ac trailCtx) []*tnode {
	var out []*tnode
	for i := 0; i < len(nodes); {
		if !foldable(nodes[i]) {
			autoOpen(nodes[i], live)
			out = append(out, nodes[i])
			i++
			continue
		}
		j := i
		for j < len(nodes) && foldable(nodes[j]) {
			j++
		}
		out = append(out, foldStretch(nodes[i:j], live, tail && j == len(nodes), ac)...)
		i = j
	}
	return out
}

// autoOpen: a failed command's card opens by itself in the running turn.
func autoOpen(n *tnode, on bool) {
	n.auto = on && n.failed && n.tkind == "execute"
}

// foldStretch is one stretch of calls as its head and the lines that stay
// (or, when the person opened it, the head with every call under it).
func foldStretch(calls []*tnode, live, newest bool, ac trailCtx) []*tnode {
	id := ""
	for _, n := range calls {
		if n.callID != "" {
			id = foldPrefix + n.callID
			break
		}
	}
	var hidden, kept []*tnode
	for k, n := range calls {
		if n.failed || n.perm || (live && (n.running || (newest && k == len(calls)-1))) {
			kept = append(kept, n)
		} else {
			hidden = append(hidden, n)
		}
	}
	// A fold of one call would say no more than the call: it needs two.
	if id == "" || len(calls) < 3 || len(hidden) < 2 {
		for _, n := range calls {
			autoOpen(n, live)
		}
		return calls
	}
	head := &tnode{kind: "fold", callID: id, fold: &foldInfo{}}
	var counts [5]int
	var first, last int64
	for _, n := range hidden {
		switch n.tkind {
		case "execute":
			counts[0]++
			head.fold.cmds = append(head.fold.cmds, cmp.Or(n.command, n.cmd, n.text))
		case "read":
			counts[1]++
		case "search":
			counts[2]++
		case "fetch":
			counts[3]++
		default:
			counts[4]++
		}
		start := cmp.Or(n.started, n.ts)
		if first == 0 || (start > 0 && start < first) {
			first = start
		}
		last = max(last, cmp.Or(n.ended, n.ts))
	}
	failed := 0
	for _, n := range calls {
		if n.failed {
			failed++
		}
	}
	end := time.UnixMilli(last)
	if live && newest { // the head's clock runs while the turn does
		end = ac.now
		if end.IsZero() {
			end = time.Now()
		}
	}
	head.text = foldHeadText(counts, first, end, failed)
	if ac.folds[id] {
		for _, n := range calls {
			n.foldID = id
			autoOpen(n, true)
		}
		head.children = calls
		return []*tnode{head}
	}
	for _, n := range kept {
		autoOpen(n, live)
	}
	return append([]*tnode{head}, kept...)
}

// foldHeadText: "Ran 4 commands · read 3 files · 12 s · 1 failed".
func foldHeadText(counts [5]int, first int64, end time.Time, failed int) string {
	// noun is for the words plural cannot form by adding "s": search →
	// searches, fetch → fetches.
	noun := func(n int, one, many string) string {
		if n == 1 {
			return "1 " + one
		}
		return strconv.Itoa(n) + " " + many
	}
	var parts []string
	if n := counts[0]; n > 0 {
		parts = append(parts, "Ran "+plural(n, "command"))
	}
	if n := counts[1]; n > 0 {
		parts = append(parts, "read "+plural(n, "file"))
	}
	if n := counts[2]; n > 0 {
		parts = append(parts, noun(n, "search", "searches"))
	}
	if n := counts[3]; n > 0 {
		parts = append(parts, noun(n, "fetch", "fetches"))
	}
	if n := counts[4]; n > 0 {
		parts = append(parts, plural(n, "other tool"))
	}
	if len(parts) > 0 && counts[0] == 0 {
		parts[0] = strings.ToUpper(parts[0][:1]) + parts[0][1:]
	}
	if first > 0 {
		if d := end.Sub(time.UnixMilli(first)); d > 0 {
			parts = append(parts, clock(d, false))
		}
	}
	if failed > 0 {
		parts = append(parts, fmt.Sprintf("%d failed", failed))
	}
	return strings.Join(parts, " · ")
}

// clock words how long a command ran: "12 s", "1m 05s"; one call's facts
// keep a decimal under 10 s ("4.2 s").
func clock(d time.Duration, decimal bool) string {
	switch {
	case d >= time.Minute:
		return duration(d)
	case decimal && d < 10*time.Second:
		return fmt.Sprintf("%.1f s", d.Seconds())
	case d < 500*time.Millisecond:
		return "<1 s"
	}
	return fmt.Sprintf("%d s", int(d.Seconds()+0.5))
}

// ---- an open call ----

// cardWorthy reports whether an execute call has something to open besides
// its output: a command its row cannot show whole (more than one line, or
// cut at w) or a failure.
func (n *tnode) cardWorthy(w int) bool {
	if n.tkind != "execute" {
		return false
	}
	if n.failed || strings.Contains(strings.TrimSpace(n.command), "\n") {
		return true
	}
	return w > 0 && ansi.StringWidth(" └ "+n.text) > w
}

// isOpen reports whether the call's card is open: the person opened it, or
// it opens by itself (a failed command in the running turn, or under a fold
// that is open) and the person has not closed it.
func (n *tnode) isOpen(o *toolOut) bool {
	if o != nil && o.open {
		return true
	}
	return n.auto && (o == nil || !o.shut)
}

// cardLines draws an open call under its row: an execute call's command, its
// facts, then the output behind the guide. under is what stands before the
// call's glyph column.
func (n *tnode) cardLines(o *toolOut, under string, w int, p pathCtx) []string {
	if !n.isOpen(o) {
		return nil
	}
	if o == nil {
		o = &toolOut{}
	}
	// O opens every call: one with no output and nothing more to show than
	// its row stays a line.
	if o.loaded && len(o.rows)+o.cut == 0 && !n.cardWorthy(w) {
		return nil
	}
	var out []string
	if n.tkind == "execute" {
		out = append(out, n.commandLines(under, w)...)
		if f := n.facts(p); f != "" {
			out = append(out, truncate(sDim.Render(under+" ")+f, w))
		}
	}
	return append(out, o.lines(under, w)...)
}

// commandLines: "$ <line>" for every line of the command, a wrapped line
// continuing two cells in; the title where the harness named no command.
func (n *tnode) commandLines(under string, w int) []string {
	cmd := strings.TrimRight(cmp.Or(n.command, n.cmd, n.text), "\n ")
	lead := sDim.Render(under + " ")
	avail := max(10, w-ansi.StringWidth(under)-1-2)
	var out []string
	lines := strings.Split(cmd, "\n")
	for li, l := range lines {
		if len(out) >= maxCardCommand {
			out = append(out, truncate(lead+sDim.Render(fmt.Sprintf("… %d more lines", len(lines)-li)), w))
			break
		}
		l = strings.ReplaceAll(strings.TrimRight(l, " \t\r"), "\t", "    ")
		for wi, part := range strings.Split(ansi.Wrap(l, avail, ""), "\n") {
			p := "$ "
			if wi > 0 {
				p = "  "
			}
			out = append(out, truncate(lead+sPlain.Render(p+strings.TrimRight(part, " ")), w))
		}
	}
	return out
}

// facts is the line under the command: "exit 2 · 4.2 s · in web/". The exit
// status only when it is not 0 (red); what the harness did not report is left
// out, and with nothing left the line is too.
func (n *tnode) facts(p pathCtx) string {
	var rest []string
	if n.started > 0 && n.ended > n.started {
		rest = append(rest, clock(time.Duration(n.ended-n.started)*time.Millisecond, true))
	}
	if n.cwd != "" {
		rest = append(rest, "in "+p.shortDir(n.cwd)+"/")
	}
	tail := sDim.Render(strings.Join(rest, " · "))
	switch {
	case n.exit != nil && *n.exit != 0 && len(rest) > 0:
		return sErr.Render("exit "+strconv.Itoa(*n.exit)) + sDim.Render(" · ") + tail
	case n.exit != nil && *n.exit != 0:
		return sErr.Render("exit " + strconv.Itoa(*n.exit))
	case len(rest) > 0:
		return tail
	}
	return ""
}
