package tui

import (
	"cmp"
	"errors"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
)

// picker is the session options screen (m): one row per option, the
// value chosen with ←/→, applied together with enter.
type picker struct {
	ref       string
	sessionID string
	guarded   bool
	rows      []pickRow
	cur       int
	start     *startForm   // m on a workspace proposal: its agent and model
	project   *projectForm // m on a project's line: the project's options
}

type pickRow struct {
	opt  attention.SessionOption
	idx  int // chosen value
	orig int // value in effect when the picker opened
}

type optionsMsg struct {
	sessionID string
	view      api.SessionOptionsResult
	open      string // workspace ref: open the picker for it
	flash     string // show this message (after a change)
}

// confirmMsg asks before sending a request again with confirm (the daemon
// answered CodeConfirm). yesOnly marks a destructive answer: y confirms it,
// enter does not (as for a purge).
type confirmMsg struct {
	label   string
	fn      func() tea.Cmd
	verb    string // what y does, worded for the foot line
	yesOnly bool
}

// isConfirm reports whether err asks for a confirmation (api.CodeConfirm).
func isConfirm(err error) (string, bool) {
	var ae *api.Error
	if errors.As(err, &ae) && ae.Code == api.CodeConfirm {
		return ae.Message, true
	}
	return "", false
}

// newPicker lists the options a client can choose a value for; model,
// mode and effort first.
func newPicker(ref string, v api.SessionOptionsResult) *picker {
	p := &picker{ref: ref, sessionID: v.SessionID, guarded: v.Guarded}
	order := map[string]int{attention.OptionModel: 0, attention.OptionMode: 1, attention.OptionEffort: 2, attention.OptionOther: 3}
	for k := 0; k <= 3; k++ {
		for _, o := range v.Options {
			if order[o.Kind] != k || len(o.Values) == 0 {
				continue
			}
			idx := 0
			for i, x := range o.Values {
				if x.Value == o.Current {
					idx = i
				}
			}
			p.rows = append(p.rows, pickRow{opt: o, idx: idx, orig: idx})
		}
	}
	return p
}

// loadOptions fetches a session's options; open opens the picker after.
func (m *Model) loadOptions(sessionID, open string) tea.Cmd {
	return func() tea.Msg {
		var v api.SessionOptionsResult
		if err := m.call(api.MSessionOptions, api.Target{Session: sessionID}, &v); err != nil {
			return flashMsg{err.Error(), true}
		}
		return optionsMsg{sessionID: sessionID, view: v, open: open}
	}
}

func (m *Model) pickerKey(key string) (tea.Model, tea.Cmd) {
	p := m.picker
	switch key {
	case "esc", "q", "m":
		m.view, m.picker = m.prevView, nil
		return m, nil
	case "j", "down":
		p.cur = min(p.cur+1, len(p.rows)-1)
	case "k", "up":
		p.cur = max(p.cur-1, 0)
	case "l", "right", "h", "left":
		if len(p.rows) > 0 && len(p.rows[p.cur].opt.Values) > 0 {
			r := &p.rows[p.cur]
			step := map[string]int{"l": 1, "right": 1, "h": -1, "left": -1}[key]
			r.idx = (r.idx + step + len(r.opt.Values)) % len(r.opt.Values)
		}
		if p.start != nil {
			m.startKey(key)
		}
	case "enter":
		if p.start != nil {
			return m, m.applyStart()
		}
		if p.project != nil {
			return m, m.applyProject()
		}
		return m, m.applyPicker()
	}
	return m, nil
}

// applyPicker sends the changed values in one session.configure. A mode
// that turns approvals off in a guarded session asks first.
func (m *Model) applyPicker() tea.Cmd {
	p := m.picker
	params := api.SessionConfigureParams{Target: api.Target{Session: p.sessionID}}
	var changed []string
	offMode := ""
	for _, r := range p.rows {
		if r.idx == r.orig {
			continue
		}
		v := r.opt.Values[r.idx]
		changed = append(changed, r.opt.ID+" "+v.Value)
		switch r.opt.Kind {
		case attention.OptionModel:
			params.Model = v.Value
		case attention.OptionMode:
			params.Mode = v.Value
			if p.guarded && !v.Asks {
				offMode = v.Value
			}
		case attention.OptionEffort:
			params.Effort = v.Value
		default:
			if params.Options == nil {
				params.Options = map[string]string{}
			}
			params.Options[r.opt.ID] = v.Value
		}
	}
	m.view, m.picker = m.prevView, nil
	if len(changed) == 0 {
		return flash("nothing changed", false)
	}
	send := func(confirm bool) tea.Cmd {
		params.Confirm = confirm
		return func() tea.Msg {
			var res api.SessionConfigureResult
			if err := m.call(api.MSessionConfigure, params, &res); err != nil {
				return flashMsg{err.Error(), true}
			}
			text := "✓ " + p.ref + ": " + strings.Join(changed, ", ")
			if len(res.Warnings) > 0 {
				text += " – " + strings.Join(res.Warnings, "; ")
			}
			return optionsMsg{sessionID: p.sessionID, view: res.Options, flash: text}
		}
	}
	if offMode != "" {
		// Approvals off lets the agent act without asking: only y says so.
		cmd := m.confirm(fmt.Sprintf("mode %s turns approvals off in %s – switch?", offMode, p.ref), "switch", func() tea.Cmd { return send(true) })
		m.onlyY("switch")
		return cmd
	}
	return send(false)
}

