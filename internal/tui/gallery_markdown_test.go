package tui

import (
	"testing"
	"time"

	"github.com/gethash/sulky/internal/attention"
)

// An agent's message drawn as Markdown (board 107): the board's message
// in the pane of “Tax on discounted items”, in the dark and light look and
// without colours.

// markdownMessage is board 107's message, with the link in the shape the
// agent wrote it.
const markdownMessage = board107MD

// markdownDay is conceptDay with the board's message as the last answer of
// the cart-tax workspace.
func markdownDay() []projSpec {
	ps := conceptDay()
	for i := range ps[0].ws {
		w := &ps[0].ws[i]
		if w.name != "cart-tax" {
			continue
		}
		w.transcript = []attention.Entry{
			{Seq: 1, Kind: kP, Text: "Summarize the change for the PR, with a table and the new code.", TS: at(8 * time.Minute)},
			{Seq: 2, Kind: kM, Text: markdownMessage, TS: at(2 * time.Minute)},
		}
	}
	return ps
}

func init() {
	show := func(t *testing.T, m *Model) { pick(m, "board", "shop/cart-tax") }
	scenes = append(scenes,
		scene{id: "markdown-message", group: "Markdown", title: "An agent message as Markdown: headings, lists, tasks, quote, rule, table, fenced code, image (board 107)",
			cols: 140, rows: 60, data: markdownDay, concept: true, setup: show},
		scene{id: "markdown-message-light", group: "Markdown", title: "The same in the light look", cols: 140, rows: 60, light: true,
			data: markdownDay, concept: true, setup: show},
		scene{id: "markdown-message-nocolor", group: "Markdown", title: "NO_COLOR keeps the glyphs, bold and underline", cols: 140, rows: 60, noColor: true,
			data: markdownDay, concept: true, setup: show},
	)
}
