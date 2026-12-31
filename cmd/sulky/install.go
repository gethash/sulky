package main

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/paths"
	"github.com/gethash/sulky/internal/service"
)

const launchdLabel = service.InstallLabel

// maxLog is the size at which the daemon log is rotated on start.
const maxLog = 10 << 20

// errNoService is what install/uninstall say where they know no service
// manager.
var errNoService = errors.New("install knows launchd (macOS) and systemd (Linux) – elsewhere run `sulky daemon --log` from your service manager")

// unitMarker opens every unit `sulky install` writes; install and
// uninstall leave a unit without it alone.
const unitMarker = "# Written by `sulky install`; `sulky uninstall` removes it."

// installer is what install and uninstall need from outside the process,
// so tests run them on any platform with a fake service manager.
type installer struct {
	goos      string
	home      string
	getenv    func(string) string
	run       func(name string, args ...string) ([]byte, error) // combined output
	appLoaded func() bool
	out       io.Writer
}

func newInstaller() installer {
	home, _ := os.UserHomeDir()
	return installer{
		goos: runtime.GOOS, home: home, getenv: os.Getenv, appLoaded: service.AppLoaded, out: os.Stdout,
		run: func(name string, args ...string) ([]byte, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			return exec.CommandContext(ctx, name, args...).CombinedOutput()
		},
	}
}

func (in installer) plistPath() string {
	return filepath.Join(in.home, "Library", "LaunchAgents", launchdLabel+".plist")
}

// unitPath is where systemd looks for the person's own units.
func (in installer) unitPath() string {
	cfg := in.getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(cfg) {
		cfg = filepath.Join(in.home, ".config")
	}
	return filepath.Join(cfg, "systemd", "user", service.SystemdUnit)
}

func installCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "install",
		Short: "Install and start the daemon as a launchd or systemd service",
		Long: long("Writes a launchd user agent (macOS) or a systemd user unit (Linux) for this binary, starts it "+
			"and saves this shell's PATH as [daemon] path in config.toml. Refused while the sulky app runs the "+
			"daemon, and on Linux when a sulky.service exists that install did not write.",
			"On Linux, `loginctl enable-linger` keeps the daemon and its sessions running after you log out, and the "+
				"unit gets the user's ssh-agent socket (SSH_AUTH_SOCK) when one is running, so pushes over ssh find the "+
				"keys in it; install says what to start when there is none."),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			in := newInstaller()
			if in.goos != "darwin" && in.goos != "linux" {
				return errNoService
			}
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			exe, _ = filepath.EvalSymlinks(exe)
			if strings.Contains(exe, "/go-build") || strings.HasPrefix(exe, os.TempDir()) {
				return fmt.Errorf("refusing to install a temporary binary (%s) – build it first (make build)", exe)
			}
			l := layout()
			if err := l.Ensure(); err != nil {
				return err
			}
			if err := in.install(exe, l); err != nil {
				return err
			}
			if err := savePath(10 * time.Second); err != nil {
				fmt.Printf("  PATH not saved (%v) – run `sulky path --save` once the daemon runs\n", err)
			} else {
				fmt.Println("  PATH saved to config.toml ([daemon] path) for harness CLIs (npx, node, …)")
			}
			return nil
		},
	}
}

// install writes and starts the service for exe. PATH goes to config.toml
// ([daemon] path) once the daemon listens, so app and install share one
// place for it; the service only gets SULKY_HOME.
func (in installer) install(exe string, l paths.Layout) error {
	env := map[string]string{}
	if h := in.getenv("SULKY_HOME"); h != "" {
		env["SULKY_HOME"] = l.Home
	}
	switch in.goos {
	case "darwin":
		return in.installLaunchd(exe, l, env)
	case "linux":
		return in.installSystemd(exe, l, env)
	}
	return errNoService
}

