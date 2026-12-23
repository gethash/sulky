package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/attention"
)

// inboxRefs are the workspaces of Needs you's rows in the order they stand;
// a group's line is "▸<planner>".
func inboxRefs(m *Model) []string {
	var out []string
	for _, it := range m.items {
		switch {
		case it.section != "inbox":
		case it.plannerHead:
			out = append(out, "▸"+it.planner)
		default:
			out = append(out, it.ref)
		}
	}
	return out
}

func selectedRef(m *Model) string {
	it, ok := m.selectedAny()
	if !ok {
		return ""
	}
	if it.plannerHead {
		return "▸" + it.planner
	}
	return it.ref
}

// Two or more entries that wait on workspaces one planner started stand
// in one line, folded; the header counts still every entry.
func TestPlannerGroupFolded(t *testing.T) {
	m, _ := conceptModel(t, planGrouped())
	v := plain(m)
	for _, want := range []string{
		"Needs you (8)",
		"► Plan the cart rework  ● 1 approval · 2 waiting",
		"► Redo the blog theme  ● 1 setup failed · 1 rate limit",
	} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %q:\n%s", want, v)
		}
	}
	for _, hidden := range []string{"Coupon tests", "Fix cart rounding", "Search facets"} {
		if strings.Contains(strings.SplitN(v, "Projects", 2)[0], hidden) {
			t.Errorf("%q stands in Needs you under a folded group:\n%s", hidden, v)
		}
	}
	if !strings.Contains(plainHeader(m), "needs you 8") {
		t.Errorf("the header does not count every entry: %q", plainHeader(m))
	}
}

func plainHeader(m *Model) string {
	return strings.SplitN(plain(m), "\n", 2)[0]
}

// A single entry of a planner stays a row, and finished work never joins.
func TestPlannerGroupNeedsTwoNeedsYou(t *testing.T) {
	ps := planGrouped()
	for i, w := range ps[0].ws {
		if w.name == "search-facets" { // running again: only two of three wait
			ps[0].ws[i].sess = named(sess("c3", "claude", "subscription", attention.Running, time.Second, ""), "Sonnet 5.5", time.Minute)
		}
		if w.name == "cart-rounding" {
			ps[0].ws[i].sess = named(sess("c2", "codex", "subscription", attention.Running, time.Second, ""), "GPT-5.5 Codex", time.Minute)
			ps[0].ws[i].approvals = nil
		}
	}
	m, _ := conceptModel(t, ps)
	for _, r := range inboxRefs(m) {
		if strings.HasPrefix(r, "▸shop/") {
			t.Errorf("one waiting entry made a group: %v", inboxRefs(m))
		}
	}
	if v := plain(m); !strings.Contains(v, "Coupon tests") {
		t.Errorf("the single entry is not a row:\n%s", v)
	}
}

// The group sits where its most urgent entry would; right opens it, the
// entries follow two cells in, the counts stay on the line.
func TestPlannerGroupOpen(t *testing.T) {
	m, _ := conceptModel(t, planGrouped())
	pickPlanner(m, "shop/cart-rework")
	key(t, m, "right")
	refs := inboxRefs(m)
	i := indexOf(refs, "▸shop/cart-rework")
	if i < 0 || len(refs) < i+4 {
		t.Fatalf("rows %v", refs)
	}
	if got := refs[i+1 : i+4]; len(got) != 3 {
		t.Fatalf("entries %v", got)
	}
	v := plain(m)
	if !strings.Contains(v, "▼ Plan the cart rework  ● 1 approval · 2 waiting") {
		t.Errorf("the counts left the open line:\n%s", v)
	}
	indent := func(sub string) int {
		for _, l := range strings.Split(v, "\n") {
			if strings.Contains(l, sub) {
				return len(l) - len(strings.TrimLeft(l, " >"))
			}
		}
		return -1
	}
	if h, c := indent("▼ Plan the cart rework"), indent("Fix cart rounding · shop"); c != h+2 {
		t.Errorf("entries stand at %d, the line at %d, want two cells in:\n%s", c, h, v)
	}
	if got := selectedRef(m); got != "▸shop/cart-rework" {
		t.Errorf("the line lost the selection: %s", got)
	}
}

// j and k skip the entries of a folded group; open, they walk them.
func TestPlannerGroupSkipsFolded(t *testing.T) {
	m, _ := conceptModel(t, planGrouped())
	pickPlanner(m, "shop/cart-rework")
	key(t, m, "j")
	if got := selectedRef(m); strings.HasPrefix(got, "shop/coupon") || strings.HasPrefix(got, "shop/cart-r") || strings.HasPrefix(got, "shop/search") {
		t.Errorf("j went into the folded group: %s", got)
	}
	m, _ = conceptModel(t, planGrouped())
	pickPlanner(m, "shop/cart-rework")
	key(t, m, "enter")
	key(t, m, "j")
	if got := selectedRef(m); !strings.HasPrefix(got, "shop/") || strings.HasPrefix(got, "▸") {
		t.Errorf("j on an open group's line: %s", got)
	}
}

