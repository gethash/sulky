// Package testenv builds the sulky binaries for process-level tests and
// gives a daemon under test a clean, reproducible environment.
//
// Process-level tests (internal/daemon, the TUI integration test) run the
// real `sulky` binary, so `go test -cover` and `-race` alone never see the
// daemon, supervisor and shim code. Two variables close that gap:
//
//   - SULKY_COVER=<dir> builds sulky with -cover; daemon and shims write
//     their coverage counters to <dir> (merged by `make cover`).
//   - SULKY_RACE=1 builds sulky with -race; reports land in a directory
//     that RaceReports reads, and tests fail on any.
//
// The binaries are cached per checkout and build flags (build.go), so a
// test run relinks only what changed.
package testenv

import (
	"fmt"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Env is the complete environment for a daemon under test with home as
// SULKY_HOME. It is deliberately minimal, so no test depends on (or leaks
// into) the person's shell profile, git config, tokens or keychain:
//
//   - HOME is home: no global git config, no ~/.config of real harnesses.
//   - SHELL is /bin/sh: setup/run scripts do not source a login profile.
//   - git identity comes from GIT_AUTHOR_*/GIT_COMMITTER_*.
//   - keys come from home/keys.json (SULKY_TEST_KEYFILE), never the keychain.
//   - no launchd agent or systemd unit counts as loaded
//     (SULKY_TEST_LAUNCHD), whatever the person has installed, and linger
//     is on (SULKY_TEST_LINGER).
//   - the Mac never shut down nor logged out (SULKY_TEST_SYSTEM_ENDS=), so
//     no session's error turns into a stop by the machine's own history.
//   - no editor app of the machine is found (SULKY_TEST_EDITOR_APPS=-); a
//     test that wants some points it at a folder of fake apps.
//   - no GitHub CLI login is asked for a forge token (SULKY_TEST_GH=-);
//     a test that wants one sets SULKY_TEST_GH to a stand-in script.
//
// extra entries (KEY=VALUE) are appended and win.
func (b Bins) Env(home string, extra ...string) []string {
	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + home,
		"SHELL=/bin/sh",
		"TMPDIR=" + os.TempDir(),
		"LANG=C.UTF-8",
		"SULKY_HOME=" + home,
		"SULKY_TEST_KEYFILE=" + filepath.Join(home, "keys.json"),
		"SULKY_TEST_LAUNCHD=-",
		"SULKY_TEST_LINGER=yes",
		"SULKY_TEST_SYSTEM_ENDS=",
		"SULKY_TEST_GH=-",
		"SULKY_TEST_EDITOR_APPS=-",
		"GIT_AUTHOR_NAME=sulky test",
		"GIT_AUTHOR_EMAIL=test@sulky.invalid",
		"GIT_COMMITTER_NAME=sulky test",
		"GIT_COMMITTER_EMAIL=test@sulky.invalid",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_TERMINAL_PROMPT=0",
	}
	if b.race != "" {
		env = append(env, "GORACE=log_path="+filepath.Join(b.race, "report")+" halt_on_error=0 atexit_sleep_ms=0")
	}
	if b.cover != "" {
		env = append(env, "GOCOVERDIR="+b.cover)
	}
	return append(env, extra...)
}

// TakeRaceReports returns and removes the data race reports written so far
// by any sulky process (daemon or shim) started with Env. Empty without
// SULKY_RACE.
func (b Bins) TakeRaceReports() string {
	if b.race == "" {
		return ""
	}
	files, _ := filepath.Glob(filepath.Join(b.race, "report*"))
	var out strings.Builder
	for _, f := range files {
		data, _ := os.ReadFile(f)
		fmt.Fprintf(&out, "== %s\n%s\n", filepath.Base(f), data)
		os.Remove(f)
	}
	return out.String()
}

