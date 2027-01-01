package attention

import (
	"bytes"
	"cmp"
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/eventlog"
)

// Entry is one readable line of a session transcript: consecutive message
// chunks are merged, protocol noise is dropped. UIs render this instead of
// raw ACP frames.
//
// A plan entry (Kind plan) is a markdown plan the agent put in front of the
// person: its Text is the whole markdown (capped at MaxPlanMarkdown, not
// MaxEntryText). A turn has at most one: a changed plan of the same turn
// updates its text in place. It shares its Seq with the permission entry of
// the request that carried it (Claude's switch_mode), and comes before it.
type Entry struct {
	Seq  int64  `json:"seq"`
	TS   int64  `json:"ts"`
	Kind string `json:"kind"` // prompt | message | thought | tool_call | tool_failed | subagent | permission | decision | turn_end | error | system
	Text string `json:"text"`
	// ToolCallID is the tool call of a tool_call, tool_failed, subagent or
	// permission entry (for a subagent the harness started without a tool
	// call, the subagent's child session); Parent the tool call id of the
	// subagent entry that started the subagent it comes from (empty: the
	// agent itself), also on a subagent's messages and thoughts where the
	// harness sends them.
	ToolCallID string `json:"tool_call_id,omitempty"`
	Parent     string `json:"parent,omitempty"`
	// Subagent is the subagent the entry comes from (Subagent.id; empty:
	// the agent), Spawns on a subagent entry the subagent it starts, and
	// AgentStatus that subagent's status as it now stands (Subagent.status:
	// a start that completed at once does not mean the subagent is done).
	Subagent    string `json:"subagent,omitempty"`
	Spawns      string `json:"spawns,omitempty"`
	AgentStatus string `json:"agent_status,omitempty"`
	// ToolKind is the tool call's ACP kind: read, edit, delete, move,
	// search, execute, think, fetch, switch_mode or other.
	ToolKind string `json:"tool_kind,omitempty"`
	// Attachments names the files and images sent with a prompt entry.
	Attachments []string `json:"attachments,omitempty"`
	// From is the agent that sent a prompt entry (nil: the person): a
	// planning agent in the workspace that started this one, through
	// sulky's tools start_workspace and send_prompt.
	From *EntryFrom `json:"from,omitempty"`
	// Files are the files a tool call (tool_call, subagent, permission)
	// reads or changes, as the agent names them in its locations and diffs:
	// absolute paths, with a line where given. Later updates of the call
	// add to its entry.
	Files []acp.Location `json:"files,omitempty"`
	// ToolStatus is the last status the agent reported for the tool call
	// of a tool_call or subagent entry: pending, in_progress, completed or
	// failed (empty: it named none).
	ToolStatus string `json:"tool_status,omitempty"`
	// Output is what the tool call of a tool_call or subagent entry put
	// out, as text (ToolOutput): its last MaxOutputLines lines, at most
	// MaxOutputBytes; OutputCut counts the lines cut before it.
	// session.transcript leaves both out unless asked (output).
	Output    string `json:"output,omitempty"`
	OutputCut int    `json:"output_cut,omitempty"`
	// HasOutput says the call put out something (Output or OutputCut),
	// also when session.transcript leaves the output out, so a UI can offer
	// to open it without asking session.tool_output for every call.
	HasOutput bool `json:"has_output,omitempty"`
	// Command is the shell command an execute call ran, whole (every line)
	// and apart from its title: a shell wrapper such as `/bin/zsh -lc` is
	// taken off and Claude's leading `cd <dir> &&` moves into Cwd. Cwd is
	// the folder it ran in where the harness names one other than the
	// workspace root (relative to the root when inside it). ExitCode is its
	// exit status where the harness reports one. StartedTS and EndedTS
	// (unix ms) are when it began to run (after an approval it waited for)
	// and when it completed or failed; a UI derives the duration from them.
	Command   string `json:"command,omitempty"`
	Cwd       string `json:"cwd,omitempty"`
	ExitCode  *int   `json:"exit_code,omitempty"`
	StartedTS int64  `json:"started_ts,omitempty"`
	EndedTS   int64  `json:"ended_ts,omitempty"`
	// Sulky is set on the tool_call entry of a call of sulky's own MCP
	// tools (wait, start_workspace, send_prompt, …): the tool, what the
	// agent passed and the start of the answer, so a UI can word the call
	// ("Started workspace shop/tax-tests"). Calls of other MCP servers
	// carry only their title. Small (texts cut), so always sent.
	Sulky *SulkyCall `json:"sulky,omitempty"`
	// MCP is set on the permission entry of an MCP tool call, and on the
	// decision entry that answers it: the call's "server.tool"
	// (Approval.mcp). The permission entry's Text is then the harness's title
	// and, on the line after it, the call's arguments as compact JSON, so a
	// UI words it as it words the approval; a decision's Text names only the
	// choice and the title.
	MCP string `json:"mcp,omitempty"`
	// Ask is set on the permission entry of a question that is not the
	// agent's own choice: who asks, and whether it is a confirmation or a
	// page to open. The decision entry that closes it carries only its
	// words ("answered: continue"), so a UI pairs them by Approval.
	Ask *EntryAsk `json:"ask,omitempty"`
	// Warning marks the system entry of a run's start warnings (the shim's
	// start_warnings record), one warning per line of its Text.
	Warning bool `json:"warning,omitempty"`
	// Approval is the id (<session>:<seq>) of the request a decision entry
	// answers. DecidedBy (user or policy) and Rule (the deciding rule's
	// name, else its pattern) come from the daemon's approval rows, not
	// from the log: the agent never sees who answered. A decision the
	// harness's own reviewer made (Codex's Guardian Review, no request
	// reached sulky) has no Approval, DecidedBy "reviewer" and as Rule the
	// risk level it named.
	Approval  string `json:"approval,omitempty"`
	DecidedBy string `json:"decided_by,omitempty"`
	Rule      string `json:"rule,omitempty"`
}

