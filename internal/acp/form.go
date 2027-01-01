package acp

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/url"
	"slices"
	"strings"
)

// ElicitationParams is the request elicitation/create: in mode form a
// flat JSON schema of the fields to fill in (requestedSchema), in mode
// url a page to open. Each harness shapes its forms its own way
// (docs/spikes/*.md "Questions with choices"); ParseQuestion reads them
// all into one Question.
type ElicitationParams struct {
	Mode            string          `json:"mode"`
	SessionID       string          `json:"sessionId,omitempty"`
	ToolCallID      string          `json:"toolCallId,omitempty"`
	Message         string          `json:"message"`
	RequestedSchema json.RawMessage `json:"requestedSchema,omitempty"`
	URL             string          `json:"url,omitempty"`
	ElicitationID   string          `json:"elicitationId,omitempty"`
	Meta            json.RawMessage `json:"_meta,omitempty"`
}

// Elicitation actions: the person answered, declined to answer, or the
// request was cancelled (the turn stopped).
const (
	ElicitAccept  = "accept"
	ElicitDecline = "decline"
	ElicitCancel  = "cancel"
)

// ElicitationResult answers elicitation/create. Content holds the answers
// by field id, only with accept.
type ElicitationResult struct {
	Action  string         `json:"action"`
	Content map[string]any `json:"content,omitempty"`
}

// CancelRequestParams is $/cancel_request: the id of the request withdrawn.
type CancelRequestParams struct {
	RequestID json.RawMessage `json:"requestId"`
}

// AfterTurn says the question does not hold the turn: Codex asks with
// _meta.codex.delivery "async", ends its turn with the form still open
// and takes an answer later in a run of its own (docs/spikes/codex.md).
func (p ElicitationParams) AfterTurn() bool {
	var m struct {
		Codex struct {
			Delivery string `json:"delivery"`
		} `json:"codex"`
	}
	return json.Unmarshal(p.Meta, &m) == nil && m.Codex.Delivery == "async"
}

// Question field kinds.
const (
	FieldChoice = "choice" // one of the options
	FieldMulti  = "multi"  // any of the options
	FieldText   = "text"
	FieldBool   = "bool"
	FieldNumber = "number"
)

// Question is a form of elicitation/create as sulky shows it: its fields
// in the schema's order, each with the question it asks. A free-text field
// that belongs to a choice ("Other", a note) is that field's Other, not a
// field of its own.
type Question struct {
	Fields []QuestionField `json:"fields"`
	// AfterTurn: the question stays open after the turn that asked it
	// ended (ElicitationParams.AfterTurn).
	AfterTurn bool `json:"after_turn,omitempty"`
	// From says who asks (QuestionFrom*); "" in logs of older daemons
	// reads as the agent.
	From string `json:"from,omitempty"`
	// Server is the asking MCP server's name when From is mcp and sulky
	// can tell it; "" otherwise.
	Server string `json:"server,omitempty"`
	// Link is the page a url elicitation asks the person to open (an MCP
	// server's sign-in). The daemon never opens it: a client does, on the
	// person's click, then accepts. It carries one choice, LinkField,
	// for clients that know no links.
	Link *QuestionLink `json:"link,omitempty"`
	// Confirm: the form has no fields and asks only to go on with what
	// Message says (Confirmation). It carries one choice, ConfirmField,
	// so that a client that knows no confirmations shows an option to
	// pick; the answer reaches the agent without it.
	Confirm bool `json:"confirm,omitempty"`
	// Message is what an MCP server says above its fields ("mcpecho needs
	// a few details to continue."), whose fields then ask only for their
	// values ("Region"), or what a confirmation asks to go on with; "" for
	// an agent's question, whose message is generic or the question
	// itself.
	Message string `json:"message,omitempty"`
}

// Who asks a question: the agent (its own question tool), the harness
// itself (Claude Code's confirm dialogs and its refusal fallback), or an
// MCP server the harness forwards (docs/spikes/*.md "MCP servers'
// elicitations").
const (
	QuestionFromAgent   = "agent"
	QuestionFromHarness = "harness"
	QuestionFromMCP     = "mcp"
)