func (in installer) installLaunchd(exe string, l paths.Layout, env map[string]string) error {
	if in.appLoaded() {
		return errors.New("the sulky app runs the daemon (System Settings › General › Login Items) – use the app, or turn it off there before `sulky install`")
	}
	plist := renderPlist(exe, l.DaemonLog(), env)
	if err := os.MkdirAll(filepath.Dir(in.plistPath()), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(in.plistPath(), plist, 0o644); err != nil {
		return err
	}
	domain := service.Domain()
	_, _ = in.run("launchctl", "bootout", domain+"/"+launchdLabel)
	// The app disables this label when it takes the daemon over; launchd
	// keeps that across reboots and would refuse the bootstrap.
	_, _ = in.run("launchctl", "enable", domain+"/"+launchdLabel)
	if out, err := in.run("launchctl", "bootstrap", domain, in.plistPath()); err != nil {
		return fmt.Errorf("launchctl bootstrap: %v: %s", err, out)
	}
	fmt.Fprintf(in.out, "installed %s\n  binary: %s\n  log:    %s\n", in.plistPath(), exe, l.DaemonLog())
	return nil
}

// agentSockets are where a user's ssh-agent listens on a Linux machine,
// relative to $XDG_RUNTIME_DIR (systemd's %t): the systemd ssh-agent unit,
// GNOME's gcr, GNOME Keyring's, GnuPG's ssh emulation, and last
// openssh_agent, where the socket-activated unit of OpenSSH 9.4 and later
// (Debian 13, Fedora, Ubuntu) listens. In this order.
var agentSockets = []string{"ssh-agent.socket", "gcr/ssh", "keyring/ssh", "gnupg/S.gpg-agent.ssh", "openssh_agent"}

// findAgentSocket returns the first of agentSockets that exists as a
// socket in the user's runtime directory ("" if none). The shell's own
// SSH_AUTH_SOCK is not used: over ssh it is a forwarded agent that ends
// with the connection, and sulky never takes agents forwarded from
// another machine.
func (in installer) findAgentSocket() string {
	rt := in.getenv("XDG_RUNTIME_DIR")
	if !filepath.IsAbs(rt) {
		rt = fmt.Sprintf("/run/user/%d", os.Getuid())
	}
	for _, rel := range agentSockets {
		if st, err := os.Stat(filepath.Join(rt, rel)); err == nil && st.Mode()&os.ModeSocket != 0 {
			return rel
		}
	}
	return ""
}

func (in installer) installSystemd(exe string, l paths.Layout, env map[string]string) error {
	agent := in.findAgentSocket()
	unit, err := renderUnit(exe, env, agent)
	if err != nil {
		return err
	}
	if err := in.ownUnit(); err != nil {
		return err
	}
	// Without a user manager (su without a login, a container) nothing
	// below would work: say so before writing anything.
	if out, err := in.systemctl("show-environment"); err != nil {
		return fmt.Errorf("no systemd user manager to talk to (systemctl --user: %v: %s) – log in over SSH or on a console as yourself, or run `sulky daemon --log` from your own service manager", err, strings.TrimSpace(string(out)))
	}
	p := in.unitPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(p, unit, 0o644); err != nil {
		return err
	}
	// restart, not enable --now: a reinstall must start the new binary.
	// KillMode=process keeps the sessions' shims through it. reset-failed
	// first: a few installs, restarts or crashes in a row trip systemd's
	// start limit (5 in 10 s), and then restart refuses ("attempted too
	// often") although the person asked for it; it only clears that
	// count, so its own failure does not matter.
	for _, args := range [][]string{{"daemon-reload"}, {"enable", service.SystemdUnit}, {"reset-failed", service.SystemdUnit}, {"restart", service.SystemdUnit}} {
		out, err := in.systemctl(args...)
		if err != nil && args[0] != "reset-failed" {
			return fmt.Errorf("systemctl --user %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
		}
	}
	fmt.Fprintf(in.out, "installed %s\n  binary: %s\n  log:    %s\n", p, exe, l.DaemonLog())
	out, err := in.run("loginctl", "show-user", fmt.Sprint(os.Getuid()), "--property=Linger", "--value")
	if err == nil && service.ParseLinger(string(out)) == "no" {
		fmt.Fprintln(in.out, "  linger: off – the daemon and its sessions stop when your last login session ends; `loginctl enable-linger` keeps them running")
	}
	if agent != "" {
		fmt.Fprintf(in.out, "  ssh-agent: the unit uses $XDG_RUNTIME_DIR/%s for pushes over ssh\n", agent)
		return nil
	}
	fmt.Fprintln(in.out, "  ssh-agent: none of "+strings.Join(agentSockets, ", ")+" in $XDG_RUNTIME_DIR – a push over ssh needs a key without a passphrase or an agent that holds it:")
	if _, err := in.systemctl("cat", "ssh-agent.service"); err == nil {
		fmt.Fprintln(in.out, "    systemctl --user enable --now ssh-agent")
	} else {
		fmt.Fprintln(in.out, "    start an ssh agent for your user at login (your distribution's ssh-agent unit, gcr or GnuPG's)")
	}
	fmt.Fprintln(in.out, "    ssh-add          # your key, once per boot; then run `sulky install` again")
	return nil
}

func (in installer) systemctl(args ...string) ([]byte, error) {
	return in.run("systemctl", append([]string{"--user"}, args...)...)
}

// ownUnit refuses a unit file that `sulky install` did not write: it is
// the person's, and theirs to change.
func (in installer) ownUnit() error {
	b, err := os.ReadFile(in.unitPath())
	if err != nil || bytes.HasPrefix(b, []byte(unitMarker)) {
		return nil
	}
	return fmt.Errorf("%s was not written by `sulky install` – leaving it alone; remove or rename it first", in.unitPath())
}

func uninstallCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "uninstall",
		Short: "Stop and remove the launchd or systemd service",
		Long: long("Running sessions keep running; `sulky install` or the app starts a daemon for them again. " +
			"On Linux a sulky.service that install did not write is left alone."),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return newInstaller().uninstall()
		},
	}
}

