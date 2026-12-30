package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestIsRemote: the decision part of daemonRemote — the socket override and
// the two machine ids.
func TestIsRemote(t *testing.T) {
	for _, c := range []struct {
		name              string
		overridden        bool
		daemonID, localID string
		want              bool
	}{
		{"default socket", false, "", "", false},
		{"default socket with ids", false, "abc", "def", false},
		{"same machine", true, "abc", "abc", false},
		{"different machines", true, "abc", "def", true},
		{"daemon id missing", true, "", "abc", true},
		{"local id missing", true, "abc", "", true},
		{"both ids missing", true, "", "", true},
	} {
		if got := isRemote(c.overridden, c.daemonID, c.localID); got != c.want {
			t.Errorf("%s: isRemote(%v, %q, %q) = %v, want %v", c.name, c.overridden, c.daemonID, c.localID, got, c.want)
		}
	}
}

// TestAttachments: --attach paths go as absolute paths to a daemon on this
// machine and as the files' content to one on another machine.
func TestAttachments(t *testing.T) {
	dir := t.TempDir()
	text := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(text, []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	png := filepath.Join(dir, "pic.png")
	pngData := append([]byte("\x89PNG\r\n\x1a\n"), []byte("IHDR")...)
	if err := os.WriteFile(png, pngData, 0o644); err != nil {
		t.Fatal(err)
	}

	// Local: absolute paths, the daemon reads them.
	atts, err := attachments([]string{text, png}, false)
	if err != nil {
		t.Fatal(err)
	}
	if atts[0].Path != text || atts[0].Data != nil || atts[1].Path != png || atts[1].Data != nil {
		t.Errorf("local attachments = %+v, want absolute paths and no content", atts)
	}

	// Remote: the content, named by the file's base.
	atts, err = attachments([]string{text, png}, true)
	if err != nil {
		t.Fatal(err)
	}
	if atts[0].Path != "" || string(atts[0].Data) != "hello\n" || atts[0].MimeType != "text/plain" || atts[0].Name != "note.txt" {
		t.Errorf("remote text attachment = %+v", atts[0])
	}
	if atts[1].Path != "" || string(atts[1].Data) != string(pngData) || atts[1].MimeType != "image/png" || atts[1].Name != "pic.png" {
		t.Errorf("remote image attachment = %+v", atts[1])
	}

	// A folder cannot be sent.
	if _, err := attachments([]string{dir}, true); err == nil || !strings.Contains(err.Error(), "folders cannot be sent") {
		t.Errorf("folder: err = %v, want the folders refusal", err)
	}
}
