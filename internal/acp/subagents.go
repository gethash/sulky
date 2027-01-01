package acp

import (
	"encoding/json"
	"strings"
)

// ---- subagents as child sessions (client capability subagents, OpenCode's
// opencode/child-session-updates) ----

// Subagent states of subagent_update (state.state).
const (
	SubagentRunning        = "running"
	SubagentRequiresAction = "requires_action"
	SubagentIdle           = "idle"
	SubagentUnknown        = "unknown"
)

// SubagentState reads a subagent_update's state: running,
// requires_action, idle (with a stop reason: end_turn, cancelled, error)
// or unknown.
func (u *SessionUpdate) SubagentState() (state, stopReason string) {
	var st struct {
		State      string `json:"state"`
		StopReason string `json:"stopReason"`
	}
	if json.Unmarshal(u.State, &st) != nil {
		var s string
		_ = json.Unmarshal(u.State, &s)
		return s, ""
	}
	return st.State, st.StopReason
}

// CanCancel reports whether a subagent_update offers to cancel the
// subagent alone: capabilities.cancel is an object (Claude and Codex send
// {} while it runs and null at its end). session/cancel with its child
// session then ends only it (docs/spikes/claude-code.md).
func (u *SessionUpdate) CanCancel() bool {
	var c struct {
		Cancel json.RawMessage `json:"cancel"`
	}
	if len(u.Capabilities) == 0 || json.Unmarshal(u.Capabilities, &c) != nil {
		return false
	}
	return len(c.Cancel) > 0 && string(c.Cancel) != "null"
}

// MessageText joins the text of the update's content: one content block
// or a list of them (session_message).
func (u *SessionUpdate) MessageText() string {
	if t := u.ContentText(); t != "" {
		return t
	}
	var bs []ContentBlock
	if json.Unmarshal(u.Content, &bs) != nil {
		return ""
	}
	var parts []string
	for _, b := range bs {
		if b.Type == "text" && b.Text != "" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// LaunchReply reports whether a session_message is Claude's launch reply:
// the result of the Agent/Task call that started a subagent, sent as the
// child's message to its parent under the id "<toolUseId>:reply" (the
// adapter's launchReply; a hand-back report uses other ids). For a
// subagent in the foreground that result is its report and comes after
// its end; for one in the background Claude Code answers the call at once
// with a launch acknowledgement, which the adapter sends the same way
// whenever the call's input did not say run_in_background (seen with
// adapter 0.117.0, Claude Code 2.1.341).
func (u *SessionUpdate) LaunchReply() bool {
	return u.SessionUpdate == "session_message" && strings.HasSuffix(u.MessageID, ":reply")
}

// LaunchAck reports whether text is Claude Code's acknowledgement of a
// background subagent ("Async agent launched successfully. agentId: …
// output_file: …"), not a report. It goes by the text, for where the
// frames say nothing (a launch reply that came after the subagent ended).
func LaunchAck(text string) bool {
	return strings.HasPrefix(strings.TrimSpace(text), "Async agent launched")
}

// ChildUpdate is the params of OpenCode's opencode/session/child_update: a
// subagent's status (type status: created, running, completed) or one of
// its session updates (type update), also after the turn.
type ChildUpdate struct {
	RootSessionID   string          `json:"rootSessionId"`
	ChildSessionID  string          `json:"childSessionId"`
	ParentSessionID string          `json:"parentSessionId"`
	Depth           int             `json:"depth,omitempty"`
	Title           string          `json:"title,omitempty"`
	Type            string          `json:"type"`
	Status          string          `json:"status,omitempty"`
	Update          json.RawMessage `json:"update,omitempty"`
}

// SpawnInfo is what a tool call that starts a subagent says about it, as
// far as this frame carries it: from rawInput (Claude: description,
// prompt, subagent_type; OpenCode: description, prompt, agent, model),
// Claude's _meta.claudeCode.toolResponse (agentId, resolvedModel, the
// usage of a subagent that ran in the foreground) and OpenCode's
// rawOutput.metadata.sessionID (the child session).
type SpawnInfo struct {
	Description string
	Prompt      string
	Type        string
	Model       string
	Session     string      // the harness's id of the subagent
	Tokens      *TokenUsage // a foreground subagent's, as Claude reports them
	// Status is Claude's toolResponse status: "completed" when a
	// foreground subagent finished, "async_launched" for a background one.
	Status string
	// Report is a finished foreground subagent's report (rawOutput).
	Report string
}

// Spawn reads SpawnInfo from a tool call frame.
func (u *SessionUpdate) Spawn() SpawnInfo {
	var in struct {
		Description string `json:"description"`
		Prompt      string `json:"prompt"`
		Type        string `json:"subagent_type"`
		Agent       string `json:"agent"`
		Model       string `json:"model"`
	}
	_ = json.Unmarshal(u.RawInput, &in)
	info := SpawnInfo{Description: in.Description, Prompt: in.Prompt, Type: in.Type, Model: in.Model}
	if info.Type == "" {
		info.Type = in.Agent
	}
	var meta struct {
		Claude struct {
			Response *struct {
				Status        string `json:"status"`
				AgentID       string `json:"agentId"`
				AgentType     string `json:"agentType"`
				ResolvedModel string `json:"resolvedModel"`
				Usage         *struct {
					Input      int64 `json:"input_tokens"`
					Output     int64 `json:"output_tokens"`
					CacheRead  int64 `json:"cache_read_input_tokens"`
					CacheWrite int64 `json:"cache_creation_input_tokens"`
				} `json:"usage"`
				TotalTokens int64 `json:"totalTokens"`
			} `json:"toolResponse"`
		} `json:"claudeCode"`
	}
	if len(u.Meta) > 0 && json.Unmarshal(u.Meta, &meta) == nil && meta.Claude.Response != nil {
		r := meta.Claude.Response
		info.Session, info.Status = r.AgentID, r.Status
		if r.Status == ToolCompleted {
			info.Report = rawText(u.RawOutput)
		}
		if r.AgentType != "" {
			info.Type = r.AgentType
		}
		if r.ResolvedModel != "" {
			info.Model = r.ResolvedModel
		}
		if r.Usage != nil {
			info.Tokens = &TokenUsage{InputTokens: r.Usage.Input, OutputTokens: r.Usage.Output,
				CachedReadTokens: r.Usage.CacheRead, CachedWriteTokens: r.Usage.CacheWrite, TotalTokens: r.TotalTokens}
		}
	}
	var out struct {
		Metadata struct {
			SessionID string `json:"sessionID"`
		} `json:"metadata"`
	}
	if info.Session == "" && len(u.RawOutput) > 0 && json.Unmarshal(u.RawOutput, &out) == nil {
		info.Session = out.Metadata.SessionID
	}
	return info
}

// rawText is the text of a tool call's rawOutput: a string, or the text
// blocks of a content list.
func rawText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var b strings.Builder
	for _, x := range blocks {
		if x.Type == "text" {
			b.WriteString(x.Text)
		}
	}
	return b.String()
}
