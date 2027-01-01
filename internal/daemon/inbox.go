package daemon

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/forge"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/supervisor"
	"github.com/gethash/sulky/internal/testhook"
	"github.com/gethash/sulky/internal/workspace"
)

// Inbox entry ids (api.InboxEntry.ID).
func sessionEntry(id string) string      { return "session:" + id }
func setupEntry(wsID string) string      { return "setup:" + wsID }
func prEntry(wsID, repoID string) string { return "pr:" + wsID + "/" + repoID }
func proposalEntry(wsID string) string   { return proposalPrefix + wsID }

// Prefixes of the proposal entries' ids, for the code that reads an id back.
const (
	proposalPrefix   = "proposal:"
	wsProposalPrefix = "wsproposal:"
)

// isQuestion: the agent's last line asks something.
func isQuestion(summary string) bool { return strings.HasSuffix(strings.TrimSpace(summary), "?") }

// prReady: an open pull request whose checks passed (or that has none)
// and that the forge can merge.
func prReady(r store.WorkspaceRepo) bool {
	return r.PRNumber > 0 && r.PRState == "open" && (r.PRChecks == forge.ChecksSuccess || r.PRChecks == forge.ChecksNone) &&
		r.PRMergeable != nil && *r.PRMergeable
}

// checksRunning: checks run on one of the workspace's open pull requests.
func checksRunning(w store.Workspace) bool {
	for _, r := range w.Repos {
		if r.PRState == "open" && r.PRChecks == forge.ChecksPending {
			return true
		}
	}
	return false
}

// sessionBusy: the session works on a turn (a snooze until it is done
// waits).
func sessionBusy(state string) bool {
	switch state {
	case attention.Running, attention.Starting, attention.NeedsApproval, attention.Stalled:
		return true
	}
	return false
}

// inboxEntries lists the inbox with what a person put aside applied;
// without all, only what waits (no pull requests, nothing snoozed).
func (d *Daemon) inboxEntries(all bool) ([]api.InboxEntry, error) {
	rows, err := d.board()
	if err != nil {
		return nil, err
	}
	holds, err := d.store.InboxHolds()
	if err != nil {
		return nil, err
	}
	// What a planner's wait holds back leaves only now: its holds stay.
	entries := withoutWaitedOn(applyHolds(d.inboxOf(rows), holds, holdWorld(rows), time.Now()), waitedOn(rows, d.sup.Waits()))
	if all {
		return entries, nil
	}
	waiting := entries[:0]
	for _, e := range entries {
		if e.Snoozed == nil && (e.Review == nil || (e.Review.Kind != api.ReviewPRReady && e.Review.Kind != api.ReviewPRProposed && e.Review.Kind != api.ReviewWorkspaceProposed)) {
			waiting = append(waiting, e)
		}
	}
	return waiting, nil
}

// heldByWait reports whether a planner's wait holds the session back
// (waitedOn), for the notifier.
func (d *Daemon) heldByWait(sessionID string) bool {
	waits := d.sup.Waits()
	if len(waits) == 0 {
		return false
	}
	rows, err := d.board()
	if err != nil {
		return false
	}
	return waitedOn(rows, waits)[sessionID]
}

// waitedOn are the sessions whose inbox entry a planner's wait holds
// back: the live session of a workspace an agent started, waiting for a
// prompt (its turn ended), while a live session of the planner's workspace
// runs a call of sulky's wait that covers it (by name, or all), or ran one
// in its running turn (supervisor.Waits). The planner answers it after the
// wait returns; whatever else waits (an approval, an error, a rate limit)
// the planner cannot answer, so it stays. An overlay of the inbox, like
// stalled is one of a state: the workspace keeps its state everywhere else.
func waitedOn(rows []store.BoardRow, waits []supervisor.Wait) map[string]bool {
	if len(waits) == 0 {
		return nil
	}
	refs := map[string]string{} // workspace id → ref
	for _, r := range rows {
		refs[r.Workspace.ID] = r.Workspace.Ref()
	}
	out := map[string]bool{}
	for _, r := range rows {
		s := r.Session
		if s == nil || s.EndedAt != 0 || s.State != attention.AwaitingInput || r.Workspace.SpawnedByWorkspace == "" {
			continue
		}
		for _, w := range waits {
			if refs[w.WorkspaceID] == r.Workspace.SpawnedByWorkspace && w.Cover.Covers(r.Workspace.Ref()) {
				out[s.ID] = true
			}
		}
	}
	return out
}

