package daemon_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/gethash/sulky/internal/api"
)

// TestNtfyToken: NotifyPatch.ntfy_token goes into the key store (here the
// file store), never into config.toml or a result; NotifyConfig only says
// that one is set; the ntfy sender sends it as a bearer token, which wins
// over user info in the URL; an empty string removes it.
func TestNtfyToken(t *testing.T) {
	e := newEnv(t)
	var mu sync.Mutex
	var auths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		auths = append(auths, r.Header.Get("Authorization"))
		mu.Unlock()
		if r.Header.Get("Authorization") == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
		}
	}))
	defer srv.Close()
	e.writeConfig(fmt.Sprintf(`
[daemon]
key_store = "file"

[notify]
macos = false
ntfy_url = %q
`, srv.URL+"/topic"))
	e.startDaemon()
	last := func() string {
		mu.Lock()
		defer mu.Unlock()
		return auths[len(auths)-1]
	}
	str := func(s string) *string { return &s }
	test := func() api.NotifySend {
		var tr api.NotifyTestResult
		e.must(api.MNotifyTest, api.NotifyTestParams{Sender: "ntfy"}, &tr)
		if len(tr.Sent) != 1 {
			t.Fatalf("test: %+v", tr)
		}
		return tr.Sent[0]
	}

	// without a token the server says 401, and nothing is marked as set
	var nc api.NotifyConfig
	e.must(api.MConfigNotify, nil, &nc)
	if nc.NtfyTokenSet {
		t.Fatalf("token set from the start: %+v", nc)
	}
	if r := test(); r.Status != "failed" || !strings.Contains(r.Detail, "401") {
		t.Fatalf("without a token: %+v", r)
	}

	// set: stored in the key store, shown only as set, sent as a bearer token
	const secret = "tk_s3cret0123456789"
	nc = api.NotifyConfig{}
	e.must(api.MConfigSetNotify, api.NotifyPatch{NtfyToken: str(" " + secret + " ")}, &nc)
	if !nc.NtfyTokenSet {
		t.Fatalf("token not set: %+v", nc)
	}
	tokenFile := filepath.Join(e.layout.Home, "keys", "notify%3Antfy")
	if b, _ := os.ReadFile(tokenFile); string(b) != secret {
		t.Fatalf("token file holds %q", b)
	}
	if r := test(); r.Status != "sent" {
		t.Fatalf("with a token: %+v", r)
	}
	if got := last(); got != "Bearer "+secret {
		t.Fatalf("Authorization %q", got)
	}
	// the token appears in no result and not in config.toml
	var raw map[string]any
	e.must(api.MConfigNotify, nil, &raw)
	if strings.Contains(fmt.Sprint(raw), secret) {
		t.Fatalf("config.notify shows the token: %v", raw)
	}
	if cfg, _ := os.ReadFile(filepath.Join(e.layout.Home, "config.toml")); strings.Contains(string(cfg), secret) {
		t.Fatalf("token in config.toml:\n%s", cfg)
	}
	if b, _ := os.ReadFile(filepath.Join(e.layout.Home, "keys.json")); strings.Contains(string(b), secret) {
		t.Fatalf("the token reached the keychain stand-in: %s", b)
	}

	// a patch without ntfy_token leaves it; the token is one line
	off := false
	e.must(api.MConfigSetNotify, api.NotifyPatch{NtfyDetails: &off}, &nc)
	if !nc.NtfyTokenSet {
		t.Fatalf("token dropped by another change: %+v", nc)
	}
	if err := e.call(api.MConfigSetNotify, api.NotifyPatch{NtfyToken: str("a\nb")}, nil); err == nil {
		t.Fatal("a two-line token was accepted")
	}

	// an empty string removes it
	nc = api.NotifyConfig{}
	e.must(api.MConfigSetNotify, api.NotifyPatch{NtfyToken: str("")}, &nc)
	if nc.NtfyTokenSet {
		t.Fatalf("token not removed: %+v", nc)
	}
	if _, err := os.Stat(tokenFile); !os.IsNotExist(err) {
		t.Fatalf("token file left: %v", err)
	}
	// removing an absent token is not an error
	e.must(api.MConfigSetNotify, api.NotifyPatch{NtfyToken: str("")}, &nc)

	// user info in the URL still works without a token; with one, the bearer wins
	e.must(api.MConfigSetNotify, api.NotifyPatch{NtfyURL: str("http://me:pw@" + strings.TrimPrefix(srv.URL, "http://") + "/topic")}, &nc)
	if r := test(); r.Status != "sent" || !strings.HasPrefix(last(), "Basic ") {
		t.Fatalf("user info: %+v %q", r, last())
	}
	e.must(api.MConfigSetNotify, api.NotifyPatch{NtfyToken: str(secret)}, &nc)
	if r := test(); r.Status != "sent" || last() != "Bearer "+secret {
		t.Fatalf("bearer over user info: %+v %q", r, last())
	}
}

// A failing key store makes config.set_notify change nothing: the token is
// stored before the text edit, so config.toml and the running config keep
// the old min_interval, and the error says so.
func TestSetNotifyTokenFailureChangesNothing(t *testing.T) {
	if _, err := exec.LookPath("systemd-creds"); err == nil {
		t.Skip("systemd-creds works here, so the store does not fail")
	}
	e := newEnv(t)
	e.writeConfig(`
[daemon]
key_store = "systemd-creds"

[notify]
macos = false
min_interval = "10s"
`)
	e.startDaemon()
	interval, tok := "90s", "tk_secret"
	err := e.call(api.MConfigSetNotify, api.NotifyPatch{MinInterval: &interval, NtfyToken: &tok}, nil)
	if err == nil || !strings.Contains(err.Error(), "nothing was changed") {
		t.Fatalf("error: %v", err)
	}
	cfg, _ := os.ReadFile(e.layout.Config())
	if strings.Contains(string(cfg), "90s") || !strings.Contains(string(cfg), "10s") {
		t.Fatalf("config.toml changed:\n%s", cfg)
	}
	var nc api.NotifyConfig
	e.must(api.MConfigNotify, nil, &nc)
	if nc.MinInterval != "10s" {
		t.Fatalf("running config: %+v", nc)
	}
}
