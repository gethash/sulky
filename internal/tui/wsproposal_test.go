package tui

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/supervisor"
)

// lastRec decodes the newest call of method into v; false without one.
func lastRec(r *recConn, method string, v any) bool {
	cs := r.find(method)
	if len(cs) == 0 {
		return false
	}
	json.Unmarshal([]byte(cs[len(cs)-1]), v)
	return true
}

// y before the repo's first commit: the daemon refuses with its words,
// they show in red and the proposal stays in Needs you.
func TestWorkspaceProposalRefusedWithoutCommits(t *testing.T) {
	m, r := conceptModel(t, planDay())
	r.failWith(func(method, _ string) error {
		if method == api.MWorkspaceAcceptProposal {
			return fmt.Errorf("shop has no commits yet – make a first commit, or start a direct workspace")
		}
		return nil
	})
	pickEntry(m, "wsproposal:p7")
	drive(t, m, m.afterSelection(), 0)
	key(t, m, "y")
	if !m.flashErr || !strings.Contains(m.flash, "has no commits yet") {
		t.Fatalf("flash %q (err %v)", m.flash, m.flashErr)
	}
	if v := plain(m); !strings.Contains(v, "PROPOSED") {
		t.Errorf("the proposal left Needs you:\n%s", v)
	}
}

// A workspace proposal waits in Needs you as PROPOSED with its agent and
// prompt; the planner's pane shows the block with the keys; y starts it
// as proposed and selects the new workspace once it appears.
func TestWorkspaceProposalStart(t *testing.T) {
	m, r := conceptModel(t, planDay())
	pickEntry(m, "wsproposal:p7")
	drive(t, m, m.afterSelection(), 0)
	v := plain(m)
	for _, want := range []string{
		"PROPOSED     Coupon tests · shop · 3m",
		"new workspace on OpenCode · Sonnet 5.5: Write",
		"⇡ the agent proposes a new workspace: Coupon tests",
		"OpenCode · Sonnet 5.5 · API key $ · new branch from sulky/cart-rework",
		"y start it · m change agent, model or mode · x decline",
		"y start · m change · x decline",
		"started 1 workspace",
	} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %q:\n%s", want, v)
		}
	}
	if strings.Contains(strings.ToLower(v), "child") || strings.Contains(strings.ToLower(v), "spawn") {
		t.Errorf("the UI says started by, never child or spawned:\n%s", v)
	}

	key(t, m, "y")
	var q api.WorkspaceAcceptProposalParams
	if !lastRec(r, api.MWorkspaceAcceptProposal, &q) {
		t.Fatal("y sent no workspace.accept_proposal")
	}
	if q != (api.WorkspaceAcceptProposalParams{Proposal: "p7"}) {
		t.Errorf("y starts as proposed, got %+v", q)
	}
	if m.flash != "started “Coupon tests” on OpenCode · Sonnet 5.5 – shop/coupon-tests" {
		t.Errorf("flash %q", m.flash)
	}
	r.load(planStarted())
	drive(t, m, m.fetchSnapshot(), 0)
	if it, ok := m.selected(); !ok || it.ref != "shop/coupon-tests" || it.section != "board" {
		t.Errorf("the new workspace is not selected: %+v", it)
	}
	v = plain(m)
	if got, want := listOrder(v, "Plan the cart rework    running", "↳ Coupon tests", "↳ Fix cart rounding", "↳ Search facets"), 4; got != want {
		t.Errorf("want the three started workspaces nested under their planner, got %d in a row:\n%s", got, v)
	}
	if strings.Contains(v, "    ↳ Plan the cart rework") {
		t.Errorf("a nested workspace needs no ↳ line naming its planner:\n%s", v)
	}
	if !strings.Contains(v, "started by Plan the cart rework") {
		t.Errorf("the started workspace's chips name its planner:\n%s", v)
	}
	pick(m, "board", "shop/cart-rework")
	if v := plain(m); !strings.Contains(v, "started 3 workspaces · 1 waiting for you") {
		t.Errorf("the planner's chips count what it started:\n%s", v)
	}
}

