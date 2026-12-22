package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"image/color"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/creack/pty"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/paths"
	"github.com/gethash/sulky/internal/terminal"
	"github.com/gethash/sulky/internal/testenv"
)

// ptyDaemon is a daemon with the fake agent and one project "shop" for
// the tests that run `sulky ui` in a real terminal.
type ptyDaemon struct {
	bins   testenv.Bins
	home   string
	layout paths.Layout
	cmd    *exec.Cmd // the daemon's process (restart replaces it)
}

// startPTYDaemon starts it.
func startPTYDaemon(t *testing.T) *ptyDaemon {
	t.Helper()
	bins, err := testenv.Build()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(bins.Remove)
	d := &ptyDaemon{bins: bins, home: testenv.Home(t)}
	d.layout = paths.Layout{Home: d.home}
	testenv.GitIdentity(t)
	// The temp folder as it is, unresolved: on macOS it sits behind
	// /var → /private/var, harnesses name files resolved, and an edit's
	// +n −m still has to match (workspace.diff's real_path).
	repo := filepath.Join(t.TempDir(), "site")
	os.MkdirAll(repo, 0o755)
	exec.Command("git", "-C", repo, "init", "-q", "-b", "main").Run()
	exec.Command("git", "-C", repo, "commit", "-q", "--allow-empty", "-m", "i").Run()
	cfg := fmt.Sprintf("[harness.fake]\ncommand=[%q]\nauth=\"provider\"\n[project.shop]\nharness=\"fake\"\n[[project.shop.repo]]\nname=\"site\"\npath=%q\n", bins.Fake, repo)
	os.WriteFile(filepath.Join(d.home, "config.toml"), []byte(testenv.Config(cfg)), 0o600)
	d.start(t)
	t.Cleanup(func() {
		// Shims outlive the daemon: every session and terminal a test
		// started (a planner's child, an attached terminal) is stopped
		// before it, and what still runs afterwards is ended and, after a
		// daemon that stopped everything, fails the test.
		stopped := d.stopAll(t)
		d.stop()
		if stopped {
			// Stopped sessions' shims go once the daemon told them to close.
			for deadline := time.Now().Add(5 * time.Second); len(testenv.Shims(bins.Dir, d.home)) > 0 && time.Now().Before(deadline); {
				time.Sleep(100 * time.Millisecond)
			}
		}
		found, survivors := testenv.KillShims(bins.Dir, d.home)
		if stopped && len(found) > 0 {
			t.Errorf("shims left behind after the teardown stopped every session and terminal:\n%s", strings.Join(found, "\n"))
		}
		if len(survivors) > 0 {
			t.Errorf("shims still running after SIGKILL:\n%s", strings.Join(survivors, "\n"))
		}
		if t.Failed() {
			t.Logf("daemon log (tail):\n%s", d.logTail())
		}
		if r := bins.TakeRaceReports(); r != "" {
			t.Errorf("data race in a sulky process:\n%s", r)
		}
	})
	return d
}

// stopAll stops every running session and terminal of the daemon and
// waits until they ended. It reports false when the daemon no longer
// answers (a test stopped it): then nothing could be stopped.
func (d *ptyDaemon) stopAll(t *testing.T) bool {
	t.Helper()
	var v api.VersionResult
	if d.call(api.MVersion, nil, &v) != nil {
		return false
	}
	running := func() (sessions, terms []string) {
		var st api.StatusResult
		_ = d.call(api.MStatus, nil, &st)
		for _, r := range st.Rows {
			if r.Session != nil && r.Session.EndedAt == 0 {
				sessions = append(sessions, r.Workspace.Ref())
			}
		}
		var ts []terminal.Info
		_ = d.call(api.MTerminalList, api.WorkspaceRef{}, &ts)
		for _, x := range ts {
			if x.Running {
				terms = append(terms, x.ID)
			}
		}
		return sessions, terms
	}
	sessions, terms := running()
	for _, ref := range sessions {
		_ = d.call(api.MSessionStop, api.Target{Workspace: ref}, nil)
	}
	for _, id := range terms {
		_ = d.call(api.MTerminalKill, api.TerminalID{ID: id}, nil)
	}
	// Not testenv.Eventually: a Fatal would skip the rest of the cleanup,
	// which ends the shims.
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		s, ts := running()
		if len(s) == 0 && len(ts) == 0 {
			return true
		}
		if time.Now().After(deadline) {
			t.Errorf("still running 10s into the teardown: sessions %v, terminals %v", s, ts)
			return true
		}
	}
}

