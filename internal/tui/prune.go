package tui

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/gethash/sulky/internal/api"
)

// The Prune screen (W in the Inbox and the Git view): workspace.prune as a
// report that archives nothing until the person confirms, and, off by
// default, the purge of the histories of archives that are old enough. The
// report is the app's sheet: the same table and the same words for why a
// workspace stays.

// pruneAges are the ages a and b cycle through, in days.
var pruneAges = []int{1, 7, 14, 30, 90}

const (
	pruneAgeDefault = 2 // 14d: prune's
	purgeAgeDefault = 3 // 30d: the purge section's own
)

func ageWord(i int) string { return fmt.Sprintf("%dd", pruneAges[i]) }

// pruneState is the screen. Every change of an age or of stop asks for a
// new report; gen drops the answer of one overtaken by the next.
type pruneState struct {
	project  string // "": every project
	age      int    // index into pruneAges
	stop     bool
	purge    bool
	purgeAge int
	gen      int
	report   *api.WorkspacePruneResult // nil while it is read
	// archives are the ones older than purgeAge when the report was made
	// and before the cutoff in ms: what y purges is exactly this list, so an
	// archive made later (by this very prune too) never goes with it.
	// listed is false for a daemon that cannot list them.
	archives []api.PurgeItem
	before   int64
	listed   bool
	refusal  string
}

// pruneReportMsg is the answer to one report.
type pruneReportMsg struct {
	gen      int
	report   *api.WorkspacePruneResult
	archives []api.PurgeItem
	before   int64
	listed   bool
	err      error
}

// pruneDoneMsg is what confirming came to.
type pruneDoneMsg struct {
	purged []string // ids of the archives that went
	text   string
	err    bool
}

// openPrune opens the screen over the Inbox or the Git view. Narrowed in
// Git, it prunes and purges that project only.
func (m *Model) openPrune() tea.Cmd {
	p := &pruneState{age: pruneAgeDefault, purgeAge: purgeAgeDefault, stop: true}
	if m.view == viewGit {
		p.project = m.scope
	}
	m.prune = p
	m.prevView, m.view = m.view, viewPrune
	return m.loadPrune()
}

// loadPrune reads the report for the screen's choices: workspace.prune
// without apply, and the archives older than the purge age, listed by
// workspace.purge without confirm. The cutoff is fixed here.
func (m *Model) loadPrune() tea.Cmd {
	p := m.prune
	p.gen++
	p.report, p.archives, p.listed, p.refusal = nil, nil, false, ""
	gen, project := p.gen, p.project
	pp := api.WorkspacePruneParams{OlderThan: ageWord(p.age), Stop: p.stop, Project: project}
	before := m.now().Add(-time.Duration(pruneAges[p.purgeAge]) * 24 * time.Hour).UnixMilli()
	return func() tea.Msg {
		var rep api.WorkspacePruneResult
		if err := m.call(api.MWorkspacePrune, pp, &rep); err != nil {
			return pruneReportMsg{gen: gen, err: err}
		}
		out := pruneReportMsg{gen: gen, report: &rep, before: before}
		var pr api.WorkspacePurgeResult
		if m.call(api.MWorkspacePurge, api.WorkspacePurgeParams{ArchivedBefore: before, Project: project}, &pr) == nil {
			out.archives, out.listed = pr.Items, true
		}
		return out
	}
}

func (m *Model) updatePrune(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case pruneReportMsg:
		p := m.prune
		if p == nil || msg.gen != p.gen {
			return nil, true
		}
		if msg.err != nil {
			p.refusal = msg.err.Error()
			return nil, true
		}
		p.report, p.archives, p.before, p.listed = msg.report, msg.archives, msg.before, msg.listed
		return nil, true
	case pruneDoneMsg:
		m.closePrune()
		reload := m.forgetArchives(msg.purged...)
		m.rebuild()
		return tea.Batch(reload, m.fetchSnapshot(), m.enterView(), flash(msg.text, msg.err)), true
	}
	return nil, false
}

