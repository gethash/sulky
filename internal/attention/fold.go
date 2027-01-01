// Package attention derives session state from the event log. Fold is a pure
// function of the envelope stream, so replaying events.jsonl after a daemon
// restart reproduces exactly the same state.
package attention

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/eventlog"
	"github.com/gethash/sulky/internal/msg"
)

// Session states (docs/PROJECT.md §7.1).
const (
	Starting      = "starting"
	Running       = "running"
	NeedsApproval = "needs_approval"
	AwaitingInput = "awaiting_input"
	RateLimited   = "rate_limited"
	Stalled       = "stalled"
	Error         = "error"
	External      = "external"
	Stopped       = "stopped"
)

// SetupFailed is not a session state: the inbox lists a workspace whose
// setup script failed under it (§7.3), right after crashed sessions.
const SetupFailed = "setup_failed"

// Priority orders states for rollup (§7.2); lower is more urgent.
var Priority = map[string]int{
	NeedsApproval: 0, Error: 1, SetupFailed: 2, RateLimited: 3, Stalled: 4, AwaitingInput: 5,
	Running: 6, Starting: 7, External: 8, Stopped: 9,
}

// InInbox reports whether a state means "waiting for me".
func InInbox(state string) bool {
	switch state {
	case NeedsApproval, AwaitingInput, RateLimited, Stalled, Error:
		return true
	}
	return false
}

// Normalized event kinds (for UIs that should not need to understand ACP).
const (
	KindPrompt     = "prompt"
	KindMessage    = "message"
	KindThought    = "thought"
	KindToolCall   = "tool_call"
	KindToolUpdate = "tool_update"
	KindPlan       = "plan"
	KindPermission = "permission"
	KindDecision   = "decision"
	KindTurnEnd    = "turn_end"
	KindSubagent   = "subagent" // a tool call that starts a subagent
	KindError      = "error"
	KindSystem     = "system"
	KindRPC        = "rpc"
	KindInfo       = "info"
	KindReplay     = "replay" // history re-sent by the agent during session/load
)

// ToolKindQuestion is the ToolKind of an approval that is a question
// (elicitation/create): the person answers it instead of allowing a tool.
const ToolKindQuestion = "question"

// Decisions that close a question: the person answered or declined it,
// the turn's end or a stop cancelled it, or the agent withdrew it
// ($/cancel_request).
const (
	DecisionAnswered  = "answered"
	DecisionDeclined  = "declined"
	DecisionCancelled = "cancelled"
	DecisionWithdrawn = "withdrawn"
)

// OpenApproval is a pending permission request, or a question
// (ToolKindQuestion, Question set).
type OpenApproval struct {
	ID         string
	RPCID      json.RawMessage
	RequestSeq int64
	TS         int64
	ToolKind   string
	Title      string
	Detail     string
	MCP        string // "server.tool" of an MCP tool call (Detail: its arguments)
	Options    []acp.PermissionOption
	Input      PolicyInput
	Subagent   string // the asking subagent's description (empty: the agent itself)
	SubagentID string // the asking subagent (Subagent.ID), when sulky knows it
	// Session is the ACP session the request named: a child session's
	// for a subagent of Claude's or Codex' (cancelling that subagent ends
	// its requests), the agent's own otherwise (OpenCode's subagents too).
	Session string
	// Question is the form of a question (ToolKindQuestion); Title is
	// then the question in one line.
	Question *acp.Question `json:",omitempty"`

	parent     string // the tool call of the asking subagent's entry (Entry.Parent)
	toolCallID string // the tool call it asks for
	// askedIdle: a question asked while no turn ran (Claude's MCP OAuth
	// link after session setup); no turn owns it, so no turn end closes it.
	askedIdle bool
}

// State is the folded state of one session.
type State struct {
	SessionID string

	Status    string
	Since     int64
	LastSeq   int64
	LastTS    int64 // timestamp of the last envelope (stalled detection)
	Summary   string
	LastError string
	// LastErrorMessage says LastError for clients in other languages, where
	// the error is sulky's own (an agent's error text has none).
	LastErrorMessage *msg.Message
	PID              int
	ExitCode         *int
	Ended            bool
	// RateLimitResetsAt is when the rate limit ends (unix seconds), while
	// the status is RateLimited and the agent gave a time.
	RateLimitResetsAt int64

	// From the shim's started record: its sulky version (empty when omitted) and
	// socket protocol (1 for shims that do not announce one).
	ShimVersion  string
	ShimProtocol int
	Warnings     []string

	ACPSessionID string
	// root is the agent's own session as the frames name it (session/new,
	// load, fork and sulky's requests); updates and requests that name
	// another one come from a subagent's child session.
	root           string
	AdapterName    string
	AdapterVersion string

	// Options are the session's configuration options (model, mode,
	// effort, …) as the agent last reported them, per process epoch: from
	// the session/new, load and resume results, the answer to
	// set_config_option (or the value asked for, if the answer carries
	// none) and the agent's config_option_update and current_mode_update.
	// Setting one option may change others, so every report replaces the
	// whole list.
	Options []acp.ConfigOption
	// Stop is the stop sulky last set (set_config_option requests that
	// carry acp.MetaStop and succeeded), per process epoch; EffectiveStop
	// says whether the options still match it.
	Stop string
	// OptionsByAgent: the latest change of Options came from the agent by
	// itself (config_option_update or current_mode_update while no
	// set_config_option of sulky's was open, e.g. leaving plan mode), not
	// from a request of a client's. Clients name who switched with it.
	OptionsByAgent bool
	// Cursors are the session's prompts with the cursor announced before
	// each (fork points); ForkedFrom the session this one was forked from.
	Cursors    []TurnCursor
	ForkedFrom string

	// What the agent reports on its own: what it takes in a prompt
	// (initialize), its slash commands and skills
	// (available_commands_update), context fill and cost (usage_update)
	// and the session's title (session_info_update).
	PromptCaps  acp.PromptCaps
	Commands    []acp.Command
	ContextUsed int64
	ContextSize int64
	Cost        *acp.Cost
	Title       string
	// CompactedAt is when the agent last compacted the context, as its
	// own report says (unix ms; 0: never seen). A compaction it does not
	// report leaves it alone.
	CompactedAt int64
	// Plan is the agent's latest plan, as its last plan update (from the
	// agent itself, not a subagent) listed it; a new turn leaves it, a new
	// plan replaces it.
	Plan []acp.PlanEntry
	// planID is the plan_update planId the checklist came with ("" for
	// the legacy plan): plan_removed of another plan leaves it.
	planID string
	// PlanMarkdown is the agent's latest markdown plan (not a subagent's):
	// Claude's plan mode and Codex' plan review ask to leave the plan with
	// a switch_mode request whose rawInput.plan holds it, and send it as a
	// plan_update of type markdown. A newer one replaces it, plan_removed
	// of its planId (or of none) clears it, and so does a checklist in a
	// later turn than the one it came in: a new turn's plan replaces it.
	// In the same turn both stand (the checklist that carries it out).
	PlanMarkdown string
	planMDID     string // its plan_update planId ("" from a request)
	planMDTurn   int64  // TurnStartSeq of the turn it came in
	// LastPlan is the newest markdown plan the agent showed, whatever
	// cleared PlanMarkdown since (nil: none yet); see LastPlan.
	LastPlan *LastPlan
	// planFile is the plan file an edit of this turn (planFileTurn) named.
	planFile     string
	planFileTurn int64
	// compacts: tool calls that compact (Claude: the "compact" tool), by
	// id, since the update that finishes one may not name the tool.
	compacts map[string]bool
	// compactPrompt: the running prompt is the agent's /compact. A
	// harness that reports no compaction of its own (Antigravity) has
	// compacted when that prompt ends normally.
	compactPrompt bool

	// TurnStartedAt is when the running turn began (unix ms; 0: none
	// runs): the prompt, or the first frame of a run the agent started
	// itself. Unlike Since it does not move when an approval comes and
	// goes. TurnTools counts the tool calls of the running or last turn,
	// TurnFiles the files its edits named (kinds edit, delete, move).
	TurnStartedAt int64
	// TurnStartSeq is the envelope that began it (the prompt, or the first
	// frame of a run the agent started itself).
	TurnStartSeq int64
	TurnTools    int
	TurnFiles    int
	turnFiles    map[string]bool
	turnKinds    map[string]string // tool kind by tool call id, this turn
	// seenKinds and seenPaths: the kind of each open tool call and the
	// files a read or edit call named so far, by tool call id, until it
	// completes (Result.FilesSeen). Not bound to a turn: a background
	// subagent reads after the turn that started it ended.
	seenKinds map[string]string
	seenPaths map[string][]string

	terminateRequested bool
	// processRan: a started was folded, so the next one starts a new
	// process epoch whether or not the log holds the exit in between.
	processRan bool
	promptID   string
	// sysErr: the agent reported that the open prompt's turn failed
	// (acp.SessionUpdate.SystemError); its answer ends the turn as failed.
	sysErr bool
	// turnLimit: during the open turn the agent reported an error that
	// is a limit on the side (acp.SessionUpdate.CodexError), so a turn
	// that then fails (failTurn) failed on a limit, whatever its text.
	turnLimit bool
	// selfRun: the agent works without a prompt (Claude, after a
	// background subagent finished), until a usage_update closes the run.
	selfRun bool
	// closesRuns: the agent marks the end of its runs (Claude's
	// usage_update with _claude/origin, seen once per process). Only then
	// does work without a prompt count as a run: without the mark nothing
	// would end it.
	closesRuns bool
	// spawns: tool calls that started a subagent (tool call id →
	// description); children: OpenCode subagent session id → spawn id.
	spawns     map[string]string
	spawnOrder []string
	children   map[string]string
	// agents are the session's subagents in the order they started, kept
	// across processes; agentIdx finds them by id, alias the one a
	// subagent was merged into (mergeAgent). childOf maps a child
	// session, spawnOf a tool call that started one (and Claude's tool use
	// id) to the subagent; agentKinds holds the kind of a subagent's open
	// tool calls. Those three are per process, like root, the agent's own
	// session.
	agents     []*Subagent
	agentIdx   map[string]int
	alias      map[string]string
	childOf    map[string]string
	spawnOf    map[string]string
	agentKinds map[string]string
	// toolInfo: what open tool calls said about themselves (title, kind,
	// rawInput, locations, _meta), per process, for a permission request
	// that names its tool call only by id (Codex' MCP tools).
	toolInfo map[string]acp.ToolCallInfo
	// rejected: tool calls whose permission request was rejected or
	// cancelled, per process, until they end. OpenCode ends a rejected
	// Code Mode call (execute) completed; it counts as failed.
	rejected map[string]bool
	// reviews: the call each open review of Codex's reviewer names
	// (server and tool, or command), by its tool call id: only its first
	// frame says; per process, until it ends.
	reviews map[string]acp.GuardianReview
	// summaryCall is the tool call whose title Summary shows ("⚙ …"),
	// while nothing else set it since: a later title of that call (Claude
	// opens a Bash call as "Terminal" and names the command in an update)
	// replaces it there.
	summaryCall string
	// sulky: the open calls of sulky's own MCP tools (noteSulky) by tool
	// call id, until they complete or their run ends; per process.
	sulky map[string]*SulkyCall
	// waited: what the calls of sulky's wait that completed in the running
	// turn waited for. The agent answers what its wait returned for after
	// the call, so that stays held until the turn ends (Waits).
	waited  []WaitCover
	loading bool // session/load (or session/resume) in flight: updates are replayed history
	// promptFollows: sulky sends a first prompt right after the handshake
	// (eventlog.SysPromptFollows), so the session stays starting until
	// that prompt goes out or SysPromptDropped withdraws it. opened: the
	// agent answered session/new, load or fork. Both per process.
	promptFollows, opened bool
	// usable: the models the account can use, from the last session/new,
	// load or fork answer (acp.UsableModels); the model option offers
	// only those (acp.OnlyUsable).
	usable []string
	// pending: our outgoing requests awaiting a response (id key → method).
	pending map[string]string
	// pendingSet: outgoing set_config_option requests (id key → params).
	pendingSet map[string]acp.SetConfigOptionParams
	// Approvals: open permission requests (id key → approval).
	Approvals map[string]*OpenApproval
	// Unanswered: other agent→client requests not yet answered (id key → raw id).
	Unanswered map[string]json.RawMessage
	// Declines: questions sulky cannot show (acp.ErrUnsupported), until
	// the supervisor answers them cancel (id key → raw id).
	Declines map[string]json.RawMessage `json:",omitempty"`
	// afterTurn: a question that outlives its turn (acp.Question.AfterTurn)
	// was answered with no turn open, so Codex' next threadStatus active
	// starts a run of its own; codexRun: that run is open, until idle.
	afterTurn, codexRun bool
	// links: accepted url elicitations whose page is not done yet, by
	// elicitation id: who asked, for elicitation/complete's line; per
	// process.
	links   map[string]string
	msgLine msgSummary
	// cur is the frame being folded, while Fold runs: what the fold
	// decodes of it is decoded once (toolLocations, contentText).
	cur *Frame
}

