package tui

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

// Agent workspaces: a planning agent proposes a
// workspace on another agent, and the workspaces it started carry its
// title.

// stagedHarnesses is harness.list: Claude Code, Codex and Antigravity on
// the subscription, OpenCode on an API key, each with the models its last
// session offered.
func stagedHarnesses() []api.HarnessInfo {
	models := func(vs ...string) []attention.SessionOption {
		o := attention.SessionOption{ID: "model", Name: "Model", Kind: attention.OptionModel}
		for i := 0; i+1 < len(vs); i += 2 {
			o.Values = append(o.Values, attention.OptionValue{Value: vs[i], Name: vs[i+1]})
		}
		return []attention.SessionOption{o}
	}
	return []api.HarnessInfo{
		{Name: "claude", Auth: "subscription", Installed: true, Version: "claude-agent-acp@0.31.0", Options: models("opus", "Opus 5.5", "sonnet", "Sonnet 5.5", "haiku", "Haiku 4.5")},
		{Name: "codex", Auth: "subscription", Installed: true, Version: "codex-acp 0.9.1", Options: models("gpt-5.5-codex", "GPT-5.5 Codex")},
		{Name: "antigravity", Auth: "subscription", Installed: true, Version: "agy 1.5.28", Options: models("gemini-4-hydrogen", "Gemini 4 Hydrogen")},
		{Name: "opencode", Auth: "api_key", Installed: true, Version: "1.4.2", SkipEndsTurn: true, Options: models("sonnet-5.5", "Sonnet 5.5", "haiku-4.5", "Haiku 4.5")},
	}
}

// accept is workspace.accept_proposal: an agent that is not installed is
// refused the way the daemon refuses it; else the new workspace.
func (g *galleryConn) accept(b []byte) (store.Workspace, error) {
	var q api.WorkspaceAcceptProposalParams
	json.Unmarshal(b, &q)
	for _, e := range g.inbox {
		if e.Review == nil || e.Review.Proposal != q.Proposal {
			continue
		}
		h := cmp.Or(q.Harness, e.Review.Harness)
		for _, info := range g.harnesses {
			if info.Name == h && !info.Installed {
				return store.Workspace{}, fmt.Errorf("harness %s: %q not found in PATH – install it or fix [harness] command", h, h)
			}
		}
		name := strings.ToLower(strings.ReplaceAll(e.Review.Title, " ", "-"))
		return store.Workspace{ProjectID: e.ProjectID, Name: name, Title: e.Review.Title}, nil
	}
	return store.Workspace{}, &api.Error{Code: api.CodeNotFound, Message: "no workspace proposal " + q.Proposal}
}

const couponPrompt = "Write tests for the coupon endpoint in src/coupons: expired codes, a code used twice, and a code that applies to a discounted cart. Run them with npm test -- coupons and fix only the tests. Do not change src/cart; the rounding fix is another workspace's job."

// couponProposal is the planner's proposal: OpenCode on Sonnet, from its
// own branch.
func couponProposal() api.InboxReview {
	return api.InboxReview{Kind: api.ReviewWorkspaceProposed, Proposal: "p7", Title: "Coupon tests", Body: couponPrompt,
		Harness: "opencode", Model: "sonnet-5.5", Place: api.PlaceNew, Base: api.SpawnBaseParent}
}

