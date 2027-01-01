package tui

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
)

// Workspace proposals (agent_workspaces = "propose"): a
// planning agent asks for a new workspace with an agent, a model and a
// first prompt. The entry waits in Needs you under the planner's
// workspace until y starts it, m changes its agent, model or mode first, or x
// declines it with a reason for the agent; on the planner's row in
// Projects the same keys act on its oldest proposal. A workspace an agent
// started stands one level under its planner in Projects (“↳ <title>”)
// and says “started by” in its chips. The UI never calls them children.

type harnessesMsg struct{ list []api.HarnessInfo }

// projectCfgMsg is a project's config, loaded for the held-back line of
// its proposals.
type projectCfgMsg struct {
	id  string
	cfg api.ProjectConfig
}

// startFormMsg opens the start form (m on a proposal) with what it needs.
type startFormMsg struct {
	it        item
	harnesses []api.HarnessInfo
	cfg       api.ProjectConfig
}

// updateProposals handles the messages of workspace proposals.
func (m *Model) updateProposals(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case harnessesMsg:
		if msg.list != nil {
			m.harnesses = msg.list
		}
		return nil, true
	case projectCfgMsg:
		m.setProjectCfg(msg.cfg)
		return nil, true
	case startedManyMsg:
		return tea.Batch(flash(msg.text, msg.err), m.fetchSnapshot()), true
	case startFormMsg:
		if msg.harnesses != nil {
			m.harnesses = msg.harnesses
		}
		if msg.cfg.ID != "" {
			m.setProjectCfg(msg.cfg)
		}
		m.picker = newStartPicker(msg.it, msg.harnesses, msg.cfg, m.titleOfRef(msg.it.ref), plannerBranch(msg.it))
		m.prevView, m.view = m.view, viewOptions
		return nil, true
	}
	return nil, false
}

// harnessesFor asks harness.list once a workspace proposal is in the
// inbox: its row and block name the agent's billing and model.
func (m *Model) harnessesFor() tea.Cmd {
	if m.harnessesAsked || !slices.ContainsFunc(m.inbox, isWSProposal) {
		return nil
	}
	m.harnessesAsked = true
	return func() tea.Msg {
		var list []api.HarnessInfo
		_ = m.call(api.MHarnessList, nil, &list) // without it the agent is named without billing
		return harnessesMsg{list}
	}
}

// setProjectCfg keeps a project's config (project.config) for the
// proposals of its planners.
func (m *Model) setProjectCfg(cfg api.ProjectConfig) {
	if m.projectCfgs == nil {
		m.projectCfgs = map[string]api.ProjectConfig{}
	}
	m.projectCfgs[cfg.ID] = cfg
}

// projectCfgsFor asks project.config, once per project, for a project
// with a workspace proposal that names edits or auto: whether the project
// starts agent workspaces by itself (agent_workspaces = start) tells why
// that proposal waits for the person.
func (m *Model) projectCfgsFor() tea.Cmd {
	var cmds []tea.Cmd
	for _, e := range m.inbox {
		if !isWSProposal(e) || stopRank(e.Review.Stop) < stopRank("edits") || m.cfgsAsked[e.ProjectID] {
			continue
		}
		if m.cfgsAsked == nil {
			m.cfgsAsked = map[string]bool{}
		}
		m.cfgsAsked[e.ProjectID] = true
		id := e.ProjectID
		cmds = append(cmds, func() tea.Msg {
			var cfg api.ProjectConfig
			if err := m.call(api.MProjectConfig, api.ProjectRef{Project: id}, &cfg); err != nil {
				return nil // the pane goes without the line
			}
			cfg.ID = id
			return projectCfgMsg{id: id, cfg: cfg}
		})
	}
	return tea.Batch(cmds...)
}

// stopRank orders the stops by how little they ask: Plan, Ask (also none),
// Edits, Auto.
func stopRank(stop string) int {
	switch stop {
	case "plan":
		return 0
	case "edits":
		return 2
	case "auto":
		return 3
	}
	return 1
}

