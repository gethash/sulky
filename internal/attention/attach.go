package attention

import "github.com/gethash/sulky/internal/acp"

// CommandsView is what a client shows for completion: the slash commands
// and skills a running session's agent offers.
type CommandsView struct {
	SessionID string        `json:"session_id"`
	Commands  []acp.Command `json:"commands"`
}

// Attachment is a file or image sent with a prompt. A client names a file
// on the daemon's machine by Path, or sends the content itself (Data with
// MimeType and Name), e.g. a pasted screenshot.
//
// Range narrows a text file (Path) to some of its lines: a file in the
// workspace goes as a link to them, one from elsewhere with just them
// embedded. Terminal (instead of Path or Data) sends the last lines of a
// workspace terminal, read when the prompt goes out.
type Attachment struct {
	Path     string              `json:"path,omitempty"` // absolute
	Data     []byte              `json:"data,omitempty"` // base64 in JSON
	MimeType string              `json:"mime_type,omitempty"`
	Name     string              `json:"name,omitempty"`
	Range    *AttachmentRange    `json:"range,omitempty"`
	Terminal *AttachmentTerminal `json:"terminal,omitempty"`
}

// AttachmentRange is a range of lines, 1-based and inclusive (To 0: just
// From).
type AttachmentRange struct {
	From int `json:"from"`
	To   int `json:"to,omitempty"`
}

// AttachmentTerminal names a terminal of the session's workspace
// (terminal.list's id) and how many of its last lines go (0: 100, at most
// 2000).
type AttachmentTerminal struct {
	ID    string `json:"id"`
	Lines int    `json:"lines,omitempty"`
}
