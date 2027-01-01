package tui

import (
	"cmp"
	"fmt"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

// A question the agent asks with choices (an approval whose Question is
// set, board 931): the pane says it like an approval (⏸ Choose and the
// question, its options in one dim line), a opens a small form in the
// pane's place, x skips it. In the form digits pick (toggle in a multiple
// choice), ↑/↓ move the cursor line, space picks or toggles it, o types
// into the free-text field, ←/→ go between questions, ↩ goes on and sends
// after the last, x skips the whole request, esc closes the form and the
// question stays open.
//
// An MCP server or Claude Code itself asks the same way, named: "linear
// asks · MCP server". Two asks have no fields (board 937): a confirmation
// (↩ continues, x declines) and a page to open (o opens it in the
// browser and answers; nothing opens on its own).

// questionOf is the item's first approval when it is a question.
func questionOf(it item) (store.Approval, bool) {
	if len(it.approvals) > 0 && it.approvals[0].Question != nil && len(it.approvals[0].Question.Fields) > 0 {
		return it.approvals[0], true
	}
	return store.Approval{}, false
}

// sessionHarness is the harness of the item's session, "" without one.
func sessionHarness(it item) string {
	if it.session == nil {
		return ""
	}
	return it.session.Harness
}

// questionWord is the Inbox's label of an open question.
func questionWord(a store.Approval) string {
	switch q := a.Question; {
	case q.Link != nil:
		return "OPEN PAGE"
	case q.Confirm:
		return "CONFIRM"
	}
	return "CHOOSE"
}

// withWho puts who asks before the words: "linear: Which team?"; the
// agent's own questions (who "") stay as they are.
func withWho(who, text string) string {
	if who == "" {
		return text
	}
	return who + ": " + text
}

// questionOptions is a field's options in one line: "1 Per order · 2 Per
// line item · other".
func questionOptions(f acp.QuestionField) string {
	var parts []string
	switch f.Kind {
	case acp.FieldBool:
		parts = []string{"1 yes", "2 no"}
	case acp.FieldText, acp.FieldNumber:
		parts = []string{"your answer"}
	}
	for i, o := range f.Options {
		parts = append(parts, fmt.Sprintf("%d %s", i+1, o.Label))
	}
	if f.Other != nil {
		parts = append(parts, "other")
	}
	return strings.Join(parts, " · ")
}

// questionRowText is the question as the Inbox's second line says it:
// "Where should tax be rounded? · 3 options", "3 questions · Which
// regions first?".
//
// A question somebody else asks says who: "linear: Which team gets the
// issue? · 3 options"; a confirmation "linear: Create the issue?"; a page
// "linear: linear.app".
func questionRowText(a store.Approval, harness string) string {
	q, who := a.Question, a.Question.Asker(harness)
	fs := q.Fields
	switch {
	case q.Link != nil:
		return withWho(who, q.Link.Host)
	case q.Confirm:
		return withWho(who, cmp.Or(q.Message, a.Title))
	case len(fs) > 1:
		return withWho(who, fmt.Sprintf("%d questions · %s", len(fs), askedText(q)))
	}
	if n := len(fs[0].Options); n > 0 {
		return withWho(who, fmt.Sprintf("%s · %d %s", askedText(q), n, pluralWord(n, "option")))
	}
	return withWho(who, askedText(q))
}

// askedText is what the question asks: an MCP server's message above its
// fields, else the first field's question.
func askedText(q *acp.Question) string {
	return cmp.Or(q.Message, questionText(q.Fields[0]))
}

func questionText(f acp.QuestionField) string {
	return cmp.Or(f.Question, f.Title, f.ID)
}

// questionForm is the open form (viewQuestion). It keeps the question as
// it was opened; whether it is still open comes from the model each time.
type questionForm struct {
	ref        string
	approvalID string
	harness    string
	q          acp.Question
	step       int // the field shown
	cursor     int // the option row; len(options) is the free-text row
	picks      map[string][]string
	texts      map[string]string // text and number fields, and the free text of choices
	editing    bool              // typing into texts
	err        string            // why ↩ did not go on
}

func (m *Model) questionOpen(it item) tea.Cmd {
	a, ok := questionOf(it)
	if !ok {
		return flash("no question waits here", true)
	}
	m.qf = &questionForm{ref: it.ref, approvalID: a.ID, q: *a.Question, picks: map[string][]string{}, texts: map[string]string{}}
	if it.session != nil {
		m.qf.harness = it.session.Harness
	}
	m.qf.enter()
	m.overlayFrom, m.view = m.view, viewQuestion
	return nil
}

func (m *Model) questionClose() tea.Cmd {
	m.qf = nil
	m.view = m.overlayFrom
	return m.afterSelection()
}

// questionLive is the item the form answers, while its question is open.
func (m *Model) questionLive() (item, bool) {
	if m.qf == nil {
		return item{}, false
	}
	it, ok := m.itemByRef(m.qf.ref)
	if !ok {
		return it, false
	}
	return it, slices.ContainsFunc(it.approvals, func(a store.Approval) bool { return a.ID == m.qf.approvalID })
}

func (f *questionForm) field() acp.QuestionField { return f.q.Fields[f.step] }

// rows is how many rows the cursor walks in the shown field.
func (f *questionForm) rows() int {
	fl := f.field()
	switch fl.Kind {
	case acp.FieldBool:
		return 2
	case acp.FieldText, acp.FieldNumber:
		return 1
	}
	n := len(fl.Options)
	if fl.Other != nil {
		n++
	}
	return n
}

// enter sets the cursor on a field just shown: on its pick, and straight
// into typing for a text field.
func (f *questionForm) enter() {
	fl := f.field()
	f.cursor, f.err = 0, ""
	if p := f.picks[fl.ID]; len(p) > 0 && fl.Kind == acp.FieldChoice {
		f.cursor = max(0, slices.IndexFunc(fl.Options, func(o acp.QuestionOption) bool { return o.Value == p[0] }))
	}
	f.editing = fl.Kind == acp.FieldText || fl.Kind == acp.FieldNumber
}

// textID is where typing goes: the field itself, or its free text.
func (f *questionForm) textID() string {
	fl := f.field()
	if fl.Other != nil && (fl.Kind == acp.FieldChoice || fl.Kind == acp.FieldMulti) {
		return fl.Other.ID
	}
	return fl.ID
}

// pick picks (or, in a multiple choice, toggles) row i.
func (f *questionForm) pick(i int) {
	fl := f.field()
	f.cursor, f.err = i, ""
	switch fl.Kind {
	case acp.FieldBool:
		f.picks[fl.ID] = []string{[]string{"yes", "no"}[i]}
	case acp.FieldChoice:
		if i < len(fl.Options) {
			f.picks[fl.ID] = []string{fl.Options[i].Value}
		} else {
			f.editing = true
		}
	case acp.FieldMulti:
		if i >= len(fl.Options) {
			f.editing = true
			return
		}
		v := fl.Options[i].Value
		if j := slices.Index(f.picks[fl.ID], v); j >= 0 {
			f.picks[fl.ID] = slices.Delete(f.picks[fl.ID], j, j+1)
		} else {
			f.picks[fl.ID] = append(f.picks[fl.ID], v)
		}
	}
}

// missing says why the shown field cannot be left yet: a required one
// without an answer.
func (f *questionForm) missing() string {
	fl := f.field()
	if !fl.Required {
		return ""
	}
	switch fl.Kind {
	case acp.FieldText, acp.FieldNumber:
		if strings.TrimSpace(f.texts[fl.ID]) == "" {
			return "↩ needs an answer first"
		}
	default:
		if len(f.picks[fl.ID]) == 0 {
			return "↩ needs a pick first"
		}
	}
	return ""
}

// answers is the form as approval.answer takes it.
func (f *questionForm) answers() (map[string]any, error) {
	out := map[string]any{}
	for _, fl := range f.q.Fields {
		switch p := f.picks[fl.ID]; fl.Kind {
		case acp.FieldChoice:
			if len(p) > 0 {
				out[fl.ID] = p[0]
			}
		case acp.FieldMulti:
			if len(p) > 0 {
				out[fl.ID] = p
			}
		case acp.FieldBool:
			if len(p) > 0 {
				out[fl.ID] = p[0] == "yes"
			}
		case acp.FieldText:
			if t := strings.TrimSpace(f.texts[fl.ID]); t != "" {
				out[fl.ID] = t
			}
		case acp.FieldNumber:
			if t := strings.TrimSpace(f.texts[fl.ID]); t != "" {
				n, err := strconv.ParseFloat(t, 64)
				if err != nil {
					return nil, fmt.Errorf("%s: %q is no number", questionText(fl), t)
				}
				out[fl.ID] = n
			}
		}
		if fl.Other != nil {
			if t := strings.TrimSpace(f.texts[fl.Other.ID]); t != "" {
				out[fl.Other.ID] = t
			}
		}
	}
	return out, nil
}

// questionKey takes the keys of the form.
func (m *Model) questionKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := k.String()
	f := m.qf
	if key == "ctrl+c" {
		return m, tea.Quit
	}
	if f == nil {
		return m, m.questionClose()
	}
	if _, open := m.questionLive(); !open {
		if key == "esc" || key == "q" {
			return m, m.questionClose()
		}
		return m, flash("this question is no longer open – esc closes", true)
	}
	if f.q.Confirm || f.q.Link != nil {
		return m.questionSyntheticKey(key)
	}
	if f.editing {
		id := f.textID()
		switch key {
		case "esc":
			if fl := f.field(); fl.Kind == acp.FieldText || fl.Kind == acp.FieldNumber {
				return m, m.questionClose() // nothing else to leave
			}
			f.editing = false
		case "enter":
			if fl := f.field(); fl.Kind == acp.FieldText || fl.Kind == acp.FieldNumber {
				return m, m.questionNext()
			}
			f.editing = false
		case "backspace":
			if r := []rune(f.texts[id]); len(r) > 0 {
				f.texts[id] = string(r[:len(r)-1])
			}
		case "ctrl+u":
			f.texts[id] = ""
		case "left", "right":
			if fl := f.field(); fl.Kind == acp.FieldText || fl.Kind == acp.FieldNumber {
				return m, m.questionStep(map[string]int{"left": -1, "right": 1}[key])
			}
		case "space":
			f.texts[id] += " "
		default:
			if t := k.Text; t != "" {
				f.texts[id] += t
			}
		}
		return m, nil
	}
	switch key {
	case "esc", "q":
		return m, m.questionClose()
	case "j", "down":
		f.cursor = min(f.cursor+1, f.rows()-1)
	case "k", "up":
		f.cursor = max(f.cursor-1, 0)
	case "space":
		f.pick(f.cursor)
	case "o":
		if f.field().Other == nil {
			return m, flash("this question takes no text of your own", true)
		}
		f.cursor, f.editing = f.rows()-1, true
	case "h", "left":
		return m, m.questionStep(-1)
	case "l", "right":
		return m, m.questionStep(1)
	case "enter":
		if fl := f.field(); fl.Kind == acp.FieldChoice && f.cursor < len(fl.Options) && len(f.picks[fl.ID]) == 0 {
			f.pick(f.cursor) // ↩ on an option picks it, as a click would
		}
		return m, m.questionNext()
	case "x":
		it, _ := m.questionLive()
		return m, m.questionSkip(it)
	default:
		if n, err := strconv.Atoi(key); err == nil && n >= 1 && n <= 9 {
			if n > f.rows() || (f.field().Other != nil && n == f.rows()) {
				return m, flash(fmt.Sprintf("the question has %d options, not %d", f.rows()-boolInt(f.field().Other != nil), n), true)
			}
			f.pick(n - 1)
		}
	}
	return m, nil
}