// withoutWaitedOn leaves out the entries of the sessions a wait holds back.
func withoutWaitedOn(entries []api.InboxEntry, hidden map[string]bool) []api.InboxEntry {
	if len(hidden) == 0 {
		return entries
	}
	out := entries[:0]
	for _, e := range entries {
		if e.ID != sessionEntry(e.SessionID) || !hidden[e.SessionID] {
			out = append(out, e)
		}
	}
	return out
}

// inbox lists what waits for a person: sessions in an inbox state and
// workspaces whose setup failed, most urgent / oldest first (§7.3), and
// finished work to look at: a turn that ended without a question, a pull
// request ready to merge. setupEnded tells when a setup ended, for
// failures recorded before the workspace's state_since existed (0 if its
// terminal is gone).
func inbox(rows []store.BoardRow, setupEnded func(wsID string) int64) []api.InboxEntry {
	var out []api.InboxEntry
	for _, r := range rows {
		if r.Workspace.State == store.WSError {
			out = append(out, api.InboxEntry{
				ID: setupEntry(r.Workspace.ID), ProjectID: r.Project.ID, ProjectName: r.Project.Name, Workspace: r.Workspace.Ref(),
				State: attention.SetupFailed, Since: cmp.Or(r.Workspace.StateSince, setupEnded(r.Workspace.ID)), LastError: r.Workspace.StateDetail, LastErrorMessage: r.Workspace.StateMessage,
			})
		}
		s := r.Session
		if p := r.Proposal; p != nil {
			e := api.InboxEntry{
				ID: proposalEntry(r.Workspace.ID), ProjectID: r.Project.ID, ProjectName: r.Project.Name, Workspace: r.Workspace.Ref(),
				Since: p.CreatedAt, Review: &api.InboxReview{Kind: api.ReviewPRProposed, Title: p.Title, Body: p.Body, Draft: p.Draft, SentBackAt: p.SentBackAt},
				LastError: p.FailureText, LastErrorMessage: p.Failure,
			}
			if s != nil {
				e.SessionID, e.State, e.Harness, e.Ended = s.ID, s.State, s.Harness, s.EndedAt != 0
			}
			out = append(out, e)
		}
		for _, repo := range r.Workspace.Repos {
			if !prReady(repo) {
				continue
			}
			e := api.InboxEntry{
				ID: prEntry(r.Workspace.ID, repo.RepoID), ProjectID: r.Project.ID, ProjectName: r.Project.Name, Workspace: r.Workspace.Ref(),
				Since: repo.PRSince, Review: &api.InboxReview{Kind: api.ReviewPRReady, Repo: repo.RepoID, PRNumber: repo.PRNumber, PRURL: repo.PRURL},
			}
			if repo.PRChecks == forge.ChecksSuccess {
				e.Review.Checks = forge.ChecksSuccess
			}
			if s != nil {
				e.SessionID, e.State, e.Harness, e.Ended = s.ID, s.State, s.Harness, s.EndedAt != 0
			}
			out = append(out, e)
		}
		if s == nil || !attention.InInbox(s.State) {
			continue
		}
		e := api.InboxEntry{
			ID: sessionEntry(s.ID), ProjectID: r.Project.ID, ProjectName: r.Project.Name, Workspace: r.Workspace.Ref(), SessionID: s.ID,
			State: s.State, Since: s.StateSince, Harness: s.Harness, Summary: s.LastSummary, LastError: s.LastError, LastErrorMessage: s.LastErrorMessage,
			Ended: s.EndedAt != 0, Approvals: r.Approvals, RateLimitResetsAt: s.RateLimitResetsAt, PromptQueuedFor: s.PromptQueuedFor,
		}
		// A turn that ended with something said and no question in its last
		// line is finished work; a session that never ran one, or asks, waits
		// for an answer.
		if s.State == attention.AwaitingInput && s.LastSummary != "" && !isQuestion(s.LastSummary) {
			e.Review = &api.InboxReview{Kind: api.ReviewTurnEnded, Files: s.TurnFiles}
		}
		out = append(out, e)
	}
	attention.SortInbox(out)
	return out
}