// m opens the start form: another agent lists its models, enter starts
// with what changed; the proposal itself is not changed.
func TestWorkspaceProposalChange(t *testing.T) {
	m, r := conceptModel(t, planDay())
	pickEntry(m, "wsproposal:p7")
	key(t, m, "m")
	if m.view != viewOptions || m.picker == nil || m.picker.start == nil {
		t.Fatalf("m on a proposal opens the start form: view %v", m.view)
	}
	v := plain(m)
	for _, want := range []string{"Start workspace · Coupon tests", "proposed by Plan the cart rework · new branch from sulky/cart-rework", "‹ OpenCode ›", "‹ Sonnet 5.5 ›", "enter start"} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %q:\n%s", want, v)
		}
	}
	key(t, m, "l", "l") // OpenCode → Antigravity CLI → Claude Code
	if v := plain(m); !strings.Contains(v, "‹ Claude Code ›") || !strings.Contains(v, "default · opus · sonnet · haiku") {
		t.Errorf("another agent lists its models:\n%s", v)
	}
	key(t, m, "j", "l", "l", "enter") // model: sonnet
	var q api.WorkspaceAcceptProposalParams
	if !lastRec(r, api.MWorkspaceAcceptProposal, &q) {
		t.Fatal("enter sent no workspace.accept_proposal")
	}
	if q != (api.WorkspaceAcceptProposalParams{Proposal: "p7", Harness: "claude", Model: "sonnet"}) {
		t.Errorf("got %+v", q)
	}
	if m.view != viewOverview || m.flash != "started “Coupon tests” on Claude Code · Sonnet 5.5 – shop/coupon-tests" {
		t.Errorf("view %v, flash %q", m.view, m.flash)
	}

	// esc leaves it as it came, nothing sent.
	n := len(r.find(api.MWorkspaceAcceptProposal))
	pickEntry(m, "wsproposal:p7")
	key(t, m, "m", "l", "esc")
	if m.view != viewOverview || len(r.find(api.MWorkspaceAcceptProposal)) != n {
		t.Errorf("esc must start nothing: view %v", m.view)
	}
}

// x asks for a reason and declines through inbox.acknowledge; an agent
// that is not installed is refused before the daemon is asked; y on
// anything else says so.
func TestWorkspaceProposalDecline(t *testing.T) {
	m, r := conceptModel(t, planDay())
	pickEntry(m, "wsproposal:p7")
	key(t, m, "x")
	if m.mode != inputDecline {
		t.Fatalf("x on a proposal asks for a reason, mode %v", m.mode)
	}
	typeText(m, "put the tests in the checkout package")
	key(t, m, "enter")
	var q api.InboxEntryParams
	if !lastRec(r, api.MInboxAcknowledge, &q) || q.Entry != "wsproposal:p7" || q.Reason != "put the tests in the checkout package" {
		t.Errorf("decline sent %+v", q)
	}
	if m.flash != "declined “Coupon tests” – the agent gets your reason after its turn" {
		t.Errorf("flash %q", m.flash)
	}

	pickEntry(m, "wsproposal:p7")
	notInstalled(m, "opencode")
	key(t, m, "y")
	if !m.flashErr || m.flash != "OpenCode is not installed – m picks another agent" {
		t.Errorf("flash %q", m.flash)
	}
	if len(r.find(api.MWorkspaceAcceptProposal)) != 0 {
		t.Error("an agent that is not installed must not be started")
	}

	pick(m, "inbox", "shop/round-tax")
	key(t, m, "y")
	if !m.flashErr || !strings.Contains(m.flash, "no workspace proposal here") {
		t.Errorf("y elsewhere: flash %q", m.flash)
	}
}

