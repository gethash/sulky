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
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/testenv"
)

// ptyDaemon is a daemon with the fake agent and one project "shop" for
// the tests that run `sulky ui` in a real terminal.
type ptyDaemon struct {
	bins   testenv.Bins
	home   string
	layout paths.Layout
	repo   string
	cmd    *exec.Cmd // the daemon's process (restart replaces it)
}

// startPTYDaemon starts it; extra is TOML added to its config.toml
// (more harnesses, a project's settings).
func startPTYDaemon(t *testing.T, extra ...string) *ptyDaemon {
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
	d.repo = filepath.Join(t.TempDir(), "site")
	os.MkdirAll(d.repo, 0o755)
	exec.Command("git", "-C", d.repo, "init", "-q", "-b", "main").Run()
	exec.Command("git", "-C", d.repo, "commit", "-q", "--allow-empty", "-m", "i").Run()
	cfg := fmt.Sprintf("[harness.fake]\ncommand=[%q]\nauth=\"provider\"\n[project.shop]\nharness=\"fake\"\n[[project.shop.repo]]\nname=\"site\"\npath=%q\n", bins.Fake, d.repo)
	for _, x := range extra {
		cfg += "\n" + strings.ReplaceAll(x, "{fake}", fmt.Sprintf("%q", bins.Fake)) + "\n"
	}
	os.WriteFile(filepath.Join(d.home, "config.toml"), []byte(testenv.Config(cfg)), 0o600)
	d.start(t)
	t.Cleanup(func() {
		_ = d.call(api.MSessionStop, api.Target{Workspace: "shop"}, nil)
		testenv.Eventually(t, 10*time.Second, "the session ends", func() bool {
			var s struct {
				EndedAt int64 `json:"ended_at"`
			}
			return d.call(api.MSessionGet, api.Target{Workspace: "shop"}, &s) != nil || s.EndedAt != 0
		})
		d.stop()
		if t.Failed() {
			t.Logf("daemon log (tail):\n%s", d.logTail())
		}
		if r := bins.TakeRaceReports(); r != "" {
			t.Errorf("data race in a sulky process:\n%s", r)
		}
	})
	return d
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

// TestUIRewindBeforeFirstInTerminal (hand test, TUI: z on the first turn)
// goes back to before the first prompt in a real terminal: the first turn
// offers a new run, the footer asks before the files go back, and then a
// new run is the workspace's session, the file the first turn wrote is
// gone and that turn's prompt waits in the composer.
func TestUIRewindBeforeFirstInTerminal(t *testing.T) {
	if testing.Short() {
		t.Skip("integration")
	}
	d := startPTYDaemon(t)
	d.turns(t, "WRITE:first.txt", "hello")
	var before struct {
		ID string `json:"id"`
	}
	if err := d.call(api.MSessionGet, api.Target{Workspace: "shop"}, &before); err != nil {
		t.Fatal(err)
	}
	s := d.openUI(t, 110, 32, color.Black)
	s.waitFor("shop")
	s.key(uv.KeyEnter)
	s.waitFor("Edit first.txt +1")
	s.keys("z")
	s.waitFor("turn 2  hello", "turn 1  WRITE:first.txt")
	s.key(uv.KeyDown)
	s.waitFor("▶ turn 1")
	s.key(uv.KeyEnter)
	s.waitFor("to before turn 1:", "new run and files", "new run only", "a new run starts here without the conversation")
	if strings.Contains(s.text(), "conversation only") {
		t.Fatalf("before turn 1 offers a fork:\n%s", s.text())
	}
	s.frameHolds()
	s.key(uv.KeyEnter)
	s.waitFor("rewind 1 file to before turn 1?")
	s.keys("y")
	s.waitFor("a new run, as before turn 1")
	testenv.Eventually(t, 10*time.Second, "a new run is the workspace's session", func() bool {
		var now struct {
			ID string `json:"id"`
		}
		return d.call(api.MSessionGet, api.Target{Workspace: "shop"}, &now) == nil && now.ID != "" && now.ID != before.ID
	})
	if _, err := os.Stat(filepath.Join(d.repo, "first.txt")); !os.IsNotExist(err) {
		t.Fatalf("the first turn's file is still there: %v", err)
	}
	s.waitFor("WRITE:first.txt")
	s.frameHolds()
}

// turns starts the workspace's session on the first prompt and sends the
// others, each after the turn before ended.
func (d *ptyDaemon) turns(t *testing.T, prompts ...string) {
	t.Helper()
	for i, p := range prompts {
		var err error
		if i == 0 {
			err = d.call(api.MSessionStart, api.SessionStartParams{Workspace: "shop", Prompt: p}, nil)
		} else {
			err = d.call(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "shop"}, Text: p}, nil)
		}
		if err != nil {
			t.Fatal(err)
		}
		testenv.Eventually(t, 10*time.Second, p+": the turn ends", func() bool {
			var s struct {
				State     string `json:"state"`
				LastEvent int64  `json:"last_event_seq"`
			}
			var h api.SessionContextHistoryResult
			return d.call(api.MSessionGet, api.Target{Workspace: "shop"}, &s) == nil && s.State == "awaiting_input" &&
				d.call(api.MSessionContextHistory, api.Target{Workspace: "shop"}, &h) == nil && len(h.Turns) == i+1
		})
	}
}

