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

// An archived workspace keeps a read-only history by its id (its runs,
// their transcripts, the list of archived workspaces with their branches),
// refuses every change, and comes back through workspace.restore: on its
// old branch while it exists, else on a new one from its base, with a
// fresh agent only when asked, its earlier runs reached through
// restored_from.
func TestArchivedHistoryAndRestore(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "web")
	gitRepo(t, repo)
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

	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@t", "-c", "user.name=t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return string(out)
	}
	// A first run that commits its work, then the archive.
	var first store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat", Prompt: "WRITE:a.txt"}, &first)
	e.waitSession("web/feat")
	firstRun := e.waitSummary("web/feat", "wrote a.txt")
	git(first.Repos[0].Path, "add", "a.txt")
	git(first.Repos[0].Path, "commit", "-qm", "a")
	e.must(api.MSessionStop, api.Target{Workspace: "web/feat"}, nil)
	e.waitEnded("web/feat")
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/feat"}, nil)

	var arch []store.Workspace
	e.must(api.MWorkspaceList, api.WorkspaceListParams{Project: "web", Archived: true}, &arch)
	if len(arch) != 1 || arch[0].ID != first.ID || arch[0].ArchivedAt == 0 || arch[0].Repos[0].BranchState != "kept" {
		t.Fatalf("archived list: %+v", arch)
	}
	for _, ref := range []string{first.ID, "web/feat"} {
		var ss api.WorkspaceSessionsResult
		e.must(api.MWorkspaceSessions, api.WorkspaceSessionsParams{Workspace: ref}, &ss)
		if len(ss.Sessions) != 1 || ss.Sessions[0].ID != firstRun.ID || len(ss.RestoredFrom) != 0 {
			t.Fatalf("sessions of the archived workspace by %s: %+v", ref, ss)
		}
	}
	var tr api.SessionTranscriptResult
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Session: firstRun.ID}}, &tr)
	if len(tr.Entries) == 0 {
		t.Fatal("no transcript after archive")
	}
	// Nothing changes an archived workspace, by id or ref.
	for _, c := range []struct {
		method string
		params any
	}{
		{api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: first.ID}},
		{api.MWorkspaceSetup, api.WorkspaceRef{Workspace: first.ID}},
		{api.MWorkspaceRename, api.WorkspaceRenameParams{Workspace: first.ID, Title: "x"}},
		{api.MWorkspaceCommit, api.WorkspaceCommitParams{Workspace: first.ID, Message: "x"}},
		{api.MWorkspaceRename, api.WorkspaceRenameParams{Workspace: "web/feat", Title: "x"}},
		{api.MSessionStart, api.SessionStartParams{Workspace: first.ID, Prompt: "hi"}},
	} {
		err := e.call(c.method, c.params, nil)
		if err == nil {
			t.Fatalf("%s of an archived workspace was not refused", c.method)
		}
		if c.method != api.MSessionStart && !strings.Contains(err.Error(), "archived") {
			t.Errorf("%s: %v", c.method, err)
		}
	}
	if w, _ := e.archivedByID(first.ID); w.Title == "x" {
		t.Fatal("renamed while archived")
	}

	// The dry run says what a restore does, and makes nothing.
	var plan api.WorkspaceRestoreResult
	e.must(api.MWorkspaceRestore, api.WorkspaceRestoreParams{Workspace: first.ID, DryRun: true}, &plan)
	if plan.Workspace.Name != "feat" || plan.Workspace.RestoredFrom != first.ID || len(plan.Repos) != 1 || plan.Repos[0].How != api.RestoreContinued || plan.Repos[0].Branch != "sulky/feat" {
		t.Fatalf("restore plan: %+v", plan)
	}
	if err := e.call(api.MWorkspaceSessions, api.WorkspaceSessionsParams{Workspace: "web/feat"}, nil); err != nil {
		t.Fatal(err) // still the archived one: the dry run made nothing
	}

	// Restore: the old branch, a fresh agent; the earlier run follows its
	// own through restored_from.
	var back api.WorkspaceRestoreResult
	e.must(api.MWorkspaceRestore, api.WorkspaceRestoreParams{Workspace: first.ID, Prompt: "WRITE:b.txt"}, &back)
	if back.Workspace.RestoredFrom != first.ID || back.Workspace.Ref() != "web/feat" || back.Workspace.ArchivedAt != 0 ||
		back.Repos[0].How != api.RestoreContinued || !back.Workspace.Repos[0].CreatedBranch {
		t.Fatalf("restored: %+v", back)
	}
	if got := git(back.Workspace.Repos[0].Path, "log", "-1", "--format=%s"); got != "a\n" {
		t.Fatalf("the restored worktree is not on the old branch: %q", got)
	}
	e.waitSession("web/feat")
	secondRun := e.waitSummary("web/feat", "wrote b.txt")
	var ss api.WorkspaceSessionsResult
	e.must(api.MWorkspaceSessions, api.WorkspaceSessionsParams{Workspace: "web/feat"}, &ss)
	if len(ss.Sessions) != 2 || ss.Sessions[0].ID != secondRun.ID || ss.Sessions[1].ID != firstRun.ID || ss.Sessions[1].WorkspaceID != first.ID ||
		len(ss.RestoredFrom) != 1 || ss.RestoredFrom[0].ID != first.ID || ss.RestoredFrom[0].ArchivedAt == 0 {
		t.Fatalf("sessions across the restore: %+v", ss)
	}
	ss = api.WorkspaceSessionsResult{}
	e.must(api.MWorkspaceSessions, api.WorkspaceSessionsParams{Workspace: "web/feat", Limit: 1}, &ss)
	if len(ss.Sessions) != 1 || !ss.More || len(ss.RestoredFrom) != 0 {
		t.Fatalf("first page: %+v", ss)
	}
	before := ss.Sessions[0].CreatedAt
	ss = api.WorkspaceSessionsResult{}
	e.must(api.MWorkspaceSessions, api.WorkspaceSessionsParams{Workspace: "web/feat", Limit: 1, Before: before}, &ss)
	if len(ss.Sessions) != 1 || ss.Sessions[0].ID != firstRun.ID || ss.More || len(ss.RestoredFrom) != 1 {
		t.Fatalf("second page: %+v", ss)
	}

	// The name is taken now: refused, with a free one to take.
	var taken api.WorkspaceRestoreResult
	err := e.call(api.MWorkspaceRestore, api.WorkspaceRestoreParams{Workspace: first.ID}, &taken)
	if err == nil || taken.SuggestedName != "feat-2" {
		t.Fatalf("restore under a taken name: %v %+v", err, taken)
	}
	if err := e.call(api.MWorkspaceRestore, api.WorkspaceRestoreParams{Workspace: "web/feat"}, nil); err == nil {
		t.Fatal("an active workspace cannot be restored")
	}

	// Archived again with its branch deleted: a restore starts a new
	// branch from the base and reaches both earlier workspaces' runs.
	e.must(api.MSessionStop, api.Target{Workspace: "web/feat"}, nil)
	e.waitEnded("web/feat")
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/feat", Force: true, DeleteBranch: true}, nil)
	arch = nil
	e.must(api.MWorkspaceList, api.WorkspaceListParams{Project: "web", Archived: true, Limit: 1}, &arch)
	if len(arch) != 1 || arch[0].ID != back.Workspace.ID || arch[0].Repos[0].BranchState != "deleted" || arch[0].RestoredFrom != first.ID {
		t.Fatalf("first page of archived: %+v", arch)
	}
	archivedAt := arch[0].ArchivedAt
	arch = nil
	e.must(api.MWorkspaceList, api.WorkspaceListParams{Project: "web", Archived: true, Limit: 1, Before: archivedAt}, &arch)
	if len(arch) != 1 || arch[0].ID != first.ID || arch[0].Repos[0].BranchState != "deleted" {
		t.Fatalf("second page of archived: %+v", arch)
	}
	var third api.WorkspaceRestoreResult
	e.must(api.MWorkspaceRestore, api.WorkspaceRestoreParams{Workspace: "web/feat", Name: "feat-again"}, &third)
	if third.Workspace.RestoredFrom != back.Workspace.ID || third.Repos[0].How != api.RestoreNew || third.Repos[0].Base != "main" ||
		third.Repos[0].Branch != "sulky/feat-again" || !strings.Contains(third.Repos[0].Note, "starts sulky/feat-again from main") {
		t.Fatalf("restore with the branch gone: %+v", third)
	}
	if err := e.call(api.MSessionGet, api.Target{Workspace: "web/feat-again"}, nil); err == nil {
		t.Fatal("a restore without a prompt started an agent")
	}
	ss = api.WorkspaceSessionsResult{}
	e.must(api.MWorkspaceSessions, api.WorkspaceSessionsParams{Workspace: "web/feat-again"}, &ss)
	if len(ss.Sessions) != 2 || ss.Sessions[0].ID != secondRun.ID || ss.Sessions[1].ID != firstRun.ID || len(ss.RestoredFrom) != 2 ||
		ss.RestoredFrom[0].ID != back.Workspace.ID || ss.RestoredFrom[1].ID != first.ID {
		t.Fatalf("sessions across two restores: %+v", ss)
	}

	// A direct workspace comes back direct.
	var d store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "here", Place: api.PlaceDirect}, &d)
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/here"}, nil)
	var dr api.WorkspaceRestoreResult
	e.must(api.MWorkspaceRestore, api.WorkspaceRestoreParams{Workspace: d.ID}, &dr)
	if dr.Workspace.Kind != store.KindDirect || len(dr.Repos) != 1 || dr.Repos[0].How != api.RestoreDirect {
		t.Fatalf("restored direct: %+v", dr)
	}
}