func (m *Model) closePrune() {
	m.view, m.prune = m.prevView, nil
}

// pruneKey takes the keys while the screen is up. a, s and b each ask for
// a new report; u only shows or hides the purge section, whose list is
// read with every report.
func (m *Model) pruneKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	p := m.prune
	switch k.String() {
	case "esc", "q":
		m.closePrune()
	case "a":
		p.age = (p.age + 1) % len(pruneAges)
		return m, m.loadPrune()
	case "s":
		p.stop = !p.stop
		return m, m.loadPrune()
	case "u":
		p.purge = !p.purge
	case "b":
		if p.purge {
			p.purgeAge = (p.purgeAge + 1) % len(pruneAges)
			return m, m.loadPrune()
		}
	case "enter":
		return m, m.askPrune()
	}
	return m, nil
}

// prunable are the report's workspaces nothing keeps.
func (p *pruneState) prunable() int {
	n := 0
	if p.report != nil {
		for _, it := range p.report.Items {
			if it.Keep == "" {
				n++
			}
		}
	}
	return n
}

// prunableRefs are the refs of the rows the question counts: the apply
// is bound to them, so a workspace that became prunable after the report
// was shown (or a row shown as kept) is not archived, nor its agent
// stopped.
func (p *pruneState) prunableRefs() []string {
	var refs []string
	if p.report != nil {
		for _, it := range p.report.Items {
			if it.Keep == "" {
				refs = append(refs, it.Workspace)
			}
		}
	}
	return refs
}

// purging are the archives y purges: the section's list when it is on.
func (p *pruneState) purging() []api.PurgeItem {
	if !p.purge || !p.listed {
		return nil
	}
	return p.archives
}

// askPrune is enter: a line in the foot for each step, then one question.
// With archives to purge only y confirms, as for D; a prune alone takes
// enter too.
func (m *Model) askPrune() tea.Cmd {
	p := m.prune
	n, purging := p.prunable(), p.purging()
	if p.report == nil || (n == 0 && len(purging) == 0) {
		return nil
	}
	var lines, steps []string
	pp := api.WorkspacePruneParams{OlderThan: ageWord(p.age), Stop: p.stop, Project: p.project, Apply: true, Only: p.prunableRefs()}
	if n > 0 {
		lines = append(lines, sAccent.Render(fmt.Sprintf("archive %d %s?", n, pluralWord(n, "workspace")))+sDim.Render(" landed branches are deleted; restore brings a workspace back"))
		steps = append(steps, fmt.Sprintf("prune %d", n))
	}
	if len(purging) > 0 {
		k := len(purging)
		lines = append(lines,
			sAccent.Render(fmt.Sprintf("purge history for %d %s?", k, pluralWord(k, "archive")))+sDim.Render(" their sessions, turn history and snapshots go for good"),
			sDim.Render("  branches and their commits stay"))
		steps = append(steps, fmt.Sprintf("purge %d", k))
	}
	question := strings.Join(steps, " and ") + "?"
	run := m.applyPrune(pp, n > 0, slices.Clone(purging))
	cmd := m.confirmBlock(lines, question, func() tea.Cmd { return run })
	if len(purging) > 0 {
		verbs := "purge"
		if n > 0 {
			verbs = "prune and purge"
		}
		m.confirmYesOnly = true
		m.confirmFoot = sBold.Render("y "+verbs) + sDim.Render("   esc cancel · enter does not confirm a purge")
	} else {
		m.confirmFoot = sBold.Render("y prune") + sDim.Render("   esc cancel")
	}
	return cmd
}

