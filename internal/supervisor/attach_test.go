package supervisor

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/attention"
)

func blocksOf(t *testing.T, text string, atts []attention.Attachment, caps acp.PromptCaps, roots ...string) ([]acp.ContentBlock, error) {
	t.Helper()
	prep, err := prepareAttachments(atts, attachEnv{roots: roots})
	if err != nil {
		return nil, err
	}
	return promptBlocks(text, prep, caps)
}

func TestPromptBlocks(t *testing.T) {
	ws, out := t.TempDir(), t.TempDir()
	write := func(dir, name string, b []byte) string {
		p := filepath.Join(dir, name)
		os.WriteFile(p, b, 0o644)
		return p
	}
	page := write(ws, "page.html", []byte("<h1>hi</h1>"))
	bin := write(ws, "logo.bin", []byte{0, 1, 2})
	small := write(ws, "small.png", []byte("\x89PNG small"))
	big := write(ws, "big.png", bytes.Repeat([]byte("x"), base64.StdEncoding.DecodedLen(MaxImage)+10))
	img := write(out, "shot 1.png", []byte("\x89PNG fake"))
	note := write(out, "note.txt", []byte("hello"))
	blob := write(out, "data.bin", []byte{0, 1, 2})
	secret := write(out, "credentials", []byte("SECRET"))
	all := acp.PromptCaps{Image: true, EmbeddedContext: true}

	blocks, err := blocksOf(t, "look", []attention.Attachment{{Path: page}, {Path: bin}, {Path: small}, {Path: big}, {Path: img}, {Path: note}, {Data: []byte("pasted"), Name: "clip.txt"}}, all, ws)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, b := range blocks {
		got = append(got, b.Type+":"+b.Label())
	}
	want := "text:text resource_link:page.html resource_link:logo.bin image:small.png resource_link:big.png image:shot 1.png resource:note.txt resource:clip.txt"
	if strings.Join(got, " ") != want {
		t.Fatalf("blocks:\n%s\nwant\n%s", strings.Join(got, " "), want)
	}
	if blocks[6].Resource.Text != "hello" || blocks[5].MimeType != "image/png" || blocks[5].Data == "" {
		t.Fatalf("content: %+v %+v", blocks[5], blocks[6])
	}

	// A symlink inside the workspace stays a link: its target (outside) is
	// never read, whatever its name says.
	os.Symlink(secret, filepath.Join(ws, "notes.md"))
	os.Symlink(secret, filepath.Join(ws, "shot.png"))
	blocks, err = blocksOf(t, "", []attention.Attachment{{Path: filepath.Join(ws, "notes.md")}, {Path: filepath.Join(ws, "shot.png")}}, all, ws)
	if err != nil || blocks[0].Type != "resource_link" || blocks[1].Type != "resource_link" {
		t.Fatalf("symlinks inside: %+v %v", blocks, err)
	}
	for _, b := range blocks {
		if strings.Contains(b.Data, base64.StdEncoding.EncodeToString([]byte("SECRET"))) || b.Resource != nil {
			t.Fatalf("a symlink's target was read: %+v", b)
		}
	}

	for name, c := range map[string]struct {
		atts []attention.Attachment
		caps acp.PromptCaps
		want string
	}{
		"relative":       {[]attention.Attachment{{Path: "note.txt"}}, all, "absolute"},
		"missing":        {[]attention.Attachment{{Path: filepath.Join(out, "nope")}}, all, "no such file"},
		"binary outside": {[]attention.Attachment{{Path: blob}}, all, "only images and text"},
		"big outside":    {[]attention.Attachment{{Path: write(out, "big.txt", bytes.Repeat([]byte("a"), MaxEmbedded+1))}}, all, "over"},
		"big image":      {[]attention.Attachment{{Path: write(out, "big.png", bytes.Repeat([]byte("x"), MaxImage))}}, all, "over"},
		"no images":      {[]attention.Attachment{{Path: img}}, acp.PromptCaps{EmbeddedContext: true}, "does not take images"},
		"no embedding":   {[]attention.Attachment{{Path: note}}, acp.PromptCaps{Image: true}, "embedded"},
		"too big pasted": {[]attention.Attachment{{Data: make([]byte, MaxEmbedded+1), MimeType: "text/plain"}}, all, "over"},
		"total":          {[]attention.Attachment{{Data: bytes.Repeat([]byte("<"), MaxEmbedded), Name: "a"}, {Data: bytes.Repeat([]byte("<"), MaxEmbedded), Name: "b"}, {Data: bytes.Repeat([]byte("<"), MaxEmbedded), Name: "c"}, {Data: bytes.Repeat([]byte("<"), MaxEmbedded), Name: "d"}}, all, "over 20 MB"},
		"empty":          {nil, all, "nothing to send"},
		"fifo":           {[]attention.Attachment{{Path: fifo(t, out)}}, all, "regular"},
	} {
		text := "x"
		if name == "empty" {
			text = ""
		}
		if _, err := blocksOf(t, text, c.atts, c.caps, ws); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}

	// a link is fine for any agent: it is part of every ACP agent's prompt
	if _, err := blocksOf(t, "", []attention.Attachment{{Path: page}}, acp.PromptCaps{}, ws); err != nil {
		t.Fatal(err)
	}
	// the workspace reached through a symlink still counts as inside
	link := filepath.Join(t.TempDir(), "ws")
	os.Symlink(ws, link)
	if b, err := blocksOf(t, "", []attention.Attachment{{Path: filepath.Join(ws, "page.html")}}, all, link); err != nil || b[0].Type != "resource_link" {
		t.Fatalf("symlinked root: %+v %v", b, err)
	}
}

