package tui

import (
	"cmp"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/cellbuf"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/harness"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// The colours of the design system "sulky - TUI" (Graphite + Signal):
// ink is the terminal's own foreground, emphasis is bold ink, signal is
// for what waits for you now. Each has a light and a dark value; setLook
// picks one set for the background the caller decided on, since sulky
// never asks the terminal.
var (
	cDim, cBorder, cRed, cGreen, cYellow, cCyan, cSignal, cBlue color.Color

	sDim, sErr, sOK, sSignal, sWarn, sProposal lipgloss.Style

	sBold    = lipgloss.NewStyle().Bold(true)
	sAccent  = lipgloss.NewStyle().Bold(true) // accent is ink: bold, no colour of its own
	sSel     = lipgloss.NewStyle().Reverse(true)
	sSection = lipgloss.NewStyle().Bold(true)
)

var (
	// profile is the terminal's colour profile. At ASCII or below
	// (NO_COLOR, TERM=dumb, no terminal) the screen carries no styles at
	// all, not even bold or reverse video; tests render so unless they
	// set a profile.
	profile colorprofile.Profile
	// darkBackground is the background setLook chose; the text inputs
	// take their default colours from it.
	darkBackground bool
	// lookGen counts the setLook calls. Caches of rendered text (the
	// Markdown lines, the trail's blocks) key on it, so a new look never
	// reads an older look's lines: the gallery and the tests set a look
	// per scene, production sets it once.
	lookGen uint64
)

func init() { setLook(true, colorprofile.ASCII) }

// SetLook sets the colours for a dark or light background and the
// terminal's colour profile. Call it before New.
func SetLook(dark bool, p colorprofile.Profile) { setLook(dark, p) }

func setLook(dark bool, p colorprofile.Profile) {
	profile, darkBackground = p, dark
	lookGen++
	ld := lipgloss.LightDark(dark)
	pick := func(light, dark string) color.Color { return ld(lipgloss.Color(light), lipgloss.Color(dark)) }
	cDim = pick("#5E5D58", "#8D8C87")
	cBorder = pick("#D3D0C8", "#2E2F33")
	cRed = pick("#9B1414", "#E5484D")
	cGreen = pick("#27702B", "#7BD88F")
	cYellow = pick("#7D6000", "#F5C26B")
	cCyan = pick("#00727A", "#6CD4DD")
	cSignal = pick("#B84200", "#FF6A1A")
	cBlue = pick("#2C6A8D", "#64A1EE")

	sDim = lipgloss.NewStyle().Foreground(cDim)
	sErr = lipgloss.NewStyle().Foreground(cRed)
	sOK = lipgloss.NewStyle().Foreground(cGreen)
	sSignal = lipgloss.NewStyle().Foreground(cSignal).Bold(true)
	sWarn = lipgloss.NewStyle().Foreground(cYellow)
	// An agent's pull request proposal: finished work to look at, like a
	// pull request ready to merge.
	sProposal = lipgloss.NewStyle().Foreground(cGreen)
}

// stateIdle is a workspace without a running agent: never started,
// stopped or ended. Your next prompt starts it.
const stateIdle = "idle"

// stateSettingUp is a workspace whose setup runs.
const stateSettingUp = "setting_up"

// stateWords is the one name of each state in the UI. The raw names stay
// in the API and in `sulky s show`.
var stateWords = map[string]string{
	attention.NeedsApproval: "approval", attention.AwaitingInput: "waiting", attention.RateLimited: "rate limit",
	attention.Stalled: "stalled", attention.Error: "error", attention.Running: "running",
	attention.Starting: "starting", attention.External: "handed off", attention.Stopped: "idle",
	attention.SetupFailed: "setup failed", stateIdle: "idle", stateSettingUp: "setting up",
}

// stateOrder is how states rank in a project's line and in Activity, most
// urgent first: the inbox's order (attention.Priority), with the TUI's own
// states setting up and idle in their places (TestStateOrderFollowsInbox).
var stateOrder = []string{attention.NeedsApproval, attention.Error, attention.SetupFailed, attention.RateLimited,
	attention.Stalled, attention.AwaitingInput, attention.Running, attention.Starting, stateSettingUp, attention.External, stateIdle}

// inboxLabelW fits the longest inbox label, SETUP FAILED.
const inboxLabelW = 12

// stateText names a state; inbox labels are upper case.
func stateText(state string, inbox bool) string {
	w := cmp.Or(stateWords[state], state)
	if inbox {
		return strings.ToUpper(w)
	}
	return w
}

// rowWord is a workspace's state word; a held start that could not start
// reads "start failed", not "setup failed".
func rowWord(it item, st string) string {
	if st == attention.SetupFailed && startFailed(it.ws) {
		return "start failed"
	}
	// A resting workspace whose work landed says so wherever its word
	// stands (pane head, Board, Activity), as its row in the list does.
	if (st == stateIdle || st == attention.Stopped) && wsLanded(it.ws) {
		return "landed"
	}
	return stateText(st, false)
}

func stateStyle(state string) lipgloss.Style {
	c := cDim
	switch state {
	case attention.NeedsApproval:
		c = cSignal
	case attention.Error, attention.SetupFailed:
		c = cRed
	case attention.RateLimited, attention.Stalled, stateSettingUp:
		c = cYellow
	case attention.AwaitingInput:
		c = cCyan
	case attention.Running:
		c = cGreen
	case attention.External:
		c = cBlue
	}
	return lipgloss.NewStyle().Foreground(c)
}

// rowState is the state a workspace shows: its setup's, its agent's, or
// idle without a running agent.
func rowState(it item) string {
	switch it.ws.State {
	case store.WSError:
		if !agentLive(it) { // a live agent outranks a failed rerun of the setup
			return attention.SetupFailed
		}
	case store.WSSettingUp:
		if it.session == nil || it.session.EndedAt != 0 {
			return stateSettingUp
		}
	}
	s := it.session
	switch {
	case s == nil:
		return stateIdle
	case s.State == attention.Stopped:
		return stateIdle
	case s.EndedAt != 0 && s.State != attention.Error && s.State != attention.External:
		return stateIdle
	}
	return s.State
}

// agentLive reports whether the workspace's agent runs.
func agentLive(it item) bool { return it.session != nil && it.session.EndedAt == 0 }

// startFailed: the workspace waits because the daemon could not start its
// held first prompt (msg start_failed), not because its setup failed; `u`
// starts it again without the setup.
func startFailed(w store.Workspace) bool {
	return w.State == store.WSError && w.StateMessage != nil && w.StateMessage.ID == msg.StartFailed
}

// setupFailedPane: what the workspace shows is its failed setup – the
// entry for it in Needs you, or the workspace without a live agent.
func setupFailedPane(it item) bool {
	return it.setup || (it.ws.State == store.WSError && !agentLive(it))
}

// rowSince is since when a workspace is in the state it shows.
func rowSince(it item) int64 {
	switch {
	case rowState(it) == attention.SetupFailed || rowState(it) == stateSettingUp:
		return cmp.Or(it.ws.StateSince, it.ws.CreatedAt)
	case it.session == nil:
		return cmp.Or(it.ws.StateSince, it.ws.CreatedAt)
	case rowState(it) == stateIdle && it.session.EndedAt != 0:
		return it.session.EndedAt
	}
	return it.session.StateSince
}

// wsTitle is what a workspace is shown as: its title, else its short name.
// Main reads as the person's folder unless the person named it.
func wsTitle(w store.Workspace) string {
	if t := oneLine(w.Title); t != "" {
		return t
	}
	if w.Kind == store.KindMain {
		return folderTitle
	}
	return w.Name
}

// View is the screen, always in the alternate screen buffer.
func (m *Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	return v
}

// render is the screen's text. Lip Gloss v2 styles everything it renders
// and leaves colours to the output; without colours sulky drops the
// styles itself, so bold and reverse video go too, as with Lip Gloss v1.
func (m *Model) render() string {
	s := m.draw()
	if noColor() {
		return ansi.Strip(s)
	}
	return s
}

func (m *Model) draw() string {
	if m.width == 0 {
		return "loading…"
	}
	if m.view == viewPlan { // the pager takes the whole screen
		return fit(m.planScreen(m.width), m.width, m.height)
	}
	footer := m.footer()
	if fl := strings.Split(footer, "\n"); len(fl) > m.height-1 {
		// A short terminal: the end of the footer (the composer's text) wins.
		footer = strings.Join(fl[max(0, len(fl)-(m.height-1)):], "\n")
	}
	h := max(0, m.height-1-lipgloss.Height(footer)) // header + footer
	body := m.body(h)
	if h == 0 {
		if m.height <= 1 {
			return m.header()
		}
		return lipgloss.JoinVertical(lipgloss.Left, m.header(), footer)
	}
	return lipgloss.JoinVertical(lipgloss.Left, m.header(), fit(body, m.width, h), footer)
}

// body is the view between header and footer, h lines high.
func (m *Model) body(h int) string {
	if m.appQuit() {
		return m.appQuitView()
	}
	var body string
	switch m.view {
	case viewHelp:
		if m.helpOverlay() {
			return m.helpOverView(h)
		}
		body = m.helpView(h)
	case viewOptions:
		body = m.optionsView(h)
	case viewPrune:
		body = m.pruneView(h)
	case viewPlan:
		body = m.planScreen(m.width)
	case viewDiff:
		body = m.diffView(h)
	case viewBoard:
		body = m.boardView(h)
	case viewGit:
		body = strings.Join(m.gitLines(m.gitView(), m.width, h), "\n")
	case viewActivity:
		body = strings.Join(m.activityLines(m.actView(), m.width, h), "\n")
	case viewTerminals:
		body = m.termsView(h)
	case viewSubagents, viewSubagent, viewRewind, viewOutline, viewTasks, viewQuestion:
		if m.beside() {
			body = m.splitView(h)
		} else if m.overlayFrom == viewOverview && m.width >= 100 {
			body = m.overview(h)
		} else {
			body = m.overlayView(m.width, h)
		}
	default:
		body = m.overview(h)
	}
	return body
}

// overlayView is what stands over the pane: the subagent list or one
// subagent.
func (m *Model) overlayView(w, h int) string {
	if m.view == viewRewind {
		return m.rewindView(w, h)
	}
	if m.view == viewQuestion {
		return m.questionView(w, h)
	}
	if m.view == viewOutline {
		return m.outlineView(w, h)
	}
	if m.view == viewTasks {
		return m.tasksView(w, h)
	}
	if m.view == viewSubagent && m.focus != nil {
		return m.focusView(w, h)
	}
	if m.subs != nil {
		return m.subsView(w, h)
	}
	return ""
}

// header is line 1: the name, what needs you, then the views and the
// scope (frame.go).
func (m *Model) header() string {
	lead := sBold.Render("sulky") + sSignal.UnsetBold().Render("_")
	if m.appQuit() { // the offline text says the rest
		return lead + sDim.Render(" on ") + sBold.Render(m.offlineHost())
	}
	if host := m.remoteHost(); host != "" { // a daemon on another machine (board 932)
		lead += sDim.Render(" on ") + sBold.Render(host)
	}
	lead += sDim.Render(" · ")
	switch {
	case !m.connected:
		lead += sErr.Render("daemon not reachable – retrying")
	case m.needsYouCount() > 0:
		lead += sSignal.Render(fmt.Sprintf("needs you %d", m.needsYouCount()))
	default:
		lead += sOK.Render("nothing waits for you")
	}
	return m.viewLine(lead)
}

// flashText is the last message, marked as done or failed.
func (m *Model) flashText() string {
	if strings.Contains(m.flash, "\n") { // one line per project, each with its own mark
		return flashLines(m.flash)
	}
	if m.flashBusy {
		if pre, ok := strings.CutSuffix(m.flash, m.flashPlain); ok && m.flashPlain != "" {
			return sDim.Render(pre) + m.flashPlain
		}
		return sDim.Render(m.flash)
	}
	if m.flashErr {
		return sErr.Render("! " + m.flash)
	}
	return sOK.Render("✓ " + m.flash)
}

func (m *Model) footer() string {
	switch {
	case m.appQuit() && m.mode == inputNone:
		return sDim.Render("  retrying every 2s · q quit")
	case m.mode == inputConfirm && len(m.confirmLines) > 0:
		return m.confirmBlockView()
	case m.mode == inputConfirm:
		out := truncate(sAccent.Render(m.confirmText), m.width)
		if m.confirmFoot != "" { // every question names its keys under itself
			out += "\n" + truncate(m.confirmFoot, m.width)
		}
		return out
	case m.mode == inputRestore:
		return m.restoreView()
	case m.mode == inputNewForm && m.form != nil:
		return m.formView()
	case m.composing():
		return m.composerView()
	case m.mode == inputTermRename:
		return truncate(sBold.Render("type a name")+"   "+sDim.Render("enter keeps it · esc drops it · the daemon keeps the name across restarts"), m.width)
	case m.mode == inputTermNew:
		return truncate(sBold.Render("enter runs it")+"   "+sDim.Render("the terminal is named after its first word · esc cancel"), m.width)
	case m.mode != inputNone:
		return m.input.View()
	case m.view == viewHelp: // before a flash: it says how help closes
		return m.helpFooter()
	case m.flash != "":
		lines := strings.Split(m.flashText(), "\n")
		for i, l := range lines {
			lines[i] = truncate(l, m.width)
		}
		return strings.Join(lines, "\n")
	case m.view == viewPrune:
		return m.pruneFoot()
	case m.walkOn():
		return truncate(sDim.Render(m.walkFoot()), m.width)
	case m.sidePanel() && m.tl != nil:
		return truncate(sDim.Render(hints(scopeTimeline, "j", "enter", "y", "t", "l")), m.width)
	case m.sidePanel():
		keys := []string{"j", "enter", "s", "y", "o", "c", "t", "h"}
		if len(m.histHints(m.hist, 40)) > 0 { // f only while there is something to fetch
			keys = slices.Insert(keys, len(keys)-1, "f")
		}
		return truncate(sDim.Render(hints(scopeHistory, keys...)), m.width)
	case m.view == viewDiff && m.diffRail != nil:
		return truncate(sDim.Render(hints(scopeDiff, "]", "t", "j", "space", "g", "h", "l", "esc")), m.width)
	case m.view == viewDiff:
		return truncate(sDim.Render(hints(scopeDiff, "]", "j", "space", "g", "h", "l", "esc")), m.width)
	case m.view == viewOptions && m.picker != nil && m.picker.start != nil:
		return truncate(sBold.Render(hint(scopeOptions, "enter", "start"))+"   "+sDim.Render(hints(scopeOptions, "j", "l", "esc")), m.width)
	case m.view == viewOptions && m.picker != nil && m.picker.project != nil:
		return truncate(sBold.Render(hint(scopeOptions, "enter", "save"))+"   "+sDim.Render(hints(scopeOptions, "l", "esc")), m.width)
	case m.view == viewOptions:
		return truncate(sDim.Render(hints(scopeOptions, "j", "l", "enter", "esc")), m.width)
	}
	return m.withUsage(m.contextKeys())
}

// withUsage puts the plan windows at the right of the footer as far as
// they fit; the keys win when space is short.
func (m *Model) withUsage(left string) string {
	if m.view == viewTerminals {
		return truncate(left, m.width)
	}
	u := usageText(m.usage, m.now(), m.width-lipgloss.Width(left)-3)
	if u == "" {
		return truncate(left, m.width)
	}
	return left + strings.Repeat(" ", m.width-lipgloss.Width(left)-lipgloss.Width(u)) + sDim.Render(u)
}

// windowWord names a plan window in the footer by its length ("5h",
// "1d", "7d"); "" for one of unknown length.
func windowWord(w store.PlanWindow) string {
	switch secs := cmp.Or(w.WindowSecs, store.WindowLength(w.Window)); {
	case secs <= 0:
		return ""
	case secs%86400 == 0:
		return fmt.Sprintf("%dd", secs/86400)
	case secs%3600 == 0:
		return fmt.Sprintf("%dh", secs/3600)
	}
	return ""
}

// accountNames are the harnesses as the accounts their plans belong to;
// the rest go by agentName.
var accountNames = map[string]string{"claude": "Claude", "antigravity": "Antigravity"}

func accountName(harness string) string { return cmp.Or(accountNames[harness], agentName(harness)) }

// accountOrder is account.usage's order of accounts, for a daemon that
// does not send it: the built-in subscriptions first, the rest by name.
var accountOrder = map[string]int{"claude": 0, "codex": 1, "antigravity": 2}

// usageItem is one window the footer shows.
type usageItem struct {
	limit string   // the limit's name before the window ("Opus 7d 81%"); "" for the main one
	word  string   // "5h", "7d"
	secs  int64    // the window's length
	share *float64 // nil: far from the limit
	keep  bool     // it binds or is at its limit: it stays when the weeks go
}

func (i usageItem) label() string { return strings.TrimSpace(i.limit + " " + i.word) }

// usageAccount is one harness's plan windows as the footer shows them:
// the main limit's windows, and the one that binds when it is of another
// limit.
type usageAccount struct {
	name    string
	items   []usageItem
	load    float64 // the binding window's share: the less, the more reserve
	reached bool    // a window is at its limit: the account always stays
}

// text: "5h 62% · 7d 31%"; without long, only windows of five hours or
// less and those that keep. A window reported without its utilization is
// far from its limit.
func (a usageAccount) text(long bool) string {
	var parts, far []string
	for _, i := range a.items {
		switch {
		case !long && i.secs > 5*3600 && !i.keep:
		case i.share != nil:
			parts = append(parts, fmt.Sprintf("%s %.0f%%", i.label(), *i.share*100))
		default:
			far = append(far, i.label())
		}
	}
	if len(far) > 0 {
		parts = append(parts, strings.Join(far, " ")+" not near the limit")
	}
	return strings.Join(parts, " · ")
}

// usageAccounts are account.usage's accounts in its order, each with the
// windows the footer shows: its main limit's (for an account without one,
// Antigravity, the binding limit's, named when it has several), and the
// binding window of another limit. A window whose period ended is left
// out, a rejected one without its utilization is used up. A daemon that
// sends no accounts gets them here, by the same order and rule.
func usageAccounts(u api.AccountUsageResult, now time.Time) []usageAccount {
	by := map[string][]store.PlanWindow{}
	var names []string
	for _, w := range u.Windows {
		if w.ResetsAt > 0 && time.Unix(w.ResetsAt, 0).Before(now) {
			continue
		}
		if _, ok := by[w.Harness]; !ok {
			names = append(names, w.Harness)
		}
		by[w.Harness] = append(by[w.Harness], w)
	}
	accounts := u.Accounts
	if len(accounts) == 0 {
		rank := func(n string) int {
			if r, ok := accountOrder[n]; ok {
				return r
			}
			return len(accountOrder)
		}
		slices.SortStableFunc(names, func(a, b string) int { return cmp.Or(cmp.Compare(rank(a), rank(b)), strings.Compare(a, b)) })
		for _, n := range names {
			accounts = append(accounts, api.PlanAccountSummary{Harness: n, Binding: store.Binding(by[n], now)})
		}
	}
	var as []usageAccount
	for _, acc := range accounts {
		if a, ok := usageAccountOf(acc, by[acc.Harness]); ok {
			as = append(as, a)
		}
	}
	return as
}

// usageAccountOf is one account's windows as the footer shows them; false
// when it shows none.
func usageAccountOf(acc api.PlanAccountSummary, ws []store.PlanWindow) (usageAccount, bool) {
	var bind *store.PlanWindow
	limits := map[string]bool{}
	for i, w := range ws {
		limits[w.Limit] = true
		if b := acc.Binding; b != nil && b.Limit == w.Limit && b.Window == w.Window {
			bind = &ws[i]
		}
	}
	if len(ws) == 0 {
		return usageAccount{}, false
	}
	main := ""
	if !limits[""] {
		main = ws[0].Limit
		if bind != nil {
			main = bind.Limit
		}
	}
	a := usageAccount{name: accountName(acc.Harness)}
	add := func(w store.PlanWindow, limit string) {
		word := windowWord(w)
		if word == "" {
			return
		}
		share := w.Utilization
		if share == nil && w.Status == "rejected" {
			full := 1.0
			share = &full
		}
		reached := w.Status == "rejected" || (share != nil && *share >= 1)
		keep := reached || (bind != nil && w.Limit == bind.Limit && w.Window == bind.Window)
		a.reached = a.reached || reached
		if keep && share != nil {
			a.load = max(a.load, *share)
		}
		item := usageItem{limit: limit, word: word, secs: cmp.Or(w.WindowSecs, store.WindowLength(w.Window)), share: share, keep: keep}
		// Two windows of one length in a limit: the fuller one.
		for j, o := range a.items {
			if o.label() == item.label() {
				if o.share == nil || (share != nil && *share > *o.share) {
					item.keep = item.keep || o.keep
					a.items[j] = item
				}
				return
			}
		}
		a.items = append(a.items, item)
	}
	for _, w := range ws {
		if w.Limit != main {
			continue
		}
		name := ""
		if main != "" && len(limits) > 1 {
			name = cmp.Or(w.LimitName, w.Limit)
		}
		add(w, name)
	}
	slices.SortStableFunc(a.items, func(x, y usageItem) int { return cmp.Compare(x.secs, y.secs) })
	if bind != nil && bind.Limit != main {
		add(*bind, cmp.Or(bind.LimitName, bind.Limit))
	}
	return a, len(a.items) > 0
}

// usageText is the plan windows in at most width columns. One account:
// "5h 62% · 7d 31%". Several are named: "Claude 5h 62% · 7d 31%  Codex 5h
// 34% · 7d 12%  Antigravity 7d 13%". Short of room the weeks go first (a
// binding one stays), then the accounts with the most reserve; an account
// at its limit stays, and when even that does not fit, nothing shows.
func usageText(u api.AccountUsageResult, now time.Time, width int) string {
	as := usageAccounts(u, now)
	named := len(as) > 1
	join := func(as []usageAccount, long bool) string {
		var parts []string
		for _, a := range as {
			if t := a.text(long); t != "" {
				if named {
					t = a.name + " " + t
				}
				parts = append(parts, t)
			}
		}
		return strings.Join(parts, "  ")
	}
	fits := func(s string) bool { return s != "" && lipgloss.Width(s) <= width }
	if s := join(as, true); fits(s) {
		return s
	}
	for len(as) > 0 {
		if s := join(as, false); fits(s) {
			return s
		}
		drop := -1
		for i, a := range as {
			if !a.reached && (drop < 0 || a.load <= as[drop].load) {
				drop = i
			}
		}
		if drop < 0 || len(as) == 1 {
			return ""
		}
		as = append(as[:drop:drop], as[drop+1:]...)
	}
	return ""
}

// composerView is the multi-line input: a rule with what it is for and
// the keys, then the text.
func (m *Model) composerView() string {
	keys := hints(scopeComposer, "enter", "alt+enter", "esc")
	if m.attachable() {
		keys = hints(scopeComposer, "enter", "alt+enter", "ctrl+o", "esc")
		if m.remote() && len(m.attachments) > 0 {
			keys = m.remoteComposerKeys()
		}
	}
	var notes []string
	if m.flash != "" { // e.g. why the text came back
		notes = append(notes, m.flashText())
	}
	if m.composeNote != "" {
		notes = append(notes, sDim.Render(m.composeNote))
	}
	switch {
	case len(m.attachments) > 0 && m.remote(): // the files go as content, or stay here
		notes = append(notes, m.remoteAttachmentNotes()...)
	case len(m.attachments) > 0:
		var names []string
		for i, a := range m.attachments {
			name := filepath.Base(a)
			// The daemon checks the path; here, a hint before sending.
			if _, err := os.Stat(apiAttachments(m.attachments[i : i+1])[0].Path); err != nil {
				name += " (not found here)"
			}
			names = append(names, name)
		}
		notes = append(notes, sDim.Render("attached "+strings.Join(names, ", ")+"  ctrl+x removes them"))
	}
	if m.sendHold != nil { // ↩ pressed: the text is locked
		notes = append(notes, sDim.Render("sending when uploads finish…"))
		keys = "sends when the last upload commits · esc takes the message back"
	}
	if sg := m.suggestions(); len(sg) > 0 {
		var parts []string
		for _, c := range sg {
			parts = append(parts, sBold.Render("/"+c.Name)+" "+sDim.Render(oneLine(c.Description)))
		}
		notes = append(notes, sDim.Render("tab completes: ")+strings.Join(parts, sDim.Render(" · ")))
	}
	var b strings.Builder
	for _, n := range notes {
		b.WriteString(truncate(n, m.width) + "\n")
	}
	b.WriteString(composerRule(m.composeLabel, m.composerContext(), keys, m.width) + "\n" + m.ta.View())
	if m.attaching {
		b.WriteString("\n" + m.input.View())
	}
	return b.String()
}

// composerContext is the context of the session the composer writes to,
// for its first line: "context 61%", from 90 % "context 93% · next turn
// may compact", after a compaction since the last prompt "context 21% ·
// compacted 14:02". The commit composer and a prompt that starts an agent
// have no session to speak of.
func (m *Model) composerContext() string {
	if m.mode != inputPrompt {
		return ""
	}
	return m.contextWords(m.currentItem(m.inputTarget).session)
}

// contextWords: the context line of s; "" while it reports no context.
func (m *Model) contextWords(s *store.Session) string {
	if s == nil || s.ContextSize <= 0 {
		return ""
	}
	pct := min(100, int(s.ContextUsed*100/s.ContextSize))
	out := fmt.Sprintf("context %d%%", pct)
	switch {
	case m.compactedSincePrompt(s):
		out += " · compacted " + time.UnixMilli(s.CompactedAt).In(m.now().Location()).Format("15:04")
	case pct >= 90:
		out += " · next turn may compact"
	}
	return out
}

// compactedSincePrompt: the agent reported a compaction during or after
// the turn of the person's last prompt, so it is said once (the app's
// ContextFill.compaction). Without the transcript loaded nothing is said.
func (m *Model) compactedSincePrompt(s *store.Session) bool {
	tr := m.transcripts[s.ID]
	if s.CompactedAt == 0 || tr == nil || !tr.loaded {
		return false
	}
	var last int64
	for _, e := range tr.entries {
		if e.Kind == attention.KindPrompt && e.Subagent == "" {
			last = e.TS
		}
	}
	return s.CompactedAt >= last
}

// offlineHelp fills the screen while the daemon cannot be reached.
func offlineHelp(connErr string, w int) string {
	lines := []string{
		"",
		sBold.Render("  The sulky daemon is not running, or this terminal cannot reach it."),
		"",
		"  Start it in another terminal:      " + sAccent.Render("sulky daemon"),
		"  or let launchd keep it running:    " + sAccent.Render("sulky install"),
		"",
		sDim.Render("  This screen connects by itself as soon as the daemon is up. Agents keep"),
		sDim.Render("  running while the daemon is down; nothing is lost."),
	}
	if connErr != "" {
		lines = append(lines, "", sDim.Render(wrap("  "+connErr, w-2)))
	}
	return strings.Join(lines, "\n")
}

// ---- overview ----

func (m *Model) overview(h int) string {
	if len(m.items) == 0 {
		if !m.connected {
			return offlineHelp(m.connErr, m.width)
		}
		return sDim.Render("\n  No projects yet. Add one:\n  sulky project add <id> --repo <name>=<path>")
	}
	leftW := m.width
	if m.width >= 100 {
		leftW = m.width * 45 / 100
	}
	left := m.listView(leftW, h)
	if leftW == m.width {
		return left
	}
	rightW := m.width - leftW - 1
	right := ""
	switch {
	case m.view == viewSubagents || m.view == viewSubagent || m.view == viewRewind || m.view == viewOutline || m.view == viewTasks || m.view == viewQuestion:
		right = m.overlayView(rightW, h)
	default:
		if it, ok := m.selectedAny(); ok {
			switch {
			case it.plannerHead:
				// Nothing new: the pane keeps what it showed.
				if k, ok := m.keptPane(); ok {
					right = m.sessionPane(k, rightW, h, false)
				} else {
					// Nothing was shown yet (the line is the first row at start).
					right = sDim.Render("→ opens the planner's started workspaces")
				}
			case it.groupHead:
				right = m.groupPane(it, rightW)
			case it.header:
				right = m.projectPane(it, rightW)
			case it.archHead:
				right = m.archHeadPane(it, rightW)
			case it.archived:
				right = m.archPaneView(it, rightW, h)
			default:
				right = m.sessionPane(it, rightW, h, false)
			}
		}
	}
	sep := vrule(h)
	return lipgloss.JoinHorizontal(lipgloss.Top, fit(left, leftW, h), sep, fit(right, rightW, h))
}

func (m *Model) listView(w, h int) string {
	var lines []string
	selLine, selEnd := 0, 0
	inboxShown, reviewShown, boardShown := false, false, false
	// Without colors reverse video is gone too: mark the selection with a
	// gutter instead.
	gutter := noColor()
	if gutter {
		w -= 2
	}
	// With project lines marked the Projects list has a two-cell gutter
	// for the mark, as workspace rows have one.
	marked := len(m.markedProjects()) > 0 && m.view == viewOverview
	for i, it := range m.items {
		if it.section == "inbox" && !inboxShown {
			lines = append(lines, sSection.Render(fmt.Sprintf("Needs you (%d)", m.needsYouCount())))
			inboxShown = true
		}
		if it.section == "review" && !reviewShown {
			if inboxShown {
				lines = append(lines, "")
			} else {
				lines = append(lines, sSection.Render("Needs you")+sDim.Render("  nothing waits for you"), "")
				inboxShown = true
			}
			lines = append(lines, sSection.Render(fmt.Sprintf("Review (%d)", m.reviewCount())))
			reviewShown = true
		}
		if it.section == "board" && !boardShown {
			if inboxShown {
				lines = append(lines, "")
			} else {
				lines = append(lines, sSection.Render("Needs you")+sDim.Render("  nothing waits for you"), "")
			}
			lines = append(lines, sSection.Render("Projects"))
			boardShown = true
		}
		var rows []string
		selRows := 1 // how many of its rows the selection covers
		rw := w      // a group's projects stand two cells in
		if it.group != "" && !it.groupHead {
			rw = w - 2
		}
		if it.planner != "" && !it.plannerHead { // so do a planner's entries
			rw = w - 2
		}
		switch {
		case it.plannerHead:
			rows = m.plannerRows(it, w)
		case it.groupHead:
			rows = m.groupRows(it, w)
		case it.header:
			rows = m.projectRows(it, rw)
		case it.archHead:
			rows = m.archHeadRows(it)
		case it.archived:
			rows = m.archivedRows(it, rw)
		case it.section == "review" && it.wsProposal != nil:
			rows = m.wsProposalRows(it, w)
			selRows = 2
		case it.section == "inbox" || it.section == "review":
			rows = inboxRows(it, rw, m.now())
			selRows = 2
		default:
			rows = m.boardRows(it, rw)
		}
		for j, line := range rows {
			if rw < w {
				line = "  " + line
			}
			if marked && it.section == "board" && !it.groupHead {
				gutter := "  "
				if j == 0 && it.header && m.marks[projMarkPrefix+it.projectID] {
					gutter = sAccent.Render("*") + " "
				}
				line = gutter + line
			}
			line = truncate(line, w)
			if i == m.sel && j < selRows {
				// Plain text: the resets of styled parts would end the
				// reverse video in the middle of the row.
				if j == 0 {
					selLine = len(lines)
				}
				selEnd = len(lines)
				line = sSel.Render(padRight(ansi.Strip(line), w))
			}
			if gutter {
				mark := "  "
				if i == m.sel && j == 0 {
					mark = "> "
				}
				line = mark + line
			}
			lines = append(lines, line)
		}
	}
	// Scroll so the selection is visible, both lines of an inbox entry.
	start := 0
	if selEnd >= h {
		start = selEnd - h + 1
	}
	start = min(start, selLine)
	end := min(len(lines), start+h)
	return strings.Join(lines[start:end], "\n")
}

// inboxRows is one entry of Needs you: the label, the title, project and
// age; then what it wants, with the full width.
func inboxRows(it item, w int, now time.Time) []string {
	if it.proposal != nil {
		return proposalRows(it, w, now)
	}
	st := it.session
	state, since, text := "", "", ""
	switch {
	case it.setup:
		state, since, text = attention.SetupFailed, ago(it.since, now), setupError(it.ws)
	case st != nil:
		state, since, text = st.State, ago(st.StateSince, now), inboxText(it, now)
	}
	rest := ""
	if st != nil && !it.setup {
		if word := stopWord(st.Stop); word != "" && st.EndedAt == 0 {
			rest += " · " + word
		}
	}
	if since != "" {
		rest += " · " + since
	}
	title, meta := entryTitle(wsTitle(it.ws), it.projectID, rest, w-inboxLabelW-1)
	word := stateText(state, true)
	if it.setup && startFailed(it.ws) {
		word = "START FAILED"
	}
	if a, ok := questionOf(it); ok && state == attention.NeedsApproval {
		word = questionWord(a)
	}
	label := stateStyle(state).Bold(true).Render(cell(word, inboxLabelW))
	return []string{label + " " + title + sDim.Render(meta), strings.Repeat(" ", inboxLabelW+1) + sDim.Render(oneLine(text))}
}

// entryTitle fits "title · project<rest>" into w cells: the title keeps
// at least two thirds of what is left beside the age, the project gives way
// first.
func entryTitle(title, project, rest string, w int) (string, string) {
	if lipgloss.Width(title)+3+lipgloss.Width(project)+lipgloss.Width(rest) > w {
		room := w - 3 - lipgloss.Width(rest)
		project = truncate(project, max(6, min(lipgloss.Width(project), room-max(room*2/3, room-lipgloss.Width(project)))))
	}
	meta := " · " + project + rest
	return truncate(title, max(8, w-lipgloss.Width(meta))), meta
}

// proposalRows is an agent's pull request proposal in Review: the
// label, the workspace and its age; then the proposed title.
func proposalRows(it item, w int, now time.Time) []string {
	rest := ""
	if a := ago(it.since, now); a != "" {
		rest += " · " + a
	}
	title, meta := entryTitle(wsTitle(it.ws), it.projectID, rest, w-inboxLabelW-1)
	label := sProposal.Bold(true).Render(cell("PROPOSED", inboxLabelW))
	return []string{label + " " + title + sDim.Render(meta), strings.Repeat(" ", inboxLabelW+1) + sDim.Render(it.failure.rowWords()+proposalLine(it.proposal))}
}

// proposalLine: "draft pull request: Add the checkout page".
func proposalLine(r *api.InboxReview) string {
	what := "pull request"
	if r.Draft {
		what = "draft pull request"
	}
	return what + ": " + oneLine(r.Title)
}

func inboxText(it item, now time.Time) string {
	s := it.session
	switch s.State {
	case attention.NeedsApproval:
		if a, ok := questionOf(it); ok {
			return questionRowText(a, sessionHarness(it))
		}
		if len(it.approvals) > 0 {
			if a := it.approvals[0]; a.Subagent != "" {
				return approvalWords(a) + " (via subagent)"
			}
			if info, ok := planAsk(it); ok && info.ap.ID == it.approvals[0].ID {
				return it.approvals[0].Title + " · " + planSummary(info.plan.Markdown)
			}
			return approvalWords(it.approvals[0])
		}
	case attention.RateLimited:
		if r := resets(s.RateLimitResetsAt, now); r != "" {
			return r + queued(s.PromptQueuedFor) + " – " + s.LastError
		}
		return s.LastError
	case attention.Error:
		return s.LastError
	}
	return s.LastSummary
}

// summaryWords is the session's last summary as a row says it: while an MCP
// approval waits, the approval in words ("⏸ Approve · propose pull request
// “…”") instead of the harness's title.
func summaryWords(it item) string {
	s := it.session
	if s.State == attention.NeedsApproval && len(it.approvals) > 0 {
		if _, ok := mcpCallOf(it.approvals[0]); ok {
			return "⏸ " + approvalWords(it.approvals[0])
		}
	}
	return s.LastSummary
}

// projectRows is a project in Projects: ▼ or ► and its name, the counts by
// state in the colour of the most urgent one; open, its pull requests and
// dev servers.
func (m *Model) projectRows(it item, w int) []string {
	counts := map[string]int{}
	prs, runs := 0, []string{}
	var main *item
	all := m.projectItems(it.projectID)
	for i := range all {
		if all[i].ws.Kind == store.KindMain {
			main = &all[i]
		}
	}
	for _, x := range m.treeItems(it.projectID) {
		counts[rowState(x)]++
		for _, r := range x.ws.Repos {
			if r.PRNumber > 0 && (r.PRState == "open" || r.PRState == "draft") {
				prs++
			}
		}
		for _, t := range x.terminals {
			if t.Name == "run" && t.Running && x.ws.PortBase > 0 {
				runs = append(runs, fmt.Sprintf("run :%d", x.ws.PortBase))
			}
		}
	}
	var parts []string
	top := ""
	for _, st := range stateOrder {
		if n := counts[st]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, stateWords[st]))
			if top == "" {
				top = st
			}
		}
	}
	mark := "▼ "
	if m.folded[it.projectID] {
		mark = "► "
	}
	line := sBold.Render(mark + it.projectID)
	if len(parts) > 0 {
		line += "  " + stateStyle(top).Render("● "+strings.Join(parts, " · "))
	}
	rows := []string{line}
	if !m.folded[it.projectID] {
		var facts []string
		if f := folderFacts(main); f != "" {
			facts = append(facts, f)
		}
		if prs > 0 {
			facts = append(facts, fmt.Sprintf("PR %d", prs))
		}
		facts = append(facts, runs...)
		if len(facts) > 0 {
			rows = append(rows, sDim.Render(truncate("  "+strings.Join(facts, " · "), w)))
		}
	}
	return rows
}

