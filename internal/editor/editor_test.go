package editor

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func mustByID(t *testing.T, id string) Editor {
	t.Helper()
	e, ok := ByID(id)
	if !ok {
		t.Fatalf("no editor %q", id)
	}
	return e
}

func TestTableIsConsistent(t *testing.T) {
	seen := map[string]bool{}
	for _, e := range Editors {
		if e.ID == "" || e.Name == "" || e.ID == Auto || seen[e.ID] {
			t.Errorf("editor %+v: empty, duplicate or reserved id", e)
		}
		seen[e.ID] = true
		if len(e.Bins) == 0 && len(e.Bundles) == 0 {
			t.Errorf("%s: no way to find it", e.ID)
		}
		for _, b := range e.Bundles {
			if b.ID == "" || b.App == "" || filepath.Ext(b.App) != ".app" {
				t.Errorf("%s: bundle %+v", e.ID, b)
			}
		}
	}
	if got := IDs()[:5]; !slices.Equal(got, []string{"auto", "vscode", "grokbuild", "windsurf", "zed"}) {
		t.Errorf("auto order starts with %v", got)
	}
	if !Valid("") || !Valid("auto") || !Valid("zed") || Valid("nope") || Valid("cursor") {
		t.Error("Valid")
	}
}

func TestArgv(t *testing.T) {
	single := Target{Dir: "/w/a", Folders: []string{"/w/a"}}
	multi := Target{Dir: "/w", Folders: []string{"/w/a", "/w/b"}, CodeWorkspace: "/w/p-x.code-workspace"}
	multiNoFile := Target{Dir: "/w", Folders: []string{"/w/a", "/w/b"}}
	cli := func(id, path string) Found { return Found{Editor: mustByID(t, id), Path: path, CLI: true} }

	for _, c := range []struct {
		name   string
		f      Found
		t      Target
		file   string
		line   int
		expect []string
	}{
		{"vscode folder", cli("vscode", "/bin/code"), single, "", 0, []string{"/bin/code", "/w/a"}},
		{"vscode goto", cli("vscode", "/bin/code"), single, "/w/a/f.go", 12, []string{"/bin/code", "/w/a", "--goto", "/w/a/f.go:12"}},
		{"vscode file without line", cli("vscode", "/bin/code"), single, "/w/a/f.go", 0, []string{"/bin/code", "/w/a", "--goto", "/w/a/f.go"}},
		{"vscode multi", cli("vscode", "/bin/code"), multi, "/w/b/g.go", 3, []string{"/bin/code", "/w/p-x.code-workspace", "--goto", "/w/b/g.go:3"}},
		{"grokbuild multi without a workspace file", cli("grokbuild", "/bin/grok-build"), multiNoFile, "", 0, []string{"/bin/grok-build", "/w"}},
		{"zed folder", cli("zed", "/bin/zed"), single, "/w/a/f.go", 12, []string{"/bin/zed", "/w/a", "/w/a/f.go:12"}},
		{"zed multi", cli("zed", "/bin/zed"), multi, "", 0, []string{"/bin/zed", "/w/a", "/w/b"}},
		{"sublime multi", cli("sublime", "/bin/subl"), multi, "/w/b/g.go", 3, []string{"/bin/subl", "/w/a", "/w/b", "/w/b/g.go:3"}},
		{"xcode folder", cli("xcode", "/usr/bin/xed"), single, "", 0, []string{"/usr/bin/xed", "/w/a"}},
		{"xcode line", cli("xcode", "/usr/bin/xed"), multi, "/w/b/g.go", 3, []string{"/usr/bin/xed", "-l", "3", "/w/b/g.go"}},
		{"xcode file", cli("xcode", "/usr/bin/xed"), multi, "/w/b/g.go", 0, []string{"/usr/bin/xed", "/w/b/g.go"}},
		{"bbedit line", cli("bbedit", "/bin/bbedit"), single, "/w/a/f.go", 12, []string{"/bin/bbedit", "+12", "/w/a/f.go"}},
		{"bbedit multi folder", cli("bbedit", "/bin/bbedit"), multi, "", 0, []string{"/bin/bbedit", "/w"}},
		{"nova folder", cli("nova", "/bin/nova"), single, "", 0, []string{"/bin/nova", "open", "/w/a"}},
		{"nova line", cli("nova", "/bin/nova"), single, "/w/a/f.go", 12, []string{"/bin/nova", "open", "/w/a/f.go", "-l", "12"}},
		{"idea folder", cli("idea", "/bin/idea"), single, "", 0, []string{"/bin/idea", "/w/a"}},
		{"goland line", cli("goland", "/bin/goland"), multi, "/w/b/g.go", 3, []string{"/bin/goland", "/w", "--line", "3", "/w/b/g.go"}},
		{"goland file", cli("goland", "/bin/goland"), single, "/w/a/f.go", 0, []string{"/bin/goland", "/w/a", "/w/a/f.go"}},
		// An app without its command: open -a, no line.
		{"zed app", Found{Editor: mustByID(t, "zed"), Path: "/Applications/Zed.app"}, multi, "/w/a/f.go", 12,
			[]string{"open", "-a", "/Applications/Zed.app", "/w/a", "/w/b", "/w/a/f.go"}},
		{"vscode app", Found{Editor: mustByID(t, "vscode"), Path: "/Applications/Visual Studio Code.app"}, multi, "", 0,
			[]string{"open", "-a", "/Applications/Visual Studio Code.app", "/w/p-x.code-workspace"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := c.f.Argv(c.t, c.file, c.line); !reflect.DeepEqual(got, c.expect) {
				t.Errorf("argv\n got %q\nwant %q", got, c.expect)
			}
		})
	}
}

