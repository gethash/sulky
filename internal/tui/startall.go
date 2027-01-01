package tui

import (
	"cmp"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/msg"
)

// Y: start every open proposal of one planner. One question lists them
// with the verdict of what the TUI already knows (an agent that is not
// installed, a project that asks first), then one workspace.accept_proposals
// starts the rest; the daemon judges again per proposal and says why one
// did not start, and that proposal stays in Needs you.

// startedManyMsg is what Y came to: the one status line.
type startedManyMsg struct {
	text string
	err  bool
}

// refusal is why proposal p cannot start as it is, or "": what the TUI
// knows without asking. The daemon refuses the same cases per item.
func (m *Model) refusal(p api.InboxEntry) string {
	r := p.Review
	switch {
	case r.PlannerArchived:
		return "its planner was archived"
	case r.Harness != "":
		if h, ok := m.harnessInfo(r.Harness); ok && !h.Installed {
			return agentName(r.Harness) + " is not installed"
		}
	}
	if cfg, ok := m.projectCfgs[p.ProjectID]; ok && cfg.Approvals == "ask" && stopRank(r.Stop) >= stopRank("edits") {
		return p.ProjectID + " asks before edits and commands"
	}
	return ""
}

// startAllKey is Y on a proposal or on its planner's row.
func (m *Model) startAllKey(it item) tea.Cmd {
	ps := m.wsProposalsOf(it.ref)
	switch {
	case len(ps) == 0:
		return flash("no workspace proposal here – Y starts every open one of a planner, selected in Needs you or on its row", true)
	case len(ps) == 1:
		return flash("only one proposal is open – y starts it", true)
	}
	return m.askStartAll(it.ref, ps)
}

// askStartAll puts the question above the footer: a row per proposal,
// then “start all 3?” or “start 2, skip 1?”; y starts what can start.
func (m *Model) askStartAll(planner string, ps []api.InboxEntry) tea.Cmd {
	titleW := 0
	for _, p := range ps {
		titleW = max(titleW, lipgloss.Width(cmp.Or(oneLine(p.Review.Title), "new workspace")))
	}
	titleW = min(titleW, 28)
	what := make([]string, len(ps))
	whatW := 0
	for i, p := range ps {
		what[i] = m.proposalWhat(p.Review)
		whatW = max(whatW, lipgloss.Width(what[i]))
	}
	lines := []string{sAccent.Render(fmt.Sprintf("start %d proposed workspaces?", len(ps))) +
		sDim.Render("  "+m.titleOfRef(planner)+" proposed them, nothing has started yet:")}
	var start []string
	skip := 0
	for i, p := range ps {
		row := "  " + cell(cmp.Or(oneLine(p.Review.Title), "new workspace"), titleW) + "  " + padRight(what[i], whatW) + "   "
		if why := m.refusal(p); why != "" {
			row += sErr.Render("✕ " + why)
			skip++
		} else {
			row += sOK.Render("✓")
			start = append(start, p.Review.Proposal)
		}
		lines = append(lines, row)
	}
	if len(start) == 0 {
		return m.confirmBlock(append(lines, sDim.Render("  any key closes")), "", nil)
	}
	question := "start " + countWord(len(start), len(ps)) + "?"
	if skip > 0 {
		question = fmt.Sprintf("start %d, skip %d?", len(start), skip)
	}
	named := map[string]proposalName{}
	for _, p := range ps {
		named[p.Review.Proposal] = proposalName{title: cmp.Or(oneLine(p.Review.Title), "new workspace"), project: p.ProjectID}
	}
	cmd := m.confirmBlock(lines, question, func() tea.Cmd { return m.startAll(start, named) })
	m.confirmFoot = sBold.Render(fmt.Sprintf("y start %d", len(start)))
	return cmd
}

// proposalWhat is a proposal's agent as a row of the question names it:
// “OpenCode · Sonnet 5.5 · Plan · API key $”.
func (m *Model) proposalWhat(r *api.InboxReview) string {
	s := m.proposedAgent(r)
	if st := proposedStop(r); st != "" {
		s += sDim.Render(" · ") + st
	}
	if h, ok := m.harnessInfo(r.Harness); ok && h.Auth == "api_key" {
		s += sDim.Render(" · ") + sWarn.Render("API key $")
	}
	return s
}

// startAll sends one workspace.accept_proposals for the proposals and
// turns its items into the status line.
func (m *Model) startAll(ids []string, named map[string]proposalName) tea.Cmd {
	return func() tea.Msg {
		var res api.WorkspaceAcceptProposalsResult
		if err := m.call(api.MWorkspaceAcceptProposals, api.WorkspaceAcceptProposalsParams{Proposals: ids}, &res); err != nil {
			return flashMsg{err.Error(), true}
		}
		return startedText(res, named)
	}
}

// proposalName is what the status line calls a proposal that failed.
type proposalName struct{ title, project string }

// startedText: “started 3 workspaces”, or “started 2, ! 1 failed: Fix
// cart rounding – api asks before edits and commands”.
func startedText(res api.WorkspaceAcceptProposalsResult, named map[string]proposalName) startedManyMsg {
	done := 0
	var failed []string
	for _, it := range res.Items {
		if it.Done {
			done++
			continue
		}
		why := cmp.Or(it.Error, "not started")
		n := named[it.Proposal]
		if it.ErrorMsg != nil && it.ErrorMsg.ID == msg.ProjectAsks {
			why = cmp.Or(n.project, "the project") + " asks before edits and commands"
		}
		failed = append(failed, cmp.Or(n.title, it.Proposal)+" – "+why)
	}
	switch {
	case len(failed) == 0:
		return startedManyMsg{text: "started " + plural(done, "workspace")}
	case done == 0:
		return startedManyMsg{text: "none started: " + strings.Join(failed, "; "), err: true}
	}
	return startedManyMsg{text: fmt.Sprintf("started %d, ! %d failed: %s", done, len(failed), strings.Join(failed, "; "))}
}
