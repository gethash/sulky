package acp

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// The forms the four harnesses sent in the probes (docs/spikes/*.md
// "Questions with choices"), shortened to two or three options.
var formFixtures = map[string]string{
	"claude": `{"mode":"form","sessionId":"s","toolCallId":"toolu_1","message":"Which colour should the button be?",
	 "requestedSchema":{"type":"object","properties":{
	   "question_0":{"type":"string","title":"Button colour","oneOf":[
	     {"const":"Red","title":"Red","description":"Make the button red.","_meta":{"_claude/askUserQuestionOption":{"preview":"<button red>"}}},
	     {"const":"Green","title":"Green","description":"Make the button green."}]},
	   "question_0_custom":{"type":"string","title":"Other","description":"Type your own answer, or add a note to the option you chose above (optional)."}}}}`,
	"claude-two": `{"mode":"form","toolCallId":"toolu_2","message":"Please answer the following questions.",
	 "requestedSchema":{"type":"object","properties":{
	   "question_0":{"type":"string","title":"Colour","description":"Which colour?","oneOf":[{"const":"Red","title":"Red"}]},
	   "question_0_custom":{"type":"string","title":"Other"},
	   "question_1":{"type":"array","title":"Sizes","description":"Which sizes?","items":{"anyOf":[{"const":"S","title":"S"},{"const":"M","title":"M"}]}},
	   "question_1_custom":{"type":"string","title":"Other"}}}}`,
	"codex": `{"mode":"form","toolCallId":"call_1","message":"Codex needs your input to continue.",
	 "requestedSchema":{"type":"object","required":["button_colour"],"properties":{
	   "button_colour":{"type":"string","title":"Which colour should the button be?","description":"Button colour",
	     "_meta":{"codex":{"isOther":true,"isSecret":false}},
	     "oneOf":[{"const":"Red (Recommended)","title":"Red (Recommended)","description":"Use red for the button."},
	              {"const":"None of the above","title":"None of the above","description":"Provide a different answer in the note field."}]},
	   "button_colour_note":{"type":"string","title":"Additional answer or note","_meta":{"codex":{"questionId":"button_colour","role":"user_note"}}}}},
	 "_meta":{"codex":{"autoResolutionMs":null}}}`,
	"codex-async": `{"mode":"form","message":"Which colour should the button be?",
	 "requestedSchema":{"type":"object","properties":{
	   "question_0":{"type":"string","title":"Colour","oneOf":[{"const":"Red","title":"Red"},{"const":"None of the above","title":"None of the above"}]},
	   "question_0_note":{"type":"string","title":"Additional answer or note","_meta":{"codex":{"questionId":"question_0","role":"user_note"}}}}},
	 "_meta":{"codex":{"delivery":"async"}}}`,
	"opencode": `{"mode":"form","toolCallId":"call_1","message":"Questions","requestedSchema":{"type":"object","required":[],"properties":{
	   "q0":{"type":"string","title":"Button colour","description":"Which colour should the button be?","oneOf":[
	     {"const":"Red","title":"Red","description":"Make the button red."}]},
	   "q0_custom":{"type":"string","title":"Button colour (other)","description":"Type your own answer"}}}}`,
	"antigravity": `{"mode":"form","toolCallId":"call_1","message":"The agent has a question.","requestedSchema":{"type":"object","properties":{
	   "q1":{"type":"string","title":"Which colour should the button be?","oneOf":[{"const":"1","title":"red"},{"const":"2","title":"green"}]},
	   "q1_other":{"type":"string","title":"Other","description":"Optional free-form answer to: Which colour should the button be?"}}}}`,
}

func parseFixture(t *testing.T, name string) *Question {
	t.Helper()
	var p ElicitationParams
	if err := json.Unmarshal([]byte(formFixtures[name]), &p); err != nil {
		t.Fatal(err)
	}
	q, err := ParseQuestion(p)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return q
}