// treeItems are a project's board rows that Projects lists: all but a
// main nothing ever ran in.
func (m *Model) treeItems(projectID string) []item {
	return slices.DeleteFunc(m.projectItems(projectID), freshMain)
}

// projectItems are the board rows of a project, folded or not.
func (m *Model) projectItems(projectID string) []item {
	var out []item
	for _, r := range m.status.Rows {
		if r.Project.ID == projectID {
			out = append(out, m.boardItem(r))
		}
	}
	return out
}

// boardRows is a workspace in Projects: its title, then its state word or,
// resting, the first fact that applies (see accessory) and an age, then
// what it last did; a direct one that shares the folder says so.
func (m *Model) boardRows(it item, w int) []string {
	tc := 24
	if w >= 70 {
		tc = 26
	}
	mark := "  "
	switch {
	case m.marks[it.ref]: // M: w archives the marked ones
		mark = sAccent.Render("*") + " "
	case len(it.conflicts) > 0:
		mark = sWarn.Render("⚠ ")
	}
	st := rowState(it)
	title := cell(wsTitle(it.ws), tc-1)
	if it.nested { // one level under its planner
		title = cell(wsTitle(it.ws), tc-3)
	}
	if stale(it, m.now()) { // nothing for a week: the whole title dims
		title = sDim.Render(title)
	}
	if it.nested {
		title = sDim.Render("↳ ") + title
	}
	row := mark + title + " " + accessory(it, st, m.now())
	if s := it.session; s != nil && st != attention.SetupFailed {
		if sum := stopMark(*s) + sDim.Render(oneLine(summaryWords(it))); ansi.Strip(sum) != "" {
			row += "  " + sum
		}
	}
	rows := []string{row}
	if s := it.session; s != nil && s.EndedAt == 0 && len(s.SharedWith) > 0 {
		names := m.sharerNames(s.SharedWith)
		for _, l := range strings.Split(wrap("direct · shares folder with "+strings.Join(names, ", "), max(10, w-4)), "\n") {
			rows = append(rows, sDim.Render("    "+strings.TrimRight(l, " ")))
		}
	}
	return append(rows, m.childMark(it, w)...)
}