// applyPrune runs the confirmed steps: workspace.prune with apply, bound
// to the shown report's refs (pp.Only), then the listed archives one call
// each, so one that fails is named and stays
// archived while the others go. A prune that fails as a whole stops
// before anything is purged.
func (m *Model) applyPrune(pp api.WorkspacePruneParams, doPrune bool, archives []api.PurgeItem) tea.Cmd {
	return func() tea.Msg {
		var parts []string
		failed := false
		if doPrune {
			var res api.WorkspacePruneResult
			if err := m.call(api.MWorkspacePrune, pp, &res); err != nil {
				return pruneDoneMsg{text: "prune failed: " + err.Error(), err: true}
			}
			done := 0
			var bad []string
			for _, it := range res.Items {
				switch {
				case it.Done:
					done++
				case it.Error != "":
					bad = append(bad, it.Workspace+": "+it.Error)
				}
			}
			text := fmt.Sprintf("pruned: %d archived", done)
			if len(bad) > 0 {
				failed = true
				text += " · not archived: " + strings.Join(bad, "; ")
			}
			parts = append(parts, text)
		}
		var purged, bad []string
		for _, a := range archives {
			var res api.WorkspacePurgeResult
			if err := m.call(api.MWorkspacePurge, api.WorkspacePurgeParams{Workspace: a.ID, Confirm: true}, &res); err != nil {
				bad = append(bad, purgeTitle(a)+": "+err.Error())
				continue
			}
			purged = append(purged, a.ID)
		}
		switch {
		case len(purged) > 0 && len(bad) == 0:
			parts = append(parts, fmt.Sprintf("purged history for %d %s", len(purged), pluralWord(len(purged), "archive")))
		case len(purged) > 0:
			parts = append(parts, fmt.Sprintf("purged %d %s", len(purged), map[bool]string{true: "history", false: "histories"}[len(purged) == 1]))
		}
		if len(bad) > 0 {
			failed = true
			parts = append(parts, "not purged: "+strings.Join(bad, "; "))
		}
		return pruneDoneMsg{purged: purged, text: strings.Join(parts, " · "), err: failed}
	}
}

func purgeTitle(a api.PurgeItem) string {
	if t := oneLine(a.Title); t != "" {
		return t
	}
	return a.Workspace
}

// ---- drawing ----

func (m *Model) pruneHead() string {
	p := m.prune
	stop := "off"
	if p.stop {
		stop = "on"
	}
	line := sAccent.Render("Prune") + "  older than " + sBold.Render("‹ "+ageWord(p.age)+" ›") + "  ·  stop agents that wait for you: " + sBold.Render(stop)
	return truncate(line+sDim.Render("   nothing changes until you confirm"), m.width)
}

// pruneFoot is the footer: what enter does, then the screen's keys.
func (m *Model) pruneFoot() string {
	p := m.prune
	var what []string
	if n := p.prunable(); n > 0 {
		what = append(what, fmt.Sprintf("prune %d", n))
	}
	if k := len(p.purging()); k > 0 {
		what = append(what, fmt.Sprintf("purge %d", k))
	}
	keys := []string{"a", "s", "u"}
	if p.purge {
		keys = append(keys, "b")
	}
	keys = append(keys, "esc")
	left := sDim.Render(hints(scopePrune, keys...))
	if len(what) > 0 && p.report != nil {
		left = sBold.Render(hint(scopePrune, "enter", strings.Join(what, " · "))) + sDim.Render("   ") + left
	}
	return m.withUsage(left)
}

// pruneView is the screen's body, h lines high: the head, the report,
// then the purge section. Past what fits, the rows and the archives are
// cut with a count; the counts in the foot stay whole.
func (m *Model) pruneView(h int) string {
	p := m.prune
	w := m.width
	lines := []string{m.pruneHead(), rule(w)}
	avail := h - len(lines)

	top := m.pruneTable()
	orphans := m.pruneOrphans()
	purge := m.purgeSection()
	topFull := len(top) + len(orphans)
	purgeFull := len(purge)
	purgeMin := min(purgeFull, 2+2) // blank, the checkbox, and a line or two of the list
	budget := max(purgeMin, avail-topFull)
	budget = min(budget, purgeFull)
	topBudget := max(0, avail-budget)

	if rows := top[1:]; len(top) > 1 {
		if room := topBudget - len(orphans) - 1; len(rows) > room {
			show := min(len(rows), max(1, room-1)) // at least one row, and the count
			if show < len(rows) {
				top = append(top[:1+show], sDim.Render(fmt.Sprintf("… and %d more", len(rows)-show)))
			}
		}
	}
	lines = append(lines, top...)
	lines = append(lines, orphans...)
	if p.report != nil || p.refusal != "" {
		lines = append(lines, m.purgeLinesFit(purge, budget)...)
	} else {
		lines = append(lines, purge[:min(len(purge), 2)]...)
	}
	return strings.Join(lines, "\n")
}