// New returns the initial state of a session.
func New(sessionID string, createdAt int64) *State {
	return &State{
		SessionID:  sessionID,
		Status:     Starting,
		Since:      createdAt,
		pending:    map[string]string{},
		pendingSet: map[string]acp.SetConfigOptionParams{},
		Approvals:  map[string]*OpenApproval{},
		Unanswered: map[string]json.RawMessage{},
		Declines:   map[string]json.RawMessage{},
		spawns:     map[string]string{},
		children:   map[string]string{},
		agentIdx:   map[string]int{},
		alias:      map[string]string{},
		childOf:    map[string]string{},
		spawnOf:    map[string]string{},
		agentKinds: map[string]string{},
		toolInfo:   map[string]acp.ToolCallInfo{},
		rejected:   map[string]bool{},
		seenKinds:  map[string]string{},
		seenPaths:  map[string][]string{},
		sulky:      map[string]*SulkyCall{},
	}
}

// Result describes what one envelope changed.
type Result struct {
	// Frame is the envelope's frame as the fold decoded it: whoever reads
	// more of it than the Result says takes it from there (FrameOf).
	Frame         *Frame `json:"-"`
	Index         IndexEntry
	StatusChanged bool
	SummaryChange bool
	Opened        *OpenApproval
	// Closed maps approval id → observed decision ("allow_once", "cancelled", ...).
	Closed map[string]string
	// Answers maps the id of a question answered → the answer in words
	// (acp.Question.AnswerText).
	Answers map[string]string `json:",omitempty"`
	// Declined: the frame is a question sulky cannot show; the supervisor
	// declines it.
	Declined bool `json:",omitempty"`
	// Handshake data became available.
	InfoChanged bool
	// Options changed (State.Options).
	OptionsChanged bool
	// Commands changed (State.Commands).
	CommandsChanged bool
	// ReportChanged: context fill, cost or title changed.
	ReportChanged bool
	// PlanChanged: the agent sent a plan that differs (State.Plan,
	// State.PlanMarkdown).
	PlanChanged bool
	// FilesSeen: a read or edit tool call (SeenKind) completed here,
	// naming these files; the agent has seen what they hold now.
	FilesSeen []string
	SeenKind  string
	// Reviewer: the decision here (Index.Kind decision) came from the
	// harness's own reviewer, not from the person or a rule (Codex's
	// Guardian Review); its risk level, "" when it named none.
	Reviewer     bool
	ReviewerRisk string
	// Writer: a tool call that can change files (WritesFiles) starts or
	// ends here, never in a session/load replay. The daemon pictures the
	// working tree around an execute call to tell which files it wrote.
	Writer *WriterCall
	// Attachments names the files and images sent with a prompt.
	Attachments []string
	// From is the agent that sent a prompt through sulky (nil: the person).
	From *EntryFrom
	// ToolCallID is the tool call this envelope is about; Parent the tool
	// call that started the subagent it comes from (empty: the agent), or
	// the subagent entry sulky shows for it.
	ToolCallID string
	Parent     string
	// Subagent is the subagent the envelope comes from (Subagent.ID; empty:
	// the agent); Spawns the subagent the subagent entry of ToolCallID
	// starts. Agents are the subagents that changed here, as they now are.
	Subagent string
	Spawns   string
	Agents   []Subagent
	// ToolKind is the ACP kind of that tool call (read, edit, execute, …)
	// when the envelope names it.
	ToolKind string
	// Spawn: the envelope starts a subagent or names its task (Spawned).
	Spawn   bool
	Spawned string
	// RunEnded: the agent marked the end of a run (Claude's usage_update
	// with _claude/origin), whoever started it.
	RunEnded bool
	// ToolStatus is the status a tool_call or tool_call_update reports
	// (pending, in_progress, completed, failed); empty when it names none.
	ToolStatus string
	// ToolTitle is the title a tool_call_update gives its call (empty: it
	// names none). Claude opens a Bash call as "Terminal" and names the
	// command only in its updates.
	ToolTitle string
	// TurnChanged: a turn started or ended (State.TurnStartedAt); its
	// counts change with the tool calls, which clients see as they come.
	TurnChanged bool
	// Turn is set when a turn (or a run the agent started) ended here.
	Turn *TurnFacts
	// RateLimit: the agent reported a plan window (subscription limits).
	RateLimit *acp.RateLimit
	// Sulky is what is known of the call of sulky's own MCP tools that
	// ToolCallID names, after this envelope (nil: not such a call).
	Sulky *SulkyCall
	// WaitsChanged: what the agent's pending calls of sulky's wait wait
	// for changed (State.Waits).
	WaitsChanged bool
}

// TurnFacts describe a turn that ended.
type TurnFacts struct {
	StartedAt int64
	StartSeq  int64
	Tools     int
	Files     int
	Tokens    acp.TokenUsage // as the prompt's answer reports them (zero: none)
}

// IndexEntry is the event table row for an envelope.
type IndexEntry struct {
	Method  string
	Kind    string
	Summary string
}

func (s *State) setStatus(st string, ts int64, r *Result) {
	if st != RateLimited {
		s.RateLimitResetsAt = 0
	}
	if s.Status != st {
		s.Status = st
		s.Since = ts
		r.StatusChanged = true
	}
}

// startTurn notes the start of a turn, unless one runs (a prompt sent
// into a run the agent started itself continues it).
func (s *State) startTurn(e eventlog.Envelope, r *Result) {
	if s.TurnStartedAt != 0 {
		return
	}
	s.dropSulky() // calls of an earlier run that never finished
	s.TurnStartedAt, s.TurnStartSeq, s.TurnTools, s.TurnFiles = e.TS, e.Seq, 0, 0
	s.turnFiles, s.turnKinds = map[string]bool{}, map[string]string{}
	r.TurnChanged = true
}

// EndTurn ends the running turn without a frame that says so (a session
// the supervisor finds gone without its harness's exit in the log).
func (s *State) EndTurn() {
	var r Result
	s.endTurn(&r)
}

// endTurn ends the running turn; its counts stay until the next.
func (s *State) endTurn(r *Result) {
	s.endPlainAgents(r)
	s.dropSulky()
	if s.TurnStartedAt == 0 {
		return
	}
	r.Turn = &TurnFacts{StartedAt: s.TurnStartedAt, StartSeq: s.TurnStartSeq, Tools: s.TurnTools, Files: s.TurnFiles}
	s.TurnStartedAt = 0
	r.TurnChanged = true
}

// noteTool notes the files a read or edit names, and counts a tool call
// frame of the running turn and the files an edit names.
func (s *State) noteTool(u *acp.SessionUpdate, r *Result) {
	if u.ToolCallID == "" {
		return
	}
	s.noteSeen(u, r)
	if s.TurnStartedAt == 0 {
		return
	}
	if u.SessionUpdate == "tool_call" {
		s.TurnTools++
	}
	if u.Kind != "" {
		s.turnKinds[u.ToolCallID] = u.Kind
	}
	switch s.turnKinds[u.ToolCallID] {
	case "edit", "delete", "move":
	default:
		return
	}
	for _, l := range s.toolLocations(u) {
		if l.Path != "" && !s.turnFiles[l.Path] && len(s.turnFiles) < 1000 {
			s.turnFiles[l.Path] = true
			s.TurnFiles = len(s.turnFiles)
		}
	}
}

