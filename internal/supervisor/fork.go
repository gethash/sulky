package supervisor

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/eventlog"
	"github.com/gethash/sulky/internal/harness"
	"github.com/gethash/sulky/internal/ids"
	"github.com/gethash/sulky/internal/shim"
	"github.com/gethash/sulky/internal/store"
)

// ---- fork (rewind the conversation) ----

// Ways a fork was made (ForkResult.Method).
const (
	ForkAtTurn     = "fork"       // session/fork at the cursor before the next turn
	ForkWhole      = "whole"      // session/fork of the whole session
	ForkTranscript = "transcript" // no fork: a new session gets the transcript with its first prompt
	ForkNew        = "new"        // before the first turn: a new session, without the conversation
)

// ForkRequest copies session Source into a new session of its workspace,
// up to and including the turn that ended at AfterTurn (an envelope seq,
// as session.context_history names turns; 0: the whole session).
type ForkRequest struct {
	Source    string
	AfterTurn int64
	// BeforeFirst goes back to before the first turn (AfterTurn 0): a new
	// session with the source's settings, as a rewind does, but nothing
	// copied and no forked_from (the source is no part of its transcript,
	// so it stays an earlier run of its own).
	BeforeFirst bool
	// BeforeStart runs once the source has stopped, under the workspace's
	// lock, before the fork starts (the daemon restores files there); an
	// error leaves the source stopped and starts nothing.
	BeforeStart func() error
}

// ForkResult is the new session and how it came about.
type ForkResult struct {
	Session store.Session
	Method  string
	Note    string
}

// forkPrefix is the file in a forked session's directory that holds the
// transcript its first prompt carries when the agent cannot fork.
const forkPrefix = "fork-transcript.md"

// Fork stops Source if it runs (the forked session takes the workspace:
// one harness per workspace) and starts the fork in its place. The new
// session's log begins with the source's turns up to the fork point,
// copied (without the source's process records, options and usage), so
// its transcript is a fold of its own log; a forked record ends that part.
// The agent's side: session/fork with the session cursor before the next
// turn and the source's model and effort, or of the whole session when no
// turn follows or the agent announces no cursors (OpenCode); an agent
// that cannot fork gets a new session whose first prompt carries the
// transcript. BeforeFirst starts a plain new session in the same way.
func (s *Supervisor) Fork(ctx context.Context, req ForkRequest) (ForkResult, error) {
	plan, err := s.forkPlan(req)
	if err != nil {
		return ForkResult{}, err
	}
	return s.forkLaunch(ctx, req, plan)
}

// forkSetup is what a fork request worked out before anything stops or
// starts: the source session and its workspace, the source's log and its
// folded state, and how the fork comes about.
type forkSetup struct {
	src    store.Session
	ws     store.Workspace
	envs   []eventlog.Envelope
	st     *attention.State
	res    ForkResult
	cut    int64 // copy the envelopes before it; 0: all
	cursor string
}

