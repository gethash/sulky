package main

import "testing"

// TestIsRemote: the decision part of daemonRemote — the socket override and
// the two machine ids.
func TestIsRemote(t *testing.T) {
	for _, c := range []struct {
		name              string
		overridden        bool
		daemonID, localID string
		want              bool
	}{
		{"default socket", false, "", "", false},
		{"default socket with ids", false, "abc", "def", false},
		{"same machine", true, "abc", "abc", false},
		{"different machines", true, "abc", "def", true},
		{"daemon id missing", true, "", "abc", true},
		{"local id missing", true, "abc", "", true},
		{"both ids missing", true, "", "", true},
	} {
		if got := isRemote(c.overridden, c.daemonID, c.localID); got != c.want {
			t.Errorf("%s: isRemote(%v, %q, %q) = %v, want %v", c.name, c.overridden, c.daemonID, c.localID, got, c.want)
		}
	}
}