// start runs the daemon and waits until it has recovered its sessions.
func (d *ptyDaemon) start(t *testing.T) {
	t.Helper()
	d.cmd = exec.Command(d.bins.Sulky, "daemon")
	d.cmd.Env = d.bins.Env(d.home)
	logf, err := os.OpenFile(d.logPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer logf.Close() // the daemon keeps its own copy
	d.cmd.Stdout, d.cmd.Stderr = logf, logf
	if err := d.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	testenv.Eventually(t, 10*time.Second, "the daemon comes up", func() bool {
		var v api.VersionResult
		return d.call(api.MVersion, nil, &v) == nil && v.Recovering == 0
	})
}

// logPath is where the daemon's output goes, across restarts.
func (d *ptyDaemon) logPath() string { return filepath.Join(d.home, "daemon-test.log") }

// logTail is the end of the daemon's output, for a failed test.
func (d *ptyDaemon) logTail() string {
	b, _ := os.ReadFile(d.logPath())
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	return strings.Join(lines[max(0, len(lines)-40):], "\n")
}

// stop ends the daemon as a restart does; sessions and terminals stay.
func (d *ptyDaemon) stop() {
	d.cmd.Process.Signal(syscall.SIGTERM)
	d.cmd.Wait()
}

func (d *ptyDaemon) call(method string, params, result any) error {
	c, err := api.Dial(d.layout.APISocket())
	if err != nil {
		return err
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return c.Call(ctx, method, params, result)
}

// screen is `sulky ui` in a pseudo-terminal, read through a VT emulator.
type screen struct {
	t  *testing.T
	vt *cvt.SafeEmulator
}

// openUI runs `sulky ui` against d in a terminal of w×h cells on the
// given background, with the theme that suits it (the UI never asks the
// terminal: SULKY_THEME, not the Mac's appearance, decides here).
func (d *ptyDaemon) openUI(t *testing.T, w, h int, bg color.Color) *screen {
	t.Helper()
	vt := cvt.NewSafeEmulator(w, h)
	vt.SetBackgroundColor(bg)
	theme := "dark"
	if r, g, b, _ := bg.RGBA(); r+g+b > 3*0x8000 {
		theme = "light"
	}
	return d.openPTY(t, w, h, vt, "SULKY_THEME="+theme, "ui")
}

// openPTY runs sulky with args in a pseudo-terminal onto vt; env adds to
// the daemon's environment. The process ends with the test.
func (d *ptyDaemon) openPTY(t *testing.T, w, h int, vt *cvt.SafeEmulator, env string, args ...string) *screen {
	t.Helper()
	cmd := exec.Command(d.bins.Sulky, args...)
	vars := []string{"TERM=xterm-256color", "COLORTERM=truecolor"}
	if env != "" {
		vars = append(vars, env)
	}
	cmd.Env = d.bins.Env(d.home, vars...)
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(w), Rows: uint16(h)})
	if err != nil {
		t.Fatal(err)
	}
	go io.Copy(vt, f) // the UI's output onto the screen
	go io.Copy(f, vt) // keys and the terminal's answers back to the UI
	t.Cleanup(func() {
		cmd.Process.Signal(syscall.SIGTERM)
		done := make(chan struct{})
		go func() { cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			cmd.Process.Kill()
			<-done
		}
		f.Close()
	})
	return &screen{t: t, vt: vt}
}

// lines is the screen as plain text, one string per row, trailing blanks
// cut.
func (s *screen) lines() []string {
	out := make([]string, s.vt.Height())
	for y := range out {
		var b strings.Builder
		for x := 0; x < s.vt.Width(); x++ {
			c := s.vt.CellAt(x, y)
			if c == nil || c.Content == "" {
				if c == nil || c.Width == 0 && c.Content == "" {
					b.WriteByte(' ')
				}
				continue
			}
			b.WriteString(c.Content)
		}
		out[y] = strings.TrimRight(b.String(), " ")
	}
	return out
}

