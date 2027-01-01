package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/store"
)

const (
	archSpikeID  = "shop-arch-spike-x"
	archLimitsID = "shop-arch-coupon-limits"
)

// markArch selects an archived row of the unfolded list and marks it; its
// pane loads as it would for a person moving there.
func markArch(t *testing.T, m *Model, id string) {
	t.Helper()
	i, ok := m.archivedItem(id)
	if !ok {
		t.Fatalf("archived row %s is not shown", id)
	}
	m.sel = i
	drive(t, m, m.afterSelection(), 0)
	key(t, m, "M")
}

// M marks archived rows too, keyed so that no workspace ref can meet them;
// the footer counts them and D names what it purges.
func TestMarkArchivedRows(t *testing.T) {
	m, _ := archiveModel(t, nil, 100, 30)
	openArchivedRow(t, m, "shop", archTaxID)
	markArch(t, m, archTaxID)
	markArch(t, m, archSpikeID)
	if !m.marks[archMarkPrefix+archTaxID] || !m.marks[archMarkPrefix+archSpikeID] || m.marks[archTaxID] || len(m.marks) != 2 {
		t.Fatalf("marks %v", m.marks)
	}
	v := plain(m)
	if !strings.Contains(v, "* Export tax per order") || !strings.Contains(v, "* Try a faster cart") || strings.Contains(v, "* Limit coupons") {
		t.Fatalf("marked rows:\n%s", v)
	}
	if foot := ansi.Strip(m.footer()); !strings.Contains(foot, "2 archives marked · D purge them") || strings.Contains(foot, "w archive") {
		t.Fatalf("footer %q", foot)
	}

	markArch(t, m, archSpikeID) // again unmarks
	if foot := ansi.Strip(m.footer()); len(m.marks) != 1 || !strings.Contains(foot, "1 archive marked · D purge them") {
		t.Fatalf("marks %v, footer %q", m.marks, foot)
	}
	key(t, m, "esc")
	if len(m.marks) != 0 || len(m.archMarked) != 0 {
		t.Fatalf("esc left marks %v %v", m.marks, m.archMarked)
	}
}

// D with marked archives asks once: a line per archive with the day, the
// runs the client has and the branch, every line within the window.
func TestPurgeMarkedConfirm(t *testing.T) {
	m, r := archiveModel(t, nil, 100, 30)
	openArchivedRow(t, m, "shop", archTaxID)
	for _, id := range []string{archTaxID, archSpikeID, archLimitsID} {
		markArch(t, m, id)
	}
	pick(m, "board", "shop/round-tax") // D acts on the marks wherever the selection is
	key(t, m, "D")
	foot := ansi.Strip(m.footer())
	for _, want := range []string{
		"purge history for 3 marked archives?",
		"Export tax per order", "archived Dec 3", "2 runs · sulky/tax-export kept",
		"Try a faster cart", "1 run  · sulky/spike-x deleted",
		"Limit coupons per order", "3 runs · sulky/coupon-limits kept",
		"removes their conversations, turn history and snapshots; branches and their commits stay",
		"y purge   esc cancel · enter does not confirm",
	} {
		if !strings.Contains(foot, want) {
			t.Fatalf("confirm misses %q:\n%s", want, foot)
		}
	}
	for _, l := range strings.Split(foot, "\n") {
		if w := len([]rune(l)); w > 100 {
			t.Fatalf("line wider than the window (%d): %q", w, l)
		}
	}
	key(t, m, "enter") // enter does not purge
	if len(r.find(api.MWorkspacePurge)) != 0 || len(m.marks) != 3 {
		t.Fatalf("enter purged or cleared: %v", m.marks)
	}

	// Many marks: the list is capped and counts the rest.
	small, _ := archiveModel(t, nil, 60, 20)
	openArchivedRow(t, small, "shop", archTaxID)
	for _, id := range []string{archTaxID, archSpikeID, archLimitsID, "shop-arch-search-v1", "shop-arch-checkout-v1", "shop-arch-price-fix", "shop-arch-cart-icons"} {
		markArch(t, small, id)
	}
	key(t, small, "D")
	foot = ansi.Strip(small.footer())
	if !strings.Contains(foot, "purge history for 7 marked archives?") || !strings.Contains(foot, "… and 4 more") || !strings.Contains(foot, "purge 7?") {
		t.Fatalf("capped list:\n%s", foot)
	}
	for _, l := range strings.Split(foot, "\n") {
		if w := len([]rune(l)); w > 60 {
			t.Fatalf("line wider than the window (%d): %q", w, l)
		}
	}
	if n := len(strings.Split(foot, "\n")); n > 9 {
		t.Fatalf("the block takes %d lines at 20 rows:\n%s", n, foot)
	}
}

