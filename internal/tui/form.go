package tui

import (
	"cmp"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// newForm is N: a new workspace in one small form – the project, the
// place (a new branch, an existing one, the project folder directly) and
// the prompt. The daemon names the workspace from the prompt unless the
// person types a name for a new branch (ctrl+r).
type newForm struct {
	projects []string
	pi       int
	place    string // api.PlaceNew, PlaceBranch, PlaceDirect
	noGit    bool   // the project has no git repo: always direct
	// noCommits: a repo of the project has no commit yet, so only a direct
	// workspace works until the first commit.
	noCommits bool
	base      string // the default branch new branches start from

	// The existing branches (place branch): filtered by what is typed,
	// newest first; picking: the filter has the keys, else the prompt.
	branches []workspace.Branch
	filter   textinput.Model
	bsel     int
	picking  bool
	chosen   *workspace.Branch

	// name is the person's own short name of a new branch ("": the prompt
	// names it). Once set the prompt no longer changes it. naming: the field
	// has the keys. taken: the name is held by an active workspace, and this
	// is the free name the daemon suggests.
	name   string
	naming bool
	taken  string

	preview  []string            // what the dry run says, in words
	holder   *store.BranchHolder // the dry run: a workspace that has the branch (place branch)
	portSize int                 // ports per workspace ([daemon] port_block)

	loaded     bool   // the project's config and branches are in
	branchErr  string // why the branches could not be listed
	submitting bool   // create was sent: enter waits for its answer

	// The project field's stops (projects, sidebar groups, the marked
	// projects) and the one it is on; many: the projects of a group or the
	// marked ones when it is on one of those (formmany.go), manyRes their
	// dry run.
	opts    []formOpt
	oi      int
	many    []string
	manyRes *api.WorkspaceCreateManyResult
}

// formPlaceholder is what the empty prompt line says: enter alone makes the
// workspace (board 907).
const formPlaceholder = "say what to do, or enter to start without a prompt"

// placeOrder is what tab cycles through.
var placeOrder = []string{api.PlaceNew, api.PlaceBranch, api.PlaceDirect}

type formConfigMsg struct {
	project   string
	cfg       api.ProjectConfig
	branches  []workspace.Branch
	branchErr string
	portSize  int
	noCommits bool // a repo of the project has no commit yet
}

type formPreviewMsg struct {
	gen    int
	lines  []string
	holder *store.BranchHolder
	taken  string // the dry run refused the name; this is the free one
	many   *api.WorkspaceCreateManyResult
}

// formFailedMsg: create failed; the form stays open with the prompt.
// taken: the name was held by an active workspace; the free one.
type formFailedMsg struct{ err, taken string }

type formTickMsg struct{ gen int }

func (f *newForm) project() string { return f.projects[f.pi] }

// openForm starts N in the selection's project.
func (m *Model) openForm(projectID string) tea.Cmd {
	f := &newForm{place: api.PlaceNew}
	for _, p := range m.status.Projects {
		f.projects = append(f.projects, p.ID)
		if p.ID == projectID {
			f.pi = len(f.projects) - 1
		}
	}
	if len(f.projects) == 0 {
		return flash("no project yet – sulky project add", true)
	}
	f.opts = m.formOpts(nil)
	f.oi = slices.Index(f.projects, f.projects[f.pi])
	f.filter = newInput()
	f.filter.Prompt = ""
	f.filter.CharLimit = 200
	m.form = f
	m.mode, m.inputTarget = inputNewForm, item{projectID: f.project()}
	m.clearAttachments()
	m.attaching, m.composeNote = false, ""
	m.ta.Reset()
	m.resizeComposer()
	return tea.Batch(m.ta.Focus(), m.loadFormConfig())
}

// loadFormConfig reads the project's branching, its git repos and their
// branches, then asks for the preview.
func (m *Model) loadFormConfig() tea.Cmd {
	project := m.form.project()
	return func() tea.Msg {
		msg := formConfigMsg{project: project, portSize: 10}
		_ = m.call(api.MProjectConfig, api.ProjectRef{Project: project}, &msg.cfg)
		var d api.DaemonConfig
		if m.call(api.MConfigDaemon, nil, &d) == nil && d.PortBlock > 0 {
			msg.portSize = d.PortBlock
		}
		if !msg.cfg.NoGit {
			var b api.ProjectBranchesResult
			if err := m.call(api.MProjectBranches, api.ProjectBranchesParams{Project: project, Limit: 100}, &b); err != nil {
				msg.branchErr = err.Error()
			} else {
				msg.branches, msg.branchErr = mergeBranches(b.Repos)
				for _, r := range b.Repos {
					msg.noCommits = msg.noCommits || r.NoCommits
				}
			}
		}
		return msg
	}
}

// mergeBranches puts the branches of every repo in one list, newest
// first: a branch is where any repo has it checked out. A repo that
// could not be listed is named in the error.
func mergeBranches(repos []api.RepoBranches) ([]workspace.Branch, string) {
	var out []workspace.Branch
	at := map[string]int{}
	var errs []string
	for _, r := range repos {
		if r.Error != "" {
			errs = append(errs, r.Repo+": "+r.Error)
			continue
		}
		for _, b := range r.Branches {
			i, ok := at[b.Name]
			switch {
			case !ok:
				at[b.Name] = len(out)
				out = append(out, b)
			case out[i].CheckedOut == nil && b.CheckedOut != nil:
				out[i].CheckedOut = b.CheckedOut
			}
			if ok && b.CommittedAt > out[i].CommittedAt {
				out[i].CommittedAt = b.CommittedAt
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CommittedAt > out[j].CommittedAt })
	return out, strings.Join(errs, "; ")
}

func (m *Model) applyFormConfig(msg formConfigMsg) tea.Cmd {
	f := m.form
	if f == nil || f.many != nil || f.project() != msg.project {
		return nil
	}
	f.noGit, f.branches, f.portSize, f.base = msg.cfg.NoGit, msg.branches, msg.portSize, ""
	f.noCommits = msg.noCommits
	f.loaded, f.branchErr = true, msg.branchErr
	for _, r := range msg.cfg.Repos {
		if r.DefaultBranch != "" {
			f.base = r.DefaultBranch
			break
		}
	}
	for _, b := range f.branches {
		if b.Default && f.base == "" {
			f.base = b.Name
		}
	}
	f.chosen, f.picking = nil, false
	switch {
	case f.noGit, f.noCommits:
		f.place = api.PlaceDirect
	case msg.cfg.Branching == "pick":
		f.place = api.PlaceBranch
		f.picking = true
	case msg.cfg.Branching == api.PlaceDirect:
		f.place = api.PlaceDirect
	default:
		f.place = api.PlaceNew
	}
	m.focusForm()
	return m.formPreview()
}

// focusForm gives the keys to the name field while one is edited, to the
// branch filter while a branch is picked, else to the prompt.
func (m *Model) focusForm() {
	if m.form.naming {
		m.ta.Blur()
		m.form.filter.Blur()
		return
	}
	if m.form.picking {
		m.ta.Blur()
		m.form.filter.Focus()
		return
	}
	m.form.filter.Blur()
	m.ta.Focus()
}

// visibleBranches are the branches the filter lets through.
func (f *newForm) visibleBranches() []workspace.Branch {
	q := strings.ToLower(strings.TrimSpace(f.filter.Value()))
	var out []workspace.Branch
	for _, b := range f.branches {
		if q == "" || strings.Contains(strings.ToLower(b.Name), q) {
			out = append(out, b)
		}
	}
	return out
}

// goesTo is the workspace that has the chosen branch checked out (in any
// repo, as the list or the dry run says): enter selects it instead of
// making a second one.
func (f *newForm) goesTo() *store.BranchHolder {
	if f.place != api.PlaceBranch || f.chosen == nil {
		return nil
	}
	for _, h := range []*store.BranchHolder{f.chosen.CheckedOut, f.holder} {
		if h != nil && h.Workspace != "" && !h.Main {
			return h
		}
	}
	return nil
}

// formPreview asks the daemon what the form would create (a dry run).
func (m *Model) formPreview() tea.Cmd {
	f := m.form
	if f == nil {
		return nil
	}
	if f.many != nil {
		return m.manyPreview()
	}
	m.formGen++
	gen, q, prompt := m.formGen, m.formParams(), strings.TrimSpace(m.ta.Value())
	shares := m.sharers(f.project(), "")
	portSize := f.portSize
	f.holder = nil
	if f.place == api.PlaceBranch && f.chosen == nil {
		return func() tea.Msg { return formPreviewMsg{gen: gen} }
	}
	if h := f.goesTo(); h != nil {
		title := m.titleOfRef(h.Workspace)
		return func() tea.Msg {
			return formPreviewMsg{gen: gen, lines: []string{"open in " + title + " – enter goes there"}, holder: h}
		}
	}
	// Nothing typed (no prompt, no name, no file): the dry run goes without
	// either, so the daemon answers with the word it would take.
	nothing := prompt == "" && q.Name == "" && len(m.attachments) == 0
	look := previewLook{named: prompt != "" || q.Name != "", mine: q.Name != "", naming: f.naming, auto: nothing}
	titles := map[string]string{}
	for _, r := range m.status.Rows {
		titles[r.Workspace.Ref()] = wsTitle(r.Workspace)
	}
	return func() tea.Msg {
		q.DryRun, q.Prompt = true, prompt
		if prompt == "" && !nothing {
			q.Prompt = "new workspace" // a file or a name stands in for the prompt
		}
		var w store.Workspace
		if err := m.call(api.MWorkspaceCreate, q, &w); err != nil {
			if _, free := nameTaken(err); free != "" {
				return formPreviewMsg{gen: gen, taken: free}
			}
			return formPreviewMsg{gen: gen, lines: []string{"! " + err.Error()}}
		}
		for _, r := range w.Repos {
			if h := r.CheckedOut; h != nil && h.Workspace != "" && !h.Main {
				return formPreviewMsg{gen: gen, lines: []string{"open in " + cmp.Or(titles[h.Workspace], h.Title, h.Workspace) + " – enter goes there"}, holder: h}
			}
		}
		return formPreviewMsg{gen: gen, lines: previewLines(w, q.Place, look, portSize, shares)}
	}
}

// previewLook is what the form holds that changes how the dry run reads.
type previewLook struct {
	named  bool // the branch name is known: the prompt has words, or the person gave a name
	mine   bool // the person's own name, not the prompt's
	naming bool // the name field shows the branch: the line leaves it out
	auto   bool // nothing typed: the daemon's word, renamed from the first prompt
}

// nameTaken reads the daemon's refusal of a name an active workspace
// holds: the name and the next free one ("" when err is another error).
func nameTaken(err error) (name, free string) {
	var ae *api.Error
	if errors.As(err, &ae) && ae.Msg != nil && ae.Msg.ID == msg.WorkspaceNameTaken {
		return ae.Msg.Args["name"], ae.Msg.Args["suggestion"]
	}
	return "", ""
}

// previewLines put the dry run in words.
func previewLines(w store.Workspace, place string, look previewLook, portSize int, shares []string) []string {
	var parts []string
	ports := ""
	if w.PortBase > 0 {
		ports = fmt.Sprintf("ports %d–%d", w.PortBase, w.PortBase+max(1, portSize)-1)
	}
	if w.Kind == store.KindDirect || place == api.PlaceDirect {
		where := "works in " + w.Path
		for _, r := range w.Repos {
			if r.IsGit && r.Branch != "" {
				where += " on " + r.Branch
				break
			}
		}
		parts = append(parts, where, "no setup, no copy_files")
		if ports != "" {
			parts = append(parts, "own "+ports)
		}
		lines := []string{strings.Join(parts, " · ")}
		if len(shares) > 0 {
			also := " · both diffs show its changes"
			if len(shares) > 1 {
				also = " · every diff shows the others' changes"
			}
			lines = append(lines, "shares the folder with "+strings.Join(shares, ", ")+also)
		}
		return lines
	}
	for _, r := range w.Repos {
		if !r.IsWorktree {
			continue
		}
		branch := r.Branch
		if !look.named && !look.auto && place != api.PlaceBranch {
			branch = "sulky/<from the prompt>"
		}
		source := ""
		switch {
		case look.mine:
			source = "your name"
		case look.named:
			source = "from the prompt"
		case look.auto && place == api.PlaceNew:
			source = "renamed from your first prompt"
		}
		switch {
		case r.CheckedOut != nil:
			parts = append(parts, "branch "+r.Branch+" is checked out in "+cmp.Or(r.CheckedOut.Title, r.CheckedOut.Workspace, r.CheckedOut.Path))
		case place == api.PlaceBranch:
			parts = append(parts, "works on "+branch)
		case r.Reused:
			parts = append(parts, "continues "+branch)
			if !look.naming && source != "" && !look.auto {
				parts = append(parts, source)
			}
		case look.naming:
			// the name field above shows the branch
		default:
			parts = append(parts, "branch "+branch)
			if source != "" {
				parts = append(parts, source)
			}
		}
		break
	}
	if w.State == store.WSSettingUp {
		parts = append(parts, "setup runs")
	}
	if ports != "" {
		parts = append(parts, ports)
	}
	return []string{strings.Join(parts, " · ")}
}

// sharers are the titles of the workspaces whose agent works in the
// project folder now (main and direct ones), but for ref.
func (m *Model) sharers(projectID, ref string) []string {
	var out []string
	for _, r := range m.status.Rows {
		w := r.Workspace
		if w.ProjectID != projectID || w.Ref() == ref || (w.Kind != store.KindMain && w.Kind != store.KindDirect) {
			continue
		}
		if r.Session != nil && r.Session.EndedAt == 0 {
			out = append(out, wsTitle(w))
		}
	}
	return out
}

// formParams is workspace.create for what the form holds.
func (m *Model) formParams() api.WorkspaceCreateParams {
	f := m.form
	q := api.WorkspaceCreateParams{Project: f.project(), Place: f.place}
	if f.place == api.PlaceBranch && f.chosen != nil {
		q.Branch = f.chosen.Name // a remote's: the daemon makes the local branch tracking it
	}
	if f.place == api.PlaceNew {
		q.Name = f.name
	}
	return q
}

// formKey handles a key while N is open.
func (m *Model) formKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	f := m.form
	key := k.String()
	if f.naming {
		return m.nameKey(k)
	}
	switch key {
	case "ctrl+r":
		if f.place != api.PlaceNew || f.picking {
			return m, m.formNote("ctrl+r names a new branch: tab to that place first")
		}
		f.naming = true
		m.focusForm()
		return m, m.formPreview()
	case "esc":
		if f.place == api.PlaceBranch && f.chosen != nil && !f.picking {
			f.chosen, f.picking = nil, true // back to the list
			m.focusForm()
			return m, m.formPreview()
		}
		m.closeForm()
		return m, nil
	case "tab":
		if f.many != nil {
			return m, m.formNote("the place is fixed with several projects: a new branch from each default branch")
		}
		if f.noGit || f.noCommits {
			text := "project " + f.project() + " has no git repo: its workspaces work in the folder directly"
			if !f.noGit {
				text = "project " + f.project() + " has no commits yet: direct until its first commit"
			}
			return m, m.formNote(text)
		}
		i := 0
		for j, p := range placeOrder {
			if p == f.place {
				i = j
			}
		}
		f.place = placeOrder[(i+1)%len(placeOrder)]
		f.chosen, f.picking, f.taken = nil, f.place == api.PlaceBranch, ""
		f.filter.SetValue("")
		f.bsel = 0
		m.focusForm()
		return m, m.formPreview()
	case "left", "right":
		if (f.picking || strings.TrimSpace(m.ta.Value()) == "") && len(f.opts) > 1 {
			return m, m.stepTarget(map[string]int{"left": -1, "right": 1}[key])
		}
	case "ctrl+o":
		if f.many != nil {
			return m, m.formNote("a file can be attached in one project only")
		}
		m.attaching = true
		m.ta.Blur()
		m.input.Prompt = "attach file: "
		m.input.SetWidth(max(10, m.width-16))
		m.input.SetValue("")
		return m, m.input.Focus()
	case "ctrl+x":
		if len(m.attachments) > 0 {
			m.clearAttachments()
			return m, nil
		}
	}
	if f.picking {
		vis := f.visibleBranches()
		switch key {
		case "up", "ctrl+p":
			f.bsel = max(0, f.bsel-1)
			return m, nil
		case "down", "ctrl+n":
			f.bsel = min(max(0, len(vis)-1), f.bsel+1)
			return m, nil
		case "enter":
			if len(vis) == 0 {
				return m, nil
			}
			b := vis[min(f.bsel, len(vis)-1)]
			switch {
			case b.CheckedOut != nil && b.CheckedOut.Main:
				f.place, f.chosen = api.PlaceDirect, nil // the folder's own branch: work there directly
			case b.CheckedOut != nil && b.CheckedOut.Workspace == "":
				return m, flash("branch "+b.Name+" is checked out in "+b.CheckedOut.Path+", outside sulky", true)
			default:
				f.chosen = &b
			}
			f.picking = false
			m.focusForm()
			return m, m.formPreview()
		}
		var cmd tea.Cmd
		f.filter, cmd = f.filter.Update(k)
		f.bsel = min(f.bsel, max(0, len(f.visibleBranches())-1))
		return m, cmd
	}
	if key == "enter" {
		return m, m.submitForm()
	}
	m.ta.SetHeight(composerMaxLines)
	var cmd tea.Cmd
	m.ta, cmd = m.ta.Update(k)
	m.resizeComposer()
	return m, tea.Batch(cmd, m.formEdited())
}

// takenNote says enter did not create: the name is held by an active
// workspace.
func (m *Model) takenNote() tea.Cmd {
	return m.formNote("sulky/" + m.form.name + " is taken by an active workspace – ctrl+r, then tab uses " + m.form.taken)
}

// formEdited asks for a new dry run once the person paused typing.
func (m *Model) formEdited() tea.Cmd {
	m.formGen++
	gen := m.formGen
	return m.after(400*time.Millisecond, func(time.Time) tea.Msg { return formTickMsg{gen} })
}

// formNote says why a key did nothing: dim, without the green mark, since
// that is no success.
func (m *Model) formNote(text string) tea.Cmd {
	m.flash, m.flashErr, m.flashBusy, m.flashAt = text, false, true, m.now()
	at := m.flashAt
	return m.after(flashTTL, func(time.Time) tea.Msg { return flashExpireMsg{at} })
}

// branchName is what a typed new-branch name keeps of s: lower case, space
// and / become -, other characters outside [a-z0-9._-] are dropped, it
// starts with a letter or digit and is at most 63 long: ids.ValidSlug's
// rule, which the daemon checks.
func branchName(s string) string {
	var b strings.Builder
	for _, c := range strings.ToLower(s) {
		switch {
		case c == ' ' || c == '/':
			c = '-'
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '.', c == '_', c == '-':
		default:
			continue
		}
		if b.Len() == 0 && !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9') {
			continue
		}
		if b.Len() < 63 {
			b.WriteRune(c)
		}
	}
	return b.String()
}

