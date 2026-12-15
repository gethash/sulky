package tui

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

// An approval for an MCP tool call (store.Approval.MCP "server.tool",
// Detail the call's arguments as compact JSON) is said in words, never as
// the harness's title or the raw JSON: for sulky's own tools in sulky's
// words ("propose pull request “Add the checkout page”"), for any other
// server as "server: tool". The arguments follow as key: value lines.

// mcpArg is one argument of an MCP call: its key and its value, a string
// as it is, anything else as compact JSON.
type mcpArg struct{ Key, Value string }

// mcpCall is an MCP approval's call, as it is worded.
type mcpCall struct {
	Subject string   // "propose pull request “…”", "github: create_issue"
	Args    []mcpArg // in the order the agent passed them
}

// mcpCallOf words the MCP call of an approval; ok is false for any other
// approval, and for an mcp field that names no tool.
func mcpCallOf(a store.Approval) (c mcpCall, ok bool) {
	server, tool, found := strings.Cut(a.MCP, ".")
	if !found || server == "" || tool == "" {
		return mcpCall{}, false
	}
	c.Args = mcpArgs(a.Detail)
	c.Subject = server + ": " + tool
	if server == attention.SulkyServer {
		if words := sulkyAskWords(tool, c.Args); words != "" {
			c.Subject = words
		}
	}
	return c, true
}

// mcpArgs reads the arguments of a call from the approval's detail, a JSON
// object, in its order. A detail that is not an object (an older daemon
// wrote the whole raw input) yields nothing; so does {}.
func mcpArgs(detail string) []mcpArg {
	dec := json.NewDecoder(strings.NewReader(detail))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	var args []mcpArg
	for dec.More() {
		t, err := dec.Token()
		key, isKey := t.(string)
		if err != nil || !isKey {
			return args
		}
		var raw json.RawMessage
		if dec.Decode(&raw) != nil {
			return args
		}
		args = append(args, mcpArg{key, mcpValue(raw)})
	}
	return args
}

// mcpValue is a value as text: a string as it is, the rest (numbers,
// booleans, null, lists, objects) as compact JSON.
func mcpValue(raw json.RawMessage) string {
	var s string
	if string(raw) != "null" && json.Unmarshal(raw, &s) == nil { // null unmarshals into a string without error
		return s
	}
	var b bytes.Buffer
	if json.Compact(&b, raw) != nil {
		return string(raw)
	}
	return b.String()
}

// sulkyAskWords words a call of sulky's own tool as what it would do, for
// an approval ("" for a tool sulky does not know). The title of a pull
// request or commit follows in quotes.
func sulkyAskWords(tool string, args []mcpArg) string {
	arg := func(key string) string {
		for _, a := range args {
			if a.Key == key {
				return a.Value
			}
		}
		return ""
	}
	switch tool {
	case attention.ToolPullRequest:
		return "propose pull request" + quoted(arg("title"))
	case attention.ToolCommit:
		return "commit" + quoted(arg("message"))
	case attention.ToolStartWorkspace:
		return "start workspace " + cmp.Or(arg("name"), "a workspace") + agentMeta(arg("harness"), arg("model"), nil)
	case attention.ToolSendPrompt:
		return "prompt " + cmp.Or(arg("workspace"), "a workspace")
	case attention.ToolWait:
		var names []string
		_ = json.Unmarshal([]byte(arg("workspaces")), &names)
		return "wait for " + waitWhat(names)
	case attention.ToolReadAnswer:
		return "read the answer of " + cmp.Or(arg("workspace"), "a workspace")
	case attention.ToolHarnesses:
		return "list the harnesses"
	case attention.ToolWorkspaces:
		return "list the started workspaces"
	case attention.ToolPRStatus:
		return "check the pull requests"
	case attention.ToolReadTerminal:
		if n := arg("name"); n != "" {
			return "read terminal " + n
		}
		return "list the terminals"
	}
	return ""
}

// maxMCPArgLines bounds the argument lines in the pane's header; the rest
// is counted.
const maxMCPArgLines = 6

// argLines are the argument lines under the approval's first line, in w
// cells: the key dim, the value cut with “…”. More than maxMCPArgLines
// end in a count of the rest.
func (c mcpCall) argLines(w int) []string {
	var out []string
	for i, a := range c.Args {
		if i == maxMCPArgLines {
			out = append(out, sDim.Render(fmt.Sprintf("  … and %d more", len(c.Args)-i)))
			break
		}
		key := truncate(a.Key, max(4, w/3)) + ":"
		out = append(out, "  "+sDim.Render(key)+" "+truncate(oneLine(a.Value), max(1, w-3-lipgloss.Width(key))))
	}
	return out
}

