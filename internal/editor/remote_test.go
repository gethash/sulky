package editor

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestRemoteArgv(t *testing.T) {
	single := Target{Dir: "/home/b/ws/a", Folders: []string{"/home/b/ws/a"}}
	multi := Target{Dir: "/home/b/ws", Folders: []string{"/home/b/ws/a", "/home/b/ws/b"}, CodeWorkspace: "/home/b/ws/p-x.code-workspace"}
	spaced := Target{Dir: "/home/b/my ws", Folders: []string{"/home/b/my ws"}}
	cli := func(id, path string) Found { return Found{Editor: mustByID(t, id), Path: path, CLI: true} }
	app := func(id, path string) Found { return Found{Editor: mustByID(t, id), Path: path} }

	for _, c := range []struct {
		name   string
		f      Found
		host   string
		t      Target
		file   string
		line   int
		expect []string // nil: an error with errHas in it
		errHas string
	}{
		{name: "vscode folder", f: cli("vscode", "/bin/code"), host: "devbox", t: single,
			expect: []string{"/bin/code", "--remote", "ssh-remote+devbox", "/home/b/ws/a"}},
		{name: "vscode line", f: cli("vscode", "/bin/code"), host: "devbox", t: single, file: "/home/b/ws/a/f.go", line: 12,
			expect: []string{"/bin/code", "--remote", "ssh-remote+devbox", "/home/b/ws/a", "--goto", "/home/b/ws/a/f.go:12"}},
		{name: "vscode file without line", f: cli("vscode", "/bin/code"), host: "devbox", t: single, file: "/home/b/ws/a/f.go",
			expect: []string{"/bin/code", "--remote", "ssh-remote+devbox", "/home/b/ws/a", "--goto", "/home/b/ws/a/f.go"}},
		{name: "vscode several repos", f: cli("vscode", "/bin/code"), host: "devbox", t: multi,
			expect: []string{"/bin/code", "--remote", "ssh-remote+devbox", "/home/b/ws/p-x.code-workspace"}},
		{name: "vscode path with a space stays one argument", f: cli("vscode", "/bin/code"), host: "devbox", t: spaced,
			expect: []string{"/bin/code", "--remote", "ssh-remote+devbox", "/home/b/my ws"}},
		{name: "grokbuild", f: cli("grokbuild", "/bin/grok-build"), host: "dev.example", t: single, file: "/home/b/ws/a/f.go", line: 3,
			expect: []string{"/bin/grok-build", "--remote", "ssh-remote+dev.example", "/home/b/ws/a", "--goto", "/home/b/ws/a/f.go:3"}},
		{name: "windsurf", f: cli("windsurf", "/bin/windsurf"), host: "devbox", t: multi, file: "/home/b/ws/b/g.go", line: 9,
			expect: []string{"/bin/windsurf", "--remote", "ssh-remote+devbox", "/home/b/ws/p-x.code-workspace", "--goto", "/home/b/ws/b/g.go:9"}},
		{name: "zed folder", f: cli("zed", "/bin/zed"), host: "devbox", t: single,
			expect: []string{"/bin/zed", "ssh://devbox/home/b/ws/a"}},
		{name: "zed line", f: cli("zed", "/bin/zed"), host: "devbox", t: single, file: "/home/b/ws/a/f.go", line: 12,
			expect: []string{"/bin/zed", "ssh://devbox/home/b/ws/a", "ssh://devbox/home/b/ws/a/f.go:12"}},
		{name: "zed several repos", f: cli("zed", "/bin/zed"), host: "devbox", t: multi,
			expect: []string{"/bin/zed", "ssh://devbox/home/b/ws/a", "ssh://devbox/home/b/ws/b"}},
		{name: "zed escapes a space", f: cli("zed", "/bin/zed"), host: "me@devbox", t: spaced, file: "/home/b/my ws/f.go",
			expect: []string{"/bin/zed", "ssh://me@devbox/home/b/my%20ws", "ssh://me@devbox/home/b/my%20ws/f.go"}},
		// Without a form: the reason names the editor.
		{name: "sublime", f: cli("sublime", "/bin/subl"), host: "devbox", t: single, errHas: "Sublime Text cannot open files on another machine"},
		{name: "vscodium", f: cli("vscodium", "/bin/codium"), host: "devbox", t: single, errHas: "VSCodium cannot open files on another machine"},
		{name: "goland", f: cli("goland", "/bin/goland"), host: "devbox", t: single, errHas: "GoLand cannot open files on another machine"},
		{name: "xcode", f: cli("xcode", "/usr/bin/xed"), host: "devbox", t: single, errHas: "Xcode cannot open"},
		{name: "nova", f: cli("nova", "/bin/nova"), host: "devbox", t: single, errHas: "Nova cannot open"},
		// An app without its command cannot be told to go remote.
		{name: "vscode app", f: app("vscode", "/Applications/Visual Studio Code.app"), host: "devbox", t: single, errHas: "has no command"},
		{name: "no host", f: cli("vscode", "/bin/code"), t: single, errHas: "not an SSH host"},
		{name: "host that is an option", f: cli("zed", "/bin/zed"), host: "-oProxyCommand=x", t: single, errHas: "not an SSH host"},
		{name: "host with a space", f: cli("zed", "/bin/zed"), host: "dev box", t: single, errHas: "not an SSH host"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := c.f.RemoteArgv(c.host, c.t, c.file, c.line)
			if c.expect == nil {
				if err == nil || !strings.Contains(err.Error(), c.errHas) || got != nil {
					t.Fatalf("got %q, %v; want an error with %q", got, err, c.errHas)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, c.expect) {
				t.Errorf("argv\n got %q (%v)\nwant %q", got, err, c.expect)
			}
		})
	}
}