func fifo(t *testing.T, dir string) string {
	p := filepath.Join(dir, "pipe.txt")
	if err := mkfifo(p); err != nil {
		t.Skip("no mkfifo:", err)
	}
	return p
}

func mkfifo(p string) error { return syscall.Mkfifo(p, 0o644) }

// TestAttachmentRange: a line range goes as just those lines, embedded
// with the range in the uri's fragment, after a text for the agent alone
// naming it; to an agent without embedded files (or for a workspace file
// it cannot read without following a link) a link with the range in both
// the fragment and the name; refusals.
func TestAttachmentRange(t *testing.T) {
	ws, out := t.TempDir(), t.TempDir()
	src := filepath.Join(ws, "main.go")
	os.WriteFile(src, []byte("a\nb\nc\nd\n"), 0o644)
	far := filepath.Join(out, "notes.txt")
	os.WriteFile(far, []byte("one\ntwo\nthree\nfour"), 0o644)
	img := filepath.Join(ws, "shot.png")
	os.WriteFile(img, []byte("\x89PNG"), 0o644)
	link := filepath.Join(ws, "link.go")
	os.Symlink(far, link)
	all := acp.PromptCaps{Image: true, EmbeddedContext: true}

	blocks, err := blocksOf(t, "", []attention.Attachment{
		{Path: src, Range: &attention.AttachmentRange{From: 2, To: 3}},
		{Path: src, Range: &attention.AttachmentRange{From: 4}},
		{Path: far, Range: &attention.AttachmentRange{From: 2, To: 9}},
		{Path: link, Range: &attention.AttachmentRange{From: 1, To: 2}},
	}, all, ws)
	if err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 7 {
		t.Fatalf("blocks: %+v", blocks)
	}
	agentOnly := func(b acp.ContentBlock, text string) bool {
		return b.Type == "text" && b.Text == text && b.Annotations != nil && fmt.Sprint(b.Annotations.Audience) == "[assistant]"
	}
	if !agentOnly(blocks[0], "main.go lines 2-3") {
		t.Fatalf("range text: %+v", blocks[0])
	}
	if b := blocks[1]; b.Type != "resource" || b.Resource.Text != "b\nc\n" || !strings.HasSuffix(b.Resource.URI, "/main.go#L2-L3") || !strings.HasPrefix(b.Resource.URI, "file://") || b.Label() != "main.go:2-3" {
		t.Fatalf("embedded lines: %+v (%s)", b.Resource, b.Label())
	}
	if !agentOnly(blocks[2], "main.go line 4") || blocks[3].Resource.Text != "d\n" || !strings.HasSuffix(blocks[3].Resource.URI, "#L4-L4") {
		t.Fatalf("one line: %+v %+v", blocks[2], blocks[3].Resource)
	}
	// Past the end: cut at the last line, and the uri says so.
	if b := blocks[5]; !agentOnly(blocks[4], far+" lines 2-4") || b.Resource.Text != "two\nthree\nfour" || !strings.HasSuffix(b.Resource.URI, "/notes.txt#L2-L4") {
		t.Fatalf("lines from outside: %+v %+v", blocks[4], b.Resource)
	}
	// A symlink in the workspace is never followed here: the agent gets a
	// link and reads it under its own permissions.
	if b := blocks[6]; b.Type != "resource_link" || b.Name != "link.go:1-2" || !strings.HasSuffix(b.URI, "/link.go#L1-L2") {
		t.Fatalf("symlink in the workspace: %+v", b)
	}

	// An agent that takes no embedded files gets the link for a file in
	// the workspace and a refusal for one from elsewhere.
	blocks, err = blocksOf(t, "x", []attention.Attachment{{Path: src, Range: &attention.AttachmentRange{From: 2, To: 9}}}, acp.PromptCaps{}, ws)
	if err != nil || len(blocks) != 2 {
		t.Fatalf("without embedded files: %+v %v", blocks, err)
	}
	if b := blocks[1]; b.Type != "resource_link" || b.Name != "main.go:2-4" || !strings.HasSuffix(b.URI, "/main.go#L2-L4") {
		t.Fatalf("link to lines: %+v", b)
	}
	if _, err := blocksOf(t, "x", []attention.Attachment{{Path: far, Range: &attention.AttachmentRange{From: 1}}}, acp.PromptCaps{}, ws); err == nil {
		t.Error("lines from outside to an agent without embedded files: accepted")
	}

	for name, a := range map[string]attention.Attachment{
		"no range":                       {Path: src, Range: &attention.AttachmentRange{From: 3, To: 2}},
		"line 0":                         {Path: src, Range: &attention.AttachmentRange{From: 0, To: 2}},
		"an image":                       {Path: img, Range: &attention.AttachmentRange{From: 1}},
		"past the end":                   {Path: far, Range: &attention.AttachmentRange{From: 5}},
		"past the end, in the workspace": {Path: src, Range: &attention.AttachmentRange{From: 5}},
		"pasted content":                 {Data: []byte("x"), Name: "x.txt", Range: &attention.AttachmentRange{From: 1}},
	} {
		if _, err := blocksOf(t, "x", []attention.Attachment{a}, all, ws); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// TestAttachmentTerminal: a terminal's last lines go as text without the
// PTY's escape sequences, under a line naming it, its state and the
// count; as plain text to an agent that takes no embedded files; only a
// terminal of the session's workspace.
func TestAttachmentTerminal(t *testing.T) {
	code := 1
	terms := map[string]TerminalOutput{
		"w1:run":   {WorkspaceID: "w1", Name: "run", ExitCode: &code, Output: []byte("\x1b[32mok\x1b[0m one\r\ntwo\r\n\x1b]0;title\x07three\r\nload 10%\rload 100%\r\nfailed\r\n")},
		"w1:shell": {WorkspaceID: "w1", Name: "shell", Running: true, Output: []byte("$ ls\r\n")},
		"w2:run":   {WorkspaceID: "w2", Name: "run"},
	}
	env := attachEnv{wsID: "w1", terminal: func(id string) (TerminalOutput, error) {
		o, ok := terms[id]
		if !ok {
			return o, os.ErrNotExist
		}
		return o, nil
	}}
	blocksFor := func(caps acp.PromptCaps, atts ...attention.Attachment) ([]acp.ContentBlock, error) {
		prep, err := prepareAttachments(atts, env)
		if err != nil {
			return nil, err
		}
		return promptBlocks("look", prep, caps)
	}
	blocks, err := blocksFor(acp.PromptCaps{EmbeddedContext: true},
		attention.Attachment{Terminal: &attention.AttachmentTerminal{ID: "w1:run", Lines: 3}},
		attention.Attachment{Terminal: &attention.AttachmentTerminal{ID: "w1:shell"}})
	if err != nil {
		t.Fatal(err)
	}
	if b := blocks[1]; b.Type != "resource" || b.Resource.URI != "terminal:///run" || b.Label() != "run" ||
		b.Resource.Text != "run · exit 1 · last 3 lines\nthree\nload 100%\nfailed\n" {
		t.Fatalf("terminal: %+v %q", b, b.Resource.Text)
	}
	if got := blocks[2].Resource.Text; got != "shell · running · last 1 line\n$ ls\n" {
		t.Fatalf("running terminal: %q", got)
	}
	plain, err := blocksFor(acp.PromptCaps{}, attention.Attachment{Terminal: &attention.AttachmentTerminal{ID: "w1:run", Lines: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if b := plain[1]; b.Type != "text" || b.Text != "run · exit 1 · last 1 line\nfailed\n" {
		t.Fatalf("as text: %+v", b)
	}
	for name, a := range map[string]attention.Attachment{
		"another workspace": {Terminal: &attention.AttachmentTerminal{ID: "w2:run"}},
		"unknown":           {Terminal: &attention.AttachmentTerminal{ID: "w1:nope"}},
		"too many lines":    {Terminal: &attention.AttachmentTerminal{ID: "w1:run", Lines: MaxTerminalLines + 1}},
		"with a path":       {Path: "/tmp/x", Terminal: &attention.AttachmentTerminal{ID: "w1:run"}},
	} {
		if _, err := blocksFor(acp.PromptCaps{EmbeddedContext: true}, a); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := prepareAttachments([]attention.Attachment{{Terminal: &attention.AttachmentTerminal{ID: "w1:run"}}}, attachEnv{wsID: "w1"}); err == nil {
		t.Error("read without terminals")
	}
}

func TestTerminalText(t *testing.T) {
	for _, c := range []struct {
		raw  string
		n    int
		want string
		got  int
	}{
		{"", 5, "", 0},
		{"a\r\nb\r\nc", 2, "b\nc\n", 2},
		{"\x1b[1;31mred\x1b[m\n", 5, "red\n", 1},
		{"abc\b\bX\n", 5, "aX\n", 1},
		{"tab\there\x1b]8;;http://x\x1b\\link\x1b]8;;\x1b\\\n", 5, "tab\therelink\n", 1},
		{"\x1b[", 5, "", 0},
		// a program's \r\n through the PTY's ONLCR: still one line end
		{"ready\r\r\nnext\r\n", 5, "ready\nnext\n", 2},
		{"10%\r50%\r\r100%\n", 5, "100%\n", 1},
	} {
		got, n := TerminalText([]byte(c.raw), c.n)
		if got != c.want || n != c.got {
			t.Errorf("%q: %q %d, want %q %d", c.raw, got, n, c.want, c.got)
		}
	}
}

// A file in the workspace's .sulky/uploads (what a client sent with
// upload.*) always goes as a link, whatever it is: a PDF or a binary, but
// also a small picture, which elsewhere in the workspace would be read into
// the prompt. A file from outside the workspace is still refused unless
// it is a picture or text.
func TestUploadedFilesGoAsLinks(t *testing.T) {
	ws, out := t.TempDir(), t.TempDir()
	dir := filepath.Join(ws, ".sulky", "uploads")
	os.MkdirAll(dir, 0o700)
	pdf := filepath.Join(dir, "abcdef-paper.pdf")
	pic := filepath.Join(dir, "abcdef-shot.png")
	tarball := filepath.Join(dir, "abcdef-shots.tar")
	os.WriteFile(pdf, []byte("%PDF-1.7\x00\x01"), 0o600)
	os.WriteFile(pic, []byte("\x89PNG small"), 0o600)
	os.WriteFile(tarball, bytes.Repeat([]byte{0}, 2048), 0o600)
	elsewhere := filepath.Join(ws, "small.png")
	os.WriteFile(elsewhere, []byte("\x89PNG small"), 0o644)
	outsidePDF := filepath.Join(out, "paper.pdf")
	os.WriteFile(outsidePDF, []byte("%PDF-1.7\x00\x01"), 0o644)
	all := acp.PromptCaps{Image: true, EmbeddedContext: true}

	blocks, err := blocksOf(t, "", []attention.Attachment{{Path: pdf}, {Path: pic}, {Path: tarball}, {Path: elsewhere}}, all, ws)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, b := range blocks {
		got = append(got, b.Type+":"+b.Label())
	}
	if want := "resource_link:abcdef-paper.pdf resource_link:abcdef-shot.png resource_link:abcdef-shots.tar image:small.png"; strings.Join(got, " ") != want {
		t.Fatalf("blocks %q, want %q", strings.Join(got, " "), want)
	}
	if blocks[0].Size != 10 || !strings.HasSuffix(blocks[0].URI, "/.sulky/uploads/abcdef-paper.pdf") {
		t.Errorf("link: %+v", blocks[0])
	}
	// The same file in some other .sulky folder is no upload.
	if _, err := blocksOf(t, "", []attention.Attachment{{Path: outsidePDF}}, all, ws); err == nil {
		t.Error("a PDF from outside the workspace was taken")
	}
}