// questionSyntheticKey takes the keys of a confirmation and a page: ↩
// continues a confirmation; o opens a page and answers; x declines; esc
// closes the form and the question stays open.
func (m *Model) questionSyntheticKey(key string) (tea.Model, tea.Cmd) {
	f := m.qf
	switch key {
	case "esc", "q":
		return m, m.questionClose()
	case "x":
		it, _ := m.questionLive()
		return m, m.questionSkip(it)
	case "enter":
		if f.q.Confirm {
			return m, m.questionSend(map[string]any{}, nil)
		}
		return m, flash("o opens the page in your browser and answers – nothing opens on its own", true)
	case "o":
		if f.q.Link != nil {
			return m, m.questionOpenLink()
		}
	}
	return m, nil
}

// questionStep goes to the previous or next question.
func (m *Model) questionStep(d int) tea.Cmd {
	f := m.qf
	if d > 0 {
		if why := f.missing(); why != "" {
			f.err = why
			return nil
		}
	}
	if s := f.step + d; s >= 0 && s < len(f.q.Fields) {
		f.step = s
		f.enter()
	}
	return nil
}

// questionNext is ↩: the next question, or the answer after the last.
func (m *Model) questionNext() tea.Cmd {
	f := m.qf
	if why := f.missing(); why != "" {
		f.err = why
		return nil
	}
	if f.step < len(f.q.Fields)-1 {
		f.step++
		f.enter()
		return nil
	}
	for i := range f.q.Fields {
		f.step = i
		if why := f.missing(); why != "" {
			f.enter()
			f.err = why
			return nil
		}
	}
	f.step = len(f.q.Fields) - 1
	answers, err := f.answers()
	if err != nil {
		f.err = err.Error()
		return nil
	}
	return m.questionSend(answers, nil)
}