// ← on an entry folds its group and selects the line; space and enter
// toggle; the fold is remembered while the TUI runs.
func TestPlannerGroupFold(t *testing.T) {
	m, _ := conceptModel(t, planGrouped())
	pickPlanner(m, "shop/cart-rework")
	key(t, m, "enter", "j")
	if it, _ := m.selectedAny(); it.planner != "shop/cart-rework" || it.plannerHead {
		t.Fatalf("not on an entry of the group: %+v", it.ref)
	}
	key(t, m, "left")
	if got := selectedRef(m); got != "▸shop/cart-rework" {
		t.Errorf("← on an entry selected %s", got)
	}
	if m.plannerOpen["shop/cart-rework"] {
		t.Error("← left the group open")
	}
	key(t, m, "space")
	if !m.plannerOpen["shop/cart-rework"] {
		t.Error("space did not open it")
	}
	key(t, m, "h") // an open group's line: ← folds
	if m.plannerOpen["shop/cart-rework"] {
		t.Error("h on the open line did not fold it")
	}
	// The fold survives snapshots.
	key(t, m, "enter")
	drive(t, m, m.fetchSnapshot(), 0)
	if !m.plannerOpen["shop/cart-rework"] {
		t.Error("a snapshot folded the open group")
	}
}

// Actions act on an entry only; on the line they do nothing.
func TestPlannerGroupLineTakesNoActions(t *testing.T) {
	m, r := conceptModel(t, planGrouped())
	pickPlanner(m, "shop/cart-rework")
	for _, k := range []string{"a", "A", "z", "e", "p", "m", "x", "d"} {
		key(t, m, k)
	}
	if got := selectedRef(m); got != "▸shop/cart-rework" {
		t.Errorf("a key moved the selection to %s", got)
	}
	if m.mode != inputNone {
		t.Errorf("a key opened an input: %v", m.mode)
	}
	if n := len(r.find("approval.decide")) + len(r.find("inbox.snooze")) + len(r.find("inbox.acknowledge")); n != 0 {
		t.Errorf("%d calls went out from the line", n)
	}
}

// n reaches every entry: it opens the group and selects the entry.
func TestPlannerGroupNextWaitingUnfolds(t *testing.T) {
	m, _ := conceptModel(t, planGrouped())
	pickPlanner(m, "shop/cart-rework")
	seen := map[string]bool{}
	for i := 0; i < 6; i++ {
		key(t, m, "n")
		it, ok := m.selected()
		if !ok {
			t.Fatalf("n selected the line %s", selectedRef(m))
		}
		seen[it.ref] = true
	}
	for _, ref := range []string{"shop/coupon-tests", "shop/cart-rounding", "shop/search-facets", "blog/redesign", "blog/rss-dates"} {
		if !seen[ref] {
			t.Errorf("n never reached %s (%v)", ref, seen)
		}
	}
	if !m.plannerOpen["shop/cart-rework"] || !m.plannerOpen["blog/theme"] {
		t.Errorf("n did not open the groups: %v", m.plannerOpen)
	}
}

// The right pane keeps what it showed while a group's line is selected.
func TestPlannerGroupPaneKeepsWhatItShowed(t *testing.T) {
	m, _ := conceptModel(t, planGrouped())
	pick(m, "inbox", "shop/facet-panel")
	drive(t, m, m.afterSelection(), 0)
	before := plain(m)
	if !strings.Contains(before, "New facet panel") {
		t.Fatalf("setup:\n%s", before)
	}
	pickPlanner(m, "blog/theme")
	drive(t, m, m.afterSelection(), 0)
	right := func(s string) string {
		var out []string
		for _, l := range strings.Split(s, "\n") {
			if i := strings.Index(l, "│"); i >= 0 {
				out = append(out, l[i:])
			}
		}
		return strings.Join(out, "\n")
	}
	if !strings.Contains(right(plain(m)), "New facet panel") {
		t.Errorf("the pane changed on the group line:\n%s", plain(m))
	}
}

// With nothing shown before (the line is the first row at start), the pane
// says how to open the group instead of staying blank.
func TestPlannerGroupPaneHintAtStart(t *testing.T) {
	m, _ := conceptModel(t, planGrouped())
	m.kept = ""
	pickPlanner(m, "blog/theme")
	if !strings.Contains(plain(m), "opens the planner's started workspaces") {
		t.Errorf("no hint on a group line with nothing kept:\n%s", plain(m))
	}
}

func indexOf(s []string, v string) int {
	for i, x := range s {
		if x == v {
			return i
		}
	}
	return -1
}

// An archived planner's entries still group, under its name when its
// title is not at hand.
func TestPlannerGroupArchivedPlanner(t *testing.T) {
	ps := planGrouped()
	for i, w := range ps[0].ws {
		if w.name == "cart-rework" {
			ps[0].ws = append(ps[0].ws[:i:i], ps[0].ws[i+1:]...)
			break
		}
	}
	m, _ := conceptModel(t, ps)
	if v := plain(m); !strings.Contains(v, "► cart-rework  ● 1 approval · 2 waiting") {
		t.Errorf("no group for the archived planner:\n%s", v)
	}
}
