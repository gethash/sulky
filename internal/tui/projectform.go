package tui

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
)

// The project's options (m on a project's line in Projects): the keys of
// [project.<id>] the TUI can set, one row each, written with
// project.update the way `sulky project set` writes them. Today that is
// agent_workspaces and max_agent_workspaces.

// projectForm is the picker's project: its config as the form opened.
type projectForm struct {
	cfg api.ProjectConfig
}

type projectFormMsg struct{ cfg api.ProjectConfig }

// agentWorkspacesValues are what start_workspace can do, in the order
// ←/→ cycles them.
var agentWorkspacesValues = []attention.OptionValue{{Value: "propose"}, {Value: "start"}, {Value: "off"}}

// maxAgentWorkspacesValues are the limits ←/→ cycles, then "" (0, no
// limit, so the row shows its name). A limit set by hand to another
// number joins them (maxAgentWorkspacesRow).
var maxAgentWorkspacesValues = []int{1, 2, 3, 4, 5, 10}

// maxAgentWorkspacesRow is the row of max_agent_workspaces, at the
// project's limit.
func maxAgentWorkspacesRow(n int) pickRow {
	nums := slices.Clone(maxAgentWorkspacesValues)
	if n > 0 && !slices.Contains(nums, n) {
		nums = append(nums, n)
		slices.Sort(nums)
	}
	o := attention.SessionOption{ID: "max_agent_workspaces", Name: "Workspace limit"}
	for _, x := range nums {
		o.Values = append(o.Values, attention.OptionValue{Value: strconv.Itoa(x)})
	}
	o.Values = append(o.Values, attention.OptionValue{Value: "", Name: "no limit"})
	idx := len(o.Values) - 1
	if n > 0 {
		idx = valueIndex(o.Values, strconv.Itoa(n))
	}
	return pickRow{opt: o, idx: idx, orig: idx}
}

// maxAgentWorkspacesHint is one line on what the limit does under the
// agent_workspaces value the form shows.
func maxAgentWorkspacesHint(v, agentWorkspaces string) string {
	if agentWorkspaces != "start" {
		return "counts under start only: with " + agentWorkspaces + " no agent starts a workspace itself"
	}
	if v == "" {
		return "an agent starts as many workspaces at once as it likes"
	}
	return "an agent starts at most " + v + " at once; the next waits in Review until one is archived or you start it"
}

// openProjectForm loads the project's config, then opens its options.
func (m *Model) openProjectForm(project string) tea.Cmd {
	return func() tea.Msg {
		var cfg api.ProjectConfig
		if err := m.call(api.MProjectConfig, api.ProjectRef{Project: project}, &cfg); err != nil {
			return flashMsg{err.Error(), true}
		}
		cfg.ID = cmp.Or(cfg.ID, project)
		return projectFormMsg{cfg}
	}
}

// updateProject handles the messages of the project's options.
func (m *Model) updateProject(msg tea.Msg) (tea.Cmd, bool) {
	if msg, ok := msg.(projectFormMsg); ok {
		m.picker = newProjectPicker(msg.cfg)
		m.prevView, m.view = m.view, viewOptions
		return nil, true
	}
	return nil, false
}

// newProjectPicker is the picker with the project's rows.
func newProjectPicker(cfg api.ProjectConfig) *picker {
	o := attention.SessionOption{ID: "agent_workspaces", Name: "Agent workspaces", Values: agentWorkspacesValues}
	// A daemon before agent_workspaces sends none: the default.
	idx := valueIndex(o.Values, cmp.Or(cfg.AgentWorkspaces, "propose"))
	// A daemon before max_agent_workspaces sends 0: it has no limit.
	return &picker{ref: "#" + cfg.ID, project: &projectForm{cfg: cfg},
		rows: []pickRow{{opt: o, idx: idx, orig: idx}, maxAgentWorkspacesRow(cfg.MaxAgentWorkspaces)}}
}

// agentWorkspacesHint is one line on what a value does; warn: it does
// less than its name says in this project. With approvals = "ask" a
// harness that runs MCP tools unasked (ask_skips_mcp) still proposes, so
// start is allowed but said to be partial.
func agentWorkspacesHint(v string, cfg api.ProjectConfig) (text string, warn bool) {
	switch v {
	case "start":
		if cfg.Approvals == "ask" {
			return "starts at once – but with approvals = \"ask\", an agent whose tools run without asking (OpenCode) still proposes", true
		}
		return "an agent starts its workspaces at once, on the agent and model it picks", false
	case "off":
		return "agents get no tools to start workspaces or to prompt the ones they started", false
	}
	return "a workspace an agent proposes waits in Review until you start it (y) or decline it (x)", false
}