// heldBack is the line under a proposal's agent when it waits because
// its stop asks less than the project's: only in a project that starts
// agent workspaces by itself.
func (m *Model) heldBack(projectID string, r *api.InboxReview) string {
	cfg, ok := m.projectCfgs[projectID]
	if !ok || cfg.AgentWorkspaces != "start" || stopRank(r.Stop) <= stopRank(cfg.DefaultStop) || stopRank(r.Stop) < stopRank("edits") {
		return ""
	}
	project := cmp.Or(cfg.DefaultStop, "ask")
	return "waits for you: " + attention.StopNames[r.Stop] + " asks less than this project’s " + attention.StopNames[project]
}

func isWSProposal(e api.InboxEntry) bool {
	return e.Review != nil && e.Review.Kind == api.ReviewWorkspaceProposed
}

// wsProposalsOf are the workspace proposals of a planner's workspace, in
// the order they arrived.
func (m *Model) wsProposalsOf(ref string) []api.InboxEntry {
	var out []api.InboxEntry
	for _, e := range m.inbox {
		if e.Workspace == ref && isWSProposal(e) {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Since < out[j].Since })
	return out
}

// plannerProposal is the planner's row in Projects turned into its
// oldest open workspace proposal, for y, m and x there. x stays with an
// approval or a pull request proposal of the workspace while one waits.
func (m *Model) plannerProposal(it item, key string) (item, bool) {
	if it.section != "board" || it.header || it.wsProposal != nil {
		return it, false
	}
	ps := m.wsProposalsOf(it.ref)
	if len(ps) == 0 || (key == "x" && (len(it.approvals) > 0 || m.proposalOf(it.ref) != nil)) {
		return it, false
	}
	it.entryID, it.wsProposal, it.since, it.proposals = ps[0].ID, ps[0].Review, ps[0].Since, len(ps)
	return it, true
}

// whichProposal names the proposal y, m and x act on from the planner's
// row: “Coupon tests” (the oldest of 2); empty on the proposal's own row.
func whichProposal(it item) string {
	if it.proposals == 0 {
		return ""
	}
	s := "“" + trunc(cmp.Or(oneLine(it.wsProposal.Title), "new workspace"), 32) + "”"
	if it.proposals > 1 {
		s += fmt.Sprintf(" (the oldest of %d)", it.proposals)
	}
	return s
}

// wsProposalKey acts on the selected workspace proposal: y starts it as
// proposed, m opens the start form, x asks for a reason and declines.
func (m *Model) wsProposalKey(key string, it item) tea.Cmd {
	if it.wsProposal.PlannerArchived {
		// Its planner's workspace is gone: decline only, and without a
		// reason, since no agent of it runs to hear one.
		if key == "x" {
			return m.startInput(inputDecline, it, "decline – its planner was archived (enter declines, esc keeps it): ")
		}
		if key == "y" || key == "m" {
			return flash(plannerArchivedText(it), true)
		}
		return nil
	}
	switch key {
	case "y":
		r := it.wsProposal
		return m.startProposal(it, r.Harness, r.Model, false, "")
	case "m":
		return m.openStartForm(it)
	case "x":
		prompt := "decline – reason for the agent (optional): "
		if which := whichProposal(it); which != "" {
			prompt = "decline " + which + " – reason for the agent (optional): "
		}
		return m.startInput(inputDecline, it, prompt)
	}
	return nil
}

// harnessInfo is harness.list's entry for a harness, if it was loaded.
func (m *Model) harnessInfo(name string) (api.HarnessInfo, bool) {
	for _, h := range m.harnesses {
		if h.Name == name {
			return h, true
		}
	}
	return api.HarnessInfo{}, false
}