func (s *screen) text() string { return strings.Join(s.lines(), "\n") }

// waitFor waits until the screen shows every want.
func (s *screen) waitFor(wants ...string) {
	s.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		txt, ok := s.text(), true
		for _, w := range wants {
			ok = ok && strings.Contains(txt, w)
		}
		if ok {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	s.t.Fatalf("the screen never showed %q:\n%s", wants, s.text())
}

func (s *screen) keys(text string) { s.vt.SendText(text) }

func (s *screen) key(code rune) { s.vt.SendKey(uv.KeyPressEvent{Code: code}) }

// find returns the cell position of the first occurrence of sub on the
// screen.
func (s *screen) find(sub string) (x, y int, ok bool) {
	for y, l := range s.lines() {
		if i := strings.Index(l, sub); i >= 0 {
			return len([]rune(l[:i])), y, true
		}
	}
	return 0, 0, false
}

// TestUIInTerminal (hand test, TUI: the step trail, "+n −m" in green and
// red, z Rewind, the footer's plan windows, narrow terminals and light
// backgrounds) runs `sulky ui` in a pseudo-terminal at several sizes and
// on a dark and a light background, and reads the screen as a terminal
// shows it: nothing may overrun its line (the emulator would wrap it and
// push the header off the top), the trail and the counts are there, and
// the keys reach the program as a terminal encodes them.
func TestUIInTerminal(t *testing.T) {
	if testing.Short() {
		t.Skip("integration")
	}
	d := startPTYDaemon(t)
	type sessionState struct {
		State       string `json:"state"`
		StateSince  int64  `json:"state_since"`
		LastSummary string `json:"last_summary"`
	}
	var endedAt int64 // when the last turn's state began
	for i, p := range []string{"FAIL", "WRITE:notes.txt", "EDIT", "PLANLIMIT:0.4", "PERMIT"} {
		var err error
		if i == 0 {
			err = d.call(api.MSessionStart, api.SessionStartParams{Workspace: "shop", Prompt: p}, nil)
		} else {
			err = d.call(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "shop"}, Text: p}, nil)
		}
		if err != nil {
			var dbg map[string]any
			_ = d.call(api.MSessionGet, api.Target{Workspace: "shop"}, &dbg)
			t.Fatalf("%s: %v; endedAt %d; state %v since %v seq %v summary %v", p, err, endedAt, dbg["state"], dbg["state_since"], dbg["last_event_seq"], dbg["last_summary"])
		}
		want := "awaiting_input"
		if p == "PERMIT" {
			want = "needs_approval"
		}
		// The store folds a turn's start after the prompt call returns:
		// until its state has changed since the last turn's end, "awaiting
		// input" is still that turn's, and the next prompt meets a running
		// session. Before the first turn the session also awaits input
		// for a moment after the handshake, with no summary yet.
		testenv.Eventually(t, 10*time.Second, p+": the turn ends", func() bool {
			var s sessionState
			if d.call(api.MSessionGet, api.Target{Workspace: "shop"}, &s) != nil || s.State != want || s.StateSince == endedAt || s.LastSummary == "" {
				return false
			}
			endedAt = s.StateSince
			return true
		})
	}
	// The +1 comes from the turn lines of the session's diff: what the
	// daemon has for them when the screen lacks it.
	t.Cleanup(func() {
		if !t.Failed() {
			return
		}
		var s struct {
			ID string `json:"id"`
		}
		d.call(api.MSessionGet, api.Target{Workspace: "shop"}, &s)
		var diffs []struct {
			Path      string            `json:"path"`
			Files     []json.RawMessage `json:"files"`
			TurnLines json.RawMessage   `json:"turn_lines"`
		}
		err := d.call(api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: "shop", Patch: true, Scope: api.DiffSession, Session: s.ID, Provenance: true}, &diffs)
		t.Logf("workspace.diff of session %s (err %v):", s.ID, err)
		for _, x := range diffs {
			t.Logf("  %s: %d files, turn_lines %s", x.Path, len(x.Files), x.TurnLines)
		}
	})
	light := color.RGBA{0xfa, 0xfa, 0xfa, 0xff}
	for _, c := range []struct {
		name string
		w, h int
		bg   color.Color
	}{
		{"wide", 120, 32, color.Black},
		{"standard", 80, 24, color.Black},
		{"narrow", 60, 24, color.Black},
		{"light", 80, 24, light},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := d.openUI(t, c.w, c.h, c.bg)
			s.waitFor("⏸ echo hi")
			s.key(uv.KeyEnter) // the session
			s.waitFor("Edit notes.txt +1", "Edit notes.md", "⏸ echo hi")
			if c.h >= 32 {
				s.waitFor("» FAIL", "└ failed false")
			}
			s.frameHolds()
			// +1 in the diff's green; the two-file edit gets no numbers
			x, y, _ := s.find("Edit notes.txt +1")
			if fg := s.fg(x+len("Edit notes.txt "), y); !greenish(fg) {
				t.Errorf("+1 is not green: %v", fg)
			}
			if _, y, _ := s.find("Edit notes.md"); strings.Contains(s.lines()[y], "+") {
				t.Errorf("the two-file edit has numbers: %q", s.lines()[y])
			}
			// z: the turns newest first with their files, then the choices
			s.keys("z")
			s.waitFor("Rewind · Fake session", "turn 5  PERMIT", "turn 1  FAIL", "1 file", "2 files", "5h 40%")
			_, y5, _ := s.find("turn 5")
			_, y1, _ := s.find("turn 1")
			if y5 > y1 {
				t.Errorf("turns are not newest first:\n%s", s.text())
			}
			s.frameHolds()
			for range 3 {
				s.key(uv.KeyDown)
			}
			s.waitFor("▶ turn 2")
			s.key(uv.KeyEnter)
			s.waitFor("to before turn 2", "conversation and files", "conversation only")
			s.frameHolds()
			// one Esc at a time: two at once arrive as alt+esc, as from a
			// terminal
			s.key(uv.KeyEscape)
			s.waitFor("to before which prompt?")
			s.key(uv.KeyEscape)
			s.waitFor("Edit notes.txt +1")
		})
	}
	t.Run("approve by key", func(t *testing.T) {
		s := d.openUI(t, 100, 30, color.Black)
		s.waitFor("⏸ echo hi")
		s.keys("a")
		s.waitFor("allowed once")
	})
}

