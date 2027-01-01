package supervisor

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/harness"
	"github.com/gethash/sulky/internal/shim"
	"github.com/gethash/sulky/internal/store"
)

// ---- approvals & policies ----

// applyPolicy answers an open approval automatically if a project rule
// says allow/deny. It also re-sends decisions that were stored but never
// delivered (daemon died in between). A question only ever gets the
// person's answer: no rule or stop answers it.
func (s *Supervisor) applyPolicy(l *liveSession, a *attention.OpenApproval) {
	if a.Question != nil {
		if stored, err := s.Store.Approval(a.ID); err == nil && stored.Decision != "" {
			_ = l.acp.Respond(a.RPCID, storedAnswer(stored))
		}
		return
	}
	if stored, err := s.Store.Approval(a.ID); err == nil && stored.Decision != "" {
		if stored.Decision == "cancelled" {
			_ = l.acp.Respond(a.RPCID, acp.Cancelled())
		} else if opt := cmp.Or(stored.OptionID, acp.PickOption(a.Options, stored.Decision)); opt != "" {
			_ = l.acp.Respond(a.RPCID, acp.Selected(opt))
		}
		return
	}
	proj, ok := s.Config().Project[l.projectID]
	if !ok {
		return
	}
	sc := s.stopContext(l)
	if len(proj.Policy) == 0 && sc.Stop != config.StopEdits && sc.Stop != config.StopAuto {
		return
	}
	in := a.Input
	// how this harness names a rule's MCP tool, unless sulky named it
	in.ToolForm = cmp.Or(in.ToolForm, s.Config().Harness[l.harness].MCPToolName)
	d := attention.EvaluateStop(proj.Policy, in, sc)
	var decision string
	switch d.Action {
	case attention.ActionAllow:
		decision = "allow"
	case attention.ActionDeny:
		decision = "reject"
	default:
		if d.Reason != "" {
			s.Log.Info("policy: asking user", "approval", a.ID, "reason", d.Reason)
		} else if d.Rule >= 0 { // an ask rule: counted like the others
			if err := s.Store.NoteApprovalRule(a.ID, store.DecidedRule{Index: d.Rule, Hash: proj.Policy[d.Rule].Hash()}); err != nil {
				s.Log.Warn("note policy rule", "approval", a.ID, "err", err)
			}
		}
		return
	}
	by, rule := "policy", (*store.DecidedRule)(nil)
	if d.Rule >= 0 {
		rule = &store.DecidedRule{Index: d.Rule, Hash: proj.Policy[d.Rule].Hash()}
	} else {
		by = "stop" // the stop's rule decided (allow_once only)
	}
	if _, err := s.respondApproval(l, a.ID, a.RPCID, a.Options, decision, "", by, rule); err != nil {
		s.Log.Warn("policy decision failed", "approval", a.ID, "err", err)
		return
	}
	s.Log.Info("policy decision", "approval", a.ID, "action", d.Action, "rule", d.Rule, "stop", d.Stop, "title", a.Title)
}

// storedAnswer is the answer to a question as the store holds it.
func storedAnswer(a store.Approval) acp.ElicitationResult {
	switch a.Decision {
	case attention.DecisionAnswered:
		var content map[string]any
		_ = json.Unmarshal([]byte(a.AnswerContent), &content)
		return acp.ElicitationResult{Action: acp.ElicitAccept, Content: content}
	case attention.DecisionDeclined:
		return acp.ElicitationResult{Action: acp.ElicitDecline}
	}
	return acp.ElicitationResult{Action: acp.ElicitCancel}
}

// respondCancelled answers an open approval as cancelled (a stopped turn,
// a cancelled subagent): a question with action cancel, a permission
// request with outcome cancelled.
func respondCancelled(l *liveSession, a *attention.OpenApproval) {
	if a.Question != nil {
		_ = l.acp.Respond(a.RPCID, acp.ElicitationResult{Action: acp.ElicitCancel})
		return
	}
	_ = l.acp.Respond(a.RPCID, acp.Cancelled())
}

