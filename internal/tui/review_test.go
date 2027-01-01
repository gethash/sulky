package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/store"
)

// quietDay is calmDay without the failed setup: nothing waits for the
// person.
func quietDay() []projSpec {
	ps := calmDay()
	for pi := range ps {
		var keep []wsSpec
		for _, w := range ps[pi].ws {
			if w.state != string(store.WSError) {
				keep = append(keep, w)
			}
		}
		ps[pi].ws = keep
	}
	return ps
}

// reviewOnlyDay is quietDay with one agent proposal: nothing waits for an
// answer, one pull request waits for a look.
func reviewOnlyDay() []projSpec {
	ps := quietDay()
	for i, w := range ps[0].ws {
		if w.kind == "worktree" && w.sess != nil {
			ps[0].ws[i].proposal = &api.InboxReview{Kind: api.ReviewPRProposed, Title: "Round the tax per order, not per line", Draft: true,
				Body: "Rounds the tax once per order; the two tests that asserted per-line rounding now assert per order."}
			break
		}
	}
	return ps
}

func sectionOf(m *Model) string {
	if m.sel < 0 || m.sel >= len(m.items) {
		return ""
	}
	return m.items[m.sel].section
}

// Proposals stand in Review between Needs you and Projects; the header
// and the Needs you count leave them out.
func TestReviewSectionHoldsTheProposals(t *testing.T) {
	m, _ := conceptModel(t, planDay())
	waiting := 0
	for _, e := range m.inbox {
		if !isProposal(e) {
			waiting++
		}
	}
	if waiting == 0 || waiting == len(m.inbox) {
		t.Fatalf("the staged day must have both kinds: %d of %d wait", waiting, len(m.inbox))
	}
	v := plain(m)
	if h := strings.SplitN(v, "\n", 2)[0]; !strings.Contains(h, "needs you "+fmt.Sprint(waiting)+" ") {
		t.Errorf("header %q: want needs you %d", h, waiting)
	}
	need, review, projects := strings.Index(v, "Needs you ("+fmt.Sprint(waiting)+")"), strings.Index(v, "Review (2)"), strings.Index(v, "Projects")
	if need < 0 || review < need || projects < review {
		t.Fatalf("Needs you, Review, Projects out of order (%d %d %d):\n%s", need, review, projects, v)
	}
	if n := strings.Count(v, "PROPOSED"); n != 2 || strings.Index(v, "PROPOSED") < review || strings.LastIndex(v, "PROPOSED") > projects {
		t.Errorf("both proposals belong between Review and Projects:\n%s", v)
	}
	for _, it := range m.items {
		if (it.proposal != nil || it.wsProposal != nil) != (it.section == "review") {
			t.Errorf("row %s in section %q", it.ref, it.section)
		}
	}
}

// With nothing that needs you, the header and the section say so and
// Review still shows.
func TestReviewWithNothingWaiting(t *testing.T) {
	m, _ := conceptModel(t, reviewOnlyDay())
	v := plain(m)
	if h := strings.SplitN(v, "\n", 2)[0]; !strings.Contains(h, "nothing waits for you") {
		t.Errorf("header %q", h)
	}
	need, review, projects := strings.Index(v, "Needs you  nothing waits for you"), strings.Index(v, "Review (1)"), strings.Index(v, "Projects")
	if need < 0 || review < need || projects < review || !strings.Contains(v, "PROPOSED") {
		t.Fatalf("Needs you, Review, Projects out of order (%d %d %d):\n%s", need, review, projects, v)
	}
	if sectionOf(m) != "review" {
		t.Errorf("the first selectable row is the proposal: section %q", sectionOf(m))
	}
	key(t, m, "n")
	if !strings.Contains(m.flash, "nothing waits for you") {
		t.Errorf("n with only Review rows: flash %q", m.flash)
	}
	if sectionOf(m) != "review" {
		t.Errorf("n must not move onto a board row: section %q", sectionOf(m))
	}
}