func (in installer) uninstall() error {
	switch in.goos {
	case "darwin":
		_, _ = in.run("launchctl", "bootout", service.Domain()+"/"+launchdLabel)
		if err := os.Remove(in.plistPath()); err != nil && !os.IsNotExist(err) {
			return err
		}
		fmt.Fprintln(in.out, "uninstalled", in.plistPath())
		return nil
	case "linux":
		p := in.unitPath()
		if _, err := os.Stat(p); os.IsNotExist(err) {
			fmt.Fprintln(in.out, "not installed:", p, "does not exist")
			return nil
		}
		if err := in.ownUnit(); err != nil {
			return err
		}
		// Stops the daemon only (KillMode=process): the sessions' shims
		// keep running until a daemon takes them over again.
		if out, err := in.systemctl("disable", "--now", service.SystemdUnit); err != nil {
			return fmt.Errorf("systemctl --user disable --now %s: %v: %s", service.SystemdUnit, err, strings.TrimSpace(string(out)))
		}
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
		_, _ = in.systemctl("daemon-reload")
		fmt.Fprintln(in.out, "uninstalled", p)
		return nil
	}
	return errNoService
}

// renderUnit is the systemd user unit for exe. The daemon writes its log
// itself (--log) to the same file as on macOS, so `sulky doctor`, the
// troubleshooting guide and a log rotation on start hold on both systems;
// systemd's journal keeps the unit's starts, stops and exit codes.
// Restart=on-failure brings a crashed daemon back, and a `systemctl stop`
// stays stopped. KillMode=process: stopping or restarting the unit ends
// the daemon only, never the shims it started (docs/model.md, "Sessions
// outlive the daemon").
//
// agent, when set, is the user's ssh-agent socket relative to the runtime
// directory; it is written as SSH_AUTH_SOCK=%t/<agent> (%t is systemd's
// specifier for that directory, so the unit holds no uid), because a
// systemd user service does not get the agent of a login shell, and the
// daemon pushes over ssh.
func renderUnit(exe string, env map[string]string, agent string) ([]byte, error) {
	var b strings.Builder
	fmt.Fprintf(&b, `%s
[Unit]
Description=sulky daemon (coding agents in git worktrees)
Documentation=https://github.com/gethash/sulky/blob/main/docs/guide/linux.md

[Service]
Type=exec
`, unitMarker)
	q, err := unitQuote(exe, true)
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(&b, "ExecStart=%s daemon --log\n", q)
	for _, k := range slices.Sorted(maps.Keys(env)) { // stable file, no diff on reinstall
		q, err := unitQuote(k+"="+env[k], false)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&b, "Environment=%s\n", q)
	}
	if agent != "" {
		fmt.Fprintf(&b, "Environment=SSH_AUTH_SOCK=%%t/%s\n", agent)
	}
	b.WriteString(`Restart=on-failure
RestartSec=5
KillMode=process

[Install]
WantedBy=default.target
`)
	return []byte(b.String()), nil
}