// respondApproval records a decision and sends it to the agent: the
// option optionID if given, else the first of the decision's kind.
func (s *Supervisor) respondApproval(l *liveSession, id string, rpcID json.RawMessage, opts []acp.PermissionOption, decision, optionID, by string, rule *store.DecidedRule) (string, error) {
	optID := optionID
	if optID == "" {
		optID = acp.PickOption(opts, decision)
	} else if !slices.ContainsFunc(opts, func(o acp.PermissionOption) bool { return o.OptionID == optID }) {
		return "", fmt.Errorf("no option %q; offered: %s", optID, optionIDs(opts))
	}
	if optID == "" {
		kinds := make([]string, 0, len(opts))
		for _, o := range opts {
			kinds = append(kinds, o.Kind)
		}
		return "", fmt.Errorf("no option for %q; offered: %s", decision, strings.Join(kinds, ", "))
	}
	kind := decision
	for _, o := range opts {
		if o.OptionID == optID {
			kind = o.Kind
		}
	}
	if err := s.Store.DecideApproval(id, kind, optID, by, rule); err != nil {
		return "", err
	}
	if err := l.acp.Respond(rpcID, acp.Selected(optID)); err != nil {
		_ = s.Store.ReopenApproval(id)
		return "", err
	}
	return kind, nil
}

// ---- stalled ----

func (s *Supervisor) stallLoop(stop <-chan struct{}) {
	for {
		threshold := s.Config().StalledAfterDuration()
		interval := threshold / 4
		if interval > 10*time.Second {
			interval = 10 * time.Second
		}
		if interval < 100*time.Millisecond {
			interval = 100 * time.Millisecond
		}
		select {
		case <-stop:
			return
		case <-time.After(interval):
		}
		s.CheckStalled(time.Now(), threshold)
	}
}

// CheckStalled marks running sessions without events for threshold as stalled.
func (s *Supervisor) CheckStalled(now time.Time, threshold time.Duration) {
	s.mu.Lock()
	ls := make([]*liveSession, 0, len(s.live))
	for _, l := range s.live {
		ls = append(ls, l)
	}
	s.mu.Unlock()
	for _, l := range ls {
		l.mu.Lock()
		if !l.live || l.stalled || l.state.Ended || l.state.Status != attention.Running ||
			now.Sub(time.UnixMilli(l.state.LastTS)) < threshold {
			l.mu.Unlock()
			continue
		}
		l.stalled = true
		// Since the last event, not since the threshold passed: clients
		// say "no output for" from this time.
		l.stallSince = l.state.LastTS
		snap := l.snapshot()
		l.mu.Unlock()
		// with the rows the read loop has not written yet: the progress
		// names their last seq
		l.batch.flush()
		s.Bus.Publish(bus.Event{Type: bus.SessionStateChanged, ProjectID: l.projectID, WorkspaceID: l.wsID, SessionID: l.id, Data: snap})
	}
}

// ---- handoff / reclaim ----

// HandoffResult tells the user how to continue outside sulky.
type HandoffResult struct {
	Session    store.Session `json:"session"`
	ResumeHint string        `json:"resume_hint"`
	// Note says when the program the hint runs is not on the PATH, and
	// how to install it.
	Note string `json:"note,omitempty"`
}

// handedOff is the result of a handoff that went through, with a note
// (also on the bus) when the resume command's program is missing.
func (s *Supervisor) handedOff(sess store.Session) HandoffResult {
	res := HandoffResult{Session: sess, ResumeHint: sess.ResumeHint}
	h := s.Config().Harness[sess.Harness]
	prog := harness.ResumeProgram(h)
	if sess.ResumeHint == "" || prog == "" {
		return res
	}
	if _, err := exec.LookPath(prog); err == nil {
		return res
	}
	res.Note = "`" + prog + "` is not on the PATH: install it to continue there"
	if h.ResumeInstall != "" {
		res.Note += " (" + h.ResumeInstall + ")"
	}
	ev := bus.Event{Type: bus.Warning, WorkspaceID: sess.WorkspaceID, SessionID: sess.ID, Data: res.Note}
	if ws, err := s.Store.Workspace(sess.WorkspaceID); err == nil {
		ev.ProjectID = ws.ProjectID
	}
	s.Bus.Publish(ev)
	return res
}

// handoffExitWait is how long a terminated harness has to exit before a
// handoff is reverted. It must exceed shim.KillGrace (5 s), the time the
// shim gives the harness between SIGTERM and SIGKILL.
const handoffExitWait = 15 * time.Second

