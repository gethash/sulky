package daemon_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/terminal"
)

// TestAutoArchiveLanded: a project with archive_landed archives a workspace
// whose branch landed – by the daemon ("auto"), with its branch deleted –
// stopping its agent that waits for the next prompt – and keeps every
// landed workspace that is dirty, has an approval open, sits
// in a project that never archives, or has rested less than the age. The
// kept ones come first and the archivable one last: the sweep that takes
// it has looked at all the others in the same pass.
func TestAutoArchiveLanded(t *testing.T) {
	e := newEnv(t)
	e.extraEnv = []string{"SULKY_TEST_PR_CHECK=200ms"} // the sweep follows each pull request pass
	repos := map[string]string{}
	for _, p := range []string{"auto", "never", "later"} {
		repos[p] = filepath.Join(t.TempDir(), p)
		gitRepo(t, repos[p])
	}
	e.writeConfig(fmt.Sprintf(`
[daemon]
conflict_check = "200ms"

[notify]
macos = false

[harness.fake]
command = [%[1]q]
auth    = "provider"

[project.auto]
harness        = "fake"
archive_landed = "now"
[[project.auto.repo]]
name = "auto"
path = %[2]q

[project.never]
harness = "fake"
[[project.never.repo]]
name = "never"
path = %[3]q

[project.later]
harness        = "fake"
archive_landed = "1d"
[[project.later.repo]]
name = "later"
path = %[4]q
`, fakeBin, repos["auto"], repos["never"], repos["later"]))
	e.startDaemon()

	// land makes a workspace commit and merges its branch into the base; an
	// untracked file is there before it lands when untracked is set (the
	// sweep may take the workspace the moment it has landed).
	sessions := map[string]string{} // workspace ref → its agent's session id
	land := func(project, name, prompt string, untracked bool) store.Workspace {
		t.Helper()
		var w store.Workspace
		e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: project, Name: name, Prompt: prompt}, &w)
		if prompt != "" { // the agent holds the workspace before its branch lands
			e.waitSession(project + "/" + name)
			sessions[project+"/"+name] = e.session(project + "/" + name).ID
		}
		if prompt == "PERMIT" {
			e.waitApproval(project + "/" + name)
		}
		os.WriteFile(filepath.Join(w.Repos[0].Path, name+".txt"), []byte(name+"\n"), 0o644)
		e.must(api.MWorkspaceCommit, api.WorkspaceCommitParams{Workspace: project + "/" + name, Message: "Add " + name}, nil)
		if untracked {
			os.WriteFile(filepath.Join(w.Repos[0].Path, "scratch.txt"), []byte("not committed\n"), 0o644)
		}
		if out, err := exec.Command("git", "-C", repos[project], "-c", "user.email=t@t", "-c", "user.name=t", "merge", "-q", "--no-ff", "-m", "Merge "+name, w.Repos[0].Branch).CombinedOutput(); err != nil {
			t.Fatalf("merge: %v %s", err, out)
		}
		return w
	}
	// waitLanded waits until the git facts say the branch landed; only for
	// a workspace that stays (the sweep takes the others at once).
	waitLanded := func(project, name string) {
		t.Helper()
		e.eventually(10*time.Second, name+": landed in the git facts", func() bool {
			var st api.StatusResult
			e.must(api.MStatus, nil, &st)
			for _, r := range st.Rows {
				if r.Workspace.Ref() == project+"/"+name && len(r.Workspace.Repos) == 1 {
					return r.Workspace.Repos[0].Landed && r.Workspace.Repos[0].OwnCommits
				}
			}
			return false
		})
	}
	hasBranch := func(project, branch string) bool {
		return exec.Command("git", "-C", repos[project], "show-ref", "--verify", "--quiet", "refs/heads/"+branch).Run() == nil
	}
	archived := func(project string) map[string]store.Workspace {
		t.Helper()
		var list []store.Workspace
		e.must(api.MWorkspaceList, api.WorkspaceListParams{Project: project, Archived: true}, &list)
		out := map[string]store.Workspace{}
		for _, w := range list {
			out[w.Name] = w
		}
		return out
	}

	var kept []store.Workspace
	for _, k := range []struct {
		project, name, prompt string
		untracked             bool
	}{{"auto", "dirty", "", true}, {"auto", "busy", "PERMIT", false}, // an agent that waits for an approval
		{"never", "kept", "", false}, {"later", "young", "", false}} {
		w := land(k.project, k.name, k.prompt, k.untracked)
		waitLanded(k.project, k.name)
		kept = append(kept, w)
	}
	// The person's own archive stays theirs.
	land("never", "mine", "", false)
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "never/mine", DeleteBranch: true}, nil)
	ship := land("auto", "ship", "hi", false) // its agent waits for the next prompt once the turn ends

	e.eventually(15*time.Second, "the landed workspace archived by the daemon", func() bool {
		return archived("auto")["ship"].ID != ""
	})
	got := archived("auto")["ship"]
	if got.ArchivedBy != store.ArchivedByAuto || got.ArchivedAt == 0 {
		t.Fatalf("ship: %+v", got)
	}
	if hasBranch("auto", ship.Repos[0].Branch) {
		t.Errorf("the landed branch %s was not deleted", ship.Repos[0].Branch)
	}
	if _, err := os.Stat(ship.Repos[0].Path); !os.IsNotExist(err) {
		t.Errorf("worktree still there: %v", err)
	}
	var stopped store.Session
	e.must(api.MSessionGet, api.Target{Session: sessions["auto/ship"]}, &stopped)
	if s := stopped; s.EndedAt == 0 {
		t.Errorf("the waiting agent was not stopped: %+v", s)
	}
	if by := archived("never")["mine"].ArchivedBy; by != "" {
		t.Errorf("archived by the person: archived_by = %q", by)
	}

	for i, why := range []string{"uncommitted changes", "an approval open", "archive_landed never", "rested less than the age"} {
		w := kept[i]
		if _, gone := archived(w.ProjectID)[w.Name]; gone {
			t.Errorf("%s was archived despite %s", w.Ref(), why)
		}
		if !hasBranch(w.ProjectID, w.Repos[0].Branch) {
			t.Errorf("%s: branch %s deleted despite %s", w.Ref(), w.Repos[0].Branch, why)
		}
		if _, err := os.Stat(w.Repos[0].Path); err != nil {
			t.Errorf("%s: worktree gone despite %s: %v", w.Ref(), why, err)
		}
	}
	// The agent was never touched.
	if s := e.session("auto/busy"); s.EndedAt != 0 {
		t.Errorf("the sweep stopped the agent: %+v", s)
	}
}