// EntryAsk is who asks a question and what it asks for (acp.Question
// From, Server, Confirm and Link): From is mcp or harness, Server the MCP
// server's name where known, Kind confirm or link ("" for a choice) and
// Host the host of a link.
type EntryAsk struct {
	From   string `json:"from,omitempty"`
	Server string `json:"server,omitempty"`
	Kind   string `json:"kind,omitempty"`
	Host   string `json:"host,omitempty"`
}

// Kinds of an EntryAsk.
const (
	AskConfirm = "confirm"
	AskLink    = "link"
)

// askOf is the EntryAsk of a question, nil for an agent's own choice.
func askOf(q *acp.Question) *EntryAsk {
	if q == nil {
		return nil
	}
	a := EntryAsk{}
	if q.From == acp.QuestionFromMCP || q.From == acp.QuestionFromHarness {
		a.From, a.Server = q.From, q.Server
	}
	switch {
	case q.Link != nil:
		a.Kind, a.Host = AskLink, q.Link.Host
	case q.Confirm:
		a.Kind = AskConfirm
	}
	if a == (EntryAsk{}) {
		return nil
	}
	return &a
}

// DecidedByReviewer is Entry.DecidedBy of a decision the harness's own
// reviewer made.
const DecidedByReviewer = "reviewer"

// EntryFrom names the agent that sent a prompt: its session, its
// workspace (project/name) and that workspace's title when it was sent.
// The daemon writes it into the prompt's frame in the log (acp.MetaFrom),
// the agent never sees it.
type EntryFrom struct {
	Session   string `json:"session"`
	Workspace string `json:"workspace"`
	Title     string `json:"title,omitempty"`
}

// Meta returns the _meta of a session/prompt that carries f.
func (f *EntryFrom) Meta() json.RawMessage {
	if f == nil {
		return nil
	}
	b, _ := json.Marshal(map[string]*EntryFrom{acp.MetaFrom: f})
	return b
}