// y purges the marked archives one after the other; one that fails is
// named, stays marked and in the list, the others lose their mark.
func TestPurgeMarkedOneFails(t *testing.T) {
	m, r := archiveModel(t, nil, 100, 30)
	openArchivedRow(t, m, "shop", archTaxID)
	for _, id := range []string{archTaxID, archSpikeID, archLimitsID} {
		markArch(t, m, id)
	}
	r.failWith(func(method, params string) error {
		if method == api.MWorkspacePurge && strings.Contains(params, archSpikeID) {
			return fmt.Errorf("snapshots are busy")
		}
		return nil
	})
	key(t, m, "D", "y")
	calls := r.find(api.MWorkspacePurge)
	if len(calls) != 3 || !strings.Contains(calls[0], archTaxID) || !strings.Contains(calls[1], archSpikeID) || !strings.Contains(calls[2], archLimitsID) ||
		!strings.Contains(strings.Join(calls, " "), `"confirm":true`) {
		t.Fatalf("purge calls %v", calls)
	}
	if !m.flashErr || !strings.Contains(m.flash, "purged history for 2 archives") || !strings.Contains(m.flash, "not purged: Try a faster cart: snapshots are busy") {
		t.Fatalf("flash %q (err %v)", m.flash, m.flashErr)
	}
	if len(m.marks) != 1 || !m.marks[archMarkPrefix+archSpikeID] {
		t.Fatalf("marks %v", m.marks)
	}
	for _, gone := range []string{archTaxID, archLimitsID} {
		if _, ok := m.archivedItem(gone); ok {
			t.Fatalf("%s is still listed", gone)
		}
	}
	if _, ok := m.archivedItem(archSpikeID); !ok {
		t.Fatal("the archive that failed left the list")
	}

	// Everything goes: the flash counts them, no mark is left.
	r.failWith(nil)
	key(t, m, "D", "y")
	if len(m.marks) != 0 || m.flashErr || m.flash != "purged history for 1 archive" {
		t.Fatalf("marks %v, flash %q", m.marks, m.flash)
	}
}