// unitQuote quotes s as one word of a unit file: double quotes, with
// backslash and quote escaped and % doubled (specifiers); in a command
// line also $ doubled (variable expansion). A line break cannot be
// written.
func unitQuote(s string, command bool) (string, error) {
	if strings.ContainsAny(s, "\n\r\x00") {
		return "", fmt.Errorf("cannot write %q into a systemd unit", s)
	}
	r := []string{`\`, `\\`, `"`, `\"`, "%", "%%"}
	if command {
		r = append(r, "$", "$$")
	}
	return `"` + strings.NewReplacer(r...).Replace(s) + `"`, nil
}

func renderPlist(exe, logPath string, env map[string]string) []byte {
	esc := func(s string) string {
		var b bytes.Buffer
		_ = xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	var envXML strings.Builder
	if len(env) > 0 {
		envXML.WriteString("\t<key>EnvironmentVariables</key>\n\t<dict>\n")
		for _, k := range slices.Sorted(maps.Keys(env)) { // stable file, no diff on reinstall
			fmt.Fprintf(&envXML, "\t\t<key>%s</key>\n\t\t<string>%s</string>\n", esc(k), esc(env[k]))
		}
		envXML.WriteString("\t</dict>\n")
	}
	return []byte(fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
	<key>ProgramArguments</key>
	<array>
		<string>%s</string>
		<string>daemon</string>
		<string>--log</string>
	</array>
%s	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>ProcessType</key>
	<string>Interactive</string>
	<key>StandardOutPath</key>
	<string>%s</string>
	<key>StandardErrorPath</key>
	<string>%s</string>
</dict>
</plist>
`, launchdLabel, esc(exe), envXML.String(), esc(logPath), esc(logPath)))
}

// logToFile sends the daemon's stdout and stderr – slog and Go's own panic
// output – to path. The app's launchd agent has a fixed plist that cannot
// name a file under the person's home, so the daemon opens the log itself.
// A log over maxLog is moved to <path>.1 first.
func logToFile(path string) error {
	if st, err := os.Stat(path); err == nil && st.Size() > maxLog {
		_ = os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	for _, fd := range []int{1, 2} {
		if err := unix.Dup2(int(f.Fd()), fd); err != nil {
			return fmt.Errorf("log to %s: %w", path, err)
		}
	}
	return nil
}

// savePath stores this shell's PATH as [daemon] path, waiting up to wait
// for the daemon to listen. It writes this machine's PATH into this
// machine's daemon only, so it dials the layout's socket and ignores
// --socket and SULKY_SOCKET.
func savePath(wait time.Duration) error {
	var c *api.Client
	var err error
	for deadline := time.Now().Add(wait); ; time.Sleep(200 * time.Millisecond) {
		c, err = api.Dial(layout().APISocket())
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			return err
		}
	}
	defer c.Close()
	return callOn(c, api.MConfigSetPath, api.ConfigSetPathParams{Path: os.Getenv("PATH")}, nil)
}

func pathCmd() *cobra.Command {
	var save bool
	c := &cobra.Command{
		Use:   "path",
		Short: "Show the PATH the daemon gives harnesses and scripts",
		Long: long("The daemon starts harnesses, git and workspace scripts with this PATH. --save stores this " +
			"shell's PATH as [daemon] path in config.toml; new sessions use it."),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			var r api.ConfigPathResult
			if save {
				_, overridden, err := paths.ResolveSocket(socketFlag, os.Getenv)
				if err != nil {
					return err
				}
				if overridden {
					return errors.New("--save stores this machine's PATH; it is refused with --socket or SULKY_SOCKET, since that daemon may run on another machine")
				}
				if err := call(api.MConfigSetPath, api.ConfigSetPathParams{Path: os.Getenv("PATH")}, &r); err != nil {
					return err
				}
				fmt.Println("saved to config.toml ([daemon] path); new sessions use it")
			} else if err := call(api.MConfigPath, nil, &r); err != nil {
				return err
			}
			configured := r.Configured
			if configured == "" {
				configured = "(not set – the daemon keeps the PATH it was started with)"
			}
			fmt.Printf("configured: %s\neffective:  %s\n", configured, r.Effective)
			return nil
		},
	}
	c.Flags().BoolVar(&save, "save", false, "store this shell's PATH as [daemon] path")
	return c
}