// projectPane is what the pane shows for a project line.
func (m *Model) projectPane(it item, w int) string {
	its := m.treeItems(it.projectID)
	lines := []string{sBold.Render(it.projectID) + sDim.Render(" · "+plural(len(its), "workspace")), ""}
	for _, x := range its {
		st := rowState(x)
		lines = append(lines, truncate("  "+cell(wsTitle(x.ws), 28)+stateStyle(st).Render(rowWord(x, st)), w))
	}
	lines = append(lines, "", sDim.Render(wrap("enter narrows to it: its Board · space folds it · N starts a new workspace in it · m its options (agent workspaces)", w)))
	return strings.Join(lines, "\n")
}

// stopMark names a running session's stop before its summary when it is
// not Ask; Edits and Auto answer requests themselves, so they stand
// out.
func stopMark(s store.Session) string {
	if l := stopLabel(s); l != "" {
		return l + sDim.Render(" · ")
	}
	return ""
}

// stopLabel is the stop's word, styled; "" for Ask, none or an ended
// session.
func stopLabel(s store.Session) string {
	if s.EndedAt != 0 {
		return ""
	}
	return stopInk(s.Stop)
}

// ---- the chip line ----

// chip is one fact of the chip line; style nil is dim.
type chip struct {
	text  string
	style *lipgloss.Style
}

