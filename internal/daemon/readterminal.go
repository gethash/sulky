package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/supervisor"
	"github.com/gethash/sulky/internal/terminal"
)

// sessionReadTerminal serves sulky's MCP tool read_terminal: an agent
// sees the terminals of its own session's workspace (the dev server's
// output, a failed setup), read-only and as plain text, never those of
// another workspace.
func (d *Daemon) sessionReadTerminal(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.SessionReadTerminalParams
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	n := q.Lines
	switch {
	case n == 0:
		n = api.ReadTerminalLines
	case n < 0 || n > api.MaxReadTerminalLines:
		return nil, &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("lines: 1 to %d, not %d", api.MaxReadTerminalLines, n)}
	}
	s, err := d.store.Session(q.Session)
	if err != nil {
		return nil, &api.Error{Code: api.CodeNotFound, Message: "no session " + q.Session}
	}
	w, err := d.store.Workspace(s.WorkspaceID)
	if err != nil {
		return nil, err
	}
	res := api.SessionReadTerminalResult{Workspace: w.Ref()}
	terms := d.terms.List(w.ID)
	name := strings.TrimSpace(q.Name)
	if name == "" {
		res.Terminals = terms
		if res.Terminals == nil {
			res.Terminals = []terminal.Info{}
		}
		return res, nil
	}
	info, ok := pickTerminal(terms, name)
	if !ok {
		var names []string
		for _, i := range terms {
			names = append(names, i.Name)
		}
		have := "it has none"
		if len(names) > 0 {
			have = "it has " + strings.Join(names, ", ")
		}
		return nil, &api.Error{Code: api.CodeNotFound, Message: fmt.Sprintf("workspace %s has no terminal %q (%s)", w.Ref(), name, have)}
	}
	t, err := d.terms.Get(info.ID)
	if err != nil {
		return nil, &api.Error{Code: api.CodeNotFound, Message: err.Error()}
	}
	res.Terminals = []terminal.Info{t.Info()}
	res.Text, res.Lines = supervisor.TerminalText(t.Output(), n)
	if len(res.Text) > api.MaxReadTerminalBytes {
		res.Text, res.Truncated = res.Text[len(res.Text)-api.MaxReadTerminalBytes:], true
		// Drop the cut line, unless it is the only one.
		if i := strings.IndexByte(res.Text, '\n'); i >= 0 && i < len(res.Text)-1 {
			res.Text = res.Text[i+1:]
		}
		res.Text = strings.ToValidUTF8(res.Text, "")
		res.Lines = strings.Count(res.Text, "\n")
	}
	return res, nil
}

// pickTerminal finds a terminal by its name, else by the title the person
// gave it (either without regard to case).
func pickTerminal(terms []terminal.Info, name string) (terminal.Info, bool) {
	for _, i := range terms {
		if i.Name == name {
			return i, true
		}
	}
	for _, i := range terms {
		if strings.EqualFold(i.Name, name) || (i.Title != "" && strings.EqualFold(i.Title, name)) {
			return i, true
		}
	}
	return terminal.Info{}, false
}