// startProposal sends workspace.accept_proposal; changed: harness and
// model come from the start form and replace the proposal's; stop, when
// not empty, replaces the proposal's stop. An agent
// harness.list knows as not installed is refused here, the way the
// daemon would, with the key that helps.
func (m *Model) startProposal(it item, harness, model string, changed bool, stop string) tea.Cmd {
	r := it.wsProposal
	title := cmp.Or(r.Title, "the workspace")
	if h, ok := m.harnessInfo(harness); ok && !h.Installed {
		return flash(agentName(harness)+" is not installed – m picks another agent", true)
	}
	params := api.WorkspaceAcceptProposalParams{Proposal: r.Proposal}
	if changed {
		params.Harness, params.Model = harness, model
	}
	params.Stop = stop
	on := ""
	if harness != "" {
		on = " on " + agentName(harness)
		if name := m.modelLabel(harness, model); name != "" {
			on += " · " + name
		}
	}
	if word := stopWord(cmp.Or(stop, r.Stop)); word != "" {
		on += " · " + word
	}
	return func() tea.Msg {
		var w store.Workspace
		if err := m.call(api.MWorkspaceAcceptProposal, params, &w); err != nil {
			if ae := (*api.Error)(nil); errors.As(err, &ae) && ae.Msg != nil && ae.Msg.ID == msg.ProjectAsks {
				return flashMsg{cmp.Or(it.projectID, it.project) + " asks before edits and commands – m picks plan or ask", true}
			}
			return flashMsg{err.Error(), true}
		}
		ref := w.Ref()
		text := "started “" + trunc(title, 40) + "”" + on + " – " + ref
		if n := it.proposals - 1; n > 0 {
			text += fmt.Sprintf(" · %d more %s", n, map[bool]string{true: "proposal waits", false: "proposals wait"}[n == 1])
		}
		return createdMsg{ref: ref, text: text}
	}
}

// modelLabel names a model as its harness offers it (“Sonnet 5.5”), else
// the value without a provider.
func (m *Model) modelLabel(harness, model string) string {
	if model == "" {
		return ""
	}
	if h, ok := m.harnessInfo(harness); ok {
		for _, o := range h.Options {
			if o.Kind != attention.OptionModel {
				continue
			}
			for _, v := range o.Values {
				if v.Value == model && v.Name != "" {
					return v.Name
				}
			}
		}
	}
	if i := strings.LastIndex(model, "/"); i >= 0 {
		model = model[i+1:]
	}
	return model
}

// proposedAgent: “OpenCode · Sonnet 5.5”; the project's agent when the
// proposal names none.
func (m *Model) proposedAgent(r *api.InboxReview) string {
	if r.Harness == "" {
		if r.Model != "" {
			return "the project's agent · " + r.Model
		}
		return "the project's agent"
	}
	s := agentName(r.Harness)
	if name := m.modelLabel(r.Harness, r.Model); name != "" {
		s += " · " + name
	}
	return s
}

// proposedStop is the proposal's stop as a row names it: Plan dim,
// Edits and Auto in the warning colour like a session's stop; none for
// Ask or a stop left to the project.
func proposedStop(r *api.InboxReview) string { return stopInk(r.Stop) }

// stopInk is a stop's word, styled; "" for Ask and none.
func stopInk(stop string) string {
	switch word := stopWord(stop); {
	case word == "":
		return ""
	case stop == "plan":
		return sDim.Render(word)
	default:
		return sWarn.Render(word)
	}
}

// placeText says where the proposed workspace would work: “new branch
// from sulky/cart-rework” (the planner's branch), “direct in the project
// folder”.
func placeText(r *api.InboxReview, plannerBranch string) string {
	switch {
	case r.Place == api.PlaceDirect:
		return "direct in the project folder"
	case r.Base == api.SpawnBaseParent && plannerBranch != "":
		return "new branch from " + plannerBranch
	case r.Base == api.SpawnBaseParent:
		return "new branch from the planner's branch"
	case r.Base != "":
		return "new branch from " + r.Base
	}
	return "new branch"
}

// plannerBranch is the branch of the planner's first git repo.
func plannerBranch(it item) string {
	for _, r := range it.ws.Repos {
		if r.HasGit() && r.Branch != "" {
			return r.Branch
		}
	}
	return ""
}

// wsProposalRows is a workspace proposal in Needs you, like a pull
// request proposal's: the label, the proposed title, the project and the
// age; then what would start, and its first prompt.
func (m *Model) wsProposalRows(it item, w int) []string {
	r := it.wsProposal
	rest := ""
	if a := ago(it.since, m.now()); a != "" {
		rest += " · " + a
	}
	title, meta := entryTitle(cmp.Or(oneLine(r.Title), "new workspace"), it.projectID, rest, w-inboxLabelW-1)
	pad := strings.Repeat(" ", inboxLabelW+1)
	if r.PlannerArchived {
		// Decline only: the whole entry dim, and why.
		label := sDim.Render(cell("PROPOSED", inboxLabelW))
		note := truncate("decline only: its planner was archived", w-inboxLabelW-1)
		return []string{label + " " + sDim.Render(title+meta), pad + sDim.Render(note)}
	}
	label := sProposal.Bold(true).Render(cell("PROPOSED", inboxLabelW))
	line := sDim.Render("new workspace on " + m.proposedAgent(r))
	if st := proposedStop(r); st != "" {
		line += sDim.Render(" · ") + st
	}
	line += sDim.Render(": " + oneLine(r.Body))
	return []string{label + " " + title + sDim.Render(meta), pad + line}
}

