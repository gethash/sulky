package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/ids"
	"github.com/gethash/sulky/internal/msg"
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
	if v := plain(m); !strings.Contains(v, "branch sulky/show-the-tax-per-item · from the prompt · setup runs · ports 10100–10109") {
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
	key(t, m, "enter")      // sulky/cart-tax, open in Round tax per order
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

// branchName keeps what ids.ValidSlug takes: lower case, - for space and /,
// nothing else outside [a-z0-9._-], a letter or digit first, 63 at most.
func TestBranchName(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"checkout-v2", "checkout-v2"},
		{"Checkout V2", "checkout-v2"},
		{"feat/login page", "feat-login-page"},
		{"a.b_c-d", "a.b_c-d"},
		{"über cool!", "ber-cool"},
		{"--lead", "lead"},
		{"._x", "x"},
		{"!!!", ""},
		{"", ""},
		{strings.Repeat("a", 70), strings.Repeat("a", 63)},
	} {
		if got := branchName(c.in); got != c.want {
			t.Errorf("branchName(%q) = %q, want %q", c.in, got, c.want)
		}
		if got := branchName(c.in); got != "" && !ids.ValidSlug(got) {
			t.Errorf("branchName(%q) = %q is no valid slug", c.in, got)
		}
	}
}

// ctrl+r turns the branch line into a field; what is typed is cleaned as it
// goes in and is sent as the name, in the dry runs and in the create; the
// prompt no longer changes it; esc gives the name back to the prompt.
func TestNewWorkspaceOwnName(t *testing.T) {
	m, r := conceptModel(t, nil)
	pick(m, "board", "shop/cart-tax")
	key(t, m, "N")
	typeText(m, "Show the tax per item")
	drive(t, m, m.formPreview(), 0)
	if v := plain(m); !strings.Contains(v, "ctrl+r name") {
		t.Fatalf("keys:\n%s", v)
	}
	key(t, m, "ctrl+r")
	if !m.form.naming {
		t.Fatal("ctrl+r opens the field")
	}
	typeText(m, "Tax/Month 2!")
	if m.form.name != "tax-month-2" {
		t.Fatalf("name %q", m.form.name)
	}
	if m.ta.Value() != "Show the tax per item" {
		t.Fatalf("the prompt took keys: %q", m.ta.Value())
	}
	drive(t, m, m.formPreview(), 0)
	v := plain(m)
	for _, want := range []string{"branch   sulky/tax-month-2█", "your name · also the folder · empty follows the prompt", "setup runs · ports 10100–10109", "branch name ─", "enter back to the prompt · esc the prompt’s name again"} {
		if !strings.Contains(v, want) {
			t.Fatalf("missing %q:\n%s", want, v)
		}
	}
	if p := r.find(api.MWorkspaceCreate); !strings.Contains(p[len(p)-1], `"name":"tax-month-2"`) || !strings.Contains(p[len(p)-1], `"dry_run":true`) {
		t.Fatalf("the dry run sends the name: %v", p)
	}
	key(t, m, "backspace")
	if m.form.name != "tax-month-" {
		t.Fatalf("backspace: %q", m.form.name)
	}
	key(t, m, "tab") // nothing is taken: tab does not leave the place
	if m.form.place != api.PlaceNew || !m.form.naming {
		t.Fatalf("tab in the field: %q %v", m.form.place, m.form.naming)
	}
	key(t, m, "enter") // back to the prompt, the name stays
	drive(t, m, m.formPreview(), 0)
	if m.form.naming || m.form.name != "tax-month-" {
		t.Fatalf("enter: %+v", m.form)
	}
	typeText(m, " and more words")
	drive(t, m, m.formPreview(), 0)
	if v := plain(m); !strings.Contains(v, "branch sulky/tax-month- · your name · setup runs") || strings.Contains(v, "from the prompt") {
		t.Fatalf("the prompt must not change a name of the person's:\n%s", v)
	}
	key(t, m, "ctrl+r", "esc") // the prompt names it again
	drive(t, m, m.formPreview(), 0)
	if m.form.naming || m.form.name != "" {
		t.Fatalf("esc: %+v", m.form)
	}
	if v := plain(m); !strings.Contains(v, "from the prompt") || !strings.Contains(v, "new workspace in shop") {
		t.Fatalf("after esc:\n%s", v)
	}
	if m.form == nil {
		t.Fatal("esc in the field keeps the form")
	}

	// A name that is typed and then emptied is the prompt's again.
	key(t, m, "ctrl+r")
	typeText(m, "x")
	key(t, m, "backspace", "enter")
	if m.form.name != "" {
		t.Fatalf("an emptied field: %q", m.form.name)
	}

	key(t, m, "ctrl+r")
	typeText(m, "own-name")
	key(t, m, "enter", "enter")
	got := r.find(api.MWorkspaceCreate)
	if last := got[len(got)-1]; strings.Contains(last, "dry_run") || !strings.Contains(last, `"name":"own-name"`) || !strings.Contains(last, `"place":"new"`) {
		t.Fatalf("create: %s", last)
	}

	// The name is for a new branch only.
	m2, r2 := conceptModel(t, nil)
	pick(m2, "board", "shop/cart-tax")
	key(t, m2, "N", "ctrl+r")
	typeText(m2, "named")
	key(t, m2, "enter", "tab", "tab") // existing branch, direct
	if m2.form.place != api.PlaceDirect {
		t.Fatalf("place %q", m2.form.place)
	}
	key(t, m2, "ctrl+r")
	if m2.form.naming || !strings.Contains(m2.flash, "tab to that place") {
		t.Fatalf("ctrl+r off a new branch: %v %q", m2.form.naming, m2.flash)
	}
	typeText(m2, "a prompt")
	key(t, m2, "enter")
	got = r2.find(api.MWorkspaceCreate)
	if last := got[len(got)-1]; strings.Contains(last, `"name"`) {
		t.Fatalf("a direct workspace takes no name: %s", last)
	}
}

