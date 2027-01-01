package tui

import (
	"cmp"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/terminal"
)

// termPicker is t: the workspace's terminals – ↩ attaches, n opens a new
// one, e renames, x stops.
type termPicker struct {
	it    item
	terms []terminal.Info
	sel   int
	err   string
}

type termsMsg struct {
	ref   string
	terms []terminal.Info
	err   error
	sel   string // select this terminal id
	flash string
}

func (m *Model) openTerminals(it item) tea.Cmd {
	m.terms = &termPicker{it: it}
	m.overlayFrom, m.view = m.view, viewTerminals
	return m.loadTerms("", "")
}

func (m *Model) loadTerms(sel, flashText string) tea.Cmd {
	if m.terms == nil {
		return nil
	}
	ref := m.terms.it.ref
	return func() tea.Msg { return m.fetchTerms(ref, sel, flashText) }
}

// fetchTerms lists ref's terminals. It runs in a command, so it touches
// nothing of the model but the connection.
func (m *Model) fetchTerms(ref, sel, flashText string) tea.Msg {
	var ts []terminal.Info
	err := m.call(api.MTerminalList, api.WorkspaceRef{Workspace: ref}, &ts)
	return termsMsg{ref: ref, terms: ts, err: err, sel: sel, flash: flashText}
}

func (m *Model) applyTerms(msg termsMsg) tea.Cmd {
	p := m.terms
	if p == nil || p.it.ref != msg.ref {
		return nil
	}
	p.terms, p.err = msg.terms, ""
	if msg.err != nil {
		p.err = msg.err.Error()
	}
	for i, t := range p.terms {
		if t.ID == msg.sel {
			p.sel = i
		}
	}
	p.sel = clamp(p.sel, 0, max(0, len(p.terms)-1))
	if msg.flash != "" {
		return flash(msg.flash, false)
	}
	return nil
}

func (p *termPicker) current() (terminal.Info, bool) {
	if p.sel >= 0 && p.sel < len(p.terms) {
		return p.terms[p.sel], true
	}
	return terminal.Info{}, false
}

// termTitle is what a terminal is called: its title, else its name.
func termTitle(t terminal.Info) string { return cmp.Or(t.Title, t.Name) }

// termCommand is what a terminal runs, as a person typed it: the command
// of `$SHELL -lc …`, the shell's name for a login shell.
func termCommand(t terminal.Info) string {
	c := t.Command
	switch {
	case len(c) >= 3 && c[1] == "-lc":
		return oneLine(c[2])
	case len(c) >= 1:
		return filepath.Base(c[0])
	}
	return ""
}

func (m *Model) termsKey(key string) (tea.Model, tea.Cmd) {
	p := m.terms
	if p == nil {
		key = "esc"
	}
	switch key {
	case "esc", "q":
		m.view, m.terms = m.overlayFrom, nil
		return m, m.afterSelection()
	case "j", "down":
		p.sel = min(p.sel+1, max(0, len(p.terms)-1))
	case "k", "up":
		p.sel = max(p.sel-1, 0)
	case "enter":
		t, ok := p.current()
		if !ok {
			return m, nil
		}
		if !t.Running && !scriptName(t.Name) {
			return m, flash(fmt.Sprintf("%s has ended (%s) – n opens a new one", termTitle(t), exitWords(t)), true)
		}
		return m, m.execAttach("ws", "term", p.it.ref, t.Name)
	case "n":
		return m, m.startInput(inputTermNew, p.it, "┃ ")
	case "e":
		t, ok := p.current()
		if !ok {
			return m, nil
		}
		cmd := m.startInput(inputTermRename, p.it, "")
		m.input.SetValue(termTitle(t))
		m.input.CursorEnd()
		m.input.SetWidth(10) // with the cursor it fills the name's column
		return m, cmd
	case "x":
		t, ok := p.current()
		if !ok {
			return m, nil
		}
		if !t.Running {
			return m, flash(termTitle(t)+" has ended already", true)
		}
		id, name, ref := t.ID, termTitle(t), p.it.ref
		return m, m.confirm("stop "+name+"? it is still running", "stop", func() tea.Cmd {
			return func() tea.Msg {
				if err := m.call(api.MTerminalKill, api.TerminalID{ID: id}, nil); err != nil {
					return flashMsg{err.Error(), true}
				}
				return m.fetchTerms(ref, id, "stopped "+name)
			}
		})
	}
	return m, nil
}

func scriptName(name string) bool {
	switch name {
	case "setup", "run", "teardown":
		return true
	}
	return false
}

func exitWords(t terminal.Info) string {
	if t.ExitCode != nil {
		return fmt.Sprintf("exit %d", *t.ExitCode)
	}
	return "ended"
}

var (
	nameCut  = regexp.MustCompile(`[^A-Za-z0-9._+-]+`)
	nameLead = regexp.MustCompile(`^[^A-Za-z0-9]+`)
)

