package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/msg"
)

// N in several projects: the form's project field also walks the sidebar
// groups after the projects, or takes the projects marked with M. The
// place is then fixed (a new branch from each default branch), one dry run
// of workspace.create_many says per project what would start, and enter
// starts the ready ones with one status line per project.

type optKind int

const (
	optProject optKind = iota
	optGroup
	optMarked
)

// formOpt is one stop of the project field: a project, a sidebar group or
// the marked projects.
type formOpt struct {
	kind     optKind
	name     string   // the project's id, the group's name
	projects []string // a group's or the marked projects, in order
}

// formOpts are the project field's stops: the marked projects first when
// there are any, then the projects, then the groups, all in the order of
// Projects.
func (m *Model) formOpts(marked []string) []formOpt {
	var opts []formOpt
	if len(marked) > 0 {
		opts = append(opts, formOpt{kind: optMarked, projects: marked})
	}
	for _, p := range m.status.Projects {
		opts = append(opts, formOpt{kind: optProject, name: p.ID})
	}
	_, groups := m.sidebar()
	for _, g := range groups {
		o := formOpt{kind: optGroup, name: g.name}
		for _, p := range g.projects {
			o.projects = append(o.projects, p.ID)
		}
		if len(o.projects) > 0 {
			opts = append(opts, o)
		}
	}
	return opts
}

// openFormMany is N with project lines marked: the form opens on them.
func (m *Model) openFormMany(ids []string) tea.Cmd {
	cmd := m.openForm(ids[0])
	f := m.form
	if f == nil {
		return cmd
	}
	f.opts, f.oi = m.formOpts(ids), 0
	f.many = ids
	f.place, f.loaded = api.PlaceNew, true
	return tea.Batch(cmd, m.loadManyInfo(), m.formPreview())
}

// loadManyInfo loads what the rows of the dry run name: each target
// project's agent and the agents' billing.
func (m *Model) loadManyInfo() tea.Cmd {
	f := m.form
	if f == nil || f.many == nil {
		return nil
	}
	var cmds []tea.Cmd
	for _, id := range f.many {
		if _, ok := m.projectCfgs[id]; ok || m.cfgsAsked[id] {
			continue
		}
		if m.cfgsAsked == nil {
			m.cfgsAsked = map[string]bool{}
		}
		m.cfgsAsked[id] = true
		id := id
		cmds = append(cmds, func() tea.Msg {
			var cfg api.ProjectConfig
			if err := m.call(api.MProjectConfig, api.ProjectRef{Project: id}, &cfg); err != nil {
				return nil // the row goes without its agent
			}
			cfg.ID = id
			return projectCfgMsg{id: id, cfg: cfg}
		})
	}
	if !m.harnessesAsked {
		m.harnessesAsked = true
		cmds = append(cmds, func() tea.Msg {
			var list []api.HarnessInfo
			_ = m.call(api.MHarnessList, nil, &list)
			return harnessesMsg{list}
		})
	}
	return tea.Batch(cmds...)
}

// stepTarget moves the project field d stops.
func (m *Model) stepTarget(d int) tea.Cmd {
	f := m.form
	f.oi = (f.oi + d + len(f.opts)) % len(f.opts)
	o := f.opts[f.oi]
	f.branches, f.chosen, f.taken, f.picking = nil, nil, "", false
	f.manyRes, f.preview, f.holder = nil, nil, nil
	if o.kind == optProject {
		f.many = nil
		f.pi = slices.Index(f.projects, o.name)
		m.inputTarget = item{projectID: f.project()}
		f.loaded = false
		return m.loadFormConfig()
	}
	f.many = o.projects
	f.place, f.loaded, f.noGit, f.noCommits = api.PlaceNew, true, false, false
	f.filter.SetValue("")
	m.inputTarget = item{projectID: o.projects[0]}
	m.focusForm()
	return tea.Batch(m.loadManyInfo(), m.formPreview())
}