// TestUIProjectOptionsInTerminal (hand test, TUI: m on a project) opens a
// project's options from its line, sets Agent workspaces to start and
// the workspace limit to one more than its default, and enter writes
// both into config.toml.
func TestUIProjectOptionsInTerminal(t *testing.T) {
	if testing.Short() {
		t.Skip("integration")
	}
	d := startPTYDaemon(t)
	d.turns(t, "hello")
	s := d.openUI(t, 160, 32, color.Black)
	s.waitFor("▼ shop")
	s.keys("j") // from the inbox's entry down to the project's line
	s.waitFor("m options")
	s.keys("m")
	s.waitFor("Project options · shop", "Agent workspaces", "Workspace limit   ‹ 3 ›")
	s.frameHolds()
	for i := 0; !strings.Contains(s.text(), "‹ start ›"); i++ {
		if i == 3 {
			t.Fatalf("no start among the values:\n%s", s.text())
		}
		s.keys("l")
		time.Sleep(100 * time.Millisecond)
	}
	s.waitFor("an agent starts at most 3 at once")
	s.keys("j")
	s.keys("l")
	s.waitFor("‹ 4 ›", "at most 4 at once")
	s.key(uv.KeyEnter)
	s.waitFor("max_agent_workspaces = 4")
	testenv.Eventually(t, 5*time.Second, "config.toml has both", func() bool {
		b, _ := os.ReadFile(filepath.Join(d.home, "config.toml"))
		c := string(b)
		return strings.Contains(c, `agent_workspaces = 'start'`) && strings.Contains(c, "max_agent_workspaces = 4")
	})
}

// TestUIRestoreInTerminal (hand test, TUI: R on an archived workspace)
// unfolds a project's archived line, picks the archived workspace and
// restores it: R's confirm names what the repo does, tab walks the
// places (the branch field, direct in the project folder) and each place
// gets its dry run, enter restores it as a new branch.
func TestUIRestoreInTerminal(t *testing.T) {
	if testing.Short() {
		t.Skip("integration")
	}
	d := startPTYDaemon(t)
	d.turns(t, "hello")
	if err := d.call(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "shop", Name: "tax"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := d.call(api.MSessionStart, api.SessionStartParams{Workspace: "shop/tax", Prompt: "WRITE:t.txt"}, nil); err != nil {
		t.Fatal(err)
	}
	testenv.Eventually(t, 10*time.Second, "shop/tax ends its turn", func() bool {
		var s struct {
			State string `json:"state"`
		}
		return d.call(api.MSessionGet, api.Target{Workspace: "shop/tax"}, &s) == nil && s.State == "awaiting_input"
	})
	if err := d.call(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "shop/tax", Force: true, Stop: true}, nil); err != nil {
		t.Fatal(err)
	}
	s := d.openUI(t, 160, 40, color.Black)
	s.waitFor("► archived · 1")
	for i := 0; !strings.Contains(s.text(), "archived in shop · space or enter shows them"); i++ {
		if i == 8 {
			t.Fatalf("never reached the archived line:\n%s", s.text())
		}
		s.keys("j")
		time.Sleep(100 * time.Millisecond)
	}
	s.keys(" ")
	s.waitFor("▼ archived · 1", "↓ picks one")
	s.keys("j")
	s.waitFor("archived today")
	s.keys("R")
	s.waitFor("as tax?", "site: continue sulky/tax", "place ‹ new branch ›", "e name · b branch · tab place")
	s.frameHolds()
	s.key(uv.KeyTab) // to place branch: it asks for the branch
	s.key(uv.KeyEnter)
	s.key(uv.KeyTab)
	s.key(uv.KeyTab) // past the branch field to direct
	s.waitFor("place ‹ direct in the project folder ›", "the work stays on sulky/tax")
	s.frameHolds()
	s.key(uv.KeyTab)
	s.waitFor("place ‹ new branch ›")
	s.key(uv.KeyEnter)
	s.waitFor("restored")
	testenv.Eventually(t, 10*time.Second, "shop/tax is back", func() bool {
		var list []struct {
			Name       string `json:"name"`
			ArchivedAt int64  `json:"archived_at"`
		}
		if d.call(api.MWorkspaceList, api.WorkspaceListParams{Project: "shop"}, &list) != nil {
			return false
		}
		for _, w := range list {
			if w.Name == "tax" && w.ArchivedAt == 0 {
				return true
			}
		}
		return false
	})
}

