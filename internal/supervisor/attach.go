package supervisor

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/upload"
)

// Limits for attachments, on the size as sent (base64, JSON escapes):
// every prompt frame lands in the session's log and must stay well under
// shim.MaxFrame; 5 MB is also what providers accept per image.
const (
	MaxImage       = 5 << 20
	MaxEmbedded    = 1 << 20
	MaxAttachments = 20 << 20
)

var imageTypes = map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp"}

// prepared is an attachment checked and read: everything but what depends
// on the agent (its prompt capabilities), so a bad path fails before a
// session is started for it.
type prepared struct {
	block acp.ContentBlock
	needs string // "image", "embedded" or "" (a link: every agent takes it)
	// fallback goes instead of block to an agent that does not take what
	// block needs (a terminal's lines as plain text, a link to a range).
	fallback *acp.ContentBlock
	// label goes before block (not before fallback): a text for the agent
	// alone, such as the line range the block holds.
	label *acp.ContentBlock
}

// attachEnv is what attachments are read against: the directories that
// count as the workspace, and its terminals.
type attachEnv struct {
	roots []string
	wsID  string
	// terminal reads a terminal's state and buffered output (nil: there
	// are none to read).
	terminal func(id string) (TerminalOutput, error)
}

// TerminalOutput is a terminal as an attachment reads it: its workspace,
// name, whether it still runs (else its exit code) and its buffered
// output as the PTY wrote it.
type TerminalOutput struct {
	WorkspaceID string
	Name        string
	Running     bool
	ExitCode    *int
	Output      []byte
}

// Lines of a terminal attachment: the default and the most.
const (
	TerminalLines    = 100
	MaxTerminalLines = 2000
)

// prepareAttachments checks and reads attachments:
//   - a file named inside the workspace (roots) goes as a resource_link:
//     the agent reads it itself, under its own permissions. A file in
//     .sulky/uploads, which a client sent with upload.*, always does, a
//     picture too. The path as
//     given decides, so a symlink in the workspace stays a link and its
//     target is never read here. A small image there goes as the image.
//   - an image from elsewhere, or pasted, as an image block;
//   - a text file from elsewhere, or pasted text, embedded as a resource;
//   - a line range of a text file goes as just those lines, embedded
//     (uri file://<path>#L<from>-L<to>), after a text naming the range
//     for the agent alone; in the workspace a link to the range is the
//     fallback (prepareRange);
//   - a terminal's last lines are embedded as text, read now;
//   - anything else is refused.
func prepareAttachments(atts []attention.Attachment, env attachEnv) ([]prepared, error) {
	var out []prepared
	total := 0
	for _, a := range atts {
		p, err := prepare(a, env)
		if err != nil {
			return nil, err
		}
		b, _ := json.Marshal(p.block)
		if total += len(b); total > MaxAttachments {
			return nil, fmt.Errorf("attachments over %d MB in one prompt", MaxAttachments>>20)
		}
		out = append(out, p)
	}
	return out, nil
}

// promptBlocks puts the text and the prepared attachments together, refusing
// what the agent did not announce it takes.
func promptBlocks(text string, atts []prepared, caps acp.PromptCaps) ([]acp.ContentBlock, error) {
	var out []acp.ContentBlock
	if text != "" {
		out = append(out, acp.TextBlock(text))
	}
	for _, p := range atts {
		switch {
		case p.needs == "image" && !caps.Image:
			return nil, fmt.Errorf("image %s: this agent does not take images", p.block.Label())
		case p.needs == "embedded" && !caps.EmbeddedContext && p.fallback != nil:
			out = append(out, *p.fallback)
			continue
		case p.needs == "embedded" && !caps.EmbeddedContext:
			return nil, fmt.Errorf("attachment %s: this agent does not take embedded files; put the file into the workspace", p.block.Label())
		}
		if p.label != nil {
			out = append(out, *p.label)
		}
		out = append(out, p.block)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("nothing to send: the prompt has no text and no attachments")
	}
	return out, nil
}