// archivedByID finds an archived workspace in workspace.list {archived}.
func (e *env) archivedByID(id string) (store.Workspace, bool) {
	e.t.Helper()
	var arch []store.Workspace
	e.must(api.MWorkspaceList, api.WorkspaceListParams{Archived: true, Limit: 500}, &arch)
	for _, w := range arch {
		if w.ID == id {
			return w, true
		}
	}
	return store.Workspace{}, false
}

// gitIn runs git in dir as a person would, and returns its output.
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@t", "-c", "user.name=t"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return string(out)
}

// restoreEnv is a daemon with project web (one repo, base main) on the
// fake agent, and the repo's folder.
func restoreEnv(t *testing.T) (*env, string) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "web")
	gitRepo(t, repo)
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
	return e, repo
}

// An archived web/feat whose work landed, a new web/feat beside it on a
// sulky/feat made again from main: session commands on the archived ref
// say it is archived, a restore by ref finds the archived one (not the
// active namesake), and under another name it starts its own branch
// instead of refusing the new workspace's sulky/feat.
func TestRestoreBesideActiveNamesake(t *testing.T) {
	e, repo := restoreEnv(t)
	var first store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat", Prompt: "WRITE:a.txt"}, &first)
	e.waitSession("web/feat")
	e.waitSummary("web/feat", "wrote a.txt")
	gitIn(t, first.Repos[0].Path, "add", "a.txt")
	gitIn(t, first.Repos[0].Path, "commit", "-qm", "a")
	e.must(api.MSessionStop, api.Target{Workspace: "web/feat"}, nil)
	e.waitEnded("web/feat")
	gitIn(t, repo, "merge", "-q", "--ff-only", "sulky/feat") // landed
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/feat", DeleteBranch: true}, nil)

	// Only archived: session commands say so, with the restore.
	for _, c := range []struct {
		method string
		params any
	}{
		{api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/feat"}, Text: "hi"}},
		{api.MSessionStart, api.SessionStartParams{Workspace: "web/feat", Prompt: "hi"}},
		{api.MSessionStart, api.SessionStartParams{Workspace: first.ID, Prompt: "hi"}},
		{api.MSessionStop, api.Target{Workspace: "web/feat"}},
		{api.MSessionGet, api.Target{Workspace: "web/feat"}},
	} {
		err := e.call(c.method, c.params, nil)
		if err == nil || !strings.Contains(err.Error(), "is archived") || !strings.Contains(err.Error(), "sulky ws restore "+first.ID) {
			t.Errorf("%s on an archived ref: %v", c.method, err)
		}
	}

	// A new web/feat makes sulky/feat again, from main (which has a).
	var second store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &second)
	if second.Repos[0].Branch != "sulky/feat" {
		t.Fatalf("new workspace: %+v", second)
	}

	// By ref: the archived one, refused only for its taken name.
	var taken api.WorkspaceRestoreResult
	err := e.call(api.MWorkspaceRestore, api.WorkspaceRestoreParams{Workspace: "web/feat", DryRun: true}, &taken)
	if err == nil || strings.Contains(err.Error(), "not archived") || taken.SuggestedName != "feat-2" {
		t.Fatalf("restore by ref beside an active namesake: %v %+v", err, taken)
	}

	// Under another name: its work is in main, so its own new branch,
	// the same in the dry run as in the restore.
	for _, dry := range []bool{true, false} {
		var res api.WorkspaceRestoreResult
		e.must(api.MWorkspaceRestore, api.WorkspaceRestoreParams{Workspace: "web/feat", Name: "feat-again", DryRun: dry}, &res)
		if res.Workspace.RestoredFrom != first.ID || len(res.Repos) != 1 || res.Repos[0].How != api.RestoreNew || res.Repos[0].Branch != "sulky/feat-again" ||
			res.Repos[0].Note != "the work of sulky/feat is in main already: starts sulky/feat-again from main" {
			t.Fatalf("restore (dry run %v) beside a re-created branch: %+v", dry, res)
		}
		if !dry {
			if got := gitIn(t, res.Workspace.Repos[0].Path, "log", "-1", "--format=%s"); got != "a\n" {
				t.Fatalf("restored from main without the landed work: %q", got)
			}
		}
	}
}