func exe(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func ids(fs []Found) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.ID)
	}
	return out
}

func TestDetect(t *testing.T) {
	bin, apps := t.TempDir(), t.TempDir()
	// On PATH: zed, and a file that is not executable (not found).
	exe(t, filepath.Join(bin, "zed"))
	os.WriteFile(filepath.Join(bin, "subl"), []byte("x"), 0o644)
	// In apps: VS Code with its command, BBEdit without, GoLand with its
	// launcher.
	exe(t, filepath.Join(apps, "Visual Studio Code.app/Contents/Resources/app/bin/code"))
	os.MkdirAll(filepath.Join(apps, "BBEdit.app"), 0o755)
	exe(t, filepath.Join(apps, "GoLand.app/Contents/MacOS/goland"))
	// A file named like an app is no app.
	os.WriteFile(filepath.Join(apps, "Nova.app"), nil, 0o644)

	got := Detect(bin, []string{filepath.Join(apps, "missing"), apps})
	if want := []string{"vscode", "zed", "goland", "bbedit"}; !slices.Equal(ids(got), want) {
		t.Fatalf("found %v, want %v", ids(got), want)
	}
	by := map[string]Found{}
	for _, f := range got {
		by[f.ID] = f
	}
	if f := by["vscode"]; !f.CLI || f.Path != filepath.Join(apps, "Visual Studio Code.app/Contents/Resources/app/bin/code") || f.App == "" {
		t.Errorf("vscode: %+v", f)
	}
	if f := by["zed"]; !f.CLI || f.Path != filepath.Join(bin, "zed") || f.App != "" {
		t.Errorf("zed: %+v", f)
	}
	if f := by["bbedit"]; f.CLI || f.Path != filepath.Join(apps, "BBEdit.app") {
		t.Errorf("bbedit has no command in its bundle here: %+v", f)
	}
	if got := Detect("", nil); len(got) != 0 {
		t.Errorf("nothing to look in: %v", ids(got))
	}

	// PATH wins over a bundle: a link of one's own says what one uses.
	exe(t, filepath.Join(bin, "code"))
	if f := Detect(bin, []string{apps})[0]; f.ID != "vscode" || f.Path != filepath.Join(bin, "code") {
		t.Errorf("PATH first: %+v", f)
	}
}

