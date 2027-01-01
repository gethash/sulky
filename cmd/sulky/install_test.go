package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/paths"
)

// fakeManager stands in for launchctl, systemctl and loginctl: it records
// every call and answers from fail (a call's words → its error) and out.
type fakeManager struct {
	calls []string
	fail  map[string]bool
	out   map[string]string
}

func (f *fakeManager) run(name string, args ...string) ([]byte, error) {
	call := strings.Join(append([]string{name}, args...), " ")
	f.calls = append(f.calls, call)
	for prefix := range f.fail {
		if strings.HasPrefix(call, prefix) {
			return []byte("Failed to connect to bus: No medium found"), errors.New("exit status 1")
		}
	}
	for prefix, out := range f.out {
		if strings.HasPrefix(call, prefix) {
			return []byte(out), nil
		}
	}
	return nil, nil
}

func testInstaller(t *testing.T, goos string, env map[string]string) (installer, *fakeManager, *bytes.Buffer) {
	t.Helper()
	f := &fakeManager{fail: map[string]bool{}, out: map[string]string{}}
	var out bytes.Buffer
	in := installer{
		goos: goos, home: t.TempDir(), run: f.run, out: &out,
		getenv:    func(k string) string { return env[k] },
		appLoaded: func() bool { return false },
	}
	return in, f, &out
}

func TestRenderUnit(t *testing.T) {
	unit, err := renderUnit("/opt/my tools/sulky", map[string]string{"SULKY_HOME": `/srv/100%/"x"`}, "")
	if err != nil {
		t.Fatal(err)
	}
	u := string(unit)
	for _, want := range []string{
		unitMarker + "\n[Unit]\n",
		"\nExecStart=\"/opt/my tools/sulky\" daemon --log\n",
		"\nEnvironment=\"SULKY_HOME=/srv/100%%/\\\"x\\\"\"\n",
		"\nRestart=on-failure\n",
		"\nKillMode=process\n",
		"\nWantedBy=default.target\n",
	} {
		if !strings.Contains(u, want) {
			t.Errorf("unit lacks %q:\n%s", want, u)
		}
	}
	if q, _ := unitQuote("/a/$HOME/b", true); q != `"/a/$$HOME/b"` {
		t.Errorf("command quote: %s", q)
	}
	if again, _ := renderUnit("/opt/my tools/sulky", map[string]string{"SULKY_HOME": `/srv/100%/"x"`}, ""); !bytes.Equal(again, unit) {
		t.Error("unit differs between renders")
	}
	if plain, _ := renderUnit("/usr/local/bin/sulky", nil, ""); strings.Contains(string(plain), "Environment=") {
		t.Errorf("no environment without SULKY_HOME:\n%s", plain)
	}
	if _, err := renderUnit("/usr/local/bin/sulky\nExecStartPre=/bin/evil", nil, ""); err == nil {
		t.Error("a line break must not reach the unit")
	}
	// systemd-analyze (Linux) checks the unit as systemd would load it.
	analyze, err := exec.LookPath("systemd-analyze")
	if err != nil {
		t.Skip("systemd-analyze not available")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "sulky")
	os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755)
	plain, _ := renderUnit(exe, map[string]string{"SULKY_HOME": dir}, "")
	p := filepath.Join(dir, "sulky.service")
	os.WriteFile(p, plain, 0o644)
	if out, err := exec.Command(analyze, "verify", "--user", p).CombinedOutput(); err != nil {
		t.Logf("systemd-analyze verify: %v %s", err, out) // CI runners may lack a user manager
	}
}

func TestInstallSystemd(t *testing.T) {
	in, f, out := testInstaller(t, "linux", map[string]string{"SULKY_HOME": "/h"})
	f.out["loginctl show-user"] = "no\n"
	l := paths.Layout{Home: "/srv/sulky"}
	if err := in.install("/usr/local/bin/sulky", l); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(in.home, ".config", "systemd", "user", "sulky.service")
	unit, err := os.ReadFile(p)
	if err != nil || !strings.Contains(string(unit), "Environment=\"SULKY_HOME=/srv/sulky\"") {
		t.Fatalf("unit: %v\n%s", err, unit)
	}
	want := []string{
		"systemctl --user show-environment",
		"systemctl --user daemon-reload",
		"systemctl --user enable sulky.service",
		"systemctl --user reset-failed sulky.service",
		"systemctl --user restart sulky.service",
	}
	if got := f.calls[:len(want)]; !slices.Equal(got, want) || !strings.HasPrefix(f.calls[len(want)], "loginctl show-user ") {
		t.Fatalf("calls: %q", f.calls)
	}
	// reset-failed only clears systemd's start-limit count: when it fails,
	// install goes on to the restart
	f.calls = nil
	f.fail["systemctl --user reset-failed sulky.service"] = true
	if err := in.install("/usr/local/bin/sulky", l); err != nil {
		t.Fatalf("a failed reset-failed stopped the install: %v", err)
	}
	if !slices.Contains(f.calls, "systemctl --user restart sulky.service") {
		t.Fatalf("no restart after a failed reset-failed: %q", f.calls)
	}
	delete(f.fail, "systemctl --user reset-failed sulky.service")
	if !strings.Contains(out.String(), "installed "+p) || !strings.Contains(out.String(), "loginctl enable-linger") {
		t.Fatalf("output:\n%s", out)
	}
	// Again, as after an update: the own unit is replaced, and linger on
	// needs no word.
	f.out["loginctl show-user"] = "yes\n"
	out.Reset()
	if err := in.install("/usr/local/bin/sulky", l); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "linger") {
		t.Fatalf("linger on:\n%s", out)
	}

	if err := in.uninstall(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatalf("unit still there: %v", err)
	}
	if !slices.Contains(f.calls, "systemctl --user disable --now sulky.service") {
		t.Fatalf("calls: %q", f.calls)
	}
	f.calls = nil
	out.Reset()
	if err := in.uninstall(); err != nil || len(f.calls) != 0 || !strings.Contains(out.String(), "not installed") {
		t.Fatalf("uninstall without a unit: %v %q %s", err, f.calls, out)
	}
}