func prepare(a attention.Attachment, env attachEnv) (prepared, error) {
	roots := env.roots
	switch {
	case a.Terminal != nil && (a.Path != "" || len(a.Data) > 0 || a.Range != nil):
		return prepared{}, fmt.Errorf("attachment: a terminal goes alone, without a path, data or range")
	case a.Terminal != nil:
		return prepareTerminal(*a.Terminal, env)
	case a.Range != nil && a.Path == "":
		return prepared{}, fmt.Errorf("attachment: a line range needs a file path")
	case a.Path == "":
		return preparePasted(a)
	}
	if !filepath.IsAbs(a.Path) {
		return prepared{}, fmt.Errorf("attachment %s: the path must be absolute", a.Path)
	}
	path := filepath.Clean(a.Path)
	name := filepath.Base(path)
	uri := (&url.URL{Scheme: "file", Path: path}).String()
	mime, isImage := imageTypes[strings.ToLower(filepath.Ext(path))]
	lfi, err := os.Lstat(path)
	if err != nil {
		return prepared{}, fmt.Errorf("attachment: %v", err)
	}
	if r := a.Range; r != nil {
		return prepareRange(path, name, uri, *r, isImage, lfi, roots)
	}
	if inside(path, roots) {
		// A file the client uploaded goes as a link whatever it is, a small
		// picture too: the agent reads it itself, and no copy of it lands in
		// the log.
		if isImage && !uploaded(path, roots) && lfi.Mode().IsRegular() && base64.StdEncoding.EncodedLen(int(lfi.Size())) <= MaxImage {
			if data, err := readMax(path, int64(base64.StdEncoding.DecodedLen(MaxImage)), true); err == nil {
				return imagePrepared(data, mime, uri), nil
			}
		}
		return prepared{block: acp.ContentBlock{Type: "resource_link", URI: uri, Name: name, Size: lfi.Size()}}, nil
	}
	if isImage {
		data, err := readMax(path, int64(base64.StdEncoding.DecodedLen(MaxImage)), false)
		if err != nil {
			return prepared{}, fmt.Errorf("image %s: %v", name, err)
		}
		return imagePrepared(data, mime, uri), nil
	}
	data, err := readMax(path, MaxEmbedded, false)
	if err != nil {
		return prepared{}, fmt.Errorf("attachment %s (outside the workspace): %v", name, err)
	}
	return textPrepared(data, uri, name)
}

// prepareRange: some lines of a text file, embedded as a resource that
// holds only those lines (uri file://<path>#L<from>-L<to>), after a text
// block for the agent alone naming the range: no adapter reads just the
// range of a link (Claude and Codex read the whole file, OpenCode attaches
// it), but all of them take embedded lines (D-spike-fork §4). A file in
// the workspace is read without following a symlink; if it cannot be read
// that way (a link, too big, not text), or the agent takes no embedded
// files, it goes as a link with the range in both the fragment (Claude
// reads that) and the name (OpenCode reads that).
func prepareRange(path, name, uri string, r attention.AttachmentRange, isImage bool, lfi os.FileInfo, roots []string) (prepared, error) {
	to := r.To
	if to == 0 {
		to = r.From
	}
	if r.From < 1 || to < r.From {
		return prepared{}, fmt.Errorf("attachment %s: lines %d-%d are no range (1-based, from ≤ to)", name, r.From, r.To)
	}
	if isImage {
		return prepared{}, fmt.Errorf("attachment %s: a line range needs a text file", name)
	}
	in := inside(path, roots)
	link := func(to int) *acp.ContentBlock {
		return &acp.ContentBlock{Type: "resource_link", URI: fmt.Sprintf("%s#L%d-L%d", uri, r.From, to), Name: fmt.Sprintf("%s:%d-%d", name, r.From, to), Size: lfi.Size()}
	}
	data, err := readMax(path, MaxEmbedded, in)
	if err == nil && (bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data)) {
		err = fmt.Errorf("not a text file")
	}
	if err != nil {
		if in {
			return prepared{block: *link(to)}, nil
		}
		return prepared{}, fmt.Errorf("attachment %s (outside the workspace): %v", name, err)
	}
	lines := strings.SplitAfter(string(data), "\n")
	if n := len(lines); n > 0 && lines[n-1] == "" {
		lines = lines[:n-1]
	}
	if r.From > len(lines) {
		return prepared{}, fmt.Errorf("attachment %s: it has no line %d", name, r.From)
	}
	to = min(to, len(lines))
	p := prepared{
		block: acp.ContentBlock{Type: "resource", Resource: &acp.EmbeddedResource{
			URI: fmt.Sprintf("%s#L%d-L%d", uri, r.From, to), MimeType: "text/plain", Text: strings.Join(lines[r.From-1:to], ""),
		}},
		needs: "embedded",
		label: ptr(acp.ForAgent(rangeText(path, roots, r.From, to))),
	}
	if in {
		p.fallback = link(to)
	}
	return p, nil
}