// approvalWords is what an approval says in one line, in the inbox and
// beside the answer: "Approve · propose pull request “…”" for an MCP call,
// otherwise the harness's title.
func approvalWords(a store.Approval) string {
	if c, ok := mcpCallOf(a); ok {
		return "Approve · " + c.Subject
	}
	return a.Title
}

// argsPager is the pager over the arguments of an MCP call (I): the
// plan's pager, with the call as it was opened. The request itself is read
// from the model each time, so an answer given elsewhere shows in its foot.
type argsPager struct {
	approvalID string
	call       mcpCall
}

// argsOpen is I: the arguments of the item's first approval, if it is an
// MCP call with any, whole in the pager.
func (m *Model) argsOpen(it item) tea.Cmd {
	if len(it.approvals) == 0 {
		return flash("no pending approval here", true)
	}
	a := it.approvals[0]
	c, ok := mcpCallOf(a)
	if !ok {
		return flash("this approval is no MCP call – its text is in the pane", true)
	}
	if len(c.Args) == 0 {
		return flash("this call has no arguments", true)
	}
	m.plan = &planPager{ref: it.ref, args: &argsPager{approvalID: a.ID, call: c}}
	m.prevView, m.view = m.view, viewPlan
	return nil
}

// argsLines lays the arguments out whole in w cells: each key on its own
// line, its value under it, indented, line breaks kept and long lines
// wrapped.
func (c mcpCall) argsLines(w int) []string {
	var out []string
	for i, a := range c.Args {
		if i > 0 {
			out = append(out, "")
		}
		out = append(out, sBold.Render(truncate(a.Key, w))+sDim.Render(":"))
		for _, l := range strings.Split(strings.ReplaceAll(a.Value, "\r\n", "\n"), "\n") {
			if strings.TrimSpace(l) == "" {
				out = append(out, "")
				continue
			}
			for _, wl := range strings.Split(wrap(strings.ReplaceAll(l, "\t", "    "), max(1, w-2)), "\n") {
				out = append(out, "  "+strings.TrimRight(wl, " "))
			}
		}
	}
	return out
}

// argsFoot is the arguments pager's foot, below the rule.
func (m *Model) argsFoot(w int) []string {
	ap := m.plan.args
	state := sDim.Render("the request was answered")
	if it, ok := m.itemByRef(m.plan.ref); ok {
		for _, a := range it.approvals {
			if a.ID == ap.approvalID {
				asked := ""
				if t := ago(a.RequestedAt, m.now()); t != "" {
					asked = " · asked " + t + " ago"
				}
				state = sSignal.Render("⏸ waits for you" + asked + " · q closes, then a allow · A always · x deny")
			}
		}
	}
	scroll := fitHint(hints(scopePlan, "j", "space", "g", "q"), "j/k scroll · q close", w)
	return []string{truncate(state, w), scroll}
}

// argsScreen is the pager over the call's arguments, w cells wide.
func (m *Model) argsScreen(w int) string {
	ap := m.plan.args
	cw := min(w, planWidth)
	rule := lipgloss.NewStyle().Foreground(cBorder).Render(strings.Repeat("─", cw))
	where := ""
	if it, ok := m.itemByRef(m.plan.ref); ok {
		where = " · " + wsTitle(it.ws) + " · " + cmp.Or(it.project, it.projectID)
	}
	title := sBold.Render("arguments") + sDim.Render(truncate(where, cw-10))
	foot := m.argsFoot(cw)
	if m.flash != "" && m.mode == inputNone {
		foot[len(foot)-1] = truncate(m.flashText(), cw)
	}
	bodyH := m.planBodyHeight(len(foot))
	lines := ap.call.argsLines(cw)
	top := clamp(m.plan.scroll, 0, max(0, len(lines)-bodyH))
	end := min(len(lines), top+bodyH)
	out := []string{truncate(title, cw), truncate(sSignal.Render("Approve · "+ap.call.Subject), cw), rule}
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

// argsKey takes the keys in the arguments pager: it only scrolls.
func (m *Model) argsKey(key string) (tea.Model, tea.Cmd) {
	p := m.plan
	cw := min(m.width, planWidth)
	bodyH := m.planBodyHeight(len(m.argsFoot(cw)))
	last := max(0, len(p.args.call.argsLines(cw))-bodyH)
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
	}
	p.scroll = clamp(p.scroll, 0, last)
	return m, nil
}
