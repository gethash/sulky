package daemon_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/msg"
)

// fakeEditor writes an executable stand-in for an editor's command and
// returns its path.
func fakeEditor(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestEditor(t *testing.T) {
	e := newEnv(t)
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "web")
	gitRepo(t, repo)
	bin, apps := filepath.Join(tmp, "bin"), filepath.Join(tmp, "apps")
	for _, n := range []string{"zed", "subl"} {
		if err := os.MkdirAll(bin, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(bin, n), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// An app without its command opens through `open -a`.
	nova := filepath.Join(apps, "Nova.app")
	if err := os.MkdirAll(nova, 0o755); err != nil {
		t.Fatal(err)
	}
	cfgFile := e.layout.Config()
	e.writeConfig(fmt.Sprintf(`
[daemon]
path = %q

[harness.fake]
command = [%q]
auth    = "provider"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "web"
path = %q
`, bin+":/usr/bin:/bin", fakeBin, repo))
	e.extraEnv = []string{"SULKY_TEST_EDITOR_APPS=" + apps}
	e.startDaemon()
	str := func(s string) *string { return &s }
	ids := func(l []api.EditorInfo) []string {
		var out []string
		for _, i := range l {
			out = append(out, i.ID)
		}
		return out
	}

	// Automatic: the first installed editor in sulky's order.
	var ec api.EditorConfig
	e.must(api.MConfigEditor, nil, &ec)
	if ec.Name != "auto" || ec.Command != "" || !ec.Available || ec.Resolved == nil || ec.Resolved.ID != "zed" || ec.Resolved.Path != filepath.Join(bin, "zed") ||
		!slices.Equal(ids(ec.Found), []string{"zed", "sublime", "nova"}) || len(ec.Known) < 10 {
		t.Fatalf("auto: %+v", ec)
	}

	w := e.workspace("web/main")
	var open api.WorkspaceOpenResult
	open = api.WorkspaceOpenResult{}
	e.must(api.MWorkspaceOpen, api.WorkspaceRef{Workspace: "web/main"}, &open)
	if open.Target != w.Path || open.Editor != "Zed" || !slices.Equal(open.Argv, []string{filepath.Join(bin, "zed"), w.Path}) {
		t.Fatalf("open: %+v", open)
	}
	os.WriteFile(filepath.Join(w.Path, "main.go"), []byte("x\n"), 0o644)
	open = api.WorkspaceOpenResult{}
	e.must(api.MWorkspaceOpen, api.WorkspaceOpenParams{Workspace: "web/main", Path: "main.go", Line: 7}, &open)
	if want := []string{filepath.Join(bin, "zed"), w.Path, filepath.Join(w.Path, "main.go") + ":7"}; !slices.Equal(open.Argv, want) {
		t.Fatalf("open at a line: %+v, want %q", open, want)
	}

	// A named editor, and a client's override.
	ec = api.EditorConfig{}
	e.must(api.MConfigSetEditor, api.EditorPatch{Name: str("sublime")}, &ec)
	if ec.Name != "sublime" || ec.NameLabel != "Sublime Text" || ec.Resolved == nil || ec.Resolved.ID != "sublime" {
		t.Fatalf("sublime: %+v", ec)
	}
	if cfg, _ := os.ReadFile(cfgFile); !strings.Contains(string(cfg), "[editor]") || !strings.Contains(string(cfg), `name = 'sublime'`) && !strings.Contains(string(cfg), `name = "sublime"`) {
		t.Fatalf("config after set_editor:\n%s", cfg)
	}
	open = api.WorkspaceOpenResult{}
	e.must(api.MWorkspaceOpen, api.WorkspaceOpenParams{Workspace: "web/main", Editor: "nova", Path: "main.go", Line: 7}, &open)
	if want := []string{"open", "-a", nova, w.Path, filepath.Join(w.Path, "main.go")}; !slices.Equal(open.Argv, want) || open.Editor != "Nova" {
		t.Fatalf("override: %+v, want %q", open, want)
	}
	if err := e.call(api.MWorkspaceOpen, api.WorkspaceOpenParams{Workspace: "web/main", Editor: "grokbuild"}, nil); err == nil || !strings.Contains(err.Error(), "grokbuild not found") {
		t.Fatalf("override not installed: %v", err)
	}
	if err := e.call(api.MWorkspaceOpen, api.WorkspaceOpenParams{Workspace: "web/main", Editor: "nope"}, nil); err == nil {
		t.Fatal("override unknown: no error")
	}

	// The configured editor is not installed: nothing to open with, and a
	// message clients translate; the config still lists what is there.
	ec = api.EditorConfig{}
	e.must(api.MConfigSetEditor, api.EditorPatch{Name: str("vscode")}, &ec)
	if ec.Available || ec.Resolved != nil || ec.NameLabel != "VS Code" || len(ec.Found) != 3 {
		t.Fatalf("vscode missing: %+v", ec)
	}
	open = api.WorkspaceOpenResult{}
	e.must(api.MWorkspaceOpen, api.WorkspaceRef{Workspace: "web/main"}, &open)
	if open.Argv != nil || open.Msg == nil || open.Msg.ID != msg.NoEditor || open.Note == "" || open.Target != w.Path {
		t.Fatalf("no editor: %+v", open)
	}

	// A client on another machine opens the files with an editor of its
	// own: the daemon names no editor and no error, only what to open.
	open = api.WorkspaceOpenResult{}
	e.must(api.MWorkspaceOpen, api.WorkspaceOpenParams{Workspace: "web/main", Remote: true, Path: "main.go", Line: 7}, &open)
	if open.Argv != nil || open.Msg != nil || open.Note != "" || open.Editor != "" || open.Target != w.Path ||
		!slices.Equal(open.Folders, []string{w.Path}) || open.CodeWorkspace != "" || open.File != filepath.Join(w.Path, "main.go") || open.Line != 7 {
		t.Fatalf("remote open: %+v", open)
	}

	// [editor] remote is the client's: stored and returned, never used here.
	if ec.Remote != "auto" {
		t.Fatalf("remote default: %q", ec.Remote)
	}
	ec = api.EditorConfig{}
	e.must(api.MConfigSetEditor, api.EditorPatch{Remote: str("zed")}, &ec)
	if ec.Remote != "zed" || ec.Name != "vscode" {
		t.Fatalf("remote zed: %+v", ec)
	}
	if cfg, _ := os.ReadFile(cfgFile); !strings.Contains(string(cfg), `remote = 'zed'`) && !strings.Contains(string(cfg), `remote = "zed"`) {
		t.Fatalf("config after remote:\n%s", cfg)
	}
	for _, bad := range []string{"sublime", "nope", "cursor"} {
		if err := e.call(api.MConfigSetEditor, api.EditorPatch{Remote: str(bad)}, nil); err == nil {
			t.Errorf("remote %q: no error", bad)
		}
	}
	ec = api.EditorConfig{}
	e.must(api.MConfigSetEditor, api.EditorPatch{Remote: str("off")}, &ec)
	if ec.Remote != "off" {
		t.Fatalf("remote off: %+v", ec)
	}
	ec = api.EditorConfig{}
	e.must(api.MConfigSetEditor, api.EditorPatch{Remote: str("")}, &ec)
	if ec.Remote != "auto" {
		t.Fatalf("remote reset: %+v", ec)
	}
	var remoteKnown []string
	for _, k := range ec.Known {
		if k.Remote {
			remoteKnown = append(remoteKnown, k.ID)
		}
	}
	if !slices.Equal(remoteKnown, []string{"vscode", "grokbuild", "windsurf", "zed"}) {
		t.Fatalf("known with a remote form: %v", remoteKnown)
	}

	// A command of one's own for the named editor.
	insiders := fakeEditor(t, "code-insiders")
	ec = api.EditorConfig{}
	e.must(api.MConfigSetEditor, api.EditorPatch{Command: &insiders}, &ec)
	if !ec.Available || ec.Resolved.ID != "vscode" || ec.Resolved.Path != insiders || ec.Command != insiders {
		t.Fatalf("command: %+v", ec)
	}
	open = api.WorkspaceOpenResult{}
	e.must(api.MWorkspaceOpen, api.WorkspaceRef{Workspace: "web/main"}, &open)
	if !slices.Equal(open.Argv, []string{insiders, w.Path}) {
		t.Fatalf("open with the command: %+v", open)
	}

	// Refused: nothing is written.
	before, _ := os.ReadFile(cfgFile)
	for name, p := range map[string]api.EditorPatch{
		"unknown":              {Name: str("nope")},
		"command without name": {Name: str(""), Command: str("code")},
	} {
		if err := e.call(api.MConfigSetEditor, p, nil); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if after, _ := os.ReadFile(cfgFile); string(after) != string(before) {
		t.Fatalf("a refused patch changed the file:\n%s", after)
	}

	// Back to the defaults; an editor installed since shows up with the
	// reload the write causes, not 30 seconds later.
	if err := os.WriteFile(filepath.Join(bin, "cursor"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	ec = api.EditorConfig{}
	e.must(api.MConfigSetEditor, api.EditorPatch{Name: str(""), Command: str("")}, &ec)
	if ec.Name != "auto" || ec.Command != "" || ec.Resolved == nil || ec.Resolved.ID != "grokbuild" || !slices.Equal(ids(ec.Found), []string{"grokbuild", "zed", "sublime", "nova"}) {
		t.Fatalf("defaults: %+v", ec)
	}
}
