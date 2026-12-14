package daemon_test

import (
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/forge/forgetest"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/testenv"
)

// TestSharedFolder covers what direct and main workspaces share, the
// project folder: names claimed by concurrent creates, the Assisted-by
// lines of every agent that worked there, the default branch read live
// (and refused when it cannot be told), pull requests per branch and
// adopted, and a teardown that never runs in the person's folder.
func TestSharedFolder(t *testing.T) {
	e := newEnv(t)
	e.extraEnv = []string{"SULKY_TEST_PR_CHECK=200ms"}
	gh := forgetest.New()
	srv := httptest.NewServer(gh)
	defer srv.Close()
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "site")
	gitRepo(t, repo)
	git := func(env []string, args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.email=t@t", "-c", "user.name=t"}, args...)...)
		cmd.Env = append(os.Environ(), env...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return string(out)
	}
	bare := filepath.Join(tmp, "site.git")
	if out, err := exec.Command("git", "init", "-q", "--bare", bare).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	// An origin no forge serves and without origin/HEAD: the default
	// branch cannot be told.
	git(nil, "remote", "add", "origin", "https://other.test/acme/site.git")
	git(nil, "remote", "set-url", "--push", "origin", bare)
	gh.SetBare("site", bare)
	os.WriteFile(filepath.Join(e.layout.Home, "keys.json"), []byte(`{"forge:github":"gh-test-token"}`), 0o600)
	marker := filepath.Join(tmp, "teardown-ran")
	from, to := testenv.PortRange(t, 40, 10)
	e.writeConfig(fmt.Sprintf(`
[daemon]
port_range = [%d, %d]
port_block = 10

[forge.github]
api_url = %q
hosts   = ["gh.test"]

[harness.claude]
command = [%q]
auth    = "provider"

[project.web]
harness   = "claude"
branching = "direct"
setup     = "true"
teardown  = "echo torn >> %s"
[[project.web.repo]]
name = "site"
path = %q
`, from, to, srv.URL, fakeBin, marker, repo))
	e.startDaemon()

	// Two creates of one prompt at once: both get a name.
	var wg sync.WaitGroup
	var made [2]store.Workspace
	var errs [2]error
	for i := range made {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = e.call(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Prompt: "fix it"}, &made[i])
		}()
	}
	wg.Wait()
	names := []string{made[0].Name, made[1].Name}
	slices.Sort(names)
	if errs[0] != nil || errs[1] != nil || fmt.Sprint(names) != "[fix-it fix-it-2]" {
		t.Fatalf("concurrent creates: %v %v", names, errs)
	}
	d1, d2 := "web/fix-it", "web/fix-it-2"
	for _, ref := range []string{d1, d2} {
		e.waitSession(ref)
		e.waitSummary(ref, "echo: fix it")
	}

	// A commit from main takes what d1's agent wrote: its Assisted-by.
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: d1}, Text: "WRITE:a.txt"}, nil)
	e.waitSummary(d1, "wrote a.txt")
	var cr api.WorkspaceCommitResult
	e.must(api.MWorkspaceCommit, api.WorkspaceCommitParams{Workspace: "web", Message: "From main"}, &cr)
	if !slices.Contains(cr.Trailers, "Assisted-by: Claude Fake A") || len(cr.Commits) != 1 || cr.Commits[0].Commit == "" {
		t.Fatalf("commit from main after another workspace's agent: %+v", cr)
	}
	// After a later commit no agent worked: no Assisted-by.
	git([]string{fmt.Sprintf("GIT_COMMITTER_DATE=@%d +0000", time.Now().Add(time.Minute).Unix())}, "commit", "-q", "--allow-empty", "-m", "by hand")
	os.WriteFile(filepath.Join(repo, "mine.txt"), []byte("mine\n"), 0o644)
	var check api.WorkspaceCommitResult
	e.must(api.MWorkspaceCommitCheck, api.WorkspaceCommitParams{Workspace: "web"}, &check)
	if len(check.Trailers) != 0 || len(check.Commits) != 1 || !slices.Contains(check.Commits[0].Files, "mine.txt") {
		t.Fatalf("trailers for the person's own change: %+v", check)
	}

	// A topic branch, but no way to tell the default branch: no push,
	// no pull request.
	git(nil, "checkout", "-q", "-b", "topic")
	e.must(api.MWorkspaceCommit, api.WorkspaceCommitParams{Workspace: d1, Message: "Topic work"}, &cr)
	var push api.WorkspacePushResult
	e.must(api.MWorkspacePush, api.WorkspaceRef{Workspace: d1}, &push)
	if len(push.Pushed) != 0 || len(push.SkippedMessages) != 1 || push.SkippedMessages[0].ID != "default_branch_unknown" {
		t.Fatalf("push without a known default branch: %+v", push)
	}
	if err := e.call(api.MWorkspacePR, api.WorkspacePRParams{Workspace: d1}, nil); err == nil || !strings.Contains(err.Error(), "git remote set-head origin --auto") {
		t.Fatalf("pull request without a known default branch: %v", err)
	}
	// refs/remotes/origin/HEAD says it, before the forge (which says
	// trunk here).
	git(nil, "remote", "set-url", "origin", "https://gh.test/acme/site.git")
	git(nil, "remote", "set-url", "--push", "origin", bare)
	gh.SetDefaultBranch("site", "trunk")
	git(nil, "update-ref", "refs/remotes/origin/main", "main")
	git(nil, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	var pr api.WorkspacePRResult
	e.must(api.MWorkspacePR, api.WorkspacePRParams{Workspace: d1, Title: "Topic"}, &pr)
	if p := gh.Pulls("site"); len(p) != 1 || p[0]["base"] != "main" || p[0]["head"].(map[string]any)["ref"] != "topic" {
		t.Fatalf("pull request base: %v", p)
	}

	// The pull request belongs to its branch: checks come in while the
	// folder has it, it is gone from the workspace while it has another,
	// and d2 on the same folder adopts it.
	gh.SetChecks("success")
	e.eventually(10*time.Second, "checks of a direct workspace's pull request", func() bool {
		r := e.workspace(d1).Repos[0]
		return r.PRNumber == 1 && r.PRChecks == "success" && r.PRBranch == "topic"
	})
	e.eventually(10*time.Second, "the pull request adopted by the other direct workspace", func() bool {
		return e.workspace(d2).Repos[0].PRNumber == 1
	})
	git(nil, "checkout", "-q", "main")
	if r := e.workspace(d1).Repos[0]; r.PRNumber != 0 || r.Branch != "main" {
		t.Fatalf("a pull request of another branch: %+v", r)
	}
	// main is never pushed, a pull request from it never opened.
	e.must(api.MWorkspacePush, api.WorkspaceRef{Workspace: d1}, &push)
	if len(push.Pushed) != 0 || push.SkippedMessages[0].ID != "on_default_branch" {
		t.Fatalf("push of the default branch: %+v", push)
	}
	if err := e.call(api.MWorkspacePR, api.WorkspacePRParams{Workspace: d1}, nil); err == nil || !strings.Contains(err.Error(), "default branch main") {
		t.Fatalf("pull request from the default branch: %v", err)
	}

	// Archiving a direct workspace runs no teardown in the folder; a
	// worktree's does.
	e.must(api.MSessionStop, api.Target{Workspace: d2}, nil)
	e.waitEnded(d2)
	var ar api.WorkspaceArchiveResult
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: d2}, &ar)
	if _, err := os.Stat(marker); !os.IsNotExist(err) || ar.Teardown != "" {
		t.Fatalf("teardown ran for a direct workspace: %+v %v", ar, err)
	}
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "wt", Place: api.PlaceNew}, nil)
	e.waitWS("web/wt", store.WSReady)
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/wt"}, &ar)
	if b, err := os.ReadFile(marker); err != nil || string(b) != "torn\n" || ar.Teardown != "ok" {
		t.Fatalf("a worktree's teardown: %q %v %+v", b, err, ar)
	}
}