func (c chip) render() string {
	if c.style != nil {
		return c.style.Render(c.text)
	}
	return sDim.Render(c.text)
}

// chips are a workspace's facts: agent and model, branch with ahead and
// +/−, pull request, dev server, the folder it shares, subagents – left
// out when empty. Money and approvals that are off stand out.
func (m *Model) chips(it item) []chip {
	var out []chip
	warn := sWarn
	s := it.session
	live := s != nil && s.EndedAt == 0
	if it.showProject {
		out = append(out, chip{text: it.projectID})
	}
	if s != nil {
		out = append(out, chip{text: agentName(s.Harness)})
		if model := modelName(*s); model != "" {
			out = append(out, chip{text: model})
		}
		if s.AuthMode == "api_key" {
			money := "API key $"
			if s.Cost > 0 {
				money = fmt.Sprintf("API key %s%.2f", currency(s.CostCurrency), s.Cost)
			}
			out = append(out, chip{text: money, style: &warn})
		}
		if live && m.options[s.ID].ApprovalsOff {
			off := "approvals off"
			if s.Mode != "" {
				off = "mode " + s.Mode + ", approvals off"
			}
			out = append(out, chip{text: off, style: &warn})
		}
		if live && s.ContextSize > 0 && s.ContextUsed*100/s.ContextSize >= 60 {
			out = append(out, chip{text: fmt.Sprintf("context %d%%", s.ContextUsed*100/s.ContextSize)})
		}
	}
	if b := branchChip(it.ws); b != "" {
		out = append(out, chip{text: b})
	}
	if s != nil && live && len(s.SharedWith) > 0 {
		out = append(out, chip{text: "shares folder with " + strings.Join(m.sharerNames(s.SharedWith), ", ")})
	}
	if p := prChip(it.ws); p != "" {
		out = append(out, chip{text: p})
	}
	for _, t := range it.terminals {
		if t.Name == "run" && t.Running {
			run := "run"
			if it.ws.PortBase > 0 {
				run = fmt.Sprintf("run :%d", it.ws.PortBase)
			}
			out = append(out, chip{text: run})
		}
	}
	for _, c := range it.conflicts {
		out = append(out, chip{text: "⚠ overlaps " + m.titleOfRef(c.With), style: &warn})
	}
	if s != nil {
		if n := m.subagentCount(s.ID); n > 0 {
			out = append(out, chip{text: plural(n, "subagent")})
		}
	}
	return append(out, m.childChips(it)...)
}

// modelName is the model as the agent names it, without a provider.
func modelName(s store.Session) string {
	if s.ModelName != "" {
		return s.ModelName
	}
	m := s.Model
	if i := strings.LastIndex(m, "/"); i >= 0 {
		m = m[i+1:]
	}
	return m
}

// branchChip: "sulky/checkout-v2 ↑3 +36 −7"; "direct main" where the
// workspace works in the project folder.
func branchChip(w store.Workspace) string {
	var branch string
	var ahead, add, del int
	git := false
	for _, r := range w.Repos {
		if !r.HasGit() {
			continue
		}
		git = true
		branch = cmp.Or(branch, r.Branch)
		ahead = max(ahead, r.Ahead)
		add += r.Added
		del += r.Deleted
	}
	direct := w.Kind == store.KindMain || w.Kind == store.KindDirect
	switch {
	case !git && direct:
		return "direct"
	case !git:
		return ""
	case direct:
		branch = strings.TrimSpace("direct " + branch)
	}
	if ahead > 0 {
		branch += fmt.Sprintf(" ↑%d", ahead)
	}
	if add > 0 || del > 0 {
		branch += fmt.Sprintf(" +%d −%d", add, del)
	}
	return branch
}

// prChip: "PR #12 passing", in words.
func prChip(w store.Workspace) string {
	for _, r := range w.Repos {
		if r.PRNumber == 0 {
			continue
		}
		word := r.PRState
		switch {
		case r.PRState == "open" && r.PRChecks == "success":
			word = "passing"
		case r.PRState == "open" && r.PRChecks == "failure":
			word = "failing"
		case r.PRState == "open" && r.PRChecks == "pending":
			word = "checks running"
		}
		return strings.TrimSpace(fmt.Sprintf("PR #%d %s", r.PRNumber, word))
	}
	return ""
}

// chipLines joins chips with " · ", wrapped between chips; what does not
// fit in two lines ends in "…".
func chipLines(chips []chip, w int) []string {
	if len(chips) == 0 {
		return nil
	}
	sep := sDim.Render(" · ")
	var lines []string
	cur := ""
	for _, c := range chips {
		r := c.render()
		switch {
		case cur == "":
			cur = r
		case lipgloss.Width(cur)+3+lipgloss.Width(r) <= w:
			cur += sep + r
		default:
			lines = append(lines, cur)
			cur = r
		}
	}
	lines = append(lines, cur)
	if len(lines) > 2 {
		lines = lines[:2]
		lines[1] = truncate(lines[1]+sDim.Render(" · …"), w)
		if !strings.HasSuffix(ansi.Strip(lines[1]), "…") {
			lines[1] = truncate(lines[1], w-1) + sDim.Render("…")
		}
	}
	for i := range lines {
		lines[i] = truncate(lines[i], w)
	}
	return lines
}

func currency(c string) string {
	if c == "USD" || c == "" {
		return "$"
	}
	return c
}

// tokens: 950, 34k, 1.2M.
func tokens(n int64) string {
	switch {
	case n >= 1_000_000:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1e6), ".0") + "M"
	case n >= 1000:
		return fmt.Sprintf("%dk", n/1000)
	}
	return fmt.Sprint(n)
}

// nextStep says what the selected workspace needs from you, for states
// other than an open approval (which shows its own keys). keys: it is a
// list of keys (bold), not words.
func nextStep(it item, now time.Time) (text string, keys bool) {
	if setupFailedPane(it) {
		if startFailed(it.ws) {
			return "u start the agent again · p write a new first prompt · t terminals", true
		}
		return "u run setup again · t terminals · d diff", true
	}
	s := it.session
	switch rowState(it) {
	case stateIdle:
		return "idle – p writes", false
	case stateSettingUp:
		if it.ws.StartPending {
			return "setting up – the first prompt waits for it", false
		}
		return "setting up – p writes, the agent starts after the setup", false
	}
	switch {
	case s.State == attention.External:
		return "R reclaims it", true
	case s.EndedAt != 0 && s.State == attention.Error:
		return "the agent crashed – p brings it back with your prompt · R just brings it back · s dismiss", false
	}
	switch s.State {
	case attention.AwaitingInput:
		return "p answer · d diff · C commit", true
	case attention.RateLimited:
		return "p send again · s stop", true
	case attention.Stalled:
		return "no output for " + ago(s.StateSince, now) + " · c cancel · s stop", false
	case attention.Running:
		// Which step of its checklist the agent is on (board 936).
		if step := tasksStep(s.Plan); step != "" {
			return step + " · p prompt · c cancel", true
		}
		return "p prompt · c cancel", true
	}
	return "", false
}

