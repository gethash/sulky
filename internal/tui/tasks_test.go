package tui

import (
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/store"
)

func plan(statuses ...string) []store.PlanEntry {
	var p []store.PlanEntry
	for i, s := range statuses {
		p = append(p, store.PlanEntry{Content: "step " + string(rune('a'+i)), Status: s})
	}
	return p
}

func TestPlanProgress(t *testing.T) {
	const d, c, o = taskDone, taskCurrent, "pending"
	for _, tc := range []struct {
		name             string
		plan             []store.PlanEntry
		done, total, cur int
		allDone          bool
		head, step       string
	}{
		{"none", nil, 0, 0, -1, false, "", ""},
		{"all open", plan(o, o, o), 0, 3, 0, false, " · tasks 0/3", "step 1 of 3"},
		{"one in progress", plan(d, d, c, o), 2, 4, 2, false, " · tasks 2/4", "step 3 of 4"},
		{"in progress wins over an earlier open one", plan(d, o, c, o), 1, 4, 2, false, " · tasks 1/4", "step 3 of 4"},
		{"no one in progress: the first open", plan(d, d, o, o), 2, 4, 2, false, " · tasks 2/4", "step 3 of 4"},
		{"unknown status is open", plan(d, ""), 1, 2, 1, false, " · tasks 1/2", "step 2 of 2"},
		{"all done", plan(d, d, d), 3, 3, -1, true, " · tasks 3/3 done", ""},
	} {
		p := planProgress(tc.plan)
		if p.done != tc.done || p.total != tc.total || p.current != tc.cur || p.allDone() != tc.allDone {
			t.Errorf("%s: %+v, all done %v", tc.name, p, p.allDone())
		}
		if got := tasksHead(tc.plan); got != tc.head {
			t.Errorf("%s: head %q, want %q", tc.name, got, tc.head)
		}
		if got := tasksStep(tc.plan); got != tc.step {
			t.Errorf("%s: step %q, want %q", tc.name, got, tc.step)
		}
	}
}

func tasksModel(t *testing.T, plan []store.PlanEntry) *Model {
	t.Helper()
	m, _ := conceptModel(t, tasksDayWith(plan))
	m.Update(winSize(120, 26))
	pick(m, "board", "shop/cart-tax")
	drive(t, m, m.afterSelection(), 0)
	return m
}

// Line 1 of the pane counts the tasks after the run's facts; a running turn
// says which step it is on; without a plan neither shows.
func TestTasksInThePane(t *testing.T) {
	m := tasksModel(t, stagedTasks())
	v := plain(m)
	if !strings.Contains(v, "· tasks 3/8") || !strings.Contains(v, "step 4 of 8 · p prompt · c cancel") {
		t.Errorf("the pane misses the count or the step:\n%s", v)
	}
	m = tasksModel(t, nil)
	if v := plain(m); strings.Contains(v, "tasks ") || strings.Contains(v, "step ") || !strings.Contains(v, "p prompt · c cancel") {
		t.Errorf("no plan, but the pane talks about tasks:\n%s", v)
	}
	done := stagedTasks()
	for i := range done {
		done[i].Status = taskDone
	}
	m = tasksModel(t, done)
	if v := plain(m); !strings.Contains(v, "· tasks 8/8 done") || strings.Contains(v, "step ") {
		t.Errorf("all done:\n%s", v)
	}
}

// The step is a running turn's; a waiting agent names no step.
func TestTasksStepOnlyWhileRunning(t *testing.T) {
	m := tasksModel(t, stagedTasks())
	it, _ := m.selectedAny()
	if text, _ := nextStep(it, m.now()); !strings.HasPrefix(text, "step 4 of 8") {
		t.Fatalf("running: %q", text)
	}
	s := *it.session
	s.State = "awaiting_input"
	it.session = &s
	if text, _ := nextStep(it, m.now()); strings.Contains(text, "step") {
		t.Errorf("waiting: %q", text)
	}
}

func TestTasksOverlay(t *testing.T) {
	m := tasksModel(t, stagedTasks())
	key(t, m, "L")
	if m.view != viewTasks || m.tasks == nil {
		t.Fatalf("L: view %v", m.view)
	}
	v := plain(m)
	for _, want := range []string{"tasks · 3 of 8", "✓ Read the cart module", "● Move rounding into orderTotal()", "○ Update the callers of lineTax()", "↑/↓ scroll · esc close"} {
		if !strings.Contains(v, want) {
			t.Errorf("overlay misses %q:\n%s", want, v)
		}
	}
	// The long entry wraps under its own text, not under its mark.
	if !strings.Contains(rightPane(v), "\n  ") {
		t.Errorf("no wrapped line:\n%s", v)
	}
	// It reads the board live: the agent ticks the current entry.
	it, _ := m.itemByRef(m.tasks.ref)
	it.session.Plan[3].Status = taskDone
	it.session.Plan[4].Status = taskCurrent
	if v := plain(m); !strings.Contains(v, "tasks · 4 of 8") || !strings.Contains(v, "✓ Move rounding") || !strings.Contains(v, "● Update the callers") {
		t.Errorf("not live:\n%s", v)
	}
	key(t, m, "esc")
	if m.view == viewTasks || m.tasks != nil {
		t.Errorf("esc: view %v", m.view)
	}
	key(t, m, "L", "L")
	if m.view == viewTasks {
		t.Errorf("L does not close")
	}
}

func TestTasksOverlayScrolls(t *testing.T) {
	m := tasksModel(t, stagedTasks())
	m.Update(winSize(120, 10))
	key(t, m, "L")
	v := plain(m)
	if !strings.Contains(v, "of ") || !strings.Contains(v, "lines ") {
		t.Fatalf("a short pane needs a scroll line:\n%s", v)
	}
	first := m.tasks.top
	key(t, m, "j")
	plain(m)
	if m.tasks.top != first+1 {
		t.Errorf("j: top %d, was %d", m.tasks.top, first)
	}
	for range 40 {
		key(t, m, "down")
		plain(m)
	}
	if v := plain(m); !strings.Contains(v, "Summarize the change") {
		t.Errorf("the end of the list is out of reach:\n%s", v)
	}
	for range 40 {
		key(t, m, "k")
		plain(m)
	}
	if m.tasks.top != 0 || !strings.Contains(plain(m), "Read the cart module") {
		t.Errorf("top: %d", m.tasks.top)
	}
}

// Without tasks L only says so; a plan that goes away under the open list
// leaves a line that says it.
func TestTasksEmpty(t *testing.T) {
	m := tasksModel(t, nil)
	key(t, m, "L")
	if m.view == viewTasks || !strings.Contains(m.flash, "no tasks from the agent") || !m.flashErr {
		t.Errorf("L without a plan: view %v, flash %q", m.view, m.flash)
	}
	m = tasksModel(t, stagedTasks())
	key(t, m, "L")
	it, _ := m.itemByRef(m.tasks.ref)
	it.session.Plan = nil
	if v := plain(m); !strings.Contains(v, "no tasks from the agent") {
		t.Errorf("a plan that is gone:\n%s", v)
	}
}