// inboxOf is the inbox of the board's rows with the proposed workspaces,
// which belong to no workspace of their own.
func (d *Daemon) inboxOf(rows []store.BoardRow) []api.InboxEntry {
	out := inbox(rows, d.setupEnded)
	// A finished turn's files include those only its shell calls wrote,
	// recorded after the fold counted the turn's edits.
	for i, e := range out {
		if e.Review == nil || e.Review.Kind != api.ReviewTurnEnded {
			continue
		}
		for _, r := range rows {
			if r.Session != nil && r.Session.ID == e.SessionID {
				out[i].Review.Files += d.lastTurnShellFiles(*r.Session)
				break
			}
		}
	}
	if ws := d.wsProposalEntries(rows); len(ws) > 0 {
		out = append(out, ws...)
		attention.SortInbox(out)
	}
	return out
}

// world is what holds wait for, read from the board.
type world struct {
	states map[string]string // session id → state (latest sessions)
	checks map[string]bool   // entry → its workspace's pull request checks run
}

func holdWorld(rows []store.BoardRow) world {
	w := world{states: map[string]string{}, checks: map[string]bool{}}
	for _, r := range rows {
		if r.Session != nil {
			w.states[r.Session.ID] = r.Session.State
			if r.Session.EndedAt != 0 {
				w.states[r.Session.ID] = attention.Stopped
			}
		}
		running := checksRunning(r.Workspace)
		w.checks[setupEntry(r.Workspace.ID)] = running
		if r.Session != nil {
			w.checks[sessionEntry(r.Session.ID)] = running
		}
		for _, repo := range r.Workspace.Repos {
			w.checks[prEntry(r.Workspace.ID, repo.RepoID)] = running
		}
	}
	return w
}

// holdEnded reports whether a hold on entry e is over: new activity (a
// newer since) ends every hold, a snooze also ends with its event.
func holdEnded(h store.InboxHold, e api.InboxEntry, w world, now time.Time) bool {
	if e.Since != h.Since {
		return true
	}
	if h.Kind != store.HoldSnooze {
		return false
	}
	switch h.UntilKind {
	case api.UntilReset, api.UntilTime:
		return now.Unix() >= h.UntilAt
	case api.UntilChecks:
		return !w.checks[e.ID]
	case api.UntilSession:
		st, ok := w.states[h.UntilRef]
		return !ok || !sessionBusy(st)
	}
	return true
}

// applyHolds leaves out acknowledged entries and moves snoozed ones to
// the end, marked; holds that are over no longer count.
func applyHolds(entries []api.InboxEntry, holds map[string]store.InboxHold, w world, now time.Time) []api.InboxEntry {
	out := make([]api.InboxEntry, 0, len(entries))
	var snoozed []api.InboxEntry
	for _, e := range entries {
		h, ok := holds[e.ID]
		switch {
		case !ok || holdEnded(h, e, w, now):
			out = append(out, e)
		case h.Kind == store.HoldSnooze:
			e.Snoozed = &h
			snoozed = append(snoozed, e)
		}
	}
	return append(out, snoozed...)
}