// Home creates a short SULKY_HOME under /tmp (macOS limits socket paths to
// 104 bytes) and removes it when the test ends. Cleanups run last-in
// first-out, so a daemon stopped by a later-registered cleanup is gone
// before the directory is removed.
func Home(t testing.TB) string {
	t.Helper()
	home, err := os.MkdirTemp("/tmp", "sk")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	return home
}

// Config returns cfg with macOS notifications switched off, so no test ever
// posts to the person's Notification Center. A [notify] table that already
// sets macos is left alone.
func Config(cfg string) string {
	switch {
	case strings.Contains(cfg, "macos"):
		return cfg
	case strings.Contains(cfg, "[notify]"):
		return strings.Replace(cfg, "[notify]", "[notify]\nmacos = false", 1)
	default:
		return cfg + "\n[notify]\nmacos = false\n"
	}
}

// gitIdentity is the environment GitIdentity and GitIdentityAll set.
var gitIdentity = map[string]string{
	"GIT_AUTHOR_NAME": "sulky test", "GIT_AUTHOR_EMAIL": "test@sulky.invalid",
	"GIT_COMMITTER_NAME": "sulky test", "GIT_COMMITTER_EMAIL": "test@sulky.invalid",
	"GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": os.DevNull,
}

// GitIdentity sets a git identity for git commands the test process runs
// itself (and for in-process code that commits), independent of the
// person's global git config.
func GitIdentity(t testing.TB) {
	t.Helper()
	for k, v := range gitIdentity {
		t.Setenv(k, v)
	}
}

// GitIdentityAll sets the same identity for the whole test process. A
// package whose tests run in parallel calls it from TestMain, since
// t.Setenv refuses parallel tests.
func GitIdentityAll() {
	for k, v := range gitIdentity {
		os.Setenv(k, v)
	}
}

// LeaveSession drops what a sulky session hands its agent's shell, for a
// test process that agent started (make check run by an agent in sulky):
// GIT_CONFIG_COUNT/KEY_n/VALUE_n point core.hooksPath at sulky's hooks,
// which add the session's Sulky-Session, Sulky-Turn and Assisted-by lines
// to every commit a test makes itself, and the SULKY_* variables name the
// person's own home and session. A package whose tests run git in process
// calls it from TestMain; daemons under test get Env anyway.
func LeaveSession() {
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "GIT_CONFIG_KEY_") || strings.HasPrefix(k, "GIT_CONFIG_VALUE_") {
			os.Unsetenv(k)
		}
	}
	for _, k := range []string{"GIT_CONFIG_COUNT", "SULKY_HOME", "SULKY_SESSION_ID", "SULKY_TURN_FILE", "SULKY_ASSISTED_FILE",
		"SULKY_WORKSPACE", "SULKY_WORKSPACE_PATH", "SULKY_PROJECT", "SULKY_PORT_BASE", "SULKY_PORT_COUNT"} {
		os.Unsetenv(k)
	}
}

// PortRange returns a random range [from, from+n) whose block bases (every
// block-th port) are free right now, so tests neither collide with local
// services nor with each other: a range handed out stays reserved for the
// test process, as parallel tests check their ports at the same time.
func PortRange(t testing.TB, n, block int) (from, to int) {
	t.Helper()
	portsMu.Lock()
	defer portsMu.Unlock()
	for range 100 {
		from = 20000 + rand.IntN(40000/n)*n
		free := true
		for _, r := range portsTaken {
			if from <= r[1] && r[0] <= from+n-1 {
				free = false
			}
		}
		for p := from; p < from+n && free; p += block {
			l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
			if err != nil {
				free = false
				continue
			}
			l.Close()
		}
		if free {
			portsTaken = append(portsTaken, [2]int{from, from + n - 1})
			return from, from + n - 1
		}
	}
	t.Fatal("no free port range found")
	return 0, 0
}

var (
	portsMu    sync.Mutex
	portsTaken [][2]int
)

// Eventually polls cond every 50ms until it returns true or timeout passes,
// then fails the test with msg.
func Eventually(t testing.TB, timeout time.Duration, msg string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out after %s: %s", timeout, msg)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
