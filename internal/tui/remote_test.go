package tui

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
)

// remoteSetup is setup over an overridden socket (OtherSocket): the
// daemon answers api.version with daemonID, system.check with devbox, and
// this machine's id is "here".
func remoteSetup(t *testing.T, daemonID string) (*Model, *fakeConn) {
	t.Helper()
	f := fixture()
	f.data[api.MVersion] = api.VersionResult{API: api.Version, MachineID: daemonID, Home: "/home/berk"}
	f.data[api.MSystemCheck] = api.SystemCheckResult{Host: "devbox", MachineID: daemonID}
	m := New(func() (Conn, error) { return f, nil }, nil, OtherSocket())
	m.after = testAfter
	m.now = func() time.Time { return galleryNow }
	m.machine.localID = func() string { return "here" }
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	drive(t, m, m.Init(), 0)
	return m, f
}

// headerLine is the first line of the screen without colours.
func headerLine(m *Model) string {
	return strings.SplitN(ansi.Strip(m.render()), "\n", 2)[0]
}

// The header says "on devbox" for a daemon on another machine; the same
// machine over another socket and the default socket ask nothing more and
// show the plain header.
func TestRemoteHeader(t *testing.T) {
	m, f := remoteSetup(t, "there")
	if h := headerLine(m); !strings.HasPrefix(h, "sulky_ on devbox · needs you 1") {
		t.Fatalf("remote header: %q", h)
	}
	if len(f.find(api.MVersion)) != 1 || len(f.find(api.MSystemCheck)) != 1 {
		t.Fatalf("version asked %d times, system.check %d", len(f.find(api.MVersion)), len(f.find(api.MSystemCheck)))
	}

	m, f = remoteSetup(t, "here")
	if h := headerLine(m); !strings.HasPrefix(h, "sulky_ · needs you 1") || m.remote() {
		t.Fatalf("same machine: %q (remote %v)", h, m.remote())
	}
	if len(f.find(api.MSystemCheck)) != 0 {
		t.Fatal("a local daemon's host must not be asked")
	}

	m, f = setup(t)
	if h := headerLine(m); !strings.HasPrefix(h, "sulky_ · needs you 1") || m.remote() {
		t.Fatalf("default socket: %q (remote %v)", h, m.remote())
	}
	if len(f.find(api.MVersion)) != 0 {
		t.Fatal("the default socket must not ask api.version")
	}
}

// Fail closed: a daemon that names no machine id counts as remote, and
// until api.version answers the files count as elsewhere; the header waits
// for the host's name.
func TestRemoteFailsClosed(t *testing.T) {
	m, _ := remoteSetup(t, "")
	if !m.remote() || !strings.HasPrefix(headerLine(m), "sulky_ on devbox") {
		t.Fatalf("no machine id: remote %v, header %q", m.remote(), headerLine(m))
	}
	m = New(nil, nil, OtherSocket())
	if !m.remote() || m.remoteHost() != "" {
		t.Fatalf("before api.version: remote %v, host %q", m.remote(), m.remoteHost())
	}
}

// o on a remote daemon's workspace starts no editor here, even without
// one configured there: the foot names the path on devbox.
func TestRemoteOpen(t *testing.T) {
	m, f := remoteSetup(t, "there")
	f.data[api.MConfigEditor] = api.EditorConfig{Name: "auto", Known: knownEds}
	f.data[api.MWorkspaceOpen] = api.WorkspaceOpenResult{Target: "/home/berk/.sulky/worktrees/shop/feat", Argv: []string{"code", "/home/berk/.sulky/worktrees/shop/feat"}, Editor: "VS Code"}
	m.exec = func(args ...string) *exec.Cmd { t.Fatalf("ran %v", args); return nil }
	key(t, m, "g")
	selectRef(t, m, "shop/feat")
	key(t, m, "o")
	want := "o: the files are on devbox – open them there: /home/berk/.sulky/worktrees/shop/feat"
	if m.flash != want || m.flashErr {
		t.Fatalf("flash %q (error %v)", m.flash, m.flashErr)
	}
	if v := ansi.Strip(m.render()); !strings.Contains(v, want) {
		t.Fatalf("foot lacks the path:\n%s", v)
	}
	key(t, m, "?")
	if v := helpText(m); !strings.Contains(v, "open in editor") {
		t.Fatalf("help must keep o for a remote daemon:\n%s", v)
	}
}

