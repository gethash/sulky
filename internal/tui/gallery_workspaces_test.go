package tui

import (
	"cmp"
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/terminal"
	"github.com/gethash/sulky/internal/workspace"
)

// Sample workspace data: workspaces by title, the step
// trail with subagents, earlier runs, direct workspaces, terminals with
// names, branches for N and the plan windows.

// at is an entry ago d.
func at(d time.Duration) int64 { return before(d) }

// conceptRepo is one git repo of a workspace with its facts.
func conceptRepo(project, ws, branch string, ahead, add, del int) store.WorkspaceRepo {
	r := store.WorkspaceRepo{RepoID: project + "/site", Path: "~/.sulky/ws/" + project + "/" + ws + "/site", Branch: branch, Base: "main",
		IsWorktree: true, IsGit: true, Ahead: ahead, Added: add, Deleted: del}
	if ws == "main" {
		r.Path, r.IsWorktree = "~/dev/"+project, false
	}
	return r
}

func withPR(r store.WorkspaceRepo, n int, state, checks string) store.WorkspaceRepo {
	r.PRNumber, r.PRState, r.PRChecks = n, state, checks
	return r
}

// landed is a branch sulky made whose commits are in its base, as the
// daemon's git check reports it.
func landed(r store.WorkspaceRepo) store.WorkspaceRepo {
	r.Landed, r.LandedBy, r.OwnCommits, r.CreatedBranch = true, "base", true, true
	return r
}

func named(s *store.Session, model string, created time.Duration) *store.Session {
	s.ModelName, s.CreatedAt = model, before(created)
	return s
}

// roundTax is the transcript of “Round tax per order” in its current run
// (Claude Code): a decision under its call, attachments, two subagents –
// one done, one whose call waits for you.
func roundTax() []attention.Entry {
	es := []attention.Entry{
		{Kind: kS, Text: "harness started (pid 4711)", TS: at(14 * time.Minute)},
		{Kind: kP, Text: "Make sure nothing else rounds per line item, then fix the callers.", TS: at(12 * time.Minute), Attachments: []string{"shot.png", "totals.csv"}},
		{Kind: kPm, Text: "Run go test ./cart/...", ToolCallID: "t1", TS: at(11 * time.Minute)},
		{Kind: kD, Text: "allow_once: Run go test ./cart/...", TS: at(11 * time.Minute)},
		{Kind: kT, Text: "Run go test ./cart/...", ToolCallID: "t1", ToolKind: "execute", TS: at(11 * time.Minute)},
		{Kind: kT, Text: "Read src/cart/total.ts", ToolCallID: "t2", ToolKind: "read", TS: at(10 * time.Minute)},
		{Kind: kM, Text: "The cart tests pass. I'll have two subagents check the tests and find every caller before I touch them.", TS: at(9 * time.Minute)},
		{Kind: kT, Text: "Read src/cart/round.ts", ToolCallID: "t3", ToolKind: "read", TS: at(9 * time.Minute)},
		{Kind: attention.KindSubagent, Text: "Check the tax tests for per-line rounding", ToolCallID: "task-b", Spawns: "agent-b", AgentStatus: attention.SubagentDone, TS: at(8 * time.Minute)},
		{Kind: kT, Text: `Grep "round(" test/cart`, ToolCallID: "b1", Parent: "task-b", ToolKind: "search", TS: at(8 * time.Minute)},
		{Kind: kT, Text: "Read test/cart/cart.test.ts", ToolCallID: "b2", Parent: "task-b", ToolKind: "read", TS: at(8 * time.Minute)},
		{Kind: kT, Text: "Read test/fixtures/totals.json", ToolCallID: "b3", Parent: "task-b", ToolKind: "read", TS: at(7 * time.Minute)},
		{Kind: kT, Text: "Edit test/cart/cart.test.ts", ToolCallID: "b4", Parent: "task-b", ToolKind: "edit", TS: at(7 * time.Minute),
			Files: []acp.Location{{Path: "test/cart/cart.test.ts"}}},
		{Kind: kM, Text: "Two tests assert per-line rounding: cart.test.ts:41 and :88. Both are marked TODO(per-order); nothing else changed.", Parent: "task-b", TS: at(7 * time.Minute)},
		{Kind: attention.KindSubagent, Text: "Find every caller of lineTax()", ToolCallID: "task-a", Spawns: "agent-a", AgentStatus: attention.SubagentWaits, TS: at(5 * time.Minute)},
		{Kind: kT, Text: `Grep "lineTax" in src/`, ToolCallID: "a1", Parent: "task-a", ToolKind: "search", TS: at(4 * time.Minute)},
		{Kind: kT, Text: "Read src/cart/round.ts", ToolCallID: "a2", Parent: "task-a", ToolKind: "read", TS: at(3 * time.Minute)},
		{Kind: kPm, Text: "Run grep -rn lineTax src", ToolCallID: "a3", Parent: "task-a", TS: at(2 * time.Minute)},
	}
	for i := range es {
		es[i].Seq = int64(i + 1)
	}
	return es
}