// planner is “Plan the cart rework” on Claude Code: it split the work and
// waits for what it started. Its calls of sulky's tools carry what they
// did (Entry.Sulky), so the trail words them.
func planner(summary string, started ...string) wsSpec {
	s := named(sess("p1", "claude", "subscription", attention.Running, 8*time.Minute, summary), "Opus 5.5", 30*time.Minute)
	es := []attention.Entry{
		{Kind: kP, Text: "Split the cart rework into coupons, rounding and the facet panel. Put the cheap parts on other agents.", TS: at(12 * time.Minute)},
		{Kind: kM, Text: "I'll hand the coupon tests to OpenCode and the rounding fix to Codex, and wait for both.", TS: at(11 * time.Minute)},
		{Kind: kT, Text: "sulky: harnesses", ToolCallID: "h1", ToolKind: "other", ToolStatus: "completed", TS: at(11 * time.Minute),
			Sulky: &attention.SulkyCall{Tool: attention.ToolHarnesses, Result: "claude: installed, models opus-5.5, sonnet-5.5"}},
	}
	var names []string
	for i, title := range started {
		in := plannedStarts[title]
		res := "Started workspace shop/" + in.Name + ". Its agent begins once the workspace is ready."
		if in.Harness == "opencode" {
			res = "Proposed (proposal p7). The person decides in sulky's inbox whether it starts."
		} else {
			names = append(names, in.Name)
		}
		es = append(es, attention.Entry{Kind: kT, Text: "sulky: start_workspace", ToolCallID: fmt.Sprintf("s%d", i), ToolKind: "other", ToolStatus: "completed",
			TS: at(10 * time.Minute), Sulky: &attention.SulkyCall{Tool: attention.ToolStartWorkspace, Input: &in, Result: res}})
	}
	es = append(es, attention.Entry{Kind: kT, Text: "sulky: wait", ToolCallID: "w1", ToolKind: "other", ToolStatus: "in_progress", TS: at(8 * time.Minute),
		Sulky: &attention.SulkyCall{Tool: attention.ToolWait, Input: &attention.SulkyInput{Workspaces: names, TimeoutS: 600}}})
	for i := range es {
		es[i].Seq = int64(i + 1)
	}
	return wsSpec{name: "cart-rework", title: "Plan the cart rework", kind: "worktree", port: 10080,
		repos: []store.WorkspaceRepo{conceptRepo("shop", "cart-rework", "sulky/cart-rework", 2, 18, 0)}, sess: s, transcript: es}
}

// plannedStarts are the planner's start_workspace calls by title: the
// coupon tests on OpenCode were proposed, the others started.
var plannedStarts = map[string]attention.SulkyInput{
	"Coupon tests":      {Name: "coupon-tests", Harness: "opencode", Model: "sonnet-5.5", Prompt: couponPrompt},
	"Fix cart rounding": {Name: "cart-rounding", Harness: "codex", Model: "gpt-5.5-codex", Prompt: "Round the cart total once per order in src/cart/round.ts, with a test."},
	"Search facets":     {Name: "search-facets", Harness: "claude", Model: "sonnet-5.5", Prompt: "Move the facet filters of the search page into the new panel."},
}

// plannerWaited is the planner after its wait returned: the coupon tests
// wait for an answer, it read it, sent one more prompt and waits again.
func plannerWaited() []projSpec {
	ps := planStarted()
	for i, w := range ps[0].ws {
		if w.name != "cart-rework" {
			continue
		}
		es := w.transcript
		last := &es[len(es)-1]
		done := *last.Sulky
		done.Result = "Changed:\nshop/coupon-tests: waits for input (Should I keep the old coupon codes valid?)"
		last.ToolStatus, last.Sulky = "completed", &done
		n := int64(len(es))
		es = append(es,
			attention.Entry{Seq: n + 1, Kind: kT, Text: "sulky: read_answer", ToolCallID: "r1", ToolKind: "other", ToolStatus: "completed", TS: at(5 * time.Minute),
				Sulky: &attention.SulkyCall{Tool: attention.ToolReadAnswer, Input: &attention.SulkyInput{Workspace: "coupon-tests"},
					Result: "shop/coupon-tests (waits for input):\nThree tests cover the cases. Should I keep the old coupon codes valid?"}},
			attention.Entry{Seq: n + 2, Kind: kT, Text: "sulky: send_prompt", ToolCallID: "p1", ToolKind: "other", ToolStatus: "completed", TS: at(5 * time.Minute),
				Sulky: &attention.SulkyCall{Tool: attention.ToolSendPrompt, Input: &attention.SulkyInput{Workspace: "coupon-tests", Text: "Keep them valid until the end of the month."},
					Result: "Sent to shop/coupon-tests. Use wait, then read_answer."}},
			attention.Entry{Seq: n + 3, Kind: kT, Text: "sulky: wait", ToolCallID: "w2", ToolKind: "other", ToolStatus: "in_progress", TS: at(4 * time.Minute),
				Sulky: &attention.SulkyCall{Tool: attention.ToolWait, Input: &attention.SulkyInput{}}},
		)
		ps[0].ws[i].transcript = es
	}
	return ps
}