// TestAutoArchiveKeepsRunningTerminal: a landed, rested workspace with a
// running terminal (a dev server, the person's shell) stays – archive
// would end it – while one landed after it in the same pass goes; once
// the terminal is ended, the next sweep takes it.
func TestAutoArchiveKeepsRunningTerminal(t *testing.T) {
	e := newEnv(t)
	e.extraEnv = []string{"SULKY_TEST_PR_CHECK=200ms"} // the sweep follows each pull request pass
	repo := filepath.Join(t.TempDir(), "auto")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[notify]
macos = false

[harness.fake]
command = [%q]
auth    = "provider"

[project.auto]
harness        = "fake"
archive_landed = "now"
[[project.auto.repo]]
name = "auto"
path = %q
`, fakeBin, repo))
	e.startDaemon()

	// land commits in a workspace and merges its branch into the base;
	// before sets up what must be there before it lands.
	land := func(name string, before func()) store.Workspace {
		t.Helper()
		var w store.Workspace
		e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "auto", Name: name}, &w)
		if before != nil {
			before()
		}
		os.WriteFile(filepath.Join(w.Repos[0].Path, name+".txt"), []byte(name+"\n"), 0o644)
		e.must(api.MWorkspaceCommit, api.WorkspaceCommitParams{Workspace: "auto/" + name, Message: "Add " + name}, nil)
		if out, err := exec.Command("git", "-C", repo, "-c", "user.email=t@t", "-c", "user.name=t", "merge", "-q", "--no-ff", "-m", "Merge "+name, w.Repos[0].Branch).CombinedOutput(); err != nil {
			t.Fatalf("merge: %v %s", err, out)
		}
		return w
	}
	archived := func(name string) bool {
		t.Helper()
		var list []store.Workspace
		e.must(api.MWorkspaceList, api.WorkspaceListParams{Project: "auto", Archived: true}, &list)
		return slices.ContainsFunc(list, func(w store.Workspace) bool { return w.Name == name })
	}

	var term terminal.Info
	land("dev", func() {
		e.must(api.MTerminalOpen, api.TerminalOpenParams{Workspace: "auto/dev", Name: "server", Command: "sleep 600"}, &term)
	})
	e.eventually(10*time.Second, "dev: landed in the git facts", func() bool {
		var st api.StatusResult
		e.must(api.MStatus, nil, &st)
		for _, r := range st.Rows {
			if r.Workspace.Ref() == "auto/dev" && len(r.Workspace.Repos) == 1 {
				return r.Workspace.Repos[0].Landed && r.Workspace.Repos[0].OwnCommits
			}
		}
		return false
	})
	land("ship", nil)
	e.eventually(15*time.Second, "the workspace without a terminal archived", func() bool { return archived("ship") })
	if archived("dev") {
		t.Fatal("the sweep archived a workspace whose terminal runs")
	}
	var terms []terminal.Info
	e.must(api.MTerminalList, api.WorkspaceRef{Workspace: "auto/dev"}, &terms)
	if !slices.ContainsFunc(terms, func(i terminal.Info) bool { return i.ID == term.ID && i.Running }) {
		t.Fatalf("the terminal was ended: %+v", terms)
	}

	e.must(api.MTerminalKill, api.TerminalID{ID: term.ID}, nil)
	e.eventually(15*time.Second, "the workspace archived once its terminal ended", func() bool { return archived("dev") })
}