// purgeLinesFit cuts the section's list to budget lines: its first two
// lines (the blank and the checkbox) and last (what a purge removes) stay.
func (m *Model) purgeLinesFit(section []string, budget int) []string {
	if len(section) <= budget || len(section) <= 4 {
		return section
	}
	head, list, tail := section[:2], section[2:len(section)-1], section[len(section)-1:]
	room := max(2, budget-len(head)-len(tail))
	if len(list) > room {
		list = append(slices.Clone(list[:room-1]), sDim.Render(fmt.Sprintf("  … and %d more", len(list)-(room-1))))
	}
	return append(append(slices.Clone(head), list...), tail...)
}

// pruneTable is the report: its head and a row per workspace, or the
// words that say why there is none.
func (m *Model) pruneTable() []string {
	p := m.prune
	switch {
	case p.refusal != "":
		return []string{sErr.Render("! " + truncate(p.refusal, m.width-2))}
	case p.report == nil:
		return []string{sDim.Render("reading the report…")}
	case len(p.report.Items) == 0:
		return []string{sDim.Render("Nothing to prune: no workspace has landed or stayed unused that long.")}
	}
	items := p.report.Items
	wsW, reasonW, branchW, resultW := lipgloss.Width("WORKSPACE"), lipgloss.Width("REASON"), lipgloss.Width("BRANCH"), lipgloss.Width("RESULT")
	words := make([]string, len(items))
	for i, it := range items {
		words[i] = pruneReason(it)
		wsW = max(wsW, lipgloss.Width(it.Workspace))
		reasonW = max(reasonW, lipgloss.Width(words[i]))
		if it.Keep == "" {
			branchW = max(branchW, lipgloss.Width("landed – deleted"))
		}
		resultW = max(resultW, lipgloss.Width(pruneResult(it)))
	}
	wsW = min(wsW+3, max(12, m.width/3))
	branchW += 2
	// The reason gives way first on a narrow screen.
	reasonW = max(12, min(reasonW+2, m.width-wsW-branchW-resultW))
	out := []string{truncate(sDim.Render(cell("WORKSPACE", wsW)+cell("REASON", reasonW)+cell("BRANCH", branchW)+"RESULT"), m.width)}
	for i, it := range items {
		kept := it.Keep != ""
		branch := ""
		if !kept {
			branch = "landed – deleted"
		}
		ws, why, br, res := cell(it.Workspace, wsW), cell(words[i], reasonW), cell(branch, branchW), pruneResult(it)
		switch {
		case kept:
			out = append(out, truncate(sDim.Render(ws+why+br+res), m.width))
		case it.Error != "":
			out = append(out, truncate(sBold.Render(ws)+why+br+sErr.Render(res), m.width))
		default:
			out = append(out, truncate(sBold.Render(ws)+why+br+res, m.width))
		}
	}
	return out
}

// pruneOrphans is the folders without a workspace: listed, never deleted.
func (m *Model) pruneOrphans() []string {
	p := m.prune
	if p.report == nil || len(p.report.Orphans) == 0 {
		return nil
	}
	home, _ := os.UserHomeDir()
	var dirs []string
	for _, o := range p.report.Orphans {
		if home != "" && strings.HasPrefix(o, home+"/") {
			o = "~" + strings.TrimPrefix(o, home)
		}
		dirs = append(dirs, o)
	}
	return []string{sDim.Render(truncate("orphaned folders (never deleted): "+strings.Join(dirs, ", "), m.width))}
}