// TestUIPlanGroupsInTerminal (hand test, TUI: the footer's plan windows
// per model group) runs a Codex-like harness whose model-specific limit
// (GPT-5.3-Codex-Spark at 50 %) binds harder than its main one (8 %):
// the footer names the group beside the main windows.
func TestUIPlanGroupsInTerminal(t *testing.T) {
	if testing.Short() {
		t.Skip("integration")
	}
	d := startPTYDaemon(t, `[harness.codex]
command = [{fake}]
env     = { FAKE_CODEX_LIMITS = "8,2", FAKE_CODEX_LIMITS_BY_ID = "codex_spark,GPT-5.3-Codex-Spark,50,20" }`)
	if err := d.call(api.MSessionStart, api.SessionStartParams{Workspace: "shop", Harness: "codex", Prompt: "hello"}, nil); err != nil {
		t.Fatal(err)
	}
	testenv.Eventually(t, 15*time.Second, "codex's plan windows", func() bool {
		var u api.AccountUsageResult
		return d.call(api.MAccountUsage, nil, &u) == nil && len(u.Windows) >= 3
	})
	for _, w := range []int{180, 200} { // the footer's keys win; Z compact takes room at 160
		s := d.openUI(t, w, 24, color.Black)
		s.waitFor("GPT-5.3-Codex-Spark 5h 50%")
		s.frameHolds()
	}
	// Narrow, the windows give way; the frame still holds.
	s := d.openUI(t, 80, 24, color.Black)
	s.waitFor("Fake session")
	s.frameHolds()
}