// From says who asks, by the request's shape. The harnesses' adapters
// drop the MCP server's name and forward its form with no toolCallId
// (Claude, Codex), while every agent's own question names its tool call,
// except Codex' async one, which carries _meta.codex instead. Claude Code
// asks its own confirm dialogs under a confirm_<uuid> tool call id and its
// refusal fallback as a form with one field choice.
func (p ElicitationParams) From() string {
	switch {
	case strings.HasPrefix(p.ToolCallID, "confirm_") || isRefusalFallback(p.RequestedSchema):
		return QuestionFromHarness
	case p.ToolCallID == "" && !p.codexMeta():
		return QuestionFromMCP
	}
	return QuestionFromAgent
}

// codexMeta: the request carries _meta.codex (Codex' own questions).
func (p ElicitationParams) codexMeta() bool {
	var m struct {
		Codex json.RawMessage `json:"codex"`
	}
	return json.Unmarshal(p.Meta, &m) == nil && len(m.Codex) > 0 && string(m.Codex) != "null"
}

// MetaServer is the label an MCP server gives itself in the request's
// _meta["anthropic/permissionDisplay"].displayName, which Codex passes
// on with the server's request; "" when it gives none.
func (p ElicitationParams) MetaServer() string {
	var m struct {
		Display struct {
			Name string `json:"displayName"`
		} `json:"anthropic/permissionDisplay"`
	}
	if json.Unmarshal(p.Meta, &m) != nil {
		return ""
	}
	return strings.TrimSpace(m.Display.Name)
}

// isRefusalFallback: the form of Claude Code's refusal fallback, one
// field choice with the consts retry_fallback and cancelled.
func isRefusalFallback(schema json.RawMessage) bool {
	var s struct {
		Properties map[string]schemaProp `json:"properties"`
	}
	if json.Unmarshal(schema, &s) != nil || len(s.Properties) != 1 {
		return false
	}
	c, ok := s.Properties["choice"]
	if !ok {
		return false
	}
	var consts []string
	for _, o := range c.OneOf {
		var v string
		if json.Unmarshal(o.Const, &v) == nil {
			consts = append(consts, v)
		}
	}
	return slices.Contains(consts, "retry_fallback") && slices.Contains(consts, "cancelled")
}

// QuestionField is one field of a question. Question is what it asks,
// Title a short heading where the harness gives one besides.
type QuestionField struct {
	ID       string           `json:"id"`
	Kind     string           `json:"kind"`
	Title    string           `json:"title,omitempty"`
	Question string           `json:"question"`
	Required bool             `json:"required,omitempty"`
	Options  []QuestionOption `json:"options,omitempty"`
	Other    *QuestionOther   `json:"other,omitempty"`
}