// Handoff waits for the current turn to end, terminates the harness and
// marks the session external. While external, sulky sends nothing to it.
func (s *Supervisor) Handoff(ctx context.Context, id string) (HandoffResult, error) {
	sess, err := s.Store.Session(id)
	if err != nil {
		return HandoffResult{}, err
	}
	unlock, err := s.LockWorkspace(ctx, sess.WorkspaceID)
	if err != nil {
		return HandoffResult{}, err
	}
	defer unlock()
	sess, err = s.Store.Session(id)
	if err != nil {
		return HandoffResult{}, err
	}
	if sess.Driver == "external" && sess.EndedAt != 0 {
		return s.handedOff(sess), nil
	}
	if sess.ACPSessionID == "" {
		return HandoffResult{}, fmt.Errorf("session %s has no agent session id – nothing to hand off", id)
	}
	if sess.EndedAt != 0 { // already ended: just flip the driver
		if err := s.Store.SetDriver(id, "external"); err != nil {
			return HandoffResult{}, err
		}
		if err := s.Store.SetState(id, attention.External); err != nil {
			s.Log.Error("handoff: state", "session", id, "err", err)
		}
		sess, _ = s.Store.Session(id)
		return s.handedOff(sess), nil
	}
	l, err := s.get(id)
	if err != nil {
		return HandoffResult{}, err
	}
	// Lock first (no new prompts), then wait for the turn to end. Any
	// failure before the harness is gone gives the session back to sulky.
	if err := s.Store.SetDriver(id, "external"); err != nil {
		return HandoffResult{}, err
	}
	// revert gives the session back to sulky and returns the error Handoff
	// fails with; a store that refuses the switch is logged and joined to
	// it (the session then stays external while its harness runs).
	revert := func(orig error) error {
		l.mu.Lock()
		l.handoff = false
		l.mu.Unlock()
		if err := s.Store.SetDriver(id, "sulky"); err != nil {
			s.Log.Error("handoff: revert driver", "session", id, "err", err)
			return errors.Join(orig, err)
		}
		return orig
	}
	for {
		// A prompt that passed checkDriver before the switch may still be
		// on its way (prompting): its turn is waited for like any other.
		// Idle and none on its way, handoff is set under the same lock, so
		// promptPrepared refuses every later one: none reaches the
		// harness the terminate ends.
		l.mu.Lock()
		st, _ := l.status()
		idle := l.state.Ended || (st != attention.NeedsApproval && st != attention.Running && st != attention.Stalled && st != attention.Starting && !l.prompting)
		if idle {
			l.handoff = true
		}
		l.mu.Unlock()
		if idle {
			break
		}
		if st == attention.NeedsApproval {
			return HandoffResult{}, revert(errors.New("session waits for an approval – answer it first"))
		}
		select {
		case <-ctx.Done():
			return HandoffResult{}, revert(fmt.Errorf("waiting for turn end: %w", ctx.Err()))
		case <-time.After(200 * time.Millisecond):
		}
	}
	if err := l.sendMsg(shim.ClientMsg{Op: "terminate"}); err != nil {
		return HandoffResult{}, revert(err)
	}
	select {
	case <-l.done:
	case <-time.After(handoffExitWait):
		return HandoffResult{}, revert(fmt.Errorf("harness did not exit within %s – the session stays with sulky", handoffExitWait))
	case <-ctx.Done():
		return HandoffResult{}, revert(ctx.Err())
	}
	if sess, err = s.Store.Session(id); err != nil {
		return HandoffResult{}, err
	}
	if sess.EndedAt == 0 {
		return HandoffResult{}, revert(errors.New("harness exit was not confirmed – the session stays with sulky"))
	}
	return s.handedOff(sess), nil
}

// ReclaimResult reports how the session was resumed.
type ReclaimResult struct {
	Session  store.Session `json:"session"`
	Restored bool          `json:"restored"` // context restored via session/resume or session/load
	// How says which request reopened the agent's session: ReclaimResume,
	// ReclaimLoad or ReclaimNew (a fresh conversation). Empty from a
	// daemon before it.
	How  string `json:"how,omitempty"`
	Note string `json:"note,omitempty"`
}

// The requests a reclaim reopens the agent's session with (ReclaimResult.How).
const (
	ReclaimResume = "resume" // session/resume: no history replayed
	ReclaimLoad   = "load"   // session/load: the agent replays the history first
	ReclaimNew    = "new"    // session/new: a fresh conversation
)