// The remote editors are the ones the table says, in auto's order, and
// every other editor has a reason.
func TestRemoteTable(t *testing.T) {
	if got := RemoteIDs(); !slices.Equal(got, []string{"auto", "off", "vscode", "grokbuild", "windsurf", "zed"}) {
		t.Errorf("remote ids %v", got)
	}
	for _, e := range Editors {
		if !e.HasRemote() && e.NoRemoteReason() != e.Name+" cannot open files on another machine" {
			t.Errorf("%s: reason %q", e.ID, e.NoRemoteReason())
		}
	}
	for v, ok := range map[string]bool{"": true, "auto": true, "off": true, "zed": true, "vscode": true, "grokbuild": true, "windsurf": true,
		"sublime": false, "vscodium": false, "goland": false, "cursor": false, "nope": false} {
		if ValidRemote(v) != ok {
			t.Errorf("ValidRemote(%q) = %v", v, !ok)
		}
	}
	if got := joinOr(RemoteNames()); got != "VS Code, Grok Build, Windsurf or Zed" {
		t.Errorf("names %q", got)
	}
}

func TestResolveRemote(t *testing.T) {
	bin, apps := t.TempDir(), t.TempDir()
	exe(t, filepath.Join(bin, "zed"))
	exe(t, filepath.Join(bin, "subl"))
	exe(t, filepath.Join(apps, "Visual Studio Code.app/Contents/Resources/app/bin/code"))
	both := Detect(bin, []string{apps}) // vscode, zed, sublime
	if got := ids(both); !slices.Equal(got, []string{"vscode", "zed", "sublime"}) {
		t.Fatalf("found %v", got)
	}
	zedFirst := both[1:] // zed, sublime
	sublOnly := both[2:] // no form
	bare := t.TempDir()  // VS Code as an app folder without its command
	if err := os.MkdirAll(filepath.Join(bare, "Visual Studio Code.app"), 0o755); err != nil {
		t.Fatal(err)
	}
	appNoCLI := Detect("", []string{bare})

	for _, c := range []struct {
		name, pref, override string
		found                []Found
		want, errHas         string
	}{
		{name: "auto takes the first with a form, in table order", pref: "auto", found: both, want: "vscode"},
		{name: "empty is auto", found: both, want: "vscode"},
		{name: "auto skips an editor with no form", pref: "auto", found: append([]Found{sublOnly[0]}, zedFirst...), want: "zed"},
		{name: "auto with none", pref: "auto", found: sublOnly, errHas: "install VS Code, Grok Build, Windsurf or Zed"},
		{name: "auto with nothing found", pref: "auto", errHas: "no editor here"},
		{name: "off", pref: "off", found: both, errHas: `off ([editor] remote = "off")`},
		{name: "named", pref: "zed", found: both, want: "zed"},
		{name: "named but not installed", pref: "windsurf", found: both, errHas: "Windsurf is not installed on this machine"},
		{name: "named without a form", pref: "sublime", found: both, errHas: "Sublime Text cannot open files on another machine"},
		{name: "named unknown", pref: "nope", found: both, errHas: `"nope" is not an editor`},
		{name: "an override wins over a named one", pref: "vscode", override: "zed", found: both, want: "zed"},
		{name: "an override wins over off", pref: "off", override: "zed", found: both, want: "zed"},
		{name: "an override without a form", pref: "auto", override: "goland", found: both, errHas: "GoLand cannot open"},
		{name: "auto prefers a command over an app without one", pref: "auto", found: append(appNoCLI, zedFirst...), want: "zed"},
		{name: "auto falls back to the app without a command", pref: "auto", found: appNoCLI, want: "vscode"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, err := ResolveRemote(c.pref, c.override, c.found)
			if c.errHas != "" {
				if err == nil || !strings.Contains(err.Error(), c.errHas) {
					t.Fatalf("got %+v, %v; want an error with %q", f, err, c.errHas)
				}
				return
			}
			if err != nil || f.ID != c.want {
				t.Fatalf("got %+v, %v; want %s", f, err, c.want)
			}
		})
	}
}