// questionSend answers the open form: accept with the answers (none for a
// confirmation or a page). before runs first and can stop the answer by
// returning an error (the browser that did not open).
func (m *Model) questionSend(answers map[string]any, before func() error) tea.Cmd {
	f := m.qf
	id, title, lead := f.approvalID, "", "chose "
	switch {
	case f.q.Confirm:
		lead = "continued"
	case f.q.Link != nil:
		lead = "opened "
	}
	if it, ok := m.itemByRef(f.ref); ok {
		title = wsTitle(it.ws)
	}
	return func() tea.Msg {
		if before != nil {
			if err := before(); err != nil {
				return flashMsg{err.Error(), true}
			}
		}
		var a store.Approval
		if err := m.call(api.MApprovalAnswer, api.ApprovalAnswerParams{ID: id, Action: acp.ElicitAccept, Answers: answers}, &a); err != nil {
			return flashMsg{err.Error(), true}
		}
		switch {
		case f.q.Confirm:
			return questionDoneMsg{text: lead + " – " + title}
		case f.q.Link != nil:
			return questionDoneMsg{text: lead + f.q.Link.Host + " – " + title}
		}
		return questionDoneMsg{text: lead + cmp.Or(a.Answer, "nothing") + " – " + title}
	}
}

// questionOpenLink is o on a page: it opens the URL in the browser on
// this machine, and only if that worked answers accept. Nothing opens
// without the key.
func (m *Model) questionOpenLink() tea.Cmd {
	l := m.qf.q.Link
	open := m.openURL
	return m.questionSend(map[string]any{}, func() error {
		if err := open(l.URL); err != nil {
			return fmt.Errorf("could not open %s: %v", l.URL, err)
		}
		return nil
	})
}

