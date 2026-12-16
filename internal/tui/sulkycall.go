package tui

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/gethash/sulky/internal/attention"
)

// A call of sulky's own tools (Entry.Sulky) is worded on the trail as what
// it did to the workspaces, not as the harness's title ("sulky: wait",
// "execute"): "Started workspace shop/tax-tests · OpenCode · Sonnet 5.5",
// "Waited for 3 workspaces", with a short line of its answer under it. A
// running call says what it does ("Waiting for tax-tests"); a failed one
// is drawn "failed " + its base form ("failed start workspace tax-tests"),
// its error under it.

// sulkyWords words a call of sulky's tools in its state (the entry's tool
// status; failed also when a tool_failed entry followed): the node's text
// and the line under it ("" none). label names a model as its harness lists
// it (nil: as the planner passed it).
func sulkyWords(c *attention.SulkyCall, status string, failed bool, label func(harness, model string) string) (text, under string) {
	text, under = oneSulkyWords(c, status, failed, label)
	// Further calls of the same tool call (OpenCode's code) follow in
	// order: "Waited for a → Prompted b".
	for i := range c.More {
		t, _ := oneSulkyWords(&c.More[i], status, failed, label)
		text += " → " + t
	}
	return text, under
}

func oneSulkyWords(c *attention.SulkyCall, status string, failed bool, label func(harness, model string) string) (text, under string) {
	in := attention.SulkyInput{}
	if c.Input != nil {
		in = *c.Input
	}
	res := strings.TrimSpace(c.Result)
	state := "running"
	switch {
	case failed || status == "failed":
		state = "failed"
	case status == "completed":
		state = "done"
	}
	pick := func(running, done, base string) string {
		switch state {
		case "done":
			return done
		case "failed":
			return base
		}
		return running
	}
	if state == "failed" {
		under = firstLine(res)
	}
	switch c.Tool {
	case attention.ToolStartWorkspace:
		name := cmp.Or(in.Name, "a workspace")
		meta := agentMeta(in.Harness, in.Model, label)
		if w := stopWord(in.Stop); w != "" {
			meta += " · " + w
		}
		if state == "running" || state == "failed" {
			return pick("Starting workspace "+name, "", "start workspace "+name) + meta, cmp.Or(under, firstLine(in.Prompt))
		}
		if strings.HasPrefix(res, "Proposed") {
			return "Proposed workspace " + name + meta, firstLine(in.Prompt)
		}
		return "Started workspace " + cmp.Or(startedRef(res), name) + meta, firstLine(in.Prompt)
	case attention.ToolSendPrompt:
		ws := cmp.Or(in.Workspace, "a workspace")
		done := "Prompted " + ws
		if strings.HasPrefix(res, "Queued") {
			done = "Queued a prompt for " + ws
		}
		return pick("Prompting "+ws, done, "prompt "+ws), cmp.Or(under, firstLine(in.Text))
	case attention.ToolWait:
		what := waitWhat(in.Workspaces)
		if state == "done" {
			under = waitAnswer(res)
		}
		return pick("Waiting for "+what, "Waited for "+what, "wait for "+what), under
	case attention.ToolReadAnswer:
		ws := cmp.Or(in.Workspace, "a workspace")
		if state == "done" {
			_, answer, _ := strings.Cut(res, "\n")
			under = firstLine(answer)
		}
		return pick("Reading the answer of "+ws, "Read the answer of "+ws, "read the answer of "+ws), under
	case attention.ToolHarnesses:
		return pick("Listing the harnesses", "Listed the harnesses", "list the harnesses"), under
	case attention.ToolWorkspaces:
		return pick("Listing the started workspaces", "Listed the started workspaces", "list the started workspaces"), under
	case attention.ToolCommit:
		subject := quoted(in.Message)
		if state == "done" {
			under = firstLine(res)
		}
		return pick("Committing"+subject, "Committed"+subject, "commit"+subject), under
	case attention.ToolPullRequest:
		title := quoted(in.Title)
		done := "Opened a pull request" + title
		if strings.HasPrefix(res, "Proposed") {
			done = "Proposed a pull request" + title
		}
		return pick("Opening a pull request"+title, done, "open a pull request"+title), under
	case attention.ToolPRStatus:
		if state == "done" {
			under = firstLine(res)
		}
		return pick("Checking the pull requests", "Checked the pull requests", "check the pull requests"), under
	case attention.ToolReadTerminal:
		if in.Name == "" {
			return pick("Listing the terminals", "Listed the terminals", "list the terminals"), under
		}
		if state == "done" {
			under = firstLine(res) // "run · running · last 40 lines"
		}
		return pick("Reading terminal "+in.Name, "Read terminal "+in.Name, "read terminal "+in.Name), under
	}
	return "sulky: " + c.Tool, under
}

// agentMeta: " · OpenCode · Sonnet 5.5", or what of it the call named.
func agentMeta(harness, model string, label func(harness, model string) string) string {
	s := ""
	if harness != "" {
		s += " · " + agentName(harness)
	}
	if model != "" {
		if label != nil {
			model = label(harness, model)
		}
		s += " · " + model
	}
	return s
}

// startedRef is the workspace a start answered with: "Started workspace
// shop/tax-tests. Its agent …".
func startedRef(res string) string {
	rest, ok := strings.CutPrefix(res, "Started workspace ")
	if !ok {
		return ""
	}
	ref, _, _ := strings.Cut(firstLine(rest), " ")
	return strings.TrimSuffix(ref, ".")
}

// waitWhat: "tax-tests", "3 workspaces", "every started workspace".
func waitWhat(names []string) string {
	switch len(names) {
	case 0:
		return "every started workspace"
	case 1:
		return names[0]
	}
	return fmt.Sprintf("%d workspaces", len(names))
}

// waitAnswer is the line under a wait that returned: what changed
// ("go/done: waits for input · go/busy: ended"), else the answer's first
// sentence ("Nothing changed within 4s").
func waitAnswer(res string) string {
	if rest, ok := strings.CutPrefix(res, "Changed:"); ok {
		var lines []string
		for _, l := range strings.Split(rest, "\n") {
			if l = strings.TrimSpace(l); l != "" && l != "…" {
				lines = append(lines, l)
			}
		}
		return strings.Join(lines, " · ")
	}
	line := firstLine(res)
	if i := strings.Index(line, ". "); i >= 0 {
		line = line[:i]
	}
	if i := strings.Index(line, ": "); i >= 0 {
		line = line[:i]
	}
	return strings.TrimSuffix(line, ".")
}

// quoted: ` “subject”` from a message's first line, "" for none.
func quoted(s string) string {
	if s = firstLine(s); s == "" {
		return ""
	}
	return " “" + s + "”"
}
