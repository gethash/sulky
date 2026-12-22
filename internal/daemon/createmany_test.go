package daemon_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
)

// TestCreateMany: workspace.create_many creates the same workspace in
// every project of a sidebar group. A repo without commits and a name
// already taken are reported per project, with the next free name, and
// do not stop the others; the dry run shows the same before anything is
// made.
func TestCreateMany(t *testing.T) {
	e := newEnv(t)
	tmp := t.TempDir()
	gitRepo(t, filepath.Join(tmp, "site-a"))
	gitRepo(t, filepath.Join(tmp, "site-b"))
	emptyGitRepo(t, filepath.Join(tmp, "blank"))
	gitRepo(t, filepath.Join(tmp, "taken"))
	var projects string
	for _, p := range []string{"site-a", "site-b", "blank", "taken"} {
		projects += fmt.Sprintf(`
[project.%[1]s]
harness = "fake"
[[project.%[1]s.repo]]
name = "%[1]s"
path = %[2]q
`, p, filepath.Join(tmp, p))
	}
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[[sidebar.group]]
name     = "sites"
projects = ["site-a", "blank", "taken", "site-b"]
%s`, fakeBin, projects))
	e.startDaemon()
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "taken", Name: "builder-bump"}, nil)

	if err := e.call(api.MWorkspaceCreateMany, api.WorkspaceCreateManyParams{Group: "sites", Projects: []string{"site-a"}, Prompt: "x"}, nil); err == nil {
		t.Fatal("a group and projects together were accepted")
	}
	if err := e.call(api.MWorkspaceCreateMany, api.WorkspaceCreateManyParams{Group: "nope", Prompt: "x"}, nil); err == nil {
		t.Fatal("an unknown group was accepted")
	}

	check := func(res api.WorkspaceCreateManyResult, dry bool) {
		t.Helper()
		if res.Name != "builder-bump" || res.Applied == dry || len(res.Items) != 4 {
			t.Fatalf("result: %+v", res)
		}
		for _, it := range res.Items {
			switch it.Project {
			case "site-a", "site-b":
				if it.Error != "" || it.Workspace == nil || it.Workspace.Name != "builder-bump" || it.Done == dry {
					t.Errorf("%s: %+v", it.Project, it)
				}
			case "blank":
				if it.Done || it.ErrorMsg == nil || it.ErrorMsg.ID != msg.RepoNoCommits {
					t.Errorf("blank: %+v (msg %+v)", it, it.ErrorMsg)
				}
			case "taken":
				if it.Done || it.ErrorMsg == nil || it.ErrorMsg.ID != msg.WorkspaceNameTaken || !strings.Contains(it.Error, "builder-bump-2") {
					t.Errorf("taken: %+v (msg %+v)", it, it.ErrorMsg)
				}
			default:
				t.Errorf("unexpected project %+v", it)
			}
		}
		if res.Items[0].Project != "site-a" || res.Items[3].Project != "site-b" {
			t.Errorf("not in the group's order: %+v", res.Items)
		}
	}

	var dry api.WorkspaceCreateManyResult
	e.must(api.MWorkspaceCreateMany, api.WorkspaceCreateManyParams{Group: "sites", Name: "builder-bump", Prompt: "Builder bump to v1.4", DryRun: true}, &dry)
	check(dry, true)
	var ws []store.Workspace
	e.must(api.MWorkspaceList, api.WorkspaceListParams{Project: "site-a"}, &ws)
	for _, w := range ws {
		if w.Name == "builder-bump" {
			t.Fatal("the dry run created a workspace")
		}
	}

	var res api.WorkspaceCreateManyResult
	e.must(api.MWorkspaceCreateMany, api.WorkspaceCreateManyParams{Group: "sites", Name: "builder-bump", Prompt: "Builder bump to v1.4"}, &res)
	check(res, false)
	e.waitSummary("site-a/builder-bump", "echo: Builder bump to v1.4")
	e.waitSummary("site-b/builder-bump", "echo: Builder bump to v1.4")
}