// nameEdited puts text into the name field, cleaned as it goes in.
func (m *Model) nameEdited(name string) tea.Cmd {
	f := m.form
	f.name, f.taken = name, ""
	return m.formEdited()
}

// nameKey handles a key while the name field has the keys: typing, tab
// (takes the free name when this one is taken), enter (back to the prompt,
// the name stays) and esc (back to the prompt, which names it again).
func (m *Model) nameKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	f := m.form
	switch key := k.String(); key {
	case "esc":
		f.name, f.taken, f.naming = "", "", false
		m.focusForm()
		return m, m.formPreview()
	case "enter":
		f.naming = false
		m.focusForm()
		return m, m.formPreview()
	case "tab":
		if f.taken == "" {
			return m, nil
		}
		f.name, f.taken = f.taken, ""
		return m, m.formPreview()
	case "backspace":
		if r := []rune(f.name); len(r) > 0 {
			return m, m.nameEdited(string(r[:len(r)-1]))
		}
	default:
		if k.Text != "" {
			return m, m.nameEdited(branchName(f.name + k.Text))
		}
	}
	return m, nil
}

func (m *Model) closeForm() {
	m.form = nil
	m.ta.Placeholder = ""
	m.closeInput()
}

// submitForm creates the workspace with the prompt (the daemon starts the
// agent once it is ready), or goes to the workspace that has the chosen
// branch and sends the prompt there.
func (m *Model) submitForm() tea.Cmd {
	f := m.form
	if f.submitting {
		return nil
	}
	if f.many != nil {
		return m.submitMany()
	}
	text := strings.TrimSpace(m.ta.Value())
	paths := m.attachments
	d := draft{text: text, paths: paths, plan: m.attPlan}
	atts, _ := m.sendAttachments(d)
	// Files that upload need the workspace, so they go after it exists
	// (uploads_first.go): the composer opens on it with the prompt.
	uploads := m.remote() && slices.ContainsFunc(d.plan, func(r remoteAtt) bool { return r.up != nil && r.up.running() })
	if h := f.goesTo(); h != nil {
		m.closeForm()
		m.selectRef = h.Workspace
		m.view = viewOverview
		m.rebuild()
		it, ok := m.selected()
		cmds := []tea.Cmd{m.afterSelection()}
		switch {
		case uploads:
			m.firstPrompt = &firstPrompt{ref: h.Workspace, d: d, text: "uploading to " + m.titleOfRef(h.Workspace) + " first"}
			cmds = append(cmds, m.openFirstPrompt())
		case ok && it.ref == h.Workspace && (text != "" || len(atts) > 0):
			cmds = append(cmds, m.send(it, d))
		}
		return tea.Batch(cmds...)
	}
	if f.place == api.PlaceBranch && f.chosen == nil {
		return flash("pick a branch first (enter in the list), or tab to another place", true)
	}
	nothing := text == "" && len(atts) == 0
	if f.taken != "" && f.place == api.PlaceNew && f.name != "" {
		return m.takenNote()
	}
	q := m.formParams()
	if uploads {
		f.submitting = true
		return m.createForUploads(q, d)
	}
	q.Prompt, q.Attachments = text, atts
	f.submitting = true // the form stays until the daemon answers
	return func() tea.Msg {
		var w store.Workspace
		if err := m.call(api.MWorkspaceCreate, q, &w); err != nil {
			_, free := nameTaken(err)
			return formFailedMsg{err.Error(), free}
		}
		if nothing {
			// No agent yet: the first message sent from its pane starts it.
			msg := "created " + w.Ref()
			if w.State == store.WSSettingUp {
				msg += ", setup is running"
			}
			return createdMsg{w.Ref(), msg + " – your first message starts the agent"}
		}
		msg := "workspace " + w.Ref() + " created"
		if w.State == store.WSSettingUp {
			msg += ", setup is running – the agent starts after it"
		}
		return createdMsg{w.Ref(), msg}
	}
}

