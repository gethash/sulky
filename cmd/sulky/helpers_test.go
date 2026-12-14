package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/terminal"
)

func TestRenderPlistIsStable(t *testing.T) {
	env := map[string]string{"SULKY_HOME": "/h", "PATH": "/bin", "LANG": "C", "A&B": "<x>"}
	first := string(renderPlist("/usr/local/bin/sulky", "/h/log", env))
	for range 20 {
		if got := string(renderPlist("/usr/local/bin/sulky", "/h/log", env)); got != first {
			t.Fatal("plist differs between renders")
		}
	}
	if strings.Index(first, "<key>LANG</key>") > strings.Index(first, "<key>PATH</key>") || !strings.Contains(first, "<key>A&amp;B</key>") || !strings.Contains(first, "&lt;x&gt;") {
		t.Fatalf("plist:\n%s", first)
	}
}

// The plist needs no environment (PATH lives in config.toml) and makes the
// daemon log by itself; plutil (macOS) checks that it is a valid plist.
func TestRenderPlistMinimal(t *testing.T) {
	plist := renderPlist("/usr/local/bin/sulky", "/h/log", nil)
	if strings.Contains(string(plist), "EnvironmentVariables") || !strings.Contains(string(plist), "<string>--log</string>") {
		t.Fatalf("plist:\n%s", plist)
	}
	plutil, err := exec.LookPath("plutil")
	if err != nil {
		t.Skip("plutil not available")
	}
	for name, env := range map[string]map[string]string{"none": nil, "home": {"SULKY_HOME": "/h"}} {
		f := filepath.Join(t.TempDir(), name+".plist")
		os.WriteFile(f, renderPlist("/usr/local/bin/sulky", "/h/log", env), 0o600)
		if out, err := exec.Command(plutil, "-lint", f).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", name, err, out)
		}
	}
}

func TestSmallCLIHelpers(t *testing.T) {
	if got := trunc("abcdef", 4); got != "abc…" {
		t.Errorf("trunc: %q", got)
	}
	if got := trunc("äöü", 3); got != "äöü" {
		t.Errorf("trunc runes: %q", got)
	}
	if mark("needs_approval") != "● needs_approval" || mark("running") != "  running" {
		t.Error("mark")
	}
	code := 3
	if exitText(terminal.Info{ExitCode: &code}) != "exit 3" || exitText(terminal.Info{}) != "stopping" {
		t.Error("exitText")
	}
	if ago(0) != "" || ago(time.Now().Add(-90*time.Second).UnixMilli()) != "1m" || ago(time.Now().Add(-72*time.Hour).UnixMilli()) != "3d" {
		t.Errorf("ago: %q %q", ago(time.Now().Add(-90*time.Second).UnixMilli()), ago(time.Now().Add(-72*time.Hour).UnixMilli()))
	}
}

func TestTheme(t *testing.T) {
	if d, err := darkBackground("dark"); !d || err != nil {
		t.Error("dark")
	}
	if d, err := darkBackground("light"); d || err != nil {
		t.Error("light")
	}
	if _, err := darkBackground("purple"); err == nil {
		t.Error("unknown theme must fail")
	}
	t.Setenv("COLORFGBG", "15;0")
	if d, _ := darkBackground("auto"); !d {
		t.Error("COLORFGBG 15;0 is dark")
	}
	t.Setenv("COLORFGBG", "0;15")
	if d, _ := darkBackground("auto"); d {
		t.Error("COLORFGBG 0;15 is light")
	}
}

func TestSplitLine(t *testing.T) {
	for in, want := range map[string]struct {
		path string
		line int
	}{
		"a.go": {"a.go", 0}, "a.go:12": {"a.go", 12}, "a.go:12:5": {"a.go", 12},
		"a:b.go:3": {"a:b.go", 3}, "a:b.go": {"a:b.go", 0}, "dir/x.go:": {"dir/x.go:", 0},
	} {
		if p, l := splitLine(in); p != want.path || l != want.line {
			t.Errorf("%q: %q %d, want %q %d", in, p, l, want.path, want.line)
		}
	}
}

func TestParseSince(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.Local)
	for in, want := range map[string]time.Time{
		"7d":         now.AddDate(0, 0, -7),
		"12h":        now.Add(-12 * time.Hour),
		"30m":        now.Add(-30 * time.Minute),
		"2026-12-01": time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local),
	} {
		if got, err := parseSince(in, now); err != nil || !got.Equal(want) {
			t.Errorf("%s: %v %v", in, got, err)
		}
	}
	for _, bad := range []string{"soon", "-3d", "-1h", "12/01/2026"} {
		if _, err := parseSince(bad, now); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

// TestPrintLimits: the table of `harness limits` names a limit beside the
// main one in LIMIT, "–" for the main one.
func TestPrintLimits(t *testing.T) {
	u := 0.42
	var b strings.Builder
	if err := printLimits(&b, []store.PlanWindow{
		{Harness: "codex", Window: "five_hour", Status: "allowed", Utilization: &u},
		{Harness: "codex", Limit: "codex_spark", LimitName: "GPT-5.3-Codex-Spark", Window: "seven_day", Status: "rejected"},
		{Harness: "antigravity", Limit: "gemini-models", Window: "seven_day", Status: "allowed"},
	}); err != nil {
		t.Fatal(err)
	}
	var rows []string
	for _, l := range strings.Split(strings.TrimSpace(b.String()), "\n") {
		rows = append(rows, strings.Join(strings.Fields(l)[:5], " "))
	}
	if got, want := strings.Join(rows, "|"), "HARNESS LIMIT WINDOW USED STATUS|codex – five_hour 42% allowed|codex GPT-5.3-Codex-Spark seven_day – rejected|antigravity gemini-models seven_day – allowed"; got != want {
		t.Fatalf("rows %q, want %q", got, want)
	}
}
