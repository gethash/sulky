package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/api"
)

// Y on a proposal: one question lists the planner's open proposals, y
// sends one workspace.accept_proposals with their ids, oldest first, and
// one status line says what came of it.
func TestStartAll(t *testing.T) {
	m, r := conceptModel(t, startAllDay())
	startAllOpen(t, m)
	foot := ansi.Strip(m.footer())
	for _, want := range []string{
		"start 3 proposed workspaces?  Plan the cart rework proposed them, nothing has started yet:",
		"Coupon tests       OpenCode · Sonnet 5.5 · Plan · API key $   ✓",
		"Fix cart rounding  Codex · GPT-5.5 Codex · Edits",
		"Facet docs         Claude Code · Haiku 4.5",
		"start all 3?",
		"y/enter start 3   esc cancel",
	} {
		if !strings.Contains(foot, want) {
			t.Errorf("missing %q:\n%s", want, foot)
		}
	}
	key(t, m, "y")
	var q api.WorkspaceAcceptProposalsParams
	if !lastRec(r, api.MWorkspaceAcceptProposals, &q) || !slices.Equal(q.Proposals, []string{"p7", "p9", "p10"}) || q.From != "" {
		t.Fatalf("one call with the open proposals, oldest first: %+v", q)
	}
	if m.flash != "started 3 workspaces" || m.flashErr {
		t.Errorf("flash %q (err %v)", m.flash, m.flashErr)
	}
}

// A proposal that cannot start is said so in its row and stays out; the
// question counts what starts. A project that asks first refuses Edits
// and Auto the same way.
func TestStartAllSkipsWhatCannotStart(t *testing.T) {
	m, r := conceptModel(t, startAllDay())
	pickEntry(m, "wsproposal:p7")
	notInstalled(m, "codex")
	projectConfig(t, m, func(c *api.ProjectConfig) { c.Approvals = "" })
	key(t, m, "Y")
	foot := ansi.Strip(m.footer())
	if !strings.Contains(foot, "✕ Codex is not installed") || !strings.Contains(foot, "start 2, skip 1?") || !strings.Contains(foot, "y/enter start 2   esc cancel") {
		t.Fatalf("footer:\n%s", foot)
	}
	key(t, m, "y")
	var q api.WorkspaceAcceptProposalsParams
	lastRec(r, api.MWorkspaceAcceptProposals, &q)
	if !slices.Equal(q.Proposals, []string{"p7", "p10"}) {
		t.Errorf("what cannot start is not sent: %+v", q)
	}

	m, _ = conceptModel(t, startAllDay()) // shop asks first: Edits waits
	pickEntry(m, "wsproposal:p7")
	drive(t, m, m.afterSelection(), 0)
	key(t, m, "Y")
	if foot := ansi.Strip(m.footer()); !strings.Contains(foot, "✕ shop asks before edits and commands") || !strings.Contains(foot, "start 2, skip 1?") {
		t.Errorf("footer:\n%s", foot)
	}
}

// When nothing can start the block says so and any key closes it; esc
// or n cancels the question, and Y on the planner's row works too.
func TestStartAllRefusalsAndCancel(t *testing.T) {
	m, r := conceptModel(t, startAllDay())
	pick(m, "board", "shop/cart-rework")
	notInstalled(m, "opencode")
	notInstalled(m, "codex")
	notInstalled(m, "claude")
	key(t, m, "Y")
	if foot := ansi.Strip(m.footer()); !strings.Contains(foot, "✕ Codex is not installed") || !strings.Contains(foot, "any key closes") || strings.Contains(foot, "[y/N]") {
		t.Fatalf("footer:\n%s", foot)
	}
	key(t, m, "x")
	if m.mode != inputNone || len(r.find(api.MWorkspaceAcceptProposals)) != 0 {
		t.Errorf("a refusal closes and sends nothing: mode %v", m.mode)
	}

	m, r = conceptModel(t, startAllDay())
	projectConfig(t, m, func(c *api.ProjectConfig) { c.Approvals = "" })
	pick(m, "board", "shop/cart-rework")
	drive(t, m, m.afterSelection(), 0)
	key(t, m, "Y", "n")
	if m.flash != "cancelled" || len(r.find(api.MWorkspaceAcceptProposals)) != 0 {
		t.Errorf("n cancels: %q", m.flash)
	}

	m, _ = conceptModel(t, planDay()) // one open: y is the key
	pickEntry(m, "wsproposal:p7")
	key(t, m, "Y")
	if !m.flashErr || !strings.Contains(m.flash, "only one proposal is open") {
		t.Errorf("flash %q", m.flash)
	}
	if foot := ansi.Strip(m.footer()); strings.Contains(foot, "Y all") {
		t.Errorf("the footer offers Y with one open:\n%s", foot)
	}
}