// roundTaxEarlier are the workspace's earlier runs, newest first: OpenCode
// rounded the tax, Claude Code started the workspace.
func roundTaxEarlier() ([]store.Session, map[string][]attention.Entry) {
	oc := store.Session{ID: "r-oc", Harness: "opencode", AuthMode: "provider", State: attention.Stopped, CreatedAt: before(3 * time.Hour), EndedAt: before(20 * time.Minute)}
	first := store.Session{ID: "r-first", Harness: "claude", AuthMode: "subscription", State: attention.Stopped, CreatedAt: before(5 * time.Hour), EndedAt: before(3 * time.Hour)}
	tr := map[string][]attention.Entry{
		"r-first": {
			{Seq: 1, Kind: kS, Text: "harness started (pid 3100)", TS: before(5 * time.Hour)},
			{Seq: 2, Kind: kP, Text: "Find out why the cart total is off by a cent.", TS: before(5 * time.Hour)},
			{Seq: 3, Kind: kM, Text: "Tax is rounded per line item.", TS: before(5 * time.Hour)},
			{Seq: 4, Kind: kTE, Text: "end_turn", TS: before(5 * time.Hour)},
		},
		"r-oc": {
			{Seq: 1, Kind: kS, Text: "harness started (pid 3990)", TS: before(3 * time.Hour)},
			{Seq: 2, Kind: kP, Text: "Tax should be rounded per order, not per line item. Fix it and run the tests.", TS: before(3*time.Hour - 0)},
			{Seq: 3, Kind: kT, Text: "Edit src/cart/tax.ts", ToolCallID: "o1", ToolKind: "edit", TS: before(3*time.Hour - 20*time.Second), Files: []acp.Location{{Path: "src/cart/tax.ts"}}},
			{Seq: 4, Kind: kT, Text: "Run npm test -- cart", ToolCallID: "o2", ToolKind: "execute", ToolStatus: "failed", TS: before(3*time.Hour - 30*time.Second)},
			{Seq: 5, Kind: kT, Text: "Edit src/cart/tax.test.ts", ToolCallID: "o3", ToolKind: "edit", TS: before(3*time.Hour - 50*time.Second), Files: []acp.Location{{Path: "src/cart/tax.test.ts"}}},
			{Seq: 6, Kind: kT, Text: "Run npm test -- cart", ToolCallID: "o4", ToolKind: "execute", TS: before(3*time.Hour - 60*time.Second)},
			{Seq: 7, Kind: kM, Text: "Rounding happens once in orderTotal() now; the cart tests pass.", TS: before(3*time.Hour - 70*time.Second)},
			{Seq: 8, Kind: kTE, Text: "end_turn", TS: before(3*time.Hour - 72*time.Second)},
		},
	}
	return []store.Session{oc, first}, tr
}