// forkPlan checks a fork request and works out what the fork needs.
func (s *Supervisor) forkPlan(req ForkRequest) (forkSetup, error) {
	src, err := s.Store.Session(req.Source)
	if err != nil {
		return forkSetup{}, err
	}
	ws, err := s.Store.Workspace(src.WorkspaceID)
	if err != nil {
		return forkSetup{}, err
	}
	if ws.ArchivedAt != 0 {
		return forkSetup{}, fmt.Errorf("workspace %s is archived", ws.Ref())
	}
	if src.Driver == "external" && src.EndedAt == 0 {
		return forkSetup{}, fmt.Errorf("session %s is handed off – reclaim it first", src.ID)
	}
	// What the fork copies and where it forks, before anything stops.
	var envs []eventlog.Envelope
	if err := eventlog.Read(s.Layout.Events(src.ID), 0, func(e eventlog.Envelope) error {
		envs = append(envs, e)
		return nil
	}); err != nil {
		return forkSetup{}, fmt.Errorf("reading the log of %s: %w", src.ID, err)
	}
	st := attention.New(src.ID, src.CreatedAt)
	for _, e := range envs {
		st.Fold(e)
	}
	if req.AfterTurn < 0 || req.AfterTurn > st.LastSeq {
		return forkSetup{}, fmt.Errorf("session %s has no turn %d", src.ID, req.AfterTurn)
	}
	caps := lastCaps(envs)
	var next int64
	var cursor string
	hasCursor := false
	if req.AfterTurn > 0 {
		c, n, whole, ok := st.CursorAfter(req.AfterTurn)
		if !whole {
			next, cursor, hasCursor = n, c, ok
		}
	}
	res := ForkResult{}
	cut := int64(0)
	switch {
	case req.BeforeFirst && req.AfterTurn != 0:
		return forkSetup{}, errors.New("before the first turn has no after_turn")
	case req.BeforeFirst:
		res.Method = ForkNew
	case !caps.Fork || src.ACPSessionID == "":
		res.Method, cut = ForkTranscript, next
		res.Note = "the agent cannot fork sessions: a new session, whose first prompt carries the transcript"
	case next == 0:
		res.Method = ForkWhole
	case hasCursor:
		res.Method, cut = ForkAtTurn, next
	case !anyCursor(st):
		res.Method = ForkWhole
		res.Note = "the agent forks only whole sessions: the fork has every turn, not just those up to the one chosen"
	default:
		return forkSetup{}, fmt.Errorf("the agent named no fork point before the turn after %d (a slash command or a turn from before sulky asked for them) – pick another turn", req.AfterTurn)
	}
	return forkSetup{src: src, ws: ws, envs: envs, st: st, res: res, cut: cut, cursor: cursor}, nil
}

// forkLaunch stops the source and starts the fork in its place.
func (s *Supervisor) forkLaunch(ctx context.Context, req ForkRequest, plan forkSetup) (ForkResult, error) {
	src, ws, envs, st := plan.src, plan.ws, plan.envs, plan.st
	res, cut, cursor := plan.res, plan.cut, plan.cursor
	if err := s.stopForFork(ctx, src); err != nil {
		return ForkResult{}, err
	}
	unlock, err := s.LockWorkspace(ctx, ws.ID)
	if err != nil {
		return ForkResult{}, err
	}
	defer unlock()
	if latest, err := s.Store.LatestSession(ws.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
		return ForkResult{}, fmt.Errorf("workspace %s: latest session: %w", ws.Ref(), err) // unknown: it may run
	} else if err == nil && latest.EndedAt == 0 {
		return ForkResult{}, fmt.Errorf("workspace %s has an active session (%s)", ws.Ref(), latest.ID)
	}
	if ws, err = s.Store.Workspace(ws.ID); err != nil {
		return ForkResult{}, err
	}
	if ws.ArchivedAt != 0 {
		return ForkResult{}, fmt.Errorf("workspace %s is archived", ws.Ref())
	}
	if req.BeforeStart != nil {
		if err := req.BeforeStart(); err != nil {
			return ForkResult{}, err
		}
	}
	// The source's settings, within the guard as a reclaim restores them.
	mode, modeNote := src.Mode, ""
	if h, guarded := s.guard(ws.ProjectID, src.Harness); guarded && mode != "" && !h.Asks(mode) {
		mode, modeNote = h.AskMode, fmt.Sprintf("mode %q not taken over: project %s has approvals = \"ask\" – %q", src.Mode, ws.ProjectID, h.AskMode)
	}
	stop, stopNote := s.reclaimStop(ws.ProjectID, src.Harness, src.Stop)
	p, err := s.plan(ws, src.Harness, src.Model, mode, src.Effort, stop)
	if err != nil {
		return ForkResult{}, err
	}
	for _, n := range []string{modeNote, stopNote} {
		if n != "" {
			p.warnings = append(p.warnings, n)
		}
	}

	id := ids.New()
	sess := store.Session{
		ID: id, WorkspaceID: ws.ID, Harness: src.Harness, HarnessVersion: harness.Version(p.h), Model: p.model, Mode: cmp.Or(p.mode, src.Mode), Effort: p.effort,
		AuthMode: p.h.Auth, Driver: "sulky", State: attention.Starting,
	}
	if err := s.Store.CreateSession(sess); err != nil {
		return res, err
	}
	var copied []eventlog.Envelope
	if res.Method != ForkNew {
		if err := s.Store.SetForkedFrom(id, src.ID); err != nil {
			s.failSession(id, "fork: "+err.Error())
			return res, err
		}
		if copied, err = s.writeForkLog(id, src.ID, envs, cut, st.Usable()); err != nil {
			s.failSession(id, "fork: "+err.Error())
			return res, err
		}
	}
	if res.Method == ForkTranscript {
		if text := transcriptText(src.ID, copied); text != "" {
			if err := os.WriteFile(filepath.Join(s.Layout.SessionDir(id), forkPrefix), []byte(text), 0o600); err != nil {
				s.failSession(id, "fork: "+err.Error())
				return res, err
			}
		}
	}
	l, warnings, err := s.launch(id, p)
	warnings = append(p.warnings, warnings...)
	if err != nil {
		return res, err
	}
	hctx, cancel := context.WithTimeout(ctx, s.HandshakeTimeout)
	defer cancel()
	fail := func(err error) (ForkResult, error) {
		_ = l.sendMsg(shim.ClientMsg{Op: "terminate"})
		return res, err
	}
	ini, err := s.initialize(hctx, l)
	if err != nil {
		return fail(err)
	}
	mcp := s.mcpServers(p, id)
	var opened acp.NewSessionResult
	if res.Method == ForkAtTurn || res.Method == ForkWhole {
		fp := acp.ForkSessionParams{SessionID: src.ACPSessionID, CWD: ws.Path, MCPServers: mcp, CursorID: cursor}
		if ini.AgentCapabilities.Session().Options {
			fp.ConfigOptions = forkOptions(st.Options, p)
		}
		if err := l.acp.Call(hctx, acp.MethodSessionFork, fp, &opened); err != nil {
			res.Method, res.Note = ForkTranscript, fmt.Sprintf("session/fork failed (%v): a new session, whose first prompt carries the transcript", err)
			if text := transcriptText(src.ID, copied); text != "" {
				if err := os.WriteFile(filepath.Join(s.Layout.SessionDir(id), forkPrefix), []byte(text), 0o600); err != nil {
					warnings = append(warnings, "the fork transcript could not be written ("+err.Error()+"): the first prompt carries no transcript")
				}
			}
		}
	}
	if res.Method == ForkTranscript || res.Method == ForkNew {
		if err := l.acp.Call(hctx, acp.MethodSessionNew, acp.NewSessionParams{CWD: ws.Path, MCPServers: mcp}, &opened); err != nil {
			return fail(fmt.Errorf("session/new: %w", err))
		}
	}
	warnings = append(warnings, s.setup(hctx, l, opened.SessionID, opened, p, st.Usable())...)
	l.recordStartWarnings(warnings)
	s.Bus.Publish(bus.Event{Type: bus.SessionStarted, ProjectID: ws.ProjectID, WorkspaceID: ws.ID, SessionID: id})
	res.Session, err = s.Store.Session(id)
	res.Session.Warnings = mergeWarnings(res.Session.Warnings, warnings)
	return res, err
}

