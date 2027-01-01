package acp

import (
	"cmp"
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// ProtocolVersion is the ACP major version sulky speaks. v2 is in preview
// (2026-11) and not targeted yet.
const ProtocolVersion = 1

// Method names.
const (
	MethodInitialize   = "initialize"
	MethodAuthenticate = "authenticate"
	MethodSessionNew   = "session/new"
	MethodSessionLoad  = "session/load"
	// MethodSessionResume reopens a session without replaying its history
	// (sessionCapabilities.resume; docs/spikes/*.md "Resume").
	MethodSessionResume     = "session/resume"
	MethodSessionPrompt     = "session/prompt"
	MethodSessionCancel     = "session/cancel"
	MethodSessionUpdate     = "session/update"
	MethodSetConfigOption   = "session/set_config_option"
	MethodSetMode           = "session/set_mode"
	MethodRequestPermission = "session/request_permission"
	// MethodSessionFork copies a session (UNSTABLE in ACP; docs/spikes/claude-code.md):
	// whole, or up to a session cursor.
	MethodSessionFork = "session/fork"
	// MethodChildUpdate is OpenCode's notification of a subagent's status
	// and updates, to a client that announces MetaChildSessionUpdates.
	MethodChildUpdate = "opencode/session/child_update"
	// MethodElicitationCreate asks the person for structured input (a
	// form, or a URL to open); sulky answers forms of choices and short
	// fields (ParseForm) and declines the rest.
	MethodElicitationCreate = "elicitation/create"
	// MethodElicitationComplete tells the client that the page of an
	// accepted url elicitation is done (a sign-in finished); Claude's
	// adapter sends it, Codex' does not (docs/spikes/*.md "MCP servers'
	// elicitations").
	MethodElicitationComplete = "elicitation/complete"
	// MethodCancelRequest withdraws a request the sender made before it
	// was answered (an agent's elicitation, when its turn is cancelled).
	MethodCancelRequest = "$/cancel_request"
)

// Implementation identifies a client or agent.
type Implementation struct {
	Name    string `json:"name"`
	Title   string `json:"title,omitempty"`
	Version string `json:"version,omitempty"`
}

type FSCapabilities struct {
	ReadTextFile  bool `json:"readTextFile"`
	WriteTextFile bool `json:"writeTextFile"`
}

type ClientCapabilities struct {
	FS       FSCapabilities `json:"fs"`
	Terminal bool           `json:"terminal"`
	// Plan ({}) asks for plan_update/plan_removed instead of the legacy
	// plan update, with markdown plans of a plan mode (docs/spikes/claude-code.md).
	Plan *struct{} `json:"plan,omitempty"`
	// Session asks for session cursors (cursor_update), the points a
	// session can be forked at.
	Session *ClientSessionCapabilities `json:"session,omitempty"`
	// Subagents ({}) asks Claude's and Codex' adapters for subagents as
	// child sessions (the ACP RFD of native subagent sessions):
	// subagent_update and session_message, the child's own updates and
	// permission requests under its own sessionId (docs/spikes/claude-code.md).
	Subagents *struct{} `json:"subagents,omitempty"`
	// Elicitation.Form ({}) lets the agent ask the person questions with
	// choices as elicitation/create; without it Claude's adapter hides
	// AskUserQuestion and the others ask in plain text (docs/spikes/*.md
	// "Questions with choices").
	Elicitation *ElicitationCapabilities `json:"elicitation,omitempty"`
	// Meta: OpenCode's opencode/child-session-updates (true) asks for every
	// update of a subagent, also after the turn, as an
	// opencode/session/child_update notification (docs/spikes/opencode.md).
	Meta map[string]any `json:"_meta,omitempty"`
}

// ElicitationCapabilities: Form ({}) takes elicitation/create in mode
// form, URL ({}) in mode url: a page for the person to open. Without URL,
// Claude's adapter answers every url request cancel itself and signs in
// no MCP server that needs OAuth (docs/spikes/claude-code.md).
type ElicitationCapabilities struct {
	Form *struct{} `json:"form,omitempty"`
	URL  *struct{} `json:"url,omitempty"`
}

// ElicitationCompleteParams is elicitation/complete: the url elicitation
// whose page is done.
type ElicitationCompleteParams struct {
	ElicitationID string `json:"elicitationId"`
}

// ClientSessionCapabilities: Cursors ({}) asks for cursor_update.
type ClientSessionCapabilities struct {
	Cursors *struct{} `json:"cursors,omitempty"`
}

// MetaChildSessionUpdates is OpenCode's client capability (in _meta) for
// subagent updates as opencode/session/child_update.
const MetaChildSessionUpdates = "opencode/child-session-updates"

// SulkyClientCapabilities is what sulky announces in initialize: plan
// updates, session cursors, subagents as child sessions, questions as
// forms and pages to open. It reads no files and runs no terminals for the agent.
func SulkyClientCapabilities() ClientCapabilities {
	return ClientCapabilities{Plan: &struct{}{}, Session: &ClientSessionCapabilities{Cursors: &struct{}{}},
		Subagents: &struct{}{}, Elicitation: &ElicitationCapabilities{Form: &struct{}{}, URL: &struct{}{}},
		Meta: map[string]any{MetaChildSessionUpdates: true}}
}

type InitializeParams struct {
	ProtocolVersion    int                `json:"protocolVersion"`
	ClientCapabilities ClientCapabilities `json:"clientCapabilities"`
	ClientInfo         *Implementation    `json:"clientInfo,omitempty"`
}

type AgentCapabilities struct {
	LoadSession         bool            `json:"loadSession"`
	PromptCapabilities  json.RawMessage `json:"promptCapabilities,omitempty"`
	MCPCapabilities     json.RawMessage `json:"mcpCapabilities,omitempty"`
	SessionCapabilities json.RawMessage `json:"sessionCapabilities,omitempty"`
}

// PromptCaps is what an agent takes in a prompt besides text.
type PromptCaps struct {
	Image           bool `json:"image,omitempty"`
	EmbeddedContext bool `json:"embeddedContext,omitempty"`
}

// SessionCaps is what agentCapabilities.sessionCapabilities announces.
type SessionCaps struct {
	Fork    bool // session/fork
	Options bool // configOptions in session/fork (and session/new)
	Resume  bool // session/resume: reopen without replaying the history
}

// Session reads agentCapabilities.sessionCapabilities.
func (c AgentCapabilities) Session() SessionCaps {
	var raw map[string]json.RawMessage
	_ = json.Unmarshal(c.SessionCapabilities, &raw)
	present := func(k string) bool { v, ok := raw[k]; return ok && string(v) != "null" && string(v) != "false" }
	return SessionCaps{Fork: present("fork"), Options: present("options"), Resume: present("resume")}
}

// Prompt reads agentCapabilities.promptCapabilities.
func (c AgentCapabilities) Prompt() PromptCaps {
	var p PromptCaps
	_ = json.Unmarshal(c.PromptCapabilities, &p)
	return p
}

type InitializeResult struct {
	ProtocolVersion   int               `json:"protocolVersion"`
	AgentCapabilities AgentCapabilities `json:"agentCapabilities"`
	AgentInfo         *Implementation   `json:"agentInfo,omitempty"`
	AuthMethods       json.RawMessage   `json:"authMethods,omitempty"`
	Meta              json.RawMessage   `json:"_meta,omitempty"`
}

// EnvVariable / HTTPHeader are name/value pairs used by MCP server configs.
type EnvVariable struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type HTTPHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// MCPServer describes an MCP server passed in session/new. Stdio servers have
// no Type; http/sse servers set Type and URL.
type MCPServer struct {
	Type    string        `json:"type,omitempty"`
	Name    string        `json:"name"`
	Command string        `json:"command,omitempty"`
	Args    []string      `json:"args,omitempty"`
	Env     []EnvVariable `json:"env,omitempty"`
	URL     string        `json:"url,omitempty"`
	Headers []HTTPHeader  `json:"headers,omitempty"`
}

// MarshalJSON keeps the required-but-empty arrays present for stdio servers.
func (s MCPServer) MarshalJSON() ([]byte, error) {
	if s.Type == "" {
		args, env := s.Args, s.Env
		if args == nil {
			args = []string{}
		}
		if env == nil {
			env = []EnvVariable{}
		}
		return json.Marshal(struct {
			Name    string        `json:"name"`
			Command string        `json:"command"`
			Args    []string      `json:"args"`
			Env     []EnvVariable `json:"env"`
		}{s.Name, s.Command, args, env})
	}
	h := s.Headers
	if h == nil {
		h = []HTTPHeader{}
	}
	return json.Marshal(struct {
		Type    string       `json:"type"`
		Name    string       `json:"name"`
		URL     string       `json:"url"`
		Headers []HTTPHeader `json:"headers"`
	}{s.Type, s.Name, s.URL, h})
}

type NewSessionParams struct {
	CWD        string      `json:"cwd"`
	MCPServers []MCPServer `json:"mcpServers"`
}

type ConfigOptionValue struct {
	Value       string `json:"value"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
}

// ConfigOption is a session configuration option (model, mode, ...).
type ConfigOption struct {
	ID           string          `json:"id"`
	Name         string          `json:"name,omitempty"`
	Category     string          `json:"category,omitempty"`
	Type         string          `json:"type,omitempty"`
	CurrentValue json.RawMessage `json:"currentValue,omitempty"`
	Options      json.RawMessage `json:"options,omitempty"`
}

type NewSessionResult struct {
	SessionID     string          `json:"sessionId"`
	Modes         json.RawMessage `json:"modes,omitempty"`
	Models        json.RawMessage `json:"models,omitempty"`
	ConfigOptions []ConfigOption  `json:"configOptions,omitempty"`
	Meta          json.RawMessage `json:"_meta,omitempty"`
}

type LoadSessionParams struct {
	SessionID  string      `json:"sessionId"`
	CWD        string      `json:"cwd"`
	MCPServers []MCPServer `json:"mcpServers"`
}

// ResumeSessionParams reopen a session like LoadSessionParams, but the
// agent sends no history first; it answers like session/load.
type ResumeSessionParams struct {
	SessionID  string      `json:"sessionId"`
	CWD        string      `json:"cwd"`
	MCPServers []MCPServer `json:"mcpServers"`
}

type SetConfigOptionParams struct {
	SessionID string `json:"sessionId"`
	ConfigID  string `json:"configId"`
	Value     string `json:"value"`
	// Meta carries sulky's own marks into the log (agents ignore unknown
	// _meta): MetaStop names the stop the change belongs to.
	Meta json.RawMessage `json:"_meta,omitempty"`
}

// MetaStop is the _meta key of a set_config_option request that sets a
// stop: {"sulky/stop": "edits"}. The request is logged like every frame
// sulky sends, so the stop is part of the fold.
const MetaStop = "sulky/stop"

// StopMeta builds the _meta of a request for stop.
func StopMeta(stop string) json.RawMessage {
	b, _ := json.Marshal(map[string]string{MetaStop: stop})
	return b
}

// StopOf returns the stop a request's _meta names ("" for none).
func StopOf(meta json.RawMessage) string {
	var m map[string]json.RawMessage
	if json.Unmarshal(meta, &m) != nil {
		return ""
	}
	var s string
	_ = json.Unmarshal(m[MetaStop], &s)
	return s
}

// ConfigValue is one option value in session/fork's configOptions.
type ConfigValue struct {
	ConfigID string `json:"configId"`
	Value    string `json:"value"`
}

// ForkSessionParams copies session SessionID into a new one in CWD:
// up to CursorID (a cursor_update's id: the point before a prompt), or
// the whole session without one.
type ForkSessionParams struct {
	SessionID     string        `json:"sessionId"`
	CWD           string        `json:"cwd"`
	MCPServers    []MCPServer   `json:"mcpServers"`
	CursorID      string        `json:"cursorId,omitempty"`
	ConfigOptions []ConfigValue `json:"configOptions,omitempty"`
}

// SetConfigOptionResult is the answer to session/set_config_option: the
// complete list, since one option may change others (docs/spikes/claude-code.md).
type SetConfigOptionResult struct {
	ConfigOptions []ConfigOption `json:"configOptions"`
}

// Value returns the option's current value as a string.
func (o ConfigOption) Value() string {
	var s string
	if json.Unmarshal(o.CurrentValue, &s) == nil {
		return s
	}
	return strings.Trim(string(o.CurrentValue), `"`)
}

// Values lists the values a select option offers.
func (o ConfigOption) Values() []ConfigOptionValue {
	var vs []ConfigOptionValue
	_ = json.Unmarshal(o.Options, &vs)
	return vs
}

// UsableModels reads models.availableModels of a session/new, load or
// fork answer: the models the account can use. Codex' adapter puts the
// model from ~/.codex/config.toml into the model option even when the
// account cannot use it; only this older list leaves it out
// (docs/spikes/codex.md, "Model errors"). Ids lose their effort suffix
// ("gpt-6.2-sol[high]" → "gpt-6.2-sol") and come once each, in the
// agent's order; nil without the list.
func UsableModels(models json.RawMessage) []string {
	var m struct {
		AvailableModels []struct {
			ModelID string `json:"modelId"`
		} `json:"availableModels"`
	}
	if len(models) == 0 || json.Unmarshal(models, &m) != nil {
		return nil
	}
	var out []string
	for _, a := range m.AvailableModels {
		if id := BaseModel(a.ModelID); id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// BaseModel drops a bracketed effort suffix from a model id.
func BaseModel(id string) string {
	if i := strings.LastIndex(id, "["); i > 0 && strings.HasSuffix(id, "]") {
		return id[:i]
	}
	return id
}

// Usable tells which of the model option's values the account can use,
// by usable (UsableModels). It is nil – everything counts – when usable
// is empty or names none of the values: then the two lists cannot be
// compared (a harness that names its models differently in them).
func Usable(opt ConfigOption, usable []string) func(model string) bool {
	if len(usable) == 0 {
		return nil
	}
	in := func(model string) bool { return slices.Contains(usable, BaseModel(model)) }
	for _, v := range opt.Values() {
		if in(v.Value) {
			return in
		}
	}
	return nil
}

// OnlyUsable cuts the model option's values to those the account can use
// (Usable). The current value stays, so a session still shows the model
// it is on; groups and every other option are passed on unchanged.
func OnlyUsable(opts []ConfigOption, usable []string) []ConfigOption {
	out, copied := opts, false
	for i, o := range opts {
		if o.Category != "model" {
			continue
		}
		ok := Usable(o, usable)
		if ok == nil {
			continue
		}
		var raw []json.RawMessage
		if json.Unmarshal(o.Options, &raw) != nil {
			continue
		}
		cur, kept := o.Value(), make([]json.RawMessage, 0, len(raw))
		for _, r := range raw {
			var v struct {
				Value *string `json:"value"`
			}
			if json.Unmarshal(r, &v) == nil && v.Value != nil && *v.Value != cur && !ok(*v.Value) {
				continue
			}
			kept = append(kept, r)
		}
		if len(kept) == len(raw) {
			continue
		}
		b, err := json.Marshal(kept)
		if err != nil {
			continue
		}
		if !copied {
			out, copied = append([]ConfigOption(nil), opts...), true
		}
		out[i].Options = b
	}
	return out
}

// ContentBlock is a prompt or message content block. Only text is built by
// sulky; other block types are passed through as raw JSON when received.
// ContentBlock is a piece of a prompt or message: text, an image (base64
// data), an embedded resource (a file's text) or a resource_link (a file
// the agent reads itself).
type ContentBlock struct {
	Type     string            `json:"type"`
	Text     string            `json:"text,omitempty"`
	MimeType string            `json:"mimeType,omitempty"` // image
	Data     string            `json:"data,omitempty"`     // image, base64
	URI      string            `json:"uri,omitempty"`      // image, resource_link
	Name     string            `json:"name,omitempty"`     // resource_link
	Size     int64             `json:"size,omitempty"`     // resource_link
	Resource *EmbeddedResource `json:"resource,omitempty"`
	// Annotations: audience ["assistant"] marks a block sulky adds for the
	// agent only (a line range's description), which transcripts leave out.
	Annotations *Annotations `json:"annotations,omitempty"`
}

// Annotations are ACP's hints on a content block.
type Annotations struct {
	Audience []string `json:"audience,omitempty"` // "user", "assistant"
}

// ForAgent is a text block meant for the agent only.
func ForAgent(text string) ContentBlock {
	return ContentBlock{Type: "text", Text: text, Annotations: &Annotations{Audience: []string{"assistant"}}}
}

func agentOnly(a *Annotations) bool {
	return a != nil && len(a.Audience) == 1 && a.Audience[0] == "assistant"
}

// EmbeddedResource is the text of a file sent inside a prompt.
type EmbeddedResource struct {
	URI      string `json:"uri"`
	MimeType string `json:"mimeType,omitempty"`
	Text     string `json:"text"`
}

// Label names a non-text block for people: the file name, or its type.
func (b ContentBlock) Label() string {
	uri := b.URI
	if b.Resource != nil {
		uri = b.Resource.URI
	}
	return label(b.Type, b.Name, uri)
}

// PromptRef is a prompt's blocks without their payloads (image data,
// embedded text): enough to show the text and name the attachments, and
// cheap to decode from a log full of screenshots.
type PromptRef struct {
	Prompt []BlockRef      `json:"prompt"`
	Meta   json.RawMessage `json:"_meta,omitempty"`
}

type BlockRef struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	URI      string `json:"uri,omitempty"`
	Name     string `json:"name,omitempty"`
	Resource *struct {
		URI string `json:"uri"`
	} `json:"resource,omitempty"`
	Annotations *Annotations `json:"annotations,omitempty"`
}

// AgentOnly is a block sulky added for the agent alone (ForAgent): not
// part of what the person wrote.
func (b BlockRef) AgentOnly() bool { return agentOnly(b.Annotations) }

func (b BlockRef) Label() string {
	uri := b.URI
	if b.Resource != nil {
		uri = b.Resource.URI
	}
	return label(b.Type, b.Name, uri)
}

func label(typ, name, uri string) string {
	if name != "" {
		return name
	}
	// A line range (file://…/main.go#L15-L24) reads main.go:15-24.
	span := ""
	if i := strings.LastIndex(uri, "#L"); i >= 0 {
		from, to, _ := strings.Cut(uri[i+2:], "-L")
		if _, err := strconv.Atoi(from); err == nil {
			span = ":" + from
			if _, err := strconv.Atoi(to); err == nil {
				span += "-" + to
			}
			uri = uri[:i]
		}
	}
	if i := strings.LastIndex(uri, "/"); i >= 0 && i < len(uri)-1 {
		if s, err := url.PathUnescape(uri[i+1:]); err == nil {
			return s + span
		}
		return uri[i+1:] + span
	}
	return typ
}

func TextBlock(s string) ContentBlock { return ContentBlock{Type: "text", Text: s} }

type PromptParams struct {
	SessionID string         `json:"sessionId"`
	Prompt    []ContentBlock `json:"prompt"`
	// Meta carries sulky's own marks into the log: MetaFrom, which
	// LogOnly takes out of what the agent gets.
	Meta json.RawMessage `json:"_meta,omitempty"`
}

// Stop reasons returned by session/prompt.
const (
	StopEndTurn         = "end_turn"
	StopMaxTokens       = "max_tokens"
	StopMaxTurnRequests = "max_turn_requests"
	StopRefusal         = "refusal"
	StopCancelled       = "cancelled"
)

// Tool call statuses (SessionUpdate.Status of tool_call and
// tool_call_update).
const (
	ToolPending    = "pending"
	ToolInProgress = "in_progress"
	ToolCompleted  = "completed"
	ToolFailed     = "failed"
)

type PromptResult struct {
	StopReason string `json:"stopReason"`
	// Usage is what the turn spent (Claude's adapter: this turn only,
	// without runs the agent started itself).
	Usage *TokenUsage `json:"usage,omitempty"`
}

// TokenUsage counts a turn's tokens. Input excludes the cache counters.
// ThoughtTokens are the thinking tokens. Codex and Antigravity count them
// inside OutputTokens (TotalTokens = input + cache + output), OpenCode
// apart from it (TotalTokens also holds them), Claude reports none: see
// OutputWithThought.
type TokenUsage struct {
	InputTokens       int64 `json:"inputTokens"`
	OutputTokens      int64 `json:"outputTokens"`
	ThoughtTokens     int64 `json:"thoughtTokens,omitempty"`
	CachedReadTokens  int64 `json:"cachedReadTokens,omitempty"`
	CachedWriteTokens int64 `json:"cachedWriteTokens,omitempty"`
	TotalTokens       int64 `json:"totalTokens,omitempty"`
}

// OutputWithThought returns the output tokens including the thinking, the
// way Claude counts them. When the agent reports thinking apart (the total
// holds output and thought tokens both) it adds them; when the total is
// missing or does not say so, the output already holds them.
func (u TokenUsage) OutputWithThought() int64 {
	if u.ThoughtTokens > 0 && u.TotalTokens == u.InputTokens+u.CachedReadTokens+u.CachedWriteTokens+u.OutputTokens+u.ThoughtTokens {
		return u.OutputTokens + u.ThoughtTokens
	}
	return u.OutputTokens
}

// RateLimit is a plan window's state as Claude reports it to subscription
// users (usage_update _meta["_claude/rateLimit"], from the SDK's
// rate_limit_event): one window per event.
type RateLimit struct {
	Status        string   `json:"status"`                  // allowed | allowed_warning | rejected
	Window        string   `json:"rateLimitType,omitempty"` // five_hour, seven_day, seven_day_opus, …
	ResetsAt      int64    `json:"resetsAt,omitempty"`      // unix seconds
	Utilization   *float64 `json:"utilization,omitempty"`   // often absent here: see UnifiedWindows
	OverageStatus string   `json:"overageStatus,omitempty"`
	UsingOverage  bool     `json:"isUsingOverage,omitempty"`
	Surpassed     float64  `json:"surpassedThreshold,omitempty"`
	// UnifiedWindows has every window at once (five_hour, seven_day, …),
	// each with its utilization (0–1); the fields above describe one.
	UnifiedWindows map[string]UnifiedWindow `json:"unifiedWindows,omitempty"`
}

// UnifiedWindow is one window in RateLimit.UnifiedWindows.
type UnifiedWindow struct {
	Status      string   `json:"status,omitempty"`
	ResetsAt    int64    `json:"resetsAt,omitempty"`
	Utilization *float64 `json:"utilization,omitempty"`
}

type CancelParams struct {
	SessionID string `json:"sessionId"`
}

// SessionNotification is the params of session/update.
type SessionNotification struct {
	SessionID string          `json:"sessionId"`
	Update    json.RawMessage `json:"update"`
}

// SessionUpdate holds the commonly used fields across update variants.
// The discriminator is SessionUpdate ("agent_message_chunk", "tool_call", ...).
type SessionUpdate struct {
	SessionUpdate string          `json:"sessionUpdate"`
	Content       json.RawMessage `json:"content,omitempty"`
	ToolCallID    string          `json:"toolCallId,omitempty"`
	// Name is the harness's own name of a tool call's tool, outside the
	// schema (see ToolCallInfo.Name): "mcp__sulky__wait", "execute".
	Name     string          `json:"name,omitempty"`
	Title    string          `json:"title,omitempty"`
	Kind     string          `json:"kind,omitempty"`
	Status   string          `json:"status,omitempty"`
	RawInput json.RawMessage `json:"rawInput,omitempty"`
	// RawOutput is what a tool call returned, in the harness's own shape
	// (OpenCode: {output, metadata}; Codex' plan review: a string).
	RawOutput json.RawMessage `json:"rawOutput,omitempty"`
	Locations json.RawMessage `json:"locations,omitempty"`
	Entries   json.RawMessage `json:"entries,omitempty"`
	// plan_update (a client that announces clientCapabilities.plan): the
	// whole plan, {type: items, planId, entries} or {type: markdown,
	// planId, content}; plan_removed names the planId it ends.
	Plan   json.RawMessage `json:"plan,omitempty"`
	PlanID string          `json:"planId,omitempty"`
	// config_option_update: the complete, current list.
	ConfigOptions []ConfigOption `json:"configOptions,omitempty"`
	// current_mode_update: the mode now in effect.
	CurrentModeID string `json:"currentModeId,omitempty"`
	// available_commands_update: the agent's slash commands and skills.
	AvailableCommands []Command `json:"availableCommands,omitempty"`
	// cursor_update: a point before a prompt the session can be forked at.
	CursorID string `json:"cursorId,omitempty"`
	// usage_update: context fill and cost so far.
	Used int64 `json:"used,omitempty"`
	Size int64 `json:"size,omitempty"`
	Cost *Cost `json:"cost,omitempty"`
	// (session_info_update carries the session's title in Title.)
	// subagent_update (a client that announces subagents): the child
	// session it is about, its agent type and its state; the title is its
	// task.
	SessionID   string          `json:"sessionId,omitempty"`
	Description string          `json:"description,omitempty"`
	State       json.RawMessage `json:"state,omitempty"`
	// Capabilities: what the client may do with the subagent now
	// (subagent_update: cancel, null once it ended) or the point
	// (cursor_update: fork).
	Capabilities json.RawMessage `json:"capabilities,omitempty"`
	// session_message: a message between two sessions, the task to a
	// subagent or its report (Content: a list of content blocks).
	MessageID          string          `json:"messageId,omitempty"`
	SenderSessionID    string          `json:"senderSessionId,omitempty"`
	RecipientSessionID string          `json:"recipientSessionId,omitempty"`
	Meta               json.RawMessage `json:"_meta,omitempty"`
}

// PlanEntry is one step of a plan update ({"sessionUpdate": "plan",
// "entries": [...]}): every update carries the whole plan.
type PlanEntry struct {
	Content  string `json:"content"`
	Priority string `json:"priority,omitempty"` // high | medium | low
	Status   string `json:"status,omitempty"`   // pending | in_progress | completed
}

// Ended tells whether the tool call this update reports has ended, done
// or failed.
func (u *SessionUpdate) Ended() bool {
	return u.Status == ToolCompleted || u.Status == ToolFailed
}

// PlanEntries returns the steps of a plan update: the legacy plan's
// entries, or those of a plan_update of type items.
func (u *SessionUpdate) PlanEntries() []PlanEntry {
	raw := u.Entries
	if raw == nil && u.Plan != nil {
		var p struct {
			Entries json.RawMessage `json:"entries"`
		}
		_ = json.Unmarshal(u.Plan, &p)
		raw = p.Entries
	}
	var es []PlanEntry
	if json.Unmarshal(raw, &es) != nil {
		return nil
	}
	return es
}

// AntigravityStepsToolName is the tool Antigravity keeps its checklist
// with. It sends no plan update; each call carries the whole list.
const AntigravityStepsToolName = "update_steps"

// StepsEntries returns the checklist of an Antigravity update_steps tool
// call or update, rawInput {steps: [{title, status}]} with the statuses
// pending, in_progress and done (docs/spikes/antigravity.md). ok is false
// for any other frame, so the call stays an ordinary tool call.
func (u *SessionUpdate) StepsEntries() (es []PlanEntry, ok bool) {
	if u.Name != AntigravityStepsToolName || (u.SessionUpdate != "tool_call" && u.SessionUpdate != "tool_call_update") {
		return nil, false
	}
	var in struct {
		Steps *[]struct {
			Title  string `json:"title"`
			Status string `json:"status"`
		} `json:"steps"`
	}
	if json.Unmarshal(u.RawInput, &in) != nil || in.Steps == nil {
		return nil, false
	}
	for _, st := range *in.Steps {
		status := st.Status
		if status == "done" {
			status = "completed"
		}
		es = append(es, PlanEntry{Content: st.Title, Status: status})
	}
	return es, true
}

// PlanUpdate describes a plan_update's plan: its id, type (items or
// markdown) and, for markdown, the text.
type PlanUpdate struct {
	PlanID  string `json:"planId"`
	Type    string `json:"type"`
	Content string `json:"content,omitempty"`
}

// PlanInfo reads a plan_update's plan (ok false for other updates).
func (u *SessionUpdate) PlanInfo() (PlanUpdate, bool) {
	var p PlanUpdate
	if u.Plan == nil || json.Unmarshal(u.Plan, &p) != nil {
		return p, false
	}
	return p, true
}

// Command is a slash command or skill the agent offers (sent as prompt
// text "/name …").
type Command struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Hint        string `json:"hint,omitempty"` // what to type after the name
}

// UnmarshalJSON takes ACP's {name, description, input: {hint}}.
func (c *Command) UnmarshalJSON(b []byte) error {
	var raw struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Hint        string `json:"hint"`
		Input       *struct {
			Hint string `json:"hint"`
		} `json:"input"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	c.Name, c.Description, c.Hint = raw.Name, raw.Description, raw.Hint
	if raw.Input != nil && c.Hint == "" {
		c.Hint = raw.Input.Hint
	}
	return nil
}

// Cost is what the session cost so far, as the agent reports it.
type Cost struct {
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency"`
}

// ContentText returns the text of a single text content block, if any.
func (u *SessionUpdate) ContentText() string {
	var b ContentBlock
	if err := json.Unmarshal(u.Content, &b); err == nil && b.Type == "text" {
		return b.Text
	}
	return ""
}

// Permission option kinds.
const (
	PermAllowOnce    = "allow_once"
	PermAllowAlways  = "allow_always"
	PermRejectOnce   = "reject_once"
	PermRejectAlways = "reject_always"
)

type PermissionOption struct {
	OptionID string `json:"optionId"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
}

// Location is a file a tool call reads or changes (ACP
// ToolCallLocation); the path is absolute, the line 0 when not given.
type Location struct {
	Path string `json:"path"`
	Line int    `json:"line,omitempty"`
}

// ToolLocations collects the files of a tool call: its locations and the
// paths of its diff content, each path once (the first line given wins).
func ToolLocations(content, locations json.RawMessage) []Location {
	var out []Location
	seen := map[string]bool{}
	add := func(l Location) {
		if l.Path == "" || seen[l.Path] {
			return
		}
		seen[l.Path] = true
		out = append(out, l)
	}
	var locs []Location
	if json.Unmarshal(locations, &locs) == nil {
		for _, l := range locs {
			add(Location{Path: l.Path, Line: max(l.Line, 0)})
		}
	}
	var blocks []struct {
		Type string `json:"type"`
		Path string `json:"path"`
	}
	if json.Unmarshal(content, &blocks) == nil {
		for _, b := range blocks {
			if b.Type == "diff" {
				add(Location{Path: b.Path})
			}
		}
	}
	return out
}

// ToolCallInfo is the subset of a tool call shown in permission requests.
type ToolCallInfo struct {
	ToolCallID string `json:"toolCallId"`
	// Name is the harness's own name of the tool, outside the schema:
	// Claude's adapter and OpenCode send it ("mcp__sulky__commit",
	// "sulky_commit"); Codex does not.
	Name      string          `json:"name,omitempty"`
	Title     string          `json:"title,omitempty"`
	Kind      string          `json:"kind,omitempty"`
	Status    string          `json:"status,omitempty"`
	RawInput  json.RawMessage `json:"rawInput,omitempty"`
	Content   json.RawMessage `json:"content,omitempty"`
	Locations json.RawMessage `json:"locations,omitempty"`
	Meta      json.RawMessage `json:"_meta,omitempty"`
}

type RequestPermissionParams struct {
	SessionID string             `json:"sessionId"`
	ToolCall  ToolCallInfo       `json:"toolCall"`
	Options   []PermissionOption `json:"options"`
}

type PermissionOutcome struct {
	Outcome  string `json:"outcome"` // "selected" | "cancelled"
	OptionID string `json:"optionId,omitempty"`
}

type RequestPermissionResult struct {
	Outcome PermissionOutcome `json:"outcome"`
}

// Selected / Cancelled build permission responses.
func Selected(optionID string) RequestPermissionResult {
	return RequestPermissionResult{Outcome: PermissionOutcome{Outcome: "selected", OptionID: optionID}}
}

func Cancelled() RequestPermissionResult {
	return RequestPermissionResult{Outcome: PermissionOutcome{Outcome: "cancelled"}}
}

// PickOption chooses the option matching a decision. decision is one of the
// Perm* kinds or "reject" (matches reject_once, then reject_always) /
// "allow" (allow_once, then allow_always). Returns "" if nothing fits.
func PickOption(opts []PermissionOption, decision string) string {
	var prefs []string
	switch decision {
	case "allow":
		prefs = []string{PermAllowOnce, PermAllowAlways}
	case "reject", "deny":
		prefs = []string{PermRejectOnce, PermRejectAlways}
	default:
		prefs = []string{decision}
	}
	for _, k := range prefs {
		for _, o := range opts {
			if o.Kind == k {
				return o.OptionID
			}
		}
	}
	return ""
}

// ToolName is the harness's name of the tool a permission request asks
// for: the tool call's name, else Claude's _meta.claudeCode.toolName
// (sent with an MCP tool's request); "" when the harness names none.
func (tc ToolCallInfo) ToolName() string {
	if tc.Name != "" {
		return tc.Name
	}
	var m struct {
		Claude struct {
			ToolName string `json:"toolName"`
		} `json:"claudeCode"`
	}
	if len(tc.Meta) > 0 && json.Unmarshal(tc.Meta, &m) == nil {
		return m.Claude.ToolName
	}
	return ""
}

// AntigravityMCPToolName is the name Antigravity gives every MCP tool call.
const AntigravityMCPToolName = "call_mcp_tool"

// MCPTool returns the MCP server and tool of a tool call, and the call's
// arguments (nil if none), where the harness says both apart:
//   - Claude: a permission request's _meta.claudeCode.mcpServer.name and
//     name (or toolName) mcp__<server>__<tool>, rawInput the arguments
//     (docs/spikes/claude-code.md). Its tool_call frames name no server,
//     and a name alone cannot be split when a server's name holds "__".
//   - Codex: _meta.is_mcp_tool_call, rawInput {server, tool, arguments}.
//     Its permission request names neither; the fold takes both from the
//     tool call before it (docs/spikes/codex.md).
//   - Antigravity: name call_mcp_tool, rawInput {ServerName, ToolName,
//     Arguments} (docs/spikes/antigravity.md).
func (tc ToolCallInfo) MCPTool() (server, tool string, args json.RawMessage, ok bool) {
	if server, tool, ok := tc.claudeMCPTool(); ok {
		return server, tool, tc.RawInput, true
	}
	if tc.Name == AntigravityMCPToolName {
		var in struct {
			Server    string          `json:"ServerName"`
			Tool      string          `json:"ToolName"`
			Arguments json.RawMessage `json:"Arguments"`
		}
		if json.Unmarshal(tc.RawInput, &in) != nil || in.Server == "" || in.Tool == "" {
			return "", "", nil, false
		}
		return in.Server, in.Tool, in.Arguments, true
	}
	var m struct {
		MCP bool `json:"is_mcp_tool_call"`
	}
	if len(tc.Meta) == 0 || json.Unmarshal(tc.Meta, &m) != nil || !m.MCP {
		return "", "", nil, false
	}
	var in struct {
		Server    string          `json:"server"`
		Tool      string          `json:"tool"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if json.Unmarshal(tc.RawInput, &in) != nil || in.Server == "" || in.Tool == "" {
		return "", "", nil, false
	}
	return in.Server, in.Tool, in.Arguments, true
}

// claudeMCPTool reads Claude's MCP permission request: the server from
// _meta.claudeCode.mcpServer.name, the tool from what follows
// mcp__<server>__ in the tool's name.
func (tc ToolCallInfo) claudeMCPTool() (server, tool string, ok bool) {
	var m struct {
		Claude struct {
			MCPServer struct {
				Name string `json:"name"`
			} `json:"mcpServer"`
		} `json:"claudeCode"`
	}
	if len(tc.Meta) == 0 || json.Unmarshal(tc.Meta, &m) != nil || m.Claude.MCPServer.Name == "" {
		return "", "", false
	}
	server = m.Claude.MCPServer.Name
	tool, ok = strings.CutPrefix(tc.ToolName(), "mcp__"+MCPNamePart(server)+"__")
	if !ok || tool == "" {
		return "", "", false
	}
	return server, tool, true
}

// MCPServer returns the MCP server an open tool call runs a tool of, as
// MCPTool does, and also for Claude's tool_call frames, which name no
// server: their title "<server>: <tool>" does, checked against the name
// mcp__<server>__<tool> (docs/spikes/claude-code.md "MCP servers'
// elicitations"). "" when the call is no MCP tool's or says no server.
func (tc ToolCallInfo) MCPServer() string {
	if server, _, _, ok := tc.MCPTool(); ok {
		return server
	}
	name, ok := strings.CutPrefix(tc.ToolName(), "mcp__")
	if !ok {
		return ""
	}
	server, tool, ok := strings.Cut(tc.Title, ": ")
	if !ok || server == "" || tool == "" || name != MCPNamePart(server)+"__"+tool {
		return ""
	}
	return server
}

// MCPQuestion reads Codex' permission request for an MCP server's
// elicitation it does not send as elicitation/create (a message-only
// form, or a page to open for a client without elicitation.url): rawInput
// {serverName, description} (docs/spikes/codex.md "MCP servers'
// elicitations").
func (tc ToolCallInfo) MCPQuestion() (server, message string, ok bool) {
	var in struct {
		Server  string `json:"serverName"`
		Message string `json:"description"`
	}
	if json.Unmarshal(tc.RawInput, &in) != nil || in.Server == "" || in.Message == "" {
		return "", "", false
	}
	return in.Server, in.Message, true
}

// MCPNamePart is a server's or tool's name as the harnesses put it into a
// tool name: Claude's adapter and OpenCode replace every character outside
// A-Z, a-z, 0-9, _ and - with _.
func MCPNamePart(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '_' || r == '-' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			return r
		}
		return '_'
	}, s)
}

