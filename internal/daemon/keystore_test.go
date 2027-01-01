package daemon_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/api"
)

// TestFileKeyStore: with `[daemon] key_store = "file"` (a headless Linux
// host without systemd-creds), harness keys and forge tokens are files in
// $SULKY_HOME/keys (folder 0700, files 0600), a session gets the key from
// there, nothing reaches the keychain stand-in, system.check names the
// store, and a file that others can read is refused, not used. The setting
// is the way a test says "this is a Linux box": explicit, so no real
// keychain or systemd-creds is touched.
func TestFileKeyStore(t *testing.T) {
	e := newEnv(t)
	repos := t.TempDir()
	gitRepo(t, filepath.Join(repos, "site"))
	e.writeConfig(fmt.Sprintf(`
[daemon]
key_store = "file"

[harness.fake]
command = [%q]
auth    = "api_key"
key_env = "FAKE_KEY"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "site"
path = %q
`, fakeBin, filepath.Join(repos, "site")))
	e.startDaemon()

	keysDir := filepath.Join(e.layout.Home, "keys")
	const secret = "sk-file-0123456789"
	var info api.HarnessInfo
	e.must(api.MHarnessSetKey, api.HarnessKeyParams{Name: "fake", Key: secret + "\n"}, &info)
	if !info.KeyStored {
		t.Fatalf("key not stored: %+v", info)
	}
	if st, err := os.Stat(keysDir); err != nil || st.Mode().Perm() != 0o700 {
		t.Fatalf("keys folder: %v %v", st, err)
	}
	keyFile := filepath.Join(keysDir, "fake")
	if st, err := os.Stat(keyFile); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("key file: %v %v", st, err)
	}
	if b, _ := os.ReadFile(keyFile); string(b) != secret {
		t.Fatalf("key file holds %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(e.layout.Home, "keys.json")); strings.Contains(string(b), secret) {
		t.Fatalf("the key reached the keychain stand-in: %s", b)
	}

	// A session of the api_key harness runs with it.
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "ENV:FAKE_KEY"}, nil)
	e.waitSummary("web", "FAKE_KEY="+secret)

	// system.check names the store and its folder, with a line of its own.
	var sc api.SystemCheckResult
	e.must(api.MSystemCheck, nil, &sc)
	if sc.KeyStore == nil || sc.KeyStore.Kind != "file" || sc.KeyStore.Setting != "file" || sc.KeyStore.Path != keysDir || sc.KeyStore.Error != "" {
		t.Fatalf("key_store: %+v", sc.KeyStore)
	}
	var line *api.CheckItem
	for i, it := range sc.Items {
		if it.ID == "keystore" {
			line = &sc.Items[i]
		}
	}
	if line == nil || line.Status != api.CheckOK || !strings.Contains(line.Detail, keysDir) || !strings.Contains(line.Detail, "Unix permissions") {
		t.Fatalf("key store line: %+v", line)
	}

	// Forge tokens go there too, under a sanitized account name.
	var fs api.ForgeStatusResult
	e.must(api.MForgeSetToken, api.ForgeTokenParams{Forge: "github", Token: "gh-file-token"}, &fs)
	if b, _ := os.ReadFile(filepath.Join(keysDir, "forge%3Agithub")); string(b) != "gh-file-token" {
		t.Fatalf("forge token file: %q", b)
	}
	if fs.TokenSource != "keychain" { // the OS key store's name, whichever it is
		t.Fatalf("token source %q", fs.TokenSource)
	}

	// A key file that others can read is refused; the check says so.
	if err := os.Chmod(keyFile, 0o644); err != nil {
		t.Fatal(err)
	}
	e.must(api.MConfigReload, nil, nil) // a fresh read, not the cached presence
	sc = api.SystemCheckResult{}
	e.must(api.MSystemCheck, nil, &sc)
	var h *api.CheckItem
	for i, it := range sc.Items {
		if it.ID == "harness:fake" {
			h = &sc.Items[i]
		}
	}
	if h == nil || h.Status == api.CheckOK || !strings.Contains(h.Detail, "chmod 600") {
		t.Fatalf("harness line with a loose key file: %+v", h)
	}
	if err := os.Chmod(keyFile, 0o600); err != nil {
		t.Fatal(err)
	}

	// Removing deletes the file.
	info = api.HarnessInfo{}
	e.must(api.MHarnessDeleteKey, api.HarnessKeyParams{Name: "fake"}, &info)
	if info.KeyStored {
		t.Fatal("key still stored")
	}
	if _, err := os.Stat(keyFile); !os.IsNotExist(err) {
		t.Fatalf("key file left: %v", err)
	}
}

