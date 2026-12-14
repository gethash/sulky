package agentmcp

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/terminal"
)

// read_terminal lets the agent see the terminals of its own workspace
// (the dev server, a shell, setup's log) as plain text, read-only; the
// daemon refuses every other workspace's.

func readTerminalTool() tool {
	return tool{Name: "read_terminal",
		Description: "Read the terminals of this sulky workspace: the dev server (run), the setup script's log, the person's shells. " +
			"Without a name it lists them with their state; with one it returns its last lines as plain text " +
			fmt.Sprintf("(default %d, at most %d lines and the last %d KB). Read-only: it never types into a terminal.",
				api.ReadTerminalLines, api.MaxReadTerminalLines, api.MaxReadTerminalBytes>>10),
		InputSchema: object(map[string]any{
			"name":  map[string]any{"type": "string", "description": "The terminal's name (run, setup, shell, …) or title; leave it out to list the terminals."},
			"lines": map[string]any{"type": "integer", "description": fmt.Sprintf("How many of the last lines to read (1 to %d).", api.MaxReadTerminalLines)},
		})}
}

func (s *Server) readTerminal(args json.RawMessage) (string, error) {
	var a struct {
		Name  string          `json:"name"`
		Lines json.RawMessage `json:"lines"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return "", err
	}
	q := api.SessionReadTerminalParams{Session: s.Session, Name: a.Name}
	if len(a.Lines) > 0 && string(a.Lines) != "null" {
		// A model may write the number as a string.
		var n json.Number
		if err := json.Unmarshal([]byte(strings.Trim(string(a.Lines), `"`)), &n); err != nil {
			return "", fmt.Errorf("lines must be a number, not %s", a.Lines)
		}
		i, err := n.Int64()
		if err != nil {
			return "", fmt.Errorf("lines must be a whole number, not %s", n)
		}
		q.Lines = int(i)
	}
	var res api.SessionReadTerminalResult
	if err := s.Call(api.MSessionReadTerminal, q, &res); err != nil {
		return "", err
	}
	if q.Name == "" {
		if len(res.Terminals) == 0 {
			return "Workspace " + res.Workspace + " has no terminals.", nil
		}
		var b strings.Builder
		fmt.Fprintf(&b, "Terminals of %s (read one with its name):\n", res.Workspace)
		for _, t := range res.Terminals {
			b.WriteString("- " + termLabel(t) + "\n")
		}
		return strings.TrimSpace(b.String()), nil
	}
	if len(res.Terminals) == 0 {
		return "", fmt.Errorf("no terminal %q", q.Name)
	}
	unit := "lines"
	if res.Lines == 1 {
		unit = "line"
	}
	head := fmt.Sprintf("%s · last %d %s", termLabel(res.Terminals[0]), res.Lines, unit)
	if res.Truncated {
		head += fmt.Sprintf(" (cut to the last %d KB)", api.MaxReadTerminalBytes>>10)
	}
	if res.Lines == 0 {
		return head + "\n(no output yet)", nil
	}
	return head + "\n" + strings.TrimRight(res.Text, "\n"), nil
}

// termLabel: `run "Dev server" · running`, `setup · exit 1`.
func termLabel(t terminal.Info) string {
	s := t.Name
	if t.Title != "" && t.Title != t.Name {
		s += fmt.Sprintf(" %q", t.Title)
	}
	switch {
	case t.Running:
		s += " · running"
	case t.ExitCode != nil:
		s += fmt.Sprintf(" · exit %d", *t.ExitCode)
	default:
		s += " · ended"
	}
	return s
}