// A prompt the planner sent (Entry.from) leads with a dim “from <its
// title>” and is not drawn in the person's colour; the person's own
// prompt between them stays as it was.
func TestPromptFromPlanner(t *testing.T) {
	v := sceneView(t, "started-from")
	cyan := "38;2;108;212;221" // cCyan in true color, the person's prompts
	var mine, planners int
	for _, l := range strings.Split(v, "\n") {
		plain := ansi.Strip(l)
		switch {
		case strings.Contains(plain, "» Keep roundLine() exported"):
			mine++
			if !strings.Contains(l, cyan) {
				t.Errorf("the person's prompt lost its colour: %q", l)
			}
		case strings.Contains(plain, "» from Plan the cart rework · "):
			planners++
			if strings.Contains(l, cyan) {
				t.Errorf("the planner's prompt is drawn like the person's: %q", l)
			}
		}
	}
	if mine != 1 || planners != 2 {
		t.Errorf("want 1 prompt of the person's and 2 from the planner, got %d and %d:\n%s", mine, planners, ansi.Strip(v))
	}
}

// A live prompt names its sender (session_event from): the planner's gets
// its lead at once, the person's does not, and neither fetches the
// transcript again.
func TestPromptFromPlannerLive(t *testing.T) {
	m, r := conceptModel(t, planStarted())
	calls := func(sid string) int {
		n := 0
		for _, c := range r.find(api.MSessionTranscript) {
			if strings.Contains(c, `"session":"`+sid+`"`) && !strings.Contains(c, `"subagent"`) {
				n++
			}
		}
		return n
	}
	pick(m, "board", "shop/cart-rounding")
	drive(t, m, m.afterSelection(), 0)
	before := calls("c2")
	if before == 0 || m.transcripts["c2"] == nil || !m.transcripts["c2"].loaded {
		t.Fatalf("transcript not loaded (%d calls)", before)
	}
	for _, c := range []struct {
		text string
		from *attention.EntryFrom
	}{{"one more from the plan", fromPlanner}, {"one more of mine", nil}} {
		last := m.transcripts["c2"].lastSeq
		_, cmd := m.Update(eventMsg{api.Event{Type: bus.SessionEvent, SessionID: "c2", Data: supervisor.SessionEventData{Seq: last + 1,
			Kind: attention.KindPrompt, Method: "session/prompt", Summary: c.text, From: c.from}}})
		drive(t, m, cmd, 0)
		es := m.transcripts["c2"].entries
		if got := es[len(es)-1]; got.Text != c.text || (got.From == nil) != (c.from == nil) || (got.From != nil && got.From.Title != c.from.Title) {
			t.Errorf("live prompt %q: entry %+v", c.text, got)
		}
	}
	if got := calls("c2") - before; got != 0 {
		t.Errorf("%d transcript calls after live prompts", got)
	}
	v := plain(m)
	if !strings.Contains(v, "» from Plan the cart rework · ") || !strings.Contains(v, "» one more of mine") {
		t.Errorf("the live prompts are not told apart:\n%s", v)
	}
}

// A proposal whose planner was archived is decline only: dim in Needs
// you with why, y and m say so instead of starting it, and x declines
// it without asking the gone planner's agent anything.
func TestWorkspaceProposalPlannerArchived(t *testing.T) {
	m, r := conceptModel(t, planArchived())
	pickEntry(m, "wsproposal:p7")
	drive(t, m, m.afterSelection(), 0)
	v := plain(m)
	for _, want := range []string{"PROPOSED     Coupon tests · shop · 3m", "decline only: its planner was archived",
		"decline only: shop/cart-rework was archived · x decline"} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "new workspace on OpenCode") {
		t.Errorf("an archived planner's proposal reads like one to start:\n%s", v)
	}
	for _, k := range []string{"y", "m"} {
		key(t, m, k)
		if !m.flashErr || m.flash != "shop/cart-rework was archived – its proposal can only be declined (x)" {
			t.Errorf("%s: flash %q", k, m.flash)
		}
	}
	if len(r.find(api.MWorkspaceAcceptProposal)) != 0 || len(r.find(api.MHarnessList)) > 1 {
		t.Error("an archived planner's proposal was started, or the start form opened")
	}
	key(t, m, "x")
	if m.mode != inputDecline {
		t.Fatalf("x on the proposal: mode %v", m.mode)
	}
	typeText(m, "too late")
	key(t, m, "enter")
	var q api.InboxEntryParams
	if !lastRec(r, api.MInboxAcknowledge, &q) || q.Entry != "wsproposal:p7" || q.Reason != "" {
		t.Errorf("decline sent %+v", q)
	}
	if m.flash != "declined “Coupon tests”" {
		t.Errorf("flash %q", m.flash)
	}
}

