package keystore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestHookKeyFileNeedsTempHome: the SULKY_TEST_KEYFILE hook is honoured
// only for a key file inside a SULKY_HOME that lies under a temp dir; with
// any other home, or a key file outside the home, a release binary keeps
// using the keychain.
func TestHookKeyFileNeedsTempHome(t *testing.T) {
	// testenv.Home puts the test SULKY_HOMEs under /tmp (on macOS behind a
	// symlink): the daemon tests rely on it.
	home, err := os.MkdirTemp("/tmp", "sk-test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	// t.TempDir() lies under os.TempDir(), the other temp root.
	tmpHome := t.TempDir()
	other := t.TempDir()
	for _, c := range []struct {
		name, file, home string
		ok               bool
	}{
		{"empty value", "", home, false},
		{"no SULKY_HOME", filepath.Join(home, "keys.json"), "", false},
		// The file need not exist yet (the first `key set` creates it).
		{"inside a /tmp home", filepath.Join(home, "keys.json"), home, true},
		{"inside an os.TempDir home", filepath.Join(tmpHome, "keys.json"), tmpHome, true},
		{"under /tmp, outside the home", filepath.Join(other, "keys.json"), home, false},
		{"the home itself", home, home, false},
		{"a home outside the temp dirs", "/Users/x/.sulky/keys.json", "/Users/x/.sulky", false},
		{"a /tmp file, the person's home", filepath.Join(home, "keys.json"), "/etc", false},
		{"a home that is not there", "/tmp/sk-missing-home-x/keys.json", "/tmp/sk-missing-home-x", false},
		{"the temp dir as home", "/tmp/keys.json", "/tmp", false},
	} {
		if _, ok := HookKeyFile(c.file, c.home); ok != c.ok {
			t.Errorf("%s: HookKeyFile(%q, %q) = %v, want %v", c.name, c.file, c.home, ok, c.ok)
		}
	}
	// A key file that is a symlink out of the home is judged where it points.
	target := filepath.Join(other, "keys.json")
	os.WriteFile(target, []byte("{}"), 0o600)
	link := filepath.Join(home, "link.json")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, ok := HookKeyFile(link, home); ok {
		t.Error("a symlink out of the home passed the gate")
	}
}

// TestAutoUsesTheTestKeyFileOnLinux: with SULKY_TEST_KEYFILE set, auto
// reads the test file on Linux too, never systemd-creds or the 0600 file,
// so the daemon tests find the keys they store (CI runs them on Linux).
func TestAutoUsesTheTestKeyFileOnLinux(t *testing.T) {
	keyfile := filepath.Join(t.TempDir(), "keys.json") // inside a throwaway SULKY_HOME
	if err := os.WriteFile(keyfile, []byte(`{"claude":"sk-1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SULKY_TEST_KEYFILE", keyfile)
	t.Setenv("SULKY_HOME", filepath.Dir(keyfile))
	fc := &fakeCreds{}
	m := &Manager{Dir: filepath.Join(t.TempDir(), "keys"), GOOS: "linux", Run: fc.run}
	if v, err := m.Get("sulky", "claude"); err != nil || v != "sk-1" {
		t.Fatalf("Get = %q, %v; want the test file's key", v, err)
	}
	if err := m.Set("sulky", "codex", "sk-2"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(keyfile)
	if !strings.Contains(string(b), "sk-2") {
		t.Errorf("Set did not reach the test file: %s", b)
	}
	if _, err := os.Stat(m.Dir); err == nil {
		t.Errorf("auto with the hook wrote to %s", m.Dir)
	}
	if len(fc.calls) != 0 {
		t.Errorf("auto with the hook probed systemd-creds: %v", fc.calls)
	}
}