// A branch deleted unlanded and made again by a new workspace of the name
// holds other work: a restore of the first workspace does not continue
// it, and under the old name, which would, it is refused with a free
// name; the newer workspace's branch, still its own, is continued.
func TestRestoreRecreatedBranch(t *testing.T) {
	e, _ := restoreEnv(t)
	commit := func(w store.Workspace, file string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(w.Repos[0].Path, file), []byte(file+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		gitIn(t, w.Repos[0].Path, "add", file)
		gitIn(t, w.Repos[0].Path, "commit", "-qm", file)
	}
	var first store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &first)
	commit(first, "a.txt")
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/feat", DeleteBranch: true, Force: true}, nil)

	var second store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &second)
	commit(second, "b.txt")
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/feat"}, nil) // sulky/feat stays, with b

	// Under the old name it would continue b's branch: refused, dry run
	// and restore alike.
	for _, dry := range []bool{true, false} {
		var res api.WorkspaceRestoreResult
		err := e.call(api.MWorkspaceRestore, api.WorkspaceRestoreParams{Workspace: first.ID, DryRun: dry}, &res)
		if err == nil || !strings.Contains(err.Error(), "re-created since") || res.SuggestedName != "feat-2" {
			t.Fatalf("restore (dry run %v) onto a re-created branch: %v %+v", dry, err, res)
		}
	}
	var again api.WorkspaceRestoreResult
	e.must(api.MWorkspaceRestore, api.WorkspaceRestoreParams{Workspace: first.ID, Name: "again"}, &again)
	if again.Repos[0].How != api.RestoreNew || again.Repos[0].Branch != "sulky/again" ||
		again.Repos[0].Note != "branch sulky/feat was re-created since: starts sulky/again from main" {
		t.Fatalf("restore beside a re-created branch: %+v", again)
	}
	if got := gitIn(t, again.Workspace.Repos[0].Path, "log", "-1", "--format=%s"); got != "init\n" {
		t.Fatalf("restored onto another's work: %q", got)
	}

	// The newer one (by ref: the newest archived) still owns sulky/feat.
	var back api.WorkspaceRestoreResult
	e.must(api.MWorkspaceRestore, api.WorkspaceRestoreParams{Workspace: "web/feat"}, &back)
	if back.Workspace.RestoredFrom != second.ID || back.Repos[0].How != api.RestoreContinued || back.Repos[0].Branch != "sulky/feat" {
		t.Fatalf("restore of the branch's owner: %+v", back)
	}
}