// purgeSection is the checkbox and, with it on, the archives it purges.
func (m *Model) purgeSection() []string {
	p := m.prune
	age := sBold.Render("‹ " + ageWord(p.purgeAge) + " ›")
	k := len(p.archives)
	count := plural(k, "archive")
	if !p.purge {
		off := "u turns it on"
		switch {
		case p.report == nil:
		case !p.listed:
		case k == 0:
			off += " · no archive that old"
		default:
			off += " · " + count + " that old"
		}
		line := sDim.Render("[ ] also purge histories archived more than ‹ "+ageWord(p.purgeAge)+" › ago") + sDim.Render("   "+off)
		return []string{"", truncate(line, m.width)}
	}
	head := sAccent.Render("[x] ") + "also purge histories archived more than " + age + " ago"
	switch {
	case p.report == nil:
		return []string{"", truncate(head, m.width)}
	case !p.listed:
		return []string{"", truncate(head+": "+sDim.Render("the daemon cannot list archives"), m.width)}
	case k == 0:
		return []string{"", truncate(head+": "+sDim.Render("no archive that old"), m.width)}
	}
	lines := []string{"", truncate(head+": "+sBold.Render(count), m.width)}
	lines = append(lines, m.purgeItemLines(p.archives)...)
	return append(lines, sDim.Render(truncate("  removes their sessions, turn history and snapshots; branches and their commits stay", m.width)))
}

// purgeItemLines is a line per archive, as D with marks has them: the
// day, its runs, each branch and whether it is kept.
func (m *Model) purgeItemLines(items []api.PurgeItem) []string {
	type row struct{ title, day, runs, branch string }
	rows := make([]row, len(items))
	titleW, dayW, runsW := 0, 0, 0
	for i, it := range items {
		r := row{title: purgeTitle(it), day: "archived " + archDay(it.ArchivedAt, m.now()), runs: plural(it.Runs, "run")}
		var branches []string
		for _, b := range it.Branches {
			branches = append(branches, strings.TrimSpace(b.Branch+" "+b.State))
		}
		r.branch = strings.Join(branches, ", ")
		rows[i] = r
		titleW = max(titleW, lipgloss.Width(r.title))
		dayW = max(dayW, lipgloss.Width(r.day))
		runsW = max(runsW, lipgloss.Width(r.runs))
	}
	titleW = min(titleW, 28, max(14, m.width/3))
	out := make([]string, len(rows))
	for i, r := range rows {
		fact := cell(r.day, dayW) + " · " + cell(r.runs, runsW)
		if r.branch != "" {
			fact += " · " + r.branch
		}
		out[i] = truncate("  "+cell(r.title, titleW)+"  "+sDim.Render(fact), m.width)
	}
	return out
}

// pruneReason is the Reason column: why it goes ("pull request merged ·
// agent waits, stops") or why it stays, with an agent after the reason it
// would go for.
func pruneReason(it api.PruneItem) string {
	if it.Keep == "" {
		if it.Stops {
			return it.Reason + " · agent waits, stops"
		}
		return it.Reason
	}
	words := pruneKeepWords(it.Keep)
	switch it.Keep {
	case "agent working", "approval waits", "handed off":
		if it.Reason != "" {
			return it.Reason + " · " + words
		}
	}
	return words
}

// pruneKeepWords is why a workspace stays, in the app's words: the
// daemon's keep is API text ("session active").
func pruneKeepWords(keep string) string {
	switch keep {
	case "session active":
		return "agent running"
	case "approval waits":
		return "an approval waits"
	case "handed off":
		return "handed off to your terminal"
	}
	return keep
}

func pruneResult(it api.PruneItem) string {
	switch {
	case it.Keep != "":
		return "keep"
	case it.Error != "":
		return it.Error
	case it.Done:
		return "archived"
	}
	return "archive"
}