func roundTaxAgents() []attention.Subagent {
	return []attention.Subagent{
		{ID: "agent-b", Spawn: "task-b", Task: "Check the tax tests for per-line rounding", Type: "general-purpose", Status: attention.SubagentDone, Tracked: true,
			Prompt:    "Read test/cart/*.test.ts and list every assertion that expects tax rounded per line item, with file, line and the expected value.",
			Report:    "Two tests assert per-line rounding: cart.test.ts:41 and :88. Both are marked TODO(per-order); nothing else changed.",
			StartedAt: at(8 * time.Minute), EndedAt: at(8*time.Minute - 65*time.Second), Tools: 4, Files: []string{"test/cart/cart.test.ts"}, Depth: 1},
		{ID: "agent-a", Session: "agent-1", Spawn: "task-a", Task: "Find every caller of lineTax()", Type: "general-purpose", Status: attention.SubagentWaits, Tracked: true, Cancellable: true,
			Prompt:    "Find every caller of lineTax() in src/ and say for each whether it rounds per line item.",
			StartedAt: at(5 * time.Minute), Tools: 9, Depth: 1},
	}
}

// laneAgents adds a nested running subagent and, optionally, stalled and
// failed subagents to the sample turn.
func laneAgents(more bool) ([]attention.Subagent, []attention.Entry) {
	agents := []attention.Subagent{
		{ID: "agent-c", Spawn: "task-c", Parent: "agent-a", Task: "Read the invoice callers", Type: "Explore", Status: attention.SubagentRunning, Tracked: true, Cancellable: true,
			Prompt: "Read every caller of invoiceTotal() in src/api and say which of them rounds.", StartedAt: at(40 * time.Second), Tools: 2, Depth: 2},
	}
	es := []attention.Entry{
		{Kind: attention.KindSubagent, Text: "Read the invoice callers", ToolCallID: "task-c", Parent: "task-a", Spawns: "agent-c", AgentStatus: attention.SubagentRunning, TS: at(40 * time.Second)},
		{Kind: kT, Text: "Grep invoice src/api", ToolCallID: "c1", Parent: "task-c", ToolKind: "search", TS: at(30 * time.Second)},
		{Kind: kT, Text: "Read src/api/invoice.ts", ToolCallID: "c2", Parent: "task-c", ToolKind: "read", TS: at(10 * time.Second)},
	}
	if more {
		agents = append(agents,
			attention.Subagent{ID: "agent-d", Spawn: "task-d", Task: "Map the price rules", Type: "Explore", Status: attention.SubagentRunning, Tracked: true,
				StartedAt: at(10 * time.Minute), Tools: 1, Depth: 1},
			attention.Subagent{ID: "agent-e", Spawn: "task-e", Task: "Explore scripts/", Type: "Explore", Status: attention.SubagentFailed, Tracked: true,
				StartedAt: at(9*time.Minute + 30*time.Second), EndedAt: at(9 * time.Minute), Tools: 1, Depth: 1})
		es = append(es,
			attention.Entry{Kind: attention.KindSubagent, Text: "Map the price rules", ToolCallID: "task-d", Spawns: "agent-d", AgentStatus: attention.SubagentRunning, TS: at(10 * time.Minute)},
			attention.Entry{Kind: kT, Text: "Read src/pricing/rules.ts", ToolCallID: "d1", Parent: "task-d", ToolKind: "read", TS: at(100 * time.Second)},
			attention.Entry{Kind: attention.KindSubagent, Text: "Explore scripts/", ToolCallID: "task-e", Spawns: "agent-e", AgentStatus: attention.SubagentFailed, TS: at(9*time.Minute + 30*time.Second)},
			attention.Entry{Kind: attention.EntryToolFailed, Text: "Run ls scripts", ToolCallID: "e1", Parent: "task-e", ToolKind: "execute", TS: at(9 * time.Minute)})
	}
	return agents, es
}

