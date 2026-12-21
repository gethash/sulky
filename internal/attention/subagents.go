package attention

import (
	"cmp"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/eventlog"
)

// Subagent statuses (Subagent.Status).
const (
	SubagentRunning   = "running"
	SubagentWaits     = "waits" // an approval of its own is open, or the harness says it needs one
	SubagentDone      = "done"
	SubagentFailed    = "failed"
	SubagentCancelled = "cancelled"
	// SubagentUnknown: the harness does not say how it stands. Without the
	// child-session protocol (a log from before it, a harness without it)
	// sulky cannot see a subagent end, so after the run that started it
	// ends it reads unknown, never done; and so does a subagent whose
	// harness process is gone.
	SubagentUnknown = "unknown"
)

// maxSubagentFiles caps Subagent.Files and Subagent.Paths.
const maxSubagentFiles = 200

// Subagent is one subagent of a session, as the fold sees it.
type Subagent struct {
	// ID names the subagent in sulky's API (session.transcript's
	// subagent filter, Entry.subagent, Entry.spawns): the harness's child
	// session where it announces one first (Claude, Codex), else the tool
	// call that started it (OpenCode, a log without the protocol), with
	// "@<seq>" added should a later process reuse the id.
	ID string `json:"id"`
	// Session is the harness's own id of the subagent: its child session
	// (Claude's agentId, OpenCode's ses_…, Codex' <session>:subagent:<thread>).
	Session string `json:"session,omitempty"`
	// Task is its description, Type its agent type (general-purpose, …),
	// Prompt the task as sent to it (Codex sends none), Report what it
	// answered at its end (its last message where the harness sends no
	// reply of its own, or only Claude Code's acknowledgement of a launch
	// in the background). Both are capped at MaxEntryText.
	Task   string `json:"task"`
	Type   string `json:"type,omitempty"`
	Prompt string `json:"prompt,omitempty"`
	Report string `json:"report,omitempty"`
	// Status: running, waits, done, failed, cancelled or unknown.
	Status string `json:"status"`
	// Tracked: the harness reports its state over the child-session
	// protocol, so done, failed and cancelled are real ends. Without it the
	// status is running while the run that started it lasts, then unknown.
	Tracked bool `json:"tracked,omitempty"`
	// StartedAt and EndedAt (unix ms; 0: not ended, or its end is unknown).
	StartedAt int64 `json:"started_at"`
	EndedAt   int64 `json:"ended_at,omitempty"`
	// Tools counts its own tool calls (not those of subagents it started),
	// Files lists the files its edits named (at most 200).
	Tools int      `json:"tools"`
	Files []string `json:"files,omitempty"`
	// Paths lists the files its own tool calls named (their locations and
	// diffs: reads and edits alike, not those of subagents it started,
	// which have rows of their own), distinct, in the order first named,
	// at most 200. The fold keeps them as the agent names them;
	// session.subagents and session.transcript give them relative to the
	// workspace when inside it (RelPaths). session.subagent events leave
	// them out.
	Paths []string `json:"paths,omitempty"`
	// Waiting is the approval (<session>:<seq>) it waits for, if one is open.
	Waiting string `json:"waiting,omitempty"`
	// Cancellable: the harness offers to cancel it alone (the last
	// subagent_update that named capabilities carried cancel; Claude with
	// the protocol names them only in the first), so
	// session.cancel_subagent may name it. False while it has ended.
	Cancellable bool `json:"cancellable,omitempty"`
	// Depth is 1 for a subagent of the agent, 2 for one a subagent
	// started, …; Parent the ID of the subagent that started it (empty:
	// the agent).
	Depth  int    `json:"depth"`
	Parent string `json:"parent,omitempty"`
	// Spawn is the tool_call_id of its subagent entry in the transcript:
	// the tool call that started it, or, where the harness shows no such
	// call (the protocol), the entry sulky adds for it, keyed by its child
	// session. Entries from it carry it as parent.
	Spawn string `json:"spawn,omitempty"`
	// Model as the harness reports it for the subagent (Claude, Codex);
	// Tokens only where the harness reports them per subagent (Claude, for
	// a subagent in the foreground and without the protocol): never
	// estimated. ModelName is the model's display name where the harness
	// lists it with its options ("Haiku 4.5" for "claude-haiku-4-5").
	Model     string          `json:"model,omitempty"`
	ModelName string          `json:"model_name,omitempty"`
	Tokens    *acp.TokenUsage `json:"tokens,omitempty"`

	msg       string // its last message so far (Report at the end, without a reply)
	msgID     string // the messageId of msg's chunks (Claude: one per message)
	msgText   *growingText
	early     string // a launch reply that came before its end (see foldSessionMessage)
	synthetic bool   // its subagent entry is sulky's, not a tool call
	children  bool   // OpenCode sends its updates as child_update
	canCancel bool   // the harness offered to cancel it (see foldSubagentUpdate)
}