// fromPlanner marks a prompt the planner sent through sulky's tools
// (Entry.from): the first prompt of a workspace it started, or send_prompt.
var fromPlanner = &attention.EntryFrom{Session: "p1", Workspace: "shop/cart-rework", Title: "Plan the cart rework"}

// rounding is “Fix cart rounding” on Codex, started by the planner.
func rounding() wsSpec {
	s := named(sess("c2", "codex", "subscription", attention.Running, 40*time.Second, "⚙ Edit src/cart/round.ts"), "GPT-5.5 Codex", 9*time.Minute)
	es := tr(kP, "Round the cart total once per order in src/cart/round.ts, with a test.", kT, "Read src/cart/round.ts", kT, "Edit src/cart/round.ts")
	es[0].From = fromPlanner
	return wsSpec{name: "cart-rounding", title: "Fix cart rounding", kind: "worktree", port: 10090, startedBy: "shop/cart-rework",
		repos: []store.WorkspaceRepo{conceptRepo("shop", "cart-rounding", "sulky/cart-rounding", 0, 6, 2)}, sess: s, transcript: es}
}

// roundingTalk is the rounding fix after a turn of its own: the person
// wrote to it in between, then the planner sent one more prompt.
func roundingTalk() []projSpec {
	ps := planStarted()
	for i, w := range ps[0].ws {
		if w.name != "cart-rounding" {
			continue
		}
		es := []attention.Entry{
			{Kind: kP, Text: "Round the cart total once per order in src/cart/round.ts, with a test.", From: fromPlanner, TS: at(9 * time.Minute)},
			{Kind: kT, Text: "Read src/cart/round.ts", ToolCallID: "r1", ToolKind: "read", TS: at(9 * time.Minute)},
			{Kind: kT, Text: "Edit src/cart/round.ts", ToolCallID: "r2", ToolKind: "edit", TS: at(8 * time.Minute)},
			{Kind: kM, Text: "The total is rounded once in orderTotal(); roundLine() is gone.", TS: at(7 * time.Minute)},
			{Kind: kTE, Text: "end_turn", TS: at(7 * time.Minute)},
			{Kind: kP, Text: "Keep roundLine() exported, the invoice code still calls it.", TS: at(5 * time.Minute)},
			{Kind: kT, Text: "Edit src/cart/round.ts", ToolCallID: "r3", ToolKind: "edit", TS: at(5 * time.Minute)},
			{Kind: kTE, Text: "end_turn", TS: at(4 * time.Minute)},
			{Kind: kP, Text: "The coupon tests pass now. Run npm test -- cart once more and say which tests changed.", From: fromPlanner, TS: at(1 * time.Minute)},
			{Kind: kT, Text: "Run npm test -- cart", ToolCallID: "r4", ToolKind: "execute", TS: at(40 * time.Second)},
		}
		for j := range es {
			es[j].Seq = int64(j + 1)
		}
		ps[0].ws[i].transcript = es
	}
	return ps
}

// withShop is conceptDay with fn applied to the shop's workspaces.
func withShop(fn func(ws []wsSpec) []wsSpec) []projSpec {
	ps := conceptDay()
	ps[0].ws = fn(ps[0].ws)
	return ps
}

// planDay shows a planner proposing a workspace alongside a pull request proposal.
func planDay() []projSpec {
	return withShop(func(ws []wsSpec) []wsSpec {
		ws[0].proposal = &api.InboxReview{Kind: api.ReviewPRProposed, Title: "Round the tax per order, not per line", Draft: true,
			Body: "Rounds the tax once per order; the two tests that asserted per-line rounding now assert per order."}
		p := planner("⚙ wait for 1 workspace", "Coupon tests", "Fix cart rounding")
		p.wsProposals = []api.InboxReview{couponProposal()}
		return append(ws[:4:4], p, rounding(), ws[4])
	})
}