// promptFrom reads the sender from a prompt's _meta (nil: none, or not a
// sender: a session is needed).
func promptFrom(meta json.RawMessage) *EntryFrom {
	if len(meta) == 0 {
		return nil
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(meta, &m) != nil || m[acp.MetaFrom] == nil {
		return nil
	}
	var f EntryFrom
	if json.Unmarshal(m[acp.MetaFrom], &f) != nil || f.Session == "" {
		return nil
	}
	return &f
}

// Turn is one finished turn, or a run the agent started itself: when it
// ended, when it began, what the agent reported after it (context and
// cost, see State) and what it did.
type Turn struct {
	Seq          int64   `json:"seq"`
	TS           int64   `json:"ts"`
	StartedAt    int64   `json:"started_at,omitempty"`
	StartSeq     int64   `json:"start_seq,omitempty"` // the envelope that began it (0 in rows recorded before it was)
	ContextUsed  int64   `json:"context_used,omitempty"`
	ContextSize  int64   `json:"context_size,omitempty"`
	Cost         float64 `json:"cost,omitempty"`
	CostCurrency string  `json:"cost_currency,omitempty"`
	Files        int     `json:"files,omitempty"`
	Tools        int     `json:"tools,omitempty"`
	// Tokens the turn spent, as the prompt's answer reported them (0:
	// none; runs the agent started itself report none). OutputTokens
	// includes the thinking for every harness (acp.TokenUsage.OutputWithThought).
	InputTokens      int64 `json:"input_tokens,omitempty"`
	OutputTokens     int64 `json:"output_tokens,omitempty"`
	CacheReadTokens  int64 `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens int64 `json:"cache_write_tokens,omitempty"`
	ThoughtTokens    int64 `json:"thought_tokens,omitempty"` // of which thinking, as reported (0: not reported)
}

// StateEnded marks in StateChange the end of a harness process.
const StateEnded = "ended"

// StateChange is a session entering a status at an envelope.
type StateChange struct {
	Seq   int64
	TS    int64
	State string
}

// EntryToolFailed is the kind of the entry a failed tool call adds.
const EntryToolFailed = "tool_failed"

// maxEntryFiles caps the files of one entry (a search may touch hundreds).
const maxEntryFiles = 50

// MaxEntryText caps the text of a single entry.
const MaxEntryText = 20000

// MaxOutputLines and MaxOutputBytes cap a tool call's output (Entry.Output):
// the end of it is kept, where a command says how it went.
const (
	MaxOutputLines = 200
	MaxOutputBytes = 16 << 10
)

// TranscriptBuilder folds envelopes into transcript entries.
type TranscriptBuilder struct {
	state   *State
	Entries []Entry
	// LastSeq is the highest envelope seq processed; live updates continue after it.
	LastSeq int64
	// AtRest: after the envelope last added, nothing is half done – a turn
	// (or the agent's own run) ended or the process did, no prompt awaits
	// its answer, no history is being replayed. Entries up to here are
	// whole, so a reader that stops here and starts a new builder after it
	// (the search index) neither splits a message nor takes a replay for
	// new work.
	AtRest bool
	// States are the session's status changes, in order: the fold's own,
	// not the overlays (stalled, handed off) that only the live session
	// knows.
	States []StateChange
	// Turns are the turns that ended, with the context and cost reported
	// up to the next turn's start (agents report after or just before the
	// end). Report is such a report while no turn of this builder has
	// ended yet: it belongs to the turn before the builder's start.
	Turns  []Turn
	Report *Turn
	ended  bool
	spawns map[string]int    // subagent entry by tool call id
	starts map[string][]int  // subagent entries by the subagent they start, when it has another key (a merge)
	kinds  map[string]string // tool kind by tool call id (updates rarely repeat it)
	calls  map[string]int    // tool_call or subagent entry by tool call id
	files  map[string][]acp.Location
	outNL  map[string]bool // the output of a tool call ended in a newline
	// open is the message or thought entry each speaker (a subagent's id,
	// "" for the agent) is still writing, while nothing else of its own
	// came after: running subagents stream in between the agent's chunks
	// (OpenCode wakes the agent while they work), which must not split it.
	open map[string]openText
	// plan is the LastPlan the last plan entry shows (State.LastPlan is a
	// new value whenever the text changes), planEntry that entry's index.
	plan      *LastPlan
	planEntry int
	// mcps is the MCP tool ("server.tool") of each approval request that
	// has one, for the decision entry that answers it.
	mcps map[string]string
	// cmds is what is known of each execute call's command (commands.go).
	cmds *CommandFacts
}

// openText is a speaker's message or thought entry and the messageId its
// chunks carry ("" when the agent names none).
type openText struct {
	entry int
	msgID string
	ws    string // a thought's trailing whitespace, held back from its Text
	text  *growingText
}

func NewTranscript(sessionID string) *TranscriptBuilder {
	return &TranscriptBuilder{state: New(sessionID, 0), spawns: map[string]int{}, starts: map[string][]int{}, kinds: map[string]string{},
		calls: map[string]int{}, files: map[string][]acp.Location{}, outNL: map[string]bool{}, open: map[string]openText{}, mcps: map[string]string{},
		cmds: NewCommandFacts()}
}

// Seed tells a builder that starts inside a process's log (at a point at
// rest) the status there, whether the agent marks the end of its runs, so
// a run the agent starts itself right there counts as a turn too, and the
// agent's own session (acpSession, if known), so a subagent's child
// session that works on there is not taken for the agent.
func (b *TranscriptBuilder) Seed(status string, closesRuns bool, acpSession string) {
	if status != "" {
		b.state.Status = status
	}
	b.state.closesRuns = closesRuns
	if acpSession != "" {
		b.state.root = acpSession
	}
}

// Resume returns what Seed needs, for the builder after this one.
func (b *TranscriptBuilder) Resume() (status string, closesRuns bool, acpSession string) {
	return b.state.Status, b.state.closesRuns, b.state.root
}

// OpenTurn returns the running turn's start and counts so far (the Turn's
// StartSeq, StartedAt, Files and Tools), if one runs.
func (b *TranscriptBuilder) OpenTurn() (Turn, bool) {
	s := b.state
	if s.TurnStartedAt == 0 {
		return Turn{}, false
	}
	return Turn{StartSeq: s.TurnStartSeq, StartedAt: s.TurnStartedAt, Files: s.TurnFiles, Tools: s.TurnTools}, true
}

// OutlineInput returns what Outline reads of the builder as copies the
// caller may use after the builder moved on: the entries that matter to an
// outline (without their files, output and attachments), the finished turns
// and the running one.
func (b *TranscriptBuilder) OutlineInput() (entries []Entry, turns []Turn, open *Turn) {
	for i := range b.Entries {
		e := &b.Entries[i]
		switch e.Kind {
		case KindPrompt, KindMessage, KindError, KindTurnEnd, KindPermission, KindDecision:
			entries = append(entries, Entry{Seq: e.Seq, TS: e.TS, Kind: e.Kind, Text: e.Text, Parent: e.Parent, Subagent: e.Subagent,
				From: e.From, Approval: e.Approval, DecidedBy: e.DecidedBy})
		}
	}
	turns = slices.Clone(b.Turns)
	if t, ok := b.OpenTurn(); ok {
		open = &t
	}
	return entries, turns, open
}

// Subagents returns the session's subagents so far (State.Subagents).
func (b *TranscriptBuilder) Subagents() []Subagent { return b.state.Subagents() }

// SubagentTree returns a subagent and the ids of it and every subagent it
// started (State.SubagentTree).
func (b *TranscriptBuilder) SubagentTree(id string) (Subagent, map[string]bool, bool) {
	return b.state.SubagentTree(id)
}

// Add processes one envelope.
func (b *TranscriptBuilder) Add(e eventlog.Envelope) {
	if e.Seq > b.LastSeq {
		b.LastSeq = e.Seq
	}
	r := b.state.Fold(e)
	f := r.Frame
	cmdCalls := b.cmds.Add(e, r)
	k := r.Index.Kind
	if r.StatusChanged {
		b.States = append(b.States, StateChange{Seq: e.Seq, TS: e.TS, State: b.state.Status})
	}
	if b.state.Ended && !b.ended {
		// the process is gone: whatever status it left is no time spent
		b.States = append(b.States, StateChange{Seq: e.Seq, TS: e.TS, State: StateEnded})
	}
	b.ended = b.state.Ended
	if t := r.Turn; t != nil {
		b.Turns = append(b.Turns, Turn{Seq: e.Seq, TS: e.TS, StartedAt: t.StartedAt, StartSeq: t.StartSeq, Files: t.Files, Tools: t.Tools,
			InputTokens: t.Tokens.InputTokens, OutputTokens: t.Tokens.OutputWithThought(), CacheReadTokens: t.Tokens.CachedReadTokens, CacheWriteTokens: t.Tokens.CachedWriteTokens, ThoughtTokens: t.Tokens.ThoughtTokens})
		b.report(&b.Turns[len(b.Turns)-1])
	} else if r.ReportChanged && b.state.TurnStartedAt == 0 {
		if n := len(b.Turns); n > 0 {
			b.report(&b.Turns[n-1])
		} else {
			b.Report = &Turn{}
			b.report(b.Report)
		}
	}
	// Not Busy, and something just ended. A builder started at an earlier
	// point at rest does not know that the agent marks its runs, so the
	// mark itself counts (with nothing open, the run it ends is over).
	b.AtRest = !b.state.Busy() && b.state.Status != Running &&
		(k == KindTurnEnd || r.RunEnded || r.StatusChanged || b.state.Ended)
	defer b.noteAgents(r)
	defer b.noteOpen(len(b.Entries))
	b.notePlan(e, r)
	switch k {
	case KindMessage, KindThought:
		b.addMessageOrThought(e, k, r)
	case KindPrompt:
		if r.Index.Method != acp.MethodSessionPrompt {
			return // user_message_chunk echo
		}
		b.add(e, k, f.Prompt())
		b.Entries[len(b.Entries)-1].Attachments = r.Attachments
		b.Entries[len(b.Entries)-1].From = r.From
	case KindToolCall:
		b.addToolCall(e, k, r, cmdCalls)
	case KindSubagent:
		b.addSubagent(e, k, r)
	case KindToolUpdate:
		b.addToolUpdate(e, r, cmdCalls)
	case KindPermission:
		b.addPermission(e, k, r)
	case KindDecision:
		b.addDecision(e, k, r, cmdCalls)
	case KindTurnEnd, KindError, KindSystem:
		if r.Index.Summary != "" {
			b.add(e, k, r.Index.Summary)
			if sys, ok := eventlog.ParseSys(e.Frame); ok && e.Dir == eventlog.DirSys && sys.Event == eventlog.SysStartWarnings {
				b.Entries[len(b.Entries)-1].Warning = true
			}
		}
	}
}

// addMessageOrThought adds a message or thought entry, continuing the open
// entry of the same speaker when the chunk belongs to it.
func (b *TranscriptBuilder) addMessageOrThought(e eventlog.Envelope, kind string, r Result) {
	text, msgID := r.Frame.Chunk()
	// The entry right before goes on as ever; one further back only
	// when the chunk names the same message, so two answers in a row
	// with others' work between them stay two.
	o, ok := b.open[r.Subagent]
	if ok && b.Entries[o.entry].Kind == kind && (o.entry == len(b.Entries)-1 || msgID != "" && msgID == o.msgID) {
		last := &b.Entries[o.entry]
		if len(last.Text) < MaxEntryText {
			if kind == KindThought {
				// Trailing whitespace waits beside the entry: the next
				// chunk may need it ("…done.\n\n" then "Next").
				text = o.ws + text
				trimmed := strings.TrimRightFunc(text, unicode.IsSpace)
				o.ws = text[len(trimmed):]
				text = trimmed
			}
			if o.text == nil {
				o.text = &growingText{}
			}
			last.Text = o.text.add(last.Text, text)
			b.open[r.Subagent] = o
		}
		return
	}
	if ok {
		b.closeText(o)
	}
	ws := ""
	if kind == KindThought {
		// Codex starts a thought with a chunk of blank lines: the entry
		// waits for its first real text.
		text = dropBlankLines(text)
		trimmed := strings.TrimRightFunc(text, unicode.IsSpace)
		text, ws = trimmed, text[len(trimmed):]
		if text == "" {
			return
		}
	}
	b.add(e, kind, text)
	b.Entries[len(b.Entries)-1].Subagent, b.Entries[len(b.Entries)-1].Parent = r.Subagent, r.Parent
	b.open[r.Subagent] = openText{entry: len(b.Entries) - 1, msgID: msgID, ws: ws}
}

// addToolCall adds a tool call entry and notes its files and output.
func (b *TranscriptBuilder) addToolCall(e eventlog.Envelope, kind string, r Result, cmdCalls []string) {
	b.noteFiles(r)
	b.calls[r.ToolCallID] = len(b.Entries)
	b.addTool(e, kind, r.Index.Summary, r)
	b.Entries[len(b.Entries)-1].ToolStatus = r.ToolStatus
	b.Entries[len(b.Entries)-1].Sulky = r.Sulky
	b.noteOutput(e, r)
	b.applyCommands(cmdCalls)
}

// addSubagent adds a subagent spawn entry and notes its files and output.
func (b *TranscriptBuilder) addSubagent(e eventlog.Envelope, kind string, r Result) {
	b.noteFiles(r)
	b.spawns[r.ToolCallID] = len(b.Entries)
	b.calls[r.ToolCallID] = len(b.Entries)
	b.addTool(e, kind, cmp.Or(r.Spawned, r.Index.Summary), r)
	b.Entries[len(b.Entries)-1].ToolStatus = r.ToolStatus
	b.Entries[len(b.Entries)-1].Spawns = r.Spawns
	b.noteOutput(e, r)
}

// addToolUpdate updates an existing tool call entry with the status, title
// and output of an update, and adds a failed entry when the call failed.
func (b *TranscriptBuilder) addToolUpdate(e eventlog.Envelope, r Result, cmdCalls []string) {
	if i, ok := b.calls[r.ToolCallID]; ok && r.ToolStatus != "" && i < len(b.Entries) {
		b.Entries[i].ToolStatus = r.ToolStatus
	}
	if i, ok := b.calls[r.ToolCallID]; ok && r.Sulky != nil && i < len(b.Entries) {
		b.Entries[i].Sulky = r.Sulky
	}
	if i, ok := b.calls[r.ToolCallID]; ok && r.ToolTitle != "" && i < len(b.Entries) && b.Entries[i].Kind == KindToolCall {
		// The latest title names the call: Claude opens a Bash call as
		// "Terminal" and names the command only in updates. A
		// subagent's entry keeps its task (Spawned).
		b.Entries[i].Text = cutText(r.ToolTitle)
	}
	b.noteOutput(e, r)
	b.applyCommands(cmdCalls)
	if i, ok := b.spawns[r.ToolCallID]; ok && r.Spawned != "" && i < len(b.Entries) {
		b.Entries[i].Text = r.Spawned // the task's description came later
	}
	if i, ok := b.spawns[r.ToolCallID]; ok && r.Spawns != "" && i < len(b.Entries) && b.Entries[i].Spawns != r.Spawns {
		b.Entries[i].Spawns = r.Spawns // merged into the subagent of its child session
		b.starts[r.Spawns] = append(b.starts[r.Spawns], i)
	}
	if b.noteFiles(r) {
		if i, ok := b.calls[r.ToolCallID]; ok && i < len(b.Entries) {
			b.Entries[i].Files = b.files[r.ToolCallID]
		}
	}
	if strings.HasPrefix(r.Index.Summary, "failed") {
		text := r.Index.Summary
		if i, ok := b.calls[r.ToolCallID]; ok && i < len(b.Entries) && b.Entries[i].Text != "" {
			text = "failed " + b.Entries[i].Text // the call as it now reads
		}
		b.addTool(e, EntryToolFailed, text, r)
	}
}

// addPermission adds a permission request entry and notes its files.
func (b *TranscriptBuilder) addPermission(e eventlog.Envelope, kind string, r Result) {
	b.noteFiles(r)
	b.addTool(e, kind, PermissionText(r.Index.Summary, r.Opened), r)
	if r.Opened != nil {
		b.Entries[len(b.Entries)-1].MCP = r.Opened.MCP
		b.Entries[len(b.Entries)-1].Ask = askOf(r.Opened.Question)
		if r.Opened.MCP != "" {
			b.mcps[r.Opened.ID] = r.Opened.MCP
		}
	}
}

// addDecision adds a decision entry (the agent's or a rule's answer to a
// permission request) and applies the commands it closes.
func (b *TranscriptBuilder) addDecision(e eventlog.Envelope, kind string, r Result, cmdCalls []string) {
	b.applyCommands(cmdCalls)
	if r.Index.Summary != "" {
		b.add(e, kind, r.Index.Summary)
		last := &b.Entries[len(b.Entries)-1]
		last.Subagent, last.Parent = r.Subagent, r.Parent // of the request
		if r.ToolKind == ToolKindQuestion {               // clients word a question's close in its own terms
			last.ToolKind = r.ToolKind
		}
		for id := range r.Closed { // a response closes one request
			last.Approval, last.MCP = id, b.mcps[id]
			delete(b.mcps, id)
		}
		if r.Reviewer {
			last.DecidedBy, last.Rule = DecidedByReviewer, r.ReviewerRisk
		}
	}
}

// notePlan adds the plan entry of a frame that brought a markdown plan with
// other text than the kept one, or, when the turn already has one, puts the
// new text on it. It runs before the frame's own entry: the plan comes
// before the request that asks about it.
func (b *TranscriptBuilder) notePlan(e eventlog.Envelope, r Result) {
	p := b.state.LastPlan
	if !r.PlanChanged || p == nil || p == b.plan {
		return // none, or only its path or the answer to it changed
	}
	prev := b.plan
	b.plan = p
	if prev != nil && prev.Turn == p.Turn && p.Turn != 0 && b.planEntry < len(b.Entries) {
		b.Entries[b.planEntry].Text = p.Markdown
		return
	}
	b.planEntry = len(b.Entries)
	b.Entries = append(b.Entries, Entry{Seq: e.Seq, TS: e.TS, Kind: KindPlan, Text: p.Markdown})
}

// noteOpen closes the open text of each speaker that has an entry other
// than a message or thought from index from on.
func (b *TranscriptBuilder) noteOpen(from int) {
	for i := from; i < len(b.Entries); i++ {
		if e := &b.Entries[i]; e.Kind != KindMessage && e.Kind != KindThought {
			if o, ok := b.open[e.Subagent]; ok {
				b.closeText(o)
				delete(b.open, e.Subagent)
			}
		}
	}
}

// closeText gives the entry of an open text that grew chunk by chunk a
// copy of its own, without the room the growing kept in reserve.
func (b *TranscriptBuilder) closeText(o openText) {
	if o.text != nil && o.entry < len(b.Entries) {
		b.Entries[o.entry].Text = o.text.done(b.Entries[o.entry].Text)
	}
}

// growingText is a text that grows chunk by chunk, as a message streams
// in. Its bytes sit in a strings.Builder, whose String shares them: adding
// a chunk copies the chunk, where cutText(text + chunk) per chunk copies
// the whole text again each time.
type growingText struct{ b *strings.Builder }

// add returns cutText(text + more). text is what add returned last; any
// other text starts the builder over from a copy of it.
func (g *growingText) add(text, more string) string {
	// When text is the builder's own, both share their bytes and the
	// comparison ends at the pointer.
	if g.b == nil || g.b.String() != text {
		g.b = &strings.Builder{}
		g.b.Grow(len(text) + len(more))
		g.b.WriteString(text)
	}
	g.b.WriteString(more)
	return cutText(g.b.String())
}

// done returns text (what add returned last) in a copy of its own when
// the builder holds more room than text needs, and lets the builder go.
func (g *growingText) done(text string) string {
	if g.b == nil {
		return text
	}
	c := g.b.Cap()
	g.b = nil
	if c-len(text) > 1024 && c-len(text) > len(text)/8 {
		return strings.Clone(text)
	}
	return text
}

// noteAgents brings the subagent entries of the subagents that changed up
// to date.
func (b *TranscriptBuilder) noteAgents(r Result) {
	for _, a := range r.Agents {
		if i, ok := b.spawns[a.Spawn]; ok && i < len(b.Entries) {
			b.Entries[i].Spawns, b.Entries[i].AgentStatus = a.ID, a.Status
		}
		for _, i := range b.starts[a.ID] {
			b.Entries[i].AgentStatus = a.Status
		}
	}
}

// report copies the context and cost the agent last reported to t.
func (b *TranscriptBuilder) report(t *Turn) {
	s := b.state
	t.ContextUsed, t.ContextSize = s.ContextUsed, s.ContextSize
	if s.Cost != nil {
		t.Cost, t.CostCurrency = s.Cost.Amount, s.Cost.Currency
	}
}

func (b *TranscriptBuilder) add(e eventlog.Envelope, kind, text string) {
	b.Entries = append(b.Entries, Entry{Seq: e.Seq, TS: e.TS, Kind: kind, Text: cutText(text)})
}

// cutText caps text at MaxEntryText bytes, at a rune boundary.
func cutText(text string) string { return cutBytes(text, MaxEntryText) }

func (b *TranscriptBuilder) addTool(e eventlog.Envelope, kind, text string, r Result) {
	b.add(e, kind, text)
	last := &b.Entries[len(b.Entries)-1]
	last.ToolCallID, last.Parent, last.Subagent = r.ToolCallID, r.Parent, r.Subagent
	if r.ToolKind != "" {
		b.kinds[r.ToolCallID] = r.ToolKind
	}
	last.ToolKind = b.kinds[r.ToolCallID]
	last.Files = b.files[r.ToolCallID]
}

// noteFiles adds the files a tool call frame names to what is known of
// that call, and reports whether something new came. An entry's Files
// share their array with what is known: new files go into a new array.
func (b *TranscriptBuilder) noteFiles(r Result) bool {
	if r.ToolCallID == "" {
		return false
	}
	have := b.files[r.ToolCallID]
	added := false
	var seen map[string]bool
	for _, l := range r.Frame.Files() {
		if len(have) >= maxEntryFiles {
			break
		}
		if seen == nil {
			seen = make(map[string]bool, len(have)+1)
			for _, x := range have {
				seen[x.Path] = true
			}
		}
		if seen[l.Path] {
			continue
		}
		seen[l.Path] = true
		if !added {
			have = slices.Clip(have)
		}
		have, added = append(have, l), true
	}
	if added {
		b.files[r.ToolCallID] = have
	}
	return added
}

// noteOutput takes the output a tool call frame carries into its entry.
func (b *TranscriptBuilder) noteOutput(e eventlog.Envelope, r Result) {
	i, ok := b.calls[r.ToolCallID]
	if !ok || i >= len(b.Entries) {
		return
	}
	text, appendTo, ok := r.Frame.Output()
	if !ok {
		return
	}
	en := &b.Entries[i]
	cut := 0
	if appendTo {
		prev := en.Output
		if b.outNL[r.ToolCallID] { // capOutput took the newline off the end
			prev += "\n"
		}
		text, cut = prev+text, en.OutputCut
	}
	b.outNL[r.ToolCallID] = strings.HasSuffix(text, "\n")
	en.Output, en.OutputCut = capOutput(text)
	en.OutputCut += cut
}

// ToolOutput returns the output text a tool call frame (tool_call or
// tool_call_update) carries, and whether it continues what came before
// instead of replacing it. ACP's content replaces a call's content, so its
// text blocks replace the output; the agent's rawOutput counts when no
// text came (a string, or the output, stdout and stderr fields of an
// object: OpenCode, Codex); Codex' terminal_output (or
// terminal_output_delta) in _meta adds to it. A
// tool_call that has not finished does not count: Claude puts the
// command's description there, not its output (and in an update's
// content, beside rawInput.description). A Markdown fence around
// the whole text (Claude: ```console) is taken off, and so is the line
// Claude's Bash adds at the end ("Shell cwd was reset to …").
func ToolOutput(frame json.RawMessage) (text string, appendTo, ok bool) {
	return NewFrame(frame).Output()
}

// describes: text is only the description in a call's rawInput. Claude
// puts a Bash command's description in an update's content before the
// command has run.
func describes(rawInput json.RawMessage, text string) bool {
	var in struct {
		Description string `json:"description"`
	}
	if len(rawInput) == 0 || json.Unmarshal(rawInput, &in) != nil || in.Description == "" {
		return false
	}
	return strings.TrimSpace(text) == strings.TrimSpace(in.Description)
}

// contentText joins the text of a tool call's content blocks ({type:
// content, content: {type: text}}); ok when there is one.
func contentText(content json.RawMessage) (string, bool) {
	var blocks []struct {
		Type    string           `json:"type"`
		Content acp.ContentBlock `json:"content"`
	}
	if json.Unmarshal(content, &blocks) != nil {
		return "", false
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == "content" && b.Content.Type == "text" {
			parts = append(parts, b.Content.Text)
		}
	}
	return strings.Join(parts, "\n"), len(parts) > 0
}

// rawOutputText reads a rawOutput: a string, or an object's output,
// formatted_output, aggregated_output, stdout and stderr.
func rawOutputText(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 {
		return "", false
	}
	if isJSONString(raw) {
		var str string
		if json.Unmarshal(raw, &str) == nil {
			return str, str != ""
		}
	}
	var o map[string]json.RawMessage
	if json.Unmarshal(raw, &o) != nil {
		return "", false
	}
	field := func(k string) string {
		var v string
		_ = json.Unmarshal(o[k], &v)
		return v
	}
	// in turn: Codex sends the same output under several names
	for _, k := range []string{"output", "formatted_output", "aggregated_output"} {
		if t := field(k); t != "" {
			return t, true
		}
	}
	t := strings.Trim(field("stdout")+"\n"+field("stderr"), "\n")
	return t, t != ""
}

// isJSONString reports whether raw holds a JSON string, as far as its
// first byte tells: only then can it decode into a Go string (null aside,
// which decodes into nothing). A rawOutput can be megabytes long, and a
// decode that fails still reads all of it.
func isJSONString(raw json.RawMessage) bool {
	t := bytes.TrimLeft(raw, " \t\r\n")
	return len(t) > 0 && t[0] == '"'
}

// unfence takes off a Markdown code fence around the whole text: an
// opening line of three or more backticks (or tildes) and a language, a
// closing line of the same fence, no such fence between. Claude fences
// with more backticks when the output holds ``` itself.
func unfence(t string) string {
	s := strings.TrimSpace(t)
	open, body, ok := strings.Cut(s, "\n")
	if !ok || len(open) < 3 || (open[0] != '`' && open[0] != '~') {
		return t
	}
	n := len(open) - len(strings.TrimLeft(open, open[:1]))
	if n < 3 || (open[0] == '`' && strings.Contains(open[n:], "`")) {
		return t
	}
	fence := open[:n]
	body, ok = strings.CutSuffix(body, fence)
	if !ok || (body != "" && !strings.HasSuffix(body, "\n")) || strings.Contains(body, "\n"+fence) || strings.HasPrefix(body, fence) {
		return t
	}
	return strings.TrimRight(body, "\n")
}

// cwdReset starts the line Claude's Bash tool puts after a command that
// left its working directory.
const cwdReset = "Shell cwd was reset to "

// dropCwdReset removes a last line that starts with cwdReset, and the
// line break before it.
func dropCwdReset(t string) string {
	s := strings.TrimRight(t, "\n")
	i := strings.LastIndexByte(s, '\n')
	if !strings.HasPrefix(s[i+1:], cwdReset) {
		return t
	}
	if i < 0 {
		return ""
	}
	return strings.TrimRight(s[:i], "\n")
}

// dropBlankLines removes the lines at the start of s that hold only
// whitespace (all of s when nothing else is there).
func dropBlankLines(s string) string {
	for {
		i := strings.IndexByte(s, '\n')
		if i < 0 {
			if strings.TrimSpace(s) == "" {
				return ""
			}
			return s
		}
		if strings.TrimSpace(s[:i]) != "" {
			return s
		}
		s = s[i+1:]
	}
}

// capOutput keeps the last MaxOutputLines lines of text, at most
// MaxOutputBytes, and counts the lines it cut (a line cut in part
// counts).
func capOutput(text string) (string, int) {
	text = strings.TrimRight(text, "\n")
	cut := 0
	if n := strings.Count(text, "\n") + 1; n > MaxOutputLines {
		i := len(text)
		for range MaxOutputLines {
			i = strings.LastIndexByte(text[:i], '\n')
		}
		cut, text = n-MaxOutputLines, text[i+1:]
	}
	if len(text) > MaxOutputBytes {
		from := len(text) - MaxOutputBytes
		if nl := strings.IndexByte(text[from:], '\n'); nl >= 0 {
			from += nl + 1
		} else {
			for from < len(text) && !utf8.RuneStart(text[from]) {
				from++
			}
		}
		cut += strings.Count(text[:from], "\n")
		if from > 0 && text[from-1] != '\n' {
			cut++ // the line it starts in
		}
		text = text[from:]
	}
	return text, cut
}

// FrameFiles returns the files one tool call frame (tool_call,
// tool_call_update or a permission request) names in its locations and
// diff content; nil for other frames.
func FrameFiles(frame json.RawMessage) []acp.Location {
	return NewFrame(frame).Files()
}

// CallOutput returns the output of a tool call's entry (tool_call or
// subagent, the agent's or a subagent's) as Entry.Output and OutputCut
// hold it; ok false when no entry has that tool call id.
func (b *TranscriptBuilder) CallOutput(toolCallID string) (output string, cut int, ok bool) {
	i, ok := b.calls[toolCallID]
	if !ok || i >= len(b.Entries) {
		return "", 0, false
	}
	return b.Entries[i].Output, b.Entries[i].OutputCut, true
}

// MessageAt returns the text of the agent's message entry (the agent's or
// a subagent's) that starts at seq; ok false when no message starts
// there.
func (b *TranscriptBuilder) MessageAt(seq int64) (text string, ok bool) {
	i := sort.Search(len(b.Entries), func(i int) bool { return b.Entries[i].Seq >= seq })
	for ; i < len(b.Entries) && b.Entries[i].Seq == seq; i++ {
		if b.Entries[i].Kind == KindMessage {
			return b.Entries[i].Text, true
		}
	}
	return "", false
}

// TailBefore returns the last n entries that start before seq (all entries
// for seq <= 0), and whether older ones remain: a page further back.
func (b *TranscriptBuilder) TailBefore(seq int64, n int) ([]Entry, bool) {
	end := len(b.Entries)
	if seq > 0 {
		end = sort.Search(len(b.Entries), func(i int) bool { return b.Entries[i].Seq >= seq })
	}
	start := 0
	if n > 0 && end > n {
		start = end - n
		// A plan entry shares its seq with the request that follows it: a
		// page must not part them, or the next page (before the seq) loses
		// the one left behind.
		for start > 0 && b.Entries[start-1].Seq == b.Entries[start].Seq {
			start--
		}
	}
	return b.Entries[start:end], start > 0
}

// ChunkOf returns a message or thought chunk's text and its messageId.
func ChunkOf(frame json.RawMessage) (text, msgID string) {
	return NewFrame(frame).Chunk()
}

// frameUpdate returns the session update a notification carries: a
// session/update's, or the one OpenCode's child_update wraps.
func frameUpdate(m *acp.Message) (acp.SessionUpdate, bool) {
	var u acp.SessionUpdate
	switch m.Method {
	case acp.MethodSessionUpdate, acp.MethodChildUpdate:
	default:
		return u, false
	}
	var n struct {
		Update json.RawMessage `json:"update"`
	}
	if json.Unmarshal(m.Params, &n) != nil || json.Unmarshal(n.Update, &u) != nil {
		return u, false
	}
	return u, true
}

// TailBeforeFunc is TailBefore over the entries keep takes (all for nil);
// the entries returned are a copy.
func (b *TranscriptBuilder) TailBeforeFunc(seq int64, n int, keep func(*Entry) bool) ([]Entry, bool) {
	if keep == nil {
		es, more := b.TailBefore(seq, n)
		return slices.Clone(es), more
	}
	var out []Entry
	for i := range b.Entries {
		e := &b.Entries[i]
		if seq > 0 && e.Seq >= seq {
			break
		}
		if keep(e) {
			out = append(out, *e)
		}
	}
	start := 0
	if n > 0 && len(out) > n {
		start = len(out) - n
		for start > 0 && out[start-1].Seq == out[start].Seq { // see TailBefore
			start--
		}
	}
	return out[start:], start > 0
}

// PermissionText is the text of a permission entry: the request's summary
// and, on the line after it, what it asks to run (OpenApproval.Detail; an
// MCP call's arguments) unless the summary says it already. The live
// session.event of the request carries the same text.
func PermissionText(summary string, o *OpenApproval) string {
	if o != nil && o.Detail != "" && !strings.Contains(summary, o.Detail) {
		return summary + "\n" + o.Detail
	}
	return summary
}

// applyCommands copies what is known of command calls onto their entries.
func (b *TranscriptBuilder) applyCommands(ids []string) {
	for _, id := range ids {
		info, ok := b.cmds.Info(id)
		i := b.calls[id]
		if !ok || i >= len(b.Entries) || b.Entries[i].Kind != KindToolCall || b.Entries[i].ToolCallID != id {
			continue
		}
		en := &b.Entries[i]
		en.Command, en.Cwd, en.ExitCode, en.StartedTS, en.EndedTS = info.Command, info.Cwd, info.ExitCode, info.StartedTS, info.EndedTS
	}
}
