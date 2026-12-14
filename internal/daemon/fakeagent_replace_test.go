package daemon_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// TestFakeAgentReplace: the fake agent's REPLACE:<f> removes the first line
// of a file that the base branch has, so the daemon counts one line added
// and one removed for that turn (an edit row's “+1 −1”).
func TestFakeAgentReplace(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "web")
	gitRepo(t, repo)
	if err := os.WriteFile(filepath.Join(repo, "seed.txt"), []byte("one\ntwo\nthree\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "seed.txt"}, {"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "seed"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	e.writeConfig(fmt.Sprintf(`
[notify]
macos = false

[harness.fake]
command = [%q]
auth    = "provider"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "web"
path = %q
`, fakeBin, repo))
	e.startDaemon()
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &w)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/feat", Prompt: "REPLACE:seed.txt"}, nil)
	e.waitSummary("web/feat", "replaced seed.txt")
	got, err := os.ReadFile(filepath.Join(w.Repos[0].Path, "seed.txt"))
	if err != nil || string(got) != "replaced\ntwo\nthree\n" {
		t.Fatalf("seed.txt: %q %v", got, err)
	}
	var h api.SessionContextHistoryResult
	e.eventually(10*time.Second, "the turn", func() bool {
		e.must(api.MSessionContextHistory, api.Target{Workspace: "web/feat"}, &h)
		return len(h.Turns) == 1
	})
	var ds []workspace.RepoDiff
	e.eventually(10*time.Second, "one line added and one removed", func() bool {
		ds = nil
		if e.call(api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: "web/feat", Scope: api.DiffSession, Patch: true, Provenance: true}, &ds) != nil || len(ds) != 1 {
			return false
		}
		return len(ds[0].TurnLines) == 1 && ds[0].TurnLines[0].Added == 1 && ds[0].TurnLines[0].Deleted == 1
	})
}
