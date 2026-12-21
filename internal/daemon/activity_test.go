package daemon_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// TestProjectActivity: a lane per workspace with its sessions' time per
// state (from the log, plus the live state) and its commits; the history
// is rebuilt from the logs like the search index.
func TestProjectActivity(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "site")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "site"
path = %q
`, fakeBin, repo))
	e.startDaemon()
	start := time.Now().Add(-time.Second)

	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &w)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/feat", Prompt: "PERMIT"}, nil)
	e.waitState("web/feat", attention.NeedsApproval)
	a := e.waitApproval("web/feat")
	e.must(api.MApprovalDecide, api.ApprovalDecideParams{ID: a.ID, Decision: "allow_once"}, nil)
	e.waitState("web/feat", attention.AwaitingInput)
	os.WriteFile(filepath.Join(w.Path, "page.html"), []byte("hi\n"), 0o644)
	for _, args := range [][]string{{"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "Add page"}} {
		if out, err := exec.Command("git", append([]string{"-C", w.Path}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}

	activity := func() api.ProjectActivityResult {
		t.Helper()
		var r api.ProjectActivityResult
		e.must(api.MProjectActivity, api.ProjectActivityParams{Project: "web", From: start.UnixMilli()}, &r)
		return r
	}
	states := func(r api.ProjectActivityResult, ref string) string {
		for _, l := range r.Lanes {
			if l.Workspace == ref {
				var out []string
				for _, s := range l.Spans {
					if s.To <= s.From {
						t.Fatalf("empty span: %+v", s)
					}
					out = append(out, s.State)
				}
				return strings.Join(out, ",")
			}
		}
		return "-"
	}
	// Spans shorter than a millisecond show nothing, so whether running
	// shows before the approval and after the decision depends on timing:
	// the approval, then waiting for input at the end, is always there.
	ok := func(states string) bool {
		i := strings.Index(states, "needs_approval")
		return i >= 0 && strings.HasSuffix(states, "awaiting_input") && i < strings.LastIndex(states, "awaiting_input")
	}
	var r api.ProjectActivityResult
	done := false
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline) && !done; time.Sleep(100 * time.Millisecond) {
		r = activity()
		done = ok(states(r, "web/feat"))
	}
	if !done {
		t.Fatalf("history: %q", states(r, "web/feat"))
	}
	if states(r, "web/main") != "" {
		t.Fatalf("main lane: %+v", r.Lanes)
	}
	var feat api.ActivityLane
	for _, l := range r.Lanes {
		if l.Workspace == "web/feat" {
			feat = l
		}
	}
	if len(feat.Commits) != 1 || feat.Commits[0].Subject != "Add page" || feat.Commits[0].Time < start.Add(-time.Minute).UnixMilli() {
		t.Fatalf("commits: %+v", feat.Commits)
	}

	// the history is derived: rebuilt from the logs
	e.stopDaemon()
	st, err := store.Open(e.layout.DB())
	if err != nil {
		t.Fatal(err)
	}
	st.ResetSearch()
	st.Close()
	e.startDaemon()
	e.eventually(10*time.Second, "history rebuilt", func() bool { return ok(states(activity(), "web/feat")) })

	for name, q := range map[string]api.ProjectActivityParams{
		"unknown project": {Project: "nope"},
		"backwards":       {Project: "web", From: time.Now().UnixMilli(), To: start.UnixMilli()},
		"too long":        {Project: "web", From: time.Now().Add(-40 * 24 * time.Hour).UnixMilli()},
	} {
		if err := e.call(api.MProjectActivity, q, nil); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// TestProjectActivityCommitsCached: the activity log is cached per repo, so
// a repeated request whose refs did not move reads no git log, and a new
// commit (the tip moved) reads it again.
func TestProjectActivityCommitsCached(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "site")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "site"
path = %q
`, fakeBin, repo))
	e.startDaemon()
	start := time.Now().Add(-time.Minute)

	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &w)
	commit := func(msg string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(w.Path, msg+".txt"), []byte("hi\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{{"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", msg}} {
			if out, err := exec.Command("git", append([]string{"-C", w.Path}, args...)...).CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v %s", args, err, out)
			}
		}
	}
	commit("Add page")

	// One fixed window for every call: the daemon's own clock would slide
	// "to" with each request, which is what the cache is for.
	to := time.Now().Add(time.Minute).UnixMilli()
	commits := func(from int64) []workspace.CommitInfo {
		t.Helper()
		var r api.ProjectActivityResult
		e.must(api.MProjectActivity, api.ProjectActivityParams{Project: "web", From: from, To: to}, &r)
		for _, l := range r.Lanes {
			if l.Workspace == "web/feat" {
				return l.Commits
			}
		}
		return nil
	}
	subjects := func(cs []workspace.CommitInfo) []string {
		var out []string
		for _, c := range cs {
			out = append(out, c.Subject)
		}
		return out
	}
	if got := subjects(commits(start.UnixMilli())); len(got) != 1 || got[0] != "Add page" {
		t.Fatalf("commits: %v", got)
	}
	// A new commit moves the tip: the cache misses and the log is read
	// again, newest first.
	commit("Add another")
	if got := subjects(commits(start.UnixMilli())); len(got) != 2 || got[0] != "Add another" || got[1] != "Add page" {
		t.Fatalf("commits after the new commit: %v", got)
	}
	// The log is cached: empty the objects (the directory must stay, or git
	// stops reading the repo at all), so a git log fails while the refs still
	// resolve. The same window still answers from the cache — a miss would
	// come back empty.
	if err := os.RemoveAll(filepath.Join(repo, ".git", "objects")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, ".git", "objects"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := subjects(commits(start.UnixMilli())); len(got) != 2 || got[0] != "Add another" || got[1] != "Add page" {
		t.Fatalf("cached commits: %v", got)
	}
}