// stageLanes adds laneAgents to “Round tax per order” and reloads its
// transcript: the entries in the order of their times.
func stageLanes(t *testing.T, m *Model, more bool) {
	t.Helper()
	var g *galleryConn
	switch c := m.conn.(type) {
	case *galleryConn:
		g = c
	case *recConn:
		g = c.galleryConn
	case *countConn:
		g = c.Conn.(*galleryConn)
	}
	agents, extra := laneAgents(more)
	g.subagents["r1"] = append(roundTaxAgents(), agents...)
	es := append(roundTax(), extra...)
	sort.SliceStable(es, func(i, j int) bool { return es[i].TS < es[j].TS })
	for i := range es {
		es[i].Seq = int64(i + 1)
	}
	g.transcripts["r1"] = es
	delete(m.transcripts, "r1")
	drive(t, m, m.loadTranscript("r1"), 0)
}

// conceptDay shows five workspaces in shop and waiting items from blog and infra.
func conceptDay() []projSpec {
	approval := named(sess("r1", "claude", "subscription", attention.NeedsApproval, 2*time.Minute, "⏸ Run grep -rn lineTax src"), "Opus 5.5", 14*time.Minute)
	facet := named(sess("r2", "opencode", "provider", attention.AwaitingInput, 6*time.Minute, "Should I also migrate the old facet filters?"), "Sonnet 5.5", time.Hour)
	running := named(sess("r3", "claude", "subscription", attention.Running, 40*time.Second, "⚙ Run go test ./cart/..."), "Sonnet 5.5", 20*time.Minute)
	coupon := named(sess("r4", "claude", "subscription", attention.Stopped, 3*time.Hour, "The coupon endpoint is in and covered by tests."), "Opus 5.5", 5*time.Hour)
	coupon.EndedAt = before(3 * time.Hour)
	rss := named(sess("r5", "claude", "subscription", attention.RateLimited, 14*time.Minute, "rate limited"), "Opus 5.5", time.Hour)
	rss.LastError, rss.RateLimitResetsAt = "Rate limit reached for claude-opus-5-5", galleryNow.Add(23*time.Minute).Unix()
	tf := named(sess("r6", "claude", "subscription", attention.Stalled, 12*time.Minute, "⚙ Run terraform plan"), "Opus 5.5", time.Hour)
	handed := named(sess("r7", "claude", "subscription", attention.External, time.Hour, "handed off to terminal"), "Opus 5.5", 2*time.Hour)
	handed.ResumeHint = "cd ~/.sulky/ws/infra/dns/infra && claude --resume 7f3a2c19-5b1e-4d0a-9c3e-2b8f6a1d4e90"

	shopMain := conceptRepo("shop", "main", "main", 0, 0, 0)
	shopMain.Changed = 3 // the folder the person works in, as the boards show it

	return []projSpec{
		{id: "shop", name: "shop", ws: []wsSpec{
			{name: "round-tax", title: "Round tax per order", kind: "worktree", port: 10040,
				repos: []store.WorkspaceRepo{withPR(conceptRepo("shop", "round-tax", "sulky/checkout-v2", 3, 36, 7), 12, "open", "success")},
				sess:  approval,
				approvals: []store.Approval{{ID: "r1:18", SessionID: "r1", Title: "Run grep -rn lineTax src", Detail: "grep -rn lineTax src", ToolKind: "execute",
					Subagent: "Find every caller of lineTax()"}},
				transcript: roundTax()},
			{name: "facet-panel", title: "New facet panel", kind: "worktree", port: 10050,
				repos: []store.WorkspaceRepo{conceptRepo("shop", "facet-panel", "sulky/search-ui", 5, 41, 17)},
				sess:  facet,
				transcript: []attention.Entry{
					{Seq: 1, Kind: kP, Text: "Replace the facet sidebar with the new panel from the design.", TS: at(9 * time.Minute)},
					{Seq: 2, Kind: kT, Text: "Read src/search/Facets.tsx", ToolCallID: "f1", ToolKind: "read", TS: at(9 * time.Minute)},
					{Seq: 3, Kind: kT, Text: "Edit src/search/Facets.tsx", ToolCallID: "f2", ToolKind: "edit", TS: at(8 * time.Minute), Files: []acp.Location{{Path: "src/search/Facets.tsx"}}},
					{Seq: 4, Kind: kT, Text: "Edit src/search/FacetPanel.tsx", ToolCallID: "f3", ToolKind: "edit", TS: at(7 * time.Minute), Files: []acp.Location{{Path: "src/search/FacetPanel.tsx"}}},
					{Seq: 5, Kind: kM, Text: "The new panel is in place. Should I also migrate the old facet filters?", TS: at(6*time.Minute + 30*time.Second)},
					{Seq: 6, Kind: kTE, Text: "end_turn", TS: at(6*time.Minute + 20*time.Second)},
				}},
			{name: "cart-tax", title: "Tax on discounted items", kind: "worktree", port: 10060,
				repos: []store.WorkspaceRepo{conceptRepo("shop", "cart-tax", "sulky/cart-tax", 1, 8, 2)},
				sess:  running,
				transcript: []attention.Entry{
					{Seq: 1, Kind: kP, Text: "Apply the discount before the tax, and test it.", TS: at(2 * time.Minute)},
					{Seq: 2, Kind: kT, Text: "Read src/cart/discount.ts", ToolCallID: "c1", ToolKind: "read", TS: at(110 * time.Second)},
					{Seq: 3, Kind: kT, Text: "Edit src/cart/tax.ts", ToolCallID: "c2", ToolKind: "edit", TS: at(80 * time.Second), Files: []acp.Location{{Path: "src/cart/tax.ts"}}},
					{Seq: 4, Kind: kT, Text: "Run go test ./cart/...", ToolCallID: "c3", ToolKind: "execute", TS: at(40 * time.Second)},
				}},
			{name: "coupon-api", title: "Coupon endpoint", kind: "worktree", port: 10070,
				repos: []store.WorkspaceRepo{landed(withPR(conceptRepo("shop", "coupon-api", "sulky/coupon-api", 0, 0, 0), 41, "merged", ""))},
				sess:  coupon,
				transcript: []attention.Entry{
					{Seq: 1, Kind: kP, Text: "Add a coupon endpoint with tests.", TS: before(3*time.Hour + 4*time.Minute)},
					{Seq: 2, Kind: kT, Text: "Edit api/routes/coupon.go", ToolCallID: "k1", ToolKind: "edit", TS: before(3*time.Hour + 3*time.Minute), Files: []acp.Location{{Path: "api/routes/coupon.go"}}},
					{Seq: 3, Kind: kT, Text: "Edit api/routes/coupon_test.go", ToolCallID: "k2", ToolKind: "edit", TS: before(3*time.Hour + 2*time.Minute), Files: []acp.Location{{Path: "api/routes/coupon_test.go"}}},
					{Seq: 4, Kind: kM, Text: "The coupon endpoint is in and covered by tests.", TS: before(3*time.Hour + time.Minute)},
					{Seq: 5, Kind: kTE, Text: "end_turn", TS: before(3*time.Hour + 2*time.Second)},
				}},
			{name: "main", kind: "main", port: 10000, repos: []store.WorkspaceRepo{shopMain}},
		}},
		{id: "blog", name: "blog", ws: []wsSpec{
			{name: "redesign", title: "Blog redesign", kind: "worktree", state: store.WSError, detail: "setup failed: npm ci exited 1", port: 10100, age: 5 * time.Minute,
				repos: []store.WorkspaceRepo{conceptRepo("blog", "redesign", "sulky/redesign", 0, 0, 0)}},
			{name: "rss-dates", title: "Fix RSS feed dates", kind: "worktree", port: 10110,
				repos: []store.WorkspaceRepo{conceptRepo("blog", "rss-dates", "sulky/rss-dates", 0, 4, 1)}, sess: rss,
				transcript: tr(kP, "The RSS feed shows UTC dates; use the site's time zone.", kT, "Read layouts/rss.xml", kE, "Rate limit reached for claude-opus-5-5")},
			{name: "main", kind: "main", port: 10120, repos: []store.WorkspaceRepo{conceptRepo("blog", "main", "main", 0, 0, 0)}},
		}},
		{id: "infra", name: "infra", ws: []wsSpec{
			{name: "tf-upgrade", title: "Upgrade Terraform", kind: "worktree", port: 10200,
				repos: []store.WorkspaceRepo{conceptRepo("infra", "tf-upgrade", "sulky/tf-upgrade", 1, 20, 14)}, sess: tf,
				transcript: tr(kP, "Upgrade Terraform to 1.10 and fix what breaks.", kT, "Edit versions.tf", kT, "Run terraform plan")},
			{name: "dns", title: "Move DNS to the new zone", kind: "worktree", port: 10210,
				repos: []store.WorkspaceRepo{conceptRepo("infra", "dns", "sulky/dns", 2, 30, 5)}, sess: handed,
				transcript: tr(kP, "Move the DNS records to the new zone.", kM, "The records are moved; shall I remove the old zone?", kTE, "end_turn", kS, "handed off to the terminal")},
		}},
	}
}

