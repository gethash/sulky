package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/api"
)

// pruneModel is the staged daemon with the archives, its clock on the day
// the staged archives are 30 days old or more.
func pruneModel(t *testing.T, w, h int) (*Model, *recConn) {
	t.Helper()
	m, r := archiveModel(t, nil, w, h)
	m.now = func() time.Time { return galleryNow.AddDate(0, 0, 7) }
	return m, r
}

// reports are the calls of the screen's reports: the Git view asks
// workspace.prune too, without an age.
func reports(r *recConn, method string) []string {
	var out []string
	for _, p := range r.find(method) {
		if strings.Contains(p, "older_than") || strings.Contains(p, "archived_before") {
			out = append(out, p)
		}
	}
	return out
}

func cutoff(m *Model, days int) string {
	return fmt.Sprintf(`"archived_before":%d`, m.now().Add(-time.Duration(days)*24*time.Hour).UnixMilli())
}

// W opens the screen in the Inbox and in the Git view, a report for every
// project; narrowed in Git it asks for that project only.
func TestPruneOpens(t *testing.T) {
	m, r := pruneModel(t, 100, 30)
	key(t, m, "W")
	if m.view != viewPrune || m.prune == nil || m.prune.report == nil {
		t.Fatalf("view %v, state %+v", m.view, m.prune)
	}
	if p := reports(r, api.MWorkspacePrune); len(p) != 1 || p[0] != `{"older_than":"14d","stop":true}` {
		t.Fatalf("prune report %v", p)
	}
	if p := reports(r, api.MWorkspacePurge); len(p) != 1 || !strings.Contains(p[0], cutoff(m, 30)) || strings.Contains(p[0], "confirm\":true") {
		t.Fatalf("purge listing %v", p)
	}
	v := plain(m)
	for _, want := range []string{"Prune  older than ‹ 14d ›", "WORKSPACE", "shop/coupon-api", "pull request merged · agent waits, stops", "agent working", "orphaned folders",
		"[ ] also purge histories archived more than ‹ 30d › ago", "u turns it on · 3 archives that old", "enter prune 4", "esc close"} {
		if !strings.Contains(v, want) {
			t.Errorf("screen misses %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "b age") {
		t.Errorf("b is offered with the purge section off:\n%s", v)
	}
	key(t, m, "esc")
	if m.view != viewOverview || m.prune != nil {
		t.Fatalf("esc left view %v", m.view)
	}

	// Board and Activity do not have W.
	key(t, m, "2", "W")
	if m.view != viewBoard {
		t.Fatalf("W in the Board went to view %v", m.view)
	}

	key(t, m, "1", "3")
	drive(t, m, m.setScope("shop"), 0)
	key(t, m, "W")
	if m.view != viewPrune || m.prune.project != "shop" {
		t.Fatalf("narrowed: view %v, project %q", m.view, m.prune.project)
	}
	p := reports(r, api.MWorkspacePrune)
	if last := p[len(p)-1]; last != `{"older_than":"14d","project":"shop","stop":true}` {
		t.Fatalf("narrowed prune report %v", last)
	}
	if last := reports(r, api.MWorkspacePurge); !strings.Contains(last[len(last)-1], `"project":"shop"`) {
		t.Fatalf("narrowed purge listing %v", last)
	}
	if v := plain(m); strings.Contains(v, "blog/old-banner") || !strings.Contains(v, "shop/coupon-api") {
		t.Fatalf("narrowed report:\n%s", v)
	}
	key(t, m, "esc")
	if m.view != viewGit {
		t.Fatalf("esc went back to view %v, not Git", m.view)
	}
}

// a cycles the age, s the stop, b the purge age (only with the section
// on); each asks for a new report, u only shows or hides the section.
func TestPruneKeysAskForReports(t *testing.T) {
	// 14d → 30d → 90d → 1d → 7d → 14d
	m, r := pruneModel(t, 100, 30)
	key(t, m, "W")
	for _, want := range []string{"30d", "90d", "1d", "7d", "14d"} {
		key(t, m, "a")
		p := reports(r, api.MWorkspacePrune)
		if last := p[len(p)-1]; !strings.Contains(last, `"older_than":"`+want+`"`) {
			t.Fatalf("after a: %s, want %s", last, want)
		}
	}
	n := len(reports(r, api.MWorkspacePrune))
	key(t, m, "s")
	p := reports(r, api.MWorkspacePrune)
	if len(p) != n+1 || strings.Contains(p[n], "stop") || !strings.Contains(plain(m), "stop agents that wait for you: off") {
		t.Fatalf("after s: %v\n%s", p, plain(m))
	}
	if !strings.Contains(plain(m), "agent running") { // the agent that waits stays without stop
		t.Fatalf("stop off keeps the agent:\n%s", plain(m))
	}
	key(t, m, "s")
	if q := reports(r, api.MWorkspacePrune); !strings.Contains(q[len(q)-1], `"stop":true`) {
		t.Fatalf("s again: %v", q[len(q)-1])
	}

	// b does nothing while the section is off.
	n = len(reports(r, api.MWorkspacePurge))
	key(t, m, "b")
	if len(reports(r, api.MWorkspacePurge)) != n || m.prune.purgeAge != purgeAgeDefault {
		t.Fatal("b changed the purge age with the section off")
	}
	key(t, m, "u")
	if len(reports(r, api.MWorkspacePurge)) != n || !strings.Contains(plain(m), "[x] also purge histories archived more than ‹ 30d › ago: 3 archives") {
		t.Fatalf("u:\n%s", plain(m))
	}
	for _, want := range []int{90, 1, 7, 14, 30} {
		key(t, m, "b")
		q := reports(r, api.MWorkspacePurge)
		if last := q[len(q)-1]; !strings.Contains(last, cutoff(m, want)) {
			t.Fatalf("after b: %s, want %dd", last, want)
		}
	}
	key(t, m, "u")
	if strings.Contains(plain(m), "Checkout page v1") {
		t.Fatalf("u off still lists the archives:\n%s", plain(m))
	}
}

// With the purge section on, enter lists each step and one question; only
// y confirms. y prunes, then purges exactly the listed archives, one call
// each; the archive that fails is named, and the others go.
func TestPrunePurgeConfirm(t *testing.T) {
	m, r := pruneModel(t, 100, 30)
	key(t, m, "W", "u")
	v := plain(m)
	for _, want := range []string{"Checkout page v1", "archived Nov 14 · 2 runs · sulky/checkout-v1 deleted", "1 run ", "sulky/cart-icons unknown", "removes their sessions, turn history and snapshots; branches and their commits stay", "enter prune 4 · purge 3", "b age"} {
		if !strings.Contains(v, want) {
			t.Errorf("section misses %q:\n%s", want, v)
		}
	}
	key(t, m, "enter")
	foot := ansi.Strip(m.footer())
	for _, want := range []string{"archive 4 workspaces? landed branches are deleted; restore brings a workspace back",
		"purge history for 3 archives? their sessions, turn history and snapshots go for good", "branches and their commits stay",
		"prune 4 and purge 3?  [y/N]", "y prune and purge   esc cancel · enter does not confirm a purge"} {
		if !strings.Contains(foot, want) {
			t.Errorf("confirm misses %q:\n%s", want, foot)
		}
	}
	// enter is not a yes: nothing was applied, the screen stays.
	key(t, m, "enter")
	if m.mode != inputNone || m.view != viewPrune || len(r.find(api.MWorkspaceArchive)) != 0 || strings.Contains(strings.Join(r.find(api.MWorkspacePurge), " "), `"confirm":true`) {
		t.Fatalf("enter confirmed: mode %v view %v", m.mode, m.view)
	}
	for _, p := range r.find(api.MWorkspacePrune) {
		if strings.Contains(p, `"apply":true`) {
			t.Fatalf("enter pruned: %s", p)
		}
	}
	if !strings.Contains(m.flash, "cancelled") {
		t.Fatalf("flash %q", m.flash)
	}

	r.failWith(func(method, params string) error {
		if method == api.MWorkspacePurge && strings.Contains(params, "shop-arch-price-fix") {
			return fmt.Errorf("snapshots are busy")
		}
		return nil
	})
	key(t, m, "enter", "y")
	var apply []string
	for _, p := range r.find(api.MWorkspacePrune) {
		if strings.Contains(p, `"apply":true`) {
			apply = append(apply, p)
		}
	}
	if len(apply) != 1 || apply[0] != `{"older_than":"14d","apply":true,"stop":true,"only":["shop/coupon-api","blog/old-banner","shop/spike-x","shop/search-ui"]}` {
		t.Fatalf("prune apply calls %v", apply)
	}
	var purged []string
	for _, p := range r.find(api.MWorkspacePurge) {
		if strings.Contains(p, `"confirm":true`) {
			purged = append(purged, p)
		}
	}
	if len(purged) != 3 || !strings.Contains(purged[0], "shop-arch-checkout-v1") || !strings.Contains(purged[1], "shop-arch-price-fix") || !strings.Contains(purged[2], "shop-arch-cart-icons") {
		t.Fatalf("purge calls %v", purged)
	}
	if !m.flashErr || m.flash != "pruned: 4 archived · purged 2 histories · not purged: Fix rounded prices: snapshots are busy" {
		t.Fatalf("flash %q (err %v)", m.flash, m.flashErr)
	}
	if m.view != viewOverview || m.prune != nil {
		t.Fatalf("the screen stays up after the answer: view %v", m.view)
	}
}

// All went: the status line counts both steps, in green.
func TestPruneDone(t *testing.T) {
	m, _ := pruneModel(t, 100, 30)
	key(t, m, "W", "u", "enter", "y")
	if m.flashErr || m.flash != "pruned: 4 archived · purged history for 3 archives" {
		t.Fatalf("flash %q (err %v)", m.flash, m.flashErr)
	}
}

// With the section off, y or enter prunes and nothing is purged; one line
// in the foot.
func TestPruneOnly(t *testing.T) {
	m, r := pruneModel(t, 100, 30)
	key(t, m, "W", "enter")
	foot := ansi.Strip(m.footer())
	if !strings.Contains(foot, "archive 4 workspaces?") || strings.Contains(foot, "purge") || !strings.Contains(foot, "prune 4?  [y/N]") || !strings.Contains(foot, "y prune   esc cancel") {
		t.Fatalf("confirm:\n%s", foot)
	}
	key(t, m, "enter")
	if m.flash != "pruned: 4 archived" || m.flashErr {
		t.Fatalf("flash %q (err %v)", m.flash, m.flashErr)
	}
	for _, p := range r.find(api.MWorkspacePurge) {
		if strings.Contains(p, `"confirm":true`) {
			t.Fatalf("purged with the section off: %s", p)
		}
	}
}

// The apply is bound to the rows the question counted: with stop off the
// workspace whose agent waits is shown as kept, so its ref is not sent and
// the daemon leaves it alone even if it could go by now; nor are the rows
// kept for other reasons.
func TestPruneApplySendsShownRefs(t *testing.T) {
	m, r := pruneModel(t, 100, 30)
	key(t, m, "W", "s")
	if n := m.prune.prunable(); n != 3 {
		t.Fatalf("prunable with stop off: %d", n)
	}
	key(t, m, "enter", "y")
	var apply []string
	for _, p := range r.find(api.MWorkspacePrune) {
		if strings.Contains(p, `"apply":true`) {
			apply = append(apply, p)
		}
	}
	if len(apply) != 1 || apply[0] != `{"older_than":"14d","apply":true,"only":["shop/coupon-api","blog/old-banner","shop/spike-x"]}` {
		t.Fatalf("prune apply calls %v", apply)
	}
	if m.flash != "pruned: 3 archived" || m.flashErr {
		t.Fatalf("flash %q (err %v)", m.flash, m.flashErr)
	}
}

// On with no archive that old: the section says so and enter only prunes,
// with y or enter. With nothing to prune either, enter asks nothing.
func TestPruneNoArchiveThatOld(t *testing.T) {
	m, _ := pruneModel(t, 100, 30)
	key(t, m, "W", "u", "b") // 90d
	v := plain(m)
	if !strings.Contains(v, "no archive that old") || !strings.Contains(v, "enter prune 4") || strings.Contains(v, "purge 0") {
		t.Fatalf("screen:\n%s", v)
	}
	key(t, m, "enter")
	foot := ansi.Strip(m.footer())
	if strings.Contains(foot, "purge") || !strings.Contains(foot, "prune 4?") {
		t.Fatalf("confirm:\n%s", foot)
	}
	if m.confirmYesOnly {
		t.Fatal("with nothing to purge, enter confirms")
	}
	key(t, m, "esc") // cancel; esc is not a yes
	if m.mode != inputNone || m.view != viewPrune {
		t.Fatalf("mode %v view %v", m.mode, m.view)
	}

	// Nothing to prune and nothing to purge: enter asks nothing.
	m, _ = pruneModel(t, 100, 30)
	key(t, m, "W")
	m.prune.report.Items = nil
	key(t, m, "enter")
	if m.mode != inputNone || !strings.Contains(plain(m), "Nothing to prune") {
		t.Fatalf("mode %v:\n%s", m.mode, plain(m))
	}
}

// What a failed archive and a failed prune say.
func TestPruneFailures(t *testing.T) {
	m, r := pruneModel(t, 100, 30)
	r.failWith(func(method, params string) error {
		if method == api.MWorkspacePrune && strings.Contains(params, `"apply":true`) {
			return fmt.Errorf("daemon busy")
		}
		return nil
	})
	key(t, m, "W", "u", "enter", "y")
	if !m.flashErr || m.flash != "prune failed: daemon busy" {
		t.Fatalf("flash %q (err %v)", m.flash, m.flashErr)
	}
	for _, p := range r.find(api.MWorkspacePurge) { // a prune that fails as a whole purges nothing
		if strings.Contains(p, `"confirm":true`) {
			t.Fatalf("purged after a failed prune: %s", p)
		}
	}
}

// Every line fits the window, in a small one too; past what fits the
// rows and the archives are counted, the foot's counts stay whole.
func TestPruneFits(t *testing.T) {
	for _, size := range [][2]int{{100, 20}, {60, 12}, {40, 10}} {
		m, _ := pruneModel(t, size[0], size[1])
		key(t, m, "W", "u")
		for _, l := range strings.Split(m.render(), "\n") {
			if w := lipgloss.Width(l); w > size[0] {
				t.Errorf("%v: a line of %d cells: %q", size, w, ansi.Strip(l))
			}
		}
		if n := len(strings.Split(m.render(), "\n")); n != size[1] {
			t.Errorf("%v: %d lines", size, n)
		}
		if !strings.Contains(ansi.Strip(m.footer()), "enter prune 4 · purge 3") {
			t.Errorf("%v: foot %q", size, ansi.Strip(m.footer()))
		}
	}
	m, _ := pruneModel(t, 100, 14)
	key(t, m, "W", "u")
	if v := plain(m); !strings.Contains(v, "… and ") {
		t.Fatalf("nothing counted past what fits:\n%s", v)
	}
}

// An answer to a report overtaken by a newer one changes nothing.
func TestPruneStaleReport(t *testing.T) {
	m, _ := pruneModel(t, 100, 30)
	key(t, m, "W")
	old := m.prune.gen
	key(t, m, "a")
	m.Update(pruneReportMsg{gen: old, report: &api.WorkspacePruneResult{}})
	if m.prune.report == nil || len(m.prune.report.Items) == 0 {
		t.Fatal("a stale report replaced the current one")
	}
}