// ---- subagents and self-started runs (harness specific, in _meta) ----

// SubagentMark is how a tool call or permission request says it comes from
// a subagent. Claude names the tool call that started the subagent
// (_meta.claudeCode.parentToolUseId); OpenCode names the subagent's own
// session and its title, which is the description it was started with
// (_meta["opencode/child-session"]).
type SubagentMark struct {
	Parent string // tool call id of the start (Claude)
	Child  string // the subagent's session id (OpenCode)
	Title  string // the subagent's description (OpenCode)
}

func (m SubagentMark) IsZero() bool { return m.Parent == "" && m.Child == "" }

// Subagent reads the subagent mark from a _meta object.
func Subagent(meta json.RawMessage) SubagentMark {
	if len(meta) == 0 {
		return SubagentMark{}
	}
	var m struct {
		Claude struct {
			ParentToolUseID string `json:"parentToolUseId"`
		} `json:"claudeCode"`
		OpenCode struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"opencode/child-session"`
	}
	if json.Unmarshal(meta, &m) != nil {
		return SubagentMark{}
	}
	return SubagentMark{Parent: m.Claude.ParentToolUseID, Child: m.OpenCode.ID, Title: m.OpenCode.Title}
}

// SpawnsSubagent recognizes Claude’s Agent or Task tool and OpenCode’s subagent
// tool. The description in rawInput may arrive in a later update.
func (u *SessionUpdate) SpawnsSubagent() (bool, string) {
	var meta struct {
		Claude struct {
			ToolName string `json:"toolName"`
		} `json:"claudeCode"`
	}
	_ = json.Unmarshal(u.Meta, &meta)
	var in struct {
		Description string `json:"description"`
		Prompt      string `json:"prompt"`
	}
	_ = json.Unmarshal(u.RawInput, &in)
	spawn := meta.Claude.ToolName == "Agent" || meta.Claude.ToolName == "Task" ||
		(u.Kind == "think" && u.Title == "subagent")
	return spawn, in.Description
}

// Compaction tells whether an update reports a compaction of the
// context, and whether it has finished. Claude's adapter, for a client
// without the session.compaction capability, runs it as a tool call
// ("Compact conversation", _meta.claudeCode.toolName "compact"); Codex
// (codex-acp 2.13.0) runs the same title as a think tool call without
// _meta, its completing update naming only the id; OpenCode sends
// session_info_update with _meta["opencode/compaction"].status started
// and completed (docs/spikes).
func (u *SessionUpdate) Compaction() (compact, done bool) {
	if u.SessionUpdate == "tool_call" && u.Kind == "think" && u.Title == "Compact conversation" {
		return true, u.Status == ToolCompleted
	}
	if len(u.Meta) == 0 {
		return false, false
	}
	var m struct {
		Claude struct {
			ToolName string `json:"toolName"`
		} `json:"claudeCode"`
		OpenCode *struct {
			Status string `json:"status"`
		} `json:"opencode/compaction"`
	}
	if json.Unmarshal(u.Meta, &m) != nil {
		return false, false
	}
	if u.SessionUpdate == "session_info_update" && m.OpenCode != nil {
		return true, m.OpenCode.Status == "completed"
	}
	if (u.SessionUpdate == "tool_call" || u.SessionUpdate == "tool_call_update") && m.Claude.ToolName == "compact" {
		return true, u.Status == ToolCompleted
	}
	return false, false
}

// CodexThreadStatus is the type of Codex' _meta.codex.threadStatus in a
// session_info_update ("active", "idle", "systemError"; empty: none).
// Codex frames a run of its own with active … idle, such as the one an
// answer to an async question starts after the turn (docs/spikes/codex.md).
func (u *SessionUpdate) CodexThreadStatus() string {
	if u.SessionUpdate != "session_info_update" {
		return ""
	}
	var m struct {
		Codex struct {
			ThreadStatus struct {
				Type string `json:"type"`
			} `json:"threadStatus"`
		} `json:"codex"`
	}
	_ = json.Unmarshal(u.Meta, &m)
	return m.Codex.ThreadStatus.Type
}

// SystemError tells whether an update reports that the agent's turn
// failed although the prompt will end normally. Codex reports a model
// the account cannot use (and other failures of its own) this way:
// session_info_update with _meta.codex.threadStatus.type "systemError",
// then the error as agent text and stopReason end_turn
// (docs/spikes/codex.md).
func (u *SessionUpdate) SystemError() bool {
	if u.SessionUpdate != "session_info_update" || len(u.Meta) == 0 {
		return false
	}
	var m struct {
		Codex struct {
			ThreadStatus struct {
				Type string `json:"type"`
			} `json:"threadStatus"`
		} `json:"codex"`
	}
	return json.Unmarshal(u.Meta, &m) == nil && m.Codex.ThreadStatus.Type == "systemError"
}

// MCPStartup tells whether a tool call frame is Codex's report on
// starting an MCP server, not a tool the agent called, and names the
// server: toolCallId mcp_startup.<server>.<uuid>, title
// mcp__<server>__startup. It fails when the server was not started
// because Codex' own config has one of the same name
// (docs/spikes/codex.md).
func (u *SessionUpdate) MCPStartup() (server string, ok bool) {
	if u.SessionUpdate != "tool_call" && u.SessionUpdate != "tool_call_update" {
		return "", false
	}
	rest, ok := strings.CutPrefix(u.ToolCallID, "mcp_startup.")
	if !ok {
		return "", false
	}
	if i := strings.LastIndexByte(rest, '.'); i >= 0 {
		rest = rest[:i]
	}
	return rest, true
}

// GuardianReview is Codex's own reviewer deciding on a call (an MCP tool
// under its default agent mode) where no permission request reaches the
// client (docs/spikes/codex.md): a tool call
// guardian_assessment:<id>, kind think, titled "Guardian Review", with
// rawInput.action {type, server, toolName} (a shell command: {type
// "command", source, command}), ending completed with "Status: Approved
// … Risk: low …" and rawOutput.decisionSource "agent".
type GuardianReview struct {
	// Server and Tool name the call reviewed (empty when the action
	// names none).
	Server, Tool string
	// Command is the shell command reviewed (action type "command"),
	// without the shell Codex wraps it in (UnwrapShell).
	Command string
	// Done: the review ended; Approved: it let the call run (a failed
	// review, or one whose status says denied or rejected, did not).
	Done, Approved bool
	// Risk is the reviewer's risk level ("low"), when it names one.
	Risk string
}

// GuardianReview reads a frame of Codex's reviewer; ok false for any
// other update.
func (u *SessionUpdate) GuardianReview() (GuardianReview, bool) {
	if u.SessionUpdate != "tool_call" && u.SessionUpdate != "tool_call_update" {
		return GuardianReview{}, false
	}
	if !strings.HasPrefix(u.ToolCallID, "guardian_assessment:") {
		return GuardianReview{}, false
	}
	var g GuardianReview
	var in struct {
		Action struct {
			Type     string          `json:"type"`
			Server   string          `json:"server"`
			ToolName string          `json:"toolName"`
			Tool     string          `json:"tool"`
			Command  json.RawMessage `json:"command"`
		} `json:"action"`
	}
	if json.Unmarshal(u.RawInput, &in) == nil {
		g.Server, g.Tool = in.Action.Server, cmp.Or(in.Action.ToolName, in.Action.Tool)
		if in.Action.Type == "command" {
			_, script := commandOf(in.Action.Command)
			g.Command = strings.TrimSpace(script)
		}
	}
	g.Done = u.Ended()
	if !g.Done {
		return g, true
	}
	text := strings.ToLower(string(u.Content) + "\n" + string(u.RawOutput))
	status := ""
	if i := strings.Index(text, "status:"); i >= 0 {
		status = strings.TrimSpace(text[i+len("status:"):])
	}
	var out struct {
		Status   string `json:"status"`
		Decision string `json:"decision"`
		Outcome  string `json:"outcome"`
		Risk     string `json:"risk"`
	}
	if json.Unmarshal(u.RawOutput, &out) == nil {
		status = cmp.Or(strings.ToLower(cmp.Or(out.Decision, out.Outcome, out.Status)), status)
		g.Risk = strings.ToLower(out.Risk)
	}
	denied := false
	for _, w := range []string{"denied", "deny", "rejected", "reject", "declined", "blocked"} {
		denied = denied || strings.HasPrefix(status, w)
	}
	g.Approved = u.Status == ToolCompleted && !denied
	if g.Risk == "" {
		if i := strings.Index(text, "risk:"); i >= 0 {
			w := strings.FieldsFunc(text[i+len("risk:"):], func(r rune) bool { return !unicode.IsLetter(r) })
			if len(w) > 0 {
				g.Risk = w[0]
			}
		}
	}
	return g, true
}

// CommandOf reads the shell command a tool call's rawInput names: Claude's,
// Codex' and OpenCode's `command` (Codex' also as an argv array, and
// wrapped in a shell: `/bin/zsh -lc "<script>"`), Antigravity's
// `CommandLine`. raw is the command as the harness gave it, an argv array
// joined into one line a shell reads back as the same words; script is
// what runs (UnwrapShell of raw): the script inside a shell wrapper, raw
// itself when there is none. Both are empty when rawInput names no
// command. Policies, the command facts and the Guardian Review all read a
// command through it, so a rule and what a person sees agree on it.
func CommandOf(rawInput json.RawMessage) (raw, script string) {
	var in struct {
		Command     json.RawMessage `json:"command"`
		CommandLine string          `json:"CommandLine"`
	}
	if len(rawInput) == 0 || json.Unmarshal(rawInput, &in) != nil {
		return "", ""
	}
	if in.CommandLine != "" {
		return in.CommandLine, UnwrapShell(in.CommandLine)
	}
	return commandOf(in.Command)
}

// commandOf is CommandOf for one command value: a string or an argv array.
func commandOf(v json.RawMessage) (raw, script string) {
	var str string
	if json.Unmarshal(v, &str) == nil {
		return str, UnwrapShell(str)
	}
	var argv []string
	if json.Unmarshal(v, &argv) != nil || len(argv) == 0 {
		return "", ""
	}
	quoted := make([]string, len(argv))
	for i, a := range argv {
		quoted[i] = quoteWord(a)
	}
	raw = strings.Join(quoted, " ")
	if len(argv) == 3 && isShell(argv[0]) && isCommandFlag(argv[1]) {
		return raw, argv[2]
	}
	return raw, raw
}

// quoteWord quotes an argv word so that a shell reads it back as one word.
func quoteWord(a string) string {
	plain := a != "" && !strings.ContainsFunc(a, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./=:,@%+", r))
	})
	if plain {
		return a
	}
	return "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
}

// UnwrapShell returns the command a shell invocation runs: Codex reports
// a command as `/bin/zsh -lc "…"` (bash, sh; any flags before the one
// with c). The outer shell and one level of quotes come off, so a person
// reads what the agent wrote. Anything else comes back as it is.
//
// An allow rule sees only the script, so everything outside it must be
// unable to run anything of its own: the shell and every flag before the
// script are plain words (no `$(…)`, `;`, quotes), and the script is the
// only word left.
func UnwrapShell(cmd string) string {
	s := strings.TrimSpace(cmd)
	shell, rest, ok := strings.Cut(s, " ")
	if !ok || !isShell(shell) {
		return cmd
	}
	for {
		rest = strings.TrimLeft(rest, " ")
		if !strings.HasPrefix(rest, "-") {
			return cmd // no -c: an interactive shell or a script
		}
		flag, after, _ := strings.Cut(rest, " ")
		rest = after
		if !plainWord(flag) {
			return cmd
		}
		if isCommandFlag(flag) {
			break
		}
	}
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return cmd // -c without a script
	}
	if rest[0] != '"' && rest[0] != '\'' {
		return rest
	}
	// One quoted word, or the invocation stays as it is ("a" && b runs
	// b outside the shell).
	if len(rest) >= 2 && rest[len(rest)-1] == rest[0] {
		inner := rest[1 : len(rest)-1]
		if rest[0] == '\'' {
			// '\'' is a quote inside single quotes; any other ' ends them
			if !strings.Contains(strings.ReplaceAll(inner, `'\''`, ""), "'") {
				return strings.ReplaceAll(inner, `'\''`, "'")
			}
		} else if !unescapedQuote(inner) {
			return unquoteDouble(inner)
		}
	}
	return cmd
}

// unescapedQuote: s, the inside of double quotes, holds a " no backslash
// escapes, so the quotes it came in were more than one word.
func unescapedQuote(s string) bool {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '"':
			return true
		}
	}
	return false
}

// isShell: the program is a POSIX shell that takes a command with -c, named
// by a plain path (`/bin/$(…)/bash` is not).
func isShell(prog string) bool {
	if !plainWord(prog) {
		return false
	}
	if i := strings.LastIndexByte(prog, '/'); i >= 0 {
		prog = prog[i+1:]
	}
	switch prog {
	case "sh", "bash", "zsh", "dash", "ksh":
		return true
	}
	return false
}

// isCommandFlag: a short-option group of letters that contains c (-c,
// -lc, -cl).
func isCommandFlag(f string) bool {
	if len(f) < 2 || f[0] != '-' {
		return false
	}
	return strings.ContainsRune(f[1:], 'c') &&
		!strings.ContainsFunc(f[1:], func(r rune) bool { return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') })
}

// plainWord: a word a shell takes as it is, with nothing to quote, expand
// or run.
func plainWord(w string) bool {
	return w != "" && !strings.ContainsFunc(w, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./=+", r))
	})
}

// unquoteDouble undoes the backslash escapes a shell honours inside
// double quotes.
func unquoteDouble(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && strings.IndexByte("\"\\$`", s[i+1]) >= 0 {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// RateLimit returns the plan window a usage_update carries, if any.
func (u *SessionUpdate) RateLimit() *RateLimit {
	if u.SessionUpdate != "usage_update" || len(u.Meta) == 0 {
		return nil
	}
	var m struct {
		RL *RateLimit `json:"_claude/rateLimit"`
	}
	if json.Unmarshal(u.Meta, &m) != nil || m.RL == nil || m.RL.Status == "" {
		return nil
	}
	return m.RL
}

// RunOrigin returns who started the run a usage_update closes: Claude ends
// every run with a usage_update whose _meta["_claude/origin"].kind is
// "human" (a prompt) or "task-notification" (a run Claude started itself
// after background work finished). Empty for any other update.
func (u *SessionUpdate) RunOrigin() string {
	if u.SessionUpdate != "usage_update" || len(u.Meta) == 0 {
		return ""
	}
	var m struct {
		Origin struct {
			Kind string `json:"kind"`
		} `json:"_claude/origin"`
	}
	_ = json.Unmarshal(u.Meta, &m)
	return m.Origin.Kind
}