func TestParseQuestion(t *testing.T) {
	colour := "Which colour should the button be?"
	cases := map[string]Question{
		"claude": {Fields: []QuestionField{{ID: "question_0", Kind: FieldChoice, Title: "Button colour", Question: colour,
			Options: []QuestionOption{{Value: "Red", Label: "Red", Description: "Make the button red.", Preview: "<button red>"},
				{Value: "Green", Label: "Green", Description: "Make the button green."}},
			Other: &QuestionOther{ID: "question_0_custom", Label: "Other"}}}},
		"claude-two": {Fields: []QuestionField{
			{ID: "question_0", Kind: FieldChoice, Title: "Colour", Question: "Which colour?",
				Options: []QuestionOption{{Value: "Red", Label: "Red"}}, Other: &QuestionOther{ID: "question_0_custom", Label: "Other"}},
			{ID: "question_1", Kind: FieldMulti, Title: "Sizes", Question: "Which sizes?",
				Options: []QuestionOption{{Value: "S", Label: "S"}, {Value: "M", Label: "M"}}, Other: &QuestionOther{ID: "question_1_custom", Label: "Other"}}}},
		"codex": {Fields: []QuestionField{{ID: "button_colour", Kind: FieldChoice, Title: "Button colour", Question: colour, Required: true,
			Options: []QuestionOption{{Value: "Red (Recommended)", Label: "Red (Recommended)", Description: "Use red for the button."},
				{Value: "None of the above", Label: "None of the above", Description: "Provide a different answer in the note field."}},
			Other: &QuestionOther{ID: "button_colour_note", Label: "Additional answer or note"}}}},
		"codex-async": {AfterTurn: true, Fields: []QuestionField{{ID: "question_0", Kind: FieldChoice, Title: "Colour", Question: colour,
			Options: []QuestionOption{{Value: "Red", Label: "Red"}, {Value: "None of the above", Label: "None of the above"}},
			Other:   &QuestionOther{ID: "question_0_note", Label: "Additional answer or note"}}}},
		"opencode": {Fields: []QuestionField{{ID: "q0", Kind: FieldChoice, Title: "Button colour", Question: colour,
			Options: []QuestionOption{{Value: "Red", Label: "Red", Description: "Make the button red."}},
			Other:   &QuestionOther{ID: "q0_custom", Label: "Button colour (other)"}}}},
		"antigravity": {Fields: []QuestionField{{ID: "q1", Kind: FieldChoice, Question: colour,
			Options: []QuestionOption{{Value: "1", Label: "red"}, {Value: "2", Label: "green"}},
			Other:   &QuestionOther{ID: "q1_other", Label: "Other"}}}},
	}
	for name, want := range cases {
		got := parseFixture(t, name)
		got.From = "" // TestQuestionFrom
		if !reflect.DeepEqual(*got, want) {
			g, _ := json.MarshalIndent(got, "", " ")
			t.Errorf("%s:\n%s", name, g)
		}
	}
}

func TestParseQuestionOtherShapes(t *testing.T) {
	q, err := ParseQuestion(ElicitationParams{Message: "Settings", RequestedSchema: json.RawMessage(`{"type":"object","required":["name"],"properties":{
	  "name":{"type":"string","title":"Name"},
	  "level":{"type":"string","title":"Level","enum":["lo","hi"],"enumNames":["Low","High"]},
	  "level_note":{"type":"string","title":"Note"},
	  "ok":{"type":"boolean","title":"Proceed?"},
	  "n":{"type":"integer","description":"How many"}}}`)})
	if err != nil {
		t.Fatal(err)
	}
	kinds := []string{}
	for _, f := range q.Fields {
		kinds = append(kinds, f.ID+":"+f.Kind)
	}
	if want := []string{"name:text", "level:choice", "ok:bool", "n:number"}; !reflect.DeepEqual(kinds, want) {
		t.Fatalf("fields %v, want %v", kinds, want)
	}
	if f := q.Fields[1]; f.Options[1].Label != "High" || f.Other == nil || f.Other.ID != "level_note" {
		t.Errorf("enum field %+v", f)
	}
	if !q.Fields[0].Required || q.Fields[2].Question != "Proceed?" || q.Fields[3].Question != "How many" {
		t.Errorf("fields %+v", q.Fields)
	}
	// A required text field after a choice stays a field of its own.
	q, _ = ParseQuestion(ElicitationParams{RequestedSchema: json.RawMessage(`{"properties":{
	  "a":{"type":"string","oneOf":[{"const":"x","title":"X"}]},"a_why":{"type":"string","title":"Why"}},"required":["a_why"]}`)})
	if len(q.Fields) != 2 {
		t.Errorf("required companion: %+v", q.Fields)
	}

	for name, raw := range map[string]ElicitationParams{
		"http url": {Mode: "url", URL: "http://example.com"},
		"mode":     {Mode: "other"},
		"nested":   {RequestedSchema: json.RawMessage(`{"properties":{"a":{"type":"object"}}}`)},
		"numbers":  {RequestedSchema: json.RawMessage(`{"properties":{"a":{"type":"string","enum":[1,2]}}}`)},
		"empty":    {RequestedSchema: json.RawMessage(`{"type":"object","properties":{}}`)},
		"notype":   {RequestedSchema: json.RawMessage(`{"properties":{"a":{"title":"A"}}}`)},
		"array":    {RequestedSchema: json.RawMessage(`{"properties":{"a":{"type":"array","items":{"type":"string"}}}}`)},
		"broken":   {RequestedSchema: json.RawMessage(`[1]`)},
	} {
		if _, err := ParseQuestion(raw); !errors.Is(err, ErrUnsupported) {
			t.Errorf("%s: err %v, want ErrUnsupported", name, err)
		}
	}
}

