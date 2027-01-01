package hostid

import "testing"

// TestMachineID: the machine id vectors — normalization and the
// app-specific hash a client sees.
func TestMachineID(t *testing.T) {
	for _, c := range []struct{ raw, want string }{
		{"0123456789abcdef0123456789abcdef", "7b7478213fa3cc62363594a4f87fb682"},
		{"6F2C1E8A-3B4D-4E5F-9A0B-1C2D3E4F5A6B", "da0e3f3c9af52871e933043894b11cba"},
		{" 0123456789ABCDEF0123456789ABCDEF\n", "7b7478213fa3cc62363594a4f87fb682"},
		{"", ""},
		{"uninitialized", ""},
		{"00000000000000000000000000000000", ""},
		{"xyz", ""},
	} {
		if got := AppMachineID(c.raw); got != c.want {
			t.Errorf("AppMachineID(%q) = %q, want %q", c.raw, got, c.want)
		}
	}
}

// TestRemote: the socket override and the two machine ids decide whether
// a daemon runs on another machine.
func TestRemote(t *testing.T) {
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
		if got := Remote(c.overridden, c.daemonID, c.localID); got != c.want {
			t.Errorf("%s: Remote(%v, %q, %q) = %v, want %v", c.name, c.overridden, c.daemonID, c.localID, got, c.want)
		}
	}
}