// plannerArchivedText says why a proposal whose planner was archived
// does not start.
func plannerArchivedText(it item) string {
	return it.ref + " was archived – its proposal can only be declined (x)"
}

// wsProposalBlocks are the planner's proposals under its chips, oldest
// first. The keys stand under the one selected in Needs you; with none
// selected, the last block says where to answer them.
func (m *Model) wsProposalBlocks(it item, w int) []string {
	ps := m.wsProposalsOf(it.ref)
	var out []string
	for i, p := range ps {
		r := p.Review
		block := sProposal.Bold(true).Render(wrap("⇡ the agent proposes a new workspace: "+cmp.Or(oneLine(r.Title), "(named from its prompt)"), w)) + "\n"
		what := sDim.Render(m.proposedAgent(r))
		if h, ok := m.harnessInfo(r.Harness); ok && h.Auth == "api_key" {
			what += sDim.Render(" · ") + sWarn.Render("API key $")
		}
		if st := proposedStop(r); st != "" {
			what += sDim.Render(" · ") + st
		}
		block += truncate(what+sDim.Render(" · "+placeText(r, plannerBranch(it))), w) + "\n"
		if held := m.heldBack(p.ProjectID, r); held != "" {
			block += sDim.Render(truncate(held, w)) + "\n"
		}
		if body := oneLine(r.Body); body != "" {
			lines := strings.Split(wrap(body, w), "\n")
			if len(lines) > 4 {
				lines = lines[:4]
				lines[3] = truncate(strings.TrimRight(lines[3], " ")+" …", w)
			}
			block += sDim.Render(strings.Join(lines, "\n")) + "\n"
		}
		switch {
		case r.PlannerArchived:
			block += sDim.Render(wrap("decline only: "+it.ref+" was archived · x decline", w))
		case it.entryID == p.ID:
			block += sDim.Render(wrap("y start it · m change agent, model or mode · x decline (with a reason for the agent)", w))
		case it.section == "board" && i == 0:
			// The planner's row in Projects: the keys act on the oldest.
			keys := "y start it · m change agent, model or mode · x decline (with a reason for the agent)"
			if len(it.approvals) > 0 || m.proposalOf(it.ref) != nil {
				keys = "y start it · m change agent, model or mode · x declines it once the " + map[bool]string{true: "approval", false: "pull request proposal"}[len(it.approvals) > 0] + " is answered"
			}
			if len(ps) > 1 {
				keys += " – the oldest first"
			}
			block += sDim.Render(wrap(keys, w))
		case it.wsProposal == nil && it.section != "board" && i == len(ps)-1:
			block += sDim.Render(wrap("select it in Needs you, or the planner in Projects: y start · m change · x decline", w))
		default:
			block = strings.TrimSuffix(block, "\n")
		}
		out = append(out, block)
	}
	return out
}

// childChips: “started by Plan the cart rework” on a workspace an agent
// started; on the planner, “started 3 workspaces · 1 waiting for you”.
func (m *Model) childChips(it item) []chip {
	if by := it.ws.SpawnedByWorkspace; by != "" {
		return []chip{{text: "started by " + m.titleOfRef(by)}}
	}
	started, waits := 0, 0
	for _, r := range m.status.Rows {
		if r.Workspace.SpawnedByWorkspace != it.ref {
			continue
		}
		started++
		for _, e := range m.inbox {
			if e.Workspace == r.Workspace.Ref() {
				waits++
				break
			}
		}
	}
	if started == 0 {
		return nil
	}
	text := "started " + plural(started, "workspace")
	if waits > 0 {
		text += fmt.Sprintf(" · %d waiting for you", waits)
	}
	return []chip{{text: text}}
}