func (d *Daemon) registerInbox() {
	d.api.Handle(api.MInboxSnooze, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.InboxSnoozeParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		rows, e, err := d.inboxEntry(q.Entry)
		if err != nil {
			return nil, err
		}
		h := store.InboxHold{Entry: e.ID, Kind: store.HoldSnooze, Since: e.Since, UntilKind: q.Until}
		switch q.Until {
		case api.UntilReset:
			if e.State != attention.RateLimited || e.RateLimitResetsAt == 0 {
				return nil, invalid("only a rate-limited session that knows when the limit ends can wait for the reset")
			}
			h.UntilAt = e.RateLimitResetsAt
		case api.UntilChecks:
			if !holdWorld(rows).checks[e.ID] {
				return nil, invalid("no checks run on the workspace's pull request")
			}
		case api.UntilSession:
			s, err := d.resolveSession(api.Target{Session: q.Session})
			if err != nil {
				return nil, err
			}
			if s.ID == e.SessionID {
				return nil, invalid("an entry cannot wait for its own session")
			}
			if s.EndedAt != 0 || !sessionBusy(s.State) {
				return nil, invalid("session %s is not working; nothing to wait for", s.ID)
			}
			h.UntilRef = s.ID
		case api.UntilTime:
			if q.At <= time.Now().Unix() {
				return nil, invalid("the time to snooze until has passed")
			}
			h.UntilAt = q.At
		default:
			return nil, invalid(`until must be "reset", "checks", "session" or "time"`)
		}
		if err := d.store.SetInboxHold(h); err != nil {
			return nil, err
		}
		return d.inboxChanged()
	})
	d.api.Handle(api.MInboxAcknowledge, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.InboxEntryParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		_, e, err := d.inboxEntry(q.Entry)
		if err != nil {
			return nil, err
		}
		if wsID, ok := strings.CutPrefix(e.ID, proposalPrefix); ok { // declined: it is gone, not put aside
			if reason := strings.TrimSpace(q.Reason); reason != "" {
				if err := d.tellDeclined(wsID, reason); err != nil {
					return nil, err // the proposal stays: nothing was said yet
				}
			}
			if _, err := d.store.DeletePRProposal(wsID); err != nil {
				return nil, err
			}
			return d.inboxChanged()
		}
		if id, ok := strings.CutPrefix(e.ID, wsProposalPrefix); ok { // declined, like a pull request proposal
			if err := d.declineWorkspace(id, q.Reason); err != nil {
				return nil, err
			}
			return d.inboxChanged()
		}
		if strings.TrimSpace(q.Reason) != "" {
			return nil, invalid("a reason goes only with a declined proposal")
		}
		if err := d.store.SetInboxHold(store.InboxHold{Entry: e.ID, Kind: store.HoldAcknowledge, Since: e.Since}); err != nil {
			return nil, err
		}
		return d.inboxChanged()
	})
	d.api.Handle(api.MInboxSendBack, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.InboxSendBackParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		wsID, ok := strings.CutPrefix(q.Entry, proposalPrefix)
		if !ok {
			return nil, invalid("only a proposed pull request can be sent back")
		}
		if _, _, err := d.inboxEntry(q.Entry); err != nil {
			return nil, err
		}
		if err := d.sendBack(wsID); err != nil {
			return nil, err
		}
		return d.inboxChanged()
	})
	d.api.Handle(api.MDigest, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.DigestParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		return d.digest(q.Since)
	})
	d.api.Handle(api.MSessionContextHistory, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var t api.Target
		if err := api.Decode(p, &t); err != nil {
			return nil, err
		}
		s, err := d.resolveSession(t)
		if err != nil {
			return nil, err
		}
		turns, err := d.store.Turns(s.ID)
		if err != nil {
			return nil, err
		}
		d.withShellFiles(s, turns)
		_, noFirst := d.firstSnapshot(s.WorkspaceID, s.ID, turns)
		return api.SessionContextHistoryResult{Session: s, Turns: turns, BeforeFirst: noFirst == nil}, nil
	})
}

// inboxEntry finds an entry of the inbox as it is without holds (one
// snoozed or acknowledged can be put aside again).
func (d *Daemon) inboxEntry(id string) ([]store.BoardRow, api.InboxEntry, error) {
	rows, err := d.board()
	if err != nil {
		return nil, api.InboxEntry{}, err
	}
	for _, e := range d.inboxOf(rows) {
		if e.ID == id {
			return rows, e, nil
		}
	}
	return nil, api.InboxEntry{}, &api.Error{Code: api.CodeNotFound, Message: "no inbox entry " + id}
}

// tellDeclined sends the agent that proposed the workspace's pull
// request why the person declined it: a prompt after its running turn.
func (d *Daemon) tellDeclined(wsID, reason string) error {
	p, err := d.store.PRProposal(wsID)
	if err != nil {
		return err
	}
	s, err := d.store.Session(p.SessionID)
	if err != nil {
		return err
	}
	return d.tellProposer(s, fmt.Sprintf("I declined your pull request proposal %q. Reason: %s", p.Title, reason))
}