// A name an active workspace holds: the field says so and offers the free
// name, tab takes it, and enter from the prompt creates nothing meanwhile.
func TestNewWorkspaceNameTaken(t *testing.T) {
	m, r := conceptModel(t, nil)
	pick(m, "board", "shop/cart-tax")
	key(t, m, "N")
	typeText(m, "Pay by invoice")
	key(t, m, "ctrl+r")
	typeText(m, "cart-tax")
	drive(t, m, m.formPreview(), 0)
	v := plain(m)
	for _, want := range []string{"branch   sulky/cart-tax█   taken by an active workspace · tab uses cart-tax-2", "enter waits until the name is free", "tab cart-tax-2 · enter back to the prompt · esc the prompt’s name"} {
		if !strings.Contains(v, want) {
			t.Fatalf("missing %q:\n%s", want, v)
		}
	}
	key(t, m, "enter") // back to the prompt: still taken
	drive(t, m, m.formPreview(), 0)
	if v := plain(m); !strings.Contains(v, "sulky/cart-tax · your name · taken by an active workspace") {
		t.Fatalf("the line after enter:\n%s", v)
	}
	creates := len(r.find(api.MWorkspaceCreate))
	key(t, m, "enter")
	if m.form == nil || !strings.Contains(m.flash, "taken by an active workspace") || m.flashErr {
		t.Fatalf("enter on a taken name: form %v, flash %q", m.form != nil, m.flash)
	}
	if n := len(r.find(api.MWorkspaceCreate)); n != creates {
		t.Fatalf("a taken name must not reach the daemon: %d calls more", n-creates)
	}

	key(t, m, "ctrl+r", "tab")
	if m.form.name != "cart-tax-2" || m.form.taken != "" {
		t.Fatalf("tab takes the free name: %q %q", m.form.name, m.form.taken)
	}
	drive(t, m, m.formPreview(), 0)
	if m.form.taken != "" || !strings.Contains(plain(m), "branch   sulky/cart-tax-2█") {
		t.Fatalf("the free name is free:\n%s", plain(m))
	}
	key(t, m, "enter", "enter")
	got := r.find(api.MWorkspaceCreate)
	if last := got[len(got)-1]; strings.Contains(last, "dry_run") || !strings.Contains(last, `"name":"cart-tax-2"`) {
		t.Fatalf("create: %s", last)
	}
}