// QuestionOption is a choice: Value is what the answer sends (agy numbers
// its options), Label what the person reads.
type QuestionOption struct {
	Value       string `json:"value"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	// Preview is text to show beside the option (Claude's preview).
	Preview string `json:"preview,omitempty"`
}

// QuestionOther is the free-text field that goes with a choice: its id
// in the answer and its label.
type QuestionOther struct {
	ID    string `json:"id"`
	Label string `json:"label,omitempty"`
}

// ErrUnsupported: sulky cannot show the request (mode url, nested
// objects, unknown types); the supervisor cancels it.
var ErrUnsupported = errors.New("question sulky cannot show")

// UnsupportedReason is why sulky cannot show a request, from
// ParseQuestion's error: "mode url", "field address: type object".
func UnsupportedReason(err error) string {
	return strings.TrimPrefix(err.Error(), ErrUnsupported.Error()+": ")
}

// harnessNames are the harnesses as people know them.
var harnessNames = map[string]string{"claude": "Claude Code", "opencode": "OpenCode", "codex": "Codex", "antigravity": "Antigravity CLI"}

// HarnessName is a harness as people know it ("claude" is Claude Code);
// a harness without a name of its own keeps its id.
func HarnessName(harness string) string {
	if n, ok := harnessNames[harness]; ok {
		return n
	}
	return harness
}

// Asker says who asks for a client's wording, or "" for the agent's own
// question: the MCP server's name ("an MCP server" when sulky cannot tell
// it), or, for the harness's own dialog, the harness's name as people
// know it (HarnessName; "the harness" when none is given). Clients put it
// before the question: "linear: Which team?".
func (q *Question) Asker(harness string) string {
	if q == nil {
		return ""
	}
	switch q.From {
	case QuestionFromMCP:
		if q.Server != "" {
			return q.Server
		}
		return "an MCP server"
	case QuestionFromHarness:
		if harness == "" {
			return "the harness"
		}
		return HarnessName(harness)
	}
	return ""
}

// ConfirmField is the one choice of a confirmation (Question.Confirm).
const ConfirmField = "continue"

// LinkField is the one choice of a link (Question.Link): picked once the
// person opened the page.
const LinkField = "opened"

// QuestionLink is a page to open: the whole URL, its host to show (ASCII
// only, so a lookalike domain shows as punycode) and the elicitation's id,
// which elicitation/complete names once the page is done.
type QuestionLink struct {
	URL           string `json:"url"`
	Host          string `json:"host"`
	ElicitationID string `json:"elicitation_id,omitempty"`
}

// parseLink checks a url elicitation's page: https, or http to this
// machine (a local sign-in callback); no user or password in it, and a
// host in ASCII.
func parseLink(raw, id string) (*QuestionLink, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return nil, errors.New("link without a host")
	}
	host := u.Hostname()
	switch {
	case u.User != nil:
		return nil, errors.New("link with a user name")
	case u.Scheme == "https":
	case u.Scheme == "http" && (host == "localhost" || host == "127.0.0.1" || host == "::1"):
	default:
		return nil, fmt.Errorf("link of scheme %s", u.Scheme)
	}
	for _, r := range host {
		if r > 0x7e || r < 0x21 {
			return nil, errors.New("link host not in ASCII")
		}
	}
	return &QuestionLink{URL: u.String(), Host: strings.ToLower(host), ElicitationID: id}, nil
}

// synthetic: the question's one field stands in for an answer the
// agent takes without content (a confirmation, a link).
func (q *Question) synthetic() bool {
	return q != nil && (q.Confirm || q.Link != nil)
}

// Confirmation: the question asks only to go on with what its Message
// says.
func (q *Question) Confirmation() bool {
	return q != nil && q.Confirm
}

type schemaOption struct {
	Const       json.RawMessage            `json:"const"`
	Title       string                     `json:"title"`
	Description string                     `json:"description"`
	Meta        map[string]json.RawMessage `json:"_meta"`
}

type schemaChoices struct {
	OneOf     []schemaOption    `json:"oneOf"`
	AnyOf     []schemaOption    `json:"anyOf"`
	Enum      []json.RawMessage `json:"enum"`
	EnumNames []string          `json:"enumNames"`
}

type schemaProp struct {
	Type        json.RawMessage `json:"type"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	schemaChoices
	Items *struct {
		Type string `json:"type"`
		schemaChoices
	} `json:"items"`
	Meta map[string]json.RawMessage `json:"_meta"`
}