// sendBack tells the agent that proposed the workspace's pull request that
// its push was rejected and what to do about it, after its running turn. The
// proposal stays (the agent proposes again, which replaces it); it is
// marked as sent back once the agent has been told.
func (d *Daemon) sendBack(wsID string) error {
	p, err := d.store.PRProposal(wsID)
	if err != nil {
		return err
	}
	if p.Failure == nil || p.Failure.ID != msg.PushRejected {
		return invalid("the push of this pull request was not rejected: there is nothing to send back")
	}
	s, err := d.store.Session(p.SessionID)
	if err != nil {
		return err
	}
	if err := d.tellProposer(s, sendBackPrompt(p)); err != nil {
		return err
	}
	return d.store.MarkPRProposalSentBack(wsID, time.Now().Unix())
}

// sendBackPrompt is what the agent hears about a proposal whose push was
// rejected: why, and the remedy, since sulky never forces.
func sendBackPrompt(p store.PRProposal) string {
	m := p.Failure
	branch := m.Args["branch"]
	have := "commits your branch does not have"
	if n := m.Args["commits"]; n == "1" {
		have = "1 commit your branch does not have"
	} else if n != "" {
		have = n + " commits your branch does not have"
	}
	var why string
	switch m.Args["cause"] {
	case "rewritten":
		why = " (they look like an earlier version of your own commits: the branch was rebased or amended after an earlier push)"
	case "moved":
		why = " (someone else pushed them)"
	}
	return fmt.Sprintf("Opening your proposed pull request failed: the push of %s to origin was rejected, origin/%s has %s%s. "+
		"sulky never force-pushes. Run `git pull --rebase origin %s`, resolve any conflicts, check the result, commit, "+
		"and propose the pull request again with sulky's pull_request tool.", branch, branch, have, why, branch)
}

func (d *Daemon) inboxChanged() (api.InboxResult, error) {
	d.bus.Publish(bus.Event{Type: bus.InboxChanged})
	d.kickHolds()
	rev := d.bus.Rev()
	entries, err := d.inboxEntries(true)
	return api.InboxResult{Rev: rev, Entries: entries}, err
}

func (d *Daemon) kickHolds() {
	select {
	case d.holdKick <- struct{}{}:
	default:
	}
}

// holdLoop ends holds: it drops those that are over, and tells clients
// when a snoozed entry comes back by itself (its time, the reset, checks
// that finish, a session that is done), so it shows without another event.
// It looks after state and workspace changes and at the next time a snooze
// waits for.
func (d *Daemon) holdLoop(ctx context.Context) {
	sub := d.bus.Subscribe("all")
	defer d.bus.Unsubscribe(sub)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case ev := <-sub.C:
				switch ev.Type {
				case bus.SessionStateChanged, bus.WorkspaceChanged, bus.Resync:
					d.kickHolds()
				}
			}
		}
	}()
	for {
		wait := d.endHolds()
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		case <-d.holdKick:
		}
	}
}

// endHolds drops the holds that are over and returns how long until the
// next one may end by its time.
//
// Only a hold that waits for a state can be told from the board. A snooze
// that waits for a time alone ends by its time, so reading the board for
// it would rebuild every workspace on every session and workspace change
// for nothing; the inbox reads such a hold as over once its entry is gone
// or its since moved anyway (applyHolds), so nothing shows differently.
func (d *Daemon) endHolds() time.Duration {
	wait := time.Hour
	holds, err := d.store.InboxHolds()
	if err != nil || len(holds) == 0 {
		return wait
	}
	now := time.Now()
	if !boardHolds(holds) {
		return d.endTimedHolds(holds, now)
	}
	rows, err := d.board()
	if err != nil {
		return time.Minute
	}
	entries := map[string]api.InboxEntry{}
	for _, e := range d.inboxOf(rows) {
		entries[e.ID] = e
	}
	w, back := holdWorld(rows), false
	for id, h := range holds {
		e, ok := entries[id]
		if ok && !holdEnded(h, e, w, now) {
			if h.Kind == store.HoldSnooze && h.UntilAt > 0 {
				wait = min(wait, time.Until(time.Unix(h.UntilAt, 0))+time.Second)
			}
			continue
		}
		if dropped, err := d.store.DropInboxHoldIf(h); err == nil && dropped && ok && h.Kind == store.HoldSnooze {
			back = true
		}
	}
	if back {
		d.bus.Publish(bus.Event{Type: bus.InboxChanged})
	}
	return max(wait, time.Second)
}

