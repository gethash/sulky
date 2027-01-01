package service

import (
	"context"
	"slices"
	"testing"
)

// TestHooksIgnoredOutsideAThrowawayHome: with the person's own SULKY_HOME a
// stray SULKY_TEST_* variable changes nothing, so a release environment
// cannot fake the machine's shutdowns, linger or launch agents.
func TestHooksIgnoredOutsideAThrowawayHome(t *testing.T) {
	t.Setenv("SULKY_HOME", "/etc")
	t.Setenv("SULKY_TEST_SYSTEM_ENDS", "shutdown@1000")
	t.Setenv("SULKY_TEST_LINGER", "bogus")
	if got := SystemEnds(context.Background()); slices.Contains(got, SystemEnd{At: 1000, Kind: EndShutdown}) {
		t.Errorf("SULKY_TEST_SYSTEM_ENDS honoured: %v", got)
	}
	if got := Linger(context.Background()); got == "bogus" {
		t.Error("SULKY_TEST_LINGER honoured")
	}
	// A label nobody has is loaded only if the fake is believed.
	t.Setenv("SULKY_TEST_LAUNCHD", "io.sulky.no-such-agent")
	if Loaded("io.sulky.no-such-agent") {
		t.Error("SULKY_TEST_LAUNCHD honoured")
	}
}