// Ended reports whether the subagent has ended, as far as sulky knows.
func (a *Subagent) Ended() bool { return a.EndedAt != 0 }

// Subagents returns the session's subagents in the order they started.
func (s *State) Subagents() []Subagent {
	out := make([]Subagent, len(s.agents))
	for i, a := range s.agents {
		out[i] = *a
		out[i].Files, out[i].Paths = slices.Clip(a.Files), slices.Clip(a.Paths)
	}
	return out
}

// SubagentTree returns a subagent and the ids of it and every subagent it
// started, directly or not.
func (s *State) SubagentTree(id string) (Subagent, map[string]bool, bool) {
	top := s.agent(id)
	if top == nil {
		return Subagent{}, nil, false
	}
	ids := map[string]bool{top.ID: true}
	for more := true; more; { // a merge can put a subagent after one it started
		more = false
		for _, a := range s.agents {
			if ids[a.Parent] && !ids[a.ID] {
				ids[a.ID], more = true, true
			}
		}
	}
	for from, to := range s.alias { // entries still name a merged one
		if ids[to] {
			ids[from] = true
		}
	}
	a := *top
	a.Files, a.Paths = slices.Clip(a.Files), slices.Clip(a.Paths)
	return a, ids, true
}

// noteAgent records that a subagent changed in this envelope.
func (r *Result) noteAgent(a *Subagent) {
	c := *a
	c.Files, c.Paths = slices.Clip(a.Files), slices.Clip(a.Paths)
	for i := range r.Agents {
		if r.Agents[i].ID == c.ID {
			r.Agents[i] = c
			return
		}
	}
	r.Agents = append(r.Agents, c)
}

// child returns the subagent whose child session id is sid.
func (s *State) child(sid string) *Subagent {
	if sid == "" {
		return nil
	}
	return s.agent(s.childOf[sid])
}

// agentBySpawn returns the subagent a tool call (or Claude's tool use id
// of a session_message) started.
func (s *State) agentBySpawn(id string) *Subagent {
	if id == "" {
		return nil
	}
	return s.agent(s.spawnOf[id])
}

func (s *State) agent(id string) *Subagent {
	if to, ok := s.alias[id]; ok {
		id = to
	}
	if i, ok := s.agentIdx[id]; ok && id != "" {
		return s.agents[i]
	}
	return nil
}

// foreign reports whether a session id names another session than the
// agent's own: a subagent's child session.
func (s *State) foreign(sid string) bool {
	return sid != "" && s.root != "" && sid != s.root
}

// fromChild returns the subagent a frame with this session id comes from:
// an announced child session, or one sulky did not see announced (a reader
// that started later in the log) while the agent's own session is known.
func (s *State) fromChild(sid string, e eventlog.Envelope, r *Result) *Subagent {
	if a := s.child(sid); a != nil {
		return a
	}
	if !s.foreign(sid) {
		return nil
	}
	a := s.newAgent(sid, e, nil)
	a.Session, a.Tracked, a.Task = sid, true, "subagent"
	s.childOf[sid] = a.ID
	r.noteAgent(a)
	return a
}

// newAgent adds a subagent, its entry keyed by base.
func (s *State) newAgent(base string, e eventlog.Envelope, parent *Subagent) *Subagent {
	id := base
	if _, taken := s.agentIdx[id]; taken || id == "" {
		id = fmt.Sprintf("%s@%d", base, e.Seq)
	}
	a := &Subagent{ID: id, Spawn: base, Status: SubagentRunning, StartedAt: e.TS, Depth: 1}
	if parent != nil {
		a.Parent, a.Depth = parent.ID, parent.Depth+1
	}
	s.agentIdx[id] = len(s.agents)
	s.agents = append(s.agents, a)
	return a
}