// TestUIPlannerModelNamesInTerminal (hand test, TUI: the step trail of a
// planner) starts a workspace through sulky's start_workspace with a
// model id: the planner's trail names the model as its harness lists it
// ("Fake M1"), not by its id.
func TestUIPlannerModelNamesInTerminal(t *testing.T) {
	if testing.Short() {
		t.Skip("integration")
	}
	d := startPTYDaemon(t)
	start := "start"
	if err := d.call(api.MProjectUpdate, api.ProjectUpdateParams{Project: "shop", AgentWorkspaces: &start}, nil); err != nil {
		t.Fatal(err)
	}
	d.turns(t, `MCPCALL:sulky.start_workspace {"harness":"fake","model":"m1","name":"kid","prompt":"hello child"}`)
	s := d.openUI(t, 160, 32, color.Black)
	s.waitFor("▼ shop")
	s.key(uv.KeyEnter)
	s.waitFor("Started workspace shop/kid", "Fake M1")
	if strings.Contains(s.text(), "· m1") {
		t.Fatalf("the trail names the model by its id:\n%s", s.text())
	}
	s.frameHolds()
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

// TestUIPlanInTerminal (hand test, TUI: i, the plan pager) reads a plan
// the fake agent asks to leave plan mode with, in a real terminal: i opens
// the pager over the whole screen with the request's options at its foot,
// 1 answers with the first, and after the decision i shows the plan
// read-only with how it ended.
func TestUIPlanInTerminal(t *testing.T) {
	if testing.Short() {
		t.Skip("integration")
	}
	d := startPTYDaemon(t)
	if err := d.call(api.MSessionStart, api.SessionStartParams{Workspace: "shop", Prompt: "PLANEXIT"}, nil); err != nil {
		t.Fatal(err)
	}
	s := d.openUI(t, 140, 30, color.Black)
	s.waitFor("Approve Plan · Write hi.txt · 4 lines", "i read plan · a exit plan, keep asking · x keep planning")
	s.keys("i")
	s.waitFor("1 Exit Plan, Keep Asking", "4 Keep Planning", "1. Write hi.txt with one line.", "q/esc close")
	if ls := s.lines(); !strings.HasPrefix(ls[0], "plan · ") || !strings.Contains(ls[len(ls)-1], "q/esc close") {
		t.Fatalf("the pager does not fill the screen:\n%s", s.text())
	}
	s.keys("1")
	testenv.Eventually(t, 10*time.Second, "the plan is decided", func() bool {
		var sess store.Session
		return d.call(api.MSessionGet, api.Target{Workspace: "shop"}, &sess) == nil && sess.LastPlan != nil && sess.LastPlan.Decided != nil
	})
	s.waitFor("allowed once", "sulky")
	s.keys("i")
	s.waitFor("✓ approved · Exit Plan, Keep Asking · ", "1. Write hi.txt with one line.")
	if strings.Contains(s.text(), "1 Exit Plan") {
		t.Fatalf("a decided plan offers options:\n%s", s.text())
	}
	s.keys("q")
	s.waitFor("sulky")
}

// TestUIProjectGroupsInTerminal (hand test, TUI: J/K, G and e on a group
// in Projects) groups a project, moves it out of the group again and
// renames the group, against a real daemon: the daemon's [sidebar] in
// config.toml follows each key, and the list is the daemon's layout.
func TestUIProjectGroupsInTerminal(t *testing.T) {
	if testing.Short() {
		t.Skip("integration")
	}
	project := func(id string) string {
		dir := filepath.Join(t.TempDir(), id)
		os.MkdirAll(dir, 0o755)
		exec.Command("git", "-C", dir, "init", "-q", "-b", "main").Run()
		exec.Command("git", "-C", dir, "commit", "-q", "--allow-empty", "-m", "i").Run()
		return fmt.Sprintf("[project.%s]\nharness=\"fake\"\n[[project.%s.repo]]\nname=\"site\"\npath=%q\n", id, id, dir)
	}
	d := startPTYDaemon(t, project("blog"), project("docs"))
	config := func() string {
		b, _ := os.ReadFile(filepath.Join(d.home, "config.toml"))
		return string(b)
	}
	s := d.openUI(t, 100, 30, color.Black)
	s.waitFor("▼ blog", "▼ docs", "▼ shop")
	s.keys("k") // from blog's main workspace to its line
	s.waitFor("J/K move · G group")

	s.keys("G")
	s.waitFor("group name (empty: New Group):")
	s.keys("Work")
	s.key(uv.KeyEnter)
	s.waitFor("▼ Work ───", "group Work made with blog")
	testenv.Eventually(t, 5*time.Second, "config.toml has [sidebar] with the group", func() bool {
		c := config()
		return strings.Contains(c, "[sidebar]") && strings.Contains(c, "Work")
	})
	if i, j := strings.Index(s.text(), "▼ docs"), strings.Index(s.text(), "▼ Work"); i < 0 || j < i {
		t.Fatalf("the ungrouped projects come before the group:\n%s", s.text())
	}

	// K on the group's first project takes it out again; the group goes.
	s.keys("K")
	s.waitFor("blog left Work · Work had no project left and is gone")
	if strings.Contains(s.text(), "▼ Work") {
		t.Fatalf("an emptied group stays:\n%s", s.text())
	}
	if i, j := strings.Index(s.text(), "▼ shop"), strings.Index(s.text(), "▼ blog"); i < 0 || j < i {
		t.Fatalf("blog is the last ungrouped project now:\n%s", s.text())
	}

	// G on a project, then e on the group's header renames it.
	s.keys("G")
	s.waitFor("group name")
	s.keys("Old")
	s.key(uv.KeyEnter)
	s.waitFor("group Old made with blog")
	s.keys("k") // the group's header
	s.waitFor("e rename · J/K move · G ungroup")
	s.keys("e")
	s.waitFor("rename group: Old")
	s.keys("\x7f\x7f\x7fNew") // backspace ×3
	s.key(uv.KeyEnter)
	s.waitFor("▼ New ───")
	testenv.Eventually(t, 5*time.Second, "config.toml names the renamed group", func() bool {
		return strings.Contains(config(), "New") && !strings.Contains(config(), "Old")
	})
}