// listOrder counts how many of wants stand on consecutive lines of v, in
// order, from the first line that holds wants[0].
func listOrder(v string, wants ...string) int {
	lines := strings.Split(v, "\n")
	for i, l := range lines {
		if !strings.Contains(l, wants[0]) {
			continue
		}
		n := 1
		for n < len(wants) && i+n < len(lines) && strings.Contains(lines[i+n], wants[n]) {
			n++
		}
		return n
	}
	return 0
}

// treeRows nests a started workspace under its planner however the board
// orders them, keeps the siblings' order, nests one level only and leaves
// one whose planner is not listed (or is in another project) in place.
func TestTreeRows(t *testing.T) {
	row := func(project, name, by string) api.BoardRow {
		r := api.BoardRow{}
		r.Project.ID = project
		r.Workspace.ProjectID, r.Workspace.Name, r.Workspace.SpawnedByWorkspace = project, name, by
		return r
	}
	rows := []api.BoardRow{
		row("shop", "coupons", "shop/plan"), // more urgent than its planner
		row("shop", "lone", "shop/gone"),    // its planner is archived
		row("shop", "plan", ""),
		row("shop", "deeper", "shop/coupons"), // one level only
		row("shop", "rounding", "shop/plan"),
		row("shop", "main", ""),
		row("blog", "elsewhere", "shop/plan"), // another project
	}
	out, nested := treeRows(rows)
	var got []string
	for _, r := range out {
		s := r.Workspace.Ref()
		if nested[s] {
			s = "↳" + s
		}
		got = append(got, s)
	}
	want := []string{"shop/lone", "shop/plan", "↳shop/coupons", "↳shop/rounding", "shop/deeper", "shop/main", "blog/elsewhere"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}

// The planner's row in Projects: the footer names its oldest proposal, y
// starts that one and says how many more wait, m opens its start form,
// x declines it; an approval of the planner keeps x.
func TestPlannerRowProposals(t *testing.T) {
	m, r := conceptModel(t, planTwo())
	pick(m, "board", "shop/cart-rework")
	drive(t, m, m.afterSelection(), 0)
	v := plain(m)
	for _, want := range []string{
		"y start “Coupon tests” (the oldest of 2) · Y all 2 · m change · x decline",
		"y start it · m change agent, model or mode · x decline (with a reason for", "the agent) – the oldest first",
	} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %q:\n%s", want, v)
		}
	}

	key(t, m, "m")
	if m.view != viewOptions || m.picker == nil || m.picker.start == nil {
		t.Fatalf("m on the planner's row opens the oldest proposal's start form: view %v", m.view)
	}
	if v := plain(m); !strings.Contains(v, "Start workspace · Coupon tests") || !strings.Contains(v, "the oldest of 2 proposals") {
		t.Errorf("the start form names the oldest:\n%s", v)
	}
	key(t, m, "esc")

	key(t, m, "x")
	if m.mode != inputDecline || m.input.Prompt != "decline “Coupon tests” (the oldest of 2) – reason for the agent (optional): " {
		t.Fatalf("x on the planner's row: mode %v, prompt %q", m.mode, m.input.Prompt)
	}
	key(t, m, "enter")
	var ack api.InboxEntryParams
	if !lastRec(r, api.MInboxAcknowledge, &ack) || ack.Entry != "wsproposal:p7" {
		t.Errorf("x declines the oldest, sent %+v", ack)
	}

	pick(m, "board", "shop/cart-rework")
	key(t, m, "y")
	var q api.WorkspaceAcceptProposalParams
	if !lastRec(r, api.MWorkspaceAcceptProposal, &q) || q != (api.WorkspaceAcceptProposalParams{Proposal: "p7"}) {
		t.Errorf("y starts the oldest as proposed, got %+v", q)
	}
	if m.flash != "started “Coupon tests” on OpenCode · Sonnet 5.5 – shop/coupon-tests · 1 more proposal waits" {
		t.Errorf("flash %q", m.flash)
	}

	// The planner asks for an approval: x answers it, y still starts.
	ps := planTwo()
	ps[0].ws[4].approvals = []store.Approval{{ID: "p1:9", SessionID: "p1", Title: "Run npm test"}}
	m, r = conceptModel(t, ps)
	pick(m, "board", "shop/cart-rework")
	if v := plain(m); !strings.Contains(v, "x declines it once the approval") || !strings.Contains(v, "is answered – the oldest first") {
		t.Errorf("the block says x waits for the approval:\n%s", v)
	}
	key(t, m, "x")
	var d api.ApprovalDecideParams
	if !lastRec(r, api.MApprovalDecide, &d) || d.ID != "p1:9" || d.Decision != "reject_once" {
		t.Errorf("x on a planner with an approval denies it, sent %+v", d)
	}

	// Without proposals the keys keep their meaning.
	m, _ = conceptModel(t, planStarted())
	pick(m, "board", "shop/cart-rework")
	key(t, m, "y")
	if !m.flashErr || !strings.Contains(m.flash, "no workspace proposal here") {
		t.Errorf("y on a planner without proposals: flash %q", m.flash)
	}
	drive(t, m, m.afterSelection(), 0)
	key(t, m, "m")
	if m.view != viewOptions || m.picker == nil || m.picker.start != nil {
		t.Errorf("m on a planner without proposals opens its agent's options: view %v", m.view)
	}
}

