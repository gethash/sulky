package acp

import (
	"encoding/json"
	"slices"
	"testing"
)

// Thinking counts once in the output tokens: added when the total says the
// agent reports it apart (the real totals of OpenCode, Codex, Antigravity),
// left alone when the total includes it or is missing.
func TestOutputWithThought(t *testing.T) {
	for _, c := range []struct {
		name string
		u    TokenUsage
		want int64
	}{
		{"opencode: apart", TokenUsage{InputTokens: 66331, OutputTokens: 1828, ThoughtTokens: 643, TotalTokens: 68802}, 2471},
		{"codex: inside", TokenUsage{InputTokens: 24620, OutputTokens: 1154, CachedReadTokens: 92032, ThoughtTokens: 189, TotalTokens: 117806}, 1154},
		{"antigravity: inside", TokenUsage{InputTokens: 5163, OutputTokens: 203, CachedReadTokens: 27437, ThoughtTokens: 66, TotalTokens: 32803}, 203},
		{"no total", TokenUsage{InputTokens: 10, OutputTokens: 5, ThoughtTokens: 3}, 5},
		{"no thinking", TokenUsage{InputTokens: 10, OutputTokens: 5, TotalTokens: 15}, 5},
	} {
		if got := c.u.OutputWithThought(); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}

func TestUsableModels(t *testing.T) {
	got := UsableModels(json.RawMessage(`{"currentModelId":"gpt-5.5[high]","availableModels":[{"modelId":"gpt-6.2-sol[low]"},{"modelId":"gpt-6.2-sol[high]"},{"modelId":"plain"},{"modelId":"gpt-6.2-astra[low]"}]}`))
	if !slices.Equal(got, []string{"gpt-6.2-sol", "plain", "gpt-6.2-astra"}) {
		t.Fatal(got)
	}
	if UsableModels(nil) != nil || UsableModels(json.RawMessage(`{}`)) != nil || UsableModels(json.RawMessage(`[`)) != nil {
		t.Fatal("no list: nil")
	}
	if BaseModel("[x]") != "[x]" || BaseModel("m[") != "m[" {
		t.Fatal("not a suffix")
	}
}

func TestOnlyUsable(t *testing.T) {
	opts := []ConfigOption{
		{ID: "mode", Category: "mode", CurrentValue: json.RawMessage(`"a"`), Options: json.RawMessage(`[{"value":"a"},{"value":"gpt-5.5"}]`)},
		{ID: "model", Category: "model", CurrentValue: json.RawMessage(`"gpt-6.2-sol"`),
			Options: json.RawMessage(`[{"value":"gpt-5.5","name":"5.5"},{"value":"gpt-6.2-sol","name":"Sol"},{"group":"g","options":[]},{"value":"gpt-6.2-astra"}]`)},
	}
	usable := []string{"gpt-6.2-sol", "gpt-6.2-astra"}
	out := OnlyUsable(opts, usable)
	if string(out[1].Options) != `[{"value":"gpt-6.2-sol","name":"Sol"},{"group":"g","options":[]},{"value":"gpt-6.2-astra"}]` {
		t.Fatal(string(out[1].Options))
	}
	if string(out[0].Options) != string(opts[0].Options) || string(opts[1].Options) == string(out[1].Options) {
		t.Fatal("other options changed, or the input was")
	}
	// The current value stays, even when unusable.
	opts[1].CurrentValue = json.RawMessage(`"gpt-5.5"`)
	if out := OnlyUsable(opts, usable); string(out[1].Options) != string(opts[1].Options) {
		t.Fatal(string(out[1].Options))
	}
	// Lists that cannot be compared, or none: unchanged.
	for _, u := range [][]string{nil, {"other-id"}} {
		if out := OnlyUsable(opts, u); string(out[1].Options) != string(opts[1].Options) {
			t.Fatal(u, string(out[1].Options))
		}
	}
}