// loadConcept adds what conceptDay needs besides the rows: earlier runs,
// subagents, terminals, branches, the plan windows.
func (g *galleryConn) loadConcept() {
	older, trs := roundTaxEarlier()
	cur := store.Session{ID: "r1", Harness: "claude", CreatedAt: before(14 * time.Minute)}
	g.runs["shop/round-tax"] = append([]store.Session{cur}, older...)
	for _, r := range g.status.Rows {
		if s := r.Session; s != nil && r.Workspace.Ref() == "shop/round-tax" && s.ForkedFrom == "r1" { // rewound: its run before stays
			g.runs["shop/round-tax"] = append([]store.Session{*s}, g.runs["shop/round-tax"]...)
		}
	}
	for id, es := range trs {
		g.transcripts[id] = es
	}
	g.subagents["r1"] = roundTaxAgents()

	exit0, exit1 := 0, 1
	shell := []string{"/bin/zsh", "-l"}
	lc := func(c string) []string { return []string{"/bin/zsh", "-lc", c} }
	g.terms["shop/round-tax"] = []terminal.Info{
		{ID: "t-setup", Name: "setup", Command: lc("./scripts/setup.sh"), ExitCode: &exit0, StartedAt: before(2 * time.Hour)},
		{ID: "t-run", Name: "run", Command: lc("npm run dev"), Running: true, StartedAt: before(time.Hour)},
		{ID: "t-shell", Name: "shell", Command: shell, Running: true, StartedAt: before(time.Hour)},
		{ID: "t-psql", Name: "psql", Title: "db shell", Command: lc("psql shop_dev"), Running: true, StartedAt: before(20 * time.Minute)},
		{ID: "t-go", Name: "go", Title: "tests", Command: lc("go test ./..."), ExitCode: &exit1, StartedAt: before(6 * time.Minute)},
	}
	for i := range g.status.Rows {
		g.status.Rows[i].Terminals = g.terms[g.status.Rows[i].Workspace.Ref()]
	}

	g.configs["shop"] = api.ProjectConfig{ID: "shop", Name: "shop", Harness: "claude", Approvals: "ask", Branching: "new", Setup: "./scripts/setup.sh",
		Notify: true, CommitTrailer: true, SulkyTools: true, AgentPRs: "propose", AgentWorkspaces: "propose", MaxAgentWorkspaces: 3}
	g.branches["shop"] = []workspace.Branch{
		{Name: "checkout-v2", Commit: "9b7e0d2", CommittedAt: before(2 * time.Minute), CheckedOut: &store.BranchHolder{Workspace: "shop/round-tax", Title: "Round tax per order", Path: "~/.sulky/ws/shop/round-tax/site"}},
		{Name: "feature/coupons", Remote: "origin", Commit: "1c2d3e4", CommittedAt: before(3 * 24 * time.Hour)},
		{Name: "fix/rounding", Remote: "origin", Commit: "5f6a7b8", CommittedAt: before(5 * 24 * time.Hour)},
		{Name: "main", Default: true, Commit: "4be1c0d", CommittedAt: before(6 * 24 * time.Hour), CheckedOut: &store.BranchHolder{Workspace: "shop/main", Path: "~/dev/shop", Main: true}},
	}
	g.branches["shop"][0].Name = "sulky/checkout-v2"

	u5, u7, x5, x7 := 0.62, 0.31, 0.34, 0.12
	g.usage = []store.PlanWindow{
		{Harness: "claude", Window: "five_hour", Status: "allowed", Utilization: &u5, ResetsAt: galleryNow.Add(2 * time.Hour).Unix()},
		{Harness: "claude", Window: "seven_day", Status: "allowed", Utilization: &u7, ResetsAt: galleryNow.Add(4 * 24 * time.Hour).Unix()},
		{Harness: "codex", Window: "five_hour", Status: "allowed", Utilization: &x5, ResetsAt: galleryNow.Add(3 * time.Hour).Unix()},
		{Harness: "codex", Window: "seven_day", Status: "allowed", Utilization: &x7, ResetsAt: galleryNow.Add(6 * 24 * time.Hour).Unix()},
	}
}

