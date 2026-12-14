package agentmcp

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/terminal"
)

// read_terminal lists the terminals without a name and reads one with it,
// always for its own session; lines may come as a string.
func TestReadTerminal(t *testing.T) {
	exit1 := 1
	var asked []api.SessionReadTerminalParams
	s := &Server{Session: "s1", Call: func(method string, params, result any) error {
		if method != api.MSessionReadTerminal {
			return errors.New("unexpected " + method)
		}
		q := params.(api.SessionReadTerminalParams)
		asked = append(asked, q)
		res := result.(*api.SessionReadTerminalResult)
		res.Workspace = "web/a"
		switch q.Name {
		case "":
			res.Terminals = []terminal.Info{{Name: "run", Title: "Dev server", Running: true}, {Name: "setup", ExitCode: &exit1}}
		case "run":
			res.Terminals = []terminal.Info{{Name: "run", Running: true}}
			res.Text, res.Lines, res.Truncated = "listening on :3000\nGET / 200\n", 2, true
		default:
			return errors.New(`workspace web/a has no terminal "nope"`)
		}
		return nil
	}}
	call := func(args string) (string, error) {
		return s.call(t.Context(), "read_terminal", json.RawMessage(args))
	}
	if txt, err := call(`{}`); err != nil || txt != "Terminals of web/a (read one with its name):\n- run \"Dev server\" · running\n- setup · exit 1" {
		t.Fatalf("list: %q %v", txt, err)
	}
	if txt, err := call(`{"name":"run","lines":"20"}`); err != nil || txt != "run · running · last 2 lines (cut to the last 16 KB)\nlistening on :3000\nGET / 200" {
		t.Fatalf("read: %q %v", txt, err)
	}
	if _, err := call(`{"name":"nope"}`); err == nil || !strings.Contains(err.Error(), "no terminal") {
		t.Fatalf("unknown terminal: %v", err)
	}
	if _, err := call(`{"name":"run","lines":"many"}`); err == nil {
		t.Fatal("lines that are no number")
	}
	if len(asked) != 3 || asked[1].Lines != 20 || asked[1].Session != "s1" || asked[0].Session != "s1" {
		t.Fatalf("asked %+v", asked)
	}
}
