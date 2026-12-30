package supervisor

import (
	"testing"

	"github.com/gethash/sulky/internal/attention"
)

// TestRemoteLimits: the CLI's limits for sending attachments as content to
// a daemon on another machine (internal/attention/remote.go) mirror the
// daemon's own; they must stay equal.
func TestRemoteLimits(t *testing.T) {
	for _, c := range []struct {
		name      string
		got, want int
	}{
		{"RemoteMaxImage", attention.RemoteMaxImage, MaxImage},
		{"RemoteMaxText", attention.RemoteMaxText, MaxEmbedded},
		{"RemoteMaxTotal", attention.RemoteMaxTotal, MaxAttachments},
	} {
		if c.got != c.want {
			t.Errorf("attention.%s = %d, supervisor's limit is %d", c.name, c.got, c.want)
		}
	}
}