// TestKeyStoreSetting: config.set_daemon writes key_store as a text edit,
// refuses an unknown value, and the next call uses the new store; an
// explicit store that cannot work here is reported, not replaced.
func TestKeyStoreSetting(t *testing.T) {
	e := newEnv(t)
	repos := t.TempDir()
	gitRepo(t, filepath.Join(repos, "site"))
	e.writeConfig(fmt.Sprintf(`
# my config
[daemon]
path = "/usr/bin:/bin"

[harness.fake]
command = [%q]
auth    = "api_key"
key_env = "FAKE_KEY"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "site"
path = %q
`, fakeBin, filepath.Join(repos, "site")))
	e.startDaemon()

	var dc api.DaemonConfig
	e.must(api.MConfigDaemon, nil, &dc)
	if dc.KeyStore != "auto" {
		t.Fatalf("default key_store %q", dc.KeyStore)
	}
	bad := "vault"
	if err := e.call(api.MConfigSetDaemon, api.DaemonPatch{KeyStore: &bad}, nil); err == nil {
		t.Fatal("an unknown key store was accepted")
	}
	file := "file"
	e.must(api.MConfigSetDaemon, api.DaemonPatch{KeyStore: &file}, &dc)
	if dc.KeyStore != "file" {
		t.Fatalf("after set: %+v", dc)
	}
	cfg, _ := os.ReadFile(e.layout.Config())
	if !strings.Contains(string(cfg), "# my config") || !strings.Contains(string(cfg), "key_store = 'file'") {
		t.Fatalf("config.toml:\n%s", cfg)
	}
	e.must(api.MHarnessSetKey, api.HarnessKeyParams{Name: "fake", Key: "sk-moved"}, nil)
	if b, _ := os.ReadFile(filepath.Join(e.layout.Home, "keys", "fake")); string(b) != "sk-moved" {
		t.Fatalf("key file %q", b)
	}

	// Another store: the key just stored is not there (it is the other
	// store's), and the answer comes at once, not after a cache expires.
	var hl []api.HarnessInfo
	e.must(api.MHarnessList, nil, &hl)
	if !hasKey(hl, "fake") {
		t.Fatalf("key not shown stored in the file store: %+v", hl)
	}
	// An explicit systemd-creds on macOS (or without a user manager on
	// Linux) is an error, shown, and nothing is stored elsewhere.
	creds := "systemd-creds"
	e.must(api.MConfigSetDaemon, api.DaemonPatch{KeyStore: &creds}, nil)
	var sc api.SystemCheckResult
	e.must(api.MSystemCheck, nil, &sc)
	if _, err := exec.LookPath("systemd-creds"); err != nil {
		if sc.KeyStore == nil || sc.KeyStore.Error == "" || sc.KeyStore.Kind != "systemd-creds" {
			t.Fatalf("systemd-creds without the tool: %+v", sc.KeyStore)
		}
		if err := e.call(api.MHarnessSetKey, api.HarnessKeyParams{Name: "fake", Key: "sk-other"}, nil); err == nil {
			t.Fatal("a key was stored although the configured store cannot work")
		}
		if b, _ := os.ReadFile(filepath.Join(e.layout.Home, "keys", "fake")); string(b) != "sk-moved" {
			t.Fatalf("file store changed: %q", b)
		}
	}
	// Back to auto: the key store of the test setup (the keychain stand-in).
	auto := ""
	e.must(api.MConfigSetDaemon, api.DaemonPatch{KeyStore: &auto}, &dc)
	if dc.KeyStore != "auto" {
		t.Fatalf("after reset: %+v", dc)
	}
	if cfg, _ = os.ReadFile(e.layout.Config()); strings.Contains(string(cfg), "key_store") {
		t.Fatalf("key_store left in config.toml:\n%s", cfg)
	}
}

func hasKey(hl []api.HarnessInfo, name string) bool {
	for _, h := range hl {
		if h.Name == name {
			return h.KeyStored
		}
	}
	return false
}

// TestCredentialsCheck: system.check with credentials reads each
// project's origin without prompts: ok for a reachable one, unreachable for
// a missing one, no_origin for a repository without; without the
// parameter nothing is asked.
func TestCredentialsCheck(t *testing.T) {
	e := newEnv(t)
	root := t.TempDir()
	bare := filepath.Join(root, "origin.git")
	good := filepath.Join(root, "good")
	gone := filepath.Join(root, "gone")
	lone := filepath.Join(root, "lone")
	gitRepo(t, good)
	gitRepo(t, gone)
	gitRepo(t, lone)
	for _, args := range [][]string{
		{"init", "-q", "--bare", "-b", "main", bare},
		{"-C", good, "remote", "add", "origin", bare},
		{"-C", good, "push", "-q", "origin", "main"},
		{"-C", gone, "remote", "add", "origin", filepath.Join(root, "missing.git")},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "good"
path = %q
[[project.web.repo]]
name = "gone"
path = %q

[project.solo]
harness = "fake"
[[project.solo.repo]]
name = "lone"
path = %q
`, fakeBin, good, gone, lone))
	e.startDaemon()

	var sc api.SystemCheckResult
	e.must(api.MSystemCheck, nil, &sc)
	if len(sc.Credentials) != 0 {
		t.Fatalf("credentials asked for without the parameter: %+v", sc.Credentials)
	}
	e.must(api.MSystemCheck, api.SystemCheckParams{Credentials: true}, &sc)
	got := map[string]api.CredentialCheck{}
	for _, c := range sc.Credentials {
		got[c.Project+"/"+c.Repo] = c
	}
	if len(got) != 3 {
		t.Fatalf("credentials: %+v", sc.Credentials)
	}
	if c := got["web/good"]; c.State != api.CredentialOK || c.Remote != bare {
		t.Errorf("web/good: %+v", c)
	}
	if c := got["web/gone"]; c.State != api.CredentialUnreachable || !strings.Contains(c.Detail, "does not appear to be a git repository") {
		t.Errorf("web/gone: %+v", c)
	}
	if c := got["solo/lone"]; c.State != api.CredentialNoOrigin || c.Remote != "" {
		t.Errorf("solo/lone: %+v", c)
	}
}