// frameHolds fails when the header is not on the first row or the footer
// not on the last: a line longer than the terminal wraps and pushes them.
func (s *screen) frameHolds() {
	s.t.Helper()
	ls := s.lines()
	if !strings.HasPrefix(ls[0], "sulky") || strings.TrimSpace(ls[len(ls)-1]) == "" {
		s.t.Fatalf("the frame does not hold at %d×%d:\n%s", s.vt.Width(), s.vt.Height(), s.text())
	}
}

// fg is the foreground colour of the cell at x, y (nil: the default).
func (s *screen) fg(x, y int) color.Color {
	if c := s.vt.CellAt(x, y); c != nil {
		return c.Style.Fg
	}
	return nil
}

func greenish(c color.Color) bool {
	if c == nil {
		return false
	}
	r, g, b, _ := c.RGBA()
	return g > r && g > b
}

// TestTermAttachInTerminal (hand test, System: sulky ws term, terminals
// after a daemon restart) attaches to a workspace's terminal in a real
// terminal, types into it, detaches with Ctrl-], restarts the daemon and
// attaches again: the screen goes on where it ended and still takes keys.
func TestTermAttachInTerminal(t *testing.T) {
	if testing.Short() {
		t.Skip("integration")
	}
	d := startPTYDaemon(t)
	if err := d.call(api.MTerminalOpen, api.TerminalOpenParams{Workspace: "shop", Name: "cat", Command: "echo first-line; exec cat"}, nil); err != nil {
		t.Fatal(err)
	}
	attach := func() *screen {
		return d.openPTY(t, 80, 24, cvt.NewSafeEmulator(80, 24), "", "ws", "term", "shop", "cat")
	}
	s := attach()
	s.waitFor("first-line")
	s.keys("abc\r")
	s.waitFor("abc\nabc")
	s.keys("\x1d") // Ctrl-] detaches
	d.stop()
	d.start(t)
	s = attach()
	s.waitFor("first-line", "abc\nabc")
	s.keys("def\r")
	s.waitFor("def\ndef")
}
