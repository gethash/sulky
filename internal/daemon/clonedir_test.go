package daemon_test

import (
	"os"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/api"
)

// config.daemon shows [daemon] clone_dir (default ~/src) and sets it as a
// text edit, so the app's New Project sheet can name where a clone lands.
func TestDaemonConfigCloneDir(t *testing.T) {
	e := newEnv(t)
	e.writeConfig("# my config\n")
	e.startDaemon()

	var dc api.DaemonConfig
	e.must(api.MConfigDaemon, nil, &dc)
	if dc.CloneDir != "~/src" {
		t.Fatalf("default clone_dir %q", dc.CloneDir)
	}
	rel := "code"
	if err := e.call(api.MConfigSetDaemon, api.DaemonPatch{CloneDir: &rel}, nil); err == nil {
		t.Fatal("a relative clone_dir was accepted")
	}
	dir := "~/code"
	e.must(api.MConfigSetDaemon, api.DaemonPatch{CloneDir: &dir}, &dc)
	if dc.CloneDir != "~/code" {
		t.Fatalf("after set: %+v", dc)
	}
	cfg, _ := os.ReadFile(e.layout.Config())
	if !strings.Contains(string(cfg), "# my config") || !strings.Contains(string(cfg), "clone_dir = '~/code'") {
		t.Fatalf("config.toml:\n%s", cfg)
	}
	back := ""
	e.must(api.MConfigSetDaemon, api.DaemonPatch{CloneDir: &back}, &dc)
	if cfg, _ = os.ReadFile(e.layout.Config()); dc.CloneDir != "~/src" || strings.Contains(string(cfg), "clone_dir") {
		t.Fatalf("after reset: %+v\n%s", dc, cfg)
	}
}