// applyProject writes the changed rows with one project.update; a change
// the daemon wants confirmed is asked for first, like `project set --yes`.
func (m *Model) applyProject() tea.Cmd {
	p := m.picker
	cfg := p.project.cfg
	m.view, m.picker = m.prevView, nil
	params := api.ProjectUpdateParams{Project: cfg.ID}
	var changed []string
	for _, r := range p.rows {
		if r.idx == r.orig {
			continue
		}
		v := r.opt.Values[r.idx].Value
		switch r.opt.ID {
		case "agent_workspaces":
			params.AgentWorkspaces = &v
		case "max_agent_workspaces":
			n, _ := strconv.Atoi(cmp.Or(v, "0"))
			v = strconv.Itoa(n)
			params.MaxAgentWorkspaces = &n
		}
		changed = append(changed, r.opt.ID+" = "+v)
	}
	if len(changed) == 0 {
		return flash("nothing changed", false)
	}
	var send func(confirm bool) tea.Cmd
	send = func(confirm bool) tea.Cmd {
		params.Confirm = confirm
		return func() tea.Msg {
			var pc api.ProjectConfig
			err := m.call(api.MProjectUpdate, params, &pc)
			if why, ok := isConfirm(err); ok && !confirm {
				return confirmMsg{label: why + " – go ahead?", verb: "save", fn: func() tea.Cmd { return send(true) }}
			}
			if err != nil {
				return flashMsg{err.Error(), true}
			}
			text := cfg.ID + ": " + strings.Join(changed, ", ")
			if pc.AgentWorkspaces == "start" && pc.Approvals == "ask" {
				text += " – an agent whose tools run without asking still proposes"
			}
			if pc.Note != "" {
				text += " – " + pc.Note
			}
			return flashMsg{text, false}
		}
	}
	return send(false)
}

// projectFormView is the project's options: a row per key, the chosen
// value's hint under it, and where it is written.
func (m *Model) projectFormView() string {
	p := m.picker
	cfg := p.project.cfg
	var b strings.Builder
	b.WriteString(sAccent.Render(truncate("Project options · "+cmp.Or(cfg.Name, cfg.ID), m.width)) + "\n")
	var meta []string
	if cfg.Harness != "" {
		meta = append(meta, "agent "+agentName(cfg.Harness))
	}
	if cfg.Approvals == "ask" {
		meta = append(meta, "approvals = \"ask\"")
	}
	// The daemon archives landed workspaces by itself only when asked to;
	// the key is edited like the project's others (sulky project set).
	if a := cfg.ArchiveLanded; a != "" && a != "never" {
		meta = append(meta, "archive_landed = \""+a+"\"")
	}
	b.WriteString(sDim.Render(truncate(strings.Join(meta, " · "), m.width)) + "\n\n")
	labelW := 0
	for _, r := range p.rows {
		labelW = max(labelW, lipgloss.Width(r.opt.Name))
	}
	agentWorkspaces := p.rows[0].opt.Values[p.rows[0].idx].Value
	for i, r := range p.rows {
		b.WriteString(truncate(pickLine(r, i == p.cur, labelW, false), m.width) + "\n")
		if r.opt.ID == "max_agent_workspaces" {
			text := maxAgentWorkspacesHint(r.opt.Values[r.idx].Value, agentWorkspaces)
			for _, l := range strings.Split(wrap(text, max(10, m.width-4)), "\n") {
				b.WriteString("    " + sDim.Render(strings.TrimRight(l, " ")) + "\n")
			}
			continue
		}
		if r.opt.ID != "agent_workspaces" {
			continue
		}
		text, warn := agentWorkspacesHint(r.opt.Values[r.idx].Value, cfg)
		style := sDim
		if warn {
			style = sWarn
		}
		for _, l := range strings.Split(wrap(text, max(10, m.width-4)), "\n") {
			b.WriteString("    " + style.Render(strings.TrimRight(l, " ")) + "\n")
		}
		switch {
		case cfg.NoGit:
			b.WriteString("    " + sDim.Render(truncate("no git repo: the project's agents get none of sulky's tools", m.width-4)) + "\n")
		case !cfg.SulkyTools && cfg.AgentPRs != "": // a daemon before sulky's tools sends neither
			b.WriteString("    " + sDim.Render(truncate("sulky_tools = false: the project's agents get none of sulky's tools", m.width-4)) + "\n")
		}
	}
	b.WriteString("\n" + sDim.Render(wrap("enter writes config.toml as sulky project set does, its comments kept", m.width)) + "\n")
	return b.String()
}