// Bounds of State.toolInfo: tool calls kept, and the largest rawInput
// kept with one (an edit's content can be large).
const (
	maxToolInfo  = 256
	maxToolInput = 16 << 10
)

// noteToolInfo keeps what an open tool call says about itself until it
// completes or fails: Codex asks for an MCP tool with a request whose tool
// call has only its id, kind and status, while the tool_call before it
// names server and tool (docs/spikes/codex.md).
func (s *State) noteToolInfo(u *acp.SessionUpdate) {
	if u.ToolCallID == "" {
		return
	}
	if u.Ended() {
		delete(s.toolInfo, u.ToolCallID)
		return
	}
	t, ok := s.toolInfo[u.ToolCallID]
	if !ok && u.SessionUpdate != "tool_call" {
		return
	}
	if !ok && len(s.toolInfo) >= maxToolInfo {
		clear(s.toolInfo) // tool calls nobody finished (a cancelled turn)
	}
	t.ToolCallID = u.ToolCallID
	t.Title, t.Kind = cmp.Or(u.Title, t.Title), cmp.Or(u.Kind, t.Kind)
	if len(u.RawInput) > 0 && len(u.RawInput) <= maxToolInput {
		t.RawInput = u.RawInput
	}
	if len(u.Locations) > 0 {
		t.Locations = u.Locations
	}
	if len(u.Meta) > 0 {
		t.Meta = u.Meta
	}
	s.toolInfo[u.ToolCallID] = t
}

// withToolInfo fills what a permission request's tool call leaves out
// from the open tool call of the same id.
func (s *State) withToolInfo(tc acp.ToolCallInfo) acp.ToolCallInfo {
	t, ok := s.toolInfo[tc.ToolCallID]
	if !ok || tc.ToolCallID == "" {
		return tc
	}
	tc.Title, tc.Kind = cmp.Or(tc.Title, t.Title), cmp.Or(tc.Kind, t.Kind)
	if len(tc.RawInput) == 0 {
		tc.RawInput = t.RawInput
	}
	if len(tc.Locations) == 0 {
		tc.Locations = t.Locations
	}
	if len(tc.Meta) == 0 {
		tc.Meta = t.Meta
	}
	return tc
}

// WriterCall is a tool call that can change files: its id and kind, and
// whether it starts (its first frame that names the kind: the tool call,
// or the permission request that comes before it) or ends (completed or
// failed) with this envelope; a call reported completed at once does both.
type WriterCall struct {
	ID    string
	Kind  string
	Start bool
	End   bool
}

// WritesFiles reports whether a tool call of this ACP kind can change
// files in the working tree: a shell command (execute) or an edit, delete
// or move. Other kinds (an MCP tool is "other") are taken not to.
func WritesFiles(kind string) bool {
	switch kind {
	case "execute", "edit", "delete", "move":
		return true
	}
	return false
}