// contextKeys is the footer: the keys that apply to the selection, then
// help and navigation.
func (m *Model) contextKeys() string {
	if m.beside() {
		return m.besideFoot()
	}
	var keys, nav []string
	switch m.view {
	case viewTerminals:
		keys = []string{hint(scopeTerminals, "enter"), hint(scopeTerminals, "n"), hint(scopeTerminals, "e"), hint(scopeTerminals, "x")}
		nav = []string{hint(scopeTerminals, "j"), hint(scopeTerminals, "esc")}
	case viewSubagents:
		keys = []string{hint(scopeSubagents, "enter")}
		if l := m.subs; l != nil {
			if list := m.subagents[l.sessionID]; len(list) > 0 && stoppable(list[l.index(list)]) {
				keys = append(keys, hint(scopeSubagents, "x"))
			}
		}
		if m.subTimeline {
			keys = append(keys, hint(scopeSubagents, "t", "list"))
		} else {
			keys = append(keys, hint(scopeSubagents, "t"))
		}
		nav = []string{hint(scopeSubagents, "j"), hint(scopeSubagents, "esc")}
	case viewSubagent:
		if f := m.focus; f != nil {
			if stoppable(f.agent) {
				keys = append(keys, hint(scopeSubagent, "x"))
			}
			if len(f.agent.Files) > 0 {
				keys = append(keys, hint(scopeSubagent, "d"))
			}
			if len(m.subagents[f.sessionID]) > 1 {
				keys = append(keys, hint(scopeSubagent, "]"))
			}
		}
		nav = []string{"you can't write to a subagent – " + hint(scopeSubagent, "esc")}
	case viewGit:
		k, n := gitFoot(m.gitView())
		keys, nav = m.viewFoot(scopeGit, k, n)
	case viewActivity:
		k, n := activityFoot()
		keys, nav = m.viewFoot(scopeActivity, k, n)
	case viewQuestion:
		keys, nav = m.questionFoot()
	case viewRewind:
		keys = []string{hint(scopeRewind, "enter")}
		nav = []string{hint(scopeRewind, "j"), hint(scopeRewind, "esc")}
		if r := m.rew; r != nil && r.choosing {
			keys = []string{hint(scopeRewind, "enter", "rewind")}
			nav = []string{hint(scopeRewind, "j", "what", "goes", "back"), hint(scopeRewind, "esc", "back", "to", "the", "prompts")}
		}
	case viewTasks:
		nav = []string{hint(scopeTasks, "j"), hint(scopeTasks, "esc")}
	case viewOutline:
		keys = []string{hint(scopeOutline, "enter")}
		nav = []string{hint(scopeOutline, "j"), hint(scopeOutline, "esc")}
		if o := m.outl; o != nil && o.loaded && len(o.turns) > 0 && len(o.turns[o.selIndex()].Headings) > 0 {
			nav = []string{hint(scopeOutline, "j"), hint(scopeOutline, "l"), hint(scopeOutline, "esc")}
		}
	default:
		keys, nav = m.selectionKeys()
	}
	line := sBold.Render(strings.Join(keys, " · "))
	if len(keys) > 0 {
		line += sDim.Render("   ")
	}
	return line + sDim.Render(strings.Join(nav, " · "))
}

func (m *Model) selectionKeys() (keys, nav []string) {
	k := func(key string, word ...string) string { return hint(scopeOverview, key, word...) }
	it, ok := m.selectedAny()
	if projects := len(m.markedProjects()); projects > 0 && len(m.markedItems())+len(m.markedArchives()) == 0 && m.view == viewOverview {
		// Marked project lines: N starts a workspace in all of them.
		return []string{fmt.Sprintf("%d marked", projects) + " · " + k("N", "new", "workspace", "in", "them")},
			[]string{k("M"), k("esc")}
	}
	if live, arch := len(m.markedItems()), len(m.markedArchives()); live+arch > 0 && m.view == viewOverview {
		// Marked rows: w and D act on them, whatever is selected.
		nav = []string{hint(scopeAnyView, "?"), k("M"), k("esc"), k("q")}
		switch {
		case arch == 0:
			return []string{fmt.Sprintf("%d marked", live) + " · " + k("w", "archive", "them")}, nav
		case live == 0:
			return []string{fmt.Sprintf("%d %s marked", arch, pluralWord(arch, "archive")) + " · " + hint(scopeArchived, "D", "purge", "them")}, nav
		}
		return []string{fmt.Sprintf("%d marked", live), fmt.Sprintf("%d %s marked", arch, pluralWord(arch, "archive")),
			k("w", "archive", fmt.Sprint(live)), hint(scopeArchived, "D", "purge", fmt.Sprint(arch))}, nav
	}
	switch {
	case ok && it.plannerHead && m.view == viewOverview:
		// A planner's group line (board 929).
		open := m.plannerOpen[plannerFoldKey(it.planner)]
		keys = []string{"→ open", "← fold"}
		if open {
			keys = []string{"← fold"}
		}
		return keys, []string{hint(scopeAnyView, "?"), k("1"), k("n"), "j move", k("q")}
	case ok && it.groupHead && m.view == viewOverview:
		// A group's header: its own keys lead (board 905).
		return []string{k("e", "rename"), k("J"), k("G", "ungroup")}, []string{hint(scopeAnyView, "?"), k("space"), k("q")}
	case ok && it.header && m.view == viewOverview:
		return []string{k("J"), k("G", "group"), k("m")}, []string{hint(scopeAnyView, "?"), k("space"), k("enter"), k("q")}
	case ok && it.header:
		keys = []string{k("space"), k("enter"), k("N"), k("m")}
	case ok && it.archHead:
		keys = []string{k("space", "unfold")}
		if m.archOpen[it.projectID] {
			keys = []string{k("space")}
		}
		return keys, []string{hint(scopeAnyView, "?"), k("1"), k("q")}
	case ok && it.archived:
		keys = []string{hint(scopeArchived, "d"), hint(scopeArchived, "R"), hint(scopeArchived, "D")}
		return keys, []string{hint(scopeAnyView, "?"), hint(scopeArchived, "space"), hint(scopeArchived, "pgup"), k("q")}
	case ok:
		s := it.session
		switch st := rowState(it); {
		case len(it.approvals) > 0 && it.approvals[0].Question != nil:
			keys = []string{k("a", "answer"), k("x", "skip"), k("p")}
		case len(it.approvals) > 0:
			keys = []string{k("a"), k("A"), k("x"), k("p")}
			if c, ok := mcpCallOf(it.approvals[0]); ok && len(c.Args) > 0 {
				keys = append(keys, k("I"))
			}
			if info, ok := planAsk(it); ok && info.ap.ID == it.approvals[0].ID {
				keys = append(planKeyWords(info, true), k("d"))
			}
		case it.proposal != nil:
			keys = []string{k("P", "open PR"), k("x", "decline"), k("d")}
			if f := it.failure; f != nil && f.sentAt == 0 {
				keys = append([]string{k("b")}, keys...)
			}
		case it.wsProposal != nil && it.wsProposal.PlannerArchived:
			keys = []string{k("x", "decline")}
		case it.wsProposal != nil:
			keys = []string{k("y"), k("m", "change"), k("x", "decline")}
			if n := len(m.wsProposalsOf(it.ref)); n > 1 {
				keys = slices.Insert(keys, 1, k("Y", "all", fmt.Sprint(n)))
			}
		case it.section == "board" && len(m.wsProposalsOf(it.ref)) > 0:
			// The planner's row: y, m and x act on its oldest proposal.
			p, _ := m.plannerProposal(it, "y")
			keys = []string{k("y", "start", whichProposal(p)), k("m", "change")}
			if n := len(m.wsProposalsOf(it.ref)); n > 1 {
				keys = slices.Insert(keys, 1, k("Y", "all", fmt.Sprint(n)))
			}
			if m.proposalOf(it.ref) == nil {
				keys = append(keys, k("x", "decline"))
			}
		case st == attention.SetupFailed && startFailed(it.ws):
			keys = []string{k("u", "start again"), k("p", "write"), k("t")}
		case st == attention.SetupFailed:
			keys = []string{k("u"), k("t"), k("d")}
		case st == stateSettingUp && it.ws.StartPending:
			keys = []string{k("t"), k("e")} // the first prompt waits for the setup
		case st == stateIdle || st == stateSettingUp:
			keys = []string{k("p", "write"), k("t"), k("d"), k("e")}
		case s.State == attention.External:
			keys = []string{k("R")}
		case s.EndedAt != 0:
			keys = []string{k("p", "write"), k("R"), k("s", "dismiss")}
		case s.State == attention.AwaitingInput:
			keys = []string{k("p", "answer"), k("shift+tab"), k("d"), k("C")}
		case s.State == attention.Stalled:
			keys = []string{k("c"), k("p"), k("s")}
		case s.State == attention.RateLimited:
			keys = []string{k("p"), k("s")}
		default:
			keys = []string{k("p"), k("c"), k("shift+tab"), k("d")}
		}
		if wsLanded(it.ws) && !agentLive(it) {
			keys = append([]string{k("w", "clean", "up")}, keys...)
		}
		if m.canCompact(s) && len(keys) < 5 {
			keys = append(keys, k("Z"))
		}
		if s != nil && m.subagentCount(s.ID) > 0 && len(keys) < 5 {
			keys = append(keys, k("v"))
		}
		if _, asked := planAsk(it); !asked && planLine(it, m.now()) != "" && len(keys) < 5 {
			keys = append(keys, k("i")) // a kept plan stays readable
		}
	}
	if m.view == viewBoard {
		return keys, m.frameNav(scopeBoard, hint(scopeBoard, "left"))
	}
	if ok && it.planner != "" && m.view == viewOverview && len(keys) > 0 {
		keys = slices.Insert(keys, 1, "← fold the group")
	}
	nav = []string{hint(scopeAnyView, "?"), k("1")} // first, so a narrow terminal still shows them
	if m.needsYouCount() > 0 {
		nav = append(nav, k("n"))
	}
	if len(m.items) > 0 {
		nav = append(nav, k("space"), k("enter"))
	}
	nav = append(nav, k("q"))
	return keys, nav
}

// ---- session pane ----

// sessionPane draws one workspace's pane: its head, the transcript body,
// the foot and the subagent strip.
func (m *Model) sessionPane(it item, w, h int, focused bool) string {
	title := sBold.Render(truncate(wsTitle(it.ws), w-16))
	if focused {
		title = sAccent.Render("▶ " + truncate(wsTitle(it.ws), w-18))
	}
	if setupFailedPane(it) {
		return m.setupPane(it, title, w, h)
	}
	s := it.session
	head := m.paneHead(it, title, w)
	header := strings.Join(head, "\n")
	bodyH := h - lipgloss.Height(header) - 1
	// While subagents of the running turn run or wait, the
	// pane's last line names them.
	strip := m.paneStrip(s, w)
	if strip != "" {
		bodyH -= 2
	}
	// Restored from the archive, before its first agent: the archive's
	// last runs, down to the divider the new ones will start at.
	restored := m.restoredRuns(it)
	foot := m.paneFoot(it, s, restored, w)
	bodyH -= len(foot)
	body := m.paneBody(it, s, restored, w, bodyH)
	if strip != "" { // the strip stands at the pane's foot, however short the transcript
		var lines []string
		if body != "" {
			lines = strings.Split(body, "\n")
		}
		for len(lines) < bodyH {
			lines = append(lines, "")
		}
		body = strings.Join(lines, "\n")
	}
	if len(foot) > 0 {
		if body != "" {
			foot = append([]string{body}, foot...)
		}
		body = strings.Join(foot, "\n")
	}
	rule := lipgloss.NewStyle().Foreground(cBorder).Render(strings.Repeat("─", w))
	out := header + "\n" + rule + "\n" + body
	if strip != "" {
		out += "\n" + rule + "\n" + strip
	}
	return out
}