// A proposal with a stop names it in the row and the block, never Ask;
// Plan is dim, Edits and Auto in the warning colour.
func TestWorkspaceProposalStopWords(t *testing.T) {
	m, _ := conceptModel(t, planAuto())
	pickEntry(m, "wsproposal:p8")
	drive(t, m, m.afterSelection(), 0)
	v := plain(m)
	for _, want := range []string{
		"new workspace on Codex · Auto: Split src/invoic",
		"new workspace on OpenCode · Sonnet 5.5 · Plan: ",
		"Codex · Auto · new branch from main",
		"y start it · m change agent, model or mode · x decline",
	} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %q:\n%s", want, v)
		}
	}
	setLook(true, colorprofile.TrueColor)
	defer setLook(true, colorprofile.ASCII)
	it, _ := m.selected()
	if row := m.wsProposalRows(it, 140)[1]; !strings.Contains(row, sWarn.Render("Auto")) || strings.Contains(row, sDim.Render("Auto")) {
		t.Errorf("Auto is yellow: %q", row)
	}
	pickEntry(m, "wsproposal:p7")
	it, _ = m.selected()
	if row := m.wsProposalRows(it, 140)[1]; !strings.Contains(row, sDim.Render("Plan")) || strings.Contains(row, sWarn.Render("Plan")) {
		t.Errorf("Plan is dim: %q", row)
	}
	for _, stop := range []string{"", "ask"} {
		ps := planDay()
		ps[0].ws[4].wsProposals[0].Stop = stop
		m, _ := conceptModel(t, ps)
		pickEntry(m, "wsproposal:p7")
		drive(t, m, m.afterSelection(), 0)
		if v := plain(m); !strings.Contains(v, "new workspace on OpenCode · Sonnet 5.5: Write") || strings.Contains(v, "Ask") {
			t.Errorf("stop %q: Ask is never named:\n%s", stop, v)
		}
	}
}

// y sends no stop; the flash names the proposed one.
func TestWorkspaceProposalStartKeepsItsStop(t *testing.T) {
	m, r := conceptModel(t, planPlan())
	pickEntry(m, "wsproposal:p7")
	key(t, m, "y")
	var q api.WorkspaceAcceptProposalParams
	if !lastRec(r, api.MWorkspaceAcceptProposal, &q) || q != (api.WorkspaceAcceptProposalParams{Proposal: "p7"}) {
		t.Errorf("y starts as proposed, got %+v", q)
	}
	if m.flash != "started “Coupon tests” on OpenCode · Sonnet 5.5 · Plan – shop/coupon-tests" {
		t.Errorf("flash %q", m.flash)
	}
}