// tidyProposal is the planner's second proposal, newer than the coupon
// tests: Codex on the invoice module, directly in the project folder.
func tidyProposal() api.InboxReview {
	return api.InboxReview{Kind: api.ReviewWorkspaceProposed, Proposal: "p8", Title: "Tidy the invoice module",
		Body: "Split src/invoice/index.ts into totals.ts and render.ts; no behaviour changes.", Harness: "codex", Place: api.PlaceNew, Base: "main"}
}

// planTwo is planDay with a second, newer proposal: y, m and x on the
// planner's row act on the coupon tests, the oldest.
func planTwo() []projSpec {
	ps := planDay()
	ps[0].ws[4].wsProposals = []api.InboxReview{tidyProposal(), couponProposal()} // staged newest first
	return ps
}

// planPlan is planDay with the coupon tests proposed in Plan.
func planPlan() []projSpec {
	ps := planDay()
	ps[0].ws[4].wsProposals[0].Stop = "plan"
	return ps
}

// planAuto is planTwo with Codex proposed in Auto on the invoice module,
// and the coupon tests in Plan.
func planAuto() []projSpec {
	ps := planTwo()
	ps[0].ws[4].wsProposals[0].Stop = "auto"
	ps[0].ws[4].wsProposals[1].Stop = "plan"
	return ps
}

// projectConfig changes the shop's config the daemon would serve, and
// asks for it again when the model had it already.
func projectConfig(t *testing.T, m *Model, fn func(c *api.ProjectConfig)) {
	t.Helper()
	var g *galleryConn
	switch c := m.conn.(type) {
	case *galleryConn:
		g = c
	case *recConn:
		g = c.galleryConn
	default:
		t.Fatalf("no staged connection: %T", m.conn)
	}
	c := g.configs["shop"]
	fn(&c)
	g.configs["shop"] = c
	m.cfgsAsked = nil
	drive(t, m, m.projectCfgsFor(), 0)
}

// planDeclined is planDay after x: the proposal is gone.
func planDeclined() []projSpec {
	ps := planDay()
	ps[0].ws[4].wsProposals = nil
	return ps
}

// planArchived is planDay with the planner's workspace archived: its
// proposal can only be declined.
func planArchived() []projSpec {
	ps := planDay()
	ps[0].ws[4].wsProposals[0].PlannerArchived = true
	return ps
}

// planStarted shows three child workspaces, one waiting for input.
func planStarted() []projSpec {
	return withShop(func(ws []wsSpec) []wsSpec {
		coupon := named(sess("c1", "opencode", "api_key", attention.AwaitingInput, 6*time.Minute, "Should I keep the old coupon codes valid?"), "Sonnet 5.5", 7*time.Minute)
		coupon.Model = "sonnet-5.5"
		facets := named(sess("c3", "claude", "subscription", attention.Starting, 10*time.Second, ""), "Sonnet 5.5", 10*time.Second)
		es := []attention.Entry{
			{Kind: kP, Text: couponPrompt, From: fromPlanner, TS: at(7 * time.Minute)},
			{Kind: kT, Text: "Read src/coupons/apply.ts", ToolCallID: "k1", ToolKind: "read", TS: at(7 * time.Minute)},
			{Kind: kT, Text: "Edit src/coupons/apply.test.ts", ToolCallID: "k2", ToolKind: "edit", TS: at(6*time.Minute + 40*time.Second)},
			{Kind: kT, Text: "Run npm test -- coupons", ToolCallID: "k3", ToolKind: "execute", TS: at(6*time.Minute + 20*time.Second)},
			{Kind: kM, Text: "Three tests cover the cases. Should I keep the old coupon codes valid?", TS: at(6 * time.Minute)},
			{Kind: kTE, Text: "end_turn", TS: at(6 * time.Minute)},
		}
		for i := range es {
			es[i].Seq = int64(i + 1)
		}
		p := planner("⚙ wait for 3 workspaces", "Coupon tests", "Fix cart rounding", "Search facets")
		// It waits for the coupon tests too, which you started from its proposal.
		p.transcript[len(p.transcript)-1].Sulky.Input.Workspaces = []string{"coupon-tests", "cart-rounding", "search-facets"}
		started := []wsSpec{
			p,
			{name: "coupon-tests", title: "Coupon tests", kind: "worktree", port: 10100, startedBy: "shop/cart-rework",
				repos: []store.WorkspaceRepo{conceptRepo("shop", "coupon-tests", "sulky/coupon-tests", 1, 64, 0)}, sess: coupon, transcript: es},
			rounding(),
			{name: "search-facets", title: "Search facets", kind: "worktree", port: 10110, startedBy: "shop/cart-rework",
				repos: []store.WorkspaceRepo{conceptRepo("shop", "search-facets", "sulky/search-facets", 0, 0, 0)}, sess: facets,
				transcript: []attention.Entry{{Seq: 1, Kind: kP, Text: "Move the facet filters of the search page into the new panel.", From: fromPlanner}}},
		}
		return append(append(ws[:4:4], started...), ws[4])
	})
}