// paneHead draws the pane's head: what waits and what the agent asks.
func (m *Model) paneHead(it item, title string, w int) []string {
	st := rowState(it)
	line := title + "  " + stateStyle(st).Bold(true).Render(rowWord(it, st))
	if a := ago(rowSince(it), m.now()); a != "" {
		line += sDim.Render(" " + a)
	}
	s := it.session
	if n := m.waitingOn(it); n > 0 && st == attention.Running {
		// The subagents' names stand on their nodes; line 1 says only why
		// the agent itself is quiet.
		line += sDim.Render(" · waiting on " + plural(n, "subagent"))
	}
	if s != nil {
		// The agent's checklist, after the facts about the run (board 936).
		line += sDim.Render(tasksHead(s.Plan))
		if l := stopLabel(*s); l != "" {
			line += sDim.Render(" · stop ") + l
		}
	}
	head := []string{truncate(line, w)}
	head = append(head, chipLines(m.chips(it), w)...)
	if s != nil {
		// A start warning stands in the trail, at the start of its run. The
		// header keeps only those no trail entry carries: a shim below
		// protocol 3 writes no start_warnings record.
		for _, warning := range m.untrailedWarnings(s) {
			head = append(head, sWarn.Render(wrap("! "+warning, w)))
		}
		if s.LastError != "" && (s.State == attention.Error || s.State == attention.RateLimited) {
			head = append(head, sErr.Render(truncate("! "+s.LastError, w)))
		}
		if r := resets(s.RateLimitResetsAt, m.now()); r != "" && s.State == attention.RateLimited {
			head = append(head, stateStyle(attention.RateLimited).Render(truncate(r+queued(s.PromptQueuedFor), w)))
		}
		if s.State == attention.External && s.ResumeHint != "" {
			head = append(head, lipgloss.NewStyle().Foreground(cBlue).Render(wrap("→ "+s.ResumeHint, w)))
		}
	}
	plan, planAsked := planAsk(it)
	for _, a := range it.approvals {
		if a.Question != nil && len(a.Question.Fields) > 0 {
			head = append(head, questionBlock(a, sessionHarness(it), w))
			continue
		}
		mcp, isMCP := mcpCallOf(a)
		title := a.Title
		if isMCP {
			title = "Approve · " + mcp.Subject
		}
		block := sSignal.Render(wrap("⏸ "+title, w)) + "\n"
		if a.Subagent != "" {
			block += sDim.Render(truncate("asked by a subagent: "+a.Subagent, w)) + "\n"
		}
		if planAsked && plan.ap.ID == a.ID {
			// The request carries the plan as JSON: its heading and length
			// say what it is, i reads it.
			block += sBold.Render(truncate(planSummary(plan.plan.Markdown), w)) + "\n"
			block += sBold.Render(truncate(strings.Join(planKeyWords(plan, false), " · "), w))
		} else {
			switch {
			case isMCP:
				for _, l := range mcp.argLines(w) {
					block += l + "\n"
				}
			case a.Detail != "" && !strings.Contains(a.Title, a.Detail):
				block += sDim.Render(wrap(a.Detail, w-2)) + "\n"
			}
			keys := "a allow · A always · x deny"
			if isMCP && len(mcp.Args) > 0 {
				keys += " · I all arguments"
			}
			block += sBold.Render(keys)
		}
		head = append(head, block)
	}
	if !planAsked {
		if line := planLine(it, m.now()); line != "" {
			head = append(head, sDim.Render(truncate(line, w)))
		}
	}
	if p := m.proposalOf(it.ref); p != nil {
		block := sProposal.Bold(true).Render(wrap("⇡ the agent proposes a "+proposalLine(p.Review), w)) + "\n"
		if body := oneLine(p.Review.Body); body != "" {
			lines := strings.Split(wrap(body, w), "\n")
			if len(lines) > 3 {
				lines = lines[:3]
				lines[2] = truncate(lines[2]+" …", w)
			}
			block += sDim.Render(strings.Join(lines, "\n")) + "\n"
		}
		keys := "P open it · x decline (with a reason for the agent)"
		if len(it.approvals) > 0 {
			keys = "P open it · x declines it once the approval is answered"
		}
		if f := failureOf(p); f != nil && len(it.approvals) == 0 {
			block += f.paneLines(w, m.now())
		} else {
			block += sDim.Render(keys)
		}
		head = append(head, block)
	}
	head = append(head, m.wsProposalBlocks(it, w)...)
	if len(it.approvals) == 0 {
		if text, keys := nextStep(it, m.now()); text != "" {
			if keys {
				head = append(head, sBold.Render(wrap(text, w)))
			} else {
				head = append(head, sDim.Render(wrap(text, w)))
			}
		}
	}
	return head
}

// paneBody draws the pane's transcript body.
func (m *Model) paneBody(it item, s *store.Session, restored []run, w, bodyH int) string {
	body := ""
	if s != nil && bodyH > 0 {
		t := m.transcripts[s.ID]
		if t == nil || (!t.loaded && len(t.entries) == 0) {
			body = sDim.Render("loading…")
		} else {
			runs, ac, _ := m.paneTrail(s)
			ac.outs = m.outsOf(s.ID)
			if sel := m.walkSel(it); sel != "" {
				ac.sel, ac.selOut = sel, new(int)
			}
			body = renderRuns(runs, "", ac, w, bodyH)
		}
	} else if len(restored) > 0 && bodyH > 0 {
		body = renderRuns(restored, "", trailCtx{now: m.now(), model: m.modelLabel, paths: pathCtx{root: it.ws.Path, home: userHome()}}, w, bodyH)
	}
	return body
}

// paneFoot draws the pane's foot: clean-up hints and folder warnings.
func (m *Model) paneFoot(it item, s *store.Session, restored []run, w int) []string {
	var foot []string
	// A landed workspace offers its clean-up under the transcript,
	// once w would act: not while its agent runs (and may write more).
	if l := landedText(it.ws); l != "" && !agentLive(it) {
		foot = append(foot, sDim.Render(truncate(l+" – clean up with w", w)))
		if s != nil || len(restored) > 0 {
			foot = append([]string{""}, foot...) // apart from the transcript
		}
	}
	// In a folder another workspace works in, z can take the
	// conversation back but not the files.
	if s != nil && len(s.SharedWith) > 0 && s.EndedAt == 0 {
		warn := []string{""}
		for i, l := range strings.Split(ansi.Wrap(sharedRewind(m.titlesOfRefs(s.SharedWith)), max(10, w-2), ""), "\n") {
			if i == 0 {
				warn = append(warn, sWarn.Render("⚠")+" "+strings.TrimSpace(l))
			} else {
				warn = append(warn, "  "+strings.TrimSpace(l))
			}
		}
		foot = append(foot, warn...)
	}
	return foot
}

// paneStrip draws the pane's subagent strip.
func (m *Model) paneStrip(s *store.Session, w int) string {
	if s == nil {
		return ""
	}
	return m.stripLine(s, w)
}

// titlesOfRefs names workspaces by their titles: "A", "A and B", "A, B
// and C".
func (m *Model) titlesOfRefs(refs []string) string {
	var names []string
	for _, ref := range refs {
		names = append(names, m.titleOfRef(ref))
	}
	return andList(names)
}

// andList joins names: "A", "A and B", "A, B and C".
func andList(names []string) string {
	switch n := len(names); n {
	case 0:
		return ""
	case 1:
		return names[0]
	default:
		return strings.Join(names[:n-1], ", ") + " and " + names[n-1]
	}
}

// ---- landed ----

// repoNothingLeft: the branch is safe to delete (landed, which only looks
// at commits) and the worktree has no change against its base; with the
// tip in base, a change counted there is uncommitted work.
func repoNothingLeft(r store.WorkspaceRepo) bool {
	return r.Landed && r.Added == 0 && r.Deleted == 0 && r.Changed == 0
}

// repoLandedWork: work of its own landed – the branch had commits, or its
// pull request was merged. A fresh worktree's branch is its base, landed
// without having done anything.
func repoLandedWork(r store.WorkspaceRepo) bool {
	return r.OwnCommits || r.PRState == "merged"
}

// wsLanded is the app's workspaceLanded: a worktree workspace whose every
// git repo has nothing left and at least one landed work of its own.
// Main and direct workspaces never read landed: there is nothing to clean
// up but the person's own folder.
func wsLanded(w store.Workspace) bool {
	if w.Kind != store.KindWorktree {
		return false
	}
	git, landed := 0, false
	for _, r := range w.Repos {
		if !r.HasGit() {
			continue
		}
		git++
		if !repoNothingLeft(r) {
			return false
		}
		landed = landed || repoLandedWork(r)
	}
	return git > 0 && landed
}

// landedText says where a landed workspace's work went: "landed in main",
// "landed in PR #9", "landed in origin/main"; "" when it has not landed.
func landedText(w store.Workspace) string {
	if !wsLanded(w) {
		return ""
	}
	for _, r := range w.Repos {
		if !r.HasGit() || !repoLandedWork(r) {
			continue
		}
		switch {
		case r.LandedBy == "pr" && r.PRNumber > 0:
			return fmt.Sprintf("landed in PR #%d", r.PRNumber)
		case r.LandedBy == "origin" && r.Base != "":
			return "landed in origin/" + r.Base
		case r.Base != "":
			return "landed in " + r.Base
		}
	}
	return "landed"
}

// setupError is the setup failure without the CLI hint ("– see `sulky ws
// term …`"): the TUI shows the output itself.
func setupError(w store.Workspace) string {
	if startFailed(w) {
		return "agent did not start: " + cmp.Or(w.StateMessage.Args["error"], strings.TrimPrefix(w.StateDetail, "the agent did not start: "))
	}
	detail, _, _ := strings.Cut(w.StateDetail, " – see `")
	return detail
}

// setupPane shows a workspace whose setup failed: the error, what to do,
// and the end of the setup output.
func (m *Model) setupPane(it item, title string, w, h int) string {
	text, _ := nextStep(it, m.now())
	word := "setup failed"
	if startFailed(it.ws) {
		word = "agent did not start" // the setup went well; the prompt is kept
	}
	head := []string{title + "  " + stateStyle(attention.Error).Bold(true).Render(word)}
	if it.showProject { // which project, across every project
		head = append(head, chipLines(m.chips(it), w)...)
	}
	head = append(head, sErr.Render(wrap("! "+setupError(it.ws), w)), sBold.Render(wrap(text, w)))
	header := strings.Join(head, "\n")
	bodyH := h - lipgloss.Height(header) - 2
	body := sDim.Render("loading…")
	if d := m.details[it.wsID]; d != nil {
		out := strings.Split(strings.TrimRight(strings.ReplaceAll(d.setup, "\r", ""), "\n"), "\n")
		switch {
		case d.setupGone:
			out = []string{"(the output is gone: terminals end with the daemon; u runs setup again)"}
		case strings.TrimSpace(d.setup) == "":
			out = []string{"(the setup script printed nothing)"}
		}
		var lines []string
		for _, l := range out {
			lines = append(lines, strings.Split(wrap(l, w), "\n")...)
		}
		if len(lines) > bodyH {
			lines = lines[len(lines)-bodyH:]
		}
		body = sDim.Render("setup output:") + "\n" + strings.Join(lines, "\n")
	}
	return header + "\n" + lipgloss.NewStyle().Foreground(cBorder).Render(strings.Repeat("─", w)) + "\n" + body
}

// ---- board ----

// boardView is the Board: the scope's most urgent workspaces side by
// side, a rule under them that counts the rest.
func (m *Model) boardView(h int) string {
	its := m.boardItems()
	if len(its) == 0 {
		return sDim.Render("no workspaces")
	}
	n := min(len(its), 4)
	cols := clamp(m.width/38, 1, n)
	rows := (n + cols - 1) / cols
	panesH := h - 1
	paneH := (panesH - (rows - 1)) / rows // rows plus the rules between them
	paneW := (m.width - (cols - 1)) / cols
	var gridRows []string
	for r := 0; r < rows; r++ {
		var cells []string
		for c := 0; c < cols; c++ {
			i := r*cols + c
			if i >= n {
				cells = append(cells, strings.Repeat(" ", paneW))
				continue
			}
			it := its[i]
			it.showProject = m.scope == "" // across every project the chip line starts with it
			pane := fit(m.sessionPane(it, paneW, paneH, i == m.boardSel), paneW, paneH)
			cells = append(cells, pane)
			if c < cols-1 {
				cells = append(cells, vrule(paneH))
			}
		}
		gridRows = append(gridRows, lipgloss.JoinHorizontal(lipgloss.Top, cells...))
		if r < rows-1 {
			gridRows = append(gridRows, lipgloss.NewStyle().Foreground(cBorder).Render(strings.Repeat("─", m.width)))
		}
	}
	grid := fit(strings.Join(gridRows, "\n"), m.width, panesH)
	border := lipgloss.NewStyle().Foreground(cBorder)
	rule := border.Render(strings.Repeat("━", m.width))
	if len(its) > 4 {
		// The note sits inside the rule, which keeps it from being cut off.
		more := " " + m.boardRest(its[4:]) + " "
		if lipgloss.Width(more)+3 <= m.width {
			rule = border.Render("━━━") + sDim.Render(more) + border.Render(strings.Repeat("━", m.width-3-lipgloss.Width(more)))
		}
	}
	return grid + "\n" + rule
}

