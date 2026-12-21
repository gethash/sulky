package attention

import (
	"encoding/json"
	"strings"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/eventlog"
)

// Frame is one envelope's frame, decoded once for everyone who reads it:
// the fold, the transcript, CommandFacts and the supervisor's live events.
// A frame that carries a large tool output would otherwise be decoded
// again by each of them. Every piece is decoded on first use and is
// exactly what decoding the raw frame on its own gives (ChunkOf,
// FrameFiles, ToolOutput); Fold fills in what it decoded anyway
// (Result.Frame).
//
// A Frame belongs to the goroutine that folds the envelope. What it
// returns is shared between its readers: read it, never change it.
type Frame struct {
	raw json.RawMessage

	msg    *acp.Message
	msgErr error
	msgSet bool

	// upd is the session update of a session/update or child_update as
	// the frame has it, before the fold's own changes (a rejected call
	// that the agent completed counts as failed there).
	upd    acp.SessionUpdate
	updOK  bool
	updSet bool

	text    string // upd.ContentText()
	textSet bool

	files    []acp.Location
	filesSet bool

	out    frameOutput
	outSet bool

	prompt *acp.PromptRef // a session/prompt's params, as the fold decoded them
}

type frameOutput struct {
	text     string
	appendTo bool
	ok       bool
}

// NewFrame returns the frame of raw, decoded as it is read.
func NewFrame(raw json.RawMessage) *Frame { return &Frame{raw: raw} }

// FrameOf returns the frame Fold decoded for e (r is what folding e
// returned), or a new one for a Result that did not come from Fold.
func FrameOf(e eventlog.Envelope, r Result) *Frame {
	if r.Frame != nil {
		return r.Frame
	}
	return NewFrame(e.Frame)
}

// Message returns the frame as a JSON-RPC message (acp.Parse).
func (f *Frame) Message() (*acp.Message, error) {
	if !f.msgSet {
		f.msg, f.msgErr = acp.Parse(f.raw)
		f.msgSet = true
	}
	return f.msg, f.msgErr
}

func (f *Frame) setMessage(m *acp.Message, err error) {
	f.msg, f.msgErr, f.msgSet = m, err, true
}

// Update returns the session update a session/update carries, or the one
// OpenCode's child_update wraps; ok is false for other frames and for an
// update that does not decode whole (the part that did is returned).
func (f *Frame) Update() (acp.SessionUpdate, bool) {
	if !f.updSet {
		f.updSet = true
		if m, err := f.Message(); err == nil {
			f.upd, f.updOK = frameUpdate(m)
		}
	}
	return f.upd, f.updOK
}

// setUpdate takes the update the fold decoded whole from params whose
// update decoded too (what frameUpdate gives then).
func (f *Frame) setUpdate(u acp.SessionUpdate) {
	f.upd, f.updOK, f.updSet = u, true, true
}

// sameUpdate reports whether content and locations are the update's own
// (the fold's copy of the update shares them), so what the frame decoded
// of them holds for the fold's copy too.
func (f *Frame) sameUpdate(content, locations json.RawMessage) bool {
	return f != nil && f.updSet && f.updOK && sameBytes(content, f.upd.Content) && sameBytes(locations, f.upd.Locations)
}

func sameBytes(a, b json.RawMessage) bool {
	return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0])
}

// contentText is the update's ContentText.
func (f *Frame) contentText() string {
	if !f.textSet {
		u, _ := f.Update()
		f.text, f.textSet = u.ContentText(), true
	}
	return f.text
}

// Chunk returns a message or thought chunk's text and its messageId
// (ChunkOf).
func (f *Frame) Chunk() (text, msgID string) {
	if _, err := f.Message(); err != nil {
		return "", ""
	}
	u, _ := f.Update()
	return f.contentText(), u.MessageID
}

