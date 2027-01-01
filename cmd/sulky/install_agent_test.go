package main

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/paths"
)

// runtimeDir is a short-pathed stand-in for $XDG_RUNTIME_DIR (a unix
// socket's path is limited to about 100 bytes, t.TempDir's is longer on
// macOS).
func runtimeDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("/tmp", "sk-rt")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}

// listen makes a unix socket at rt/rel, as an agent would.
func listen(t *testing.T, rt, rel string) {
	t.Helper()
	p := filepath.Join(rt, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
}

// TestFindAgentSocket: the first of the four known places that holds a
// socket wins; a plain file of that name does not count; none is "".
func TestFindAgentSocket(t *testing.T) {
	rt := runtimeDir(t)
	in, _, _ := testInstaller(t, "linux", map[string]string{"XDG_RUNTIME_DIR": rt})
	if got := in.findAgentSocket(); got != "" {
		t.Fatalf("no agent: %q", got)
	}
	listen(t, rt, "openssh_agent")
	if got := in.findAgentSocket(); got != "openssh_agent" {
		t.Fatalf("OpenSSH's socket-activated agent: %q", got)
	}
	// A regular file is no socket.
	if err := os.WriteFile(filepath.Join(rt, "ssh-agent.socket"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	listen(t, rt, "gnupg/S.gpg-agent.ssh")
	if got := in.findAgentSocket(); got != "gnupg/S.gpg-agent.ssh" {
		t.Fatalf("only gnupg's: %q", got)
	}
	listen(t, rt, "keyring/ssh")
	if got := in.findAgentSocket(); got != "keyring/ssh" {
		t.Fatalf("keyring before gnupg: %q", got)
	}
	listen(t, rt, "gcr/ssh")
	if got := in.findAgentSocket(); got != "gcr/ssh" {
		t.Fatalf("gcr before keyring: %q", got)
	}
	os.Remove(filepath.Join(rt, "ssh-agent.socket"))
	listen(t, rt, "ssh-agent.socket")
	if got := in.findAgentSocket(); got != "ssh-agent.socket" {
		t.Fatalf("systemd's agent first: %q", got)
	}
}

// TestRenderUnitAgent: the socket goes in with systemd's %t specifier,
// unquoted so %t is not doubled, and only when there is one.
func TestRenderUnitAgent(t *testing.T) {
	unit, err := renderUnit("/usr/local/bin/sulky", map[string]string{"SULKY_HOME": "/h"}, "gcr/ssh")
	if err != nil {
		t.Fatal(err)
	}
	u := string(unit)
	if !strings.Contains(u, "\nEnvironment=SSH_AUTH_SOCK=%t/gcr/ssh\n") {
		t.Errorf("unit lacks the agent socket:\n%s", u)
	}
	if strings.Index(u, "SSH_AUTH_SOCK") < strings.Index(u, "SULKY_HOME") || strings.Index(u, "SSH_AUTH_SOCK") > strings.Index(u, "Restart=") {
		t.Errorf("agent line out of place:\n%s", u)
	}
	plain, _ := renderUnit("/usr/local/bin/sulky", nil, "")
	if strings.Contains(string(plain), "SSH_AUTH_SOCK") {
		t.Errorf("no agent, no line:\n%s", plain)
	}
}

// TestInstallSystemdAgent: with a socket the unit and the output name it;
// without one install says what to start, and which command depends on
// whether the machine has the ssh-agent unit.
func TestInstallSystemdAgent(t *testing.T) {
	rt := runtimeDir(t)
	in, f, out := testInstaller(t, "linux", map[string]string{"XDG_RUNTIME_DIR": rt})
	l := paths.Layout{Home: "/srv/sulky"}

	if err := in.install("/usr/local/bin/sulky", l); err != nil {
		t.Fatal(err)
	}
	if o := out.String(); !strings.Contains(o, "systemctl --user enable --now ssh-agent") || !strings.Contains(o, "ssh-add") {
		t.Fatalf("hint with the unit present:\n%s", o)
	}
	if b, _ := os.ReadFile(in.unitPath()); strings.Contains(string(b), "SSH_AUTH_SOCK") {
		t.Fatalf("no agent socket, but the unit sets one:\n%s", b)
	}

	out.Reset()
	f.fail["systemctl --user cat ssh-agent.service"] = true
	if err := in.install("/usr/local/bin/sulky", l); err != nil {
		t.Fatal(err)
	}
	if o := out.String(); strings.Contains(o, "enable --now ssh-agent") || !strings.Contains(o, "ssh-add") {
		t.Fatalf("hint without the unit:\n%s", o)
	}

	listen(t, rt, "ssh-agent.socket")
	out.Reset()
	if err := in.install("/usr/local/bin/sulky", l); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(in.unitPath())
	if !strings.Contains(string(b), "Environment=SSH_AUTH_SOCK=%t/ssh-agent.socket\n") {
		t.Fatalf("unit:\n%s", b)
	}
	if o := out.String(); !strings.Contains(o, "ssh-agent: the unit uses $XDG_RUNTIME_DIR/ssh-agent.socket") || strings.Contains(o, "ssh-add") {
		t.Fatalf("output with an agent:\n%s", o)
	}
}