// ParseQuestion reads a form of elicitation/create. It fails with
// ErrUnsupported for what sulky cannot show.
func ParseQuestion(p ElicitationParams) (*Question, error) {
	if p.Mode == "url" {
		link, err := parseLink(p.URL, p.ElicitationID)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrUnsupported, err)
		}
		q := &Question{From: p.From(), Link: link, Message: strings.TrimSpace(p.Message)}
		if q.From == QuestionFromMCP {
			q.Server = p.MetaServer()
			// Claude's adapter signs in an MCP server with an id of its
			// own and names the server only in the message
			// (docs/spikes/claude-code.md "MCP servers' elicitations").
			if name, ok := strings.CutPrefix(q.Message, "Authenticate with MCP server "); ok && q.Server == "" &&
				strings.HasPrefix(p.ElicitationID, "mcp-oauth-") {
				q.Server = strings.TrimSpace(name)
			}
		}
		text := cmp.Or(q.Message, "Open this page") + " " + link.URL
		q.Fields = []QuestionField{{ID: LinkField, Kind: FieldChoice, Question: text,
			Options: []QuestionOption{{Value: LinkField, Label: "Opened"}}}}
		return q, nil
	}
	if p.Mode != "" && p.Mode != "form" {
		return nil, fmt.Errorf("%w: mode %s", ErrUnsupported, p.Mode)
	}
	var schema struct {
		Type       string          `json:"type"`
		Properties json.RawMessage `json:"properties"`
		Required   []string        `json:"required"`
	}
	if err := json.Unmarshal(p.RequestedSchema, &schema); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnsupported, err)
	}
	if schema.Type != "" && schema.Type != "object" {
		return nil, fmt.Errorf("%w: schema of type %s", ErrUnsupported, schema.Type)
	}
	ids, props, err := orderedProps(schema.Properties)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnsupported, err)
	}
	q := &Question{AfterTurn: p.AfterTurn(), From: p.From()}
	if q.From == QuestionFromMCP {
		q.Server, q.Message = p.MetaServer(), strings.TrimSpace(p.Message)
	}
	var all []formField
	for i, id := range ids {
		f, err := parseField(id, props[i])
		if err != nil {
			return nil, fmt.Errorf("%w: field %s: %v", ErrUnsupported, id, err)
		}
		f.Required = slices.Contains(schema.Required, id)
		all = append(all, formField{field: f, meta: props[i].Meta, desc: props[i].Description, title: props[i].Title})
	}
	// A text field that belongs to a choice becomes its Other: Codex ties
	// it with _meta.codex.questionId, the others name it after the
	// choice (question_0_custom, q0_custom, q1_other) right after it.
	var kept []formField
	for _, x := range all {
		if x.field.Kind == FieldText && !x.field.Required {
			if c := companionOf(x.field.ID, x.meta, kept); c >= 0 && kept[c].field.Other == nil {
				kept[c].field.Other = &QuestionOther{ID: x.field.ID, Label: cmp.Or(x.title, x.desc)}
				continue
			}
		}
		kept = append(kept, x)
	}
	if len(kept) == 0 {
		// A form with no fields asks only to go on (an MCP server's
		// confirmation, docs/spikes/claude-code.md "MCP servers'
		// elicitations"): accept goes on, decline refuses.
		msg := strings.TrimSpace(p.Message)
		if msg == "" {
			return nil, fmt.Errorf("%w: no fields", ErrUnsupported)
		}
		q.Message, q.Confirm = msg, true
		q.Fields = []QuestionField{{ID: ConfirmField, Kind: FieldChoice, Question: msg,
			Options: []QuestionOption{{Value: ConfirmField, Label: "Continue"}}}}
		return q, nil
	}
	for _, x := range kept {
		f := x.field
		msg := ""
		if len(kept) == 1 && q.Message == "" {
			msg = p.Message
		}
		f.Question, f.Title = questionText(x.desc, x.title, msg)
		q.Fields = append(q.Fields, f)
	}
	return q, nil
}

// formField is a field while ParseQuestion pairs and words them.
type formField struct {
	field QuestionField
	meta  map[string]json.RawMessage
	desc  string // the schema's description and title, for the question
	title string
}

// companionOf finds the choice field a free-text field belongs to, by
// index in kept, or -1.
func companionOf(id string, meta map[string]json.RawMessage, kept []formField) int {
	for _, key := range slices.Sorted(maps.Keys(meta)) {
		raw := meta[key]
		var m struct {
			QuestionID string `json:"questionId"`
		}
		if json.Unmarshal(raw, &m) == nil && m.QuestionID != "" {
			for i, k := range kept {
				if k.field.ID == m.QuestionID && isChoice(k.field.Kind) {
					return i
				}
			}
			return -1
		}
	}
	if n := len(kept); n > 0 {
		last := kept[n-1].field
		if isChoice(last.Kind) && strings.HasPrefix(id, last.ID+"_") {
			return n - 1
		}
	}
	return -1
}

func isChoice(kind string) bool { return kind == FieldChoice || kind == FieldMulti }

// questionText picks what a field asks and its heading from the schema's
// description and title and, for a form of one field, the request's
// message: each harness puts the question elsewhere (Claude the message,
// Codex the title, OpenCode the description, agy the title). The one that
// asks ("?") is the question, preferring description, title, message;
// without one, the description, else the title, else the message. The
// heading is the title or description left over.
func questionText(desc, title, message string) (question, heading string) {
	cands := []string{strings.TrimSpace(desc), strings.TrimSpace(title), strings.TrimSpace(message)}
	pick := -1
	for i, c := range cands {
		if strings.HasSuffix(c, "?") {
			pick = i
			break
		}
	}
	if pick < 0 {
		for i, c := range cands {
			if c != "" {
				pick = i
				break
			}
		}
	}
	if pick < 0 {
		return "", ""
	}
	question = cands[pick]
	for _, c := range cands[:2] {
		if c != "" && c != question {
			return question, c
		}
	}
	return question, ""
}