func TestValidateAnswer(t *testing.T) {
	codex := parseFixture(t, "codex")
	if _, err := codex.ValidateAnswer(map[string]any{}); err == nil {
		t.Error("required field left out: no error")
	}
	if _, err := codex.ValidateAnswer(map[string]any{"button_colour": "Blue"}); err == nil {
		t.Error("value outside the options: no error")
	}
	if _, err := codex.ValidateAnswer(map[string]any{"colour": "Red"}); err == nil {
		t.Error("unknown field: no error")
	}
	got, err := codex.ValidateAnswer(map[string]any{"button_colour": "None of the above", "button_colour_note": "teal"})
	if err != nil || got["button_colour_note"] != "teal" {
		t.Fatalf("got %v, %v", got, err)
	}
	if s := codex.AnswerText(got); s != "None of the above · “teal”" {
		t.Errorf("AnswerText %q", s)
	}

	agy := parseFixture(t, "antigravity")
	if _, err := agy.ValidateAnswer(map[string]any{"q1": "green"}); err == nil {
		t.Error("agy: label instead of the number: no error")
	}
	got, _ = agy.ValidateAnswer(map[string]any{"q1": "2", "q1_other": "  "})
	if len(got) != 1 || agy.AnswerText(got) != "green" {
		t.Errorf("agy: %v %q", got, agy.AnswerText(got))
	}

	two := parseFixture(t, "claude-two")
	got, err = two.ValidateAnswer(map[string]any{"question_0": "Red", "question_1": []any{"M", "S", "M"}})
	if err != nil || !reflect.DeepEqual(got["question_1"], []string{"M", "S"}) {
		t.Fatalf("multi: %v %v", got, err)
	}
	if s := two.AnswerText(got); s != "Red; M, S" {
		t.Errorf("AnswerText %q", s)
	}
	if _, err := two.ValidateAnswer(map[string]any{"question_1": "S"}); err == nil {
		t.Error("multi as one string: no error")
	}
	if two.Text() != "Which colour? (+1)" {
		t.Errorf("Text %q", two.Text())
	}
}

func FuzzParseQuestion(f *testing.F) {
	for _, raw := range formFixtures {
		f.Add([]byte(raw))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		var p ElicitationParams
		if json.Unmarshal(raw, &p) != nil {
			return
		}
		q, err := ParseQuestion(p)
		if err != nil {
			return
		}
		if len(q.Fields) == 0 {
			t.Fatal("a question without fields")
		}
		for _, f := range q.Fields {
			if (f.Kind == FieldChoice || f.Kind == FieldMulti) && len(f.Options) == 0 {
				t.Fatalf("choice %s without options", f.ID)
			}
		}
		_ = q.AnswerText(map[string]any{q.Fields[0].ID: "x"})
	})
}

