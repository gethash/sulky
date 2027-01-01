package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/api"
)

// w stops the agent itself: one that waits for you says so,
// one mid-turn says so with a warning and the question "stop and archive?",
// an open approval and a handoff refuse with their own words. Every dry
// run and archive asks with stop.
func TestArchiveStopsTheAgent(t *testing.T) {
	m, r := archiveModel(t, nil, 140, 40)

	pick(m, "board", "shop/cart-tax") // running: mid-turn
	key(t, m, "w")
	foot := ansi.Strip(m.footer())
	if p := r.find(api.MWorkspaceArchiveCheck); len(p) != 1 || !strings.Contains(p[0], `"stop":true`) {
		t.Fatalf("dry run %v", p)
	}
	for _, want := range []string{"! agent working – w stops it mid-turn", "✓ site clean", "stop and archive?", "y/enter stop and archive   esc cancel"} {
		if !strings.Contains(foot, want) {
			t.Fatalf("mid-turn confirm misses %q:\n%s", want, foot)
		}
	}
	key(t, m, "y")
	if p := r.find(api.MWorkspaceArchive); len(p) != 1 || !strings.Contains(p[0], `"stop":true`) {
		t.Fatalf("archive %v", p)
	}

	// A handed-off agent refuses; the approval case is TestLandedCleanUp's.
	m, r = archiveModel(t, handoffDay(), 140, 40)
	pick(m, "board", "shop/facet-panel")
	key(t, m, "w")
	foot = ansi.Strip(m.footer())
	if m.confirmFn != nil || !strings.Contains(foot, "✕ handed off to your terminal – reclaim it first") || !strings.Contains(foot, "any key closes") {
		t.Fatalf("w on a handed-off agent:\n%s", foot)
	}
	key(t, m, "y")
	if len(r.find(api.MWorkspaceArchive)) != 0 {
		t.Fatal("a refusal archived")
	}
}

// main archives like a direct workspace: its folders stay, a fresh main
// takes its place; the person is asked to clear the folder conversation.
func TestArchiveMain(t *testing.T) {
	m, r := archiveModel(t, nil, 140, 40)
	openBoard(m, "shop", "shop/main")
	key(t, m, "w")
	foot := ansi.Strip(m.footer())
	for _, want := range []string{"clear the folder conversation in shop?  nothing in the folder is touched:", "stay as they are", "its runs move to archived; your next prompt starts a fresh conversation", "clear?", "y/enter clear   esc cancel"} {
		if !strings.Contains(foot, want) {
			t.Fatalf("main confirm misses %q:\n%s", want, foot)
		}
	}
	key(t, m, "y")
	if p := r.find(api.MWorkspaceArchive); len(p) != 1 || !strings.Contains(p[0], `"workspace":"shop/main"`) {
		t.Fatalf("archive %v", p)
	}
}

// M marks workspaces in Projects, w archives the marked ones after one dry
// run each and one question; y takes what passes, F all with --force, what
// is refused stays marked.
func TestMarkAndArchiveMany(t *testing.T) {
	m, r := archiveModel(t, archiveDay(), 140, 40)
	r.dirty["shop/cart-tax"] = true
	key(t, m, "M") // an inbox row: nothing to mark
	if len(m.marks) != 0 || !m.flashErr {
		t.Fatalf("M on an inbox row: %v %q", m.marks, m.flash)
	}
	for _, ref := range []string{"shop/facet-panel", "shop/cart-tax", "shop/coupon-api"} {
		pick(m, "board", ref)
		key(t, m, "M")
	}
	v := plain(m)
	if n := strings.Count(v, "* "); n < 3 || !strings.Contains(m.footer(), "3 marked") || !strings.Contains(ansi.Strip(m.footer()), "w archive them") {
		t.Fatalf("marks %d, footer %q:\n%s", n, ansi.Strip(m.footer()), v)
	}
	pick(m, "board", "shop/cart-tax")
	key(t, m, "M") // again unmarks
	key(t, m, "M")
	if len(m.marks) != 3 {
		t.Fatalf("marks %v", m.marks)
	}

	key(t, m, "w")
	if p := r.find(api.MWorkspaceArchiveCheck); len(p) != 3 {
		t.Fatalf("dry runs %v", p)
	}
	foot := ansi.Strip(m.footer())
	for _, want := range []string{"archive 3 marked workspaces?", "New facet panel", "✓ agent waits – w stops it", "Tax on discounted items", "! site: uncommitted changes",
		"Coupon endpoint", "sulky/coupon-api landed, deleted", "archive 2, keep Tax on discounted items?  F all 3 (--force)", "y/enter archive   esc cancel"} {
		if !strings.Contains(foot, want) {
			t.Fatalf("confirm misses %q:\n%s", want, foot)
		}
	}
	key(t, m, "y")
	p := r.find(api.MWorkspaceArchive)
	if len(p) != 2 || strings.Contains(strings.Join(p, " "), "force") || !strings.Contains(p[0], `"workspace":"shop/facet-panel"`) || !strings.Contains(p[1], `"workspace":"shop/coupon-api"`) {
		t.Fatalf("y archived %v", p)
	}
	if len(m.marks) != 1 || !m.marks["shop/cart-tax"] || !strings.Contains(m.flash, "archived 2 workspaces – Tax on discounted items stays marked") {
		t.Fatalf("marks %v, flash %q", m.marks, m.flash)
	}

	// F: all that is not refused, with force where something would be lost.
	m, r = archiveModel(t, archiveDay(), 140, 40)
	r.dirty["shop/cart-tax"] = true
	for _, ref := range []string{"shop/cart-tax", "shop/coupon-api"} {
		pick(m, "board", ref)
		key(t, m, "M")
	}
	key(t, m, "w", "F")
	p = r.find(api.MWorkspaceArchive)
	if len(p) != 2 || !strings.Contains(p[0], `"force":true`) || strings.Contains(p[1], "force") || len(m.marks) != 0 {
		t.Fatalf("F archived %v, marks %v", p, m.marks)
	}

	// esc clears every mark.
	pick(m, "board", "shop/round-tax")
	key(t, m, "M", "esc")
	if len(m.marks) != 0 {
		t.Fatalf("esc left marks %v", m.marks)
	}
}