func parseField(id string, p schemaProp) (QuestionField, error) {
	f := QuestionField{ID: id}
	var typ string
	if len(p.Type) > 0 && json.Unmarshal(p.Type, &typ) != nil {
		return f, errors.New("type is not one name")
	}
	switch typ {
	case "string", "":
		opts, err := options(p.schemaChoices)
		if err != nil {
			return f, err
		}
		if len(opts) > 0 {
			f.Kind, f.Options = FieldChoice, opts
		} else if typ == "" {
			return f, errors.New("no type")
		} else {
			f.Kind = FieldText
		}
	case "array":
		if p.Items == nil || (p.Items.Type != "" && p.Items.Type != "string") {
			return f, errors.New("array of other than strings")
		}
		opts, err := options(p.Items.schemaChoices)
		if err != nil {
			return f, err
		}
		if len(opts) == 0 {
			return f, errors.New("array without options")
		}
		f.Kind, f.Options = FieldMulti, opts
	case "boolean":
		f.Kind = FieldBool
	case "number", "integer":
		f.Kind = FieldNumber
	default:
		return f, fmt.Errorf("type %s", typ)
	}
	return f, nil
}

func options(c schemaChoices) ([]QuestionOption, error) {
	var out []QuestionOption
	for _, o := range append(slices.Clip(c.OneOf), c.AnyOf...) {
		var v string
		if json.Unmarshal(o.Const, &v) != nil {
			return nil, errors.New("option whose value is not a string")
		}
		out = append(out, QuestionOption{Value: v, Label: cmp.Or(o.Title, v), Description: o.Description, Preview: preview(o.Meta)})
	}
	for i, raw := range c.Enum {
		var v string
		if json.Unmarshal(raw, &v) != nil {
			return nil, errors.New("option whose value is not a string")
		}
		label := v
		if i < len(c.EnumNames) && c.EnumNames[i] != "" {
			label = c.EnumNames[i]
		}
		out = append(out, QuestionOption{Value: v, Label: label})
	}
	return out, nil
}

// preview finds a preview text in an option's _meta (Claude's
// _claude/askUserQuestionOption.preview), whoever's key it is under.
func preview(meta map[string]json.RawMessage) string {
	keys := make([]string, 0, len(meta))
	for k := range meta {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		var m struct {
			Preview string `json:"preview"`
		}
		if json.Unmarshal(meta[k], &m) == nil && m.Preview != "" {
			return m.Preview
		}
	}
	return ""
}

// orderedProps decodes a schema's properties in the order they are written:
// a map would lose the order the agent asks in.
func orderedProps(raw json.RawMessage) ([]string, []schemaProp, error) {
	if len(bytes.TrimSpace(raw)) == 0 || string(raw) == "null" {
		return nil, nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, nil, errors.New("properties is not an object")
	}
	var ids []string
	var props []schemaProp
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, nil, err
		}
		key, _ := t.(string)
		var p schemaProp
		if err := dec.Decode(&p); err != nil {
			return nil, nil, fmt.Errorf("field %s: %v", key, err)
		}
		if slices.Contains(ids, key) {
			return nil, nil, fmt.Errorf("field %s twice", key)
		}
		ids = append(ids, key)
		props = append(props, p)
	}
	return ids, props, nil
}

// field returns the field with that id, or the field whose Other it is.
func (q *Question) field(id string) (f *QuestionField, other bool) {
	for i := range q.Fields {
		if q.Fields[i].ID == id {
			return &q.Fields[i], false
		}
		if o := q.Fields[i].Other; o != nil && o.ID == id {
			return &q.Fields[i], true
		}
	}
	return nil, false
}

// Text is the question as one line: an MCP server's message, else the
// first field's question with the count of the others.
func (q *Question) Text() string {
	if q == nil {
		return ""
	}
	if q.Message != "" {
		return q.Message
	}
	if len(q.Fields) == 0 {
		return ""
	}
	t := q.Fields[0].Question
	if t == "" {
		t = q.Fields[0].Title
	}
	if n := len(q.Fields) - 1; n > 0 {
		t += fmt.Sprintf(" (+%d)", n)
	}
	return t
}