// openBrowser opens a URL in the person's browser: open on macOS,
// xdg-open elsewhere.
func openBrowser(url string) error {
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	return exec.Command(opener, url).Run()
}

// questionSkip declines the item's question (x, in the form or on the row).
func (m *Model) questionSkip(it item) tea.Cmd {
	a, ok := questionOf(it)
	if !ok {
		return flash("no question waits here", true)
	}
	verb := "skipped"
	if a.Question.Confirm || a.Question.Link != nil {
		verb = "declined"
	}
	text := verb + ": " + a.Title + " (" + wsTitle(it.ws) + ")"
	harness := ""
	if it.session != nil {
		harness = it.session.Harness
	}
	h, known := m.harnessInfo(harness)
	return func() tea.Msg {
		if err := m.call(api.MApprovalAnswer, api.ApprovalAnswerParams{ID: a.ID, Action: acp.ElicitDecline}, nil); err != nil {
			return flashMsg{err.Error(), true}
		}
		if !known && harness != "" { // harness.list is asked only for proposals
			var list []api.HarnessInfo
			_ = m.call(api.MHarnessList, nil, &list)
			if i := slices.IndexFunc(list, func(x api.HarnessInfo) bool { return x.Name == harness }); i >= 0 {
				h = list[i]
			}
		}
		if h.SkipEndsTurn {
			text += " – " + agentName(harness) + " ends its turn"
		}
		return questionDoneMsg{text: text}
	}
}

// questionDoneMsg closes the form once the question is answered.
type questionDoneMsg struct{ text string }

