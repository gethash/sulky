package tui

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/paths"
	"github.com/gethash/sulky/internal/terminal"
	"github.com/gethash/sulky/internal/testenv"
)

type clientConn struct{ *api.Client }

func (c clientConn) Events() <-chan api.Event { return c.Client.Events }

// TestUIAgainstDaemon runs the real program against a real daemon with the
// fake agent: approve from the inbox by key, watch the transcript update
// live, send a prompt; the subagent list and one subagent; N with a place
// and a prompt; rename a terminal; p after a crash.
func TestUIAgainstDaemon(t *testing.T) {
	if testing.Short() {
		t.Skip("integration")
	}
	bins, err := testenv.Build()
	if err != nil {
		t.Fatal(err)
	}
	defer bins.Remove()
	home := testenv.Home(t)
	testenv.GitIdentity(t)
	repo := filepath.Join(t.TempDir(), "site")
	os.MkdirAll(repo, 0o755)
	exec.Command("git", "-C", repo, "init", "-q", "-b", "main").Run()
	exec.Command("git", "-C", repo, "commit", "-q", "--allow-empty", "-m", "i").Run()
	cfg := fmt.Sprintf("[harness.fake]\ncommand=[%q]\nauth=\"provider\"\n[project.shop]\nharness=\"fake\"\n[[project.shop.repo]]\nname=\"site\"\npath=%q\n", bins.Fake, repo)
	os.WriteFile(filepath.Join(home, "config.toml"), []byte(testenv.Config(cfg)), 0o600)
	layout := paths.Layout{Home: home}
	d := exec.Command(bins.Sulky, "daemon")
	d.Env = bins.Env(home)
	if err := d.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if c, err := api.Dial(layout.APISocket()); err == nil {
			for _, ws := range []string{"shop", "shop/say-hi"} {
				var terms []terminal.Info
				c.Call(context.Background(), api.MTerminalList, api.WorkspaceRef{Workspace: ws}, &terms)
				for _, tm := range terms {
					if tm.Running {
						c.Call(context.Background(), api.MTerminalKill, api.TerminalID{ID: tm.ID}, nil)
					}
				}
				c.Call(context.Background(), api.MSessionStop, api.Target{Workspace: ws}, nil)
				for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
					var s struct {
						ID      string `json:"id"`
						EndedAt int64  `json:"ended_at"`
					}
					if err := c.Call(context.Background(), api.MSessionGet, api.Target{Workspace: ws}, &s); err != nil || s.EndedAt != 0 {
						break
					}
				}
			}
			c.Close()
		}
		d.Process.Signal(syscall.SIGTERM)
		d.Wait()
		if r := bins.TakeRaceReports(); r != "" {
			t.Errorf("data race in a sulky process:\n%s", r)
		}
	}()
	dial := func() (Conn, error) {
		c, err := api.Dial(layout.APISocket())
		if err != nil {
			return nil, err
		}
		return clientConn{c}, nil
	}
	var c Conn
	for i := 0; i < 100; i++ {
		if c, _ = dial(); c != nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if c == nil {
		t.Fatal("daemon not up")
	}
	defer c.Close()
	if err := c.Call(context.Background(), api.MSessionStart, api.SessionStartParams{Workspace: "shop", Prompt: "PERMIT"}, nil); err != nil {
		t.Fatal(err)
	}

	p := tea.NewProgram(New(dial, nil), tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithoutRenderer())
	done := make(chan error, 1)
	go func() { _, err := p.Run(); done <- err }()
	defer func() { p.Quit(); <-done }()
	// The program sends its own size when it starts: 0×0 without a
	// terminal, which the model reads as 100×30. Ours can arrive before
	// or after it, so ask for the same size; at 120 columns and more a
	// subagent opens beside its session, which this test does not expect.
	p.Send(tea.WindowSizeMsg{Width: 100, Height: 30})

	view := func() string {
		ch := make(chan string, 1)
		p.Send(probeMsg{ch})
		select {
		case v := <-ch:
			return v
		case <-time.After(2 * time.Second):
			return ""
		}
	}
	waitFor := func(wants ...string) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		var v string
		for time.Now().Before(deadline) {
			v = view()
			ok := true
			for _, w := range wants {
				if !strings.Contains(v, w) {
					ok = false
				}
			}
			if ok {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("view never showed %q:\n%s", wants, v)
	}
	keys := func(s string) {
		for _, r := range s {
			p.Send(kp(string(r)))
		}
	}

	enter := func() { p.Send(kp("enter")) }
	esc := func() { p.Send(kp("esc")) }

	waitFor("Needs you (1)", "APPROVAL", "· shop ·", "⏸ echo hi", "» PERMIT")
	keys("a")
	waitFor("permission: allow-once", "WAITING", "✓ allowed once")
	keys("p")
	keys("hello ui")
	enter()
	waitFor("» hello ui", "echo: hello ui")
	enter() // its Board, narrowed to shop
	waitFor("│ shop", "▶ Fake session", "direct main")
	esc() // every project
	waitFor("│ all projects", "shop · ")
	esc() // the Inbox
	waitFor("Projects", "▼ shop")

	// v: the run's subagents, a nested one after the one that started it.
	keys("p")
	keys("SUBAGENT NESTED")
	enter()
	waitFor("subagent done", "2 subagents")
	keys("v")
	waitFor("Subagents · Fake session", "Survey files", "Count lines", "done ·")
	enter()
	waitFor("Fake session › subagent", "task from the agent", "list the files", "└ ls")
	esc()
	waitFor("Subagents · Fake session")
	esc()
	waitFor("Projects", "▼ shop")

	// x stops one subagent that runs in the foreground; the turn goes on.
	keys("p")
	keys("SUBAGENT HANG")
	enter()
	waitFor("3 subagents")
	keys("v")
	waitFor("Subagents · Fake session", "running ·", "x stop")
	keys("x")
	waitFor("stopped the subagent “Survey files” – the agent goes on")
	waitFor("cancelled ·")
	esc()
	waitFor("subagent cancelled")

	// N: direct in the project folder, the prompt names the workspace and
	// starts its agent.
	keys("N")
	waitFor("‹ new branch from main ›")
	p.Send(kp("tab"))
	p.Send(kp("tab"))
	waitFor("‹ direct in the project folder ›", "works in")
	keys("say hi")
	enter()
	waitFor("workspace shop/say-hi created", "» say hi", "echo: say hi")
	// The agent's title comes after the workspace: the picker below is
	// headed by it, so the selected row must show it first.
	waitFor(">   Fake session")

	// t: rename a terminal the daemon runs.
	if err := c.Call(context.Background(), api.MTerminalOpen, api.TerminalOpenParams{Workspace: "shop/say-hi", Name: "sleeper", Command: "sleep 60"}, nil); err != nil {
		t.Fatal(err)
	}
	keys("t")
	waitFor("Terminals · Fake session", "sleeper", "● running", "sleep 60")
	keys("e")
	p.Send(kp("ctrl+u"))
	keys("nap")
	enter()
	waitFor("renamed to nap", "nap ")
	var terms []terminal.Info
	if err := c.Call(context.Background(), api.MTerminalList, api.WorkspaceRef{Workspace: "shop/say-hi"}, &terms); err != nil || len(terms) != 1 || terms[0].Title != "nap" {
		t.Fatalf("terminal after rename: %+v %v", terms, err)
	}
	keys("x")
	waitFor("stop nap? it is still running")
	keys("y")
	waitFor("stopped nap")
	esc()
	waitFor("Projects", "▼ shop")

	// p after a crash brings the agent back and sends the prompt.
	keys("p")
	keys("CRASH")
	enter()
	waitFor("ERROR")
	keys("p")
	waitFor("brings the agent back")
	keys("back again")
	enter()
	waitFor("echo: back again")
}