// boardHolds reports whether any hold needs the board to be told whether
// it is over: an acknowledgement (until new activity), or a snooze that
// waits for checks that finish or another session's turn ending.
func boardHolds(holds map[string]store.InboxHold) bool {
	for _, h := range holds {
		if h.Kind != store.HoldSnooze {
			return true // an acknowledgement ends with new activity
		}
		if h.UntilKind == api.UntilReset || h.UntilKind == api.UntilTime {
			if h.UntilAt > 0 {
				continue // a time alone ends it
			}
		}
		return true // checks, another session, or a kind not known here
	}
	return false
}

// endTimedHolds drops the snoozes whose time has come and returns how long
// until the next one. A hold whose entry is gone or whose since moved stays
// until its time: the inbox leaves it out or reads it as over anyway.
func (d *Daemon) endTimedHolds(holds map[string]store.InboxHold, now time.Time) time.Duration {
	wait, back := time.Hour, false
	for _, h := range holds {
		if now.Unix() < h.UntilAt {
			wait = min(wait, time.Until(time.Unix(h.UntilAt, 0))+time.Second)
			continue
		}
		if dropped, err := d.store.DropInboxHoldIf(h); err == nil && dropped {
			back = true
		}
	}
	if back {
		d.bus.Publish(bus.Event{Type: bus.InboxChanged})
	}
	return max(wait, time.Second)
}

// prCheckInterval is how often the daemon asks the forge about open pull
// requests: their state, checks and whether they can be merged.
const prCheckInterval = 2 * time.Minute

// prLoop keeps the facts of open pull requests current for the inbox
// (ready to merge), snoozes until checks finish and the digest (merged).
// Without a forge token it does nothing.
func (d *Daemon) prLoop(ctx context.Context) {
	interval := prCheckInterval
	if v := testhook.Duration("SULKY_TEST_PR_CHECK"); v > 0 {
		interval = v // tests: a fake forge answers at once
	}
	for {
		d.checkPRs(ctx)
		d.kickSweep() // the pass may have seen a merge; an age may have run out
		timer := time.NewTimer(interval)
		for due := false; !due; {
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
				due = true
			case <-d.prKick:
				due = true
			case <-d.compareKick:
				// A comparison was wanted: answer it now, the pull request
				// pass is not due.
				if wss, err := d.store.Workspaces(""); err == nil {
					d.checkCompares(ctx, wss)
				}
			}
		}
		timer.Stop()
	}
}

func (d *Daemon) kickPRs() {
	select {
	case d.prKick <- struct{}{}:
	default:
	}
}

func (d *Daemon) checkPRs(ctx context.Context) {
	wss, err := d.store.Workspaces("")
	if err != nil {
		return
	}
	d.checkOriginTips(ctx, wss)
	defer d.checkCompares(ctx, wss)
	for _, w := range wss {
		changed := false
		for _, r := range w.Repos {
			if (r.PRNumber == 0 || !r.IsWorktree) && d.adoptPR(ctx, w, &r) {
				changed = true
			}
			if r.PRNumber == 0 || r.PRState != "open" {
				d.setPRHead(w.ID, r, "")
				continue
			}
			acct, repo, err := d.forgeFor(r)
			if err != nil {
				continue
			}
			if _, _, err := acct.token(); err != nil {
				continue
			}
			f := acct.f
			cctx, cancel := context.WithTimeout(ctx, forgeCallTimeout)
			pr, err := f.GetPR(cctx, repo, r.PRNumber)
			checks := ""
			if err == nil && pr.State == "open" && pr.HeadSHA != "" {
				// A token that may read pull requests but not checks (a
				// fine-grained GitHub token without Checks and Commit
				// statuses in a private repo) still keeps the state current;
				// the checks stay unknown, so the pull request is not ready.
				var cerr error
				if checks, cerr = f.Checks(cctx, repo, pr.HeadSHA); cerr != nil {
					d.log.Debug("pull request checks", "workspace", w.Ref(), "repo", r.RepoID, "err", cerr)
					checks = ""
				}
			}
			cancel()
			if err != nil {
				d.log.Debug("pull request facts", "workspace", w.Ref(), "repo", r.RepoID, "err", err)
				continue
			}
			d.forgeRead(acct)
			// The sweep runs right after this pass: remember what the
			// forge said, so mergedHeads does not ask the same question
			// again for a pull request seen moments ago.
			d.prSeen.Store(prKey(w.ID, r), prSeenEntry{state: pr.State, at: time.Now()})
			if pr.State == "open" {
				d.setPRHead(w.ID, r, pr.HeadSHA)
			} else {
				d.setPRHead(w.ID, r, "")
			}
			if pr.State != r.PRState {
				if ok, err := d.store.UpdatePRState(w.ID, r.RepoID, r.PRNumber, pr.State); err == nil && ok {
					changed = true
				}
			}
			if pr.State == "merged" && pr.HeadSHA != "" {
				// Merged is final: the git check may count the head as
				// landed from now on (no forge call of its own).
				d.mergedCache.Store(prKey(w.ID, r), pr.HeadSHA)
				d.kickGit(w.ID)
			}
			if pr.State == "open" {
				if ok, err := d.store.SetPRChecks(w.ID, r.RepoID, r.PRNumber, checks, pr.Mergeable); err == nil && ok {
					changed = true
				}
			}
		}
		if changed {
			d.bus.Publish(bus.Event{Type: bus.WorkspaceChanged, ProjectID: w.ProjectID, WorkspaceID: w.ID, Data: map[string]string{"pr": w.Ref()}})
		}
	}
}

