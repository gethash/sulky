package tui

import (
	"testing"

	"github.com/gethash/sulky/internal/store"
)

// The agent's tasks (L, board 936): “Tax on discounted items” works through
// a checklist of eight, the fourth entry in progress.

// stagedTasks is the checklist the screens show: three done, one in
// progress, four open. One entry is long enough to wrap.
func stagedTasks() []store.PlanEntry {
	return []store.PlanEntry{
		{Content: "Read the cart module", Priority: "high", Status: taskDone},
		{Content: "Find where discounts are applied before the tax", Priority: "high", Status: taskDone},
		{Content: "Write a failing test for a discounted item", Priority: "medium", Status: taskDone},
		{Content: "Move rounding into orderTotal() and apply the discount before the tax, so an order of three items matches its invoice", Priority: "high", Status: taskCurrent},
		{Content: "Update the callers of lineTax()", Priority: "medium", Status: "pending"},
		{Content: "Run the cart tests", Priority: "medium", Status: "pending"},
		{Content: "Update the invoice export snapshot", Priority: "low", Status: "pending"},
		{Content: "Summarize the change", Priority: "low", Status: "pending"},
	}
}

// tasksDay is conceptDay with the checklist on the running workspace.
func tasksDay() []projSpec { return tasksDayWith(stagedTasks()) }

func tasksDayWith(plan []store.PlanEntry) []projSpec {
	ps := conceptDay()
	for i := range ps[0].ws {
		if w := &ps[0].ws[i]; w.name == "cart-tax" {
			s := *w.sess
			s.Plan = plan
			w.sess = &s
		}
	}
	return ps
}

func init() {
	open := func(keys ...string) func(t *testing.T, m *Model) {
		return func(t *testing.T, m *Model) { pick(m, "board", "shop/cart-tax"); key(t, m, keys...) }
	}
	scenes = append(scenes,
		scene{id: "936-tasks", group: "Tasks", title: "The pane's head counts the agent's tasks (“tasks 3/8”) and a running turn says which step it is on (board 936)", cols: 120, rows: 26,
			data: tasksDay, concept: true, setup: open()},
		scene{id: "936-tasks-overlay", group: "Tasks", title: "L: the agent's own checklist: ✓ done, ● the one it works on, ○ still open", cols: 120, rows: 26,
			data: tasksDay, concept: true, setup: open("L")},
		scene{id: "936-tasks-nocolor", group: "Tasks", title: "With colours off the marks still say it, and a long entry wraps under its mark", cols: 60, rows: 22, noColor: true,
			data: tasksDay, concept: true, setup: open("L")},
		scene{id: "936-tasks-scrolled", group: "Tasks", title: "A list taller than the pane scrolls; the last line says where it stands", cols: 120, rows: 10,
			data: tasksDay, concept: true, setup: open("L", "j", "j")},
	)
}