// InUseError: the harness refused to load the session because another
// of its clients still holds it open, typically the command line tool the
// session was handed off to (Config.Harness.InUseReason). The session
// stays ended and can be reclaimed again once that client let go.
type InUseError struct {
	Harness string
	Fix     string // the command that frees the session; may be empty
	Err     error  // the agent's own error
}

func (e *InUseError) Error() string {
	s := e.Harness + " still has this session open in another client (its command line tool, app or IDE extension) – quit it"
	if e.Fix != "" {
		s += ", or run `" + e.Fix + "`"
	}
	return s + ", then reclaim again"
}

func (e *InUseError) Unwrap() error { return e.Err }

// Reclaim starts a new harness for an ended (external, stopped, crashed)
// session and reopens the agent session so the conversation continues:
// with session/resume where the agent announces it and the harness does
// not say reclaim = "load", else (or when the resume fails) session/load.
func (s *Supervisor) Reclaim(ctx context.Context, id string) (ReclaimResult, error) {
	sess, err := s.Store.Session(id)
	if err != nil {
		return ReclaimResult{}, err
	}
	unlock, err := s.LockWorkspace(ctx, sess.WorkspaceID)
	if err != nil {
		return ReclaimResult{}, err
	}
	defer unlock()
	if sess, err = s.Store.Session(id); err != nil { // may have changed while waiting for the lock
		return ReclaimResult{}, err
	}
	if sess.EndedAt == 0 {
		return ReclaimResult{}, fmt.Errorf("session %s is still active (%s)", id, sess.State)
	}
	latest, err := s.Store.LatestSession(sess.WorkspaceID)
	if err != nil {
		// not even this session: the store cannot tell what runs beside it
		return ReclaimResult{}, fmt.Errorf("latest session: %w", err)
	}
	if latest.ID != id && latest.EndedAt == 0 {
		return ReclaimResult{}, fmt.Errorf("workspace already has another active session (%s)", latest.ID)
	}
	// A workspace's runs are its sessions in the order they were created:
	// the newest is the one the workspace shows and its earlier runs come
	// before it (workspace.sessions). An older run brought back would run
	// hidden behind a newer, ended one; fork it instead.
	if latest.ID != id {
		return ReclaimResult{}, fmt.Errorf("session %s is an earlier run: %s came after it – reclaim that one, or fork this one (`sulky s fork %s`)", id, latest.ID, id)
	}
	ws, err := s.Store.Workspace(sess.WorkspaceID)
	if err != nil {
		return ReclaimResult{}, err
	}
	// Same preparation as Start, with the model, mode and effort the
	// session had last – unless that mode stopped approval requests in a
	// guarded project: a confirmation counts for one run, not for ever.
	mode, modeNote := sess.Mode, ""
	if h, guarded := s.guard(ws.ProjectID, sess.Harness); guarded && mode != "" && !h.Asks(mode) {
		mode, modeNote = h.AskMode, fmt.Sprintf("mode %q not restored: project %s has approvals = \"ask\" – back to %q", sess.Mode, ws.ProjectID, h.AskMode)
	}
	stop, stopNote := s.reclaimStop(ws.ProjectID, sess.Harness, sess.Stop)
	p, err := s.plan(ws, sess.Harness, sess.Model, mode, sess.Effort, stop)
	if err != nil {
		return ReclaimResult{}, err
	}
	for _, n := range []string{modeNote, stopNote} {
		if n != "" {
			p.warnings = append(p.warnings, n)
		}
	}
	// The previous run's connection and shim must be gone before a new
	// shim takes the socket and the log.
	if l, err := s.get(id); err == nil {
		s.abandon(l)
	}
	if err := s.clearOldShim(id); err != nil {
		return ReclaimResult{}, err
	}
	if err := s.Store.ReopenSession(id); err != nil {
		return ReclaimResult{}, err
	}
	l, warnings, err := s.launch(id, p)
	if err != nil {
		return ReclaimResult{}, err
	}
	warnings = append(p.warnings, warnings...)
	hctx, cancel := context.WithTimeout(ctx, s.HandshakeTimeout)
	defer cancel()
	res := ReclaimResult{}
	fail := func(err error) (ReclaimResult, error) {
		_ = l.sendMsg(shim.ClientMsg{Op: "terminate"})
		return res, err
	}
	ini, err := s.initialize(hctx, l)
	if err != nil {
		return fail(err)
	}
	mcp := s.mcpServers(p, sess.ID)
	var opened acp.NewSessionResult // session/resume and session/load answer with the same options
	acpID := sess.ACPSessionID
	// inUse words the refusal of a session another client of the harness
	// holds open, whichever request met it.
	inUse := func(err error) error {
		if ae := (*acp.Error)(nil); errors.As(err, &ae) && p.h.InUseReason != "" && ae.Reason() == p.h.InUseReason {
			return &InUseError{Harness: sess.Harness, Fix: p.h.InUseFix, Err: err}
		}
		return nil
	}
	if acpID != "" && p.h.Resumes() && ini.AgentCapabilities.Session().Resume {
		err := l.acp.Call(hctx, acp.MethodSessionResume, acp.ResumeSessionParams{SessionID: acpID, CWD: ws.Path, MCPServers: mcp}, &opened)
		switch {
		case err == nil:
			res.Restored, res.How = true, ReclaimResume
		case inUse(err) != nil:
			return fail(inUse(err))
		case !ini.AgentCapabilities.LoadSession:
			return fail(fmt.Errorf("session/resume: %w", err))
		default:
			// The agents answer an id they cannot resume with an error of
			// their own (docs/spikes/*.md "Resume"); session/load may still
			// know it (Antigravity says so).
			opened = acp.NewSessionResult{}
			warnings = append(warnings, fmt.Sprintf("session/resume failed (%v) – loaded the session instead", err))
		}
	}
	if res.How == "" && ini.AgentCapabilities.LoadSession && acpID != "" {
		if err := l.acp.Call(hctx, acp.MethodSessionLoad, acp.LoadSessionParams{SessionID: acpID, CWD: ws.Path, MCPServers: mcp}, &opened); err != nil {
			if e := inUse(err); e != nil {
				return fail(e)
			}
			return fail(fmt.Errorf("session/load: %w", err))
		}
		res.Restored, res.How = true, ReclaimLoad
	} else if res.How == "" {
		res.How = ReclaimNew
		if err := l.acp.Call(hctx, acp.MethodSessionNew, acp.NewSessionParams{CWD: ws.Path, MCPServers: mcp}, &opened); err != nil {
			return fail(fmt.Errorf("session/new: %w", err))
		}
		acpID = opened.SessionID
		res.Note = "agent cannot load sessions – started a fresh conversation; previous history: sulky s attach " + id
	}
	warnings = append(warnings, s.setup(hctx, l, acpID, opened, p, nil)...)
	l.recordStartWarnings(warnings)
	s.Bus.Publish(bus.Event{Type: bus.SessionStarted, ProjectID: ws.ProjectID, WorkspaceID: ws.ID, SessionID: id})
	res.Session, err = s.Store.Session(id)
	res.Session.Warnings = mergeWarnings(res.Session.Warnings, warnings)
	return res, err
}

// Dismiss acknowledges an ended session that still shows in the inbox
// (error, rate_limited, …) by marking it stopped.
func (s *Supervisor) Dismiss(id string) error {
	sess, err := s.Store.Session(id)
	if err != nil {
		return err
	}
	if sess.EndedAt == 0 {
		return fmt.Errorf("session %s is active – use stop", id)
	}
	if err := s.Store.SetState(id, attention.Stopped); err != nil {
		return err
	}
	// Clients learn it here: a stop of a session whose shim was still
	// going dismisses after its answer.
	if sess, err = s.Store.Session(id); err != nil {
		return nil
	}
	if ws, err := s.Store.Workspace(sess.WorkspaceID); err == nil {
		s.Bus.Publish(bus.Event{Type: bus.SessionStateChanged, ProjectID: ws.ProjectID, WorkspaceID: ws.ID, SessionID: id,
			Data: StateSnapshot{State: attention.Stopped, Since: sess.StateSince, Summary: sess.LastSummary, LastError: sess.LastError, Ended: true,
				TurnStartedAt: sess.TurnStartedAt, TurnTools: sess.TurnTools, TurnFiles: sess.TurnFiles}})
	}
	return nil
}
