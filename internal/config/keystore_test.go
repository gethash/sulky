package config

import (
	"strings"
	"testing"
)

// TestKeyStoreAndLoginCommand: [daemon] key_store is one of the known
// stores (a typo is refused when the file loads); the built-in harnesses
// carry their login command, a [harness.*] value replaces it, and
// Antigravity has none (where agy keeps its login on Linux is unknown).
func TestKeyStoreAndLoginCommand(t *testing.T) {
	c, err := Parse([]byte("[daemon]\nkey_store = \"file\"\n"))
	if err != nil || c.Validate() != nil || c.Daemon.KeyStore != "file" {
		t.Fatalf("file: %+v %v", c.Daemon, err)
	}
	c, _ = Parse([]byte("[daemon]\nkey_store = \"vault\"\n"))
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "daemon.key_store") {
		t.Fatalf("unknown key store: %v", err)
	}
	c, err = Parse([]byte("[harness.codex]\nlogin_command = [\"npx\", \"codex\", \"login\"]\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"claude": "claude /login", "opencode": "opencode auth login", "codex": "npx codex login", "antigravity": ""}
	for name, w := range want {
		if got := strings.Join(c.Harness[name].LoginCommand, " "); got != w {
			t.Errorf("%s login command %q, want %q", name, got, w)
		}
	}
}