// preview is workspace.create's dry run for N: the name from the prompt,
// a setup where the project has one, the next port block.
func (g *galleryConn) preview(q api.WorkspaceCreateParams) store.Workspace {
	name := cmp.Or(q.Name, workspaceName(q.Prompt))
	nothing := q.Name == "" && strings.TrimSpace(q.Prompt) == "" && len(q.Attachments) == 0
	if nothing { // as the daemon: a free word, no agent until the first prompt
		name = "linden"
	}
	w := store.Workspace{ProjectID: q.Project, Name: name, Kind: store.KindWorktree, PortBase: 10100, State: store.WSSettingUp, BranchAuto: nothing}
	switch q.Place {
	case api.PlaceDirect:
		w.Kind, w.Path, w.State, w.PortBase = store.KindDirect, "~/dev/"+q.Project, store.WSReady, 10090
		w.Repos = []store.WorkspaceRepo{{RepoID: q.Project + "/site", IsGit: true, Branch: "main"}}
	case api.PlaceBranch:
		w.Repos = []store.WorkspaceRepo{{RepoID: q.Project + "/site", IsWorktree: true, Branch: q.Branch, Reused: true}}
		if h := g.holders[q.Branch]; h != nil {
			w.Repos = append(w.Repos, store.WorkspaceRepo{RepoID: q.Project + "/api", IsWorktree: true, Branch: q.Branch, CheckedOut: h})
		}
	default:
		reused := slices.ContainsFunc(g.branches[q.Project], func(b workspace.Branch) bool { return b.Name == "sulky/"+name })
		w.Repos = []store.WorkspaceRepo{{RepoID: q.Project + "/site", IsWorktree: true, Branch: "sulky/" + name, Reused: reused}}
	}
	return w
}

