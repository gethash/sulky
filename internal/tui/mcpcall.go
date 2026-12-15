package tui

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"strings"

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
