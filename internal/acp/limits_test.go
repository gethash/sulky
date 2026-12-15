package acp

import (
	"encoding/json"
	"testing"
)

// TestErrorLimits reads each harness's limit error as it sends it
// (docs/spikes/*.md): whether it is a limit, its reason in words, and
// when it ends.
func TestErrorLimits(t *testing.T) {
	const usage = "You’ve hit your usage limit. Upgrade to Pro (https://chatgpt.com/explore/pro), visit https://chatgpt.com/settings/usage to purchase more credits or try again at 4:15 PM."
	const ts = 1_797_331_971_703 // unix ms, when the error arrived
	for _, c := range []struct {
		name, err string
		limit     bool
		detail    string
		resets    int64
	}{
		// Codex (codex-acp 2.13.0), as logged.
		{"codex usage", `{"code":-32603,"message":"Internal error","data":{"message":"` + usage + `","codexErrorInfo":"usageLimitExceeded"}}`, true, usage, 0},
		{"codex context", `{"code":-32603,"message":"Internal error","data":{"message":"context window exceeded","codexErrorInfo":"contextWindowExceeded"}}`, false, "context window exceeded", 0},
		// Claude (claude-agent-acp): turn error and rejected quota.
		{"claude turn", `{"code":-32603,"message":"Internal error: limit reached","data":{"errorKind":"rate_limit","rateLimit":{"resetsAt":1796260200}}}`, true, "limit reached", 1796260200},
		{"claude quota", `{"code":-32003,"message":"Quota exceeded","data":{"poolId":"plan","meterId":"five_hour","resetsAt":"2026-12-15T15:15:52Z","errorKind":"rate_limit","rateLimit":{"status":"rejected"}}}`, true, "Quota exceeded", 1797347752},
		{"claude server", `{"code":-32603,"message":"Internal error: boom","data":{"errorKind":"server_error"}}`, false, "boom", 0},
		// OpenCode (2.4.5): errorName, maybe a delay.
		{"opencode limit", `{"code":-32603,"message":"Internal error: Rate limited by provider","data":{"service":"session","errorName":"provider.rate-limit","status":429,"retryAfterMs":60000}}`, true, "Rate limited by provider", (ts + 60000 + 999) / 1000},
		{"opencode go", `{"code":-32603,"message":"Internal error: OpenCode Go usage limit reached","data":{"service":"session","errorName":"provider.go-limit"}}`, true, "OpenCode Go usage limit reached", 0},
		{"opencode quota", `{"code":-32603,"message":"Internal error: out of credits","data":{"service":"session","errorName":"provider.quota"}}`, true, "out of credits", 0},
		{"opencode auth", `{"code":-32000,"message":"Authentication required","data":{"errorName":"provider.auth"}}`, false, "Authentication required", 0},
		// Antigravity: Google's quota words only (not observed over ACP).
		{"agy quota", `{"code":-32603,"message":"Internal error: You have exhausted your quota on this model."}`, true, "You have exhausted your quota on this model.", 0},
		{"agy exhausted", `{"code":-32603,"message":"RESOURCE_EXHAUSTED: 5-hour usage limit reached"}`, true, "RESOURCE_EXHAUSTED: 5-hour usage limit reached", 0},
		// Not limits.
		{"bare", `{"code":-32603,"message":"Internal error"}`, false, "Internal error", 0},
		{"overloaded", `{"code":-32603,"message":"Overloaded"}`, false, "Overloaded", 0},
	} {
		var e Error
		if err := json.Unmarshal([]byte(c.err), &e); err != nil {
			t.Fatal(c.name, err)
		}
		if got := e.IsLimit(); got != c.limit {
			t.Errorf("%s: IsLimit %v, want %v", c.name, got, c.limit)
		}
		if got := e.Detail(); got != c.detail {
			t.Errorf("%s: Detail %q, want %q", c.name, got, c.detail)
		}
		if got := e.ResetsAt(ts); got != c.resets {
			t.Errorf("%s: ResetsAt %d, want %d", c.name, got, c.resets)
		}
	}
	var nilErr *Error
	if nilErr.IsLimit() || nilErr.Detail() != "" || nilErr.ResetsAt(ts) != 0 {
		t.Error("a nil error is no limit")
	}
}

func TestCodexLimit(t *testing.T) {
	for in, want := range map[string]bool{
		`"usageLimitExceeded"`: true, `"rateLimitExceeded"`: true, `"contextWindowExceeded"`: false,
		`{"responseStreamDisconnected":{"httpStatusCode":429}}`: true,
		`{"responseStreamDisconnected":{"httpStatusCode":500}}`: false,
		`{"httpConnectionFailed":{"httpStatusCode":null}}`:      false,
		`null`: false, ``: false,
	} {
		if got := CodexLimit(json.RawMessage(in)); got != want {
			t.Errorf("%s: %v, want %v", in, got, want)
		}
	}
	u := SessionUpdate{SessionUpdate: "session_info_update", Meta: json.RawMessage(`{"codex":{"error":{"message":"429","codexErrorInfo":{"responseStreamDisconnected":{"httpStatusCode":429}},"turnId":"t","willRetry":true}}}`)}
	if info, ok := u.CodexError(); !ok || !CodexLimit(info) {
		t.Fatalf("codex error on the side: %s %v", info, ok)
	}
	if _, ok := (&SessionUpdate{SessionUpdate: "session_info_update", Meta: json.RawMessage(`{"codex":{"threadStatus":{"type":"systemError"}}}`)}).CodexError(); ok {
		t.Fatal("a thread status is no codex error")
	}
}