// A name taken after the dry run: the create says so and the form takes
// the daemon's suggestion into its field.
func TestNewWorkspaceNameTakenByTheCreate(t *testing.T) {
	m, r := conceptModel(t, nil)
	pick(m, "board", "shop/cart-tax")
	key(t, m, "N")
	typeText(m, "Pay by invoice")
	key(t, m, "ctrl+r")
	typeText(m, "late")
	key(t, m, "enter")
	taken := false
	r.failWith(func(method, params string) error {
		if method == api.MWorkspaceCreate && (!strings.Contains(params, "dry_run") || taken) {
			taken = true // from the create on, the dry run says the same
			return &api.Error{Code: acp.CodeInvalidParams, Message: "workspace shop/late exists",
				Msg: msg.New(msg.WorkspaceNameTaken, "name", "late", "suggestion", "late-2")}
		}
		return nil
	})
	key(t, m, "enter")
	if m.form == nil || m.form.taken != "late-2" || !strings.Contains(m.flash, "tab uses late-2") {
		t.Fatalf("after the refused create: %+v %q", m.form, m.flash)
	}
	key(t, m, "ctrl+r", "tab")
	if m.form.name != "late-2" {
		t.Fatalf("name %q", m.form.name)
	}
}

// A name whose sulky/<name> branch is left from an archived workspace is
// allowed; the line says it continues it.
func TestNewWorkspaceNameReusesABranch(t *testing.T) {
	m, r := conceptModel(t, nil)
	r.branches["shop"] = append(r.branches["shop"], workspace.Branch{Name: "sulky/old-work", CommittedAt: 1})
	pick(m, "board", "shop/cart-tax")
	key(t, m, "N")
	typeText(m, "Pay by invoice")
	key(t, m, "ctrl+r")
	typeText(m, "old-work")
	drive(t, m, m.formPreview(), 0)
	if v := plain(m); !strings.Contains(v, "continues sulky/old-work · setup runs") {
		t.Fatalf("reused branch while naming:\n%s", v)
	}
	key(t, m, "enter")
	drive(t, m, m.formPreview(), 0)
	if v := plain(m); !strings.Contains(v, "continues sulky/old-work · your name · setup runs") {
		t.Fatalf("reused branch:\n%s", v)
	}
}

// Nothing typed: the dry run goes without a name or a prompt and reads the
// daemon's word; enter creates at once (no name, no prompt) and selects
// the new workspace; typing a prompt brings the old line and keys back.
func TestNewWorkspaceNothingTyped(t *testing.T) {
	m, r := conceptModel(t, nil)
	pick(m, "board", "shop/cart-tax")
	key(t, m, "N")
	drive(t, m, m.formPreview(), 0)
	v := plain(m)
	for _, want := range []string{
		"branch sulky/linden · renamed from your first prompt · setup runs · ports 10100–10109",
		"say what to do, or enter to start without a prompt",
		"enter start now · alt+enter new line · tab place · esc cancel",
	} {
		if !strings.Contains(v, want) {
			t.Fatalf("missing %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "ctrl+r name") {
		t.Fatalf("ctrl+r is not shown while the prompt is empty:\n%s", v)
	}
	p := r.find(api.MWorkspaceCreate)
	if last := p[len(p)-1]; !strings.Contains(last, `"dry_run":true`) || strings.Contains(last, `"name"`) || strings.Contains(last, `"prompt"`) {
		t.Fatalf("the dry run of an empty form sends no name and no prompt: %s", last)
	}

	// Typed text: the prompt names the branch again.
	typeText(m, "Show the tax per item")
	drive(t, m, m.formPreview(), 0)
	if v := plain(m); !strings.Contains(v, "from the prompt") || strings.Contains(v, "renamed from your first prompt") || !strings.Contains(v, "enter create ·") || !strings.Contains(v, "ctrl+r name") {
		t.Fatalf("with a prompt:\n%s", v)
	}
	m.ta.Reset()

	key(t, m, "enter")
	got := r.find(api.MWorkspaceCreate)
	last := got[len(got)-1]
	if strings.Contains(last, "dry_run") || strings.Contains(last, `"name"`) || strings.Contains(last, `"prompt"`) || strings.Contains(last, "attachments") || !strings.Contains(last, `"place":"new"`) {
		t.Fatalf("create: %s", last)
	}
	if m.form != nil || m.mode != inputNone {
		t.Fatal("the answer closes the form")
	}
	if m.selectRef != "shop/linden" {
		t.Fatalf("the new workspace is selected: %q", m.selectRef)
	}
	if !strings.Contains(m.flash, "created shop/linden") || !strings.Contains(m.flash, "your first message starts the agent") {
		t.Fatalf("flash %q", m.flash)
	}
}