// plannerGone is planStarted after the planner's workspace was archived:
// what it started stays.
func plannerGone() []projSpec {
	ps := planStarted()
	for i, w := range ps[0].ws {
		if w.name == "cart-rework" {
			ps[0].ws = append(ps[0].ws[:i:i], ps[0].ws[i+1:]...)
			break
		}
	}
	return ps
}

// planGrouped is planStarted with what its planner started waiting for the
// person: the coupon tests and the facets ask, the rounding fix wants an
// approval (board 929); and a second planner whose workspaces failed to set
// up and hit a rate limit.
func planGrouped() []projSpec {
	ps := planStarted()
	for i, w := range ps[0].ws {
		switch w.name {
		case "cart-rounding":
			s := named(sess("c2", "codex", "subscription", attention.NeedsApproval, 3*time.Minute, "⏸ Run npm test -- cart"), "GPT-5.5 Codex", 9*time.Minute)
			ps[0].ws[i].sess = s
			ps[0].ws[i].approvals = []store.Approval{{ID: "c2:7", SessionID: "c2", Title: "Run npm test -- cart", Detail: "npm test -- cart", ToolKind: "execute"}}
		case "search-facets":
			ps[0].ws[i].sess = named(sess("c3", "claude", "subscription", attention.AwaitingInput, 7*time.Minute, "Add the price facet too?"), "Sonnet 5.5", 8*time.Minute)
		}
	}
	for i := range ps {
		if ps[i].id != "blog" {
			continue
		}
		theme := named(sess("b1", "claude", "subscription", attention.Running, 4*time.Minute, "⚙ wait for 2 workspaces"), "Opus 5.5", 20*time.Minute)
		planner := wsSpec{name: "theme", title: "Redo the blog theme", kind: "worktree", port: 10130, sess: theme,
			repos:      []store.WorkspaceRepo{conceptRepo("blog", "theme", "sulky/theme", 0, 2, 0)},
			transcript: tr(kP, "Redo the blog theme: new fonts, a dark mode, then fix what breaks.", kT, "sulky: start_workspace")}
		for j := range ps[i].ws {
			if n := ps[i].ws[j].name; n == "redesign" || n == "rss-dates" {
				ps[i].ws[j].startedBy = "blog/theme"
			}
		}
		ps[i].ws = append([]wsSpec{planner}, ps[i].ws...)
	}
	return ps
}

// planLongTitle is planGrouped with a planner title that does not fit the
// list column: it is cut inside the title, never the counts.
func planLongTitle() []projSpec {
	ps := planGrouped()
	for i, w := range ps[0].ws {
		if w.name == "cart-rework" {
			ps[0].ws[i].title = "Plan the cart rework for the new invoicing and the tax rounding"
		}
	}
	return ps
}

func notInstalled(m *Model, name string) {
	for i := range m.harnesses {
		if m.harnesses[i].Name == name {
			m.harnesses[i].Installed = false
		}
	}
}

