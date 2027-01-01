// Package testhook is the one place that reads the SULKY_TEST_* variables:
// stand-ins and shortened waits that let tests run without the person's
// keychain, launch agents, GitHub CLI or patience (each is listed in
// docs/testing.md). A release binary must not honour them: a stray variable
// in a service's environment would run a program the daemon never meant to
// (SULKY_TEST_GH is where forge tokens come from, SULKY_TEST_APP_POSTER gets
// every notification body), so a hook counts only while SULKY_HOME, the
// home this process runs under, is a throwaway folder under the temp
// directory. A person's own home (~/.sulky) never is.
//
// Every process that reads a hook (daemon, CLI) has SULKY_HOME in its
// environment under test (testenv.Env, the app's DaemonFixture); the shims
// read none: the daemon hands them the value in their spec.
package testhook

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Throwaway reports whether home lies strictly under a temp directory
// (os.TempDir(), or /tmp, where testenv.Home and the app's DaemonFixture put
// the test homes). On macOS both are symlinks (/var → /private/var,
// /tmp → /private/tmp), so every side is resolved before comparing. A home
// that does not exist is not one.
func Throwaway(home string) bool {
	if home == "" {
		return false
	}
	h, err := filepath.EvalSymlinks(filepath.Clean(home))
	if err != nil {
		return false
	}
	for _, r := range [2]string{os.TempDir(), "/tmp"} {
		if root, rerr := filepath.EvalSymlinks(r); rerr == nil && Within(root, h) {
			return true
		}
	}
	return false
}

// Within reports whether p lies strictly inside dir; both are resolved.
func Within(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// Lookup is os.LookupEnv for a hook: set reports whether the variable is
// set (an empty value is a value: SULKY_TEST_SYSTEM_ENDS= means none) and
// the process runs under a throwaway SULKY_HOME. The home is judged only
// when the variable is set, so a release process pays nothing.
func Lookup(name string) (string, bool) {
	v, ok := os.LookupEnv(name)
	if !ok || !Throwaway(os.Getenv("SULKY_HOME")) {
		return "", false
	}
	return v, true
}

// Get is the hook's value, "" when it is unset or not honoured.
func Get(name string) string {
	v, _ := Lookup(name)
	return v
}

// Duration is the hook's value as a duration above zero, 0 when it is
// unset, not honoured or not a positive duration: the caller keeps its
// default then.
func Duration(name string) time.Duration {
	if v, err := time.ParseDuration(Get(name)); err == nil && v > 0 {
		return v
	}
	return 0
}