// commitIn commits file in a workspace's (first) worktree.
func commitIn(t *testing.T, w store.Workspace, file string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(w.Repos[0].Path, file), []byte(file+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, w.Repos[0].Path, "add", file)
	gitIn(t, w.Repos[0].Path, "commit", "-qm", file)
}

// A restore onto a branch the person names: with the old branch deleted,
// the new branch starts at the archived commit, so the work goes on; the
// dry run says so and makes nothing. A named branch that exists with
// other work is refused, with a free one; one that holds the work is
// continued.
func TestRestoreOntoChosenBranch(t *testing.T) {
	e, repo := restoreEnv(t)
	var first store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &first)
	commitIn(t, first, "a.txt")
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/feat", DeleteBranch: true, Force: true}, nil)

	var plan api.WorkspaceRestoreResult
	e.must(api.MWorkspaceRestore, api.WorkspaceRestoreParams{Workspace: first.ID, Branch: "feat-redo", DryRun: true}, &plan)
	if plan.Place != api.PlaceNew || len(plan.Repos) != 1 || plan.Repos[0].How != api.RestoreBranched || plan.Repos[0].Branch != "feat-redo" ||
		plan.Repos[0].OldBranch != "sulky/feat" || plan.Repos[0].Base != "main" || !strings.Contains(plan.Repos[0].Note, "starts feat-redo at the archived commit") ||
		plan.Workspace.Repos[0].Branch != "feat-redo" {
		t.Fatalf("dry run onto a chosen branch: %+v", plan)
	}
	if err := exec.Command("git", "-C", repo, "rev-parse", "--verify", "--quiet", "refs/heads/feat-redo").Run(); err == nil {
		t.Fatal("the dry run made the branch")
	}

	// Another branch with other work: refused, dry run and restore alike.
	gitIn(t, repo, "branch", "other", "main")
	for _, dry := range []bool{true, false} {
		var res api.WorkspaceRestoreResult
		err := e.call(api.MWorkspaceRestore, api.WorkspaceRestoreParams{Workspace: first.ID, Branch: "other", DryRun: dry}, &res)
		if err == nil || !strings.Contains(err.Error(), "branch other exists") || res.SuggestedBranch != "other-2" || res.SuggestedName != "" {
			t.Fatalf("restore (dry run %v) onto a branch with other work: %v %+v", dry, err, res)
		}
	}
	if err := e.call(api.MWorkspaceRestore, api.WorkspaceRestoreParams{Workspace: first.ID, Branch: "bad..name"}, nil); err == nil {
		t.Fatal("an invalid branch name was taken")
	}
	if err := e.call(api.MWorkspaceRestore, api.WorkspaceRestoreParams{Workspace: first.ID, Place: api.PlaceBranch, Branch: "nowhere"}, nil); err == nil {
		t.Fatal("place branch took a branch that does not exist")
	}

	var back api.WorkspaceRestoreResult
	e.must(api.MWorkspaceRestore, api.WorkspaceRestoreParams{Workspace: first.ID, Branch: "feat-redo"}, &back)
	got := back.Workspace.Repos[0]
	if back.Workspace.Kind != store.KindWorktree || got.Branch != "feat-redo" || !got.CreatedBranch || back.Repos[0].How != api.RestoreBranched {
		t.Fatalf("restored onto a chosen branch: %+v", back)
	}
	if log := gitIn(t, got.Path, "log", "-1", "--format=%s"); log != "a.txt\n" {
		t.Fatalf("the chosen branch does not go on from the archived commit: %q", log)
	}

	// Archived again, branch kept: the named branch holds the work, so a
	// restore onto it with place branch continues it.
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/feat"}, nil)
	var again api.WorkspaceRestoreResult
	e.must(api.MWorkspaceRestore, api.WorkspaceRestoreParams{Workspace: back.Workspace.ID, Place: api.PlaceBranch, Branch: "feat-redo"}, &again)
	if again.Place != api.PlaceBranch || again.Repos[0].How != api.RestoreContinued || again.Workspace.Repos[0].Branch != "feat-redo" || !again.Workspace.Repos[0].Reused {
		t.Fatalf("restore onto the branch that holds the work: %+v", again)
	}
}

