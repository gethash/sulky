package tui

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

// i reads an agent's plan full screen before deciding about it: the plan
// Claude Code (plan mode), Codex (plan review) or Antigravity wrote, as
// Session.last_plan keeps it. On an Approve Plan request the foot offers
// the request's options (1–4) and x, which sends the plan back with a
// reason; after the decision, and for a harness that asks nothing, the
// same pager is read-only.

// planWidth is the widest the plan's text gets, however wide the terminal.
const planWidth = 120

// planPager is the open pager. It keeps the plan as it was opened; the
// request and the decision come from the model each time, so a plan
// answered elsewhere turns read-only and a newer plan is announced, never
// swapped under the reader.
type planPager struct {
	ref    string // the workspace
	md     string // the plan being read
	scroll int    // the first line shown
	// asked names the option a confirmation is about ("2 Exit Plan, Auto").
	asked string
	// args is set when the pager shows an MCP call's arguments instead of
	// a plan (I); md is unused then.
	args *argsPager
	// out is set when the pager shows one tool call's whole output (the
	// walk's enter on an open call, O); md is unused then.
	out *outPager
	// turn is set when the pager shows one turn of the outline (T, enter);
	// md is unused then.
	turn *turnPager
}

// planOption is an option of an Approve Plan request as the pager offers
// it.
type planOption struct {
	n     int
	id    string // the agent's option id: two options may share a kind
	kind  string
	label string
	note  string // what it does, in the foot
	off   bool   // leaves plan mode for a mode that does not ask
	keep  bool   // keeps planning: a rejection
}

// planLabels name the options the harnesses offer by their id
// (docs/spikes/claude-code.md, docs/spikes/codex.md); the names the
// decision records (store.PlanDecision.Name) are the harness's own words.
var planLabels = map[string]string{
	"exit-plan-default": "Exit Plan, Keep Asking",
	"exit-plan-auto":    "Exit Plan, Auto",
	"exit-plan-bypass":  "Exit Plan, Bypass",
	"reject":            "Keep Planning",
	"implement_plan":    "Implement Plan",
	"revise_plan":       "Keep Planning",
}

var planLabelsByName = map[string]string{
	"Yes, manually approve edits": "Exit Plan, Keep Asking",
	"Yes, and use auto mode":      "Exit Plan, Auto",
	"Yes, and bypass permissions": "Exit Plan, Bypass",
	"No, keep planning":           "Keep Planning",
}