// pickLine is one option: the mark of the current row, its name, the
// chosen value (accent once changed) and every value; names: the list
// shows the values' names, not their ids.
func pickLine(r pickRow, cur bool, labelW int, names bool) string {
	mark := "  "
	if cur {
		mark = sAccent.Render("▶ ")
	}
	v := r.opt.Values[r.idx]
	value := "‹ " + cmp.Or(v.Name, v.Value) + " ›"
	switch {
	case r.idx != r.orig:
		value = sAccent.Render(value)
	case cur:
		value = sBold.Render(value)
	}
	var all []string
	for j, x := range r.opt.Values {
		s := x.Value
		if names || s == "" {
			s = cmp.Or(x.Name, x.Value)
		}
		if x.Asks {
			s += "*"
		}
		if j == r.idx {
			s = sBold.Render(s)
		} else {
			s = sDim.Render(s)
		}
		all = append(all, s)
	}
	return mark + cell(cmp.Or(r.opt.Name, r.opt.ID), labelW) + "  " + cell(value, 24) + "  " + strings.Join(all, sDim.Render(" · "))
}

// optionsView renders the picker. The rows window around the selection
// (as rewindView does) so it stays in view; the header and the note stay.
func (m *Model) optionsView(h int) string {
	p := m.picker
	if p == nil {
		return ""
	}
	if p.start != nil {
		return m.startFormView()
	}
	if p.project != nil {
		return m.projectFormView()
	}
	var head strings.Builder
	head.WriteString(sAccent.Render("Agent options · "+m.titleOfRef(p.ref)) + "\n")
	headLines := 1 // the title; the two blank lines below add two
	for _, r := range m.status.Rows {
		if r.Session != nil && r.Session.ID == p.sessionID {
			head.WriteString(metaLine(*r.Session)) // harness, version and billing (§2.7)
			headLines++
		}
	}
	head.WriteString("\n\n")
	headLines += 2
	if len(p.rows) == 0 {
		head.WriteString(sDim.Render("the agent offers no options to choose") + "\n")
		return head.String()
	}
	labelW := 0
	for _, r := range p.rows {
		labelW = max(labelW, lipgloss.Width(cmp.Or(r.opt.Name, r.opt.ID)))
	}
	// One block per row: the row, and the warning when its mode turns
	// approvals off in a guarded session.
	blocks := make([]string, len(p.rows))
	blockLines := make([]int, len(p.rows))
	for i, r := range p.rows {
		v := r.opt.Values[r.idx]
		blocks[i] = truncate(pickLine(r, i == p.cur, labelW, false), m.width)
		blockLines[i] = 1
		if r.opt.Kind == attention.OptionMode && p.guarded && !v.Asks {
			blocks[i] += "\n  " + lipgloss.NewStyle().Foreground(cYellow).Render(truncate("! approvals off in this mode: the agent edits and runs commands without asking", m.width-2))
			blockLines[i] = 2
		}
	}
	foot, footLines := "", 0
	if p.guarded {
		foot = "\n" + sDim.Render("* asks before edits and commands (approvals = \"ask\")") + "\n"
		footLines = 2 // the blank line and the note
	}
	// Keep the chosen row in view: the window ends on it and fills upward
	// with the rows above, as in rewindView. Measured in lines, since a
	// mode row carries its warning.
	room := max(1, h-headLines-footLines)
	top, used := p.cur, blockLines[p.cur]
	for top > 0 && used+blockLines[top-1] <= room {
		top--
		used += blockLines[top]
	}
	end := p.cur + 1
	for end < len(blocks) && used+blockLines[end] <= room {
		used += blockLines[end]
		end++
	}
	var b strings.Builder
	b.WriteString(head.String())
	for i := top; i < end; i++ {
		b.WriteString(blocks[i] + "\n")
	}
	b.WriteString(foot)
	return b.String()
}