// Who asks, by the request's shape (docs/spikes/*.md "MCP servers'
// elicitations"): the probes' MCP forms come without a toolCallId, the
// agents' own questions with one (Codex' async one with _meta.codex),
// Claude Code's confirm dialogs under confirm_<uuid>.
func TestQuestionFrom(t *testing.T) {
	for name, want := range map[string]string{
		"claude": QuestionFromAgent, "claude-two": QuestionFromAgent, "codex": QuestionFromAgent,
		"codex-async": QuestionFromAgent, "opencode": QuestionFromAgent, "antigravity": QuestionFromAgent,
	} {
		if q := parseFixture(t, name); q.From != want || q.Server != "" {
			t.Errorf("%s: from %q server %q, want %q", name, q.From, q.Server, want)
		}
	}
	flat := json.RawMessage(`{"type":"object","properties":{"region":{"type":"string","oneOf":[{"const":"eu","title":"Europe"}]}}}`)
	for _, c := range []struct {
		name         string
		p            ElicitationParams
		from, server string
	}{
		{"claude mcp", ElicitationParams{Mode: "form", Message: "m", RequestedSchema: flat}, QuestionFromMCP, ""},
		{"codex mcp", ElicitationParams{Mode: "form", Message: "m", RequestedSchema: flat, Meta: json.RawMessage(`null`)}, QuestionFromMCP, ""},
		{"display name", ElicitationParams{Message: "m", RequestedSchema: flat,
			Meta: json.RawMessage(`{"anthropic/permissionDisplay":{"displayName":" Linear ","title":"t"}}`)}, QuestionFromMCP, "Linear"},
		{"confirm", ElicitationParams{ToolCallID: "confirm_0b1c", RequestedSchema: flat}, QuestionFromHarness, ""},
		{"refusal fallback", ElicitationParams{Message: "Opus declined this request. Retry with Sonnet?",
			RequestedSchema: json.RawMessage(`{"type":"object","properties":{"choice":{"type":"string","oneOf":[
			  {"const":"retry_fallback","title":"Retry with Sonnet"},{"const":"cancelled","title":"Keep the refusal"}]}}}`)}, QuestionFromHarness, ""},
		{"agent display name ignored", ElicitationParams{ToolCallID: "toolu_1", RequestedSchema: flat,
			Meta: json.RawMessage(`{"anthropic/permissionDisplay":{"displayName":"Linear"}}`)}, QuestionFromAgent, ""},
	} {
		q, err := ParseQuestion(c.p)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if q.From != c.from || q.Server != c.server {
			t.Errorf("%s: from %q server %q, want %q %q", c.name, q.From, q.Server, c.from, c.server)
		}
	}
}

// An MCP server's message heads its form; its fields ask for values.
func TestQuestionMCPMessage(t *testing.T) {
	q, err := ParseQuestion(ElicitationParams{Mode: "form", Message: " mcpecho needs a region. ",
		RequestedSchema: json.RawMessage(`{"type":"object","properties":{"region":{"type":"string","title":"Region","oneOf":[{"const":"eu","title":"Europe"}]}}}`)})
	if err != nil {
		t.Fatal(err)
	}
	if q.Message != "mcpecho needs a region." || q.Text() != "mcpecho needs a region." || q.Fields[0].Question != "Region" {
		t.Errorf("message %q text %q field %+v", q.Message, q.Text(), q.Fields[0])
	}
	if q = parseFixture(t, "claude"); q.Message != "" || q.Text() != "Which colour should the button be?" {
		t.Errorf("agent question: message %q text %q", q.Message, q.Text())
	}
}

// A form with no fields asks to go on (an MCP server's confirmation): one
// Continue choice for clients that know no confirmations, stripped from
// the answer; without a message it asks nothing sulky could show.
func TestQuestionConfirmation(t *testing.T) {
	empty := json.RawMessage(`{"type":"object","properties":{}}`)
	q, err := ParseQuestion(ElicitationParams{Mode: "form", Message: "mcpecho is about to do something. Continue?", RequestedSchema: empty})
	if err != nil {
		t.Fatal(err)
	}
	if !q.Confirmation() || q.From != QuestionFromMCP || q.Text() != "mcpecho is about to do something. Continue?" ||
		len(q.Fields) != 1 || q.Fields[0].ID != ConfirmField || len(q.Fields[0].Options) != 1 {
		t.Errorf("confirmation: %+v", q)
	}
	for _, content := range []map[string]any{{}, nil, {ConfirmField: ConfirmField}} {
		if got, err := q.ValidateAnswer(content); err != nil || len(got) != 0 {
			t.Errorf("accept %v: %v %v", content, got, err)
		}
	}
	if _, err := q.ValidateAnswer(map[string]any{"x": "y"}); err == nil {
		t.Error("an answer to a field the confirmation has not")
	}
	if got := q.AnswerText(nil); got != "continue" {
		t.Errorf("answer text %q", got)
	}
	if _, err := ParseQuestion(ElicitationParams{Mode: "form", Message: " ", RequestedSchema: empty}); !errors.Is(err, ErrUnsupported) {
		t.Errorf("no message: %v", err)
	}
	if parseFixture(t, "claude").Confirmation() {
		t.Error("a question with choices read as a confirmation")
	}
}

// UnsupportedReason says why without the sentinel's words.
func TestUnsupportedReason(t *testing.T) {
	_, err := ParseQuestion(ElicitationParams{RequestedSchema: json.RawMessage(`{"properties":{"address":{"type":"object"}}}`)})
	if got := UnsupportedReason(err); got != "field address: type object" {
		t.Errorf("reason %q", got)
	}
	_, err = ParseQuestion(ElicitationParams{Mode: "url", URL: "ftp://example.com"})
	if got := UnsupportedReason(err); got != "link of scheme ftp" {
		t.Errorf("reason %q", got)
	}
}