// With live and archived marks the footer counts both; w archives only
// the live ones and D purges only the archives, each leaving the other's
// marks alone.
func TestMarksLiveAndArchived(t *testing.T) {
	m, r := archiveModel(t, nil, 120, 40)
	pick(m, "board", "shop/facet-panel")
	key(t, m, "M")
	pick(m, "board", "shop/coupon-api")
	key(t, m, "M")
	openArchivedRow(t, m, "shop", archTaxID)
	markArch(t, m, archTaxID)
	if foot := ansi.Strip(m.footer()); !strings.Contains(foot, "2 marked · 1 archive marked · w archive 2 · D purge 1") || !strings.Contains(foot, "esc clear marks") {
		t.Fatalf("footer %q", foot)
	}

	key(t, m, "w") // the selection is an archived row: w still takes the live marks
	checks := r.find(api.MWorkspaceArchiveCheck)
	if len(checks) != 2 || strings.Contains(strings.Join(checks, " "), archTaxID) {
		t.Fatalf("dry runs %v", checks)
	}
	key(t, m, "y")
	if p := r.find(api.MWorkspaceArchive); len(p) != 2 || strings.Contains(strings.Join(p, " "), archTaxID) {
		t.Fatalf("archived %v", p)
	}
	if !m.marks[archMarkPrefix+archTaxID] || len(m.marks) != 1 {
		t.Fatalf("w touched the archive's mark: %v", m.marks)
	}

	// Archives marked alone: w says so and archives nothing.
	before := len(r.find(api.MWorkspaceArchiveCheck))
	key(t, m, "w")
	if !m.flashErr || len(r.find(api.MWorkspaceArchiveCheck)) != before {
		t.Fatalf("w with only archives marked: %q", m.flash)
	}

	// D with live and archived marks purges the archives only.
	m, r = archiveModel(t, nil, 120, 40)
	pick(m, "board", "shop/facet-panel")
	key(t, m, "M")
	openArchivedRow(t, m, "shop", archTaxID)
	markArch(t, m, archTaxID)
	key(t, m, "D", "y")
	if p := r.find(api.MWorkspacePurge); len(p) != 1 || !strings.Contains(p[0], archTaxID) {
		t.Fatalf("purge %v", p)
	}
	if len(m.marks) != 1 || !m.marks["shop/facet-panel"] {
		t.Fatalf("D touched the live mark: %v", m.marks)
	}
}

// Marks hold across reloads of the lists: an archive the daemon no longer
// lists falls away, one on a page not reloaded stays, and a live ref is
// never taken for an archive.
func TestArchivedMarksAcrossReloads(t *testing.T) {
	m, r := archiveModel(t, nil, 100, 30)
	openArchivedRow(t, m, "shop", archTaxID)
	markArch(t, m, archTaxID)
	markArch(t, m, archSpikeID)

	// A reload that still lists both keeps both, with the fresh title.
	g := r.galleryConn
	g.archived["shop"][1].Title = "Try a much faster cart"
	drive(t, m, m.loadArchived("shop", 0, "again"), 0)
	if len(m.marks) != 2 || m.archMarked[archSpikeID].Title != "Try a much faster cart" {
		t.Fatalf("marks %v, cached %+v", m.marks, m.archMarked[archSpikeID])
	}

	// The daemon no longer lists one (purged elsewhere): its mark falls away.
	g.archived["shop"] = slices.DeleteFunc(g.archived["shop"], func(w store.Workspace) bool { return w.ID == archSpikeID })
	drive(t, m, m.loadArchived("shop", 0, "again 2"), 0)
	if len(m.marks) != 1 || !m.marks[archMarkPrefix+archTaxID] {
		t.Fatalf("marks %v", m.marks)
	}

	// A full first page says nothing about older rows: their marks stay;
	// a marked row newer than the page's last that it does not list is gone.
	old := store.Workspace{ID: "shop-arch-old", ProjectID: "shop", Name: "old", State: "archived", ArchivedAt: 1000}
	m.archMarked[old.ID] = old
	m.marks[archMarkPrefix+old.ID] = true
	var page []store.Workspace
	for i := range archivedPage {
		page = append(page, store.Workspace{ID: fmt.Sprintf("shop-arch-p%d", i), ProjectID: "shop", Name: "p", State: "archived", ArchivedAt: int64(1_000_000 - i)})
	}
	m.archMarked[archTaxID] = store.Workspace{ID: archTaxID, ProjectID: "shop", ArchivedAt: 2_000_000}
	m.applyArchList(archListMsg{project: "shop", wss: page})
	if !m.marks[archMarkPrefix+old.ID] || m.marks[archMarkPrefix+archTaxID] {
		t.Fatalf("marks %v", m.marks)
	}

	// Archived marks are not pruned as workspace refs are.
	m.pruneMarks()
	if !m.marks[archMarkPrefix+old.ID] {
		t.Fatalf("pruneMarks dropped an archive's mark: %v", m.marks)
	}
}