// Files returns the files a tool call frame names (FrameFiles).
func (f *Frame) Files() []acp.Location {
	if f.filesSet {
		return f.files
	}
	f.filesSet = true
	m, err := f.Message()
	if err != nil {
		return nil
	}
	var content, locations json.RawMessage
	switch m.Method {
	case acp.MethodRequestPermission:
		var p acp.RequestPermissionParams
		if json.Unmarshal(m.Params, &p) != nil {
			return nil
		}
		content, locations = p.ToolCall.Content, p.ToolCall.Locations
	case acp.MethodSessionUpdate, acp.MethodChildUpdate:
		u, ok := f.Update()
		if !ok {
			return nil
		}
		content, locations = u.Content, u.Locations
	}
	if len(content) == 0 && len(locations) == 0 {
		return nil
	}
	f.files = acp.ToolLocations(content, locations)
	return f.files
}

// Output returns the tool output the frame carries (ToolOutput).
func (f *Frame) Output() (text string, appendTo, ok bool) {
	if !f.outSet {
		f.out, f.outSet = f.output(), true
	}
	return f.out.text, f.out.appendTo, f.out.ok
}

func (f *Frame) output() frameOutput {
	if _, err := f.Message(); err != nil {
		return frameOutput{}
	}
	u, ok := f.Update()
	if !ok {
		return frameOutput{}
	}
	switch u.SessionUpdate {
	case "tool_call":
		if u.Status != "completed" && u.Status != "failed" {
			return frameOutput{}
		}
	case "tool_call_update":
	default:
		return frameOutput{}
	}
	if t, ok := contentText(u.Content); ok && !describes(u.RawInput, t) {
		return frameOutput{dropCwdReset(unfence(t)), false, true}
	}
	if t, ok := rawOutputText(u.RawOutput); ok {
		return frameOutput{dropCwdReset(unfence(t)), false, true}
	}
	// Codex' terminal output: terminal_output, and from codex-acp 2.13.0 on
	// terminal_output_delta, each a piece to add.
	var meta struct {
		Out *struct {
			Data string `json:"data"`
		} `json:"terminal_output"`
		Delta *struct {
			Data string `json:"data"`
		} `json:"terminal_output_delta"`
	}
	if json.Unmarshal(u.Meta, &meta) == nil {
		for _, o := range []*struct {
			Data string `json:"data"`
		}{meta.Out, meta.Delta} {
			if o != nil && o.Data != "" {
				return frameOutput{o.Data, true, true}
			}
		}
	}
	return frameOutput{}
}

// Prompt returns the text a session/prompt's person wrote: its text
// blocks, without those sulky added for the agent alone. Only the type,
// text and annotations of the blocks are decoded, not an image's data.
func (f *Frame) Prompt() string {
	m, err := f.Message()
	if err != nil {
		return ""
	}
	var parts []string
	if p := f.prompt; p != nil {
		for _, b := range p.Prompt {
			if b.Type == "text" && !b.AgentOnly() {
				parts = append(parts, b.Text)
			}
		}
		return strings.Join(parts, "\n")
	}
	var p struct {
		Prompt []struct {
			Type        string           `json:"type"`
			Text        string           `json:"text"`
			Annotations *acp.Annotations `json:"annotations"`
		} `json:"prompt"`
	}
	_ = json.Unmarshal(m.Params, &p)
	for _, b := range p.Prompt {
		if b.Type == "text" && !(acp.BlockRef{Annotations: b.Annotations}).AgentOnly() {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// toolLocations is acp.ToolLocations of an update the fold reads, taken
// from the frame being folded when the update is its own.
func (s *State) toolLocations(u *acp.SessionUpdate) []acp.Location {
	if s.cur.sameUpdate(u.Content, u.Locations) {
		return s.cur.Files()
	}
	return acp.ToolLocations(u.Content, u.Locations)
}

// contentText is u.ContentText(), taken from the frame being folded when
// the update is its own.
func (s *State) contentText(u *acp.SessionUpdate) string {
	if s.cur.sameUpdate(u.Content, u.Locations) {
		return s.cur.contentText()
	}
	return u.ContentText()
}