// targetField is the project field's value: “docs”, “group sites (3)”,
// “blog, website”.
func (f *newForm) targetField() string {
	if f.many == nil {
		return f.project()
	}
	if o := f.opts[f.oi]; o.kind == optGroup {
		return fmt.Sprintf("group %s (%d)", o.name, len(o.projects))
	}
	return strings.Join(f.many, ", ")
}

// targetNote follows the field: what the several projects are, or how to
// reach them.
func (f *newForm) targetNote(typing bool) string {
	var groups []string
	for _, o := range f.opts {
		if o.kind == optGroup {
			groups = append(groups, fmt.Sprintf("%s (%d)", o.name, len(o.projects)))
		}
	}
	switch {
	case f.many != nil && f.opts[f.oi].kind == optGroup:
		return strings.Join(f.many, ", ") + " · " + f.walkWords()
	case f.many != nil:
		return fmt.Sprintf("%d marked · %s", len(f.many), f.walkWords())
	case len(groups) > 0 && !typing:
		return "← → projects, then groups: " + strings.Join(groups, " · ")
	case len(f.opts) > 1 && !typing:
		return "← → projects"
	}
	return ""
}

func (f *newForm) walkWords() string {
	for _, o := range f.opts {
		if o.kind == optGroup {
			return "← → projects, then groups"
		}
	}
	return "← → projects"
}

// manyParams is workspace.create_many for what the form holds.
func (m *Model) manyParams(dry bool) api.WorkspaceCreateManyParams {
	f := m.form
	q := api.WorkspaceCreateManyParams{Name: f.name, Prompt: cmp.Or(strings.TrimSpace(m.ta.Value()), "new workspace"), DryRun: dry}
	if o := f.opts[f.oi]; o.kind == optGroup {
		q.Group = o.name
	} else {
		q.Projects = f.many
	}
	return q
}

// manyPreview is the dry run of the several projects.
func (m *Model) manyPreview() tea.Cmd {
	m.formGen++
	gen, q := m.formGen, m.manyParams(true)
	return func() tea.Msg {
		var res api.WorkspaceCreateManyResult
		if err := m.call(api.MWorkspaceCreateMany, q, &res); err != nil {
			return formPreviewMsg{gen: gen, lines: []string{"! " + err.Error()}}
		}
		return formPreviewMsg{gen: gen, many: &res}
	}
}

// manyState is one dry-run item as the form shows it.
type manyState struct {
	mark   string // ✓ ready, ! skipped for its name, ✕ skipped
	status string // right of the row
	note   string // under it, for a project that is skipped
	ready  bool
	why    string // the status line's reason after enter: “name taken – next free: x”
}

func manyStateOf(it api.WorkspaceCreateManyItem) manyState {
	if it.Error == "" {
		base := ""
		if it.Workspace != nil {
			for _, r := range it.Workspace.Repos {
				if r.Base != "" {
					base = r.Base
					break
				}
			}
		}
		status := "ready"
		if base != "" {
			status += " · from " + base
		}
		return manyState{mark: "✓", status: status, ready: true}
	}
	if e := it.ErrorMsg; e != nil {
		switch e.ID {
		case msg.WorkspaceNameTaken:
			free := e.Args["suggestion"]
			s := manyState{mark: "!", status: "name taken · skipped", why: "name taken"}
			s.note = "taken by an active workspace"
			if free != "" {
				s.note += " – next free name here: " + free
				s.why += " – next free: " + free
			}
			return s
		case msg.RepoNoCommits:
			return manyState{mark: "✕", status: "no commits yet · skipped", note: "has no commits yet – make a first commit, or start a direct workspace", why: "no commits yet"}
		}
	}
	return manyState{mark: "✕", status: "skipped", note: it.Error, why: it.Error}
}

// agentOf is the agent a project starts with, in parts: “Codex ·
// gpt-5.5”, its stop word when it is not Ask, and whether it bills per
// key.
func (m *Model) agentOf(id string) (agent, stop string, key bool) {
	cfg, ok := m.projectCfgs[id]
	if !ok || cfg.Harness == "" {
		return "", "", false
	}
	agent = agentName(cfg.Harness)
	if name := m.modelLabel(cfg.Harness, cfg.Model); name != "" {
		agent += " · " + name
	}
	h, known := m.harnessInfo(cfg.Harness)
	return agent, stopWord(cfg.DefaultStop), known && h.Auth == "api_key"
}