// TestDetectGrokBuild: Grok Build is found under its new names and under
// Cursor's, from before the rename.
func TestDetectGrokBuild(t *testing.T) {
	for _, c := range []struct {
		name, bin, app, cli string
	}{
		{"new command", "grok-build", "", ""},
		{"old command", "cursor", "", ""},
		{"new bundle", "", "Grok Build.app", "Grok Build.app/Contents/Resources/app/bin/grok-build"},
		{"old bundle", "", "Cursor.app", "Cursor.app/Contents/Resources/app/bin/cursor"},
	} {
		bin, apps := t.TempDir(), t.TempDir()
		want := filepath.Join(apps, c.cli)
		if c.bin != "" {
			want = filepath.Join(bin, c.bin)
		}
		exe(t, want)
		got := Detect(bin, []string{apps})
		if len(got) != 1 || got[0].ID != "grokbuild" || got[0].Name != "Grok Build" || !got[0].CLI || got[0].Path != want {
			t.Errorf("%s: %+v", c.name, got)
		}
		if c.app != "" && got[0].App != filepath.Join(apps, c.app) {
			t.Errorf("%s: app %q", c.name, got[0].App)
		}
	}
}

func TestResolve(t *testing.T) {
	bin := t.TempDir()
	exe(t, filepath.Join(bin, "zed"))
	exe(t, filepath.Join(bin, "code-insiders"))
	exe(t, filepath.Join(bin, "subl"))
	found := Detect(bin, nil)

	if f, ok := Resolve("", "", bin, found); !ok || f.ID != "zed" {
		t.Errorf("auto picks the first found (zed before sublime): %+v %v", f, ok)
	}
	if f, ok := Resolve("auto", "", bin, nil); ok {
		t.Errorf("auto without any: %+v", f)
	}
	if f, ok := Resolve("sublime", "", bin, found); !ok || f.ID != "sublime" {
		t.Errorf("named: %+v %v", f, ok)
	}
	if _, ok := Resolve("vscode", "", bin, found); ok {
		t.Error("vscode is not installed")
	}
	if _, ok := Resolve("nope", "", bin, found); ok {
		t.Error("unknown name")
	}
	// A command replaces the editor's own, by name along PATH or by path.
	if f, ok := Resolve("vscode", "code-insiders", bin, found); !ok || f.ID != "vscode" || f.Path != filepath.Join(bin, "code-insiders") || !f.CLI {
		t.Errorf("command by name: %+v %v", f, ok)
	}
	if f, ok := Resolve("vscode", filepath.Join(bin, "code-insiders"), "", found); !ok || f.Path != filepath.Join(bin, "code-insiders") {
		t.Errorf("command by path: %+v %v", f, ok)
	}
	if _, ok := Resolve("vscode", filepath.Join(bin, "gone"), bin, found); ok {
		t.Error("command that does not exist")
	}
}

// TestAppDirsHookNeedsAThrowawayHome: SULKY_TEST_EDITOR_APPS is ignored
// under the person's own SULKY_HOME.
func TestAppDirsHookNeedsAThrowawayHome(t *testing.T) {
	t.Setenv("SULKY_TEST_EDITOR_APPS", "/fake/apps")
	t.Setenv("SULKY_HOME", "/etc")
	if got := AppDirs(); slices.Contains(got, "/fake/apps") {
		t.Errorf("hook honoured: %v", got)
	}
	t.Setenv("SULKY_HOME", t.TempDir())
	if got := AppDirs(); !slices.Equal(got, []string{"/fake/apps"}) {
		t.Errorf("hook ignored under a throwaway home: %v", got)
	}
}