// boardRest counts the workspaces the Board has no pane for and says
// where they are: narrowed, under the project in the Inbox; across every
// project, in which projects, and what ] narrows to.
func (m *Model) boardRest(rest []item) string {
	more := "+" + plural(len(rest), "more workspace")
	if m.scope != "" {
		return more + " – in the Inbox under " + m.scope
	}
	var in []string
	for _, id := range m.projectIDs() {
		if slices.ContainsFunc(rest, func(it item) bool { return it.projectID == id }) {
			in = append(in, id)
		}
	}
	if ids := m.projectIDs(); len(ids) > 0 {
		more += " in " + andList(in) + " – ] narrows to " + ids[0]
	}
	return more
}

// metaLine names the agent's harness with its version and how it is
// billed (§2.7); an API key stands out because it is billed per use (§9).
func metaLine(s store.Session) string {
	meta := sDim.Render(strings.TrimSpace(s.Harness+" "+harness.ShortVersion(s.AdapterVersion, s.HarnessVersion)) + " · ")
	if s.AuthMode == "api_key" {
		return meta + sWarn.Render("API key $")
	}
	return meta + sDim.Render(s.AuthMode)
}

// ---- diff ----

// diffFile is one file of the rendered diff: where it starts and how much
// it changes.
type diffFile struct {
	line     int // index into the rendered lines
	repo     string
	path     string
	add, del int
}

// renderDiff draws the diffs; a hunk head names the turns that wrote it,
// dim: "turn 3" for the current run's, "earlier run" for another run's of
// the workspace (Hunk.TurnRefs carries each turn's session, since seqs
// count per session).
func renderDiff(diffs []workspace.RepoDiff, turns turnNames, head string) ([]string, []diffFile) {
	var out []string
	var files []diffFile
	add := lipgloss.NewStyle().Foreground(cGreen)
	del := lipgloss.NewStyle().Foreground(cRed)
	hunk := lipgloss.NewStyle().Foreground(cCyan)
	for _, d := range diffs {
		wrote := hunkTurns(d.Hunks, turns)
		what := fmt.Sprintf("%s ← %s", d.Base, cmp.Or(d.Branch, "working tree"))
		if head != "" {
			what = head
		}
		out = append(out, sAccent.Render("■ "+d.Repo+"  "+what))
		if d.Error != "" {
			out = append(out, sErr.Render("  "+d.Error), "")
			continue
		}
		if len(d.Files) == 0 {
			out = append(out, sDim.Render("  no changes"), "")
			continue
		}
		for _, l := range strings.Split(strings.TrimRight(d.Patch, "\n"), "\n") {
			l = strings.ReplaceAll(l, "\t", "    ")
			switch {
			case strings.HasPrefix(l, "diff --git"):
				path := l
				if i := strings.LastIndex(l, " b/"); i >= 0 {
					path = l[i+3:]
				}
				files = append(files, diffFile{line: len(out), repo: d.Repo, path: path})
				out = append(out, sBold.Render(l))
			case strings.HasPrefix(l, "+++"), strings.HasPrefix(l, "---"):
				out = append(out, sBold.Render(l))
			case strings.HasPrefix(l, "@@"):
				head := hunk.Render(l)
				if n := len(files); n > 0 {
					if o, nw, ok := hunkStarts(l); ok && wrote[hunkKey{files[n-1].path, o, nw}] != "" {
						head += sDim.Render("  " + wrote[hunkKey{files[n-1].path, o, nw}])
					}
				}
				out = append(out, head)
			case strings.HasPrefix(l, "+"):
				if n := len(files); n > 0 {
					files[n-1].add++
				}
				out = append(out, add.Render(l))
			case strings.HasPrefix(l, "-"):
				if n := len(files); n > 0 {
					files[n-1].del++
				}
				out = append(out, del.Render(l))
			default:
				out = append(out, l)
			}
		}
		if d.Truncated {
			out = append(out, sDim.Render("… patch truncated"))
		}
		out = append(out, "")
	}
	return out, files
}

// hunkKey finds a hunk of a patch: its file and where it starts.
type hunkKey struct {
	path         string
	oldAt, newAt int
}

// hunkTurns words which turns wrote each hunk: "turn 3", "turns 2, 5",
// "turn 2 · earlier run". Only TurnRefs count: a daemon that sends the
// bare seqs alone cannot tell the runs apart, so its hunks stay unnamed.
func hunkTurns(hunks []workspace.Hunk, turns turnNames) map[hunkKey]string {
	if turns.session == "" || len(hunks) == 0 {
		return nil
	}
	out := map[hunkKey]string{}
	for _, h := range hunks {
		var nums []int
		earlier := false
		for _, r := range h.TurnRefs {
			if r.Session != turns.session {
				earlier = true
			} else if n := turns.number[r.Seq]; n > 0 && !slices.Contains(nums, n) {
				nums = append(nums, n)
			}
		}
		var parts []string
		if len(nums) > 0 {
			slices.Sort(nums)
			words := make([]string, len(nums))
			for i, n := range nums {
				words[i] = strconv.Itoa(n)
			}
			label := "turn "
			if len(nums) > 1 {
				label = "turns "
			}
			parts = append(parts, label+strings.Join(words, ", "))
		}
		if earlier {
			parts = append(parts, "earlier run")
		}
		if len(parts) > 0 {
			out[hunkKey{h.Path, h.OldStart, h.NewStart}] = strings.Join(parts, " · ")
		}
	}
	return out
}

// hunkStarts reads where a hunk starts from its head "@@ -a,b +c,d @@".
func hunkStarts(l string) (oldAt, newAt int, ok bool) {
	f := strings.Fields(l)
	if len(f) < 3 || !strings.HasPrefix(f[1], "-") || !strings.HasPrefix(f[2], "+") {
		return 0, 0, false
	}
	start := func(s string) (int, bool) {
		a, _, _ := strings.Cut(s[1:], ",")
		n, err := strconv.Atoi(a)
		return n, err == nil
	}
	o, ok1 := start(f[1])
	n, ok2 := start(f[2])
	return o, n, ok1 && ok2
}

func (m *Model) diffView(h int) string {
	if m.sidePanel() {
		return m.diffPanelView(h)
	}
	wide := m.width >= 100 && (len(m.diffFiles) > 0 || m.diffRail != nil) // the rail and the files beside the patch
	where := m.diffPosition(h - 1)
	if r := m.diffRail; r != nil {
		where = r.word(!wide) + " · " + where
	}
	title := sBold.Render(m.diffTitle) + sDim.Render(" · "+where)
	lines := []string{truncate(title, m.width)}
	patchW := m.width
	var side []string
	if wide {
		sideW := min(40, m.width/3)
		patchW = m.width - sideW - 1
		if r := m.diffRail; r != nil {
			side = append(r.lines(sideW), "")
		}
		side = append(side, m.diffSidebar(sideW, h-1-len(side))...)
	}
	end := min(len(m.diffLines), m.diffScroll+h-1)
	var patch []string
	for _, l := range m.diffLines[min(m.diffScroll, end):end] {
		patch = append(patch, truncate(l, patchW))
	}
	return m.diffJoin(lines, side, patch, h)
}

// diffPanelView is the diff view with a panel under the file list
// (History or the Timeline): the turn rail folds away, the right side
// shows what the panel picked; below 100 columns the panel takes the
// whole width.
func (m *Model) diffPanelView(h int) string {
	where, narrow, side, paneLines, scroll := m.histWhere, m.histNarrow, m.histSide, m.histPaneLines, 0
	if t := m.tl; t != nil {
		where = func(int) string { return m.tlWhere() }
		narrow, side, paneLines, scroll = m.tlNarrow, m.tlSide, m.tlPaneLines, t.scroll
	} else {
		scroll = m.hist.scroll
	}
	title := sBold.Render(m.diffTitle) + sDim.Render(" · "+where(h-1))
	lines := []string{truncate(title, m.width)}
	if m.width < 100 {
		return strings.Join(append(lines, narrow(m.width, h-1)...), "\n")
	}
	sideW := min(40, m.width/3)
	patchW := m.width - sideW - 1
	pane := paneLines(patchW)
	top := clamp(scroll, 0, max(0, len(pane)-(h-1)))
	return m.diffJoin(lines, side(sideW, h-1), pane[top:min(len(pane), top+h-1)], h)
}

// diffJoin puts the side column, a rule and the patch side by side under
// the title lines; without a side column the patch takes the width.
func (m *Model) diffJoin(lines, side, patch []string, h int) string {
	if side == nil {
		return strings.Join(append(lines, patch...), "\n")
	}
	sideW := min(40, m.width/3)
	sep := lipgloss.NewStyle().Foreground(cBorder).Render(strings.TrimSuffix(strings.Repeat("│\n", h-1), "\n"))
	body := lipgloss.JoinHorizontal(lipgloss.Top, fit(strings.Join(side, "\n"), sideW, h-1), sep, fit(strings.Join(patch, "\n"), m.width-sideW-1, h-1))
	return strings.Join(lines, "\n") + "\n" + body
}

// diffPosition says where the view is: the file, its number and the
// line range shown.
func (m *Model) diffPosition(h int) string {
	n := len(m.diffLines)
	if n == 0 {
		return "no changes"
	}
	pos := fmt.Sprintf("lines %d–%d of %d", m.diffScroll+1, min(n, m.diffScroll+h), n)
	if i := m.currentFile(); i >= 0 {
		f := m.diffFiles[i]
		return fmt.Sprintf("file %d of %d: %s · %s", i+1, len(m.diffFiles), f.path, pos)
	}
	return plural(len(m.diffFiles), "file") + " · " + pos
}

// diffSidebar lists the files by repo with their size; the current one is
// marked.
func (m *Model) diffSidebar(w, h int) []string {
	var out []string
	cur, repo, curLine := m.currentFile(), "", 0
	for i, f := range m.diffFiles {
		if f.repo != repo {
			repo = f.repo
			out = append(out, sSection.Render(truncate(repo, w)))
		}
		var counts []string
		if f.add > 0 {
			counts = append(counts, fmt.Sprintf("+%d", f.add))
		}
		if f.del > 0 {
			counts = append(counts, fmt.Sprintf("−%d", f.del))
		}
		stat := strings.Join(counts, " ")
		name := truncateLeft(f.path, w-2-lipgloss.Width(stat)-1)
		row := padRight(name, w-2-lipgloss.Width(stat)) + stat
		if i == cur {
			curLine = len(out)
			out = append(out, sSel.Render("› "+row))
		} else {
			out = append(out, "  "+row)
		}
	}
	if h > 0 && curLine >= h { // keep the current file in view
		out = out[curLine-h+1:]
	}
	return out
}

// ---- help ----

// helpColMin is the narrowest column help lays its sections out in;
// helpGap the space between columns.
const (
	helpColMin = 56
	helpGap    = 4
)

// helpFrameMax is the widest help's frame gets: two columns of keys.
const helpFrameMax = 124

// helpOverlay: help stands in a frame over the view it was opened from; below 80 columns, or very short, it takes the screen.
func (m *Model) helpOverlay() bool { return m.width >= 80 && m.height >= 12 }

// helpFrame is the frame's size: four cells in from each side at most
// helpFrameMax wide, one line below the header and above the footer.
func (m *Model) helpFrame() (w, h int) {
	return min(m.width-8, helpFrameMax), m.height - 4
}

// helpPage is help's lines below its title, laid out for the width it
// has, and how many of them fit at once: in the frame, its edges and
// title take three lines; full screen, header, title and footer one each.
func (m *Model) helpPage() ([]string, int) {
	if m.helpOverlay() {
		fw, fh := m.helpFrame()
		return helpLines(fw-4, helpFirst(m.helpScope()), m.hiddenRow), max(1, fh-3)
	}
	return helpLines(m.width, helpFirst(m.helpScope()), m.hiddenRow), max(1, m.height-3)
}

