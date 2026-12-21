package msg

import (
	"encoding/json"
	"reflect"
	"testing"
)

// New builds a Message from alternating names and values: empty values are
// left out, a trailing name without a value (an odd count) is ignored, and
// Args stays nil when nothing is stored.
func TestNew(t *testing.T) {
	for _, c := range []struct {
		name string
		id   string
		kv   []string
		want map[string]string
	}{
		{"pairs", SetupFailed, []string{"command", "make build", "exit", "1"}, map[string]string{"command": "make build", "exit": "1"}},
		{"no args", Test, nil, nil},
		{"empty values are left out", SessionInUse, []string{"harness", "claude", "fix", ""}, map[string]string{"harness": "claude"}},
		{"all values empty", SessionInUse, []string{"harness", "", "fix", ""}, nil},
		{"odd count drops the last name", ApprovalNeeded, []string{"title", "Allow", "detail"}, map[string]string{"title": "Allow"}},
		{"empty key keeps its value", Error, []string{"", "boom"}, map[string]string{"": "boom"}},
		{"repeated name, last wins", PushFailed, []string{"repo", "a", "repo", "b"}, map[string]string{"repo": "b"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := New(c.id, c.kv...)
			if got.ID != c.id {
				t.Errorf("ID = %q, want %q", got.ID, c.id)
			}
			if !reflect.DeepEqual(got.Args, c.want) {
				t.Errorf("Args = %#v, want %#v", got.Args, c.want)
			}
		})
	}
}

// A Message goes over the API as JSON: the id always, args only when there
// are any.
func TestMessageJSON(t *testing.T) {
	for _, c := range []struct {
		name string
		m    *Message
		want string
	}{
		{"no args are left out", New(Test), `{"id":"test"}`},
		{"args", New(SetupFailed, "command", "make", "exit", "1"), `{"id":"setup_failed","args":{"command":"make","exit":"1"}}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			b, err := json.Marshal(c.m)
			if err != nil {
				t.Fatal(err)
			}
			if string(b) != c.want {
				t.Errorf("got %s, want %s", b, c.want)
			}
		})
	}
}

// The ids only grow and keep their meaning (like api.Version): a client
// translates them, so their spelling is pinned here.
func TestIDs(t *testing.T) {
	for _, c := range []struct{ id, want string }{
		{HarnessExited, "harness_exited"},
		{SetupFailed, "setup_failed"},
		{SessionInUse, "session_in_use"},
		{ApprovalNeeded, "approval_needed"},
		{Test, "test"},
	} {
		if c.id != c.want {
			t.Errorf("id = %q, want %q", c.id, c.want)
		}
	}
}