func init() {
	pickCoupon := func(t *testing.T, m *Model) { pickEntry(m, "wsproposal:p7") }
	scenes = append(scenes,
		scene{id: "wsproposal", group: "Agent workspaces", title: "A planning agent proposes a workspace: PROPOSED beside a pull request proposal, the block under the planner's chips (board 917)", cols: 160, rows: 24, data: planDay, concept: true,
			setup: pickCoupon},
		scene{id: "wsproposal-decline", group: "Agent workspaces", title: "x: decline, with a reason the planner gets after its turn", cols: 100, rows: 12, data: planDay, concept: true,
			setup: func(t *testing.T, m *Model) {
				pickCoupon(t, m)
				key(t, m, "x")
				typeText(m, "put the tests in the checkout package")
			}},
		scene{id: "wsproposal-change", group: "Agent workspaces", title: "m: the agent and the model for this start; enter starts", cols: 100, rows: 11, data: planDay, concept: true,
			setup: func(t *testing.T, m *Model) { pickCoupon(t, m); key(t, m, "m") }},
		scene{id: "wsproposal-change-agent", group: "Agent workspaces", title: "→ on Agent: another agent lists its own models", cols: 100, rows: 11, data: planDay, concept: true,
			setup: func(t *testing.T, m *Model) { pickCoupon(t, m); key(t, m, "m", "l") }},
		scene{id: "wsproposal-started", group: "Agent workspaces", title: "y: started as proposed; the new workspace is selected in Projects, one level under its planner", cols: 160, rows: 34, data: planDay, concept: true,
			setup: func(t *testing.T, m *Model) { pickCoupon(t, m); key(t, m, "y") }, after: planStarted},
		scene{id: "wsproposal-declined", group: "Agent workspaces", title: "enter: declined, the reason goes to the planner after its turn", cols: 160, rows: 24, data: planDay, concept: true,
			setup: func(t *testing.T, m *Model) {
				pickCoupon(t, m)
				key(t, m, "x")
				typeText(m, "put the tests in the checkout package")
				key(t, m, "enter")
			}, after: planDeclined},
		scene{id: "wsproposal-not-installed", group: "Agent workspaces", title: "y with an agent that is not installed: the proposal stays, m picks another", cols: 160, rows: 24, data: planDay, concept: true,
			setup: func(t *testing.T, m *Model) { pickCoupon(t, m); notInstalled(m, "opencode"); key(t, m, "y") }},
		scene{id: "wsproposal-archived", group: "Agent workspaces", title: "The planner's workspace was archived: the proposal is dim and decline only; y says why", cols: 160, rows: 24, data: planArchived, concept: true,
			setup: func(t *testing.T, m *Model) { pickCoupon(t, m); key(t, m, "y") }},
		scene{id: "wsproposal-stop", group: "Agent workspaces", title: "A proposal with a stop: the row and the block name it when it is not Ask (board 917)", cols: 160, rows: 24, data: planPlan, concept: true,
			setup: pickCoupon},
		scene{id: "wsproposal-stop-auto", group: "Agent workspaces", title: "Auto in yellow; in a project that starts agent workspaces by itself the block says why it waits", cols: 160, rows: 24, data: planAuto, concept: true,
			setup: func(t *testing.T, m *Model) {
				projectConfig(t, m, func(c *api.ProjectConfig) { c.AgentWorkspaces, c.Approvals = "start", "" })
				pickEntry(m, "wsproposal:p8")
			}},
		scene{id: "wsproposal-mode", group: "Agent workspaces", title: "m: the third row Mode, default · plan · ask · edits · auto", cols: 100, rows: 12, data: planPlan, concept: true,
			setup: func(t *testing.T, m *Model) {
				projectConfig(t, m, func(c *api.ProjectConfig) { c.Approvals = "" })
				pickCoupon(t, m)
				key(t, m, "m")
			}},
		scene{id: "wsproposal-mode-guarded", group: "Agent workspaces", title: "m in a project that asks first: no edits and auto, and the line says so", cols: 100, rows: 12, data: planPlan, concept: true,
			setup: func(t *testing.T, m *Model) { pickCoupon(t, m); key(t, m, "m") }},
		scene{id: "wsproposal-80", group: "Agent workspaces", title: "At 80 columns the list stands alone; the keys keep their verbs", cols: 80, rows: 12, data: planDay, concept: true,
			setup: pickCoupon},
		scene{id: "started-list", group: "Agent workspaces", title: "Workspaces the planner started stand one level under it (↳), in the board's order among themselves (board 918)", cols: 160, rows: 34, data: planStarted, concept: true,
			setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/coupon-tests") }},
		scene{id: "started-from", group: "Agent workspaces", title: "Prompts the planner sent carry a dim “from <its title>” lead, not your colour; your own stays as it was", cols: 160, rows: 34, data: roundingTalk, concept: true,
			setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/cart-rounding") }},
		scene{id: "started-planner", group: "Agent workspaces", title: "The planner's pane counts what it started and what waits for you", cols: 160, rows: 34, data: planStarted, concept: true,
			setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/cart-rework") }},
		scene{id: "started-orphan", group: "Agent workspaces", title: "A started workspace whose planner is archived stays at the top level with its ↳ line", cols: 160, rows: 34, data: plannerGone, concept: true,
			setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/coupon-tests") }},
		scene{id: "wsproposal-planner-row", group: "Agent workspaces", title: "The planner's row in Projects: y, m and x act on its oldest proposal, and the footer names it", cols: 160, rows: 34, data: planTwo, concept: true,
			setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/cart-rework") }},
		scene{id: "wsproposal-planner-decline", group: "Agent workspaces", title: "x on the planner's row: the reason line names the proposal it declines", cols: 100, rows: 12, data: planTwo, concept: true,
			setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/cart-rework"); key(t, m, "x") }},
		scene{id: "wsproposal-planner-started", group: "Agent workspaces", title: "y on the planner's row: the oldest started, the status line says one more waits", cols: 160, rows: 24, data: planTwo, concept: true,
			setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/cart-rework"); key(t, m, "y") }},
		scene{id: "project-options", group: "Agent workspaces", title: "m on a project's line: its options, agent workspaces with a hint per value", cols: 100, rows: 14, data: planDay, concept: true,
			setup: func(t *testing.T, m *Model) { pickHeader(m, "shop"); key(t, m, "m") }},
		scene{id: "project-options-start", group: "Agent workspaces", title: "→ start where the project asks for approvals: allowed, the hint says who still proposes", cols: 100, rows: 14, data: planDay, concept: true,
			setup: func(t *testing.T, m *Model) { pickHeader(m, "shop"); key(t, m, "m", "l") }},
		scene{id: "project-options-saved", group: "Agent workspaces", title: "enter: written with project.update, as sulky project set does", cols: 160, rows: 24, data: planDay, concept: true,
			setup: func(t *testing.T, m *Model) { pickHeader(m, "shop"); key(t, m, "m", "l", "l", "enter") }},
		scene{id: "started-planner-trail", group: "Agent workspaces", title: "The planner's calls of sulky's tools in words, the answer under each: waited, read, prompted, waits again", cols: 160, rows: 40, data: plannerWaited, concept: true,
			setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/cart-rework") }},
		scene{id: "planner-group", group: "Agent workspaces", title: "Needs you: a planner's started workspaces in one line, folded; the counts by state in the colour of the most urgent (board 929)", cols: 99, rows: 16, data: planGrouped, concept: true,
			setup: func(t *testing.T, m *Model) { pickPlanner(m, "shop/cart-rework") }},
		scene{id: "planner-group-open", group: "Agent workspaces", title: "The first group open: its entries two cells in, the counts stay on the line; ← on an entry folds the group", cols: 99, rows: 24, data: planGrouped, concept: true,
			setup: func(t *testing.T, m *Model) { pickPlanner(m, "shop/cart-rework"); key(t, m, "l", "j", "j") }},
		scene{id: "planner-group-narrow", group: "Agent workspaces", title: "The list column beside the pane: a long title is cut with “…” inside the title, never the counts", cols: 160, rows: 22, data: planLongTitle, concept: true,
			setup: func(t *testing.T, m *Model) { pickPlanner(m, "shop/cart-rework") }},
		scene{id: "planner-group-no-color", group: "Agent workspaces", title: "NO_COLOR: the marks and the words still say it", cols: 72, rows: 9, noColor: true, data: planGrouped, concept: true,
			setup: func(t *testing.T, m *Model) { pickPlanner(m, "shop/cart-rework") }},
	)
}

// pickPlanner selects a planner's group line in Needs you.
func pickPlanner(m *Model, planner string) {
	for i, it := range m.items {
		if it.plannerHead && it.planner == planner {
			m.sel = i
			return
		}
	}
}
