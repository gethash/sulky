package daemon

import "testing"

// TestHooksIgnoredOutsideAThrowawayHome: the stand-in for the GitHub CLI and
// the shortened waits are honoured only under a throwaway SULKY_HOME, so a
// stray variable in a release environment cannot name the program that
// hands out forge tokens. (In-process, so t.Setenv; no parallel test runs
// before the sequential ones are done.)
func TestHooksIgnoredOutsideAThrowawayHome(t *testing.T) {
	t.Setenv("SULKY_TEST_GH", "/nonexistent/fake-gh")
	t.Setenv("SULKY_TEST_RESET_GRACE", "1ms")
	t.Setenv("SULKY_HOME", "/etc")
	if got := ghCommand(); got == "/nonexistent/fake-gh" {
		t.Error("SULKY_TEST_GH honoured under the person's home")
	}
	if got := resetGrace(); got != defaultResetGrace {
		t.Errorf("SULKY_TEST_RESET_GRACE honoured under the person's home: %v", got)
	}
	t.Setenv("SULKY_HOME", t.TempDir())
	if got := ghCommand(); got != "/nonexistent/fake-gh" {
		t.Errorf("SULKY_TEST_GH ignored under a throwaway home: %q", got)
	}
}
