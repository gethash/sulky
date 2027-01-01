package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/gethash/sulky/internal/store"
)

// L reads the agent's own task list (its checklist, ACP's plan update) over
// the pane as z opens the rewind (board 920). The list is already part of
// every status row, so nothing is fetched: the overlay reads the session as
// the board has it now and follows the agent while it stays open. The pane's
// head carries the count, and a running turn says which step it is on.

// The statuses of a plan entry, as ACP names them.
const (
	taskDone    = "completed"
	taskCurrent = "in_progress"
)

// taskProgress is how far an agent's checklist is.
type taskProgress struct {
	done, total int
	// current indexes the entry the agent works on: the first one in
	// progress, else the first one still open; -1 when every entry is done.
	current int
}

// planProgress counts a plan. An entry with a status sulky does not know
// counts as open, so a harness that leaves the status out still shows.
func planProgress(plan []store.PlanEntry) taskProgress {
	p := taskProgress{total: len(plan), current: -1}
	open := -1
	for i, e := range plan {
		switch e.Status {
		case taskDone:
			p.done++
		case taskCurrent:
			if p.current < 0 {
				p.current = i
			}
		default:
			if open < 0 {
				open = i
			}
		}
	}
	if p.current < 0 {
		p.current = open
	}
	return p
}

// allDone: there is a list and every entry is ticked.
func (p taskProgress) allDone() bool { return p.total > 0 && p.done == p.total }

// step is the current entry's place in the list, counted from 1; 0 when no
// entry is open.
func (p taskProgress) step() int { return p.current + 1 }

// tasksHead is what line 1 of the pane adds: " · tasks 6/10", or
// " · tasks 10/10 done" once the agent ticked everything. Empty without a
// plan.
func tasksHead(plan []store.PlanEntry) string {
	p := planProgress(plan)
	switch {
	case p.total == 0:
		return ""
	case p.allDone():
		return fmt.Sprintf(" · tasks %d/%d done", p.done, p.total)
	}
	return fmt.Sprintf(" · tasks %d/%d", p.done, p.total)
}

// tasksStep is "step 7 of 10" for the entry the agent is on; empty when the
// list is empty or nothing is open.
func tasksStep(plan []store.PlanEntry) string {
	p := planProgress(plan)
	if p.total == 0 || p.current < 0 {
		return ""
	}
	return fmt.Sprintf("step %d of %d", p.step(), p.total)
}

// tasksPick is the open list (viewTasks).
type tasksPick struct {
	ref       string
	sessionID string
	// top is the first line shown; -1 opens with the current entry in view.
	// The view clamps it, as the outline does.
	top int
}

func (m *Model) openTasks(it item) tea.Cmd {
	s := it.session
	if s == nil || len(s.Plan) == 0 {
		return flash("no tasks from the agent", true)
	}
	m.tasks = &tasksPick{ref: it.ref, sessionID: s.ID, top: -1}
	m.overlayFrom, m.view = m.view, viewTasks
	return nil
}

// plan is the agent's list as the board has it now; empty when the run
// changed or is gone.
func (t *tasksPick) plan(m *Model) []store.PlanEntry {
	if cur, ok := m.itemByRef(t.ref); ok && cur.session != nil && cur.session.ID == t.sessionID {
		return cur.session.Plan
	}
	return nil
}

func (m *Model) tasksKey(key string) (tea.Model, tea.Cmd) {
	t := m.tasks
	if t == nil {
		m.view = m.overlayFrom
		return m, m.afterSelection()
	}
	switch key {
	case "esc", "L", "q":
		m.view, m.tasks = m.overlayFrom, nil
		return m, m.afterSelection()
	case "j", "down":
		t.top = max(t.top, 0) + 1
	case "k", "up":
		t.top = max(t.top-1, 0)
	}
	return m, nil
}

// taskLines lays the entries out: a mark, then the text wrapped under
// itself. The marks carry the state where colour is off; cur is the line
// the current entry starts on (-1: none).
func taskLines(plan []store.PlanEntry, w int) (lines []string, cur int) {
	p := planProgress(plan)
	cur = -1
	for i, e := range plan {
		mark, style := sDim.Render("○"), lipgloss.NewStyle()
		switch {
		case i == p.current:
			mark, cur = sAccent.Render("●"), len(lines)
		case e.Status == taskDone:
			mark, style = sOK.Render("✓"), sDim
		}
		for j, l := range strings.Split(wrap(strings.TrimSpace(e.Content), max(1, w-2)), "\n") {
			l = strings.TrimRight(l, " ")
			if j == 0 {
				lines = append(lines, mark+" "+style.Render(l))
			} else {
				lines = append(lines, "  "+style.Render(l))
			}
		}
	}
	return lines, cur
}

func (m *Model) tasksView(w, h int) string {
	t := m.tasks
	if t == nil {
		return ""
	}
	plan := t.plan(m)
	p := planProgress(plan)
	head := sAccent.Render("tasks") + sDim.Render(fmt.Sprintf(" · %d of %d", p.done, p.total))
	if p.allDone() {
		head += sDim.Render(" · all done")
	}
	out := []string{truncate(head, w)}
	if len(plan) == 0 {
		out = append(out, "", sDim.Render(wrap("no tasks from the agent – it lists them as it plans its work", w)))
		return fit(strings.Join(out, "\n"), w, h)
	}
	lines, cur := taskLines(plan, w)
	room := max(1, h-len(out))
	if len(lines) <= room {
		t.top = 0
		return fit(strings.Join(append(out, lines...), "\n"), w, h)
	}
	room = max(1, room-1) // the last line says where the window stands
	if t.top < 0 {
		t.top = max(0, cur-1) // the current entry, one line below the edge
	}
	t.top = clamp(t.top, 0, len(lines)-room)
	out = append(out, lines[t.top:t.top+room]...)
	out = append(out, sDim.Render(truncate(fmt.Sprintf("lines %d–%d of %d · ↑/↓ scroll", t.top+1, t.top+room, len(lines)), w)))
	return fit(strings.Join(out, "\n"), w, h)
}