// rangeText names a line range for the agent: "src/main.go lines 15-24"
// (relative to the workspace when the file is in it).
func rangeText(path string, roots []string, from, to int) string {
	shown := path
	for _, r := range roots {
		if rel, err := filepath.Rel(r, path); err == nil && r != "" && !strings.HasPrefix(rel, "..") {
			shown = rel
			break
		}
	}
	if from == to {
		return fmt.Sprintf("%s line %d", shown, from)
	}
	return fmt.Sprintf("%s lines %d-%d", shown, from, to)
}

func ptr[T any](v T) *T { return &v }

// prepareTerminal: the last lines of a terminal of the workspace, as text
// without the PTY's escape sequences, under a line that names it.
func prepareTerminal(t attention.AttachmentTerminal, env attachEnv) (prepared, error) {
	if env.terminal == nil {
		return prepared{}, fmt.Errorf("attachment: terminals cannot be read here")
	}
	n := t.Lines
	switch {
	case n == 0:
		n = TerminalLines
	case n < 0 || n > MaxTerminalLines:
		return prepared{}, fmt.Errorf("attachment: 1 to %d lines of a terminal, not %d", MaxTerminalLines, n)
	}
	out, err := env.terminal(t.ID)
	if err == nil && out.WorkspaceID != env.wsID {
		err = fmt.Errorf("it belongs to another workspace")
	}
	if err != nil {
		return prepared{}, fmt.Errorf("attachment: terminal %s: %v", t.ID, err)
	}
	text, got := TerminalText(out.Output, n)
	state := "running"
	if !out.Running {
		state = "ended"
		if out.ExitCode != nil {
			state = fmt.Sprintf("exit %d", *out.ExitCode)
		}
	}
	unit := "lines"
	if got == 1 {
		unit = "line"
	}
	head := fmt.Sprintf("%s · %s · last %d %s\n", out.Name, state, got, unit)
	// Cut from the start: the newest lines matter most.
	if len(head)+len(text) > MaxEmbedded {
		text = text[len(head)+len(text)-MaxEmbedded:]
		if i := strings.IndexByte(text, '\n'); i >= 0 {
			text = text[i+1:]
		}
		text = strings.ToValidUTF8(text, "")
	}
	uri := "terminal:///" + url.PathEscape(out.Name)
	fallback := acp.TextBlock(head + text)
	return prepared{block: acp.ContentBlock{Type: "resource", Resource: &acp.EmbeddedResource{URI: uri, MimeType: "text/plain", Text: head + text}},
		needs: "embedded", fallback: &fallback}, nil
}

// TerminalText is the last n lines of a PTY's output as plain text:
// escape sequences (colors, cursor moves, titles) dropped, CRLF as LF, and
// of a line rewritten in place after a lone CR (a progress bar) only its
// last state. It also says how many lines it kept.
func TerminalText(raw []byte, n int) (string, int) {
	var lines []string
	var line []rune
	s := string(bytes.ToValidUTF8(raw, []byte("\uFFFD")))
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == 0x1b:
			i = skipEscape(s, i)
			continue
		case c == '\r':
			// CRs before an LF end the line (a program's \r\n comes
			// out of the PTY as \r\r\n); a lone one rewrites it.
			j := i + 1
			for j < len(s) && s[j] == '\r' {
				j++
			}
			if j < len(s) && s[j] == '\n' {
				i = j
				continue
			}
			line = line[:0]
		case c == '\n':
			lines = append(lines, string(line))
			line = line[:0]
		case c == '\t':
			line = append(line, '\t')
		case c == '\b':
			if len(line) > 0 {
				line = line[:len(line)-1]
			}
		case c < 0x20 || c == 0x7f:
		default:
			r, size := utf8.DecodeRuneInString(s[i:])
			line = append(line, r)
			i += size
			continue
		}
		i++
	}
	if len(line) > 0 {
		lines = append(lines, string(line))
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	if len(lines) == 0 {
		return "", 0
	}
	return strings.Join(lines, "\n") + "\n", len(lines)
}