// questionBlock is the question in the pane's head: ⏸ Choose and the
// question (who asks before it when it is not the agent), the options in
// one dim line, the keys. A confirmation reads "⏸ Confirm <message>", a
// page "⏸ Open a page <host>", each with who asks on the next line.
func questionBlock(a store.Approval, harness string, w int) string {
	q := a.Question
	fs, who := q.Fields, q.Asker(harness)
	subagent := ""
	if a.Subagent != "" {
		subagent = sDim.Render(truncate("asked by a subagent: "+a.Subagent, w)) + "\n"
	}
	keys := sBold.Render("a answer") + " · x skip · p prompt"
	switch {
	case q.Confirm:
		head := sSignal.Render("⏸ ") + sBold.Render("Confirm") + " " + wrap(cmp.Or(q.Message, a.Title), max(1, w-lipgloss.Width("⏸ Confirm "))) + "\n"
		if who != "" {
			head += sDim.Render(truncate(who+" asks", w)) + "\n"
		}
		return head + subagent + sBold.Render("a answer") + " · x decline · p prompt"
	case q.Link != nil:
		head := sSignal.Render("⏸ ") + sBold.Render("Open a page") + " " + sBold.Render(q.Link.Host) + "\n"
		head += sDim.Render(truncate(withWho(who, q.Message), w)) + "\n"
		return head + subagent + sBold.Render("a open") + " · x decline · p prompt"
	}
	lead := ""
	if who != "" {
		lead = who + " asks: "
	}
	block := sSignal.Render("⏸ ") + sBold.Render("Choose") + " " + sDim.Render(lead) +
		wrap(askedText(q), max(1, w-lipgloss.Width("⏸ Choose "+lead))) + "\n" + subagent
	line := questionOptions(fs[0])
	if len(fs) > 1 {
		line = fmt.Sprintf("%d questions · ", len(fs)) + line
	}
	block += sDim.Render(truncate(line, w)) + "\n"
	return block + keys
}

// questionView is the form, w by h, in the pane's place.
func (m *Model) questionView(w, h int) string {
	f := m.qf
	if f == nil {
		return ""
	}
	it, open := m.questionLive()
	word := "Choose"
	switch {
	case f.q.Confirm:
		word = "Confirm"
	case f.q.Link != nil:
		word = "Open a page"
	}
	title := sBold.Render(word) + sDim.Render(" · "+wsTitle(it.ws))
	out := []string{truncate(title, w)}
	if !open {
		return fit(strings.Join(append(out, "", sDim.Render("this question is no longer open – esc closes")), "\n"), w, h)
	}
	who := askLine(&f.q, f.harness)
	if f.q.Confirm || f.q.Link != nil {
		out = append(out, truncate(sDim.Render(who), w), "")
		out = append(out, strings.Split(wrap(f.q.Message, w), "\n")...)
		if l := f.q.Link; l != nil {
			out = append(out, "", truncate("host   "+sBold.Render(l.Host), w))
			out = append(out, hardWrapped("link   ", l.URL, w)...)
			out = append(out, "", truncate(sDim.Render("opens in your browser; nothing opens on its own"), w))
			if m.machine.known && m.remote() {
				out = append(out, strings.Split(sDim.Render(wrap("over ssh: the page reports back to "+m.hostWords()+", not here", w)), "\n")...)
			}
		}
		if f.err != "" {
			out = append(out, "", sAccent.Render(truncate(f.err, w)))
		}
		return fit(strings.Join(out, "\n"), w, h)
	}
	fl := f.field()
	switch {
	case fl.Required:
		out = append(out, truncate(sDim.Render(who+" · ")+sBold.Render("answer needed"), w))
	case !slices.ContainsFunc(f.q.Fields, func(x acp.QuestionField) bool { return x.Required }):
		out = append(out, truncate(sDim.Render(who+" · nothing is required"), w))
	default:
		out = append(out, truncate(sDim.Render(who), w))
	}
	if len(f.q.Fields) > 1 {
		parts := []string{sDim.Render(fmt.Sprintf("question %d of %d ·", f.step+1, len(f.q.Fields)))}
		for i, x := range f.q.Fields {
			word := cmp.Or(x.Title, fmt.Sprint(i+1))
			switch {
			case i == f.step:
				parts = append(parts, sBold.Render(word))
			case f.answered(x):
				parts = append(parts, "✓ "+word)
			default:
				parts = append(parts, sDim.Render(word))
			}
		}
		out = append(out, truncate(strings.Join(parts, " "), w))
	}
	out = append(out, "")
	if f.q.Message != "" { // an MCP server's words above its fields
		out = append(out, strings.Split(wrap(sBold.Render(f.q.Message), w), "\n")...)
		out = append(out, "")
	}
	head := questionText(fl)
	if f.q.Message != "" {
		head = sDim.Render(head)
	} else {
		head = sBold.Render(head)
	}
	if fl.Kind == acp.FieldMulti {
		head += sDim.Render(" pick any")
	}
	out = append(out, strings.Split(wrap(head, w), "\n")...)
	out = append(out, "")
	row := func(i int, mark, label, note string) {
		line := fmt.Sprintf("  %s %d  %s", mark, i+1, label)
		if i == f.cursor && !f.editing {
			out = append(out, sSel.Render(cell(line, w)))
		} else {
			out = append(out, truncate(line, w))
		}
		if note != "" {
			for _, l := range strings.Split(wrap(note, max(1, w-9)), "\n") {
				out = append(out, truncate("         "+sDim.Render(l), w))
			}
		}
	}
	mark := func(on, multi bool) string {
		switch {
		case multi && on:
			return sBold.Render("[x]")
		case multi:
			return "[ ]"
		case on:
			return sBold.Render("(•)")
		}
		return "( )"
	}
	cursor := sBold.Render("▏")
	switch fl.Kind {
	case acp.FieldBool:
		p := f.picks[fl.ID]
		row(0, mark(len(p) > 0 && p[0] == "yes", false), "yes", "")
		row(1, mark(len(p) > 0 && p[0] == "no", false), "no", "")
	case acp.FieldText, acp.FieldNumber:
		out = append(out, truncate("  "+f.texts[fl.ID]+cursor, w))
	default:
		for i, o := range fl.Options {
			row(i, mark(slices.Contains(f.picks[fl.ID], o.Value), fl.Kind == acp.FieldMulti), o.Label, o.Description)
			if o.Preview != "" {
				out = append(out, truncate("         "+sDim.Render("preview in the app"), w))
			}
		}
		if o := fl.Other; o != nil {
			label := "o   " + cmp.Or(o.Label, "other")
			if fl.Kind == acp.FieldMulti {
				label = "o      " + cmp.Or(o.Label, "other")
			}
			line := "  " + label
			if f.cursor == len(fl.Options) && !f.editing {
				out = append(out, sSel.Render(cell(line, w)))
			} else {
				out = append(out, truncate(line, w))
			}
			if t := f.texts[o.ID]; t != "" || f.editing {
				c := ""
				if f.editing {
					c = cursor
				}
				out = append(out, truncate("         "+t+c, w))
			}
		}
	}
	if f.err != "" {
		why := f.err
		if f.harness == "codex" && fl.Required {
			why += " · x skips: Codex reads it as no answer"
		}
		out = append(out, "", sAccent.Render(truncate(why, w)))
	}
	return fit(strings.Join(out, "\n"), w, h)
}