// setAgentStatus moves a subagent to a status; done, failed and cancelled
// end it, running and waits continue it (a subagent asked to go on).
func (s *State) setAgentStatus(a *Subagent, st string, ts int64, r *Result) {
	switch st {
	case SubagentDone, SubagentFailed, SubagentCancelled:
		if !a.Ended() || a.Status != st {
			a.EndedAt = ts
		}
		a.Waiting, a.Cancellable = "", false
		if a.Report == "" {
			a.Report = cutText(a.msg)
		}
		if a.Report == "" && !acp.LaunchAck(a.early) {
			// a reply that came before the end and was no launch
			// acknowledgement, while the subagent said nothing itself
			a.Report = a.early
		}
	case SubagentRunning, SubagentWaits:
		if a.Ended() && a.Report == cutText(a.msg) {
			// it goes on after an end (Claude wakes a subagent whose
			// background command finished): its report is the last
			// message at its next end, unless the agent's reply set it
			a.Report = ""
		}
		if a.Waiting != "" {
			st = SubagentWaits // its approval is still open
		}
		a.EndedAt = 0
	}
	a.Status = st
	r.noteAgent(a)
}

// agentToolStatus is the tool status of the entry sulky adds for a
// subagent the harness started without a tool call.
func agentToolStatus(st string) string {
	switch st {
	case SubagentDone:
		return "completed"
	case SubagentFailed, SubagentCancelled:
		return "failed"
	case SubagentRunning, SubagentWaits:
		return "in_progress"
	}
	return ""
}

// endPlainAgents: the run that started subagents without the protocol
// ended; whether they did, nobody says.
func (s *State) endPlainAgents(r *Result) {
	for _, a := range s.agents {
		if !a.Tracked && !a.Ended() && a.Status == SubagentRunning {
			a.Status = SubagentUnknown
			r.noteAgent(a)
		}
	}
}

// agentsGone: the harness process ended, and every subagent with it.
func (s *State) agentsGone(ts int64, r *Result) {
	for _, a := range s.agents {
		if !a.Ended() {
			a.Status, a.EndedAt, a.Waiting, a.Cancellable = SubagentUnknown, ts, "", false
			r.noteAgent(a)
		}
	}
}

// announce fills in the index of the frame that brought a subagent sulky
// shows an entry of its own for (no tool call started it).
func announce(a *Subagent, parent *Subagent, method string, r *Result) {
	a.synthetic = true
	r.Index = IndexEntry{Method: method, Kind: KindSubagent, Summary: cmp.Or(a.Task, "subagent")}
	r.ToolCallID, r.ToolKind, r.Spawns, r.Spawn, r.Spawned = a.Spawn, "think", a.ID, true, a.Task
	r.ToolStatus = agentToolStatus(a.Status)
	if parent != nil {
		r.Subagent, r.Parent = parent.ID, parent.Spawn
	}
}

// statusFrame indexes a frame that only changes a subagent's status.
func statusFrame(a *Subagent, method string, r *Result) {
	r.Index = IndexEntry{Method: method, Kind: KindInfo, Summary: "subagent " + a.Status + ": " + a.Task}
	if a.synthetic {
		r.Index.Kind = KindToolUpdate
		r.ToolCallID, r.ToolStatus = a.Spawn, agentToolStatus(a.Status)
	}
}

// foldSubagentUpdate takes a subagent_update (the child-session protocol
// of Claude and Codex), sent on the session of the one that started it
// (parent nil: the agent).
func (s *State) foldSubagentUpdate(e eventlog.Envelope, parent *Subagent, u *acp.SessionUpdate, r *Result) {
	r.Index = IndexEntry{Method: u.SessionUpdate, Kind: KindInfo}
	cid := u.SessionID
	if cid == "" {
		return
	}
	a := s.child(cid)
	isNew := a == nil
	if isNew {
		a = s.newAgent(cid, e, parent)
		a.Session, a.Tracked = cid, true
		a.Task, a.Type = oneLine(u.Title, 200), u.Description
		s.childOf[cid] = a.ID
	} else if t := oneLine(u.Title, 200); t != "" && t != a.Task {
		a.Task = t
		r.Spawn, r.Spawned = true, t
	}
	// Claude names the capabilities only in a subagent's first update; the
	// later ones carry its state alone and leave them as they were.
	if len(u.Capabilities) > 0 {
		a.canCancel = u.CanCancel()
	}
	switch st, reason := u.SubagentState(); st {
	case acp.SubagentRunning:
		s.setAgentStatus(a, SubagentRunning, e.TS, r)
	case acp.SubagentRequiresAction:
		s.setAgentStatus(a, SubagentWaits, e.TS, r)
	case acp.SubagentIdle:
		switch reason {
		case acp.StopCancelled:
			s.setAgentStatus(a, SubagentCancelled, e.TS, r)
		case "error", acp.StopRefusal:
			s.setAgentStatus(a, SubagentFailed, e.TS, r)
		default:
			s.setAgentStatus(a, SubagentDone, e.TS, r)
		}
	case acp.SubagentUnknown:
		s.setAgentStatus(a, SubagentUnknown, e.TS, r)
	default:
		r.noteAgent(a)
	}
	if c := a.canCancel && !a.Ended(); c != a.Cancellable {
		a.Cancellable = c
		r.noteAgent(a)
	}
	if isNew {
		announce(a, parent, u.SessionUpdate, r)
		return
	}
	statusFrame(a, u.SessionUpdate, r)
}