// planOptions are the request's options by their kind: those that keep
// approvals on, those that turn them off, then those that keep planning;
// each kind in the order the agent offers it.
func planOptions(a store.Approval) []planOption {
	var offered []acp.PermissionOption
	_ = json.Unmarshal([]byte(a.Options), &offered)
	rank := func(kind string) int {
		switch kind {
		case acp.PermAllowOnce:
			return 0
		case acp.PermAllowAlways:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(offered, func(x, y acp.PermissionOption) int { return cmp.Compare(rank(x.Kind), rank(y.Kind)) })
	var out []planOption
	for i, o := range offered {
		po := planOption{n: i + 1, id: o.OptionID, kind: o.Kind, label: cmp.Or(planLabels[o.OptionID], planLabelsByName[o.Name], o.Name)}
		switch rank(o.Kind) {
		case 0:
			po.note = "approvals stay on"
		case 1:
			po.note, po.off = "approvals off – asks to confirm", true
		default:
			po.note, po.keep = "reject · x sends it back with a reason", true
		}
		out = append(out, po)
	}
	return out
}

// planDecided words a decision for the foot: "approved · Exit Plan, Keep
// Asking · 14:02".
func planDecided(d store.PlanDecision, loc *time.Location) (text string, ok bool) {
	name := cmp.Or(planLabelsByName[d.Name], d.Name)
	at := time.UnixMilli(d.At).In(loc).Format("15:04")
	switch {
	case strings.HasPrefix(d.Kind, "allow"):
		return strings.Join([]string{"✓ approved", name, at}, " · "), true
	case strings.HasPrefix(d.Kind, "reject"):
		return strings.Join([]string{"sent back", name, at}, " · "), false
	}
	return "cancelled · " + at, false
}

// planInfo is what the pager shows of a workspace.
type planInfo struct {
	it   item
	plan store.LastPlan
	ap   *store.Approval // the open Approve Plan request
	opts []planOption
}

// planInfoOf finds the plan to read in a workspace: the session's last
// plan, else the markdown plan of the running turn; and the Approve Plan
// request that is open for it.
func planInfoOf(it item) (planInfo, bool) {
	s := it.session
	if s == nil {
		return planInfo{}, false
	}
	info := planInfo{it: it}
	for i := range it.approvals {
		if a := it.approvals[i]; a.ToolKind == "switch_mode" && a.Subagent == "" {
			info.ap = &it.approvals[i]
			break
		}
	}
	switch {
	case s.LastPlan != nil && strings.TrimSpace(s.LastPlan.Markdown) != "":
		info.plan = *s.LastPlan
	case strings.TrimSpace(s.PlanMarkdown) != "":
		info.plan = store.LastPlan{Markdown: s.PlanMarkdown, At: s.StateSince}
	default:
		return info, false
	}
	if info.ap != nil {
		info.opts = planOptions(*info.ap)
	}
	return info, true
}

// planAsk is the item's open Approve Plan request, if its plan can be read.
func planAsk(it item) (planInfo, bool) {
	info, ok := planInfoOf(it)
	return info, ok && info.ap != nil
}

// planHeading is a plan's first non-empty line without its heading marks,
// cut to 60 cells.
func planHeading(md string) string {
	return truncate(attention.PlanHeading(md), 60)
}

// planSummary is "Round tax once per order · 21 lines": the plan's first
// heading (else its first line) and its length, as an approval's detail
// says it, but cut by terminal cells.
func planSummary(md string) string {
	return planHeading(md) + " · " + plural(attention.PlanLines(md), "line")
}

// planLine is the dim line under a workspace's header for a plan that is
// kept: no request is open, the plan stays readable with i.
func planLine(it item, now time.Time) string {
	s := it.session
	if s == nil || s.LastPlan == nil || strings.TrimSpace(s.LastPlan.Markdown) == "" {
		return ""
	}
	parts := []string{"plan", planSummary(s.LastPlan.Markdown)}
	if d := s.LastPlan.Decided; d != nil {
		word := "cancelled"
		switch {
		case strings.HasPrefix(d.Kind, "allow"):
			word = "approved"
		case strings.HasPrefix(d.Kind, "reject"):
			word = "sent back"
		}
		parts = append(parts, word+" "+time.UnixMilli(d.At).In(now.Location()).Format("15:04"))
	}
	return strings.Join(append(parts, "i reads it"), " · ")
}

// planKeyWords are the footer's keys on an Approve Plan request: the
// first option that keeps approvals on is a, the rejection x. There is no
// A: a plan has no "always". short drops the consequence ("exit plan, keep
// asking" → "exit plan").
func planKeyWords(info planInfo, short bool) []string {
	k := func(key string, word ...string) string { return hint(scopeOverview, key, word...) }
	yes, no := "exit plan", "keep planning"
	for _, o := range info.opts {
		if o.kind == acp.PermAllowOnce {
			yes = strings.ToLower(o.label)
			break
		}
	}
	if short {
		yes, _, _ = strings.Cut(yes, ",")
	}
	return []string{k("i"), k("a", yes), k("x", no), k("p")}
}

// planOpen is i: the pager over the Inbox or the Board.
func (m *Model) planOpen(it item) tea.Cmd {
	info, ok := planInfoOf(it)
	if !ok {
		if it.session == nil {
			return flash("no agent here, so no plan to read", true)
		}
		return flash("no plan to read here – the agent has not written one", true)
	}
	m.plan = &planPager{ref: it.ref, md: info.plan.Markdown}
	m.prevView, m.view = m.view, viewPlan
	return nil
}

func (m *Model) planClose() {
	m.view, m.plan = m.prevView, nil
}

// planLive is the pager's workspace as the model has it now.
func (m *Model) planLive() (planInfo, bool) {
	if m.plan == nil {
		return planInfo{}, false
	}
	it, ok := m.itemByRef(m.plan.ref)
	if !ok {
		return planInfo{}, false
	}
	return planInfoOf(it)
}

// planStale: a newer plan replaced the one being read.
func (m *Model) planStale(info planInfo) bool {
	return m.plan != nil && info.plan.Markdown != m.plan.md
}

// planFoot is the pager's foot, below the rule: the request and its
// options, the way the plan was decided, or what Antigravity waits for;
// the confirmation and the reason replace it while they are asked.
func (m *Model) planFoot(info planInfo, w int) []string {
	key := func(k ...string) string { return truncate(sDim.Render(hints(scopePlan, k...)), w) }
	scroll := []string{"j", "space", "g", "q"}
	switch {
	case m.mode == inputConfirm:
		line := "y/enter goes ahead · any other key cancels"
		if a := m.plan.asked; a != "" {
			line = a + " · " + line
		}
		return []string{truncate(sAccent.Render(m.confirmText+"  [y/N]"), w), truncate(sDim.Render(line), w)}
	case m.mode == inputPlanReason:
		return []string{truncate(sAccent.Render("send back – reason for the agent: ")+m.input.View(), w),
			truncate(sDim.Render("enter sends Keep Planning and your words as a prompt · esc cancels"), w)}
	case m.planStale(info):
		return []string{truncate(sSignal.Render("a newer plan replaced this one – q closes, i shows it"), w), key(scroll...)}
	case info.ap != nil:
		out := []string{truncate(sSignal.Render("⏸ "+info.ap.Title+" · asked "+ago(info.ap.RequestedAt, m.now())+" ago"), w)}
		for _, o := range info.opts {
			out = append(out, truncate(sBold.Render(fmt.Sprint(o.n))+" "+cell(o.label, 23)+" "+sDim.Render(o.note), w))
		}
		pick := ""
		if len(info.opts) > 0 {
			pick = fmt.Sprintf("1–%d pick · ", len(info.opts))
		}
		return append(out, fitHint(pick+hints(scopePlan, "x", "j", "space", "g", "q"), pick+"x send back · j/k scroll · q close", w))
	case info.plan.Decided != nil:
		text, ok := planDecided(*info.plan.Decided, m.now().Location())
		style := sAccent
		if ok {
			style = sOK
		}
		return []string{truncate(style.Render(text), w), key(scroll...)}
	case info.it.session != nil && info.it.session.Harness == "antigravity":
		return []string{truncate(lipgloss.NewStyle().Foreground(cCyan).Bold(true).Render("Antigravity waits for your reply – there is no approval to answer."), w),
			fitHint("p reply (writes to the agent) · "+hints(scopePlan, scroll...), "p reply · j/k scroll · q close", w)}
	}
	return []string{truncate(sDim.Render("no decision waits on this plan"), w), key(scroll...)}
}

// fitHint is the key line: the full one, or the short one where that is
// too wide.
func fitHint(full, short string, w int) string {
	if lipgloss.Width(full) > w {
		full = short
	}
	return truncate(sDim.Render(full), w)
}

// planBodyHeight is how many lines of the plan fit: the screen less the
// head (title, agent, rule), the position line, the rule and the foot.
func (m *Model) planBodyHeight(foot int) int {
	return max(1, m.height-3-1-1-foot)
}

// planScreen is the pager, w wide, without the Inbox's header and footer.
func (m *Model) planScreen(w int) string {
	if m.plan != nil && m.plan.turn != nil {
		return m.turnScreen(w)
	}
	if m.plan != nil && m.plan.args != nil {
		return m.argsScreen(w)
	}
	if m.plan != nil && m.plan.out != nil {
		return m.outScreen(w)
	}
	info, ok := m.planLive()
	if !ok {
		return sDim.Render("the plan is gone – q closes")
	}
	cw := min(w, planWidth)
	rule := lipgloss.NewStyle().Foreground(cBorder).Render(strings.Repeat("─", cw))
	it, s := info.it, info.it.session
	title := sBold.Render("plan") + sDim.Render(" · "+truncate(wsTitle(it.ws)+" · "+cmp.Or(it.project, it.projectID), cw-8))
	meta := []string{agentName(s.Harness)}
	if model := modelName(*s); model != "" {
		meta = append(meta, model)
	}
	meta = append(meta, "written "+time.UnixMilli(info.plan.At).In(m.now().Location()).Format("15:04"))
	if st := rowState(it); st != stateIdle {
		meta = append(meta, rowWord(it, st)+" "+ago(rowSince(it), m.now()))
	}
	foot := m.planFoot(info, cw)
	if m.flash != "" && m.mode == inputNone {
		foot[len(foot)-1] = truncate(m.flashText(), cw)
	}
	bodyH := m.planBodyHeight(len(foot))
	lines := renderMarkdown(m.plan.md, cw)
	top := clamp(m.plan.scroll, 0, max(0, len(lines)-bodyH))
	end := min(len(lines), top+bodyH)
	out := []string{truncate(title, cw), truncate(sDim.Render(strings.Join(meta, " · ")), cw), rule}
	out = append(out, lines[top:end]...)
	for len(out) < 3+bodyH {
		out = append(out, "")
	}
	pos := fmt.Sprintf("lines %d–%d of %d · %d%%", min(top+1, len(lines)), end, len(lines), 100*end/max(1, len(lines)))
	more := ""
	if end < len(lines) {
		more = "more below"
	}
	out = append(out, sDim.Render(pos)+strings.Repeat(" ", max(1, cw-lipgloss.Width(pos)-lipgloss.Width(more)))+sDim.Render(more), rule)
	out = append(out, foot...)
	return strings.Join(out, "\n")
}

// planKey takes the keys in the pager.
func (m *Model) planKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := k.String()
	p := m.plan
	if p != nil && p.args != nil {
		return m.argsKey(key)
	}
	if p != nil && p.out != nil {
		return m.outKey(key)
	}
	if p != nil && p.turn != nil {
		return m.turnKey(key)
	}
	info, ok := m.planLive()
	if !ok || p == nil {
		if key == "q" || key == "esc" {
			m.planClose()
		}
		return m, nil
	}
	cw := min(m.width, planWidth)
	bodyH := m.planBodyHeight(len(m.planFoot(info, cw)))
	last := max(0, len(renderMarkdown(p.md, cw))-bodyH)
	switch key {
	case "q", "esc":
		m.planClose()
		return m, nil
	case "j", "down":
		p.scroll++
	case "k", "up":
		p.scroll--
	case "pgdown", "space", "f":
		p.scroll += bodyH
	case "pgup", "b":
		p.scroll -= bodyH
	case "g":
		p.scroll = 0
	case "G":
		p.scroll = last
	case "1", "2", "3", "4":
		p.scroll = clamp(p.scroll, 0, last)
		return m, m.planPick(info, int(key[0]-'0'))
	case "x":
		return m, m.planSendBack(info)
	case "p":
		it := info.it
		m.planClose()
		return m, m.agentKey("p", it)
	}
	p.scroll = clamp(p.scroll, 0, last)
	return m, nil
}

// planPick answers the request with its n-th option.
func (m *Model) planPick(info planInfo, n int) tea.Cmd {
	switch {
	case m.planStale(info):
		return flash("a newer plan replaced this one – q closes, i shows it", true)
	case info.ap == nil:
		return flash("no decision waits on this plan", true)
	case n > len(info.opts):
		return flash(fmt.Sprintf("the request has %d options, not %d", len(info.opts), n), true)
	}
	return m.planDecide(info, info.opts[n-1], "")
}

// planSendBack is x: the reason, then Keep Planning and the reason as a
// prompt.
func (m *Model) planSendBack(info planInfo) tea.Cmd {
	if m.planStale(info) {
		return flash("a newer plan replaced this one – q closes, i shows it", true)
	}
	if info.ap == nil {
		return flash("no decision waits on this plan", true)
	}
	if _, ok := keepOption(info.opts); !ok {
		return flash("this request has no option to keep planning", true)
	}
	cmd := m.startInput(inputPlanReason, info.it, "send back – reason for the agent: ")
	m.input.Prompt = ""
	return cmd
}

func keepOption(opts []planOption) (planOption, bool) {
	for _, o := range opts {
		if o.keep {
			return o, true
		}
	}
	return planOption{}, false
}

// planDoneMsg closes the pager once the request is answered.
type planDoneMsg struct {
	text string
	err  bool
}

// planConfirmMsg asks before an answer that turns approvals off goes
// through; asked is the option the pager names while the question stands.
type planConfirmMsg struct {
	confirmMsg
	asked string
}

// planDecide answers the request with an option, in a guarded project
// after a confirmation; with a reason the agent also gets it as a prompt
// once its turn ends.
func (m *Model) planDecide(info planInfo, o planOption, reason string) tea.Cmd {
	a, sid, title := *info.ap, info.it.session.ID, wsTitle(info.it.ws)
	var decide func(confirm bool) tea.Cmd
	decide = func(confirm bool) tea.Cmd {
		return func() tea.Msg {
			err := m.call(api.MApprovalDecide, api.ApprovalDecideParams{ID: a.ID, Decision: o.kind, OptionID: o.id, Confirm: confirm}, nil)
			if _, ok := isConfirm(err); ok && !confirm {
				return planConfirmMsg{confirmMsg{label: "approvals off for this workspace – asks to confirm – go ahead?", fn: func() tea.Cmd { return decide(true) }},
					fmt.Sprintf("%d %s", o.n, o.label)}
			}
			if err != nil {
				return flashMsg{err.Error(), true}
			}
			if reason == "" {
				return planDoneMsg{text: o.label + " – " + title}
			}
			err = m.call(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Session: sid}, Text: reason, AfterTurn: true}, nil)
			if err != nil {
				return planDoneMsg{text: "sent back, but your reason did not go out: " + err.Error(), err: true}
			}
			return planDoneMsg{text: o.label + " – " + title + " – the agent gets your reason after its turn"}
		}
	}
	return decide(false)
}

// planReasonSent is the reason line sent: Keep Planning, then the words.
func (m *Model) planReasonSent(it item, reason string) tea.Cmd {
	info, ok := planAsk(it)
	if !ok {
		return flash("this plan is not waiting for a decision any more", true)
	}
	o, ok := keepOption(info.opts)
	if !ok {
		return flash("this request has no option to keep planning", true)
	}
	return m.planDecide(info, o, reason)
}
