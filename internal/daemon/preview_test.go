package daemon_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/workspace"
)

// TestPreviewAndUsage: workspace.file previews a file of a workspace (not
// a link's target), workspace.diff tells uncommitted files from committed
// ones, and project.usage sums the cost the agents reported.
func TestPreviewAndUsage(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "site")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "api_key"
key_env = "FAKE_KEY"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "site"
path = %q
`, fakeBin, repo))
	os.WriteFile(filepath.Join(e.layout.Home, "keys.json"), []byte(`{"fake":"k"}`), 0o600) // a stand-in keychain
	e.startDaemon()

	os.WriteFile(filepath.Join(repo, "notes.md"), []byte("# Notes\nline\n"), 0o644)
	os.Symlink("/etc/hosts", filepath.Join(repo, "hosts"))
	var f workspace.FileContent
	e.must(api.MWorkspaceFile, api.WorkspaceFileParams{Workspace: "web", Path: "notes.md"}, &f)
	if f.Text != "# Notes\nline\n" || f.Repo != "site" || f.Size != 13 {
		t.Fatalf("preview: %+v", f)
	}
	f = workspace.FileContent{}
	e.must(api.MWorkspaceFile, api.WorkspaceFileParams{Workspace: "web", Path: filepath.Join(repo, "notes.md"), MaxBytes: 4}, &f)
	if f.Text != "# No" || !f.Truncated {
		t.Fatalf("absolute path, cut: %+v", f)
	}
	f = workspace.FileContent{}
	if e.must(api.MWorkspaceFile, api.WorkspaceFileParams{Workspace: "web", Path: "hosts"}, &f); f.Link != "/etc/hosts" || f.Text != "" {
		t.Fatalf("link: %+v", f)
	}
	for _, p := range []string{"../x", ".git/HEAD", "/etc/hosts"} {
		if err := e.call(api.MWorkspaceFile, api.WorkspaceFileParams{Workspace: "web", Path: p}, nil); err == nil {
			t.Errorf("%s: read", p)
		}
	}

	var diffs []workspace.RepoDiff
	e.must(api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: "web"}, &diffs)
	if len(diffs) != 1 || len(diffs[0].Numstat) == 0 {
		t.Fatalf("diff: %+v", diffs)
	}
	for _, n := range diffs[0].Numstat {
		if !n.Uncommitted {
			t.Errorf("%s in the main workspace is not uncommitted: %+v", n.Path, n)
		}
	}

	var u api.ProjectUsageResult
	e.must(api.MProjectUsage, api.ProjectUsageParams{Project: "web"}, &u)
	if len(u.Rows) != 0 {
		t.Fatalf("usage before any session: %+v", u)
	}
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "hi"}, nil)
	e.waitState("web", attention.AwaitingInput)
	e.eventually(5*time.Second, "cost reported", func() bool { return e.session("web").Cost > 0 })
	u = api.ProjectUsageResult{}
	e.must(api.MProjectUsage, api.ProjectUsageParams{Project: "web"}, &u)
	if len(u.Rows) != 1 || u.Rows[0].Harness != "fake" || u.Rows[0].AuthMode != "api_key" || u.Rows[0].Sessions != 1 || u.Rows[0].Costed != 1 || u.Rows[0].Cost != 0.25 || u.Rows[0].Currency != "USD" {
		t.Fatalf("usage: %+v", u)
	}
	// the agent reports the session's cost so far; usage takes the latest
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "COST:1.5 more"}, nil)
	e.waitSummary("web", "echo: COST:1.5 more")
	e.eventually(5*time.Second, "the reported cost in the usage", func() bool {
		e.must(api.MProjectUsage, api.ProjectUsageParams{Project: "web"}, &u)
		return len(u.Rows) == 1 && u.Rows[0].Cost == 1.5
	})
	if e.must(api.MProjectUsage, api.ProjectUsageParams{Project: "web", Since: time.Now().Add(time.Hour).UnixMilli()}, &u); len(u.Rows) != 0 {
		t.Fatalf("usage since later: %+v", u)
	}
	if err := e.call(api.MProjectUsage, api.ProjectUsageParams{Project: "nope"}, nil); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("unknown project: %v", err)
	}
}