// ValidateAnswer checks an answer against the question and returns it as
// it goes to the agent: every key a field or its Other, every value of
// the field's kind (a choice one of its options' values), every required
// field given. Empty text is left out.
func (q *Question) ValidateAnswer(content map[string]any) (map[string]any, error) {
	out := map[string]any{}
	if q.synthetic() {
		// accept goes on (or says the page was opened): nothing to send
		// but the action
		for id := range content {
			if id != q.Fields[0].ID {
				return nil, fmt.Errorf("no field %q", id)
			}
		}
		return out, nil
	}
	for _, id := range slices.Sorted(maps.Keys(content)) {
		v := content[id]
		f, other := q.field(id)
		if f == nil {
			return nil, fmt.Errorf("no field %q", id)
		}
		kind := f.Kind
		if other {
			kind = FieldText
		}
		switch kind {
		case FieldText:
			s, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("%s: want text", id)
			}
			if strings.TrimSpace(s) != "" {
				out[id] = s
			}
		case FieldChoice:
			s, ok := v.(string)
			if !ok || !f.hasValue(s) {
				return nil, fmt.Errorf("%s: %v is not one of its options", id, v)
			}
			out[id] = s
		case FieldMulti:
			var vals []string
			switch x := v.(type) {
			case []string:
				vals = x
			case []any:
				for _, e := range x {
					s, ok := e.(string)
					if !ok {
						return nil, fmt.Errorf("%s: want a list of options", id)
					}
					vals = append(vals, s)
				}
			default:
				return nil, fmt.Errorf("%s: want a list of options", id)
			}
			picked := []string{}
			for _, s := range vals {
				if !f.hasValue(s) {
					return nil, fmt.Errorf("%s: %q is not one of its options", id, s)
				}
				if !slices.Contains(picked, s) {
					picked = append(picked, s)
				}
			}
			out[id] = picked
		case FieldBool:
			b, ok := v.(bool)
			if !ok {
				return nil, fmt.Errorf("%s: want true or false", id)
			}
			out[id] = b
		case FieldNumber:
			n, ok := number(v)
			if !ok {
				return nil, fmt.Errorf("%s: want a number", id)
			}
			out[id] = n
		}
	}
	for _, f := range q.Fields {
		if _, ok := out[f.ID]; f.Required && !ok {
			return nil, fmt.Errorf("%s: an answer is required", f.ID)
		}
	}
	return out, nil
}

func number(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, !math.IsNaN(x) && !math.IsInf(x, 0)
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	}
	return 0, false
}

func (f *QuestionField) hasValue(v string) bool {
	return slices.ContainsFunc(f.Options, func(o QuestionOption) bool { return o.Value == v })
}

func (f *QuestionField) label(v string) string {
	for _, o := range f.Options {
		if o.Value == v {
			return o.Label
		}
	}
	return v
}

// AnswerText says an answer in words, field by field in the question's
// order: the labels of the options chosen (not agy's numbers), then the
// text given besides as a quoted note: “Per order · “keep invoice.ts””.
func (q *Question) AnswerText(content map[string]any) string {
	if q == nil {
		return ""
	}
	switch {
	case q.Link != nil:
		return "opened " + q.Link.Host
	case q.Confirmation():
		return "continue"
	}
	var parts []string
	for _, f := range q.Fields {
		var words []string
		switch v := content[f.ID].(type) {
		case string:
			if f.Kind == FieldChoice {
				words = append(words, f.label(v))
			} else if v != "" {
				words = append(words, v)
			}
		case []any:
			for _, e := range v {
				if s, ok := e.(string); ok {
					words = append(words, f.label(s))
				}
			}
		case []string:
			for _, s := range v {
				words = append(words, f.label(s))
			}
		case bool:
			words = append(words, map[bool]string{true: "yes", false: "no"}[v])
		case float64:
			words = append(words, fmt.Sprint(v))
		case nil:
		default:
			words = append(words, fmt.Sprint(v))
		}
		said := strings.Join(words, ", ")
		if f.Other != nil {
			if s, ok := content[f.Other.ID].(string); ok && strings.TrimSpace(s) != "" {
				// Beside a pick the text is a note to it, quoted (boards
				// 317, 931); alone it is the answer.
				if said != "" {
					said += " · “" + strings.TrimSpace(s) + "”"
				} else {
					said = strings.TrimSpace(s)
				}
			}
		}
		if said != "" {
			parts = append(parts, said)
		}
	}
	return strings.Join(parts, "; ")
}
