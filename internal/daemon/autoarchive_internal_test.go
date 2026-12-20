package daemon

import (
	"testing"
	"time"

	"github.com/gethash/sulky/internal/store"
)

// A workspace has rested once the latest of its sessions' state changes and
// ends, its own state change and its pull requests' changes is older than
// the age; of the sessions that have not ended, only one that waits for its
// next prompt lets the sweep take it (and stop it).
func TestAutoArchiveRest(t *testing.T) {
	now := time.UnixMilli(10 * 24 * 3600 * 1000)
	ago := func(d time.Duration) int64 { return now.Add(-d).UnixMilli() }
	const day = 24 * time.Hour
	w := store.Workspace{CreatedAt: ago(9 * day), StateSince: ago(8 * day),
		Repos: []store.WorkspaceRepo{{PRSince: ago(3 * day)}, {PRSince: ago(5 * day)}}}
	ended := store.Session{StateSince: ago(4 * day), EndedAt: ago(2 * day)}
	for _, c := range []struct {
		name     string
		sessions []store.Session
		after    time.Duration
		want     bool
	}{
		{"now waits for nothing", nil, 0, true},
		{"pull request change is the latest", nil, 3 * day, true},
		{"pull request change is too young", nil, 4 * day, false},
		{"a session's end counts", []store.Session{ended}, 2 * day, true},
		{"a session's end is too young", []store.Session{ended}, 3 * day, false},
		{"a state change after the end counts", []store.Session{{StateSince: ago(time.Hour), EndedAt: ago(2 * day)}}, day, false},
	} {
		if got := restedLong(w, c.sessions, c.after, now); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	waits := store.Session{State: "awaiting_input"}
	for _, c := range []struct {
		name           string
		sessions       []store.Session
		take, stopping bool
	}{
		{"no session", nil, true, false},
		{"only ended sessions", []store.Session{ended}, true, false},
		{"an agent that waits for its prompt is stopped", []store.Session{ended, waits}, true, true},
		{"an approval keeps it", []store.Session{{State: "needs_approval"}}, false, false},
		{"a turn keeps it", []store.Session{{State: "running"}}, false, false},
		{"a handed-off session keeps it", []store.Session{{State: "awaiting_input", Driver: "external"}}, false, false},
	} {
		if take, stop := sweepStop(c.sessions); take != c.take || stop != c.stopping {
			t.Errorf("%s: take %v stop %v, want %v %v", c.name, take, stop, c.take, c.stopping)
		}
	}
}