// helpOverView is help's frame over the view it came from, which keeps its
// text but loses its colours (dim: a terminal cannot blend).
func (m *Model) helpOverView(h int) string {
	saved := m.view
	m.view = m.helpFrom // the view draws as it would without help
	bg := strings.Split(fit(m.body(h), m.width, h), "\n")
	m.view = saved
	for i, l := range bg {
		bg[i] = sDim.Render(ansi.Strip(l))
	}
	fw, _ := m.helpFrame()
	return strings.Join(overlay(bg, m.helpBox(fw), 1, (m.width-fw)/2), "\n")
}

// helpBox is help in its frame: the title with the view whose keys come
// first, then the lines from helpScroll on; shorter help, a shorter frame.
func (m *Model) helpBox(w int) []string {
	inner := w - 4
	lines, rows := m.helpPage()
	top := clamp(m.helpScroll, 0, max(0, len(lines)-rows))
	shown := lines[top:min(len(lines), top+rows)]
	edge := sDim.Render("│")
	row := func(l string) string { return edge + " " + padRight(truncate(l, inner), inner) + " " + edge }
	title, note := sAccent.Render("sulky ui – keys"), ""
	if sc := m.helpScope(); sc != "" {
		note = string(sc) + " keys first"
	}
	head := title + strings.Repeat(" ", max(1, inner-lipgloss.Width(title)-lipgloss.Width(note))) + sDim.Render(note)
	out := []string{sDim.Render("┌" + strings.Repeat("╶", w-2) + "┐"), row(head)}
	for _, l := range shown {
		out = append(out, row(l))
	}
	return append(out, sDim.Render("└"+strings.Repeat("╶", w-2)+"┘"))
}

// helpView is help from keyTable: its title, then the lines from
// helpScroll on.
func (m *Model) helpView(h int) string {
	lines, rows := m.helpPage()
	rows = min(rows, max(0, h-1))
	top := clamp(m.helpScroll, 0, max(0, len(lines)-rows))
	return sAccent.Render("sulky ui – keys") + "\n" + strings.Join(lines[top:min(len(lines), top+rows)], "\n")
}

// helpFooter says how help closes and, when it is taller than the
// terminal, how it scrolls and where it is.
func (m *Model) helpFooter() string {
	lines, rows := m.helpPage()
	if len(lines) <= rows {
		return truncate(sBold.Render(hint(scopeHelp, "esc")), m.width)
	}
	top := clamp(m.helpScroll, 0, len(lines)-rows)
	where := fmt.Sprintf("lines %d–%d of %d", top+1, min(len(lines), top+rows), len(lines))
	return truncate(sBold.Render(hint(scopeHelp, "esc"))+sDim.Render("   "+where+" · "+hints(scopeHelp, "j", "space", "g")), m.width)
}

// hints joins the scope's hints for keys: "j/k scroll · g/G top/end".
func hints(sc keyScope, keys ...string) string {
	var out []string
	for _, k := range keys {
		out = append(out, hint(sc, k))
	}
	return strings.Join(out, " · ")
}

// helpLines lays keyTable's sections out in as many columns of at least
// helpColMin cells as fit (up to three), each column about as tall as
// the others; a section stays in one column. The sections in first come
// first, in a band of their own, so they fill the first screen; the rest
// follow in the table's order.
func helpLines(w int, first []string, hidden func(keyRow) bool) []string {
	cols := 1
	for cols < 3 && w >= (cols+1)*helpColMin+cols*helpGap {
		cols++
	}
	colW := (w - (cols-1)*helpGap) / cols
	keyW := 0
	for _, r := range keyTable {
		keyW = max(keyW, lipgloss.Width(r.show))
	}
	keyW = min(keyW, max(4, colW/4))
	var lead, rest [][]string
	for _, sec := range keySections() {
		if slices.Contains(first, sec) {
			lead = append(lead, helpSection(sec, colW, keyW, hidden))
		} else {
			rest = append(rest, helpSection(sec, colW, keyW, hidden))
		}
	}
	var out []string
	for _, band := range [][][]string{lead, rest} {
		if len(band) > 0 {
			out = append(out, helpBand(band, cols, colW)...)
		}
	}
	return out
}

// helpBand sets blocks side by side in cols balanced columns of colW
// cells.
func helpBand(blocks [][]string, cols, colW int) []string {
	var columns [][]string
	for _, group := range balance(blocks, cols) {
		var col []string
		for _, b := range group {
			col = append(col, "")
			col = append(col, b...)
		}
		columns = append(columns, col)
	}
	height := 0
	for _, c := range columns {
		height = max(height, len(c))
	}
	out := make([]string, height)
	for i := range out {
		var b strings.Builder
		for j, c := range columns {
			l := ""
			if i < len(c) {
				l = c[i]
			}
			if j < len(columns)-1 {
				l = padRight(l, colW) + strings.Repeat(" ", helpGap)
			}
			b.WriteString(l)
		}
		out[i] = strings.TrimRight(b.String(), " ")
	}
	return out
}

// viewScopes are the views help can be opened from and their keys' scope.
var viewScopes = map[view]keyScope{viewOverview: scopeOverview, viewBoard: scopeBoard, viewGit: scopeGit, viewActivity: scopeActivity, viewDiff: scopeDiff, viewOptions: scopeOptions,
	viewTerminals: scopeTerminals, viewSubagents: scopeSubagents, viewSubagent: scopeSubagent, viewRewind: scopeRewind, viewOutline: scopeOutline, viewTasks: scopeTasks, viewPlan: scopePlan, viewPrune: scopePrune, viewQuestion: scopeQuestion}

// helpScope is the scope of the keys help was opened over: the view's, or
// History's or the Timeline's in the diff view while it shows.
func (m *Model) helpScope() keyScope {
	if m.helpFrom == viewDiff && m.hist != nil {
		return scopeHistory
	}
	if m.helpFrom == viewDiff && m.tl != nil {
		return scopeTimeline
	}
	if m.helpFrom == viewPlan && m.plan != nil && m.plan.out != nil {
		return scopeOutput
	}
	if m.helpFrom == viewPlan && m.plan != nil && m.plan.turn != nil {
		return scopeTurn
	}
	if it, ok := m.selected(); ok && it.session != nil && m.walkSel(it) != "" {
		return scopeWalk
	}
	return viewScopes[m.helpFrom]
}

// helpFirst is the sections with keys of the scope help was opened over.
func helpFirst(sc keyScope) []string {
	var out []string
	for _, r := range keyTable {
		if r.in(sc) && !slices.Contains(out, r.section) {
			out = append(out, r.section)
		}
	}
	return out
}

// helpSection is a section's title and rows, its descriptions wrapped to
// the column.
func helpSection(sec string, w, keyW int, hidden func(keyRow) bool) []string {
	out := []string{sSection.Render(sec)}
	descW := max(10, w-2-keyW-1)
	for _, r := range keyTable {
		if r.section != sec || hidden(r) {
			continue
		}
		for i, l := range strings.Split(ansi.Wrap(r.what, descW, ""), "\n") {
			l = truncate(strings.TrimSpace(l), descW)
			if i == 0 {
				out = append(out, "  "+sBold.Render(cell(r.show, keyW))+" "+l)
			} else {
				out = append(out, strings.Repeat(" ", 2+keyW+1)+l)
			}
		}
	}
	return out
}

// balance splits blocks, in order, into n groups whose tallest is as
// short as it can be (a blank line stands before each block).
func balance(blocks [][]string, n int) [][][]string {
	if n <= 1 || len(blocks) <= 1 {
		return [][][]string{blocks}
	}
	tall := func(bs [][]string) int {
		h := 0
		for _, b := range bs {
			h += 1 + len(b)
		}
		return h
	}
	var best [][][]string
	bestH := -1
	for i := 1; i < len(blocks); i++ {
		rest := balance(blocks[i:], n-1)
		h := tall(blocks[:i])
		for _, g := range rest {
			h = max(h, tall(g))
		}
		if bestH < 0 || h < bestH {
			best, bestH = append([][][]string{blocks[:i]}, rest...), h
		}
	}
	return best
}

// ---- text helpers ----

// vrule is a vertical rule of exactly h lines.
func vrule(h int) string {
	return lipgloss.NewStyle().Foreground(cBorder).Render(strings.TrimSuffix(strings.Repeat("│\n", h), "\n"))
}

// noColor reports whether the terminal shows no styles at all (NO_COLOR,
// TERM=dumb): then reverse video and bold are gone as well.
func noColor() bool { return profile <= colorprofile.ASCII }

// shortRef fits "project/workspace" into w cells by cutting the project
// name first, so the workspace stays readable.
func shortRef(ref string, w int) string {
	if lipgloss.Width(ref) <= w {
		return ref
	}
	proj, ws, ok := strings.Cut(ref, "/")
	if !ok {
		return truncate(ref, w)
	}
	// Keep at least the start of the project, then as much of the
	// workspace as fits.
	keep := max(min(lipgloss.Width(proj), 10), w-lipgloss.Width(ws)-1)
	return truncate(proj, keep) + "/" + truncate(ws, w-min(keep, lipgloss.Width(proj))-1)
}

// wrap fits s into lines of w cells, padded to w. It wraps with cellbuf as
// Lip Gloss v1 did: v2 wraps with ansi.Wrap, whose line can run past w when
// a hyphen after a space ends it ("npm test --").
func wrap(s string, w int) string {
	if w <= 0 {
		return s
	}
	return lipgloss.NewStyle().Width(w).Render(cellbuf.Wrap(s, w, ""))
}

// truncate cuts s to w cells. A width of zero or less shows nothing: a
// column that is gone prints no text.
func truncate(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= w {
		return s
	}
	return ansi.Truncate(s, w, "…")
}

// truncateAt cuts s to w cells with s's visible width already measured: a
// caller that measured the line once (fit, cell) passes the width along
// instead of measuring the line again inside truncate.
func truncateAt(s string, w, width int) string {
	if w <= 0 {
		return ""
	}
	if width <= w {
		return s
	}
	return ansi.Truncate(s, w, "…")
}

// cell fits plain text into a column of w terminal cells (cut or padded),
// so it can be styled afterwards without breaking alignment.
func cell(s string, w int) string {
	width := lipgloss.Width(s)
	if width <= w {
		return padRightAt(s, w, width)
	}
	t := truncateAt(s, w, width)
	return padRightAt(t, w, lipgloss.Width(t))
}

func padRight(s string, w int) string {
	return padRightAt(s, w, lipgloss.Width(s))
}

// padRightAt pads s to w cells with s's visible width already measured.
func padRightAt(s string, w, width int) string {
	if d := w - width; d > 0 {
		return s + strings.Repeat(" ", d)
	}
	return s
}

// fit pads/crops a block to exactly w×h. Every line is measured once: the
// width decides the cut and the padding, and a cut line is measured again
// only because a wide rune at the edge can leave it a cell short.
func fit(s string, w, h int) string {
	h = max(0, h)
	lines := strings.Split(s, "\n")
	if len(lines) > h {
		lines = lines[:h]
	}
	for i, l := range lines {
		lw := lipgloss.Width(l)
		if lw > w {
			l = ansi.Truncate(l, w, "…")
			lw = lipgloss.Width(l)
		}
		if d := w - lw; d > 0 {
			l += strings.Repeat(" ", d)
		}
		lines[i] = l
	}
	for len(lines) < h {
		lines = append(lines, strings.Repeat(" ", w))
	}
	return strings.Join(lines, "\n")
}

// overlay draws box over bg, its first line at line top and cell left:
// each line of box replaces as many cells of bg's line as it is wide.
// Both are cut by visible width, so neither breaks the other's styles.
func overlay(bg, box []string, top, left int) []string {
	out := slices.Clone(bg)
	for i, b := range box {
		j := top + i
		if j < 0 || j >= len(out) {
			continue
		}
		l := padRight(out[j], left)
		lead := ansi.Truncate(l, left, "")
		if strings.Contains(lead, "\x1b") {
			lead += ansi.ResetStyle // a style cut open must not run into the box
		}
		out[j] = lead + b + ansi.TruncateLeft(l, left+lipgloss.Width(b), "")
	}
	return out
}

// truncateLeft cuts the start of s ("…/deep/file.ts") so the end stays
// readable.
func truncateLeft(s string, w int) string {
	if w <= 1 || lipgloss.Width(s) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && lipgloss.Width(string(r))+1 > w {
		r = r[1:]
	}
	return "…" + string(r)
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
