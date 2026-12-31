package keystore

import (
	"os"
	"path/filepath"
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