// manyRows are the dry run's rows under the place: a line per project,
// and under a skipped one why.
func (m *Model) manyRows(w int) []string {
	f := m.form
	if f.manyRes == nil {
		return []string{sDim.Render("          checking the projects…")}
	}
	items := f.manyRes.Items
	nameW, agentW := 0, 0
	texts := make([]string, len(items))
	for i, it := range items {
		nameW = max(nameW, len([]rune(it.Project)))
		a, st, key := m.agentOf(it.Project)
		parts := []string{}
		if a != "" {
			parts = append(parts, a)
		}
		if st != "" {
			parts = append(parts, st)
		}
		if key {
			parts = append(parts, "API key $")
		}
		texts[i] = strings.Join(parts, " · ")
		agentW = max(agentW, len([]rune(texts[i])))
	}
	var out []string
	for _, it := range items {
		s := manyStateOf(it)
		glyph := sOK.Render(s.mark)
		switch s.mark {
		case "!":
			glyph = sWarn.Render(s.mark)
		case "✕":
			glyph = sErr.Render(s.mark)
		}
		a, st, key := m.agentOf(it.Project)
		what := ""
		if a != "" {
			what = sDim.Render(a)
		}
		if st != "" {
			what += sDim.Render(" · ") + stopInk(cmp.Or(m.projectCfgs[it.Project].DefaultStop, "ask"))
		}
		if key {
			what += sDim.Render(" · ") + sWarn.Render("API key $")
		}
		status := sDim.Render(s.status)
		if !s.ready {
			status = sWarn.Render(s.status)
			if s.mark == "✕" {
				status = sErr.Render(s.status)
			}
		}
		line := "  " + glyph + " " + cell(it.Project, nameW) + "  " + padRight(what, agentW) + "   " + status
		out = append(out, truncate(line, w))
		if s.note != "" {
			out = append(out, sDim.Render(truncate(strings.Repeat(" ", 6)+" "+s.note, w)))
		}
	}
	return out
}

// manyReady are the projects the dry run says would start.
func (f *newForm) manyReady() []string {
	var out []string
	if f.manyRes == nil {
		return out
	}
	for _, it := range f.manyRes.Items {
		if manyStateOf(it).ready {
			out = append(out, it.Project)
		}
	}
	return out
}

// manyBranch is the branch line: the name every project is asked for.
func (m *Model) manyBranch() string {
	f := m.form
	prompt := strings.TrimSpace(m.ta.Value()) != ""
	name, source := "", ""
	switch {
	case f.name != "":
		name, source = f.name, "your name"
	case prompt && f.manyRes != nil && f.manyRes.Name != "":
		name, source = f.manyRes.Name, "from the prompt"
	default:
		return "branch sulky/<from the prompt> · the same name in each · ctrl+r name"
	}
	branch := "sulky/" + name
	if f.manyRes != nil {
		for _, it := range f.manyRes.Items {
			if it.Workspace == nil {
				continue
			}
			for _, r := range it.Workspace.Repos {
				if r.Branch != "" {
					branch = r.Branch
					break
				}
			}
			break
		}
	}
	return "branch " + branch + " · " + source + " · the same name in each · ctrl+r name"
}

// submitMany starts the projects the dry run called ready, one
// workspace.create_many.
func (m *Model) submitMany() tea.Cmd {
	f := m.form
	if strings.TrimSpace(m.ta.Value()) == "" {
		return flash("write the first prompt: it names the workspaces and starts the agents", true)
	}
	if f.manyRes == nil {
		return m.formNote("checking the projects – enter in a moment")
	}
	ready := f.manyReady()
	if len(ready) == 0 {
		return m.formNote("no project is ready: ctrl+r names the branch again, esc cancels")
	}
	q := m.manyParams(false)
	q.Group, q.Projects = "", ready
	all := f.manyRes.Items
	f.submitting = true // the form stays until the daemon answers
	return func() tea.Msg {
		var res api.WorkspaceCreateManyResult
		if err := m.call(api.MWorkspaceCreateMany, q, &res); err != nil {
			return formFailedMsg{err: err.Error()}
		}
		return m.startedManyForm(res, all)
	}
}