// askLine is the form's second line, who asks: "linear asks · MCP
// server", "an MCP server asks", "Claude Code asks".
func askLine(q *acp.Question, harness string) string {
	who := q.Asker(harness)
	switch {
	case q.From == acp.QuestionFromMCP && q.Server != "":
		return who + " asks · MCP server"
	case who == "":
		return agentName(harness) + " asks"
	}
	return who + " asks"
}

// hardWrapped lays a label and a string without spaces (a URL) on as many
// rows as w takes, the rows after the first under the text.
func hardWrapped(label, text string, w int) []string {
	room := max(1, w-lipgloss.Width(label))
	var out []string
	for r := []rune(text); len(r) > 0; {
		n := min(room, len(r))
		lead := label
		if len(out) > 0 {
			lead = strings.Repeat(" ", lipgloss.Width(label))
		}
		out = append(out, lead+string(r[:n]))
		r = r[n:]
	}
	return out
}

// answered: the field has an answer in the form.
func (f *questionForm) answered(fl acp.QuestionField) bool {
	if len(f.picks[fl.ID]) > 0 || strings.TrimSpace(f.texts[fl.ID]) != "" {
		return true
	}
	return fl.Other != nil && strings.TrimSpace(f.texts[fl.Other.ID]) != ""
}

// questionFoot is the form's keys, for the footer.
func (m *Model) questionFoot() (keys, nav []string) {
	f := m.qf
	if f == nil {
		return nil, nil
	}
	switch {
	case f.q.Confirm:
		return []string{"↩ continue"}, []string{"x decline", "esc close, it stays open"}
	case f.q.Link != nil:
		return []string{"o open in the browser and answer"}, []string{"x decline", "esc close, it stays open"}
	}
	fl := f.field()
	send := "↩ send"
	if f.step < len(f.q.Fields)-1 {
		send = "↩ next question"
	}
	if f.editing {
		if fl.Kind == acp.FieldText || fl.Kind == acp.FieldNumber {
			return []string{send}, []string{"type your answer", "esc close, it stays open"}
		}
		return []string{"↩ done"}, []string{"type your own answer", "esc done"}
	}
	nav = []string{}
	switch n := len(fl.Options); {
	case fl.Kind == acp.FieldBool:
		nav = append(nav, "1–2 pick")
	case fl.Kind == acp.FieldMulti:
		nav = append(nav, fmt.Sprintf("1–%d or space toggle", n))
	case n > 1:
		nav = append(nav, fmt.Sprintf("1–%d pick", n), "↑/↓ move")
	}
	if len(f.q.Fields) > 1 {
		nav = append(nav, "←/→ question")
	}
	if fl.Other != nil {
		nav = append(nav, "o "+map[bool]string{true: "note", false: "other"}[strings.Contains(strings.ToLower(fl.Other.Label), "note")])
	}
	skip := "x skip"
	if len(f.q.Fields) > 1 {
		skip = "x skip all"
	}
	return []string{send}, append(nav, skip, "esc close, it stays open")
}