// m: the Mode row opens on the proposal's stop; moving to another and
// enter sends it; a harness change alone keeps the stop.
func TestWorkspaceProposalMode(t *testing.T) {
	m, r := conceptModel(t, planPlan())
	projectConfig(t, m, func(c *api.ProjectConfig) { c.Approvals = "" })
	pickEntry(m, "wsproposal:p7")
	key(t, m, "m")
	v := plain(m)
	// The proposal names plan, so no "default": accept keeps a named stop.
	for _, want := range []string{"Mode", "‹ Plan ›", "plan · ask · edits · auto"} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "asks first") || strings.Contains(v, "default · plan") {
		t.Errorf("an unguarded project has no guard line, a named stop no default:\n%s", v)
	}

	// Another agent alone: the stop stays the proposal's, none is sent.
	key(t, m, "l", "l", "enter")
	var q api.WorkspaceAcceptProposalParams
	if !lastRec(r, api.MWorkspaceAcceptProposal, &q) || q.Harness != "claude" || q.Stop != "" {
		t.Errorf("a harness change keeps the stop and sends none, got %+v", q)
	}

	// The Mode row: plan → ask → edits → auto, enter sends it.
	pickEntry(m, "wsproposal:p7")
	key(t, m, "m", "j", "j", "l", "l", "l")
	if v := plain(m); !strings.Contains(v, "‹ Auto ›") {
		t.Errorf("→ moves through the modes:\n%s", v)
	}
	key(t, m, "enter")
	q = api.WorkspaceAcceptProposalParams{}
	if !lastRec(r, api.MWorkspaceAcceptProposal, &q) || q.Stop != "auto" || q.Harness != "" || q.Model != "" {
		t.Errorf("enter sends the stop alone, got %+v", q)
	}
	if !strings.Contains(m.flash, "on OpenCode · Sonnet 5.5 · Auto – ") {
		t.Errorf("flash %q", m.flash)
	}
}

// In a project that asks first the form offers no edits and no auto and
// says so; the daemon's refusal reads as a hint for m.
func TestWorkspaceProposalModeGuarded(t *testing.T) {
	m, r := conceptModel(t, planPlan()) // the concept's shop asks (approvals = "ask")
	pickEntry(m, "wsproposal:p7")
	key(t, m, "m")
	v := plain(m)
	if !strings.Contains(v, "plan · ask") || strings.Contains(v, "plan · ask · edits") || !strings.Contains(v, "this project asks first: edits and auto are not offered") {
		t.Errorf("the guarded form:\n%s", v)
	}
	key(t, m, "esc")

	r.failWith(func(method, _ string) error {
		if method == api.MWorkspaceAcceptProposal {
			return &api.Error{Code: api.CodeInvalidParams, Message: `project shop asks before edits and commands (approvals = "ask"): start in plan or ask`,
				Msg: msg.New(msg.ProjectAsks, "project", "shop")}
		}
		return nil
	})
	key(t, m, "y")
	if m.flash != "shop asks before edits and commands – m picks plan or ask" {
		t.Errorf("flash %q", m.flash)
	}
}

// A proposal in Auto in a project that starts agent workspaces by itself
// waits because it asks less than the project's stop; the block says so.
func TestWorkspaceProposalHeldBack(t *testing.T) {
	m, _ := conceptModel(t, planAuto())
	pickEntry(m, "wsproposal:p8")
	drive(t, m, m.afterSelection(), 0)
	if v := plain(m); strings.Contains(v, "waits for you:") {
		t.Errorf("a project that proposes holds nothing back:\n%s", v)
	}
	projectConfig(t, m, func(c *api.ProjectConfig) { c.AgentWorkspaces, c.DefaultStop = "start", "" })
	if v := plain(m); !strings.Contains(v, "waits for you: Auto asks less than this project’s Ask") {
		t.Errorf("held back:\n%s", v)
	}
	projectConfig(t, m, func(c *api.ProjectConfig) { c.AgentWorkspaces, c.DefaultStop = "start", "auto" })
	if v := plain(m); strings.Contains(v, "waits for you:") {
		t.Errorf("the project's own stop is not held back:\n%s", v)
	}
}
