package tui

import (
	"testing"
	"time"

	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

// The bottom of the session (board 201): a start warning stands in the
// trail at the start of its run, and an MCP approval is said in words with
// its arguments as key: value lines.

// startWarningDay is conceptDay with “Round tax per order” running on
// Codex, whose default model the account may not use: the shim's
// start_warnings record is the trail's second entry.
func startWarningDay() []projSpec {
	ps := conceptDay()
	w := &ps[0].ws[0]
	s := *w.sess
	s.Harness, s.ModelName = "codex", "GPT-6.3 Astra"
	s.Warnings = []string{"the agent's default model “gpt-5.5” is not available to this account – using gpt-6.3-astra"}
	w.sess = &s
	var es []attention.Entry
	for i, e := range roundTax() {
		es = append(es, e)
		if i == 0 {
			es = append(es, attention.Entry{Kind: kS, Text: s.Warnings[0], TS: e.TS, Warning: true})
		}
	}
	for i := range es {
		es[i].Seq = int64(i + 1)
	}
	w.transcript = es
	return ps
}

// mcpApprovalDay is conceptDay with two MCP approvals: sulky's own
// pull_request tool in “Round tax per order”, another server's tool in
// “New facet panel”.
func mcpApprovalDay() []projSpec {
	ps := conceptDay()
	tax := &ps[0].ws[0]
	tax.sess.LastSummary = "⏸ sulky: pull_request"
	tax.approvals = []store.Approval{{ID: "r1:18", SessionID: "r1", Title: "sulky: pull_request", ToolKind: "execute", MCP: "sulky.pull_request",
		Detail: `{"title":"Round the order tax once, on the total","body":"Rounding per line item let a basket of three items drift by a cent against its invoice.\n\nTax is now rounded once in orderTotal().","draft":true,"base":"main"}`}}
	tax.transcript = tr(
		kP, "Make sure nothing else rounds per line item, then fix the callers.",
		kT, "Edit src/cart/tax.ts",
		kM, "The fix is in and the tests pass. I'll propose the pull request.",
		kPm, "sulky: pull_request",
	)
	asMCP(tax.transcript, tax.approvals[0])
	facet := &ps[0].ws[1]
	s := *facet.sess
	s.State, s.StateSince, s.LastSummary = attention.NeedsApproval, before(4*time.Minute), "⏸ github: create_issue"
	facet.sess = &s
	facet.approvals = []store.Approval{{ID: "r2:9", SessionID: "r2", Title: "github: create_issue", ToolKind: "execute", MCP: "github.create_issue",
		Detail: `{"repo":"acme/shop","title":"Old facet filters still read the legacy index","labels":["search","tech-debt"],"assignee":null,"body":"The new panel no longer needs the legacy facet index; the old filters should move over before it is dropped."}`}}
	facet.transcript = tr(
		kP, "Replace the facet sidebar with the new panel from the design.",
		kT, "Edit src/search/FacetPanel.tsx",
		kM, "The old filters still read the legacy index. I'll file an issue so it is not forgotten.",
		kPm, "github: create_issue",
	)
	asMCP(facet.transcript, facet.approvals[0])
	return ps
}

// asMCP makes the permission entry of es the one the daemon writes for the
// MCP call of a: the harness's title, the arguments as JSON on the next line.
func asMCP(es []attention.Entry, a store.Approval) {
	for i := range es {
		if es[i].Kind == kPm {
			es[i].MCP, es[i].Text = a.MCP, a.Title+"\n"+a.Detail
		}
	}
}

func init() {
	scenes = append(scenes,
		scene{id: "trail-start-warning", group: "Concept", title: "A start warning stands in the trail under its run's divider, yellow, wrapped under its own text; the header carries no warning line (board 201)", cols: 100, rows: 40,
			data: startWarningDay, concept: true,
			setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax") }},
		scene{id: "approval-mcp", group: "Concept", title: "An MCP approval of sulky's own tool, in words: the row and the pane's first line read “Approve · propose pull request …”, the arguments follow as key: value (board 201)", cols: 120, rows: 40,
			data: mcpApprovalDay, concept: true,
			setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax") }},
		scene{id: "approval-mcp-other", group: "Concept", title: "Another server's tool reads “Approve · server: tool”, long values cut with …; a, A and x answer as before (board 201)", cols: 120, rows: 40,
			data: mcpApprovalDay, concept: true,
			setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/facet-panel") }},
		scene{id: "trail-plan-node", group: "Concept", title: "A plan stands in the trail of its turn as one line, “▤ plan · heading”, also in an earlier run; the newest plan is read with i (board 201)", cols: 120, rows: 40,
			data: conceptDay, concept: true, archive: true,
			setup: func(t *testing.T, m *Model) { openArchivedRow(t, m, "shop", archTaxID) }},
		scene{id: "approval-mcp-args", group: "Concept", title: "I reads the MCP call's arguments whole in the pager: each key on its line, its value under it, line breaks kept (board 201)", cols: 100, rows: 24,
			data: mcpApprovalDay, concept: true,
			setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, "I") }},
	)
}
