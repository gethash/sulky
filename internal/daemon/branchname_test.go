package daemon_test

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
)

// A name the person types in New Workspace's Branch field: one an active
// workspace holds is refused with the next free one, by the dry run and
// the create alike; one whose sulky/<name> branch is left over from an
// archived workspace continues that branch.
func TestWorkspaceCreateChosenName(t *testing.T) {
	e := newEnv(t)
	site := filepath.Join(t.TempDir(), "site")
	gitRepo(t, site)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "site"
path = %q
`, fakeBin, site))
	e.startDaemon()

	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &w)

	wantTaken := func(what string, err error) {
		t.Helper()
		var ae *api.Error
		if !errors.As(err, &ae) || ae.Msg == nil || ae.Msg.ID != msg.WorkspaceNameTaken ||
			ae.Msg.Args["name"] != "feat" || ae.Msg.Args["suggestion"] != "feat-2" {
			t.Fatalf("%s: want %s with feat-2, have %#v", what, msg.WorkspaceNameTaken, err)
		}
	}
	wantTaken("dry run", e.call(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat", Prompt: "x", DryRun: true}, nil))
	wantTaken("create", e.call(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat", Prompt: "x"}, nil))

	// Archived with its branch kept: the same name continues sulky/feat.
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/feat", Force: true}, nil)
	var pre store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat", DryRun: true}, &pre)
	if len(pre.Repos) != 1 || pre.Repos[0].Branch != "sulky/feat" || !pre.Repos[0].Reused {
		t.Fatalf("a left-over branch is continued: %+v", pre.Repos)
	}
}
