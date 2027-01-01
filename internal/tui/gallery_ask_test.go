package tui

import (
	"testing"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

// Who asks (board 937): an MCP server or Claude Code itself asks a
// question, a yes/no confirmation, or to open a page. “Round tax per
// order” is in linear's MCP tool when it asks.

const linearOAuth = "https://linear.app/oauth/authorize?response_type=code&client_id=sulky-mcp&redirect_uri=http%3A%2F%2Flocalhost%3A43210%2Fcallback&state=9f2c7d41b8"

var (
	mcpChoice = &acp.Question{From: acp.QuestionFromMCP, Server: "linear", Message: "Which team gets the issue?",
		Fields: []acp.QuestionField{{ID: "team", Kind: acp.FieldChoice, Question: "Team", Required: true,
			Options: []acp.QuestionOption{{Value: "platform", Label: "Platform"}, {Value: "growth", Label: "Growth"}, {Value: "design", Label: "Design"}}}}}
	mcpConfirm = &acp.Question{From: acp.QuestionFromMCP, Server: "linear", Confirm: true, Message: "Create the issue “Round tax per order” in Platform?",
		Fields: []acp.QuestionField{{ID: acp.ConfirmField, Kind: acp.FieldChoice, Question: "Create the issue “Round tax per order” in Platform?",
			Options: []acp.QuestionOption{{Value: acp.ConfirmField, Label: "Continue"}}}}}
	harnessConfirm = &acp.Question{From: acp.QuestionFromHarness, Confirm: true, Message: "Run the repository's setup script before the tests?",
		Fields: []acp.QuestionField{{ID: acp.ConfirmField, Kind: acp.FieldChoice, Question: "Run the repository's setup script before the tests?",
			Options: []acp.QuestionOption{{Value: acp.ConfirmField, Label: "Continue"}}}}}
	mcpLink = &acp.Question{From: acp.QuestionFromMCP, Server: "linear", Message: "Sign in to linear to continue.",
		Link: &acp.QuestionLink{URL: linearOAuth, Host: "linear.app", ElicitationID: "mcp-oauth-1"},
		Fields: []acp.QuestionField{{ID: acp.LinkField, Kind: acp.FieldChoice, Question: "Sign in to linear to continue. " + linearOAuth,
			Options: []acp.QuestionOption{{Value: acp.LinkField, Label: "Opened"}}}}}
)

// askEntry is the entry's ask of a question, as the daemon writes it.
func askEntry(q *acp.Question) *attention.EntryAsk {
	a := &attention.EntryAsk{From: q.From, Server: q.Server}
	switch {
	case q.Link != nil:
		a.Kind, a.Host = attention.AskLink, q.Link.Host
	case q.Confirm:
		a.Kind = attention.AskConfirm
	}
	return a
}

// askDay is conceptDay with round-tax waiting on q.
func askDay(q *acp.Question, harness string) func() []projSpec {
	return func() []projSpec {
		ps := conceptDay()
		w := &ps[0].ws[0]
		s := named(sess("r1", harness, "subscription", attention.NeedsApproval, time.Minute, "⏸ "+q.Text()), "Opus 5.5", 14*time.Minute)
		w.sess = s
		w.approvals = []store.Approval{{ID: "r1:24", SessionID: "r1", Title: q.Text(), ToolKind: attention.ToolKindQuestion, RequestedAt: before(time.Minute), Question: q}}
		w.transcript = append(roundTax(), attention.Entry{Seq: 24, Kind: attention.KindPermission, Text: q.Text(), ToolKind: attention.ToolKindQuestion, Approval: "r1:24", TS: at(time.Minute), Ask: askEntry(q)})
		return ps
	}
}

// askedDay: the questions of askDay's kinds were answered, one after the
// other, and the agent works on.
func askedDay() []projSpec {
	ps := askDay(mcpChoice, "claude")()
	w := &ps[0].ws[0]
	s := *w.sess
	s.State, s.StateSince, s.LastSummary = attention.Running, before(20*time.Second), "⚙ Edit src/cart/tax.ts"
	w.sess, w.approvals = &s, nil
	w.transcript = append(roundTax(), []attention.Entry{
		{Seq: 24, Kind: attention.KindPermission, Text: mcpChoice.Text(), ToolKind: attention.ToolKindQuestion, Approval: "r1:24", TS: at(5 * time.Minute), Ask: askEntry(mcpChoice)},
		{Seq: 25, Kind: attention.KindDecision, Text: "answered: Platform", ToolKind: attention.ToolKindQuestion, Approval: "r1:24", TS: at(5 * time.Minute)},
		{Seq: 26, Kind: attention.KindPermission, Text: mcpConfirm.Text(), ToolKind: attention.ToolKindQuestion, Approval: "r1:26", TS: at(4 * time.Minute), Ask: askEntry(mcpConfirm)},
		{Seq: 27, Kind: attention.KindDecision, Text: "answered: continue", ToolKind: attention.ToolKindQuestion, Approval: "r1:26", TS: at(4 * time.Minute)},
		{Seq: 28, Kind: attention.KindPermission, Text: mcpLink.Text(), ToolKind: attention.ToolKindQuestion, Approval: "r1:28", TS: at(3 * time.Minute), Ask: askEntry(mcpLink)},
		{Seq: 29, Kind: attention.KindDecision, Text: "answered: opened linear.app, waiting for the page", ToolKind: attention.ToolKindQuestion, Approval: "r1:28", TS: at(3 * time.Minute)},
		{Seq: 30, Kind: attention.KindSystem, Text: "linear: the page is done", TS: at(150 * time.Second)},
		{Seq: 31, Kind: attention.KindPermission, Text: harnessConfirm.Text(), ToolKind: attention.ToolKindQuestion, Approval: "r1:31", TS: at(time.Minute), Ask: askEntry(harnessConfirm)},
		{Seq: 32, Kind: attention.KindDecision, Text: "declined: " + harnessConfirm.Text(), ToolKind: attention.ToolKindQuestion, Approval: "r1:31", TS: at(time.Minute)},
		{Seq: 33, Kind: kT, Text: "Edit src/cart/tax.ts", ToolCallID: "q1", ToolKind: "edit", TS: at(20 * time.Second), Files: []acp.Location{{Path: "src/cart/tax.ts"}}},
	}...)
	return ps
}

func init() {
	qs := func(keys ...string) func(t *testing.T, m *Model) {
		return func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, keys...) }
	}
	scenes = append(scenes,
		scene{id: "937-question-mcp", group: "Questions", title: "An MCP server asks: CHOOSE in the Inbox, “linear: …” on the second line, “linear asks:” dim in the pane's head (board 937)", cols: 120, rows: 26,
			data: askDay(mcpChoice, "claude"), concept: true, setup: qs()},
		scene{id: "937-question-mcp-form", group: "Questions", title: "a opens the form: the second line says “linear asks · MCP server”", cols: 100, rows: 24,
			data: askDay(mcpChoice, "claude"), concept: true, setup: qs("a", "down")},
		scene{id: "937-question-confirm", group: "Questions", title: "A confirmation: CONFIRM in the Inbox, “⏸ Confirm” in the pane; the form has the message, ↩ continues, x declines", cols: 100, rows: 24,
			data: askDay(mcpConfirm, "claude"), concept: true, setup: qs("a")},
		scene{id: "937-question-confirm-pane", group: "Questions", title: "Claude Code's own confirmation: the pane says who asks on its second line", cols: 120, rows: 26,
			data: askDay(harnessConfirm, "claude"), concept: true, setup: qs()},
		scene{id: "937-question-link", group: "Questions", title: "A page to open: host and the whole link; o opens it in the browser and answers, nothing opens on its own", cols: 100, rows: 24,
			data: askDay(mcpLink, "claude"), concept: true, setup: qs("a")},
		scene{id: "937-question-link-ssh", group: "Questions", title: "The same page with the daemon on another machine: the page reports back there, not here", cols: 100, rows: 26,
			data: askDay(mcpLink, "claude"), concept: true, setup: func(t *testing.T, m *Model) { onDevbox(t, m); pick(m, "inbox", "shop/round-tax"); key(t, m, "a") }},
		scene{id: "937-question-link-pane", group: "Questions", title: "A page to open in the pane and the Inbox: OPEN PAGE, the host, “linear asks”", cols: 120, rows: 26,
			data: askDay(mcpLink, "claude"), concept: true, setup: qs()},
		scene{id: "937-question-after", group: "Questions", title: "After: the trail says what was chosen, continued, opened (waiting, then done) and declined, and who asked", cols: 120, rows: 32,
			data: askedDay, concept: true, setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/round-tax"); drive(t, m, m.afterSelection(), 0) }},
	)
}