// newTermName names a terminal after its command's first word ("shell"
// without one), unique among the workspace's terminals, by the daemon's
// rule for names: ^[A-Za-z0-9][A-Za-z0-9._+-]{0,39}$.
func newTermName(command string, terms []terminal.Info) string {
	base := ""
	if f := strings.Fields(command); len(f) > 0 {
		base = nameLead.ReplaceAllString(nameCut.ReplaceAllString(filepath.Base(f[0]), ""), "")
	}
	if len(base) > 36 { // room for "-99"; ASCII only, so bytes are characters
		base = base[:36]
	}
	base = cmp.Or(base, "shell")
	taken := map[string]bool{}
	for _, t := range terms {
		taken[t.Name] = true
	}
	name := base
	for i := 2; taken[name] || scriptName(name); i++ {
		name = fmt.Sprintf("%s-%d", base, i)
	}
	return name
}

// submitTerm runs what the terminal picker's inputs were opened for.
func (m *Model) submitTerm(mode inputMode, text string) tea.Cmd {
	p := m.terms
	if p == nil {
		return nil
	}
	ref := p.it.ref
	switch mode {
	case inputTermNew:
		name := newTermName(text, p.terms)
		return func() tea.Msg {
			var info terminal.Info
			if err := m.call(api.MTerminalOpen, api.TerminalOpenParams{Workspace: ref, Name: name, Command: text}, &info); err != nil {
				return flashMsg{err.Error(), true}
			}
			if text == "" { // a shell: you want to type in it
				return attachMsg{ref, name, info.ID}
			}
			return m.fetchTerms(ref, info.ID, "started "+name)
		}
	case inputTermRename:
		t, ok := p.current()
		if !ok {
			return nil
		}
		id := t.ID
		return func() tea.Msg {
			var info terminal.Info
			if err := m.call(api.MTerminalRename, api.TerminalRenameParams{ID: id, Title: text}, &info); err != nil {
				return flashMsg{err.Error(), true}
			}
			return m.fetchTerms(ref, id, "renamed to "+termTitle(info))
		}
	}
	return nil
}

// attachMsg attaches a terminal just opened, then shows the picker again.
type attachMsg struct{ ref, name, id string }

// termsView is the picker: one row per terminal with its name, running or
// its exit, what it runs and its age. The rows window around the selection
// (as rewindView does) so it stays in view; the header and the new-terminal
// line stay.
func (m *Model) termsView(h int) string {
	p := m.terms
	w := m.width
	gutter := noColor()
	lines := []string{"", sSection.Render("Terminals") + sDim.Render(" · "+wsTitle(p.it.ws)+" · "+p.it.projectID), ""}
	if p.err != "" {
		lines = append(lines, sErr.Render(truncate("! "+p.err, w)))
	}
	if len(p.terms) == 0 && p.err == "" {
		lines = append(lines, sDim.Render("  no terminals yet – n opens one (nothing typed: a shell)"))
	}
	rows := make([]string, len(p.terms))
	for i, t := range p.terms {
		st, style := exitWords(t), sDim
		switch {
		case t.Running:
			st, style = "● running", sOK
		case t.ExitCode != nil && *t.ExitCode != 0:
			style = sErr
		}
		what := termCommand(t)
		if t.Name == "run" && p.it.ws.PortBase > 0 {
			what += fmt.Sprintf(" · :%d", p.it.ws.PortBase)
		}
		age := ago(t.StartedAt, m.now())
		switch {
		case m.mode == inputTermRename && i == p.sel:
			rows[i] = truncate(sBold.Render("▶ ")+cell(m.input.View(), 12)+style.Render(cell(st, 12))+sDim.Render(cell(what, 30)+fmt.Sprintf("%4s", age)), w)
		case i == p.sel:
			row := "▶ " + cell(termTitle(t), 12) + cell(st, 12) + cell(what, 30) + fmt.Sprintf("%4s", age)
			if gutter {
				rows[i] = "> " + truncate(row[len("▶ "):], w-2)
			} else {
				rows[i] = sSel.Render(padRight(ansi.Strip(truncate(row, w)), w))
			}
		default:
			rows[i] = truncate("  "+cell(termTitle(t), 12)+style.Render(cell(st, 12))+sDim.Render(cell(what, 30)+fmt.Sprintf("%4s", age)), w)
		}
	}
	var foot []string
	if m.mode == inputTermNew {
		foot = []string{"", sSection.Render("new terminal") + sDim.Render(" · a command, or nothing for a shell"), m.input.View()}
	}
	// Keep the selected terminal in view: the window ends on it, as in
	// rewindView.
	room := max(1, h-len(lines)-len(foot))
	top := clamp(p.sel-room+1, 0, max(0, len(rows)-room))
	lines = append(lines, rows[top:min(len(rows), top+room)]...)
	return strings.Join(append(lines, foot...), "\n")
}
