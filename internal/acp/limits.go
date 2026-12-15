package acp

import (
	"encoding/json"
	"strings"
	"time"
)

// Every harness reports a usage or rate limit in its own shape, mostly as
// a -32603 "Internal error" whose data says what happened
// (docs/spikes/*.md):
//
//   - Claude: data.errorKind ("rate_limit", …) and data.rateLimit with
//     resetsAt in unix seconds; a rejected quota answers -32003 with
//     data.resetsAt as an ISO time.
//   - Codex: data.message and data.codexErrorInfo ("usageLimitExceeded"),
//     no reset time.
//   - OpenCode: data.errorName ("provider.rate-limit", …) and, when the
//     provider gave one, data.retryAfterMs.
//   - Antigravity: no shape observed; only the words of Google's quota
//     errors.
//
// The methods below read all of them, so callers need no harness.

// errorData is the union of the data fields harnesses attach to errors.
type errorData struct {
	ErrorKind      string          `json:"errorKind"`
	RateLimit      json.RawMessage `json:"rateLimit"`
	ResetsAt       json.RawMessage `json:"resetsAt"`
	Message        string          `json:"message"`
	CodexErrorInfo json.RawMessage `json:"codexErrorInfo"`
	ErrorName      string          `json:"errorName"`
	RetryAfterMs   float64         `json:"retryAfterMs"`
}

func (e *Error) data() errorData {
	var d errorData
	if e != nil && len(e.Data) > 0 {
		_ = json.Unmarshal(e.Data, &d)
	}
	return d
}

// limitKinds are Claude's data.errorKind values meaning a rate or quota
// limit (raw SDK kinds and claude-agent-acp's normalized ones).
var limitKinds = map[string]bool{
	"rate_limit": true, "rate_limited": true, "quota_exhausted": true,
	"billing_error": true, "account_on_hold": true, "usage_limit": true,
}

// limitNames are OpenCode's data.errorName values for a provider limit.
var limitNames = map[string]bool{
	"provider.rate-limit": true, "provider.quota": true, "provider.free-limit": true,
	"provider.budget-limit": true, "provider.model-budget-limit": true, "provider.go-limit": true,
	"provider.chatgpt-limit": true, "provider.chatgpt-workspace-limit": true,
}

// Detail is the error's reason in words. Codex and OpenCode answer with a
// bare "Internal error" and put the reason in data.message or after the
// prefix, so the generic words never stand in for the reason.
func (e *Error) Detail() string {
	if e == nil {
		return ""
	}
	if d := e.data(); strings.TrimSpace(d.Message) != "" {
		return d.Message
	}
	if rest, ok := strings.CutPrefix(e.Message, "Internal error: "); ok && strings.TrimSpace(rest) != "" {
		return rest
	}
	return e.Message
}

// IsLimit reports whether the error is a usage, rate or quota limit, in
// any harness's shape.
func (e *Error) IsLimit() bool {
	if e == nil {
		return false
	}
	d := e.data()
	if limitKinds[d.ErrorKind] || limitNames[d.ErrorName] || CodexLimit(d.CodexErrorInfo) {
		return true
	}
	if len(d.RateLimit) > 0 && string(d.RateLimit) != "null" {
		return true
	}
	return LimitText(e.Detail()) || LimitText(e.Message)
}

// ResetsAt returns when the limit ends (unix seconds), or 0 when the error
// gives no time. ts (unix milliseconds) is when the error arrived: OpenCode
// gives a delay, and measuring it from the event keeps a replay stable.
func (e *Error) ResetsAt(ts int64) int64 {
	if e == nil {
		return 0
	}
	d := e.data()
	if len(d.RateLimit) > 0 {
		var rl struct {
			ResetsAt int64 `json:"resetsAt"`
		}
		if json.Unmarshal(d.RateLimit, &rl) == nil && rl.ResetsAt > 0 {
			return rl.ResetsAt
		}
	}
	if len(d.ResetsAt) > 0 {
		var n int64
		if json.Unmarshal(d.ResetsAt, &n) == nil && n > 0 {
			return n
		}
		var s string
		if json.Unmarshal(d.ResetsAt, &s) == nil {
			if t, err := time.Parse(time.RFC3339, s); err == nil {
				return t.Unix()
			}
		}
	}
	if d.RetryAfterMs > 0 && ts > 0 {
		return (ts + int64(d.RetryAfterMs) + 999) / 1000
	}
	return 0
}

// CodexLimit reports whether a Codex codexErrorInfo names a limit: the
// string form "usageLimitExceeded" or "rateLimitExceeded", or the object
// form with an HTTP status of 429 ({"responseStreamDisconnected":
// {"httpStatusCode":429}}), which codex-acp itself counts as rate limited.
func CodexLimit(info json.RawMessage) bool {
	if len(info) == 0 {
		return false
	}
	var s string
	if json.Unmarshal(info, &s) == nil {
		return s == "usageLimitExceeded" || s == "rateLimitExceeded"
	}
	var o map[string]struct {
		HTTPStatusCode int `json:"httpStatusCode"`
	}
	if json.Unmarshal(info, &o) == nil {
		for _, v := range o {
			if v.HTTPStatusCode == 429 {
				return true
			}
		}
	}
	return false
}

// LimitText reports whether an error text speaks of a usage, rate or
// quota limit. The words stay specific: "exhausted" alone would also
// match a full context window.
func LimitText(t string) bool {
	t = strings.ToLower(t)
	for _, s := range []string{
		"usage limit", "rate limit", "rate_limit", "too many requests",
		"quota", "resource_exhausted",
	} {
		if strings.Contains(t, s) {
			return true
		}
	}
	return false
}

// CodexError returns the codexErrorInfo of a Codex error report on the
// side (session_info_update _meta.codex.error). codex-acp sends one for
// an error it will retry, such as a 429 before it gives up; the final
// failure comes as text with a systemError status.
func (u *SessionUpdate) CodexError() (info json.RawMessage, ok bool) {
	if u.SessionUpdate != "session_info_update" || len(u.Meta) == 0 {
		return nil, false
	}
	var m struct {
		Codex struct {
			Error *struct {
				CodexErrorInfo json.RawMessage `json:"codexErrorInfo"`
			} `json:"error"`
		} `json:"codex"`
	}
	if json.Unmarshal(u.Meta, &m) != nil || m.Codex.Error == nil {
		return nil, false
	}
	return m.Codex.Error.CodexErrorInfo, true
}