// freeName is the next free name when q gives one an active workspace of
// the project holds, else "".
func (g *galleryConn) freeName(q api.WorkspaceCreateParams) string {
	held := func(name string) bool {
		return slices.ContainsFunc(g.status.Rows, func(r api.BoardRow) bool {
			return r.Workspace.ProjectID == q.Project && r.Workspace.Name == name
		})
	}
	if q.Name == "" || !held(q.Name) {
		return ""
	}
	for i := 2; ; i++ {
		if n := fmt.Sprintf("%s-%d", q.Name, i); !held(n) {
			return n
		}
	}
}

// workspaceName is the daemon's name from a prompt's first words, roughly.
func workspaceName(prompt string) string {
	words := strings.FieldsFunc(strings.ToLower(prompt), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return strings.Join(words[:min(5, len(words))], "-")
}

// forkDay is conceptDay with “Round tax per order” forked from its
// OpenCode run: the fork's transcript starts with that run's, copied, and
// its own process start (a reclaim would look the same) draws no divider.
func forkDay() []projSpec {
	ps := conceptDay()
	w := &ps[0].ws[0]
	s := *w.sess
	s.ForkedFrom = "r-oc"
	w.sess = &s
	_, trs := roundTaxEarlier()
	var es []attention.Entry
	for _, e := range append(trs["r-oc"], roundTax()...) {
		e.Seq = int64(len(es) + 1)
		es = append(es, e)
	}
	w.transcript = es
	return ps
}

// directDay shows two direct workspaces sharing the shop folder.
func directDay() []projSpec {
	ps := conceptDay()
	login := named(sess("d1", "claude", "subscription", attention.Running, time.Minute, "⚙ Edit src/auth/redirect.ts"), "Opus 5.5", 30*time.Minute)
	invoice := named(sess("d2", "claude", "subscription", attention.AwaitingInput, 2*time.Minute, "Should I also move their tests?"), "Opus 5.5", 20*time.Minute)
	login.SharedWith, invoice.SharedWith = []string{"shop/invoice"}, []string{"shop/login"}
	direct := func(name, title string, s *store.Session, port int, es []attention.Entry) wsSpec {
		r := conceptRepo("shop", "main", "main", 0, 0, 0)
		return wsSpec{name: name, title: title, kind: store.KindDirect, port: port, repos: []store.WorkspaceRepo{r}, sess: s, transcript: es}
	}
	ps[0].ws = []wsSpec{
		direct("login", "Fix login redirect", login, 10080, tr(kP, "After login, go back to the page the person came from.", kT, "Read src/auth/redirect.ts", kT, "Edit src/auth/redirect.ts")),
		direct("invoice", "Tidy the invoice module", invoice, 10090, []attention.Entry{
			{Seq: 1, Kind: kP, Text: "Split the invoice helpers into their own module, keep the exports.", TS: at(4 * time.Minute)},
			{Seq: 2, Kind: kT, Text: "Read src/invoice/index.ts", ToolCallID: "i1", ToolKind: "read", TS: at(4 * time.Minute)},
			{Seq: 3, Kind: kT, Text: "Edit src/invoice/helpers.ts", ToolCallID: "i2", ToolKind: "edit", TS: at(3 * time.Minute), Files: []acp.Location{{Path: "src/invoice/helpers.ts"}}},
			{Seq: 4, Kind: kT, Text: "Edit src/invoice/index.ts", ToolCallID: "i3", ToolKind: "edit", TS: at(3 * time.Minute), Files: []acp.Location{{Path: "src/invoice/index.ts"}}},
			{Seq: 5, Kind: kM, Text: "The helpers are in helpers.ts and re-exported from the index. Should I also move their tests?", TS: at(2*time.Minute + 50*time.Second)},
			{Seq: 6, Kind: kTE, Text: "end_turn", TS: at(2*time.Minute + 50*time.Second)},
		}),
		ps[0].ws[4], // main
	}
	return ps
}

// withAntigravity adds an Antigravity account to the concept day's plan
// windows: only a week, of its one model group (a Starter account).
func withAntigravity(m *Model) {
	g := 0.13
	m.usage.Windows = append(m.usage.Windows, store.PlanWindow{Harness: "antigravity", Limit: "gemini-models", LimitName: "Gemini Models",
		Window: "seven_day", WindowSecs: 604800, Status: "allowed", Utilization: &g, ResetsAt: galleryNow.Add(5 * 24 * time.Hour).Unix()})
}
