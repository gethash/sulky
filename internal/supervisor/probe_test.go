package supervisor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/paths"
	"github.com/zalando/go-keyring"
)

type probeKeys map[string]string

func (k probeKeys) Get(service, user string) (string, error) {
	if v, ok := k[user]; ok {
		return v, nil
	}
	return "", keyring.ErrNotFound
}
func (k probeKeys) Set(service, user, secret string) error { return nil }
func (k probeKeys) Delete(service, user string) error      { return nil }

// A probe runs the harness in a scratch directory with its whitelisted
// environment (the key from the keychain, nothing else of the daemon's),
// reads the options session/new offers and ends the process; without a
// stored key it starts nothing.
func TestProbeOptions(t *testing.T) {
	home := t.TempDir()
	out := filepath.Join(t.TempDir(), "agent.out")
	// An agent that answers initialize and session/new, then would stay.
	agent := `read l; echo '{"jsonrpc":"2.0","id":"probe-1","result":{"protocolVersion":1}}'
read l; pwd > ` + out + `; echo "key=$KEY other=$OTHER" >> ` + out + `
echo '{"jsonrpc":"2.0","id":"probe-2","result":{"sessionId":"x","configOptions":[{"id":"model","name":"Model","category":"model","type":"select","currentValue":"a","options":[{"value":"a"},{"value":"b"}]}]}}'
exec sleep 30`
	cfg := &config.Config{Harness: map[string]config.Harness{
		"k": {Command: []string{"/bin/sh", "-c", agent}, Auth: "api_key", KeyEnv: "KEY"},
	}}
	keys := probeKeys{}
	s := &Supervisor{Layout: paths.Layout{Home: home}, Config: func() *config.Config { return cfg }, Keychain: keys,
		Environ: func() []string { return []string{"PATH=" + os.Getenv("PATH"), "OTHER=leak"} }}

	if _, err := s.ProbeOptions(context.Background(), "k"); !errors.Is(err, ErrNotProbed) {
		t.Fatalf("without a key: %v", err)
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatal("the harness ran without its key")
	}

	keys["k"] = "sk-1"
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	start := time.Now()
	opts, err := s.ProbeOptions(ctx, "k")
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatalf("the probe waited for the agent to end: %s", time.Since(start))
	}
	if len(opts) != 1 || opts[0].Category != "model" || len(optionValues(&opts[0])) != 2 {
		t.Fatalf("options: %+v", opts)
	}
	b, _ := os.ReadFile(out)
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	// pwd resolves symlinks (/var → /private/var on macOS).
	if len(lines) != 2 || !strings.Contains(lines[0], "/run/probe-") || lines[1] != "key=sk-1 other=" {
		t.Fatalf("the agent saw: %q", lines)
	}
	if left, _ := filepath.Glob(filepath.Join(s.Layout.RunDir(), "probe-*")); len(left) != 0 {
		t.Fatalf("scratch directories left: %v", left)
	}
}
