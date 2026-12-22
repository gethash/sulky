package daemon

import (
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
)

// What the agent hears when the person sends back a proposal that failed to
// open because its push was rejected: why, and the remedy (sulky never
// forces).
func TestSendBackPrompt(t *testing.T) {
	rejected := func(commits, cause string) store.PRProposal {
		return store.PRProposal{FailureText: "push rejected", Failure: msg.New(msg.PushRejected, "repo", "web/site", "branch", "sulky/a", "commits", commits, "cause", cause)}
	}
	for _, c := range []struct {
		name string
		p    store.PRProposal
		want string
	}{
		{"rewritten", rejected("2", "rewritten"), "Opening your proposed pull request failed: the push of sulky/a to origin was rejected, origin/sulky/a has 2 commits your branch does not have " +
			"(they look like an earlier version of your own commits: the branch was rebased or amended after an earlier push). sulky never force-pushes. " +
			"Run `git pull --rebase origin sulky/a`, resolve any conflicts, check the result, commit, and propose the pull request again with sulky's pull_request tool."},
		{"moved", rejected("1", "moved"), "origin/sulky/a has 1 commit your branch does not have (someone else pushed them). sulky never force-pushes."},
		{"unknown", rejected("", ""), "origin/sulky/a has commits your branch does not have. sulky never force-pushes."},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := sendBackPrompt(c.p); !strings.Contains(got, c.want) {
				t.Errorf("prompt %q does not contain %q", got, c.want)
			}
		})
	}
}