// The daemon judges each proposal again: a failed one is named with its
// reason after those that started, and stays in Needs you.
func TestStartAllPartly(t *testing.T) {
	m, _ := conceptModel(t, startAllDay())
	pickEntry(m, "wsproposal:p7")
	drive(t, m, m.afterSelection(), 0)
	delete(m.projectCfgs, "shop") // the TUI does not know that shop asks first
	key(t, m, "Y")
	if foot := ansi.Strip(m.footer()); !strings.Contains(foot, "start all 3?") {
		t.Fatalf("footer:\n%s", foot)
	}
	key(t, m, "y")
	if want := "started 2, ! 1 failed: Fix cart rounding – shop asks before edits and commands"; m.flash != want {
		t.Errorf("flash %q, want %q", m.flash, want)
	}
}

// M marks a project line; N opens the form on the marked projects, esc
// clears the marks, w says what it would do instead.
func TestMarkProjects(t *testing.T) {
	m, r := conceptModel(t, manyDay())
	markProjects(t, m, "blog", "website")
	if got := m.markedProjects(); !slices.Equal(got, []string{"blog", "website"}) {
		t.Fatalf("marked %v", got)
	}
	v := plain(m)
	if !strings.Contains(v, "* ") || !strings.Contains(ansi.Strip(m.footer()), "2 marked · N new workspace in them") || !strings.Contains(ansi.Strip(m.footer()), "M mark · esc clear marks") {
		t.Errorf("view:\n%s\nfooter %q", v, m.footer())
	}
	key(t, m, "w")
	if !m.flashErr || !strings.Contains(m.flash, "only projects are marked") {
		t.Errorf("w: %q", m.flash)
	}
	key(t, m, "N")
	f := m.form
	if f == nil || !slices.Equal(f.many, []string{"blog", "website"}) || f.targetField() != "blog, website" {
		t.Fatalf("form on the marks: %+v", f)
	}
	typeText(m, "Round shipping per order too, the same way as tax.")
	formSettle(t, m)
	var q api.WorkspaceCreateManyParams
	if !lastRec(r, api.MWorkspaceCreateMany, &q) || !q.DryRun || !slices.Equal(q.Projects, []string{"blog", "website"}) || q.Group != "" {
		t.Errorf("the preview is a dry run of the marked projects: %+v", q)
	}
	key(t, m, "esc") // closes the form; the marks stay
	if len(m.markedProjects()) != 2 {
		t.Errorf("marks after the form: %v", m.markedProjects())
	}
	key(t, m, "esc")
	if len(m.marks) != 0 {
		t.Errorf("esc clears the marks: %v", m.marks)
	}
	pickHeader(m, "blog")
	key(t, m, "M", "M")
	if len(m.marks) != 0 {
		t.Errorf("M again unmarks: %v", m.marks)
	}
}