// formView is N in the footer: project, place, what will happen, then the
// composer.
func (m *Model) formView() string {
	f := m.form
	w := m.width
	var lines []string
	proj := sDim.Render("project") + "  " + sBold.Render("‹ "+f.targetField()+" ›")
	if note := f.targetNote(!f.picking && strings.TrimSpace(m.ta.Value()) != ""); note != "" {
		proj += sDim.Render("   " + note)
	}
	lines = append(lines, proj)
	if f.many != nil {
		m.ta.Placeholder = "" // several projects still need a prompt or a name
		return m.formViewMany(lines)
	}
	m.ta.Placeholder = formPlaceholder
	var place string
	switch f.place {
	case api.PlaceNew:
		place = "new branch from " + cmp.Or(f.base, "the default branch")
	case api.PlaceBranch:
		place = "existing branch"
		if f.chosen != nil {
			place += " " + f.chosen.Name
		}
	default:
		place = "direct in the project folder"
	}
	pl := sDim.Render("place  ") + "  " + sBold.Render("‹ "+place+" ›")
	if f.noGit {
		pl += sDim.Render("   no git repo: always direct")
	} else if f.noCommits {
		pl += sDim.Render("   no commits yet: direct until the first commit")
	} else {
		pl += sDim.Render("   tab: new branch · existing branch · direct")
	}
	lines = append(lines, pl)
	indent := strings.Repeat(" ", 10)
	if f.picking {
		lines = append(lines, indent+sDim.Render("filter ")+f.filter.View()+sDim.Render("   newest first"))
		vis := f.visibleBranches()
		start := 0
		if f.bsel >= 6 {
			start = f.bsel - 5
		}
		for i := start; i < len(vis) && i < start+6; i++ {
			b := vis[i]
			note := branchNote(b, m)
			if i == f.bsel {
				lines = append(lines, sSel.Render(padRight(ansi.Strip(truncate("        › "+cell(b.Name, 20)+note, w)), w)))
			} else {
				lines = append(lines, indent+cell(b.Name, 20)+sDim.Render(note))
			}
		}
		if f.branchErr != "" {
			lines = append(lines, indent+sErr.Render(truncate("! could not list the branches: "+f.branchErr, w-len(indent))))
		}
		if len(vis) == 0 {
			note := "loading branches…"
			switch {
			case len(f.branches) > 0:
				note = "no branch matches"
			case f.loaded && f.branchErr == "":
				note = "no branches"
			case f.loaded:
				note = ""
			}
			if note != "" {
				lines = append(lines, indent+sDim.Render(note))
			}
		}
	}
	custom := f.place == api.PlaceNew && !f.picking && (f.naming || f.name != "")
	switch {
	case custom && f.naming:
		row := sDim.Render("branch   sulky/") + sBold.Render(f.name) + "█"
		if f.taken != "" {
			row += "   taken by an active workspace" + sDim.Render(" · tab uses "+f.taken)
		} else {
			row += sDim.Render("   your name · also the folder · empty follows the prompt")
		}
		lines = append(lines, row)
		if f.taken != "" {
			lines = append(lines, indent+sDim.Render("enter waits until the name is free"))
		}
	case custom && f.taken != "":
		lines = append(lines, indent+sDim.Render("branch sulky/"+f.name+" · your name · ")+"taken by an active workspace"+sDim.Render(" · ctrl+r name"))
	}
	for _, p := range f.preview {
		if strings.HasPrefix(p, "! ") {
			lines = append(lines, indent+sErr.Render(p))
			continue
		}
		lines = append(lines, indent+sDim.Render(p))
	}
	switch {
	case len(m.attachments) > 0 && m.remote():
		lines = append(lines, m.remoteAttachmentNotes()...)
	case len(m.attachments) > 0:
		var names []string
		for _, a := range m.attachments {
			names = append(names, filepath.Base(a))
		}
		lines = append(lines, sDim.Render("attached "+strings.Join(names, ", ")+"  ctrl+x removes them"))
	}
	if m.flash != "" { // why enter did nothing, why create failed
		lines = append(lines, m.flashText())
	}
	label := "new workspace in " + f.project()
	keys := []string{hint(scopeForm, "enter"), hint(scopeForm, "alt+enter")}
	empty := strings.TrimSpace(m.ta.Value()) == "" && len(m.attachments) == 0
	if empty {
		keys[0] = hint(scopeForm, "enter", "start now") // nothing typed: enter makes the workspace at once
	}
	switch {
	case f.naming:
		label = "branch name"
		keys = []string{"enter back to the prompt", "esc the prompt’s name again"}
		if f.taken != "" {
			keys = []string{"tab " + f.taken, "enter back to the prompt", "esc the prompt’s name"}
		}
	case f.picking:
		keys = []string{hint(scopeForm, "up"), hint(scopeForm, "enter", "use it")}
	case f.goesTo() != nil:
		label = "go to " + m.titleOfRef(f.goesTo().Workspace)
		keys = []string{hint(scopeForm, "enter", "goes there")}
	}
	if !f.naming {
		keys = append(keys, hint(scopeForm, "tab"))
		if f.place == api.PlaceNew && !f.picking && f.goesTo() == nil && !empty {
			keys = append(keys, hint(scopeForm, "ctrl+r"))
		}
		keys = append(keys, hint(scopeForm, "esc"))
	}
	lines = append(lines, composerRule(label, "", strings.Join(keys, " · "), w))
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(truncate(l, w) + "\n")
	}
	b.WriteString(m.ta.View())
	if m.attaching {
		b.WriteString("\n" + m.input.View())
	}
	return b.String()
}