// A page to open: https, or http to this machine; no user name, an ASCII
// host; one choice for clients that know no links, stripped from the
// answer.
func TestQuestionLinkParse(t *testing.T) {
	q, err := ParseQuestion(ElicitationParams{Mode: "url", Message: "Sign in to mcpecho to continue.",
		URL: "https://Example.com/mcpecho/login?state=1", ElicitationID: "e1"})
	if err != nil {
		t.Fatal(err)
	}
	if l := q.Link; l == nil || l.Host != "example.com" || l.URL != "https://Example.com/mcpecho/login?state=1" || l.ElicitationID != "e1" ||
		q.From != QuestionFromMCP || q.Text() != "Sign in to mcpecho to continue." || len(q.Fields) != 1 || q.Fields[0].ID != LinkField {
		t.Fatalf("link: %+v %+v", q, q.Link)
	}
	if got, err := q.ValidateAnswer(map[string]any{LinkField: LinkField}); err != nil || len(got) != 0 {
		t.Errorf("accept: %v %v", got, err)
	}
	if got := q.AnswerText(nil); got != "opened example.com" {
		t.Errorf("answer text %q", got)
	}
	for _, raw := range []string{"http://localhost:8123/callback", "http://127.0.0.1:9/x", "http://[::1]:9/x", "https://xn--80ak6aa92e.com/"} {
		if _, err := ParseQuestion(ElicitationParams{Mode: "url", URL: raw}); err != nil {
			t.Errorf("%s: %v", raw, err)
		}
	}
	for raw, reason := range map[string]string{
		"http://example.com/login":          "link of scheme http",
		"javascript:alert(1)":               "link without a host",
		"file:///etc/passwd":                "link without a host",
		"https://user:pw@example.com/":      "link with a user name",
		"https://exаmple.com/":              "link host not in ASCII",
		"":                                  "link without a host",
		"http://localhost.example.com/path": "link of scheme http",
	} {
		_, err := ParseQuestion(ElicitationParams{Mode: "url", URL: raw})
		if !errors.Is(err, ErrUnsupported) || UnsupportedReason(err) != reason {
			t.Errorf("%q: %v, want %q", raw, err, reason)
		}
	}
	// Claude's MCP OAuth names its server only in the message.
	q, _ = ParseQuestion(ElicitationParams{Mode: "url", Message: "Authenticate with MCP server linear", URL: "https://mcp.linear.app/authorize", ElicitationID: "mcp-oauth-1"})
	if q.Server != "linear" {
		t.Errorf("oauth server %q", q.Server)
	}
	q, _ = ParseQuestion(ElicitationParams{Mode: "url", Message: "Authenticate with MCP server linear", URL: "https://mcp.linear.app/authorize", ElicitationID: "other"})
	if q.Server != "" {
		t.Errorf("server read from another id's message: %q", q.Server)
	}
}

// Asker words who asks for a client: the MCP server, "an MCP server"
// without a name, the harness by its name, "" for the agent.
func TestQuestionAsker(t *testing.T) {
	for _, c := range []struct {
		q       *Question
		harness string
		want    string
	}{
		{&Question{From: QuestionFromMCP, Server: "linear"}, "claude", "linear"},
		{&Question{From: QuestionFromMCP}, "claude", "an MCP server"},
		{&Question{From: QuestionFromHarness}, "claude", "Claude Code"},
		{&Question{From: QuestionFromHarness}, "codex", "Codex"},
		{&Question{From: QuestionFromHarness}, "custom", "custom"},
		{&Question{From: QuestionFromHarness}, "", "the harness"},
		{&Question{From: QuestionFromAgent}, "claude", ""},
		{&Question{}, "claude", ""}, // an older daemon's log
		{nil, "claude", ""},
	} {
		if got := c.q.Asker(c.harness); got != c.want {
			t.Errorf("%+v asked in %q: %q, want %q", c.q, c.harness, got, c.want)
		}
	}
}

// With several bad keys the error names the same one every time.
func TestValidateAnswerReportsFirstBadKeySorted(t *testing.T) {
	codex := parseFixture(t, "codex")
	bad := map[string]any{"z_nope": "x", "a_nope": "x", "m_nope": "x"}
	for i := 0; i < 20; i++ {
		_, err := codex.ValidateAnswer(bad)
		if err == nil || !strings.Contains(err.Error(), `"a_nope"`) {
			t.Fatalf("err %v", err)
		}
	}
}