// childMark is the dim line under a workspace an agent started whose
// planner is not listed above it: the planner's title.
func (m *Model) childMark(it item, w int) []string {
	by := it.ws.SpawnedByWorkspace
	if by == "" || it.nested {
		return nil
	}
	return []string{sDim.Render(truncate("    ↳ "+m.titleOfRef(by), w))}
}

// ---- the start form (m on a proposal) ----

// startForm is the options screen for a proposal: the agent, the model
// and the mode (stop) it starts with. The proposal itself stays as it came.
type startForm struct {
	it        item
	planner   string // the planner's title
	branch    string // the planner's branch
	harnesses []api.HarnessInfo
	harness   string // what the proposal starts with (the project's when it names none)
	model     string
	stop      string // the proposal's stop ("": the project's)
	guarded   bool   // the project asks first (approvals = "ask"): no edits, no auto
}

// openStartForm loads the agents and the project's defaults, then opens
// the form.
func (m *Model) openStartForm(it item) tea.Cmd {
	return func() tea.Msg {
		var list []api.HarnessInfo
		if err := m.call(api.MHarnessList, nil, &list); err != nil {
			return flashMsg{err.Error(), true}
		}
		var cfg api.ProjectConfig
		_ = m.call(api.MProjectConfig, api.ProjectRef{Project: it.projectID}, &cfg) // without it: the proposal's own harness
		return startFormMsg{it: it, harnesses: list, cfg: cfg}
	}
}

// newStartPicker is the picker with an Agent and a Model row.
func newStartPicker(it item, list []api.HarnessInfo, cfg api.ProjectConfig, planner, branch string) *picker {
	r := it.wsProposal
	f := &startForm{it: it, planner: planner, branch: branch, harnesses: list, harness: cmp.Or(r.Harness, cfg.Harness), model: r.Model, stop: r.Stop, guarded: cfg.Approvals == "ask"}
	if r.Harness == "" && r.Model == "" {
		f.model = cfg.Model
	}
	agent := attention.SessionOption{ID: "agent", Name: "Agent", Kind: "agent", Current: f.harness}
	for _, h := range list {
		if h.Installed || h.Name == f.harness {
			agent.Values = append(agent.Values, attention.OptionValue{Value: h.Name, Name: agentName(h.Name)})
		}
	}
	if !hasValue(agent.Values, f.harness) && f.harness != "" {
		agent.Values = append(agent.Values, attention.OptionValue{Value: f.harness, Name: agentName(f.harness)})
	}
	p := &picker{ref: it.ref, start: f}
	p.rows = append(p.rows, pickRow{opt: agent, idx: valueIndex(agent.Values, f.harness)})
	p.rows[0].orig = p.rows[0].idx
	p.rows = append(p.rows, f.modelRow(f.harness), f.stopRow())
	return p
}

// modelRow lists the models harness h offered its last session, with
// “default” (the project's, else the harness's own) where a start can ask
// for it: not on the proposed agent when the proposal names a model,
// which accept_proposal keeps unless another one is given.
func (f *startForm) modelRow(h string) pickRow {
	o := attention.SessionOption{ID: "model", Name: "Model", Kind: attention.OptionModel}
	cur := ""
	if h == f.harness {
		cur = f.model
	}
	if h != f.harness || f.model == "" {
		o.Values = append(o.Values, attention.OptionValue{Value: "", Name: "default"})
	}
	for _, info := range f.harnesses {
		if info.Name != h {
			continue
		}
		for _, opt := range info.Options {
			if opt.Kind == attention.OptionModel {
				o.Values = append(o.Values, opt.Values...)
			}
		}
	}
	if !hasValue(o.Values, cur) {
		o.Values = append(o.Values, attention.OptionValue{Value: cur})
	}
	idx := valueIndex(o.Values, cur)
	return pickRow{opt: o, idx: idx, orig: idx}
}

