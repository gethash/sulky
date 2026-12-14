package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/msg"
)

func TestShellLine(t *testing.T) {
	got := shellLine([]string{"/bin/code", "/w/my repo", "--goto", "/w/it's.go:3", "plain"})
	if want := `/bin/code '/w/my repo' --goto '/w/it'\''s.go:3' plain`; got != want {
		t.Errorf("%s, want %s", got, want)
	}
}

// ws open runs the command the daemon built, reports a failure of it and
// the lack of an editor, and leaves an older daemon's answer (no command,
// no message) to the VS Code guess.
func TestOpenWith(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran")
	ok := filepath.Join(dir, "ok")
	os.WriteFile(ok, []byte("#!/bin/sh\necho \"$@\" > "+marker+"\n"), 0o755)
	if err := openWith(api.WorkspaceOpenResult{Argv: []string{ok, "a", "b"}, Editor: "Fake"}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(marker); string(b) != "a b\n" {
		t.Errorf("the editor was started with %q", b)
	}
	bad := filepath.Join(dir, "bad")
	os.WriteFile(bad, []byte("#!/bin/sh\necho no window >&2\nexit 3\n"), 0o755)
	if err := openWith(api.WorkspaceOpenResult{Argv: []string{bad}, Editor: "Fake"}); err == nil || !strings.Contains(err.Error(), "Fake") || !strings.Contains(err.Error(), "no window") {
		t.Errorf("failing editor: %v", err)
	}
	if err := openWith(api.WorkspaceOpenResult{Argv: []string{filepath.Join(dir, "gone")}, Editor: "Fake", Target: "/w"}); err == nil || !strings.Contains(err.Error(), "open /w yourself") {
		t.Errorf("missing editor program: %v", err)
	}
	if err := openWith(api.WorkspaceOpenResult{Msg: msg.New(msg.NoEditor), Note: "no editor found – x"}); err == nil || !strings.Contains(err.Error(), "no editor found") {
		t.Errorf("no editor: %v", err)
	}
}