// questionTrailLine is a question in the trail once it closed (board
// 931, 937): "Chose Per order · Where should tax be rounded?" with the
// answer in bold, "Skipped · …", "Withdrawn · …" dim. Somebody else's
// question says who asks ("Chose eu · linear: Which region?"); a
// confirmation reads "Continued · linear: Create the issue?" or
// "Declined · …", a page "Opened linear.app · waiting for the page" until
// the page reports it is done.
func questionTrailLine(decision, answer, question string, ask *attention.EntryAsk, harness string) string {
	var who string
	if ask != nil {
		q := acp.Question{From: ask.From, Server: ask.Server}
		who = q.Asker(harness)
	}
	what := withWho(who, question)
	kind := ""
	if ask != nil {
		kind = ask.Kind
	}
	switch decision {
	case attention.DecisionAnswered:
		switch kind {
		case attention.AskConfirm:
			return "Continued" + sDim.Render(" · "+what)
		case attention.AskLink:
			host, wait := strings.CutPrefix(answer, "opened ")
			host, waiting := strings.CutSuffix(host, ", waiting for the page")
			if !wait {
				host = ask.Host
			}
			line := "Opened " + sBold.Render(cmp.Or(host, ask.Host))
			if waiting {
				return line + sDim.Render(" · waiting for the page")
			}
			return line
		}
		if answer == "" || answer == question {
			return "Chose" + sDim.Render(" · "+what)
		}
		return "Chose " + sBold.Render(answer) + sDim.Render(" · "+what)
	case attention.DecisionDeclined:
		switch kind {
		case attention.AskConfirm:
			return sDim.Render("Declined · " + what)
		case attention.AskLink:
			return sDim.Render("Declined · " + withWho(who, ask.Host))
		}
		return sDim.Render("Skipped · " + what)
	case attention.DecisionWithdrawn:
		return sDim.Render("Withdrawn · " + what)
	}
	return sDim.Render("Not answered · " + what)
}

// questionAskWords is an open question's line in the trail: "Choose
// <question>", "Confirm linear: <message>", "Open a page linear: <host>".
func questionAskWords(ask *attention.EntryAsk, harness, question string) string {
	who, verb := "", "Choose "
	if ask != nil {
		q := acp.Question{From: ask.From, Server: ask.Server}
		who = q.Asker(harness)
		switch ask.Kind {
		case attention.AskConfirm:
			verb = "Confirm "
		case attention.AskLink:
			verb, question = "Open a page ", ask.Host
		}
	}
	return verb + withWho(who, question)
}

// pairLinks takes ", waiting for the page" off the answer to a page whose
// "the page is done" line follows it in the same entries: each done line
// pairs with the latest answer before it still waiting.
func pairLinks(entries []attention.Entry) {
	const waiting, done = ", waiting for the page", ": the page is done"
	var open []int
	for i, e := range entries {
		switch {
		case e.Kind == attention.KindDecision && e.ToolKind == attention.ToolKindQuestion && strings.HasSuffix(e.Text, waiting):
			open = append(open, i)
		case e.Kind == attention.KindSystem && strings.HasSuffix(e.Text, done) && len(open) > 0:
			j := open[len(open)-1]
			open = open[:len(open)-1]
			entries[j].Text = strings.TrimSuffix(entries[j].Text, waiting)
		}
	}
}