// forkStopWait is how long the source session of a fork has to end. Like
// handoffExitWait it must exceed shim.KillGrace.
const forkStopWait = 20 * time.Second

// stopForFork ends the source session (kept, readable) and waits until
// its harness is gone.
func (s *Supervisor) stopForFork(ctx context.Context, src store.Session) error {
	if src.EndedAt != 0 {
		return nil
	}
	if err := s.Stop(src.ID); err != nil {
		return fmt.Errorf("stopping %s: %w", src.ID, err)
	}
	deadline := time.Now().Add(forkStopWait)
	for {
		if sess, err := s.Store.Session(src.ID); err == nil && sess.EndedAt != 0 {
			if l, err := s.get(src.ID); err != nil || isDone(l) {
				return nil
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("session %s did not stop within %s", src.ID, forkStopWait)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func isDone(l *liveSession) bool {
	select {
	case <-l.done:
		return true
	default:
		l.mu.Lock()
		defer l.mu.Unlock()
		return l.state.Ended
	}
}

// lastCaps is what the agent announced in the log's last initialize.
func lastCaps(envs []eventlog.Envelope) acp.SessionCaps {
	initID := ""
	var caps acp.SessionCaps
	for _, e := range envs {
		m, err := acp.Parse(e.Frame)
		if err != nil {
			continue
		}
		switch {
		case e.Dir == eventlog.DirOut && m.Kind() == acp.KindRequest && m.Method == acp.MethodInitialize:
			initID = m.IDKey()
		case e.Dir == eventlog.DirIn && m.Kind() == acp.KindResponse && initID != "" && m.IDKey() == initID:
			var r acp.InitializeResult
			if json.Unmarshal(m.Result, &r) == nil {
				caps = r.AgentCapabilities.Session()
			}
		}
	}
	return caps
}

func anyCursor(st *attention.State) bool {
	for _, c := range st.Cursors {
		if c.Cursor != "" {
			return true
		}
	}
	return false
}

// forkOptions are the source's model, mode and effort for session/fork
// (an agent resets them otherwise: docs/spikes/claude-code.md), within what the
// plan allows (a guarded mode falls back; a stop sets the mode after).
func forkOptions(opts []acp.ConfigOption, p launchPlan) []acp.ConfigValue {
	var out []acp.ConfigValue
	for _, o := range opts {
		var v string
		switch o.Category {
		case "model":
			v = cmp.Or(p.model, o.Value())
		case attention.CategoryEffort:
			v = cmp.Or(p.effort, o.Value())
		case "mode":
			if p.stop != "" {
				continue
			}
			v = cmp.Or(p.mode, o.Value())
			if h := p.h; config.ModeGuarded(p.proj, h) && !h.Asks(v) {
				v = h.AskMode
			}
		default:
			continue
		}
		if v != "" {
			out = append(out, acp.ConfigValue{ConfigID: o.ID, Value: v})
		}
	}
	return out
}

// writeForkLog writes the new session's log before its shim starts: the
// source's conversation up to cut (0: all) and a forked record. It returns
// the copied envelopes.
func (s *Supervisor) writeForkLog(id, from string, envs []eventlog.Envelope, cut int64, usable []string) ([]eventlog.Envelope, error) {
	if err := os.MkdirAll(s.Layout.SessionDir(id), 0o700); err != nil {
		return nil, err
	}
	copied := forkCopy(envs, cut)
	var b strings.Builder
	enc := json.NewEncoder(&b)
	for i := range copied {
		copied[i].Seq = int64(i + 1)
		if err := enc.Encode(copied[i]); err != nil {
			return nil, err
		}
	}
	sys, _ := json.Marshal(eventlog.Sys{Event: eventlog.SysForked, From: from, Usable: usable})
	if err := enc.Encode(eventlog.Envelope{Seq: int64(len(copied) + 1), TS: time.Now().UnixMilli(), Dir: eventlog.DirSys, Frame: sys}); err != nil {
		return nil, err
	}
	path := s.Layout.Events(id)
	if _, err := os.Stat(path); err == nil {
		return nil, errors.New("the new session's log exists already")
	}
	return copied, os.WriteFile(path, []byte(b.String()), 0o600)
}

// forkCopy keeps what a transcript is made of: prompts and their answers
// (without the tokens they report: they were spent in the source), the
// agent's updates in a turn, permission requests and questions and their
// answers (and the questions the agent withdrew). The
// process records, the handshake, option and usage reports, cursors (the
// fork has its own) and history replayed by session/load (or by a
// session/resume that sends some) stay behind.
func forkCopy(envs []eventlog.Envelope, cut int64) []eventlog.Envelope {
	var out []eventlog.Envelope
	prompts, perms := map[string]bool{}, map[string]bool{}
	loading := ""
	for _, e := range envs {
		if cut > 0 && e.Seq >= cut {
			break
		}
		if e.Dir == eventlog.DirSys {
			continue
		}
		m, err := acp.Parse(e.Frame)
		if err != nil {
			continue
		}
		keep := false
		frame := e.Frame
		switch {
		case e.Dir == eventlog.DirOut && m.Kind() == acp.KindRequest:
			switch m.Method {
			case acp.MethodSessionPrompt:
				prompts[m.IDKey()], keep = true, true
			case acp.MethodSessionLoad, acp.MethodSessionResume:
				loading = m.IDKey()
			}
		case e.Dir == eventlog.DirOut && m.Kind() == acp.KindNotification:
			keep = m.Method == acp.MethodSessionCancel
		case e.Dir == eventlog.DirOut && m.Kind() == acp.KindResponse:
			keep = perms[m.IDKey()]
		case e.Dir == eventlog.DirIn && m.Kind() == acp.KindResponse:
			if m.IDKey() == loading {
				loading = ""
			}
			if prompts[m.IDKey()] {
				keep, frame = true, withoutUsage(e.Frame)
			}
		case e.Dir == eventlog.DirIn && m.Kind() == acp.KindRequest:
			if (m.Method == acp.MethodRequestPermission || m.Method == acp.MethodElicitationCreate) && loading == "" {
				perms[m.IDKey()], keep = true, true
			}
		case e.Dir == eventlog.DirIn && m.Kind() == acp.KindNotification:
			keep = (m.Method == acp.MethodSessionUpdate || m.Method == acp.MethodChildUpdate) && loading == "" && transcriptUpdate(m.Params)
			if m.Method == acp.MethodCancelRequest {
				var p acp.CancelRequestParams
				keep = json.Unmarshal(m.Params, &p) == nil && perms[acp.IDKey(p.RequestID)]
			}
		}
		if keep {
			out = append(out, eventlog.Envelope{TS: e.TS, Dir: e.Dir, Frame: frame})
		}
	}
	return out
}

// transcriptUpdate reports whether a session/update belongs to the
// conversation rather than to the session's settings and accounting.
func transcriptUpdate(params json.RawMessage) bool {
	var n struct {
		Type   string          `json:"type"` // OpenCode's child_update: status or update
		Update json.RawMessage `json:"update"`
	}
	var u struct {
		Kind string `json:"sessionUpdate"`
	}
	if json.Unmarshal(params, &n) != nil {
		return false
	}
	if n.Type == "status" {
		return true
	}
	if json.Unmarshal(n.Update, &u) != nil {
		return false
	}
	switch u.Kind {
	case "usage_update", "cursor_update", "config_option_update", "current_mode_update", "available_commands_update", "session_info_update":
		return false
	}
	return true
}

// withoutUsage drops a prompt answer's token counts.
func withoutUsage(frame json.RawMessage) json.RawMessage {
	var m map[string]json.RawMessage
	if json.Unmarshal(frame, &m) != nil {
		return frame
	}
	var res map[string]json.RawMessage
	if json.Unmarshal(m["result"], &res) != nil || res["usage"] == nil {
		return frame
	}
	delete(res, "usage")
	m["result"], _ = json.Marshal(res)
	b, err := json.Marshal(m)
	if err != nil {
		return frame
	}
	return b
}

// maxForkTranscript bounds the transcript a fork without session/fork
// sends; longer ones keep their end.
const maxForkTranscript = 200 << 10

// transcriptText is the copied conversation as text for an agent.
func transcriptText(from string, envs []eventlog.Envelope) string {
	b := attention.NewTranscript(from)
	for _, e := range envs {
		b.Add(e)
	}
	var sb strings.Builder
	for _, e := range b.Entries {
		if e.Subagent != "" {
			continue // a subagent's work: its report reaches the agent
		}
		switch e.Kind {
		case attention.KindPrompt:
			fmt.Fprintf(&sb, "## User\n\n%s\n\n", e.Text)
		case attention.KindMessage:
			fmt.Fprintf(&sb, "## Assistant\n\n%s\n\n", e.Text)
		case attention.KindToolCall, "tool_failed", attention.KindSubagent:
			fmt.Fprintf(&sb, "- tool: %s\n\n", e.Text)
		}
	}
	text := sb.String()
	if text == "" {
		return ""
	}
	if len(text) > maxForkTranscript {
		text = "…\n" + text[len(text)-maxForkTranscript:]
	}
	return "This session continues an earlier conversation (sulky session " + from + "). Its transcript up to here:\n\n" + text
}

// forkTranscript returns the transcript a forked session's first prompt
// carries, as an attachment, and whether there is one.
func (s *Supervisor) forkTranscript(id string) (prepared, string, bool) {
	path := filepath.Join(s.Layout.SessionDir(id), forkPrefix)
	b, err := os.ReadFile(path)
	if err != nil || len(b) == 0 {
		return prepared{}, "", false
	}
	text := acp.TextBlock(string(b))
	return prepared{
		block:    acp.ContentBlock{Type: "resource", Resource: &acp.EmbeddedResource{URI: "sulky://session/" + id + "/transcript.md", MimeType: "text/markdown", Text: string(b)}},
		needs:    "embedded",
		fallback: &text,
	}, path, true
}