// OpenWriters lists the tool calls that can change files and have not
// ended yet, as the log has them so far.
func (s *State) OpenWriters() []WriterCall {
	var out []WriterCall
	for id, kind := range s.seenKinds {
		if WritesFiles(kind) {
			out = append(out, WriterCall{ID: id, Kind: kind})
		}
	}
	slices.SortFunc(out, func(a, b WriterCall) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

// noteKind remembers an open tool call's kind until it ends.
func (s *State) noteKind(id, kind string) {
	if _, open := s.seenKinds[id]; !open && len(s.seenKinds) >= maxToolInfo {
		clear(s.seenKinds) // tool calls nobody finished (a cancelled turn)
		clear(s.seenPaths)
	}
	s.seenKinds[id] = kind
}

// noteSeen collects the files a read or edit tool call names and reports
// them when it completes; it reports a tool call that can change files
// when it starts and ends (Result.Writer).
func (s *State) noteSeen(u *acp.SessionUpdate, r *Result) {
	kind, open := s.seenKinds[u.ToolCallID]
	if u.Kind != "" {
		s.noteKind(u.ToolCallID, u.Kind)
		kind = u.Kind
	}
	ended := u.Ended()
	if ended {
		delete(s.seenKinds, u.ToolCallID)
	}
	if WritesFiles(kind) && (!open || ended) {
		r.Writer = &WriterCall{ID: u.ToolCallID, Kind: kind, Start: !open, End: ended}
	}
	if kind != "read" && kind != "edit" {
		delete(s.seenPaths, u.ToolCallID)
		return
	}
	have := s.seenPaths[u.ToolCallID]
	for _, l := range s.toolLocations(u) {
		if !slices.Contains(have, l.Path) && len(have) < 100 {
			have = append(have, l.Path)
		}
	}
	if u.Status != acp.ToolCompleted {
		if len(have) > 0 && u.Status != acp.ToolFailed {
			s.seenPaths[u.ToolCallID] = have
		} else {
			delete(s.seenPaths, u.ToolCallID)
		}
		return
	}
	delete(s.seenPaths, u.ToolCallID)
	if len(have) > 0 {
		r.FilesSeen, r.SeenKind = have, kind
	}
}

// FirstPromptLost reports a session that waits in starting for a first
// prompt that will not come: the agent answered the handshake, but the
// daemon that was to send the prompt is gone (a restart in between).
func (s *State) FirstPromptLost() bool {
	return s.promptFollows && s.opened && s.Status == Starting && !s.Ended
}

// PromptOpen reports whether a session/prompt awaits its answer.
func (s *State) PromptOpen() bool { return s.promptID != "" }

// Busy reports whether the agent is in the middle of something whose
// frames belong together: a prompt awaits its answer, a session/load
// replays history, or a run the agent started itself is open.
func (s *State) Busy() bool { return s.promptID != "" || s.loading || s.selfRun }

func (s *State) setSummary(v string, r *Result) {
	v = oneLine(v, 200)
	if v != "" {
		s.summaryCall = ""
	}
	if v != "" && v != s.Summary {
		s.Summary = v
		r.SummaryChange = true
	}
}

func (s *State) closeApproval(key, decision string, r *Result) {
	a, ok := s.Approvals[key]
	if !ok {
		return
	}
	delete(s.Approvals, key)
	if sub := s.agent(a.SubagentID); sub != nil && sub.Waiting == a.ID {
		sub.Waiting = ""
		if sub.Status == SubagentWaits {
			sub.Status = SubagentRunning
		}
		r.noteAgent(sub)
	}
	if r.Closed == nil {
		r.Closed = map[string]string{}
	}
	r.Closed[a.ID] = decision
}

// approvalKeys lists the open requests in the order they were made, so a
// close of several at once reports its subagents in a stable order.
func (s *State) approvalKeys() []string {
	keys := make([]string, 0, len(s.Approvals))
	for k := range s.Approvals {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b string) int {
		return cmp.Or(cmp.Compare(s.Approvals[a].RequestSeq, s.Approvals[b].RequestSeq), cmp.Compare(a, b))
	})
	return keys
}

// Fold applies one envelope.
func (s *State) Fold(e eventlog.Envelope) Result {
	if e.Seq <= s.LastSeq {
		return Result{Frame: NewFrame(e.Frame)} // already applied
	}
	waits := s.waitKey()
	s.cur = NewFrame(e.Frame)
	r := s.fold(e)
	s.cur = nil
	r.WaitsChanged = s.waitKey() != waits
	return r
}

func (s *State) fold(e eventlog.Envelope) Result {
	r := Result{Frame: s.cur}
	s.LastSeq = e.Seq
	s.LastTS = e.TS
	if s.Ended && !isStarted(e) {
		return r
	}
	switch e.Dir {
	case eventlog.DirSys:
		s.foldSys(e, &r)
		return r
	case eventlog.DirIn, eventlog.DirOut:
	default:
		return r
	}
	msg, err := acp.Parse(e.Frame)
	r.Frame.setMessage(msg, err)
	if err != nil {
		r.Index = IndexEntry{Kind: KindError, Summary: "unparseable frame"}
		return r
	}
	if e.Dir == eventlog.DirOut {
		s.foldOut(e, msg, &r)
	} else {
		s.foldIn(e, msg, &r)
	}
	return r
}

func (s *State) foldSys(e eventlog.Envelope, r *Result) {
	sys, ok := eventlog.ParseSys(e.Frame)
	if !ok {
		return
	}
	r.Index = IndexEntry{Method: sys.Event, Kind: KindSystem}
	switch sys.Event {
	case eventlog.SysStarted:
		// A new harness process. The subagents of the last one ended with
		// it, also when nothing logged its exit (a killed shim, a reboot),
		// and the new one names its own session: frames from it are not a
		// child's until sulky's requests or session/new say which it is.
		s.agentsGone(e.TS, r)
		if s.processRan && !s.Ended {
			// The last process ended unlogged (a killed shim, a crash, a
			// power loss): it took its turn and its requests with it, as
			// a logged exit would. Left open, its prompt would keep the
			// session busy and its request ids would be answered to the
			// new process.
			s.endTurn(r)
			for _, k := range s.approvalKeys() {
				s.closeApproval(k, "cancelled", r)
			}
		}
		if s.processRan || s.Ended {
			s.newEpoch(e.TS, r)
		}
		s.processRan = true
		s.root = ""
		s.childOf, s.spawnOf, s.agentKinds = map[string]string{}, map[string]string{}, map[string]string{}
		s.toolInfo, s.rejected, s.reviews = map[string]acp.ToolCallInfo{}, map[string]bool{}, nil
		s.seenKinds, s.seenPaths = map[string]string{}, map[string][]string{}
		s.dropSulky()
		s.promptFollows, s.opened = false, false
		s.PID = sys.PID
		s.ShimVersion, s.ShimProtocol = sys.Shim, max(sys.Protocol, 1)
		r.InfoChanged = true
		r.Index.Summary = fmt.Sprintf("harness started (pid %d)", sys.PID)
	case eventlog.SysStartWarnings:
		for _, warning := range sys.Warnings {
			if !slices.Contains(s.Warnings, warning) {
				s.Warnings = append(s.Warnings, warning)
			}
		}
		r.Index.Summary = strings.Join(sys.Warnings, "\n")
	// Bookkeeping only, without a summary: no transcript entry. A first
	// prompt that was refused has its start warning.
	case eventlog.SysPromptFollows:
		s.promptFollows = true
	case eventlog.SysPromptDropped:
		s.promptFollows = false
		if s.opened && s.Status == Starting {
			s.setStatus(AwaitingInput, e.TS, r)
		}
	case eventlog.SysTerminateRequested:
		s.terminateRequested = true
		r.Index.Summary = "terminate requested"
	case eventlog.SysFrameDropped:
		r.Index.Summary = sys.Error
	case eventlog.SysForked:
		s.foldForked(e, sys, r)
	case eventlog.SysHarnessExit:
		s.Ended = true
		s.ExitCode = sys.Code
		s.endTurn(r)
		for _, k := range s.approvalKeys() {
			s.closeApproval(k, "cancelled", r)
		}
		s.agentsGone(e.TS, r)
		code := "?"
		if sys.Code != nil {
			code = fmt.Sprint(*sys.Code)
		}
		r.Index.Summary = "harness exited (" + code + ")"
		if s.terminateRequested {
			s.setStatus(Stopped, e.TS, r)
		} else {
			s.LastError = "harness exited unexpectedly (code " + code + ")"
			if sys.Error != "" {
				s.LastError += ": " + sys.Error
			}
			s.LastErrorMessage = msg.New(msg.HarnessExited, "code", code, "error", sys.Error)
			s.setStatus(Error, e.TS, r)
		}
	}
}

// failTurn marks the turn whose prompt was answered normally as failed,
// because the agent said so on the side (acp.SessionUpdate.SystemError)
// and wrote the error as its message: the last line of that message
// becomes LastError. A limit in its words is a rate limit, as for an
// error answer.
func (s *State) failTurn(ts int64, r *Result) {
	s.LastError = s.msgLine.summary()
	if s.LastError == "" {
		s.LastError = "the agent reported a system error"
	}
	s.LastErrorMessage = nil
	if s.turnLimit || acp.LimitText(s.LastError) {
		s.setStatus(RateLimited, ts, r)
		return
	}
	s.setStatus(Error, ts, r)
}

// failWith records an error answer from the agent: its reason in words
// becomes LastError (after prefix, which names the request), and a limit
// in any harness's shape makes the session rate limited, with the end
// of the limit when the error gives one.
func (s *State) failWith(prefix string, err *acp.Error, ts int64, r *Result) {
	s.LastError = oneLine(prefix+err.Detail(), 300)
	s.LastErrorMessage = nil
	if err.IsLimit() {
		s.setStatus(RateLimited, ts, r)
		s.RateLimitResetsAt = err.ResetsAt(ts)
		return
	}
	s.setStatus(Error, ts, r)
}

// newEpoch resets per-process state when a harness is started again for the
// same session (reclaim/resume). The ACP session id is kept for
// session/resume and session/load.
func (s *State) newEpoch(ts int64, r *Result) {
	s.Ended = false
	s.ExitCode = nil
	s.LastError = ""
	s.LastErrorMessage = nil
	s.terminateRequested = false
	s.promptID = ""
	s.sysErr = false
	s.turnLimit = false
	s.selfRun = false
	s.closesRuns = false
	s.spawns = map[string]string{}
	s.spawnOrder = nil
	s.children = map[string]string{}
	s.childOf, s.spawnOf, s.agentKinds = map[string]string{}, map[string]string{}, map[string]string{}
	s.loading = false
	s.pending = map[string]string{}
	s.pendingSet = map[string]acp.SetConfigOptionParams{}
	s.Options = nil
	s.Stop = ""
	s.OptionsByAgent = false
	r.OptionsChanged = true
	s.Commands = nil
	r.CommandsChanged = true
	s.PromptCaps = acp.PromptCaps{}
	s.Approvals = map[string]*OpenApproval{}
	s.Unanswered = map[string]json.RawMessage{}
	s.Declines = map[string]json.RawMessage{}
	s.afterTurn, s.codexRun = false, false
	s.links = nil
	s.msgLine = msgSummary{}
	if s.TurnStartedAt != 0 {
		s.TurnStartedAt = 0
		r.TurnChanged = true
	}
	s.setStatus(Starting, ts, r)
}

// byAgent runs change, an option report of the agent's, and notes who
// made a change it caused: the agent itself unless a set_config_option of
// sulky's is open (Claude's adapter and the fake agent report a mode set
// through it with current_mode_update before they answer) or a
// session/load replays the agent's settings. A report that changes nothing
// (the echo after the answer) leaves the note as it was.
func (s *State) byAgent(r *Result, change func()) {
	was := r.OptionsChanged
	r.OptionsChanged = false
	change()
	if r.OptionsChanged {
		s.OptionsByAgent = len(s.pendingSet) == 0 && !s.loading
	}
	r.OptionsChanged = r.OptionsChanged || was
}

// setOptions replaces the options if they differ.
func (s *State) setOptions(opts []acp.ConfigOption, r *Result) {
	opts = acp.OnlyUsable(opts, s.usable)
	old, _ := json.Marshal(s.Options)
	now, _ := json.Marshal(opts)
	if string(old) == string(now) {
		return
	}
	s.Options = append([]acp.ConfigOption(nil), opts...)
	r.OptionsChanged = true
}

// setOptionValue sets the current value of the first option match selects.
func (s *State) setOptionValue(match func(acp.ConfigOption) bool, value string, r *Result) {
	for i, o := range s.Options {
		if !match(o) {
			continue
		}
		if o.Value() == value {
			return
		}
		b, _ := json.Marshal(value)
		opts := append([]acp.ConfigOption(nil), s.Options...)
		opts[i].CurrentValue = b
		s.Options = opts
		r.OptionsChanged = true
		return
	}
}

// Usable lists the models the account can use, as the agent last said
// (acp.UsableModels); nil when it did not say.
func (s *State) Usable() []string { return s.usable }

// Option returns the option of a category (model, mode, thought_level, …).
func (s *State) Option(category string) (acp.ConfigOption, bool) {
	for _, o := range s.Options {
		if o.Category == category {
			return o, true
		}
	}
	return acp.ConfigOption{}, false
}

func isStarted(e eventlog.Envelope) bool {
	if e.Dir != eventlog.DirSys {
		return false
	}
	sys, ok := eventlog.ParseSys(e.Frame)
	return ok && sys.Event == eventlog.SysStarted
}

func (s *State) foldOut(e eventlog.Envelope, m *acp.Message, r *Result) {
	r.Index.Method = m.Method
	switch m.Kind() {
	case acp.KindRequest:
		s.pending[m.IDKey()] = m.Method
		r.Index.Kind = KindRPC
		if m.Method != acp.MethodSessionFork { // names the session it forks from
			s.noteRoot(m.Params)
		}
		if m.Method == acp.MethodSetConfigOption {
			var p acp.SetConfigOptionParams
			if json.Unmarshal(m.Params, &p) == nil {
				s.pendingSet[m.IDKey()] = p
				r.Index.Summary = p.ConfigID + " → " + p.Value
			}
		}
		// A resume should send no history; if one does, it is history
		// all the same.
		if m.Method == acp.MethodSessionLoad || m.Method == acp.MethodSessionResume {
			s.loading = true
		}
		if m.Method == acp.MethodSessionPrompt {
			s.promptFollows = false
			s.promptID = m.IDKey()
			s.sysErr = false
			s.turnLimit = false
			s.notePrompt(e.Seq)
			s.selfRun = false // the prompt's answer ends what runs now
			s.afterTurn, s.codexRun = false, false
			s.msgLine = msgSummary{}
			s.LastError = ""
			s.LastErrorMessage = nil
			s.startTurn(e, r)
			r.Index.Kind = KindPrompt
			var p acp.PromptRef // without image data and embedded text
			_ = json.Unmarshal(m.Params, &p)
			r.Frame.prompt = &p
			r.From = promptFrom(p.Meta)
			s.compactPrompt = !s.loading && isCompactPrompt(p.Prompt)
			for _, b := range p.Prompt {
				if b.AgentOnly() {
					continue
				}
				if b.Type == "text" && r.Index.Summary == "" {
					r.Index.Summary = oneLine(b.Text, 200)
				} else if b.Type != "text" {
					r.Attachments = append(r.Attachments, b.Label())
				}
			}
			s.setStatus(Running, e.TS, r)
		}
	case acp.KindNotification:
		r.Index.Kind = KindRPC
		var cp acp.CancelParams
		if m.Method == acp.MethodSessionCancel && json.Unmarshal(m.Params, &cp) == nil && s.foreign(cp.SessionID) {
			// One subagent is cancelled (its child session): the agent
			// answers that itself and goes on, so its run stays open.
			r.Index.Summary = "subagent " + cp.SessionID
			return
		}
		if m.Method == acp.MethodSessionCancel && s.selfRun && s.promptID == "" {
			// The person stopped work nobody prompted: nothing else may
			// come to close it.
			s.selfRun = false
			s.endTurn(r)
			if s.Status == Running {
				s.setStatus(AwaitingInput, e.TS, r)
			}
		}
	case acp.KindResponse:
		key := m.IDKey()
		if a, ok := s.Approvals[key]; ok && a.Question != nil {
			s.foldAnswer(e, key, a, m, r)
		} else if ok {
			decision, optName := "cancelled", ""
			var res acp.RequestPermissionResult
			if m.Error == nil && json.Unmarshal(m.Result, &res) == nil && res.Outcome.Outcome == "selected" {
				decision = res.Outcome.OptionID
				for _, o := range a.Options {
					if o.OptionID == res.Outcome.OptionID {
						decision, optName = o.Kind, o.Name
					}
				}
			}
			r.Index = IndexEntry{Method: acp.MethodRequestPermission, Kind: KindDecision, Summary: decision + ": " + a.Title}
			r.Subagent, r.Parent = a.SubagentID, a.parent
			if a.toolCallID != "" && (decision == "cancelled" || strings.HasPrefix(decision, "reject")) {
				if len(s.rejected) >= maxToolInfo {
					clear(s.rejected) // tool calls nobody finished
				}
				s.rejected[a.toolCallID] = true
			}
			s.decidePlan(a.RequestSeq, decision, optName, e.TS, r)
			s.closeApproval(key, decision, r)
			s.afterDecision(e.TS, r)
		} else if _, ok := s.Declines[key]; ok {
			delete(s.Declines, key)
			r.Index = IndexEntry{Method: acp.MethodElicitationCreate, Kind: KindRPC}
		} else {
			delete(s.Unanswered, key)
			r.Index.Kind = KindRPC
		}
	}
}

// afterDecision sets the status once an approval closed: running while a
// turn or run is open, waiting for input otherwise, still needing the
// person while others are open.
func (s *State) afterDecision(ts int64, r *Result) {
	if len(s.Approvals) == 0 && s.Status == NeedsApproval {
		if s.promptID != "" || s.selfRun {
			s.setStatus(Running, ts, r)
		} else {
			// a background subagent's request, or a question that
			// outlived its turn, outside any run
			s.setStatus(AwaitingInput, ts, r)
		}
	}
}

// foldAnswer folds sulky's answer to a question.
func (s *State) foldAnswer(e eventlog.Envelope, key string, a *OpenApproval, m *acp.Message, r *Result) {
	decision := DecisionCancelled
	var res acp.ElicitationResult
	if m.Error == nil && json.Unmarshal(m.Result, &res) == nil {
		switch res.Action {
		case acp.ElicitAccept:
			decision = DecisionAnswered
		case acp.ElicitDecline:
			decision = DecisionDeclined
		}
	}
	summary := decision + ": " + a.Title
	if decision == DecisionAnswered {
		words := a.Question.AnswerText(res.Content)
		if r.Answers == nil {
			r.Answers = map[string]string{}
		}
		r.Answers[a.ID] = words
		if words != "" {
			summary = decision + ": " + words
		}
		if l := a.Question.Link; l != nil {
			// the page is open in the person's browser until
			// elicitation/complete says it is done (Claude's; Codex
			// sends none)
			summary += ", waiting for the page"
			if l.ElicitationID != "" {
				if s.links == nil {
					s.links = map[string]string{}
				}
				s.links[l.ElicitationID] = cmp.Or(a.Question.Server, l.Host)
			}
		}
		if a.Question.AfterTurn && s.promptID == "" && !s.selfRun {
			s.afterTurn = true
		}
	}
	r.Index = IndexEntry{Method: acp.MethodElicitationCreate, Kind: KindDecision, Summary: summary}
	r.Subagent, r.Parent = a.SubagentID, a.parent
	r.ToolKind = ToolKindQuestion
	s.closeApproval(key, decision, r)
	s.afterDecision(e.TS, r)
}

func (s *State) foldIn(e eventlog.Envelope, m *acp.Message, r *Result) {
	r.Index.Method = m.Method
	switch m.Kind() {
	case acp.KindResponse:
		key := m.IDKey()
		method := s.pending[key]
		delete(s.pending, key)
		r.Index.Method = method
		r.Index.Kind = KindRPC
		s.foldResponse(e, method, key, m, r)
	case acp.KindRequest:
		if m.Method == acp.MethodRequestPermission {
			var p acp.RequestPermissionParams
			_ = json.Unmarshal(m.Params, &p)
			p.ToolCall = s.withToolInfo(p.ToolCall)
			// a subagent's child session asks (also during session/load:
			// a request is never replayed history)
			sub := s.fromChild(p.SessionID, e, r)
			a := &OpenApproval{
				ID:         fmt.Sprintf("%s:%d", s.SessionID, e.Seq),
				RPCID:      m.ID,
				RequestSeq: e.Seq,
				TS:         e.TS,
				Session:    p.SessionID,
				ToolKind:   p.ToolCall.Kind,
				Title:      p.ToolCall.Title,
				Detail:     approvalDetail(p.ToolCall),
				Options:    p.Options,
				Input:      PolicyInputFrom(p.ToolCall),
				toolCallID: p.ToolCall.ToolCallID,
			}
			if server, tool, args, ok := p.ToolCall.MCPTool(); ok {
				a.MCP = server + "." + tool
				a.Detail = mcpArgsDetail(args)
			} else if server, message, ok := p.ToolCall.MCPQuestion(); ok {
				// Codex' "Question from MCP server": say which server
				// asks what, as an MCP call's title names its server.
				a.Title, a.Detail = server+": "+oneLine(message, 200), ""
			}
			if tools, _ := CodeModeTools(p.ToolCall); len(tools) > 0 && (a.Title == "" || a.Title == CodeModeTool) {
				// OpenCode names only its Code Mode wrapper: name the tools.
				if server, tool, ok := strings.Cut(tools[0], "."); ok && len(tools) == 1 {
					a.Title = server + ": " + tool
				} else {
					a.Title = CodeModeTool + " " + strings.Join(tools, ", ")
				}
			}
			if sub != nil {
				r.Subagent, r.Parent = sub.ID, sub.Spawn
				a.Subagent, a.SubagentID = cmp.Or(sub.Task, "subagent"), sub.ID
			} else if mark := acp.Subagent(p.ToolCall.Meta); !mark.IsZero() {
				r.Parent = s.parentOf(mark)
				a.Subagent = cmp.Or(s.spawns[r.Parent], mark.Title, "subagent")
				if x := s.agentBySpawn(r.Parent); x != nil {
					r.Subagent, a.SubagentID = x.ID, x.ID
					sub = x
				}
			}
			a.parent = r.Parent
			if sub != nil && !sub.Ended() {
				sub.Waiting = a.ID
				s.setAgentStatus(sub, SubagentWaits, e.TS, r)
			}
			r.ToolCallID, r.ToolKind = p.ToolCall.ToolCallID, p.ToolCall.Kind
			if id := p.ToolCall.ToolCallID; id != "" && WritesFiles(p.ToolCall.Kind) {
				if _, open := s.seenKinds[id]; !open {
					// asked before its tool call came: it starts here,
					// before the command can run
					s.noteKind(id, p.ToolCall.Kind)
					r.Writer = &WriterCall{ID: id, Kind: p.ToolCall.Kind, Start: true}
				}
			}
			// A child session's request (the protocol) opens no run of the
			// agent's: the agent itself does nothing.
			if s.promptID == "" && (sub == nil || !sub.Tracked) {
				s.selfRun = true
				s.startTurn(e, r)
			}
			if plan, ok := switchModePlan(p.ToolCall); ok && a.Subagent == "" {
				s.setPlanMarkdown(plan, "", r)
				s.setLastPlan(plan, "", e.TS, e.Seq, r)
			}
			s.Approvals[m.IDKey()] = a
			r.Opened = a
			r.Index = IndexEntry{Method: m.Method, Kind: KindPermission, Summary: a.Title}
			s.setSummary("⏸ "+a.Title, r)
			s.setStatus(NeedsApproval, e.TS, r)
			return
		}
		if m.Method == acp.MethodElicitationCreate {
			s.foldQuestion(e, m, r)
			return
		}
		s.Unanswered[m.IDKey()] = m.ID
		r.Index.Kind = KindRPC
	case acp.KindNotification:
		if m.Method == acp.MethodCancelRequest {
			s.foldWithdrawn(e, m, r)
			return
		}
		if m.Method == acp.MethodElicitationComplete {
			s.foldLinkDone(m, r)
			return
		}
		if m.Method == acp.MethodSessionUpdate {
			s.foldUpdate(e, m, r)
			return
		}
		if m.Method == acp.MethodChildUpdate {
			s.foldChildUpdate(e, m, r)
			return
		}
		r.Index.Kind = KindInfo
	}
}

// foldQuestion folds elicitation/create: a question the person answers
// like a permission request. It opens no run of its own: a question comes
// within a turn (Codex' async ones outlive it). One sulky cannot show
// waits in Declines for the supervisor's cancel, and the transcript says
// who asked for what.
func (s *State) foldQuestion(e eventlog.Envelope, m *acp.Message, r *Result) {
	var p acp.ElicitationParams
	_ = json.Unmarshal(m.Params, &p)
	q, err := acp.ParseQuestion(p)
	if err != nil {
		s.Declines[m.IDKey()] = m.ID
		r.Declined = true
		r.Index = IndexEntry{Method: m.Method, Kind: KindSystem,
			Summary: s.asker(p) + " asked for something sulky cannot show (" + acp.UnsupportedReason(err) + "): " + oneLine(p.Message, 160)}
		return
	}
	if q.From == acp.QuestionFromMCP && q.Server == "" {
		q.Server = s.openMCPServer()
	}
	sub := s.fromChild(p.SessionID, e, r)
	a := &OpenApproval{
		ID:         fmt.Sprintf("%s:%d", s.SessionID, e.Seq),
		RPCID:      m.ID,
		RequestSeq: e.Seq,
		TS:         e.TS,
		Session:    p.SessionID,
		ToolKind:   ToolKindQuestion,
		Title:      oneLine(q.Text(), 200),
		Question:   q,
		toolCallID: p.ToolCallID,
		askedIdle:  s.promptID == "" && !s.selfRun,
	}
	if sub != nil {
		r.Subagent, r.Parent = sub.ID, sub.Spawn
		a.Subagent, a.SubagentID = cmp.Or(sub.Task, "subagent"), sub.ID
		if !sub.Ended() {
			sub.Waiting = a.ID
			s.setAgentStatus(sub, SubagentWaits, e.TS, r)
		}
	}
	a.parent = r.Parent
	r.ToolCallID, r.ToolKind = p.ToolCallID, ToolKindQuestion
	s.Approvals[m.IDKey()] = a
	r.Opened = a
	r.Index = IndexEntry{Method: m.Method, Kind: KindPermission, Summary: a.Title}
	s.setSummary("⏸ "+a.Title, r)
	s.setStatus(NeedsApproval, e.TS, r)
}

// asker names who asks with a request sulky cannot show, for the
// transcript: the MCP server (or "an MCP server"), the harness or the
// agent.
func (s *State) asker(p acp.ElicitationParams) string {
	switch p.From() {
	case acp.QuestionFromMCP:
		return cmp.Or(p.MetaServer(), s.openMCPServer(), "an MCP server")
	case acp.QuestionFromHarness:
		return "the harness"
	}
	return "the agent"
}

// openMCPServer is the MCP server whose tools the open tool calls run,
// when they all run one server's: the adapters forward an MCP server's
// elicitation without its name while the tool call that made the server
// ask is still open (docs/spikes/*.md "MCP servers' elicitations"). ""
// when no MCP call is open or calls of several servers are.
func (s *State) openMCPServer() string {
	server := ""
	for _, t := range s.toolInfo {
		name := t.MCPServer()
		if name == "" {
			continue
		}
		if server != "" && name != server {
			return ""
		}
		server = name
	}
	return server
}

// foldLinkDone folds elicitation/complete: the page of an accepted url
// elicitation is done (a sign-in finished).
func (s *State) foldLinkDone(m *acp.Message, r *Result) {
	r.Index = IndexEntry{Method: m.Method, Kind: KindInfo}
	var p acp.ElicitationCompleteParams
	if json.Unmarshal(m.Params, &p) != nil {
		return
	}
	who, ok := s.links[p.ElicitationID]
	if !ok {
		return
	}
	delete(s.links, p.ElicitationID)
	r.Index = IndexEntry{Method: m.Method, Kind: KindSystem, Summary: who + ": the page is done"}
}

// foldWithdrawn folds $/cancel_request from the agent: a question it no
// longer waits for (Claude's, when its turn is cancelled).
func (s *State) foldWithdrawn(e eventlog.Envelope, m *acp.Message, r *Result) {
	r.Index.Kind = KindInfo
	var p acp.CancelRequestParams
	if json.Unmarshal(m.Params, &p) != nil || len(p.RequestID) == 0 {
		return
	}
	key := acp.IDKey(p.RequestID)
	delete(s.Unanswered, key)
	delete(s.Declines, key)
	a, ok := s.Approvals[key]
	if !ok {
		return
	}
	r.Index = IndexEntry{Method: m.Method, Kind: KindDecision, Summary: DecisionWithdrawn + ": " + a.Title}
	r.Subagent, r.Parent = a.SubagentID, a.parent
	if a.Question != nil {
		r.ToolKind = ToolKindQuestion
	}
	s.closeApproval(key, DecisionWithdrawn, r)
	s.afterDecision(e.TS, r)
}

func (s *State) foldResponse(e eventlog.Envelope, method, key string, m *acp.Message, r *Result) {
	if m.Error != nil {
		r.Index.Kind = KindError
		r.Index.Summary = oneLine(m.Error.Detail(), 200)
	}
	switch method {
	case acp.MethodInitialize:
		var res acp.InitializeResult
		if m.Error == nil && json.Unmarshal(m.Result, &res) == nil && res.AgentInfo != nil {
			s.AdapterName = res.AgentInfo.Name
			s.AdapterVersion = res.AgentInfo.Version
			r.InfoChanged = true
		}
		if m.Error == nil {
			s.PromptCaps = res.AgentCapabilities.Prompt()
		}
		if m.Error != nil {
			s.failWith("initialize: ", m.Error, e.TS, r)
		}
	case acp.MethodSessionNew, acp.MethodSessionLoad, acp.MethodSessionResume, acp.MethodSessionFork:
		if method == acp.MethodSessionLoad || method == acp.MethodSessionResume {
			s.loading = false
		}
		if m.Error != nil && method == acp.MethodSessionResume {
			// The supervisor goes on with session/load, or ends the run
			// and gives the reclaim the error: the session has not failed.
			return
		}
		if m.Error != nil {
			s.failWith(method+": ", m.Error, e.TS, r)
			return
		}
		var res acp.NewSessionResult
		if json.Unmarshal(m.Result, &res) == nil && res.SessionID != "" {
			s.ACPSessionID, s.root = res.SessionID, res.SessionID
			r.InfoChanged = true
		}
		// A fork answer without the list keeps the source's from the
		// forked record (Codex sends none for session/fork).
		if u := acp.UsableModels(res.Models); m.Error == nil && (u != nil || method != acp.MethodSessionFork) {
			s.usable = u
		}
		if len(res.ConfigOptions) > 0 {
			s.setOptions(res.ConfigOptions, r)
			s.OptionsByAgent = false
		}
		s.opened = true
		if s.Status == Starting && !s.promptFollows {
			s.setStatus(AwaitingInput, e.TS, r)
		}
	case acp.MethodSetConfigOption:
		asked, ok := s.pendingSet[key]
		delete(s.pendingSet, key)
		if m.Error != nil {
			return
		}
		if ok {
			s.noteStop(asked, r)
		}
		s.OptionsByAgent = false
		var res acp.SetConfigOptionResult
		if json.Unmarshal(m.Result, &res) == nil && len(res.ConfigOptions) > 0 {
			s.setOptions(res.ConfigOptions, r)
		} else if ok {
			s.setOptionValue(func(o acp.ConfigOption) bool { return o.ID == asked.ConfigID }, asked.Value, r)
		}
	case acp.MethodSessionPrompt:
		var res acp.PromptResult
		_ = json.Unmarshal(m.Result, &res)
		failed := false
		if key == s.promptID {
			s.promptID = ""
			failed, s.sysErr = s.sysErr, false
			if s.compactPrompt && m.Error == nil && res.StopReason == acp.StopEndTurn && !failed && s.CompactedAt < s.TurnStartedAt {
				s.CompactedAt = e.TS
				r.ReportChanged = true
			}
			s.compactPrompt = false
			if !s.selfRun {
				s.endTurn(r)
				if r.Turn != nil && res.Usage != nil {
					r.Turn.Tokens = *res.Usage
				}
			}
		}
		for _, k := range s.approvalKeys() {
			a := s.Approvals[k]
			// A background subagent's request and an async question
			// outlive the turn that started them; a failed or cancelled
			// turn takes everything along.
			outlives := a.Subagent != "" || (a.Question != nil && a.Question.AfterTurn)
			if a.askedIdle || outlives && m.Error == nil && res.StopReason != acp.StopCancelled {
				continue
			}
			s.closeApproval(k, "cancelled", r)
		}
		if m.Error != nil {
			s.failWith("", m.Error, e.TS, r)
			return
		}
		r.Index.Kind = KindTurnEnd
		r.Index.Summary = res.StopReason
		if failed {
			s.failTurn(e.TS, r)
			return
		}
		if len(s.Approvals) > 0 {
			s.setStatus(NeedsApproval, e.TS, r)
			return
		}
		s.setStatus(AwaitingInput, e.TS, r)
	}
}

func (s *State) foldUpdate(e eventlog.Envelope, m *acp.Message, r *Result) {
	var n acp.SessionNotification
	errN := json.Unmarshal(m.Params, &n)
	var u acp.SessionUpdate
	if errU := json.Unmarshal(n.Update, &u); errN == nil && errU == nil {
		r.Frame.setUpdate(u) // before the changes below
	}
	r.Index.Method = u.SessionUpdate
	if (u.SessionUpdate == "tool_call" || u.SessionUpdate == "tool_call_update") && s.rejected[u.ToolCallID] {
		// A call the person rejected did not do its work, however the
		// agent ends it (OpenCode: execute completed).
		if u.Status == acp.ToolCompleted {
			u.Status = acp.ToolFailed
		}
		if u.Status == acp.ToolFailed {
			delete(s.rejected, u.ToolCallID)
		}
	}
	if s.loading && (s.child(n.SessionID) != nil || s.foreign(n.SessionID)) {
		// a subagent's history: none of it is the session's options,
		// context, title or commands (the loaded session is the root)
		r.Index.Kind = KindReplay
		return
	}
	if !s.loading {
		if a := s.fromChild(n.SessionID, e, r); a != nil {
			s.foldChild(e, a, &u, r)
			return
		}
	}
	if server, ok := u.MCPStartup(); ok {
		// Codex starting an MCP server is no step of the agent: not on
		// the trail, not a failed tool, no run of its own (it comes
		// before the first prompt).
		r.Index.Kind = KindInfo
		r.Index.Summary = strings.TrimSpace("mcp server " + server + " startup " + u.Status)
		return
	}
	if g, ok := u.GuardianReview(); ok {
		// Codex's own reviewer deciding on a call where no permission
		// request reaches sulky: no step of the agent (not on the trail,
		// not counted), but a decision once it ended, worded like a
		// person's or a rule's.
		r.Index.Kind = KindInfo
		switch named, known := s.reviews[u.ToolCallID]; {
		case g.Server != "" || g.Tool != "" || g.Command != "":
			if s.reviews == nil {
				s.reviews = map[string]acp.GuardianReview{}
			}
			if len(s.reviews) < 100 {
				s.reviews[u.ToolCallID] = acp.GuardianReview{Server: g.Server, Tool: g.Tool, Command: g.Command}
			}
		case known:
			g.Server, g.Tool, g.Command = named.Server, named.Tool, named.Command
		}
		if g.Done {
			delete(s.reviews, u.ToolCallID)
			decision := acp.PermAllowOnce
			if !g.Approved {
				decision = acp.PermRejectOnce
			}
			title := "a tool call"
			switch {
			case g.Server != "" || g.Tool != "":
				title = strings.Trim(g.Server+": "+g.Tool, ": ")
			case g.Command != "":
				title = "run " + oneLine(g.Command, 200)
			}
			r.Index.Kind, r.Index.Summary = KindDecision, decision+": "+title
			r.Reviewer, r.ReviewerRisk = true, g.Risk
		}
		return
	}
	// Option changes count during session/load too: they are the agent's
	// current settings, not replayed history.
	switch u.SessionUpdate {
	case "config_option_update":
		r.Index.Kind = KindInfo
		if len(u.ConfigOptions) > 0 {
			s.byAgent(r, func() { s.setOptions(u.ConfigOptions, r) })
		}
		return
	case "cursor_update":
		r.Index.Kind = KindInfo
		s.noteCursor(&u)
		return
	case "current_mode_update":
		r.Index.Kind = KindInfo
		r.Index.Summary = "mode → " + u.CurrentModeID
		s.byAgent(r, func() {
			s.setOptionValue(func(o acp.ConfigOption) bool { return o.Category == "mode" }, u.CurrentModeID, r)
		})
		return
	case "available_commands_update":
		r.Index.Kind = KindInfo
		if !slices.Equal(u.AvailableCommands, s.Commands) {
			s.Commands = append([]acp.Command(nil), u.AvailableCommands...)
			r.CommandsChanged = true
		}
		return
	case "session_info_update":
		s.foldSessionInfoUpdate(e, &u, r)
		return
	}
	if rl := u.RateLimit(); rl != nil {
		r.RateLimit = rl
	}
	if u.SessionUpdate == "usage_update" && u.Size > 0 {
		if u.Used != s.ContextUsed || u.Size != s.ContextSize || (u.Cost != nil && (s.Cost == nil || *u.Cost != *s.Cost)) {
			r.ReportChanged = true
		}
		s.ContextUsed, s.ContextSize = u.Used, u.Size
		if u.Cost != nil {
			s.Cost = u.Cost
		}
	}
	if s.loading {
		r.Index.Kind = KindReplay
		r.Index.Summary = oneLine(u.SessionUpdate+": "+cmp.Or(u.ContentText(), u.Title), 200)
		return
	}
	if origin := u.RunOrigin(); origin != "" {
		r.Index.Kind = KindInfo
		r.RunEnded = true
		s.closesRuns = true
		if s.selfRun && s.promptID == "" {
			s.selfRun = false
			s.endTurn(r)
			r.Index.Kind = KindTurnEnd
			r.Index.Summary = "self-started" // origin: task-notification
			if s.Status == Running {
				s.setStatus(AwaitingInput, e.TS, r)
			}
		}
		return
	}
	switch u.SessionUpdate {
	case "subagent_update":
		s.foldSubagentUpdate(e, nil, &u, r)
		return
	case "session_message":
		s.foldSessionMessage(&u, r)
		return
	}
	if mark := acp.Subagent(u.Meta); !mark.IsZero() {
		if a := s.child(mark.Child); a != nil && a.children {
			// OpenCode sends it as opencode/session/child_update too
			r.Index = IndexEntry{Method: u.SessionUpdate, Kind: KindInfo, Summary: "also sent as " + acp.MethodChildUpdate}
			return
		}
		if u.SessionUpdate == "agent_message_chunk" || u.SessionUpdate == "agent_thought_chunk" {
			// a subagent's message without its own session (OpenCode)
			r.Parent = s.parentOf(mark)
			if a := s.agentBySpawn(r.Parent); a != nil {
				s.foldChild(e, a, &u, r)
				return
			}
			r.Index.Kind, r.Index.Summary = KindMessage, oneLine(s.contentText(&u), 200)
			if u.SessionUpdate == "agent_thought_chunk" {
				r.Index.Kind = KindThought
			}
			return
		}
	}
	switch u.SessionUpdate {
	case "agent_message_chunk", "agent_thought_chunk", "tool_call", "plan", "plan_update":
		// New work without a prompt: Claude starts a run itself when a
		// background subagent finishes. The session is busy until the
		// run's closing usage_update (above). Late updates of earlier tool
		// calls (after a cancel) are not new work.
		if s.closesRuns && s.promptID == "" && !s.Ended && s.Status == AwaitingInput {
			s.selfRun = true
			s.msgLine = msgSummary{}
			s.startTurn(e, r)
			s.setStatus(Running, e.TS, r)
		}
	}
	if es, ok := u.StepsEntries(); ok {
		// Antigravity keeps its checklist with a tool: the session's plan,
		// not a tool row (Claude's adapter hides its task tools the same way).
		r.Index.Kind = KindPlan
		if acp.Subagent(u.Meta) == (acp.SubagentMark{}) {
			s.setChecklist(es, "", r)
		}
		return
	}
	switch u.SessionUpdate {
	case "agent_message_chunk":
		s.foldMessageChunk(&u, r)
	case "agent_thought_chunk":
		r.Index.Kind = KindThought
		r.Index.Summary = oneLine(s.contentText(&u), 200)
	case "user_message_chunk":
		r.Index.Kind = KindPrompt
		r.Index.Summary = oneLine(s.contentText(&u), 200)
	case "tool_call":
		s.foldToolCall(&u, r)
	case "tool_call_update":
		s.foldToolCallUpdate(&u, r)
	case "plan", "plan_update", "plan_removed":
		r.Index.Kind = KindPlan
		if acp.Subagent(u.Meta) == (acp.SubagentMark{}) {
			s.foldPlan(&u, e.TS, r)
		}
	default:
		r.Index.Kind = KindInfo
	}
	if u.SessionUpdate == "tool_call" || u.SessionUpdate == "tool_call_update" {
		r.ToolStatus = u.Status
		s.noteCompaction(&u, e.TS, r)
		s.noteToolInfo(&u)
		s.noteSulky(&u, r)
		s.noteTool(&u, r)
		s.notePlanFile(&u, e.TS, r)
		s.foldSubagent(e, &u, nil, r)
	}
}

// foldSessionInfoUpdate folds a session_info_update: Codex errors, system
// errors, compaction and the session title.
func (s *State) foldSessionInfoUpdate(e eventlog.Envelope, u *acp.SessionUpdate, r *Result) {
	r.Index.Kind = KindInfo
	switch st := u.CodexThreadStatus(); {
	case st == "active" && s.afterTurn && s.promptID == "" && !s.selfRun && !s.loading:
		// The answer to an async question started a run of Codex' own.
		s.afterTurn, s.codexRun, s.selfRun = false, true, true
		s.msgLine = msgSummary{}
		s.startTurn(e, r)
		r.Index.Summary = "self-started"
		if len(s.Approvals) == 0 {
			s.setStatus(Running, e.TS, r)
		}
	case st == "idle" && s.codexRun && s.promptID == "":
		s.codexRun, s.selfRun = false, false
		s.endTurn(r)
		if len(s.Approvals) > 0 {
			s.setStatus(NeedsApproval, e.TS, r)
		} else {
			s.setStatus(AwaitingInput, e.TS, r)
		}
	}
	if info, ok := u.CodexError(); ok && s.promptID != "" && !s.loading && acp.CodexLimit(info) {
		s.turnLimit = true
	}
	if u.SystemError() && !s.loading {
		// Codex sends it before the error text and the prompt's
		// answer; should it come after the
		// answer, the turn that just ended is the one that failed.
		if s.promptID != "" {
			s.sysErr = true
		} else if s.Status == AwaitingInput {
			s.failTurn(e.TS, r)
		}
	}
	if _, done := u.Compaction(); done && !s.loading {
		s.CompactedAt = e.TS
		r.ReportChanged = true
	}
	if t := oneLine(u.Title, 200); t != "" && t != s.Title {
		s.Title = t
		r.ReportChanged = true
	}
}

// foldMessageChunk folds an agent_message_chunk: the text of a message
// entry, accumulated into the running summary.
func (s *State) foldMessageChunk(u *acp.SessionUpdate, r *Result) {
	t := s.contentText(u)
	r.Index.Kind = KindMessage
	r.Index.Summary = oneLine(t, 200)
	s.msgLine.write(t)
	if last := s.msgLine.summary(); last != "" {
		s.setSummary(last, r)
	}
}

// foldToolCall folds a tool_call: the start of a tool call entry.
func (s *State) foldToolCall(u *acp.SessionUpdate, r *Result) {
	s.msgLine = msgSummary{}
	r.Index.Kind = KindToolCall
	r.Index.Summary = u.Title
	if u.Title != "" {
		s.setSummary("⚙ "+u.Title, r)
		s.summaryCall = u.ToolCallID
	}
}

// foldToolCallUpdate folds a tool_call_update: the status and title of an
// existing tool call entry.
func (s *State) foldToolCallUpdate(u *acp.SessionUpdate, r *Result) {
	r.Index.Kind = KindToolUpdate
	title := u.Title
	if title == "" && u.Status == acp.ToolFailed {
		// The failure names its call: Claude's last update carries
		// no title. toolInfo still holds the call's latest one
		// (noteToolInfo drops it only below).
		title = s.toolInfo[u.ToolCallID].Title
	}
	r.Index.Summary = strings.TrimSpace(u.Status + " " + title)
	if u.Title != "" && u.ToolCallID != "" && u.ToolCallID == s.summaryCall {
		s.setSummary("⚙ "+u.Title, r)
		s.summaryCall = u.ToolCallID
	}
}

// foldPlan takes a plan update. The legacy plan and a plan_update of type
// items replace the checklist; plan_removed clears it when it names the
// checklist's planId (or none). A markdown plan (Claude's plan mode,
// Codex's plan review) is a document, not a checklist: it leaves the
// checklist alone and is kept as PlanMarkdown.
func (s *State) foldPlan(u *acp.SessionUpdate, ts int64, r *Result) {
	var es []acp.PlanEntry
	id := ""
	switch u.SessionUpdate {
	case "plan":
		if u.Entries == nil {
			return
		}
		es = u.PlanEntries()
	case "plan_update":
		p, ok := u.PlanInfo()
		if ok && p.Type == "markdown" {
			s.setPlanMarkdown(p.Content, p.PlanID, r)
			s.setLastPlan(p.Content, "", ts, 0, r)
			return
		}
		if !ok || (p.Type != "" && p.Type != "items") {
			return
		}
		es, id = u.PlanEntries(), p.PlanID
	case "plan_removed":
		if s.PlanMarkdown != "" && (u.PlanID == "" || u.PlanID == s.planMDID) {
			s.setPlanMarkdown("", "", r)
		}
		if u.PlanID != "" && s.planID != "" && u.PlanID != s.planID {
			return
		}
	}
	s.setChecklist(es, id, r)
}

// setChecklist replaces the checklist with es (nil or empty clears it); id
// is the plan_update's planId, "" for the legacy plan and Antigravity's
// update_steps.
func (s *State) setChecklist(es []acp.PlanEntry, id string, r *Result) {
	if len(es) > 0 && s.PlanMarkdown != "" && s.planMDTurn != s.TurnStartSeq {
		s.setPlanMarkdown("", "", r) // a later turn's checklist
	}
	s.planID = id
	if len(es) == 0 {
		es = nil
	}
	if !slices.Equal(es, s.Plan) {
		s.Plan = es
		r.PlanChanged = true
	}
}

// MaxPlanMarkdown caps a markdown plan (State.PlanMarkdown).
const MaxPlanMarkdown = 64 << 10

// cutBytes caps text at n bytes, at a rune boundary, with "…" where cut.
func cutBytes(text string, n int) string {
	if len(text) <= n {
		return text
	}
	for n > 0 && !utf8.RuneStart(text[n]) {
		n--
	}
	return text[:n] + "…"
}

// setPlanMarkdown keeps (or, empty, clears) the markdown plan.
func (s *State) setPlanMarkdown(text, id string, r *Result) {
	text = cutBytes(text, MaxPlanMarkdown)
	if id != "" || text != s.PlanMarkdown { // the request repeats an update's plan without its id
		s.planMDID = id
	}
	s.planMDTurn = s.TurnStartSeq
	if text != s.PlanMarkdown {
		s.PlanMarkdown = text
		r.PlanChanged = true
	}
}

// isCompactPrompt tells whether a prompt is the agent's /compact, alone
// or with instructions after it (Claude takes "/compact focus on X").
func isCompactPrompt(blocks []acp.BlockRef) bool {
	text := ""
	for _, b := range blocks {
		if b.AgentOnly() {
			continue
		}
		if b.Type != "text" || text != "" {
			return false
		}
		text = strings.TrimSpace(b.Text)
	}
	rest, ok := strings.CutPrefix(text, "/compact")
	return ok && (rest == "" || rest[0] == ' ' || rest[0] == '\n')
}

// noteCompaction records a compaction tool call when it completes.
func (s *State) noteCompaction(u *acp.SessionUpdate, ts int64, r *Result) {
	compact, done := u.Compaction()
	if compact && u.ToolCallID != "" {
		if s.compacts == nil {
			s.compacts = map[string]bool{}
		}
		s.compacts[u.ToolCallID] = true
	}
	if !done && s.compacts[u.ToolCallID] && u.Status == acp.ToolCompleted {
		done = true
	}
	if done {
		s.CompactedAt = ts
		r.ReportChanged = true
	}
}

// foldSubagent links tool calls to the subagent they come from (from: the
// child session they came on, nil for the agent's): a start is remembered
// with its description (it may come with a later update), a subagent's
// own calls carry a mark naming it.
func (s *State) foldSubagent(e eventlog.Envelope, u *acp.SessionUpdate, from *Subagent, r *Result) {
	r.ToolCallID, r.ToolKind = u.ToolCallID, u.Kind
	if u.SessionUpdate == "tool_call_update" {
		r.ToolTitle = u.Title
	}
	spawn, desc := u.SpawnsSubagent()
	old, known := s.spawns[u.ToolCallID]
	if spawn || known && u.SessionUpdate == "tool_call_update" { // an update need not repeat kind and title
		r.Spawn = true
		if !known {
			s.spawnOrder = append(s.spawnOrder, u.ToolCallID)
		}
		if !known || (desc != "" && desc != old) {
			s.spawns[u.ToolCallID] = cmp.Or(desc, old)
			r.Spawned = s.spawns[u.ToolCallID]
		}
		if u.SessionUpdate == "tool_call" {
			r.Index.Kind = KindSubagent
		}
		if from == nil {
			from = s.agentBySpawn(s.parentOf(acp.Subagent(u.Meta))) // Claude: a subagent starts one
		}
		s.noteSpawn(e, u, from, r)
		return
	}
	if from == nil {
		r.Parent = s.parentOf(acp.Subagent(u.Meta))
		from = s.agentBySpawn(r.Parent)
	}
	if from != nil {
		r.Subagent, r.Parent = from.ID, from.Spawn
		s.countAgentTool(from, u, r)
	}
}

// noteRoot takes the agent's own session id from one of sulky's requests
// (a reader that starts inside the log sees no session/new).
func (s *State) noteRoot(params json.RawMessage) {
	var p struct {
		SessionID string `json:"sessionId"`
	}
	if json.Unmarshal(params, &p) == nil && p.SessionID != "" {
		s.root = p.SessionID
	}
}

// parentOf returns the tool call that started the subagent a mark names.
// Claude names it; OpenCode names the subagent's session and description,
// matched against the starts, the latest first.
func (s *State) parentOf(m acp.SubagentMark) string {
	if m.Parent != "" || m.Child == "" {
		return m.Parent
	}
	if p, ok := s.children[m.Child]; ok {
		return p
	}
	for i := len(s.spawnOrder) - 1; i >= 0; i-- {
		id := s.spawnOrder[i]
		if s.spawns[id] == m.Title || len(s.spawnOrder) == 1 {
			s.children[m.Child] = id
			return id
		}
	}
	return ""
}

// approvalDetail is what an approval asks to run or touch: the command,
// path or URL in its rawInput, a plan's heading and length, else the
// rawInput itself.
func approvalDetail(tc acp.ToolCallInfo) string {
	if plan, ok := switchModePlan(tc); ok {
		return planSummary(plan)
	}
	var in map[string]any
	if json.Unmarshal(tc.RawInput, &in) == nil {
		for _, k := range []string{"command", "file_path", "path", "url", "pattern", "CommandLine", "Path", "code"} {
			if v, ok := in[k].(string); ok && v != "" {
				return oneLine(v, 500)
			}
		}
	}
	if len(tc.RawInput) > 0 {
		return oneLine(string(tc.RawInput), 500)
	}
	return ""
}

// mcpArgsDetail is the detail of an MCP tool's approval: its arguments as
// compact JSON, nothing for none ({} or null).
func mcpArgsDetail(args json.RawMessage) string {
	var b bytes.Buffer
	if len(args) == 0 || json.Compact(&b, args) != nil {
		return ""
	}
	if s := b.String(); s != "{}" && s != "null" {
		return oneLine(s, 500)
	}
	return ""
}

// msgSummary is what the session's summary takes from the message the
// agent streams: its last non-blank line, through oneLine. It is folded
// chunk by chunk, because finding the last line in the whole message on
// every chunk made a long message without newlines quadratic. For any
// sequence of writes, summary() equals oneLine(lastLine(<all written>), 200).
type msgSummary struct {
	done string // oneLine of the last complete line that is not blank
	// cur is the open line with each run of spaces written as one ' ',
	// which keeps its oneLine. It stops growing once it holds more than
	// oneLine keeps (full), since later bytes change nothing then.
	cur   []byte
	runes int    // runes in cur
	bad   bool   // cur holds bytes that are no rune on their own
	full  bool   // cur stopped growing
	sum   string // oneLine(cur) once full
}

// msgLineCap bounds the open line when it holds invalid UTF-8, such as a
// rune split across writes, which oneLine over the whole line may decode
// differently. Every rune of cur takes at most 4 bytes and no two spaces
// follow each other, so 1024 bytes hold over 200 non-blank runes: oneLine
// cuts within them, far from the end where the decoding could still
// change. Valid UTF-8 stops at 203 runes: without a leading and a trailing
// space that is still more than the 200 oneLine keeps.
const msgLineCap = 1024

func (m *msgSummary) write(t string) {
	for {
		i := strings.IndexByte(t, '\n')
		if i < 0 {
			m.add(t)
			return
		}
		m.add(t[:i])
		if l := m.line(); l != "" {
			m.done = l
		}
		*m = msgSummary{done: m.done}
		t = t[i+1:]
	}
}

// add appends to the open line. Bytes that are no rune on their own are
// kept as they are, so oneLine over cur still sees a split rune whole.
func (m *msgSummary) add(t string) {
	for !m.full && t != "" {
		r, n := utf8.DecodeRuneInString(t)
		switch {
		case unicode.IsSpace(r):
			if k := len(m.cur); k == 0 || m.cur[k-1] != ' ' {
				m.cur = append(m.cur, ' ')
				m.runes++
			}
		default:
			m.bad = m.bad || r == utf8.RuneError && n == 1
			m.cur = append(m.cur, t[:n]...)
			m.runes++
		}
		t = t[n:]
		if len(m.cur) >= msgLineCap || !m.bad && m.runes > 202 {
			m.full, m.sum = true, oneLine(string(m.cur), 200)
		}
	}
}

// line is the open line through oneLine, "" while it is blank.
func (m *msgSummary) line() string {
	if m.full {
		return m.sum
	}
	return oneLine(string(m.cur), 200)
}

func (m *msgSummary) summary() string {
	if l := m.line(); l != "" {
		return l
	}
	return m.done
}

// oneLine puts s on one line: its words (strings.Fields) joined by single
// spaces, cut to max runes with "…" as the last. It runs for every chunk
// a message streams in, so it reads no further than the cut and copies
// nothing for a text that is one line already.
func oneLine(s string, max int) string {
	if isOneLine(s, max) {
		return s
	}
	var b []byte
	n, gap := 0, false // runes in b; a space is due before the next word
	for i := 0; i < len(s) && n <= max; {
		r, w := rune(s[i]), 1
		if r >= utf8.RuneSelf {
			r, w = utf8.DecodeRuneInString(s[i:])
		}
		if unicode.IsSpace(r) {
			gap = n > 0
			i += w
			continue
		}
		if gap {
			b, n, gap = append(b, ' '), n+1, false
		}
		b, n = append(b, s[i:i+w]...), n+1
		i += w
	}
	if n <= max {
		return string(b)
	}
	// What b holds is more than max runes: the cut, as []rune gives it
	// (a byte that is no rune becomes U+FFFD).
	return string([]rune(string(b))[:max-1]) + "…"
}

// isOneLine reports whether oneLine(s, max) is s: no whitespace but
// single spaces between words, at most max runes.
func isOneLine(s string, max int) bool {
	n, space := 0, true // a space at the start is not one line
	for i := 0; i < len(s); n++ {
		if n == max {
			return false // a rune more than max
		}
		c := s[i]
		if c < utf8.RuneSelf {
			i++
			if c == ' ' {
				if space {
					return false
				}
				space = true
				continue
			}
			if c >= '\t' && c <= '\r' {
				return false
			}
			space = false
			continue
		}
		r, w := utf8.DecodeRuneInString(s[i:])
		if unicode.IsSpace(r) {
			return false
		}
		space = false
		i += w
	}
	return n <= max && (len(s) == 0 || !space)
}
