package tui

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/api"
)

var (
	zed      = api.EditorInfo{ID: "zed", Name: "Zed", Path: "/usr/local/bin/zed"}
	knownEds = []api.EditorInfo{{ID: "vscode", Name: "VS Code"}, {ID: "zed", Name: "Zed"}}
)

// o names the editor the daemon resolved in its flash, and hands over to
// `sulky ws open`, which runs the argv.
func TestOpenInEditorNamesTheEditor(t *testing.T) {
	m, f := setup(t)
	f.data[api.MConfigEditor] = api.EditorConfig{Name: "auto", Resolved: &zed, Available: true, Found: []api.EditorInfo{zed}, Known: knownEds}
	f.data[api.MWorkspaceOpen] = api.WorkspaceOpenResult{Target: "/w", Argv: []string{"zed", "/w"}, Editor: "Zed"}
	var ran [][]string
	m.exec = func(args ...string) *exec.Cmd { ran = append(ran, args); return exec.Command("true") }
	key(t, m, "g") // a snapshot: config.editor is read with it
	selectRef(t, m, "shop/feat")
	key(t, m, "o")
	if len(ran) != 1 || strings.Join(ran[0], " ") != "ws open shop/feat" {
		t.Fatalf("o ran %v", ran)
	}
	if m.flashErr || m.flash != "opened Add the header in Zed" {
		t.Fatalf("flash %q (error %v)", m.flash, m.flashErr)
	}
}

// Without an editor o does nothing but say why, and help does not list it.
func TestOpenInEditorWithoutAnEditor(t *testing.T) {
	m, f := setup(t)
	f.data[api.MConfigEditor] = api.EditorConfig{Name: "auto", Known: knownEds}
	m.exec = func(args ...string) *exec.Cmd { t.Fatalf("ran %v", args); return nil }
	key(t, m, "g")
	selectRef(t, m, "shop/feat")
	n := len(f.find(api.MWorkspaceOpen))
	key(t, m, "o")
	if !m.flashErr || !strings.Contains(m.flash, "no editor found") {
		t.Fatalf("flash %q (error %v)", m.flash, m.flashErr)
	}
	if len(f.find(api.MWorkspaceOpen)) != n {
		t.Fatal("o must not ask workspace.open without an editor")
	}
	key(t, m, "?")
	if v := helpText(m); strings.Contains(v, "open in editor") {
		t.Fatalf("help lists o without an editor:\n%s", v)
	}

	// An editor installed later shows up with the next snapshot.
	f.data[api.MConfigEditor] = api.EditorConfig{Name: "auto", Resolved: &zed, Available: true, Found: []api.EditorInfo{zed}, Known: knownEds}
	key(t, m, "esc", "g", "?")
	if v := helpText(m); !strings.Contains(v, "open in editor") {
		t.Fatalf("help lacks o with an editor:\n%s", v)
	}
}

// A daemon that does not know config.editor leaves o as it was.
func TestOpenInEditorOldDaemon(t *testing.T) {
	m, _ := setup(t)
	if m.editor != nil || !m.editorAvailable() {
		t.Fatalf("no answer must mean available, got %+v", m.editor)
	}
}

// helpText is the whole sheet, not the part that fits the terminal.
func helpText(m *Model) string {
	lines, _ := m.helpPage()
	return strings.Join(lines, "\n")
}