func TestOpenRemote(t *testing.T) {
	bin := t.TempDir()
	exe(t, filepath.Join(bin, "code"))
	exe(t, filepath.Join(bin, "zed"))
	tg := Target{Dir: "/srv/w", Folders: []string{"/srv/w"}}

	f, argv, err := OpenRemote("auto", "", "devbox", tg, "/srv/w/a.go", 4, bin, nil)
	if err != nil || f.Name != "VS Code" || !slices.Equal(argv, []string{filepath.Join(bin, "code"), "--remote", "ssh-remote+devbox", "/srv/w", "--goto", "/srv/w/a.go:4"}) {
		t.Fatalf("auto: %q %v %v", argv, f.Name, err)
	}
	_, argv, err = OpenRemote("zed", "", "devbox", tg, "", 0, bin, nil)
	if err != nil || !slices.Equal(argv, []string{filepath.Join(bin, "zed"), "ssh://devbox/srv/w"}) {
		t.Fatalf("zed: %q %v", argv, err)
	}
	if _, _, err = OpenRemote("off", "", "devbox", tg, "", 0, bin, nil); err == nil {
		t.Fatal("off: no error")
	}
	if _, _, err = OpenRemote("auto", "", "", tg, "", 0, bin, nil); err == nil || !strings.Contains(err.Error(), "SSH host") {
		t.Fatalf("no host: %v", err)
	}
}

func TestLocalPath(t *testing.T) {
	t.Setenv("PATH", "/usr/bin:/usr/local/bin")
	got := filepath.SplitList(LocalPath())
	if got[0] != "/usr/bin" || !slices.Contains(got, "/opt/homebrew/bin") || slices.Index(got, "/usr/local/bin") != 1 || len(got) != 4 {
		t.Errorf("path %v", got)
	}
}
