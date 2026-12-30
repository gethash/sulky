package tui

import (
	"cmp"
	"fmt"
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

// questionOf is the item's first approval when it is a question.
func questionOf(it item) (store.Approval, bool) {
	if len(it.approvals) > 0 && it.approvals[0].Question != nil && len(it.approvals[0].Question.Fields) > 0 {
		return it.approvals[0], true
	}
	return store.Approval{}, false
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
func questionRowText(a store.Approval) string {
	fs := a.Question.Fields
	if len(fs) > 1 {
		return fmt.Sprintf("%d questions · %s", len(fs), questionText(fs[0]))
	}
	if n := len(fs[0].Options); n > 0 {
		return fmt.Sprintf("%s · %d %s", questionText(fs[0]), n, pluralWord(n, "option"))
	}
	return questionText(fs[0])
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
	id, title := f.approvalID, ""
	if it, ok := m.itemByRef(f.ref); ok {
		title = wsTitle(it.ws)
	}
	return func() tea.Msg {
		var a store.Approval
		if err := m.call(api.MApprovalAnswer, api.ApprovalAnswerParams{ID: id, Action: acp.ElicitAccept, Answers: answers}, &a); err != nil {
			return flashMsg{err.Error(), true}
		}
		return questionDoneMsg{text: "chose " + cmp.Or(a.Answer, "nothing") + " – " + title}
	}
}

// questionSkip declines the item's question (x, in the form or on the row).
func (m *Model) questionSkip(it item) tea.Cmd {
	a, ok := questionOf(it)
	if !ok {
		return flash("no question waits here", true)
	}
	text := "skipped: " + a.Title + " (" + wsTitle(it.ws) + ")"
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
// question, the options in one dim line, the keys.
func questionBlock(a store.Approval, w int) string {
	fs := a.Question.Fields
	block := sSignal.Render("⏸ ") + sBold.Render("Choose") + " " + wrap(questionText(fs[0]), max(1, w-lipgloss.Width("⏸ Choose "))) + "\n"
	if a.Subagent != "" {
		block += sDim.Render(truncate("asked by a subagent: "+a.Subagent, w)) + "\n"
	}
	line := questionOptions(fs[0])
	if len(fs) > 1 {
		line = fmt.Sprintf("%d questions · ", len(fs)) + line
	}
	block += sDim.Render(truncate(line, w)) + "\n"
	return block + sBold.Render("a answer") + " · x skip · p prompt"
}

// questionView is the form, w by h, in the pane's place.
func (m *Model) questionView(w, h int) string {
	f := m.qf
	if f == nil {
		return ""
	}
	it, open := m.questionLive()
	title := sBold.Render("Choose") + sDim.Render(" · "+wsTitle(it.ws))
	out := []string{truncate(title, w)}
	if !open {
		return fit(strings.Join(append(out, "", sDim.Render("this question is no longer open – esc closes")), "\n"), w, h)
	}
	fl := f.field()
	who := agentName(f.harness) + " asks"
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
	head := sBold.Render(questionText(fl))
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
// 931): "Chose Per order · Where should tax be rounded?" with the answer
// in bold, "Skipped · …", "Withdrawn · …" dim.
func questionTrailLine(decision, answer, question string) string {
	switch decision {
	case attention.DecisionAnswered:
		if answer == "" || answer == question {
			return "Chose" + sDim.Render(" · "+question)
		}
		return "Chose " + sBold.Render(answer) + sDim.Render(" · "+question)
	case attention.DecisionDeclined:
		return sDim.Render("Skipped · " + question)
	case attention.DecisionWithdrawn:
		return sDim.Render("Withdrawn · " + question)
	}
	return sDim.Render("Not answered · " + question)
}
