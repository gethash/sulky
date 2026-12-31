package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/api"
)

// fakeEditors puts stand-ins for code and zed in a folder and makes this
// machine's editors those, so a test never finds the machine's own.
func fakeEditors(t *testing.T, names ...string) string {
	t.Helper()
	bin := t.TempDir()
	for _, n := range names {
		// Each stand-in writes its arguments, one per line, to <name>.ran.
		script := "#!/bin/sh\nfor a in \"$@\"; do echo \"$a\"; done > '" + filepath.Join(bin, n+".ran") + "'\n"
		if err := os.WriteFile(filepath.Join(bin, n), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	old := localEditors
	t.Cleanup(func() { localEditors = old })
	localEditors = func() (string, []string) { return bin, nil }
	return bin
}

// runArgv runs `sulky editor argv args…` and returns its stdout.
func runArgv(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := newRoot()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&bytes.Buffer{})
	root.SetArgs(append([]string{"editor", "argv"}, args...))
	err := root.Execute()
	return out.String(), err
}

// The app's helper: one line of JSON with the command and the editor, the
// remote form for a folder on another machine, the local one without
// --remote, and the reason as an error when none fits.
func TestEditorArgv(t *testing.T) {
	bin := fakeEditors(t, "code", "zed", "subl")
	for _, c := range []struct {
		name   string
		args   []string
		want   editorArgvResult
		errHas string
	}{
		{"remote auto", []string{"--remote", "devbox", "--remote-pref", "auto", "/srv/w/a"},
			editorArgvResult{ID: "vscode", Editor: "VS Code", Remote: true, Argv: []string{filepath.Join(bin, "code"), "--remote", "ssh-remote+devbox", "/srv/w/a"}}, ""},
		{"remote line", []string{"--remote", "devbox", "--remote-pref", "auto", "/srv/w/a", "/srv/w/a/f.go:12"},
			editorArgvResult{ID: "vscode", Editor: "VS Code", Remote: true, Argv: []string{filepath.Join(bin, "code"), "--remote", "ssh-remote+devbox", "/srv/w/a", "--goto", "/srv/w/a/f.go:12"}}, ""},
		{"remote pref zed", []string{"--remote", "devbox", "--remote-pref", "zed", "/srv/w/a", "/srv/w/a/f.go:12"},
			editorArgvResult{ID: "zed", Editor: "Zed", Remote: true, Argv: []string{filepath.Join(bin, "zed"), "ssh://devbox/srv/w/a", "ssh://devbox/srv/w/a/f.go:12"}}, ""},
		{"remote several repos with zed", []string{"--remote", "devbox", "--editor", "zed", "--folder", "/srv/w/a", "--folder", "/srv/w/b", "--code-workspace", "/srv/w/p.code-workspace", "/srv/w"},
			editorArgvResult{ID: "zed", Editor: "Zed", Remote: true, Argv: []string{filepath.Join(bin, "zed"), "ssh://devbox/srv/w/a", "ssh://devbox/srv/w/b"}}, ""},
		{"remote several repos with vscode", []string{"--remote", "devbox", "--remote-pref", "vscode", "--folder", "/srv/w/a", "--folder", "/srv/w/b", "--code-workspace", "/srv/w/p.code-workspace", "/srv/w"},
			editorArgvResult{ID: "vscode", Editor: "VS Code", Remote: true, Argv: []string{filepath.Join(bin, "code"), "--remote", "ssh-remote+devbox", "/srv/w/p.code-workspace"}}, ""},
		{"remote off", []string{"--remote", "devbox", "--remote-pref", "off", "/srv/w/a"}, editorArgvResult{}, `[editor] remote = "off"`},
		{"remote named without a form", []string{"--remote", "devbox", "--remote-pref", "sublime", "/srv/w/a"}, editorArgvResult{}, "Sublime Text cannot open files on another machine"},
		{"remote editor flag without a form", []string{"--remote", "devbox", "--editor", "sublime", "/srv/w/a"}, editorArgvResult{}, "Sublime Text cannot open files on another machine"},
		{"remote editor flag unknown", []string{"--remote", "devbox", "--editor", "subl", "/srv/w/a"}, editorArgvResult{}, `"subl" is not an editor`},
		{"remote bad host", []string{"--remote", "-oX", "--remote-pref", "auto", "/srv/w/a"}, editorArgvResult{}, "not an SSH host"},
		{"local first found", []string{"/w/a", "/w/a/f.go:3"},
			editorArgvResult{ID: "vscode", Editor: "VS Code", Argv: []string{filepath.Join(bin, "code"), "/w/a", "--goto", "/w/a/f.go:3"}}, ""},
		{"local named", []string{"--editor", "sublime", "/w/a"},
			editorArgvResult{ID: "sublime", Editor: "Sublime Text", Argv: []string{filepath.Join(bin, "subl"), "/w/a"}}, ""},
		{"local not installed", []string{"--editor", "goland", "/w/a"}, editorArgvResult{}, "goland not found on this machine"},
		{"local unknown", []string{"--editor", "nope", "/w/a"}, editorArgvResult{}, `"nope" is not one of`},
	} {
		t.Run(c.name, func(t *testing.T) {
			out, err := runArgv(t, c.args...)
			if c.errHas != "" {
				if err == nil || !strings.Contains(err.Error(), c.errHas) || out != "" {
					t.Fatalf("got %q, %v; want an error with %q", out, err, c.errHas)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if strings.Count(out, "\n") != 1 {
				t.Fatalf("one line of JSON, got %q", out)
			}
			var got editorArgvResult
			if err := json.Unmarshal([]byte(out), &got); err != nil || !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %+v (%v)\nwant %+v", got, err, c.want)
			}
		})
	}

	// Nothing installed, locally and remotely.
	fakeEditors(t)
	if _, err := runArgv(t, "/w/a"); err == nil || !strings.Contains(err.Error(), "no editor found on this machine") {
		t.Errorf("local without editors: %v", err)
	}
	if _, err := runArgv(t, "--remote", "devbox", "--remote-pref", "auto", "/w/a"); err == nil || !strings.Contains(err.Error(), "install VS Code, Grok Build, Windsurf or Zed") {
		t.Errorf("remote without editors: %v", err)
	}
}

// ws open for a daemon on another machine starts the editor here with the
// SSH host the app put in SULKY_SSH_HOST, and prints the paths without
// starting one when asked or when no host is known.
func TestOpenRemoteEditor(t *testing.T) {
	bin := fakeEditors(t, "zed")
	res := api.WorkspaceOpenResult{Target: "/srv/w", Folders: []string{"/srv/w"}, File: "/srv/w/a.go", Line: 4}
	ran := filepath.Join(bin, "zed.ran")

	t.Setenv(sshHostEnv, "")
	if err := openRemoteEditor(res, false, "zed"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("no host known: no editor must start")
	}

	t.Setenv(sshHostEnv, "devbox")
	if err := openRemoteEditor(res, true, "zed"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("--print must not start an editor")
	}
	if err := openRemoteEditor(res, false, "zed"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(ran)
	if want := "ssh://devbox/srv/w\nssh://devbox/srv/w/a.go:4\n"; string(got) != want {
		t.Errorf("the editor was started with %q, want %q", got, want)
	}
	// Named, without a form: the reason, not a silent print.
	if err := openRemoteEditor(res, false, "sublime"); err == nil || !strings.Contains(err.Error(), "Sublime Text cannot open files on another machine") {
		t.Errorf("named without a form: %v", err)
	}
}

func TestHandoffFromHere(t *testing.T) {
	got := handoffFromHere("devbox", "cd /srv/w && claude --resume abc")
	want := "from here, on devbox:\n  ssh -t devbox 'bash -lc '\\''cd /srv/w && claude --resume abc'\\'''"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if got := handoffFromHere("", "x"); !strings.Contains(got, "another machine") {
		t.Errorf("without a host: %q", got)
	}
}