// setPRHead records the head commit the forge reports for a workspace
// repo's open pull request ("" forgets it) and asks for a git check where
// it changed, since BranchMoved follows from it.
func (d *Daemon) setPRHead(wsID string, r store.WorkspaceRepo, sha string) {
	key := prKey(wsID, r)
	var old any
	var had bool
	if sha == "" {
		old, had = d.prHeads.LoadAndDelete(key)
	} else {
		old, had = d.prHeads.Swap(key, sha)
	}
	if (had && old.(string) != sha) || (!had && sha != "") {
		d.kickGit(wsID)
	}
}

// checkOriginTips asks each forge for the tip of every base branch the
// workspaces' repos have (one call per forge repository and base, however
// many workspaces share them) and keeps the answers in d.originTips. A
// repo without a forge token is not asked, silently; a branch that cannot
// be read keeps its last answer; entries of workspaces or repos no longer
// asked about are dropped. Where an answer changed, the workspace gets a
// git check, which compares it with the local origin/<base>.
func (d *Daemon) checkOriginTips(ctx context.Context, wss []store.Workspace) {
	type pair struct{ forge, repo, base string }
	type answer struct {
		sha string
		ok  bool
	}
	asked := map[pair]answer{}
	hasToken := map[string]bool{}
	accts := d.forgeAccounts()
	seen := map[string]bool{}
	for _, w := range wss {
		if w.State != store.WSReady && w.State != store.WSError {
			continue
		}
		for _, r := range w.Repos {
			if !r.HasGit() || r.Base == "" {
				continue
			}
			repo, ok := d.remoteRepo(r)
			if !ok {
				continue
			}
			i := slices.IndexFunc(accts, func(a forgeAccount) bool { return a.f.Handles(repo.Host) })
			if i < 0 {
				continue
			}
			acct := accts[i]
			tok, known := hasToken[acct.keychainAccount()]
			if !known {
				_, _, err := acct.token()
				tok = err == nil
				hasToken[acct.keychainAccount()] = tok
			}
			if !tok {
				continue
			}
			key := w.ID + "/" + r.RepoID
			seen[key] = true
			p := pair{acct.keychainAccount(), repo.String() + "@" + repo.Host, r.Base}
			a, done := asked[p]
			if !done {
				cctx, cancel := context.WithTimeout(ctx, forgeCallTimeout)
				sha, err := acct.f.BranchHead(cctx, repo, r.Base)
				cancel()
				if err != nil {
					d.log.Debug("branch head", "repo", repo.String(), "branch", r.Base, "err", err)
				}
				a = answer{sha, err == nil && sha != ""}
				asked[p] = a
				if err == nil {
					d.forgeRead(acct)
				}
			}
			if !a.ok {
				continue // keeps the last answer, if any
			}
			now := originTip{workspace: w.ID, base: r.Base, sha: a.sha}
			if old, had := d.originTips.Swap(key, now); !had || old.(originTip) != now {
				d.kickGit(w.ID)
			}
		}
	}
	d.originTips.Range(func(k, v any) bool {
		if !seen[k.(string)] {
			d.originTips.Delete(k)
			d.kickGit(v.(originTip).workspace)
		}
		return true
	})
}