// Attachments for a remote daemon that fit go as content within the
// prompt; one that is not there stays here with its reason, inline, and
// the prompt goes without it. The same files for a daemon on this machine
// go as paths. (What does not fit uploads: uploads_test.go.)
func TestRemoteAttachments(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	note := write("note.txt", []byte("hello\n"))
	png := write("shot.png", append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 2000)...))
	gone := filepath.Join(dir, "gone.md")

	m, f := remoteSetup(t, "there")
	selectRef(t, m, "shop/feat")
	key(t, m, "p")
	typeText(m, "compare")
	for _, p := range []string{note, png, gone} {
		m.Update(kp("ctrl+o"))
		typeText(m, p)
		key(t, m, "enter")
	}
	v := ansi.Strip(m.render())
	for _, want := range []string{
		"note.txt text · 6 B",
		"shot.png image · 2 KB",
		"● gone.md stays here – not found here",
		"ctrl+x removes a file",
	} {
		if !strings.Contains(v, want) {
			t.Errorf("composer lacks %q:\n%s", want, v)
		}
	}
	key(t, m, "enter")
	c := lastCall(f, api.MSessionPrompt)
	pngData, _ := os.ReadFile(png)
	for _, want := range []string{
		`"data":"` + base64.StdEncoding.EncodeToString([]byte("hello\n")) + `","mime_type":"text/plain","name":"note.txt"`,
		`"data":"` + base64.StdEncoding.EncodeToString(pngData) + `","mime_type":"image/png","name":"shot.png"`,
	} {
		if !strings.Contains(c, want) {
			t.Errorf("prompt lacks %s:\n%.400s", want, c)
		}
	}
	for _, not := range []string{"gone.md", `"path"`} {
		if strings.Contains(c, not) {
			t.Errorf("prompt carries %s:\n%.400s", not, c)
		}
	}
	if len(f.find(api.MUploadBegin)) != 0 {
		t.Fatal("files that fit must not upload")
	}

	// The same files for a daemon on this machine: paths, the daemon reads them.
	m, f = remoteSetup(t, "here")
	selectRef(t, m, "shop/feat")
	key(t, m, "p")
	m.Update(kp("ctrl+o"))
	typeText(m, note)
	key(t, m, "enter")
	if v := ansi.Strip(m.render()); !strings.Contains(v, "attached note.txt  ctrl+x removes them") {
		t.Fatalf("local composer:\n%s", v)
	}
	key(t, m, "enter")
	if c := lastCall(f, api.MSessionPrompt); !strings.Contains(c, `"attachments":[{"path":"`+note+`"}]`) {
		t.Fatalf("local prompt: %s", c)
	}
}

// The content total is held as the CLI holds it, but a file that would
// cross it uploads instead of staying: the ones before it go as content.
func TestRemoteAttachmentsTotal(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	raw := 3_900_000 // its base64 fits the 5 MB image limit; four of them do not fit the total
	for _, n := range []string{"a.png", "b.png", "c.png", "d.png"} {
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, raw-8)...), 0o644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	plan := planFiles(paths, true, nil, upLimits{max: 200 << 20, host: "devbox"})
	for i, r := range plan[:3] {
		if r.stays != "" || r.up != nil || r.att.MimeType != "image/png" {
			t.Errorf("image %d: stays %q, upload %v, mime %q", i, r.stays, r.up != nil, r.att.MimeType)
		}
	}
	if plan[3].up == nil || plan[3].stays != "" {
		t.Errorf("the fourth image: stays %q, upload %v", plan[3].stays, plan[3].up != nil)
	}
	if plan := planFiles(paths, false, nil, upLimits{max: 200 << 20, host: "devbox"}); plan[3].up != nil || plan[3].stays == "" {
		t.Errorf("without a workspace the fourth stays here: %+v", plan[3])
	}
	if attention.RemoteMaxTotal>>20 != 20 {
		t.Fatal("the total in the test is 20 MB")
	}
}