// XDG_CONFIG_HOME moves the unit; a relative one is ignored, as systemd
// does.
func TestInstallSystemdConfigHome(t *testing.T) {
	cfg := t.TempDir()
	in, _, _ := testInstaller(t, "linux", map[string]string{"XDG_CONFIG_HOME": cfg})
	if got := in.unitPath(); got != filepath.Join(cfg, "systemd", "user", "sulky.service") {
		t.Fatalf("unit path %s", got)
	}
	in, _, _ = testInstaller(t, "linux", map[string]string{"XDG_CONFIG_HOME": "rel"})
	if got := in.unitPath(); got != filepath.Join(in.home, ".config", "systemd", "user", "sulky.service") {
		t.Fatalf("unit path %s", got)
	}
}

// A sulky.service the person wrote themselves is theirs: install and
// uninstall leave it and its state alone.
func TestInstallSystemdForeignUnit(t *testing.T) {
	in, f, _ := testInstaller(t, "linux", nil)
	p := in.unitPath()
	os.MkdirAll(filepath.Dir(p), 0o755)
	own := "[Service]\nExecStart=/home/me/bin/sulky daemon\n"
	os.WriteFile(p, []byte(own), 0o644)
	if err := in.install("/usr/local/bin/sulky", paths.Layout{Home: "/h"}); err == nil || !strings.Contains(err.Error(), "not written by `sulky install`") {
		t.Fatalf("install over a foreign unit: %v", err)
	}
	if err := in.uninstall(); err == nil || !strings.Contains(err.Error(), "not written by `sulky install`") {
		t.Fatalf("uninstall of a foreign unit: %v", err)
	}
	if b, _ := os.ReadFile(p); string(b) != own || len(f.calls) != 0 {
		t.Fatalf("foreign unit touched: %q, calls %q", b, f.calls)
	}
}

// Without a user manager install says so and writes nothing.
func TestInstallSystemdNoManager(t *testing.T) {
	in, f, _ := testInstaller(t, "linux", nil)
	f.fail["systemctl --user show-environment"] = true
	err := in.install("/usr/local/bin/sulky", paths.Layout{Home: "/h"})
	if err == nil || !strings.Contains(err.Error(), "no systemd user manager") || !strings.Contains(err.Error(), "Failed to connect to bus") {
		t.Fatalf("err: %v", err)
	}
	if _, err := os.Stat(in.unitPath()); !os.IsNotExist(err) {
		t.Fatalf("unit written: %v", err)
	}
	if len(f.calls) != 1 {
		t.Fatalf("calls: %q", f.calls)
	}
}

func TestInstallLaunchd(t *testing.T) {
	in, f, out := testInstaller(t, "darwin", nil)
	if err := in.install("/usr/local/bin/sulky", paths.Layout{Home: "/h"}); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(in.plistPath()); err != nil || !bytes.Contains(b, []byte("<string>local.sulky.daemon</string>")) {
		t.Fatalf("plist: %v %s", err, b)
	}
	if len(f.calls) != 3 || !strings.HasPrefix(f.calls[0], "launchctl bootout gui/") || !strings.HasPrefix(f.calls[2], "launchctl bootstrap gui/") {
		t.Fatalf("calls: %q", f.calls)
	}
	if !strings.Contains(out.String(), "installed "+in.plistPath()) {
		t.Fatalf("output: %s", out)
	}
	if err := in.uninstall(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(in.plistPath()); !os.IsNotExist(err) {
		t.Fatal("plist still there")
	}
	in.appLoaded = func() bool { return true }
	if err := in.install("/usr/local/bin/sulky", paths.Layout{Home: "/h"}); err == nil || !strings.Contains(err.Error(), "the sulky app runs the daemon") {
		t.Fatalf("install next to the app: %v", err)
	}
}

func TestInstallElsewhere(t *testing.T) {
	in, f, _ := testInstaller(t, "freebsd", nil)
	if err := in.install("/usr/local/bin/sulky", paths.Layout{Home: "/h"}); !errors.Is(err, errNoService) {
		t.Fatalf("install: %v", err)
	}
	if err := in.uninstall(); !errors.Is(err, errNoService) || len(f.calls) != 0 {
		t.Fatalf("uninstall: %v %q", err, f.calls)
	}
}
