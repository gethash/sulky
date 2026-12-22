package tui

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/msg"
)

const rejectedText = "push rejected in shop/web: origin/sulky/feat has 2 commits that are not here – the branch was rebased or amended after it was pushed"

// rejectedEntry is feat's proposal after a push origin refused.
func rejectedEntry(sentAt int64) api.InboxEntry {
	return api.InboxEntry{ID: "proposal:feat", Workspace: "shop/feat", Since: galleryNow.UnixMilli(),
		LastError:        rejectedText,
		LastErrorMessage: msg.New(msg.PushRejected, "repo", "shop/web", "branch", "sulky/feat", "commits", "2", "cause", "rewritten"),
		Review:           &api.InboxReview{Kind: api.ReviewPRProposed, Title: "Round the tax per order", SentBackAt: sentAt}}
}

func selectEntry(t *testing.T, m *Model, entries ...api.InboxEntry) {
	t.Helper()
	m.inbox = append(m.inbox, entries...)
	m.rebuild()
	pickEntry(m, entries[0].ID)
	if it, _ := m.selected(); it.entryID != entries[0].ID {
		t.Fatalf("entry %s not selected", entries[0].ID)
	}
}

// A rejected push shows its reason in the pane and the row; b sends it to
// the agent, then the block says so and b is gone from the footer.
func TestSendBackKey(t *testing.T) {
	m, f := setup(t)
	selectEntry(t, m, rejectedEntry(0))
	v := m.render()
	for _, want := range []string{"push rejected in shop/web: origin/sulky/feat has 2 commits", "b send to the agent · P open it again · x decline (with a reason)", "b send to agent · P open PR · x decline · d diff"} {
		if !strings.Contains(v, want) {
			t.Errorf("rejected proposal misses %q\n%s", want, v)
		}
	}
	key(t, m, "b")
	got := f.find(api.MInboxSendBack)
	if len(got) != 1 || !strings.Contains(got[0], `"entry":"proposal:feat"`) {
		t.Fatalf("send_back calls %v", got)
	}
	if m.flashErr || m.flash != "sent to the agent – it gets this after its turn" {
		t.Fatalf("flash %q err %v", m.flash, m.flashErr)
	}

	// The daemon marks it; the next inbox read shows the sent state.
	m.inbox, m.flash = nil, ""
	selectEntry(t, m, rejectedEntry(galleryNow.Add(-2*time.Minute).Unix()))
	v = m.render()
	if !strings.Contains(v, "sent to the agent 2m ago – it proposes again when it is done") || strings.Contains(v, "b send to") {
		t.Fatalf("after sending:\n%s", v)
	}
	if !strings.Contains(v, "P open PR · x decline · d diff") || !strings.Contains(v, "sent to the agent · pull request: Round") {
		t.Fatalf("footer or row after sending:\n%s", v)
	}
	key(t, m, "b")
	if len(f.find(api.MInboxSendBack)) != 1 || m.flash != "already sent to the agent" || !m.flashBusy || m.flashErr {
		t.Fatalf("b again: calls %v flash %q busy %v err %v", f.find(api.MInboxSendBack), m.flash, m.flashBusy, m.flashErr)
	}
}

// An ended agent is said in the daemon's terms: pull yourself.
func TestSendBackProposerEnded(t *testing.T) {
	m, f := setup(t)
	f.fail = func(method, _ string) error {
		if method == api.MInboxSendBack {
			return &api.Error{Code: api.CodeApp, Message: "the session that proposed it (s9) has ended", Msg: msg.New(msg.ProposerEnded, "session", "s9")}
		}
		return nil
	}
	selectEntry(t, m, rejectedEntry(0))
	key(t, m, "b")
	if !m.flashErr || m.flash != "the agent has ended – pull in the terminal, then P" {
		t.Fatalf("flash %q err %v", m.flash, m.flashErr)
	}
	f.fail = func(method, _ string) error { return errors.New("boom") }
	key(t, m, "b")
	if !m.flashErr || m.flash != "boom" {
		t.Fatalf("flash %q", m.flash)
	}
}

// b sends nothing while the pull request opens, when nothing failed, and
// away from a proposal; the plain proposal keeps its old keys.
func TestSendBackRefusals(t *testing.T) {
	m, f := setup(t)
	plain := rejectedEntry(0)
	plain.LastError, plain.LastErrorMessage = "", nil
	selectEntry(t, m, plain)
	if v := m.render(); strings.Contains(v, "b send to") || strings.Contains(v, "push rejected") {
		t.Fatalf("a proposal that did not fail:\n%s", v)
	}
	key(t, m, "b")
	if !m.flashErr || !strings.Contains(m.flash, "was not rejected") {
		t.Fatalf("flash %q err %v", m.flash, m.flashErr)
	}

	m.inbox = nil
	selectEntry(t, m, rejectedEntry(0))
	m.openingPR = map[string]bool{"shop/feat": true}
	key(t, m, "b")
	if m.flash != "already opening…" || !m.flashBusy {
		t.Fatalf("while opening: flash %q busy %v", m.flash, m.flashBusy)
	}

	m.inbox, m.openingPR = nil, nil
	m.rebuild()
	key(t, m, "enter", "l")
	key(t, m, "b")
	if !m.flashErr || !strings.Contains(m.flash, "no pull request proposal here") {
		t.Fatalf("no proposal: flash %q", m.flash)
	}
	if got := f.find(api.MInboxSendBack); len(got) != 0 {
		t.Fatalf("send_back calls %v", got)
	}
}

// At 80 columns the block still fits: the reason wraps, the keys line is
// the shortened one.
func TestSendBackAt80(t *testing.T) {
	m, _ := setup(t)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	selectEntry(t, m, rejectedEntry(0))
	for _, l := range strings.Split(m.render(), "\n") {
		if w := lipgloss.Width(l); w > 80 {
			t.Fatalf("line of %d cells: %q", w, l)
		}
	}
}
