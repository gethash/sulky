package daemon_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// Snapshots at turn boundaries: what one turn changed (scope turn), all of
// a session (scope session), the uncommitted changes, and which turn wrote
// which lines of the branch (provenance; a later turn that changed nothing
// takes none of them), also after a restart; an archive keeps the
// snapshot ref, so turns, runs and commits stay readable by the
// workspace's id, also once its branch is gone.
func TestTurnSnapshots(t *testing.T) {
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

	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &w)
	wt := w.Repos[0].Path
	turn := func(prompt string, n int) {
		t.Helper()
		if n == 1 {
			e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/feat", Prompt: prompt}, nil)
		} else {
			e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/feat"}, Text: prompt}, nil)
		}
		e.waitSummary("web/feat", "wrote a.txt")
	}
	var h api.SessionContextHistoryResult
	turns := func(n int) []store.Turn {
		t.Helper()
		e.eventually(10*time.Second, fmt.Sprintf("%d turns", n), func() bool {
			e.must(api.MSessionContextHistory, api.Target{Workspace: "web/feat"}, &h)
			return len(h.Turns) == n
		})
		return h.Turns
	}
	diff := func(q api.WorkspaceDiffParams) workspace.RepoDiff {
		t.Helper()
		q.Workspace = "web/feat"
		var ds []workspace.RepoDiff
		e.must(api.MWorkspaceDiff, q, &ds)
		if len(ds) != 1 {
			t.Fatalf("diff %+v: %+v", q, ds)
		}
		return ds[0]
	}

	ended := func(seq int64) {
		t.Helper()
		e.eventually(10*time.Second, fmt.Sprintf("the end snapshot of turn %d", seq), func() bool {
			return e.call(api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: "web/feat", Scope: api.DiffTurn, Turn: seq}, nil) == nil
		})
	}
	turn("WRITE:a.txt", 1)
	t1 := turns(1)[0]
	ended(t1.Seq)                                                     // taken right after the turn; the person comes later
	os.WriteFile(filepath.Join(wt, "b.txt"), []byte("mine\n"), 0o644) // the person, between the turns
	e.waitState("web/feat", attention.AwaitingInput)
	turn("WRITE:a.txt", 2)
	t2 := turns(2)[1]
	if t1.StartSeq == 0 || t2.StartSeq <= t1.Seq {
		t.Fatalf("turn starts: %+v %+v", t1, t2)
	}
	// The second turn alone: its line, not the first turn's, not b.txt.
	ended(t2.Seq)
	td := diff(api.WorkspaceDiffParams{Patch: true, Scope: api.DiffTurn, Turn: t2.Seq})
	if !strings.Contains(td.Patch, "+written 2") || strings.Contains(td.Patch, "+written 1") || slices.Contains(td.Files, "b.txt") {
		t.Fatalf("turn 2 alone:\n%s", td.Patch)
	}
	// A third turn that changes nothing ends on the second's commit: the
	// lines stay the second turn's.
	e.waitState("web/feat", attention.AwaitingInput)
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/feat"}, Text: "nothing to do"}, nil)
	e.waitSummary("web/feat", "echo: nothing to do")
	ended(turns(3)[2].Seq)
	// Who wrote what on the branch.
	check := func(when string) {
		t.Helper()
		d := diff(api.WorkspaceDiffParams{Patch: true, Provenance: true})
		got := map[string][]int64{}
		for _, h := range d.Hunks {
			got[h.Path] = h.Turns
		}
		if !slices.Equal(got["a.txt"], []int64{t1.Seq, t2.Seq}) || !slices.Equal(got["b.txt"], []int64{0}) {
			t.Fatalf("provenance %s: %v (turns %d, %d)", when, got, t1.Seq, t2.Seq)
		}
	}
	check("live")
	if d := diff(api.WorkspaceDiffParams{Scope: api.DiffSession}); !slices.Contains(d.Files, "a.txt") || !slices.Contains(d.Files, "b.txt") {
		t.Fatalf("session: %+v", d.Files)
	}
	// Commit a.txt: the uncommitted changes are b.txt only.
	exec.Command("git", "-C", wt, "add", "a.txt").Run()
	exec.Command("git", "-C", wt, "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "a").Run()
	if d := diff(api.WorkspaceDiffParams{Scope: api.DiffUncommitted}); !slices.Equal(d.Files, []string{"b.txt"}) {
		t.Fatalf("uncommitted: %+v", d.Files)
	}
	if err := e.call(api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: "web/feat", Scope: api.DiffTurn, Turn: 99999}, nil); err == nil {
		t.Fatal("a turn without snapshots must fail")
	}
	if err := e.call(api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: "web/feat", Scope: "week"}, nil); err == nil {
		t.Fatal("an unknown scope must fail")
	}

	e.killDaemon()
	e.startDaemon()
	check("after a restart")

	// A second run of the workspace: its seqs start again, so each hunk
	// names its turns with their session (turn_refs).
	first := h.Session.ID
	e.must(api.MSessionStop, api.Target{Workspace: "web/feat"}, nil)
	e.waitEnded("web/feat")
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/feat", Prompt: "WRITE:c.txt"}, nil)
	e.waitSummary("web/feat", "wrote c.txt")
	var h2 api.SessionContextHistoryResult
	e.eventually(10*time.Second, "the second run's turn", func() bool {
		e.must(api.MSessionContextHistory, api.Target{Workspace: "web/feat"}, &h2)
		return h2.Session.ID != first && len(h2.Turns) == 1
	})
	ended(h2.Turns[0].Seq)
	refs := map[string][]workspace.TurnRef{}
	for _, hk := range diff(api.WorkspaceDiffParams{Patch: true, Provenance: true}).Hunks {
		refs[hk.Path] = hk.TurnRefs
	}
	if want := []workspace.TurnRef{{Seq: t1.Seq, Session: first}, {Seq: t2.Seq, Session: first}}; !slices.Equal(refs["a.txt"], want) {
		t.Fatalf("a.txt from the first run: %+v, want %+v", refs["a.txt"], want)
	}
	if want := []workspace.TurnRef{{Seq: h2.Turns[0].Seq, Session: h2.Session.ID}}; !slices.Equal(refs["c.txt"], want) || len(refs["b.txt"]) != 0 {
		t.Fatalf("c.txt from the second run: %+v, b.txt %+v", refs["c.txt"], refs["b.txt"])
	}

	e.must(api.MSessionStop, api.Target{Workspace: "web/feat"}, nil)
	e.waitEnded("web/feat")
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/feat", Force: true}, nil)
	if out, _ := exec.Command("git", "-C", repo, "show-ref", workspace.SnapshotRef(w.ID)).Output(); len(out) == 0 {
		t.Fatal("archive dropped the snapshot ref")
	}

	// The history by the workspace's id: a turn of the first run, the
	// second run, one commit, the branch's commits; nothing that needs the
	// working tree.
	hist := func(q api.WorkspaceDiffParams) workspace.RepoDiff {
		t.Helper()
		q.Workspace = w.ID
		var ds []workspace.RepoDiff
		e.must(api.MWorkspaceDiff, q, &ds)
		if len(ds) != 1 || ds[0].Error != "" {
			t.Fatalf("archived diff %+v: %+v", q, ds)
		}
		return ds[0]
	}
	td = hist(api.WorkspaceDiffParams{Patch: true, Provenance: true, Scope: api.DiffTurn, Session: first, Turn: t2.Seq})
	if !strings.Contains(td.Patch, "+written 2") || strings.Contains(td.Patch, "+written 1") || len(td.Hunks) == 0 || td.Hunks[0].Turns[0] != t2.Seq {
		t.Fatalf("turn 2 after archive: %+v", td)
	}
	if d := hist(api.WorkspaceDiffParams{Scope: api.DiffSession}); !slices.Equal(d.Files, []string{"c.txt"}) || len(d.Untracked) != 0 {
		t.Fatalf("the newest run after archive: %+v", d.Files)
	}
	var cs api.WorkspaceCommitsResult
	e.must(api.MWorkspaceCommits, api.WorkspaceRef{Workspace: w.ID}, &cs)
	if len(cs) != 1 || len(cs[0].Commits) != 1 || cs[0].Commits[0].Subject != "a" || cs[0].Note != "" {
		t.Fatalf("commits after archive: %+v", cs)
	}
	if d := hist(api.WorkspaceDiffParams{Commit: cs[0].Commits[0].SHA, Scope: api.DiffCommit}); !slices.Equal(d.Files, []string{"a.txt"}) {
		t.Fatalf("the commit after archive: %+v", d.Files)
	}
	for _, scope := range []string{"", api.DiffUncommitted, api.DiffCommits} {
		if err := e.call(api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: w.ID, Scope: scope}, nil); err == nil || !strings.Contains(err.Error(), "archived") {
			t.Fatalf("scope %q of an archived workspace: %v", scope, err)
		}
	}
	// Deleted by hand: no commits, a note why.
	exec.Command("git", "-C", repo, "branch", "-D", "sulky/feat").Run()
	e.must(api.MWorkspaceCommits, api.WorkspaceRef{Workspace: w.ID}, &cs)
	if len(cs) != 1 || len(cs[0].Commits) != 0 || !strings.Contains(cs[0].Note, "deleted") {
		t.Fatalf("commits of a deleted branch: %+v", cs)
	}
	if d := hist(api.WorkspaceDiffParams{Scope: api.DiffTurn, Session: first, Turn: t1.Seq}); !slices.Equal(d.Files, []string{"a.txt"}) {
		t.Fatalf("turn 1 with the branch gone: %+v", d.Files)
	}
}