func TestSizeWords(t *testing.T) {
	for n, want := range map[int64]string{812: "812 B", 412 << 10: "412 KB", 72 << 20 / 10: "7.2 MB"} {
		if got := sizeWords(n); got != want {
			t.Errorf("sizeWords(%d) = %q, want %q", n, got, want)
		}
	}
}

// With the SSH host known (the app sets SULKY_SSH_HOST), o on a remote
// daemon's workspace starts an editor of this machine that can open files
// over SSH, through `sulky ws open` as for a local daemon; without a host,
// or without such an editor, or with [editor] remote = "off", the foot
// still names the path there.
func TestRemoteOpenEditor(t *testing.T) {
	const there = "/home/berk/.sulky/worktrees/shop/feat"
	pathOnly := "o: the files are on devbox – open them there: " + there
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "zed"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, host, remote string
		editors            string // the folder editors are looked up in
		want               string // the foot
		ran                bool   // `sulky ws open` ran
	}{
		{"auto with an editor", "devbox", "auto", bin, "opened the worktree in Zed on devbox · zed ssh://devbox/…/shop/feat", true},
		{"named", "devbox", "zed", bin, "opened the worktree in Zed on devbox · zed ssh://devbox/…/shop/feat", true},
		{"no host known", "", "auto", bin, pathOnly, false},
		{"off", "devbox", "off", bin, pathOnly, false},
		{"named editor with no remote form", "devbox", "sublime", bin, pathOnly, false},
		{"no editor here", "devbox", "auto", t.TempDir(), pathOnly, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := fixture()
			f.data[api.MVersion] = api.VersionResult{API: api.Version, MachineID: "there", Home: "/home/berk"}
			f.data[api.MSystemCheck] = api.SystemCheckResult{Host: "devbox", MachineID: "there"}
			f.data[api.MConfigEditor] = api.EditorConfig{Name: "auto", Remote: c.remote, Known: knownEds}
			f.data[api.MWorkspaceOpen] = api.WorkspaceOpenResult{Target: there, Folders: []string{there}}
			m := New(func() (Conn, error) { return f, nil }, nil, OtherSocket(), SSHHost(c.host))
			m.after = testAfter
			m.now = func() time.Time { return galleryNow }
			m.machine.localID = func() string { return "here" }
			m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
			drive(t, m, m.Init(), 0)
			m.editorEnv = func() (string, []string) { return c.editors, nil }
			var ran [][]string
			m.exec = func(args ...string) *exec.Cmd {
				ran = append(ran, args)
				return exec.Command("true")
			}
			key(t, m, "g")
			selectRef(t, m, "shop/feat")
			key(t, m, "o")
			if m.flash != c.want || m.flashErr {
				t.Fatalf("flash %q (error %v), want %q", m.flash, m.flashErr, c.want)
			}
			if c.ran != (len(ran) == 1) || (c.ran && !slices.Equal(ran[0], []string{"ws", "open", "shop/feat"})) {
				t.Fatalf("ran %v, want ws open: %v", ran, c.ran)
			}
			if got := f.find(api.MWorkspaceOpen); len(got) != 1 || !strings.Contains(got[0], `"remote":true`) {
				t.Fatalf("workspace.open: %v (the daemon must resolve no editor)", got)
			}
		})
	}
}