// foldSessionMessage takes a session_message: the task the agent (or a
// subagent) sends a subagent it started, or a subagent's report back.
func (s *State) foldSessionMessage(u *acp.SessionUpdate, r *Result) {
	r.Index = IndexEntry{Method: u.SessionUpdate, Kind: KindInfo}
	text := cutText(u.MessageText())
	from, to := s.child(u.SenderSessionID), s.child(u.RecipientSessionID)
	if to != nil && to != from && (from == nil && to.Parent == "" || from != nil && from.ID == to.Parent) {
		if u.MessageID != "" {
			s.spawnOf[u.MessageID] = to.ID // Claude: the tool use its calls name as parent
		}
		if text != "" && text != to.Prompt {
			to.Prompt = text
			r.noteAgent(to)
		}
		return
	}
	if from == nil || text == "" {
		return
	}
	switch {
	case u.LaunchReply() && !from.Ended():
		// The result of the call that started it, while it still runs: a
		// subagent in the background, and the result Claude Code's launch
		// acknowledgement. A foreground one's comes after its end. Its
		// report is its last message at its end (setAgentStatus).
		from.early = text
		r.Index.Summary = "subagent launched: " + from.Task
	case acp.LaunchAck(text):
		// the same acknowledgement where the frames do not tell it apart
	case text != from.Report:
		from.Report = text
		r.noteAgent(from)
	}
}

// foldChild takes an update of a subagent's own session.
func (s *State) foldChild(e eventlog.Envelope, a *Subagent, u *acp.SessionUpdate, r *Result) {
	r.Index.Method = u.SessionUpdate
	r.Subagent, r.Parent = a.ID, a.Spawn
	switch u.SessionUpdate {
	case "subagent_update":
		s.foldSubagentUpdate(e, a, u, r)
	case "session_message":
		s.foldSessionMessage(u, r)
	case "config_option_update":
		r.Index.Kind = KindInfo
		for _, o := range u.ConfigOptions {
			if v := o.Value(); o.Category == "model" && v != "" && v != a.Model {
				a.Model, a.ModelName = v, ""
				for _, ov := range o.Values() {
					if ov.Value == v {
						a.ModelName = ov.Name
					}
				}
				r.noteAgent(a)
			}
		}
	case "agent_message_chunk":
		t := s.contentText(u)
		r.Index.Kind, r.Index.Summary = KindMessage, oneLine(t, 200)
		if u.MessageID != "" && u.MessageID != a.msgID {
			a.msg, a.msgID = "", u.MessageID // a new message: the last one is what counts
		}
		if len(a.msg) < MaxEntryText {
			if a.msgText == nil {
				a.msgText = &growingText{}
			}
			a.msg = a.msgText.add(a.msg, t)
		}
	case "agent_thought_chunk":
		r.Index.Kind, r.Index.Summary = KindThought, oneLine(s.contentText(u), 200)
	case "tool_call", "tool_call_update":
		if u.SessionUpdate == "tool_call" {
			r.Index.Kind, r.Index.Summary = KindToolCall, u.Title
		} else {
			r.Index.Kind = KindToolUpdate
			title := u.Title
			if title == "" && u.Status == "failed" {
				title = s.toolInfo[u.ToolCallID].Title // the failure names its call
			}
			r.Index.Summary = oneLine(u.Status+" "+title, 200)
		}
		r.ToolStatus = u.Status
		s.noteToolInfo(u)
		s.noteTool(u, r)
		s.foldSubagent(e, u, a, r)
	default:
		// usage, plans, modes and commands of a subagent are not the
		// session's own
		r.Index.Kind = KindInfo
	}
}

