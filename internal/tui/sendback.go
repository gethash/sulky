package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/msg"
)

// proposalFailure is why the push of an agent's proposed pull request was
// rejected (the entry's LastError, the daemon's own words) and whether the
// person has sent it back to the agent since.
type proposalFailure struct {
	reason string
	sentAt int64 // inbox.send_back, unix seconds; 0 until then
}

// failureOf reads a rejected push off a proposal's inbox entry (the only
// failure the daemon keeps there); nil when its push was not rejected (or
// the agent proposed again).
func failureOf(e *api.InboxEntry) *proposalFailure {
	if e == nil || e.Review == nil || e.LastErrorMessage == nil || e.LastErrorMessage.ID != msg.PushRejected {
		return nil
	}
	return &proposalFailure{reason: e.LastError, sentAt: e.Review.SentBackAt}
}

// rowWords lead the proposal row's second line in Needs you: the state the
// proposal is in, dim, before the agent's title.
func (f *proposalFailure) rowWords() string {
	switch {
	case f == nil:
		return ""
	case f.sentAt > 0:
		return "sent to the agent · "
	}
	return "push rejected · "
}

// paneLines is the failure in the proposal's block: the reason in red,
// wrapped under its "!", then what the keys do. Once sent, a dim line says
// so and the keys line is left to the footer.
func (f *proposalFailure) paneLines(w int, now time.Time) string {
	var out []string
	for i, l := range strings.Split(wrap(f.reason, w-2), "\n") {
		lead := "  "
		if i == 0 {
			lead = "! "
		}
		out = append(out, sErr.Render(lead+strings.TrimRight(l, " ")))
	}
	if f.sentAt > 0 {
		out = append(out, sDim.Render(truncate("sent to the agent "+ago(f.sentAt*1000, now)+" ago – it proposes again when it is done", w)))
		return strings.Join(out, "\n")
	}
	keys := "b send to the agent · P open it again · x decline (with a reason)"
	out = append(out, sBold.Render("b send to the agent")+sDim.Render(strings.TrimPrefix(keys, "b send to the agent")))
	return strings.Join(out, "\n")
}

// sendBackKey is b: it sends the agent the reason its proposed pull
// request failed to open (inbox.send_back); the daemon queues a prompt
// that carries the remedy, and the agent proposing again clears the
// failure. Nothing is forced or pushed.
func (m *Model) sendBackKey(it item) tea.Cmd {
	p := m.proposalOf(it.ref)
	if p == nil {
		return flash("no pull request proposal here – b sends back one whose push was rejected", true)
	}
	if m.openingPR[it.ref] {
		return m.refuseWhileOpening(it.ref)
	}
	f := failureOf(p)
	switch {
	case f == nil:
		return flash("its push was not rejected – nothing to send back", true)
	case f.sentAt > 0:
		m.flash, m.flashErr, m.flashBusy, m.flashAt = "already sent to the agent", false, true, time.Now()
		return nil
	}
	entry := p.ID
	return func() tea.Msg {
		if err := m.call(api.MInboxSendBack, api.InboxSendBackParams{Entry: entry}, nil); err != nil {
			if ae, ok := err.(*api.Error); ok && ae.Msg != nil && ae.Msg.ID == msg.ProposerEnded {
				return flashMsg{"the agent has ended – pull in the terminal, then P", true}
			}
			return flashMsg{err.Error(), true}
		}
		return flashMsg{"sent to the agent – it gets this after its turn", false}
	}
}
