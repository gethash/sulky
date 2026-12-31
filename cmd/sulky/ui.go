package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/spf13/cobra"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/paths"
	"github.com/gethash/sulky/internal/tui"
)

// uiConn adapts api.Client to tui.Conn.
type uiConn struct{ *api.Client }

func (c uiConn) Events() <-chan api.Event { return c.Client.Events }

func uiCmd() *cobra.Command {
	var theme string
	c := &cobra.Command{
		Use:   "ui",
		Short: "Open the terminal UI",
		Long:  long("The inbox, the board and each project's workspaces with their live sessions."),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			dark, err := darkBackground(theme)
			if err != nil {
				return err
			}
			// sulky decides the background itself and asks the terminal
			// nothing (no OSC 11): a terminal that does not answer would
			// block the start and swallow keys.
			profile := colorProfile()
			tui.SetLook(dark, profile)
			dial := func() (tui.Conn, error) {
				c, err := client()
				if err != nil {
					return nil, err
				}
				return uiConn{c}, nil
			}
			// The TUI's children (sulky ws term, …) run this binary
			// again; when the socket is overridden they must reach the
			// same one, so they get SULKY_SOCKET.
			// Only an overridden socket may lead to a daemon on another
			// machine; then the TUI compares machine ids (board 932).
			selfExec := tui.SelfExec()
			var opts []tui.Option
			if socket, overridden, err := paths.ResolveSocket(socketFlag, os.Getenv); err == nil && overridden {
				opts = append(opts, tui.OtherSocket(), tui.SSHHost(os.Getenv(sshHostEnv)))
				// The app's Open TUI sets both: the socket is its connection,
				// and it goes when the app quits.
				if socketFlag == "" && os.Getenv("SULKY_SOCKET") != "" && os.Getenv(sshHostEnv) != "" {
					opts = append(opts, tui.ViaApp(socket))
				}
				if selfExec != nil {
					inner := selfExec
					selfExec = func(args ...string) *exec.Cmd {
						cmd := inner(args...)
						cmd.Env = append(os.Environ(), "SULKY_SOCKET="+socket)
						return cmd
					}
				}
			}
			p := tea.NewProgram(tui.New(dial, selfExec, opts...), tea.WithColorProfile(profile))
			_, err = p.Run()
			return err
		},
	}
	c.Flags().StringVar(&theme, "theme", envOr("SULKY_THEME", "auto"), "the colors: auto, dark or light (SULKY_THEME sets the default)")
	return c
}

// colorProfile is what the terminal on stdout can show. Any NO_COLOR
// turns colours off, as https://no-color.org asks, also a value that is
// not a boolean.
func colorProfile() colorprofile.Profile {
	p := colorprofile.Detect(os.Stdout, os.Environ())
	if os.Getenv("NO_COLOR") != "" {
		p = min(p, colorprofile.ASCII)
	}
	return p
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// darkBackground decides the color scheme without asking the terminal:
// COLORFGBG if the terminal sets it, otherwise the macOS appearance.
func darkBackground(theme string) (bool, error) {
	switch theme {
	case "dark":
		return true, nil
	case "light":
		return false, nil
	case "auto", "":
	default:
		return false, fmt.Errorf("--theme must be auto, dark or light")
	}
	if v := os.Getenv("COLORFGBG"); v != "" {
		parts := strings.Split(v, ";")
		if bg, err := strconv.Atoi(parts[len(parts)-1]); err == nil {
			return bg < 7 || bg == 8, nil
		}
	}
	if runtime.GOOS != "darwin" {
		return true, nil // most terminal themes are dark; --theme light overrides
	}
	out, err := exec.Command("defaults", "read", "-g", "AppleInterfaceStyle").Output()
	return err == nil && strings.TrimSpace(string(out)) == "Dark", nil
}