// foldChildUpdate takes OpenCode's opencode/session/child_update: a
// subagent's status, or one of its updates.
func (s *State) foldChildUpdate(e eventlog.Envelope, m *acp.Message, r *Result) {
	r.Index = IndexEntry{Method: m.Method, Kind: KindInfo}
	var c acp.ChildUpdate
	if json.Unmarshal(m.Params, &c) != nil || c.ChildSessionID == "" {
		return
	}
	if s.loading {
		r.Index.Kind = KindReplay
		return
	}
	a := s.child(c.ChildSessionID)
	isNew := false
	if a == nil {
		var parent *Subagent
		if c.ParentSessionID != c.RootSessionID {
			parent = s.child(c.ParentSessionID)
		}
		parentID, title := "", oneLine(c.Title, 200)
		if parent != nil {
			parentID = parent.ID
		}
		// the tool call that started it, latest first
		for i := len(s.agents) - 1; i >= 0 && a == nil; i-- {
			if x := s.agents[i]; !x.Tracked && !x.Ended() && x.Session == "" && x.Task == title && x.Parent == parentID {
				a = x
			}
		}
		if a == nil {
			a, isNew = s.newAgent(c.ChildSessionID, e, parent), true
			a.Task = title
			if c.Depth > a.Depth {
				a.Depth = c.Depth
			}
		}
		a.Session = c.ChildSessionID
		s.childOf[c.ChildSessionID] = a.ID
	}
	a.Tracked, a.children = true, true
	switch c.Type {
	case "status":
		st := ""
		switch c.Status {
		case "created", "running", "busy":
			st = SubagentRunning
		case "completed", "idle", "done":
			st = SubagentDone
		case "error", "failed":
			st = SubagentFailed
		case "cancelled", "aborted", "interrupted":
			st = SubagentCancelled
		}
		if st != "" {
			s.setAgentStatus(a, st, e.TS, r)
		} else {
			r.noteAgent(a)
		}
		if isNew {
			announce(a, s.agent(a.Parent), m.Method, r)
			return
		}
		statusFrame(a, m.Method, r)
	case "update":
		if isNew {
			r.noteAgent(a)
		}
		var u acp.SessionUpdate
		if json.Unmarshal(c.Update, &u) == nil {
			s.foldChild(e, a, &u, r)
			r.Index.Method = m.Method
		}
	default:
		r.noteAgent(a)
	}
}

// noteSpawn takes a tool call that starts a subagent (Claude's Task or
// Agent, OpenCode's subagent): the subagent it starts, from parent (nil:
// the agent).
func (s *State) noteSpawn(e eventlog.Envelope, u *acp.SessionUpdate, parent *Subagent, r *Result) {
	info := u.Spawn()
	a := s.agentBySpawn(u.ToolCallID)
	if c := s.child(info.Session); c != nil && c != a {
		// OpenCode: announced as a child before its start named the
		// session; the start's own subagent, if the announcement did not
		// find it, becomes part of the child's
		if a == nil {
			a = c
		} else if !a.Tracked && a.Session == "" {
			a = s.mergeAgent(a, c, r)
		}
	}
	if a == nil {
		a = s.newAgent(u.ToolCallID, e, parent)
	}
	s.spawnOf[u.ToolCallID] = a.ID
	if parent != nil {
		r.Subagent = parent.ID
	}
	r.Spawns = a.ID
	if d := oneLine(info.Description, 200); d != "" {
		a.Task = d
	}
	if info.Prompt != "" {
		a.Prompt = cutText(info.Prompt)
	}
	a.Type = cmp.Or(info.Type, a.Type)
	if info.Model != "" && info.Model != a.Model {
		a.Model, a.ModelName = info.Model, ""
	}
	if info.Tokens != nil {
		a.Tokens = info.Tokens
	}
	if info.Session != "" && a.Session == "" {
		a.Session = info.Session
		s.childOf[info.Session] = a.ID
	}
	switch {
	case u.Status == "failed" || info.Status == "failed" || info.Status == "error":
		s.setAgentStatus(a, SubagentFailed, e.TS, r)
		return
	case info.Status == "completed" && !a.Tracked:
		// Claude without the protocol: a foreground subagent's call
		// reports its end itself (a background one's says async_launched)
		if info.Report != "" {
			a.Report = cutText(info.Report)
		}
		s.setAgentStatus(a, SubagentDone, e.TS, r)
		return
	}
	r.noteAgent(a)
}

