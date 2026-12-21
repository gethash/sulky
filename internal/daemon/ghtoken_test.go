package daemon_test

import (
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/forge/forgetest"
)

// TestForgeTokenFromGh: without a token in the keychain or GH_TOKEN,
// GitHub's comes from the GitHub CLI's login (`gh auth token --hostname`
// with the configured host), and forge.status names gh as its source. gh
// sees only the variables it needs, never the daemon's environment; the
// keychain still wins over it, and without a login there is no token.
func TestForgeTokenFromGh(t *testing.T) {
	e := newEnv(t)
	gh := forgetest.New()
	srv := httptest.NewServer(gh)
	defer srv.Close()
	calls := filepath.Join(e.layout.Home, "gh.calls")
	envLog := filepath.Join(e.layout.Home, "gh.env")
	fake := filepath.Join(e.layout.Home, "gh")
	// Logged in only to gh.test, like a GitHub Enterprise host.
	os.WriteFile(fake, []byte(`#!/bin/sh
echo "$@" >> `+calls+`
env > `+envLog+`
[ "$*" = "auth token --hostname gh.test" ] || { echo "no oauth token found" >&2; exit 1; }
echo `+forgetest.Token+`
`), 0o755)
	e.extraEnv = []string{"SULKY_TEST_GH=" + fake, "SULKY_SECRET_PROBE=leak", "GH_TOKEN=", "GITHUB_TOKEN="}
	e.writeConfig(fmt.Sprintf(`
[forge.github]
api_url = %q
hosts   = ["gh.test"]
`, srv.URL))
	e.startDaemon()

	var fs api.ForgeStatusResult
	e.must(api.MForgeStatus, nil, &fs)
	if fs.TokenSource != "gh" || fs.User != forgetest.User || fs.Error != "" {
		t.Fatalf("token from gh: %+v", fs)
	}
	b, _ := os.ReadFile(envLog)
	if env := string(b); strings.Contains(env, "SULKY_SECRET_PROBE") || strings.Contains(env, "SULKY_HOME") || !strings.Contains(env, "HOME=") {
		t.Fatalf("gh's environment:\n%s", env)
	}
	// A burst of forge calls asks gh once.
	e.must(api.MForgeStatus, nil, &fs)
	if b, _ := os.ReadFile(calls); strings.Count(string(b), "\n") != 1 {
		t.Fatalf("gh asked %q", b)
	}

	// The keychain wins over gh. The token is cached for forgeTokenTTL,
	// so a restart gives the status a fresh look at the keychain.
	os.WriteFile(filepath.Join(e.layout.Home, "keys.json"), []byte(`{"forge:github":"`+forgetest.Token+`"}`), 0o600)
	e.stopDaemon()
	e.startDaemon()
	e.must(api.MForgeStatus, nil, &fs)
	if fs.TokenSource != "keychain" {
		t.Fatalf("keychain first: %+v", fs)
	}
}

// Without a gh login for the host there is no token, and the error says
// how to add one.
func TestForgeTokenGhNotLoggedIn(t *testing.T) {
	e := newEnv(t)
	fake := filepath.Join(e.layout.Home, "gh")
	os.WriteFile(fake, []byte("#!/bin/sh\necho 'not logged in' >&2\nexit 1\n"), 0o755)
	e.extraEnv = []string{"SULKY_TEST_GH=" + fake, "GH_TOKEN=", "GITHUB_TOKEN="}
	e.writeConfig("")
	e.startDaemon()
	var fs api.ForgeStatusResult
	e.must(api.MForgeStatus, nil, &fs)
	if fs.TokenSource != "" || !strings.Contains(fs.Error, "sulky forge login github") {
		t.Fatalf("no gh login: %+v", fs)
	}
}
