package main

import (
	"testing"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/store"
)

// `sulky answer` lists who asks where it is not the agent, a confirmation
// as "confirm: …" and a page as "link: <url> (<host>)".
func TestAnswerHead(t *testing.T) {
	choice := acp.QuestionField{ID: "team", Kind: acp.FieldChoice}
	for _, c := range []struct {
		name string
		q    *acp.Question
		want string
	}{
		{"agent", &acp.Question{Fields: []acp.QuestionField{choice}}, "Which team?"},
		{"mcp choice", &acp.Question{From: acp.QuestionFromMCP, Server: "linear", Message: "Which team?", Fields: []acp.QuestionField{choice}}, "linear: Which team?"},
		{"mcp without a name", &acp.Question{From: acp.QuestionFromMCP, Fields: []acp.QuestionField{choice}}, "an MCP server: Which team?"},
		{"confirmation", &acp.Question{From: acp.QuestionFromMCP, Server: "linear", Confirm: true, Message: "Create it?", Fields: []acp.QuestionField{choice}}, "linear: confirm: Create it?"},
		{"harness confirmation", &acp.Question{From: acp.QuestionFromHarness, Confirm: true, Message: "Run setup?", Fields: []acp.QuestionField{choice}}, "the harness: confirm: Run setup?"},
		{"link", &acp.Question{From: acp.QuestionFromMCP, Server: "linear", Link: &acp.QuestionLink{URL: "https://linear.app/oauth", Host: "linear.app"}, Fields: []acp.QuestionField{choice}},
			"linear: link: https://linear.app/oauth (linear.app)"},
	} {
		if got := answerHead(store.Approval{Title: "Which team?", Question: c.q}); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