// branchNote says what choosing a branch does: its age and remote, or
// where it is checked out.
func branchNote(b workspace.Branch, m *Model) string {
	if h := b.CheckedOut; h != nil {
		switch {
		case h.Main:
			return "→ direct"
		case h.Workspace != "":
			return "open in " + m.titleOfRef(h.Workspace) + " → enter goes there"
		}
		return "checked out outside sulky"
	}
	parts := []string{}
	if a := ago(b.CommittedAt, m.now()); a != "" {
		parts = append(parts, a)
	}
	if b.Remote != "" {
		parts = append(parts, b.Remote)
	}
	return strings.Join(parts, " · ")
}

// composerRule: the label, the context of the session it writes to (when
// there is one), a rule and the keys on one line. The rule gives way
// first: when it would be shorter than minRule, the context is dropped
// and the line is label, rule and keys as before.
func composerRule(label, context, hint string, w int) string {
	const minRule = 3
	l := sAccent.Render(label)
	h := sDim.Render(hint)
	rule := func(n int) string { return lipgloss.NewStyle().Foreground(cBorder).Render(strings.Repeat("─", n)) }
	if context != "" {
		c := sDim.Render(context)
		if fill := w - lipgloss.Width(l) - lipgloss.Width(c) - lipgloss.Width(h) - 4; fill >= minRule {
			return l + " " + c + "  " + rule(fill) + " " + h
		}
	}
	fill := w - lipgloss.Width(l) - lipgloss.Width(h) - 2
	return truncate(l+" "+rule(max(1, fill))+" "+h, w)
}

// titleOfRef is the title of the workspace ref, or the ref.
func (m *Model) titleOfRef(ref string) string {
	for _, r := range m.status.Rows {
		if r.Workspace.Ref() == ref {
			return wsTitle(r.Workspace)
		}
	}
	return ref
}

// sharerNames names the workspaces that work in the same folder. The
// folder's own workspace is named by its agent: "shares folder with your
// folder" would say the folder shares itself.
func (m *Model) sharerNames(refs []string) []string {
	names := make([]string, 0, len(refs))
	for _, ref := range refs {
		name := m.titleOfRef(ref)
		for _, r := range m.status.Rows {
			if r.Workspace.Ref() == ref && r.Workspace.Kind == store.KindMain && oneLine(r.Workspace.Title) == "" {
				name = folderTitle + "'s agent"
			}
		}
		names = append(names, name)
	}
	return names
}