// mergeAgent folds subagent from into into: two records of one subagent
// (OpenCode's start and its announced child session). from's id stays an
// alias, since entries and approvals already name it.
func (s *State) mergeAgent(from, into *Subagent, r *Result) *Subagent {
	into.Task = cmp.Or(into.Task, from.Task)
	into.Prompt = cmp.Or(into.Prompt, from.Prompt)
	into.Type = cmp.Or(into.Type, from.Type)
	if into.Model == "" {
		into.Model, into.ModelName = from.Model, from.ModelName
	}
	into.Waiting = cmp.Or(into.Waiting, from.Waiting)
	if into.Tokens == nil {
		into.Tokens = from.Tokens
	}
	if from.StartedAt != 0 && (into.StartedAt == 0 || from.StartedAt < into.StartedAt) {
		into.StartedAt = from.StartedAt
	}
	into.Tools += from.Tools
	for _, f := range from.Files {
		if !slices.Contains(into.Files, f) && len(into.Files) < maxSubagentFiles {
			into.Files = append(into.Files, f)
		}
	}
	for _, f := range from.Paths {
		if !slices.Contains(into.Paths, f) && len(into.Paths) < maxSubagentFiles {
			into.Paths = append(into.Paths, f)
		}
	}
	for _, a := range s.agents {
		if a.Parent == from.ID {
			a.Parent = into.ID
			r.noteAgent(a)
		}
	}
	for _, ap := range s.Approvals {
		if ap.SubagentID == from.ID {
			ap.SubagentID = into.ID
		}
	}
	for k, v := range s.spawnOf {
		if v == from.ID {
			s.spawnOf[k] = into.ID
		}
	}
	for k, v := range s.alias {
		if v == from.ID {
			s.alias[k] = into.ID
		}
	}
	s.alias[from.ID] = into.ID
	s.agents = slices.DeleteFunc(s.agents, func(a *Subagent) bool { return a == from })
	clear(s.agentIdx)
	for i, a := range s.agents {
		s.agentIdx[a.ID] = i
	}
	r.Agents = slices.DeleteFunc(r.Agents, func(a Subagent) bool { return a.ID == from.ID })
	r.noteAgent(into)
	return into
}

// countAgentTool counts a subagent's tool call, the files it names and
// those its edits name.
func (s *State) countAgentTool(a *Subagent, u *acp.SessionUpdate, r *Result) {
	changed := false
	if u.SessionUpdate == "tool_call" {
		a.Tools++
		a.msg = ""
		changed = true
	}
	if u.Kind != "" && u.ToolCallID != "" {
		s.agentKinds[u.ToolCallID] = u.Kind
	}
	edit := false
	switch s.agentKinds[u.ToolCallID] {
	case "edit", "delete", "move":
		edit = true
	}
	for _, l := range s.toolLocations(u) {
		if l.Path == "" {
			continue
		}
		if !slices.Contains(a.Paths, l.Path) && len(a.Paths) < maxSubagentFiles {
			a.Paths = append(a.Paths, l.Path)
			changed = true
		}
		if edit && !slices.Contains(a.Files, l.Path) && len(a.Files) < maxSubagentFiles {
			a.Files = append(a.Files, l.Path)
			changed = true
		}
	}
	if u.Status == "completed" || u.Status == "failed" {
		delete(s.agentKinds, u.ToolCallID)
	}
	if !a.Tracked && !a.Ended() && a.Status == SubagentUnknown {
		a.Status = SubagentRunning // work after the run that started it
		changed = true
	}
	if changed {
		r.noteAgent(a)
	}
}

// RelPaths gives paths as Subagent.Paths shows them: one inside a root
// (the workspace's folder, also as the agent may name it with symlinks
// resolved) relative to the first such root, in slash form; others as
// they are. Paths that become one are listed once, where first named.
func RelPaths(paths []string, roots ...string) []string {
	if len(paths) == 0 {
		return nil
	}
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		for _, root := range roots {
			if root == "" || !filepath.IsAbs(p) {
				continue
			}
			if rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(p)); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				p = filepath.ToSlash(rel)
				break
			}
		}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}