// The place of a restore: a worktree workspace comes back direct (the
// project folder untouched, its work left on its branch; a direct
// workspace takes no branch), and a direct one, given a branch, in a
// worktree.
func TestRestorePlace(t *testing.T) {
	e, repo := restoreEnv(t)
	var wt store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &wt)
	commitIn(t, wt, "a.txt")
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/feat"}, nil)

	if err := e.call(api.MWorkspaceRestore, api.WorkspaceRestoreParams{Workspace: wt.ID, Place: api.PlaceDirect, Branch: "x"}, nil); err == nil ||
		!strings.Contains(err.Error(), "takes no branch") {
		t.Fatalf("direct with a branch: %v", err)
	}
	for _, dry := range []bool{true, false} {
		var res api.WorkspaceRestoreResult
		e.must(api.MWorkspaceRestore, api.WorkspaceRestoreParams{Workspace: wt.ID, Place: api.PlaceDirect, DryRun: dry}, &res)
		if res.Place != api.PlaceDirect || res.Workspace.Kind != store.KindDirect || len(res.Repos) != 1 || res.Repos[0].How != api.RestoreDirect ||
			res.Repos[0].OldBranch != "sulky/feat" || !strings.Contains(res.Repos[0].Note, "stays on sulky/feat") {
			t.Fatalf("worktree restored direct (dry run %v): %+v", dry, res)
		}
	}
	if b := gitIn(t, repo, "branch", "--show-current"); b != "main\n" {
		t.Fatalf("the project folder changed branch: %q", b)
	}
	if err := exec.Command("git", "-C", repo, "rev-parse", "--verify", "--quiet", "refs/heads/sulky/feat").Run(); err != nil {
		t.Fatal("the archived work's branch is gone")
	}

	var d store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "here", Place: api.PlaceDirect}, &d)
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/here"}, nil)
	var res api.WorkspaceRestoreResult
	e.must(api.MWorkspaceRestore, api.WorkspaceRestoreParams{Workspace: d.ID, Branch: "here-wt"}, &res)
	if res.Place != api.PlaceNew || res.Workspace.Kind != store.KindWorktree || res.Repos[0].How != api.RestoreNew || res.Repos[0].Branch != "here-wt" ||
		res.Repos[0].Note != "worked in the project folder: starts here-wt from main" {
		t.Fatalf("direct restored in a worktree: %+v", res)
	}
}