// startedFormMsg is what enter in the several-projects form came to.
type startedFormMsg struct {
	text string
	err  bool
}

// startedManyForm is one status line per project, the started ones (✓)
// first, then ! with why one did not (the dry run already said it for a
// skipped one). When every project started it is one line.
func (m *Model) startedManyForm(res api.WorkspaceCreateManyResult, all []api.WorkspaceCreateManyItem) startedFormMsg {
	started := map[string]api.WorkspaceCreateManyItem{}
	for _, it := range res.Items {
		started[it.Project] = it
	}
	var lines, failed, names []string
	bad := false
	quoted := "“" + res.Name + "”"
	for _, d := range all {
		it, sent := started[d.Project]
		switch {
		case sent && it.Done:
			names = append(names, d.Project)
			a, st, _ := m.agentOf(d.Project)
			what := strings.Join(slices.DeleteFunc([]string{a, st}, func(s string) bool { return s == "" }), " · ")
			line := "✓ started " + quoted + " in " + d.Project
			if what != "" {
				line += " – " + what
			}
			lines = append(lines, line)
		case sent:
			bad = true
			failed = append(failed, "! "+d.Project+": "+cmp.Or(manyStateOf(it).why, it.Error)+" – not started")
		default:
			bad = true
			failed = append(failed, "! "+d.Project+": "+manyStateOf(d).why+" – not started")
		}
	}
	if !bad {
		return startedFormMsg{text: "started " + quoted + " in " + strings.Join(names, ", ")}
	}
	return startedFormMsg{text: strings.Join(append(lines, failed...), "\n"), err: true}
}

// flashLines renders a status text of several lines, each starting with
// its mark (“✓ ” or “! ”), in the colour of its mark.
func flashLines(text string) string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		switch {
		case strings.HasPrefix(l, "! "):
			out = append(out, sErr.Render(l))
		case strings.HasPrefix(l, "✓ "):
			out = append(out, sOK.Render(l))
		default:
			out = append(out, sDim.Render(l))
		}
	}
	return strings.Join(out, "\n")
}

// formViewMany is the rest of the form below the project field when it
// holds several projects: the fixed place, the shared branch name, a row
// per project from the dry run, then the composer.
func (m *Model) formViewMany(lines []string) string {
	f := m.form
	w := m.width
	indent := strings.Repeat(" ", 10)
	lines = append(lines, sDim.Render("place  ")+"  "+sBold.Render("new branch from each default branch")+sDim.Render("   fixed with several projects"))
	if f.naming {
		lines = append(lines, sDim.Render("branch   sulky/")+sBold.Render(f.name)+"█"+sDim.Render("   your name · also the folder · empty follows the prompt"))
	} else {
		lines = append(lines, indent+sDim.Render(m.manyBranch()))
	}
	lines = append(lines, m.manyRows(w)...)
	if m.flash != "" { // why enter did nothing
		lines = append(lines, m.flashText())
	}
	label := fmt.Sprintf("new workspace in %d projects", len(f.many))
	keys := []string{hint(scopeForm, "enter", "start"), hint(scopeForm, "alt+enter"), hint(scopeForm, "ctrl+r"), hint(scopeForm, "esc")}
	if n := len(f.manyReady()); f.manyRes != nil {
		keys[0] = hint(scopeForm, "enter", "start", "in", fmt.Sprint(n))
		if n == 0 {
			keys[0] = hint(scopeForm, "enter", "waits", "–", "none", "ready")
		}
	}
	if f.naming {
		label = "branch name"
		keys = []string{"enter back to the prompt", "esc the prompt’s name again"}
	}
	lines = append(lines, composerRule(label, "", strings.Join(keys, " · "), w))
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(truncate(l, w) + "\n")
	}
	b.WriteString(m.ta.View())
	return b.String()
}