// stopRow lists the modes the start can ask for. The row opens on the
// proposal's stop. “default” (the project's) is offered only when the
// proposal names none: accept_proposal keeps a named stop unless another
// one is given, like the model. A project that asks first offers Plan and
// Ask only; a proposal that already names edits or auto there stays
// visible as the current value, which the daemon would refuse.
func (f *startForm) stopRow() pickRow {
	o := attention.SessionOption{ID: "stop", Name: "Mode", Kind: attention.OptionMode}
	if f.stop == "" {
		o.Values = append(o.Values, attention.OptionValue{Value: "", Name: "default"})
	}
	for _, id := range stopOrder {
		if f.guarded && stopRank(id) >= stopRank("edits") && id != f.stop {
			continue
		}
		o.Values = append(o.Values, attention.OptionValue{Value: id, Name: attention.StopNames[id]})
	}
	idx := valueIndex(o.Values, f.stop)
	return pickRow{opt: o, idx: idx, orig: idx}
}

func hasValue(vs []attention.OptionValue, v string) bool {
	return slices.ContainsFunc(vs, func(x attention.OptionValue) bool { return x.Value == v })
}

// valueIndex is v's index in vs, else 0.
func valueIndex(vs []attention.OptionValue, v string) int {
	for i, x := range vs {
		if x.Value == v {
			return i
		}
	}
	return 0
}

// chosen is the agent and model the form says.
func (p *picker) chosen() (harness, model string) {
	for _, r := range p.rows {
		if len(r.opt.Values) == 0 {
			continue
		}
		switch r.opt.ID {
		case "agent":
			harness = r.opt.Values[r.idx].Value
		case "model":
			model = r.opt.Values[r.idx].Value
		}
	}
	return harness, model
}

// chosenStop is the mode the form says; "" is default.
func (p *picker) chosenStop() string {
	for _, r := range p.rows {
		if r.opt.ID == "stop" && len(r.opt.Values) > 0 {
			return r.opt.Values[r.idx].Value
		}
	}
	return ""
}

// startKey moves through the start form; another agent lists its models.
func (m *Model) startKey(key string) {
	p := m.picker
	if len(p.rows) == 0 || p.rows[p.cur].opt.ID != "agent" {
		return
	}
	if key == "l" || key == "right" || key == "h" || key == "left" {
		h, _ := p.chosen()
		p.rows[1] = p.start.modelRow(h)
	}
}

// applyStart starts the proposal with what the form says.
func (m *Model) applyStart() tea.Cmd {
	p := m.picker
	f := p.start
	m.view, m.picker = m.prevView, nil
	h, model := p.chosen()
	stop := p.chosenStop()
	if stop == f.stop {
		stop = "" // as proposed: the daemon keeps its own
	}
	return m.startProposal(f.it, h, model, h != f.harness || model != f.model, stop)
}

// startFormView is the start form: what starts where, the agent and the
// model, and that the proposal stays as it came.
func (m *Model) startFormView() string {
	p := m.picker
	f := p.start
	r := f.it.wsProposal
	var b strings.Builder
	b.WriteString(sAccent.Render(truncate("Start workspace · "+cmp.Or(oneLine(r.Title), "new workspace"), m.width)) + "\n")
	by := "proposed by " + f.planner + " · " + placeText(r, f.branch)
	if f.it.proposals > 1 {
		by += fmt.Sprintf(" · the oldest of %d proposals", f.it.proposals)
	}
	b.WriteString(sDim.Render(truncate(by, m.width)) + "\n")
	h, _ := p.chosen()
	if info, ok := m.harnessInfo(h); ok {
		meta := sDim.Render(strings.TrimSpace(info.Name + " " + info.Version))
		switch {
		case !info.Installed:
			meta += sDim.Render(" · ") + sErr.Render("not installed")
		case info.Auth == "api_key":
			meta += sDim.Render(" · ") + sWarn.Render("API key $")
		}
		b.WriteString(truncate(meta, m.width))
	}
	b.WriteString("\n\n")
	labelW := 0
	for _, r := range p.rows {
		labelW = max(labelW, lipgloss.Width(r.opt.Name))
	}
	for i, r := range p.rows {
		b.WriteString(truncate(pickLine(r, i == p.cur, labelW, r.opt.ID == "agent"), m.width) + "\n")
	}
	if f.guarded {
		b.WriteString(sDim.Render(truncate("this project asks first: edits and auto are not offered", m.width)) + "\n")
	}
	b.WriteString("\n" + sDim.Render(wrap("the proposal stays as it came: what you change here applies to this start only", m.width)) + "\n")
	return b.String()
}