// n walks the rows that need you and never stops on Review.
func TestNextWaitingSkipsReview(t *testing.T) {
	m, _ := conceptModel(t, planDay())
	for i := 0; i < len(m.inbox)+2; i++ {
		key(t, m, "n")
		if s := sectionOf(m); s != "inbox" {
			t.Fatalf("n %d landed in section %q", i, s)
		}
	}
}

// tab goes Needs you, Review, Projects and round again, and skips a
// section with no rows.
func TestTabCyclesNeedsYouReviewProjects(t *testing.T) {
	m, _ := conceptModel(t, planDay())
	pick(m, "inbox", m.items[0].ref)
	m.sel = 0
	var got []string
	for i := 0; i < 4; i++ {
		got = append(got, sectionOf(m))
		key(t, m, "tab")
	}
	if strings.Join(got, ",") != "inbox,review,board,inbox" {
		t.Fatalf("tab order %v", got)
	}

	m, _ = conceptModel(t, reviewOnlyDay())
	got = nil
	for i := 0; i < 3; i++ {
		got = append(got, sectionOf(m))
		key(t, m, "tab")
	}
	if strings.Join(got, ",") != "review,board,review" {
		t.Fatalf("tab order without Needs you %v", got)
	}

	m, _ = conceptModel(t, quietDay())
	got = nil
	for i := 0; i < 3; i++ {
		got = append(got, sectionOf(m))
		key(t, m, "tab")
	}
	if strings.Join(got, ",") != "board,board,board" {
		t.Fatalf("tab order with neither %v", got)
	}
}

// The keys of a proposal row do what they did in Needs you.
func TestReviewRowKeysUnchanged(t *testing.T) {
	m, r := conceptModel(t, planDay())
	pickEntry(m, "wsproposal:p7")
	if sectionOf(m) != "review" {
		t.Fatalf("section %q", sectionOf(m))
	}
	key(t, m, "y")
	if len(r.find(api.MWorkspaceAcceptProposal)) != 1 {
		t.Fatalf("y on a proposal in Review: %v", r.calls)
	}
}

// Every question names its keys in one foot line, in one of two forms.
func TestConfirmFootGrammar(t *testing.T) {
	for _, c := range []struct {
		verb    string
		yesOnly bool
		want    string
	}{
		{"stop", false, "y/enter stop   esc cancel"},
		{"purge", true, "y purge   esc cancel · enter does not confirm"},
	} {
		if got := ansi.Strip(confirmFootOf(c.verb, c.yesOnly)); got != c.want {
			t.Errorf("foot %q, want %q", got, c.want)
		}
	}

	m, _ := conceptModel(t, nil)
	pick(m, "inbox", "shop/search-ui")
	key(t, m, "s")
	if foot := ansi.Strip(m.footer()); !strings.Contains(foot, "y/enter stop   esc cancel") || strings.Contains(foot, "[y/N]") {
		t.Fatalf("s:\n%s", foot)
	}
	key(t, m, "esc")
	key(t, m, "H")
	if foot := ansi.Strip(m.footer()); !strings.Contains(foot, "y/enter hand off   esc cancel") {
		t.Fatalf("H:\n%s", foot)
	}
	key(t, m, "esc")
	if m.mode != inputNone {
		t.Fatalf("mode %v", m.mode)
	}
}

func init() {
	scenes = append(scenes,
		scene{id: "overview-review", group: "Overview", title: "Needs you counts what waits for an answer; a workspace proposal and a pull request proposal stand in Review, between it and Projects", cols: 140, rows: 40, data: planDay, concept: true,
			setup: func(t *testing.T, m *Model) { pickEntry(m, "wsproposal:p7") }},
		scene{id: "overview-review-only", group: "Overview", title: "Nothing waits for you, one proposal waits in Review: the header is calm, the section still shows", cols: 140, rows: 30, data: reviewOnlyDay},
	)
}
