package keystore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestTestKeyFile: the SULKY_TEST_KEYFILE hook is honoured only for files
// under a temp dir; anywhere else a release binary keeps using the keychain.
func TestTestKeyFile(t *testing.T) {
	if _, ok := HookKeyFile(""); ok {
		t.Fatal("empty value: the hook must stay off")
	}
	// t.TempDir() lies under os.TempDir(); the file need not exist yet (the
	// first `key set` creates it).
	in := filepath.Join(t.TempDir(), "keys.json")
	if _, ok := HookKeyFile(in); !ok {
		t.Fatalf("a key file under the temp dir must be honoured: %s", in)
	}
	// testenv.Home puts the test SULKY_HOMEs under /tmp (on macOS behind a
	// symlink), so a path there passes the gate too: the daemon tests rely
	// on it.
	home, err := os.MkdirTemp("/tmp", "sk-test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	if _, ok := HookKeyFile(filepath.Join(home, "keys.json")); !ok {
		t.Errorf("a key file under /tmp must be honoured: %s", home)
	}
	// Anywhere else the keychain stays the only store.
	for _, bad := range []string{"/Users/x/keys.json", "/etc/keys.json"} {
		if _, ok := HookKeyFile(bad); ok {
			t.Errorf("HookKeyFile(%s): outside the temp dir, the keychain must stay", bad)
		}
	}
}

// TestAutoUsesTheTestKeyFileOnLinux: with SULKY_TEST_KEYFILE set, auto
// reads the test file on Linux too, never systemd-creds or the 0600 file,
// so the daemon tests find the keys they store (CI runs them on Linux).
func TestAutoUsesTheTestKeyFileOnLinux(t *testing.T) {
	keyfile := filepath.Join(t.TempDir(), "keys.json")
	if err := os.WriteFile(keyfile, []byte(`{"claude":"sk-1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SULKY_TEST_KEYFILE", keyfile)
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