// skipEscape returns the index after the escape sequence at s[i]: CSI
// (ESC [ … final byte), OSC and the like (ESC ] … BEL or ESC \), or ESC
// and one byte.
func skipEscape(s string, i int) int {
	if i+1 >= len(s) {
		return len(s)
	}
	switch s[i+1] {
	case '[':
		for j := i + 2; j < len(s); j++ {
			if s[j] >= 0x40 && s[j] <= 0x7e {
				return j + 1
			}
		}
		return len(s)
	case ']', 'P', '_', '^':
		for j := i + 2; j < len(s); j++ {
			if s[j] == 0x07 {
				return j + 1
			}
			if s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\' {
				return j + 2
			}
		}
		return len(s)
	}
	return i + 2
}

// preparePasted: content the client sent itself.
func preparePasted(a attention.Attachment) (prepared, error) {
	name := a.Name
	if name == "" {
		name = "attachment"
	}
	uri := "attachment:///" + url.PathEscape(name)
	mime := a.MimeType
	if mime == "" {
		mime = http.DetectContentType(a.Data)
	}
	if strings.HasPrefix(mime, "image/") {
		if base64.StdEncoding.EncodedLen(len(a.Data)) > MaxImage {
			return prepared{}, fmt.Errorf("image %s is over %d MB as sent", name, MaxImage>>20)
		}
		return imagePrepared(a.Data, mime, uri), nil
	}
	if len(a.Data) > MaxEmbedded {
		return prepared{}, fmt.Errorf("attachment %s is over %d MB", name, MaxEmbedded>>20)
	}
	return textPrepared(a.Data, uri, name)
}

func imagePrepared(data []byte, mime, uri string) prepared {
	return prepared{block: acp.ContentBlock{Type: "image", MimeType: mime, Data: base64.StdEncoding.EncodeToString(data), URI: uri}, needs: "image"}
}

func textPrepared(data []byte, uri, name string) (prepared, error) {
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return prepared{}, fmt.Errorf("attachment %s: from outside the workspace only images and text files can be sent", name)
	}
	return prepared{block: acp.ContentBlock{Type: "resource", Resource: &acp.EmbeddedResource{URI: uri, MimeType: "text/plain", Text: string(data)}}, needs: "embedded"}, nil
}

// readMax reads a regular file of at most max bytes. It opens once,
// without blocking (a FIFO swapped in must not hang the daemon), checks
// the open file and never reads more than max+1 bytes, whatever the file
// claims its size is. nofollow refuses a symlink (one swapped in after the
// workspace check).
func readMax(path string, max int64, nofollow bool) ([]byte, error) {
	flags := os.O_RDONLY | syscall.O_NONBLOCK
	if nofollow {
		flags |= syscall.O_NOFOLLOW
	}
	f, err := os.OpenFile(path, flags, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, fmt.Errorf("over %s", sizeText(max))
	}
	return data, nil
}

func sizeText(n int64) string {
	if n >= 1<<20 {
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%d KB", n>>10)
}

// uploaded reports whether path lies in the .sulky/uploads folder of one of
// roots: what upload.commit put there.
func uploaded(path string, roots []string) bool {
	var dirs []string
	for _, r := range roots {
		if r != "" {
			dirs = append(dirs, filepath.Join(r, upload.Dir))
		}
	}
	return inside(path, dirs)
}

// inside reports whether path lies under one of roots. The path counts as
// given, so a symlink inside the workspace counts as inside wherever it
// points; for the comparison its directory (not the file) and the roots
// are also taken with symlinks resolved (macOS: /var is /private/var).
func inside(path string, roots []string) bool {
	under := func(root, p string) bool {
		rel, err := filepath.Rel(root, p)
		return err == nil && rel != ".." && !strings.HasPrefix(rel, "../") && !filepath.IsAbs(rel)
	}
	resolved := path
	if dir, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		resolved = filepath.Join(dir, filepath.Base(path))
	}
	for _, r := range roots {
		if r == "" {
			continue
		}
		if under(r, path) {
			return true
		}
		if x, err := filepath.EvalSymlinks(r); err == nil && (under(x, path) || under(x, resolved)) {
			return true
		}
	}
	return false
}