// adoptPR looks for an open pull request of a pushed worktree branch that
// sulky did not open (an agent ran gh or glab, a person used the browser)
// and records it, so its checks, readiness, merge and the branch's landing
// count like those of sulky's own. It reports whether it found one.
//
// A main or direct workspace works on the branch its folder has checked
// out now: its pull request is the one of that branch (into the default
// branch from refs/remotes/origin/HEAD; without it none is looked for),
// asked for whenever the branch has none recorded yet.
func (d *Daemon) adoptPR(ctx context.Context, w store.Workspace, r *store.WorkspaceRepo) bool {
	if !r.IsWorktree {
		if !r.IsGit || w.State == store.WSArchived {
			return false
		}
		live := *r
		live.Branch = workspace.CurrentBranch(r.Path)
		live.Base = workspace.OriginHead(r.Path)
		if live.Branch == "" || live.Base == "" || live.Branch == live.Base || (r.PRNumber != 0 && r.PRBranch == live.Branch) {
			return false
		}
		r.Branch, r.Base = live.Branch, live.Base
	}
	if !workspace.Pushed(*r) {
		return false
	}
	acct, repo, err := d.forgeFor(*r)
	if err != nil {
		return false
	}
	if _, _, err := acct.token(); err != nil {
		return false
	}
	cctx, cancel := context.WithTimeout(ctx, forgeCallTimeout)
	pr, err := acct.f.FindPR(cctx, repo, r.Branch, r.Base)
	cancel()
	if err != nil || pr == nil {
		return false
	}
	if err := d.store.SetRepoPR(w.ID, r.RepoID, r.Branch, pr.Number, pr.URL, pr.State); err != nil {
		return false
	}
	d.log.Info("adopted pull request", "workspace", w.Ref(), "repo", r.RepoID, "pr", pr.URL)
	r.PRNumber, r.PRState = pr.Number, pr.State
	return true
}

// digest sums up what happened since a time (unix ms).
func (d *Daemon) digest(since int64) (api.DigestResult, error) {
	res := api.DigestResult{Since: since, Until: time.Now().UnixMilli(), Merged: []api.DigestPR{}, Opened: []api.DigestPR{}, Workspaces: []api.DigestWorkspace{}}
	refs := map[string]string{} // workspace id → ref, archived ones too
	ref := func(id string) string {
		if r, ok := refs[id]; ok {
			return r
		}
		r := id
		if w, err := d.store.Workspace(id); err == nil {
			r = w.Ref()
		}
		refs[id] = r
		return r
	}
	per := map[string]*api.DigestWorkspace{}
	var order []string
	at := func(id string) *api.DigestWorkspace {
		if x, ok := per[id]; ok {
			return x
		}
		per[id] = &api.DigestWorkspace{Workspace: ref(id)}
		order = append(order, id)
		return per[id]
	}
	turns, err := d.store.TurnsSince(since)
	if err != nil {
		return res, err
	}
	for _, t := range turns {
		x := at(t.WorkspaceID)
		x.Turns, x.Files = t.Turns, t.Files
		res.Turns += t.Turns
	}
	answers, err := d.store.PolicyAnswersSince(since)
	if err != nil {
		return res, err
	}
	for id, n := range answers {
		at(id).PolicyAnswers = n
		res.PolicyAnswers += n
	}
	prs, err := d.store.PRsSince(since)
	if err != nil {
		return res, err
	}
	for _, p := range prs {
		x := api.DigestPR{Workspace: ref(p.WorkspaceID), Repo: p.RepoID, Number: p.Number, URL: p.URL}
		if p.State == "merged" && p.Since >= since {
			res.Merged = append(res.Merged, x)
		}
		if p.OpenedAt >= since {
			res.Opened = append(res.Opened, x)
		}
	}
	for _, id := range order {
		res.Workspaces = append(res.Workspaces, *per[id])
	}
	entries, err := d.inboxEntries(true)
	if err != nil {
		return res, err
	}
	for _, e := range entries {
		if e.Snoozed == nil && e.Review == nil {
			res.Waiting++
		}
	}
	return res, nil
}
