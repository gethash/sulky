package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// N: the project's place, the dry run in words, the prompt instead of a
// name; tab cycles the place.
func TestNewWorkspaceForm(t *testing.T) {
	m, r := conceptModel(t, nil)
	pick(m, "board", "shop/cart-tax")
	key(t, m, "N")
	if m.form == nil || m.form.project() != "shop" || m.form.place != api.PlaceNew || m.form.base != "main" {
		t.Fatalf("form: %+v", m.form)
	}
	typeText(m, "Show the tax per item")
	drive(t, m, m.formPreview(), 0)
	if v := plain(m); !strings.Contains(v, "branch sulky/show-the-tax-per-item · setup runs · ports 10100–10109") {
		t.Fatalf("preview:\n%s", v)
	}
	if p := r.find(api.MWorkspaceCreate); len(p) == 0 || !strings.Contains(p[len(p)-1], `"dry_run":true`) {
		t.Fatalf("the preview is a dry run: %v", p)
	}
	key(t, m, "tab", "tab") // existing branch, direct
	if m.form.place != api.PlaceDirect {
		t.Fatalf("place %q", m.form.place)
	}
	key(t, m, "enter")
	got := r.find(api.MWorkspaceCreate)
	last := got[len(got)-1]
	if strings.Contains(last, "dry_run") || !strings.Contains(last, `"place":"direct"`) || !strings.Contains(last, `"prompt":"Show the tax per item"`) || strings.Contains(last, `"name"`) {
		t.Fatalf("create: %s", last)
	}
	if m.form != nil || m.mode != inputNone {
		t.Fatal("enter closes the form")
	}
}

// An existing branch: the folder's own one makes the place direct; one open
// in a workspace goes there and sends the prompt to it.
func TestNewWorkspaceOnABranch(t *testing.T) {
	m, r := conceptModel(t, nil)
	pick(m, "board", "shop/cart-tax")
	key(t, m, "N", "tab")
	if !m.form.picking || len(m.form.visibleBranches()) != 4 {
		t.Fatalf("branches: %+v", m.form.visibleBranches())
	}
	typeText(m, "mai")
	key(t, m, "enter")
	if m.form.place != api.PlaceDirect || m.form.picking {
		t.Fatalf("main is the folder's branch: place %q", m.form.place)
	}
	key(t, m, "tab", "tab") // new branch, existing branch
	key(t, m, "enter")      // sulky/checkout-v2, open in Round tax per order
	if h := m.form.goesTo(); h == nil || h.Workspace != "shop/round-tax" {
		t.Fatalf("goes to %+v", h)
	}
	if v := plain(m); !strings.Contains(v, "go to Round tax per order") {
		t.Fatalf("label:\n%s", v)
	}
	typeText(m, "look again")
	creates := len(r.find(api.MWorkspaceCreate))
	key(t, m, "enter")
	if it, _ := m.selected(); it.ref != "shop/round-tax" {
		t.Fatalf("selection %q", it.ref)
	}
	if p := r.find(api.MSessionPrompt); len(p) != 1 || !strings.Contains(p[0], `"text":"look again"`) || !strings.Contains(p[0], `"session":"r1"`) {
		t.Fatalf("prompt: %v", p)
	}
	for _, c := range r.find(api.MWorkspaceCreate)[creates:] {
		if !strings.Contains(c, "dry_run") {
			t.Fatalf("no second workspace on the branch: %s", c)
		}
	}
}

func TestNewWorkspaceWithoutGit(t *testing.T) {
	mm, r := conceptModel(t, nil)
	r.configs["shop"] = api.ProjectConfig{ID: "shop", NoGit: true}
	pick(mm, "board", "shop/cart-tax")
	key(t, mm, "N")
	if mm.form.place != api.PlaceDirect || !strings.Contains(plain(mm), "no git repo: always direct") {
		t.Fatalf("without git: place %q", mm.form.place)
	}
	key(t, mm, "tab")
	if mm.form.place != api.PlaceDirect || !strings.Contains(mm.flash, "has no git repo") {
		t.Fatalf("tab without git: %q %q", mm.form.place, mm.flash)
	}
	if v := plain(mm); strings.Contains(v, "✓") || mm.flashErr {
		t.Fatalf("a key that does nothing is no success, no error:\n%s", v)
	}
}

// A repo without a commit takes only a direct workspace: the form says
// so, and tab keeps direct with a dim line, no green mark.
func TestNewWorkspaceNoCommits(t *testing.T) {
	mm, r := conceptModel(t, nil)
	r.noCommits["shop"] = true
	pick(mm, "board", "shop/cart-tax")
	key(t, mm, "N")
	if mm.form.place != api.PlaceDirect || !mm.form.noCommits {
		t.Fatalf("without commits: place %q", mm.form.place)
	}
	if v := plain(mm); !strings.Contains(v, "no commits yet: direct until the first commit") || strings.Contains(v, "tab: new branch") {
		t.Fatalf("place hint:\n%s", v)
	}
	key(t, mm, "tab")
	if mm.form.place != api.PlaceDirect || !strings.Contains(mm.flash, "has no commits yet") || mm.flashErr {
		t.Fatalf("tab without commits: %q %q", mm.form.place, mm.flash)
	}
	v := plain(mm)
	if !strings.Contains(v, "project shop has no commits yet: direct until its first commit") || strings.Contains(v, "✓") {
		t.Fatalf("tab line:\n%s", v)
	}
	// With a commit it is board 907 again.
	r.noCommits["shop"] = false
	key(t, mm, "esc", "N")
	if mm.form.noCommits || mm.form.place != api.PlaceNew {
		t.Fatalf("with commits: place %q", mm.form.place)
	}
}

