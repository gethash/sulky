package tui

import (
	"testing"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

// The staged questions of board 931: “Round tax per order” asks where to
// round before it edits the cart.

var roundWhere = acp.QuestionField{ID: "where", Kind: acp.FieldChoice, Title: "Rounding", Question: "Where should tax be rounded?",
	Options: []acp.QuestionOption{
		{Value: "order", Label: "Per order", Description: "Round once on the order total; line items keep full precision."},
		{Value: "line", Label: "Per line item", Description: "Round every line, as today; totals can drift by a cent."},
		{Value: "group", Label: "Per tax group", Description: "Round each rate's sum, as some invoices print it.", Preview: "VAT 19 %  5.70\nVAT 7 %   0.84"},
	},
	Other: &acp.QuestionOther{ID: "where_other", Label: "Other"}}

var roundQuestions = []acp.QuestionField{
	roundWhere,
	{ID: "regions", Kind: acp.FieldMulti, Title: "Regions", Question: "Which regions first?",
		Options: []acp.QuestionOption{{Value: "de", Label: "Germany"}, {Value: "at", Label: "Austria"}, {Value: "ch", Label: "Switzerland"}, {Value: "nl", Label: "Netherlands"}},
		Other:   &acp.QuestionOther{ID: "regions_other", Label: "Other"}},
	{ID: "shipping", Kind: acp.FieldBool, Title: "Shipping", Question: "Round the shipping too?"},
}

// codexQuestion is a required question with a note, as Codex asks it.
var codexQuestion = acp.QuestionField{ID: "rounding", Kind: acp.FieldChoice, Title: "Rounding", Question: "Where should tax be rounded?", Required: true,
	Options: []acp.QuestionOption{
		{Value: "Per order", Label: "Per order", Description: "Round once on the order total."},
		{Value: "Per line item", Label: "Per line item", Description: "Round every line, as today."},
		{Value: "None of the above", Label: "None of the above", Description: "Say what you want in the note."},
	},
	Other: &acp.QuestionOther{ID: "rounding_note", Label: "Note"}}

// questionDayWith is conceptDay with round-tax asking fields, by harness.
func questionDayWith(harness string, fields ...acp.QuestionField) func() []projSpec {
	return func() []projSpec {
		ps := conceptDay()
		w := &ps[0].ws[0]
		q := &acp.Question{Fields: fields}
		s := named(sess("r1", harness, "subscription", attention.NeedsApproval, time.Minute, "⏸ "+q.Text()), "Opus 5.5", 14*time.Minute)
		w.sess = s
		w.approvals = []store.Approval{{ID: "r1:24", SessionID: "r1", Title: q.Text(), ToolKind: attention.ToolKindQuestion, RequestedAt: before(time.Minute), Question: q}}
		w.transcript = append(roundTax(), attention.Entry{Seq: 24, Kind: attention.KindPermission, Text: q.Text(), ToolKind: attention.ToolKindQuestion, Approval: "r1:24", TS: at(time.Minute)})
		return ps
	}
}

var (
	questionDay      = questionDayWith("claude", roundWhere)
	questionsDay     = questionDayWith("claude", roundQuestions...)
	questionCodexDay = questionDayWith("codex", codexQuestion)
)

// questionClosedDay: the question was answered, skipped or withdrawn
// (decision), and the agent works on.
func questionClosedDay(decision, answer string) func() []projSpec {
	return func() []projSpec {
		ps := questionDay()
		w := &ps[0].ws[0]
		s := *w.sess
		s.State, s.StateSince, s.LastSummary = attention.Running, before(20*time.Second), "⚙ Edit src/cart/tax.ts"
		w.sess, w.approvals = &s, nil
		text := decision + ": " + answer
		if answer == "" {
			text = decision + ": " + roundWhere.Question
		}
		w.transcript = append(w.transcript,
			attention.Entry{Seq: 25, Kind: attention.KindDecision, Text: text, ToolKind: attention.ToolKindQuestion, Approval: "r1:24", TS: at(40 * time.Second)},
			attention.Entry{Seq: 26, Kind: kT, Text: "Edit src/cart/tax.ts", ToolCallID: "q1", ToolKind: "edit", TS: at(20 * time.Second), Files: []acp.Location{{Path: "src/cart/tax.ts"}}},
		)
		return ps
	}
}

func init() {
	qs := func(keys ...string) func(t *testing.T, m *Model) {
		return func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, keys...) }
	}
	after := func(t *testing.T, m *Model) { pick(m, "board", "shop/round-tax"); drive(t, m, m.afterSelection(), 0) }
	scenes = append(scenes,
		scene{id: "931-question-pane", group: "Questions", title: "The agent asks with choices: ⏸ Choose in the pane and CHOOSE in the Inbox; a answers, x skips (board 931)", cols: 120, rows: 26,
			data: questionDay, concept: true, setup: qs()},
		scene{id: "931-question-form", group: "Questions", title: "a opens the form in the pane's place: digits pick, ↑/↓ move, ↩ sends, esc closes and the question stays open", cols: 100, rows: 24,
			data: questionDay, concept: true, setup: qs("a", "down")},
		scene{id: "931-question-other", group: "Questions", title: "o types an answer of the agent's “Other”", cols: 100, rows: 24,
			data: questionDay, concept: true, setup: qs("a", "o", "R", "o", "u", "n", "d", " ", "a", "t", " ", "c", "h", "e", "c", "k", "o", "u", "t")},
		scene{id: "931-question-multi", group: "Questions", title: "Several questions: one at a time, ↩ goes on, ←/→ go back; a multiple choice toggles", cols: 100, rows: 24,
			data: questionsDay, concept: true, setup: qs("a", "1", "enter", "1", "3")},
		scene{id: "931-question-multi-pane", group: "Questions", title: "Several questions in the pane: the first one, and how many", cols: 120, rows: 26,
			data: questionsDay, concept: true, setup: qs()},
		scene{id: "931-question-codex", group: "Questions", title: "Codex: an answer is required; ↩ without a pick says so, x skips and Codex reads it as no answer", cols: 100, rows: 24,
			data: questionCodexDay, concept: true, setup: qs("a", "o", "esc", "enter")},
		scene{id: "931-question-answered", group: "Questions", title: "After the answer: the trail says what was chosen", cols: 120, rows: 26,
			data: questionClosedDay(attention.DecisionAnswered, "Per order"), concept: true, setup: after},
		scene{id: "931-question-skipped", group: "Questions", title: "Skipped (x), or withdrawn by the agent: one dim line", cols: 120, rows: 26,
			data: questionClosedDay(attention.DecisionDeclined, ""), concept: true, setup: after},
		scene{id: "931-question-nocolor", group: "Questions", title: "With colours off the marks still say it: (•), [x], the reverse cursor line", cols: 80, rows: 24, noColor: true,
			data: questionsDay, concept: true, setup: qs("a", "enter", "2", "4", "down")},
	)
}