// TestPurgeByFilter: workspace.purge without a workspace takes a filter.
// Without confirm it only lists; confirmed it purges the archives one
// after the other, keeps their branches, names the one that failed and
// purges the rest. An archive made after the cutoff is never in it.
func TestPurgeByFilter(t *testing.T) {
	e := newEnv(t)
	web := filepath.Join(t.TempDir(), "web")
	gitRepo(t, web)
	shop := filepath.Join(t.TempDir(), "shop")
	gitRepo(t, shop)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth = "provider"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "web"
path = %q

[project.shop]
harness = "fake"
[[project.shop.repo]]
name = "shop"
path = %q
`, fakeBin, web, shop))
	e.startDaemon()

	archive := func(project, name string) store.Workspace {
		t.Helper()
		ref := project + "/" + name
		e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: project, Name: name}, nil)
		e.waitWS(ref, "ready")
		e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: ref}, nil)
		var arch []store.Workspace
		e.must(api.MWorkspaceList, api.WorkspaceListParams{Project: project, Archived: true, Limit: 1}, &arch)
		if len(arch) != 1 || arch[0].Ref() != ref {
			t.Fatalf("archived %s: %+v", ref, arch)
		}
		return arch[0]
	}
	cart := archive("shop", "cart")
	// One with a run, to count.
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "login", Prompt: "hello"}, nil)
	e.waitSession("web/login")
	e.waitState("web/login", attention.AwaitingInput)
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/login", Stop: true}, nil)
	login, _ := e.archivedByIDRef("web/login")
	cutoff := max(cart.ArchivedAt, login.ArchivedAt) + 1
	e.eventually(5*time.Second, "the clock passes the cutoff", func() bool { return time.Now().UnixMilli() > cutoff })
	later := archive("web", "later")

	purge := func(q api.WorkspacePurgeParams) api.WorkspacePurgeResult {
		t.Helper()
		var res api.WorkspacePurgeResult
		e.must(api.MWorkspacePurge, q, &res)
		return res
	}
	refs := func(res api.WorkspacePurgeResult) string {
		var out []string
		for _, it := range res.Items {
			s := it.Workspace
			if it.Done {
				s += " done"
			}
			if it.Error != "" {
				s += " failed"
			}
			out = append(out, s)
		}
		return strings.Join(out, " ")
	}

	// The report: the most recently archived first, with runs and branches;
	// nothing changes.
	res := purge(api.WorkspacePurgeParams{ArchivedBefore: cutoff})
	if got := refs(res); got != "web/login shop/cart" || res.Applied {
		t.Fatalf("report: %s %+v", got, res)
	}
	if it := res.Items[0]; it.ID != login.ID || it.Runs != 1 || it.ArchivedAt != login.ArchivedAt ||
		len(it.Branches) != 1 || it.Branches[0] != (api.PurgeBranch{Repo: "web/web", Branch: "sulky/login", State: "kept"}) {
		t.Fatalf("report item: %+v", it)
	}
	if res.Items[1].Runs != 0 {
		t.Fatalf("an archive without runs: %+v", res.Items[1])
	}
	if got := refs(purge(api.WorkspacePurgeParams{All: true})); got != "web/later web/login shop/cart" {
		t.Fatalf("report of all: %s", got)
	}
	if got := refs(purge(api.WorkspacePurgeParams{ArchivedBefore: cutoff, Project: "web"})); got != "web/login" {
		t.Fatalf("report of web: %s", got)
	}
	for _, id := range []string{cart.ID, login.ID, later.ID} {
		if _, ok := e.archivedByID(id); !ok {
			t.Fatalf("a report purged %s", id)
		}
	}

	// What the filter refuses: an empty call never reaches every archive.
	for _, q := range []api.WorkspacePurgeParams{
		{}, {Confirm: true}, {Project: "web", Confirm: true},
		{All: true, ArchivedBefore: cutoff, Confirm: true},
		{Workspace: login.ID, All: true, Confirm: true},
		{All: true, Project: "nope"},
	} {
		if err := e.call(api.MWorkspacePurge, q, nil); err == nil {
			t.Fatalf("purge %+v was not refused", q)
		}
	}

	// Confirmed, narrowed to web: only login goes; its branch stays.
	res = purge(api.WorkspacePurgeParams{ArchivedBefore: cutoff, Project: "web", Confirm: true})
	if got := refs(res); got != "web/login done" || !res.Applied {
		t.Fatalf("purge of web: %s", got)
	}
	if _, ok := e.archivedByID(login.ID); ok {
		t.Fatal("login is still listed")
	}
	if err := exec.Command("git", "-C", web, "show-ref", "--verify", "refs/heads/sulky/login").Run(); err != nil {
		t.Fatalf("purge deleted the branch: %v", err)
	}

	// A repo that cannot be written fails its archive; the rest still go.
	if err := os.Rename(shop, shop+".away"); err != nil {
		t.Fatal(err)
	}
	res = purge(api.WorkspacePurgeParams{All: true, Project: "shop"})
	if len(res.Items) != 1 || len(res.Items[0].Branches) != 1 || res.Items[0].Branches[0].State != "unknown" {
		t.Errorf("preview while shop is unavailable: %+v", res.Items)
	}
	if w, ok := e.archivedByID(cart.ID); !ok || w.Repos[0].BranchState != "unknown" {
		t.Errorf("archive while shop is unavailable: %+v", w.Repos)
	}
	if h := e.history(api.WorkspaceHistoryParams{Workspace: cart.ID}); len(h) != 1 || !strings.Contains(h[0].Note, "could not check") {
		t.Errorf("history while shop is unavailable: %+v", h)
	}
	if f := e.fileHistory(api.WorkspaceFileHistoryParams{Workspace: cart.ID, Path: "a.txt"}); !strings.Contains(f.Note, "could not check") {
		t.Errorf("file history while shop is unavailable: %+v", f)
	}
	var plan api.WorkspaceRestoreResult
	e.must(api.MWorkspaceRestore, api.WorkspaceRestoreParams{Workspace: cart.ID, Place: api.PlaceDirect, DryRun: true}, &plan)
	if len(plan.Repos) != 1 || !plan.Repos[0].OldBranchUnknown || plan.Repos[0].OldBranchDeleted || !strings.Contains(plan.Repos[0].Note, "could not check") {
		t.Errorf("direct restore while shop is unavailable: %+v", plan.Repos)
	}
	res = purge(api.WorkspacePurgeParams{All: true, Confirm: true})
	if got := refs(res); got != "web/later done shop/cart failed" {
		t.Fatalf("purge of all: %s %+v", got, res.Items)
	}
	if _, ok := e.archivedByID(cart.ID); !ok {
		t.Fatal("the failed archive is gone")
	}
	if _, ok := e.archivedByID(later.ID); ok {
		t.Fatal("later is still listed")
	}
	if err := os.Rename(shop+".away", shop); err != nil {
		t.Fatal(err)
	}
	if w, ok := e.archivedByID(cart.ID); !ok || w.Repos[0].BranchState != "kept" {
		t.Errorf("archive after shop returns: %+v", w.Repos)
	}
}

// archivedByIDRef is the newest archive of ref.
func (e *env) archivedByIDRef(ref string) (store.Workspace, bool) {
	e.t.Helper()
	var arch []store.Workspace
	e.must(api.MWorkspaceList, api.WorkspaceListParams{Archived: true, Limit: 500}, &arch)
	for _, w := range arch {
		if w.Ref() == ref {
			return w, true
		}
	}
	return store.Workspace{}, false
}

func TestArchivedSnapshotFilesAndPurge(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "web")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth = "provider"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "web"
path = %q
`, fakeBin, repo))
	e.startDaemon()
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "old", Prompt: "WRITE:first.txt"}, &w)
	e.waitSession(w.Ref())
	first := e.waitSummary(w.Ref(), "wrote first.txt")
	var before api.SessionContextHistoryResult
	e.eventually(10*time.Second, "first finished turn", func() bool {
		e.must(api.MSessionContextHistory, api.Target{Session: first.ID}, &before)
		return len(before.Turns) > 0
	})
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Session: first.ID}, Text: "WRITE:last.txt"}, nil)
	e.waitSummary(w.Ref(), "wrote last.txt")
	e.must(api.MSessionStop, api.Target{Session: first.ID}, nil)
	e.waitEnded(w.Ref())
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: w.Ref(), Force: true}, nil)

	// A similarly named active workspace must not be touched.
	var active store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "old", Place: "direct"}, &active)
	if err := e.call(api.MWorkspacePurge, api.WorkspacePurgeParams{Workspace: active.ID, Confirm: true}, nil); err == nil {
		t.Fatal("purged an active workspace")
	}
	if err := e.call(api.MWorkspacePurge, api.WorkspacePurgeParams{Workspace: w.ID}, nil); err == nil {
		t.Fatal("purged an archive without confirmation")
	}

	e.eventually(10*time.Second, "newest snapshot contains the second turn", func() bool {
		var got workspace.FileContent
		return e.call(api.MWorkspaceFile, api.WorkspaceFileParams{Workspace: w.ID, Path: "last.txt"}, &got) == nil && got.Path == "last.txt"
	})
	var list workspace.FileList
	e.must(api.MWorkspaceFiles, api.WorkspaceFilesParams{Workspace: w.ID, Turn: before.Turns[0].Seq, Session: first.ID}, &list)
	found := false
	for _, f := range list.Entries {
		if f.Path == "last.txt" {
			t.Fatal("the first turn's snapshot contains the last turn's file")
		}
		found = found || f.Path == "first.txt"
	}
	if !found {
		t.Fatalf("first turn's file missing: %+v", list)
	}
	e.must(api.MWorkspaceFiles, api.WorkspaceFilesParams{Workspace: w.ID, Query: "last"}, &list)
	if len(list.Entries) != 1 || list.Entries[0].Path != "last.txt" {
		t.Fatalf("archive search: %+v", list)
	}
	var out api.WorkspacePurgeResult
	e.must(api.MWorkspacePurge, api.WorkspacePurgeParams{Workspace: w.Ref(), Confirm: true}, &out)
	if out.ID != w.ID || len(out.Repos) != 1 {
		t.Fatalf("purge result: %+v", out)
	}
	if _, found := e.archivedByID(w.ID); found {
		t.Fatal("purged workspace is listed")
	}
	if err := e.call(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Session: first.ID}}, nil); err == nil {
		t.Fatal("purged transcript is still readable")
	}
	if _, err := os.Stat(e.layout.SessionDir(first.ID)); !os.IsNotExist(err) {
		t.Fatalf("session directory remains: %v", err)
	}
	if err := exec.Command("git", "-C", repo, "show-ref", "--verify", "refs/heads/sulky/old").Run(); err != nil {
		t.Fatalf("branch deleted: %v", err)
	}
	if err := exec.Command("git", "-C", repo, "show-ref", "--verify", workspace.SnapshotRef(w.ID)).Run(); err == nil {
		t.Fatal("snapshot ref remains")
	}
}

// An archived workspace whose branch was deleted and made again for a new
// workspace of the same name: its history does not list the new
// workspace's commits, and the archive list does not say "kept".
func TestArchivedHistoryIgnoresRecreatedBranch(t *testing.T) {
	e, _ := restoreEnv(t)
	var first, second store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &first)
	commitIn(t, first, "x.txt")
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/feat", DeleteBranch: true, Force: true}, nil)
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &second)
	if second.Repos[0].Branch != first.Repos[0].Branch {
		t.Fatalf("the new workspace did not take the old branch name: %q %q", second.Repos[0].Branch, first.Repos[0].Branch)
	}
	commitIn(t, second, "y.txt")

	var res api.WorkspaceCommitsResult
	e.must(api.MWorkspaceCommits, api.WorkspaceCommitsParams{Workspace: first.ID}, &res)
	if len(res) != 1 || len(res[0].Commits) != 0 || !strings.Contains(res[0].Note, "made again") {
		t.Fatalf("the archived workspace's commits: %+v", res)
	}
	if w, ok := e.archivedByID(first.ID); !ok || w.Repos[0].BranchState != "deleted" {
		t.Fatalf("archive list state: %+v %v", w.Repos, ok)
	}
}