// N on a short terminal: the screen keeps its height, the composer's text
// stays in view.
func TestShortTerminalWithForm(t *testing.T) {
	m, _ := conceptModel(t, nil)
	pick(m, "board", "shop/cart-tax")
	key(t, m, "N")
	typeText(m, "first line")
	altEnter(t, m)
	typeText(m, "second line")
	for _, h := range []int{10, 5, 2, 1} {
		m.Update(tea.WindowSizeMsg{Width: 80, Height: h})
		v := plain(m)
		if n := len(strings.Split(v, "\n")); n != h {
			t.Fatalf("%d rows: %d lines\n%s", h, n, v)
		}
		if h >= 2 && !strings.Contains(v, "second line") {
			t.Fatalf("%d rows: the text is out of view\n%s", h, v)
		}
	}
}

// A create that fails keeps the form with its prompt.
func TestNewWorkspaceFailureKeepsForm(t *testing.T) {
	m, r := conceptModel(t, nil)
	pick(m, "board", "shop/cart-tax")
	key(t, m, "N")
	typeText(m, "keep this prompt")
	r.failWith(func(method, params string) error {
		if method == api.MWorkspaceCreate && !strings.Contains(params, "dry_run") {
			return fmt.Errorf("no space left on device")
		}
		return nil
	})
	key(t, m, "enter")
	if m.form == nil || m.mode != inputNewForm || m.ta.Value() != "keep this prompt" {
		t.Fatalf("form after a failed create: %+v %v %q", m.form, m.mode, m.ta.Value())
	}
	if v := plain(m); !strings.Contains(v, "no space left on device") {
		t.Fatalf("the error is not shown:\n%s", v)
	}
	r.failWith(nil)
	key(t, m, "enter")
	if m.form != nil {
		t.Fatal("a create that works closes the form")
	}
}

// A preview asked for by an earlier form never lands in a later one.
func TestFormPreviewOfAnEarlierForm(t *testing.T) {
	m, _ := conceptModel(t, nil)
	pick(m, "board", "shop/cart-tax")
	key(t, m, "N")
	typeText(m, "old")
	old := m.formPreview()()
	key(t, m, "esc", "N")
	m.form.preview = nil
	m.Update(old)
	if m.form.preview != nil {
		t.Fatalf("an old preview shows: %q", m.form.preview)
	}
}

// The branches of every repo count, and the dry run's holder too.
func TestFormBranchesOfEveryRepo(t *testing.T) {
	got, errs := mergeBranches([]api.RepoBranches{
		{Repo: "shop/site", Branches: []workspace.Branch{{Name: "a", CommittedAt: 1}, {Name: "b", CommittedAt: 5}}},
		{Repo: "shop/api", Branches: []workspace.Branch{{Name: "a", CommittedAt: 9, CheckedOut: &store.BranchHolder{Workspace: "shop/x"}}}},
		{Repo: "shop/docs", Error: "not a git repo"},
	})
	if len(got) != 2 || got[0].Name != "a" || got[0].CheckedOut == nil || errs != "shop/docs: not a git repo" {
		t.Fatalf("merged %+v, %q", got, errs)
	}

	m, r := conceptModel(t, nil)
	r.holders = map[string]*store.BranchHolder{"feature/coupons": {Workspace: "shop/cart-tax", Path: "~/.sulky/ws/shop/cart-tax/api"}}
	pick(m, "board", "shop/round-tax")
	key(t, m, "N", "tab", "down", "enter") // feature/coupons: free in site, open in api
	drive(t, m, m.formPreview(), 0)
	if h := m.form.goesTo(); h == nil || h.Workspace != "shop/cart-tax" {
		t.Fatalf("goes to %+v", h)
	}
	if v := plain(m); !strings.Contains(v, "go to Tax on discounted items") {
		t.Fatalf("form:\n%s", v)
	}
}

func TestFormBranchErrors(t *testing.T) {
	m, r := conceptModel(t, nil)
	r.failWith(func(method, _ string) error {
		if method == api.MProjectBranches {
			return fmt.Errorf("git timed out")
		}
		return nil
	})
	pick(m, "board", "shop/cart-tax")
	key(t, m, "N", "tab")
	if v := plain(m); !strings.Contains(v, "could not list the branches: git timed out") || strings.Contains(v, "loading branches") {
		t.Fatalf("branch error:\n%s", v)
	}
	m2, r2 := conceptModel(t, nil)
	r2.branches["shop"] = nil
	pick(m2, "board", "shop/cart-tax")
	key(t, m2, "N", "tab")
	if v := plain(m2); !strings.Contains(v, "no branches") {
		t.Fatalf("no branches:\n%s", v)
	}
}