// The project field walks the projects, then the groups; the place is
// fixed, one row per project says what would start, enter starts only the
// ready ones and says what it skipped.
func TestNewWorkspaceInAGroup(t *testing.T) {
	m, r := conceptModel(t, manyTaken())
	staged(t, m).noCommits["docs"] = true
	manyForm(t, m, "group sites (3)")
	typeText(m, "Round shipping per order too, the same way as tax.")
	formSettle(t, m)
	v := plain(m)
	for _, want := range []string{
		"project  ‹ group sites (3) ›   blog, website, docs · ← → projects, then groups",
		"place    new branch from each default branch   fixed with several projects",
		"branch sulky/round-shipping · from the prompt · the same name in each · ctrl+r name",
		"! blog     Codex · GPT-5.5 Codex",
		"name taken · skipped",
		"taken by an active workspace – next free name here: round-shipping-2",
		"✓ website  OpenCode · Sonnet 5.5 · Plan · API key $   ready · from main",
		"✕ docs     Claude Code · Opus 5.5",
		"no commits yet · skipped",
		"has no commits yet – make a first commit, or start a direct workspace",
		"new workspace in 3 projects",
		"enter start in 1 · alt+enter new line · ctrl+r name · esc cancel",
	} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %q:\n%s", want, v)
		}
	}
	var q api.WorkspaceCreateManyParams
	if !lastRec(r, api.MWorkspaceCreateMany, &q) || !q.DryRun || q.Group != "sites" || len(q.Projects) != 0 {
		t.Errorf("the preview names the group: %+v", q)
	}
	key(t, m, "tab")
	if !strings.Contains(m.flash, "the place is fixed with several projects") || m.form.place != api.PlaceNew {
		t.Errorf("tab: %q", m.flash)
	}

	key(t, m, "enter")
	if m.form != nil {
		t.Fatal("enter closes the form")
	}
	q = api.WorkspaceCreateManyParams{}
	lastRec(r, api.MWorkspaceCreateMany, &q)
	if q.DryRun || !slices.Equal(q.Projects, []string{"website"}) || q.Group != "" || q.Prompt != "Round shipping per order too, the same way as tax." {
		t.Errorf("enter starts the ready one: %+v", q)
	}
	want := []string{
		"✓ started “round-shipping” in website – OpenCode · Sonnet 5.5 · Plan",
		"! blog: name taken – next free: round-shipping-2 – not started",
		"! docs: no commits yet – not started",
	}
	if m.flash != strings.Join(want, "\n") || !m.flashErr {
		t.Errorf("flash %q", m.flash)
	}
	if foot := ansi.Strip(m.footer()); strings.Count(foot, "\n") != 2 || !strings.Contains(foot, want[1]) {
		t.Errorf("one footer line per project:\n%s", foot)
	}
}

// All ready: one line; with no project ready enter waits; a single
// project's form stays as it was.
func TestNewWorkspaceInAGroupReady(t *testing.T) {
	m, r := conceptModel(t, manyDay())
	manyForm(t, m, "group sites (3)")
	typeText(m, "Round shipping per order too, the same way as tax.")
	formSettle(t, m)
	if v := plain(m); !strings.Contains(v, "enter start in 3") || !strings.Contains(v, "✓ docs     Claude Code · Opus 5.5                     ready · from develop") {
		t.Errorf("view:\n%s", v)
	}
	key(t, m, "enter")
	if want := "started “round-shipping” in blog, website, docs"; m.flash != want || m.flashErr {
		t.Errorf("flash %q (err %v)", m.flash, m.flashErr)
	}
	var q api.WorkspaceCreateManyParams
	lastRec(r, api.MWorkspaceCreateMany, &q)
	if !slices.Equal(q.Projects, []string{"blog", "website", "docs"}) {
		t.Errorf("projects %+v", q)
	}

	// Nothing ready: enter waits.
	m, r = conceptModel(t, manyTaken())
	for _, id := range []string{"website", "docs"} {
		staged(t, m).noCommits[id] = true
	}
	manyForm(t, m, "group sites (3)")
	typeText(m, "Round shipping per order too, the same way as tax.")
	formSettle(t, m)
	creates := len(r.find(api.MWorkspaceCreateMany))
	key(t, m, "enter")
	if m.form == nil || len(r.find(api.MWorkspaceCreateMany)) != creates || !strings.Contains(m.flash, "no project is ready") {
		t.Errorf("enter with none ready: form %v, flash %q", m.form != nil, m.flash)
	}
	if v := plain(m); !strings.Contains(v, "enter waits – none ready") {
		t.Errorf("view:\n%s", v)
	}

	// One project: the form is the old one.
	m, _ = conceptModel(t, manyDay())
	pickHeader(m, "docs")
	key(t, m, "N")
	if m.form.many != nil || strings.Contains(plain(m), "each default branch") {
		t.Errorf("a single project's form changed:\n%s", plain(m))
	}
	if v := plain(m); !strings.Contains(v, "← → projects, then groups: sites (3) · Work (2)") {
		t.Errorf("the field names the groups:\n%s", v)
	}
}
