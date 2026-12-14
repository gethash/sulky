package daemon_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

func (e *env) fileHistory(q api.WorkspaceFileHistoryParams) api.FileHistory {
	e.t.Helper()
	var res api.FileHistory
	e.must(api.MWorkspaceFileHistory, q, &res)
	return res
}

// entryNames names a timeline's entries: a commit by its subject, an edit
// by its turn, each with the file's path there.
func entryNames(es []api.FileHistoryEntry) []string {
	var out []string
	for _, x := range es {
		if x.Kind == api.FileEntryCommit {
			out = append(out, x.Subject+":"+x.Path)
		} else {
			turn := 0
			if x.Attribution != nil {
				turn = x.Attribution.Turn
			}
			out = append(out, fmt.Sprintf("turn %d:%s", turn, x.Path))
		}
	}
	return out
}

// TestFileHistory: workspace.file_history gives a file's commits on the
// workspace branch, following a rename, with the turns of the workspace's
// sessions that edited it merged in by time, each turn once with its
// session, number and seq; an agent's own commit names its turn. Pages of
// one commit hold every edit exactly once. The "diff with previous" of a
// rename commit and of an edit's turn works with the entry's path. An
// archived workspace reads the same; a path in no repo gets a note.
func TestFileHistory(t *testing.T) {
	e, _ := commitEnv(t, nil)
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat", Prompt: "hi"}, &w)
	e.waitSession("web/feat")
	e.waitSummary("web/feat", "echo: hi")
	dir := w.Repos[0].Path

	// Commits of the past: added, renamed, changed.
	commitAt := func(when int64, msg string) {
		gitIn(t, dir, "commit", "-qm", msg, fmt.Sprintf("--date=@%d +0000", when))
	}
	t0 := int64(1767300000)
	if err := os.WriteFile(filepath.Join(dir, "old.txt"), []byte("one\ntwo\nthree\nfour\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "old.txt")
	commitAt(t0, "add old")
	gitIn(t, dir, "mv", "old.txt", "new.txt")
	commitAt(t0+100, "rename")
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("one\ntwo\nthree\nfour\nfive\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "new.txt")
	commitAt(t0+200, "change new")

	// The agent edits it in two turns, then a file of the old name (another
	// file now), then commits it itself.
	e.prompt("web/feat", "WRITE:new.txt", "wrote new.txt")
	e.prompt("web/feat", "WRITE:new.txt", "wrote new.txt")
	e.prompt("web/feat", "WRITE:old.txt", "wrote old.txt")
	gitIn(t, dir, "add", "new.txt")
	s := e.prompt("web/feat", "GITCOMMIT agent commit", "committed ")
	var ctxh api.SessionContextHistoryResult
	e.eventually(10*time.Second, "five turns are recorded", func() bool {
		ctxh = api.SessionContextHistoryResult{}
		e.must(api.MSessionContextHistory, api.Target{Workspace: "web/feat"}, &ctxh)
		return len(ctxh.Turns) == 5
	})

	h := e.fileHistory(api.WorkspaceFileHistoryParams{Workspace: "web/feat", Path: "new.txt"})
	want := []string{"agent commit:new.txt", "turn 3:new.txt", "turn 2:new.txt", "change new:new.txt", "rename:new.txt", "add old:old.txt"}
	if got := entryNames(h.Entries); !slices.Equal(got, want) || h.Repo != w.Repos[0].RepoID || h.Path != "new.txt" || h.NextCursor != "" || h.Error != "" || h.Note != "" {
		t.Fatalf("timeline %v (%+v), want %v", got, h, want)
	}
	title := shownTitle(e.workspace("web/feat"))
	for i, turn := range []int{3, 2} {
		x := h.Entries[1+i]
		a := x.Attribution
		if x.Kind != api.FileEntryEdit || x.SHA != "" || x.Time == 0 || a == nil || a.Session != s.ID || a.Turn != turn || a.Seq != ctxh.Turns[turn-1].Seq ||
			a.StartSeq != ctxh.Turns[turn-1].StartSeq || a.Harness != "fake" || a.WorkspaceRef != "web/feat" || a.WorkspaceTitle != title || a.Unknown {
			t.Fatalf("edit of turn %d: %+v %+v (turns %+v)", turn, x, a, ctxh.Turns)
		}
	}
	if h.Entries[1].Time < h.Entries[2].Time {
		t.Fatalf("edits not newest first: %+v", h.Entries[1:3])
	}
	if a := h.Entries[0].Attribution; a == nil || a.Session != s.ID || a.Turn != 5 || a.Seq != ctxh.Turns[4].Seq || h.Entries[0].Status != "M" {
		t.Fatalf("the agent's commit: %+v %+v", h.Entries[0], a)
	}
	rename, added := h.Entries[4], h.Entries[5]
	if rename.Status != "R" || rename.OldPath != "old.txt" || rename.Attribution != nil || rename.Author != "t" || rename.Time != (t0+100)*1000 || len(rename.SHA) != 40 ||
		added.Status != "A" || added.OldPath != "" || h.Entries[3].Status != "M" {
		t.Fatalf("commits: %+v", h.Entries[3:])
	}

	// One commit a page: the same timeline, each edit once.
	var paged []string
	q := api.WorkspaceFileHistoryParams{Workspace: "web/feat", Path: "new.txt", Limit: 1}
	for range 10 {
		p := e.fileHistory(q)
		paged = append(paged, entryNames(p.Entries)...)
		if q.Cursor = p.NextCursor; q.Cursor == "" {
			break
		}
	}
	if !slices.Equal(paged, want) {
		t.Fatalf("paged %v, want %v", paged, want)
	}

	// Diff with previous: the rename commit with the entry's path keeps
	// the rename whole; an edit's turn shows what the turn did to the file.
	var diffs []workspace.RepoDiff
	e.must(api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: "web/feat", Scope: api.DiffCommit, Commit: rename.SHA, Path: rename.Path, Patch: true}, &diffs)
	if len(diffs) != 1 || len(diffs[0].Numstat) != 1 || diffs[0].Numstat[0].Status != "R" || diffs[0].Numstat[0].OldPath != "old.txt" || diffs[0].Numstat[0].Path != "new.txt" ||
		!strings.Contains(diffs[0].Patch, "rename from old.txt") {
		t.Fatalf("diff of the rename: %+v", diffs)
	}
	edit := h.Entries[1]
	diffs = nil
	e.must(api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: "web/feat", Scope: api.DiffTurn, Turn: edit.Attribution.Seq, Session: edit.Attribution.Session, Path: edit.Path, Patch: true}, &diffs)
	if len(diffs) != 1 || !slices.Equal(diffs[0].Files, []string{"new.txt"}) || !strings.Contains(diffs[0].Patch, "+written") {
		t.Fatalf("diff of the edit's turn: %+v", diffs)
	}

	// The same file by its absolute path.
	if got := entryNames(e.fileHistory(api.WorkspaceFileHistoryParams{Workspace: "web/feat", Path: filepath.Join(dir, "new.txt")}).Entries); !slices.Equal(got, want) {
		t.Fatalf("by absolute path: %v", got)
	}
	// A path in no repo: a note, nothing else.
	if out := e.fileHistory(api.WorkspaceFileHistoryParams{Workspace: "web/feat", Path: filepath.Join(t.TempDir(), "x.txt")}); out.Note == "" || len(out.Entries) != 0 || out.Repo != "" {
		t.Fatalf("outside every repo: %+v", out)
	}
	var ae *api.Error
	for _, bad := range []api.WorkspaceFileHistoryParams{
		{Workspace: "web/feat", Path: "../x.txt"},
		{Workspace: "web/feat", Path: ""},
		{Workspace: "web/feat", Path: "new.txt", Cursor: "nonsense"},
	} {
		if err := e.call(api.MWorkspaceFileHistory, bad, nil); !errors.As(err, &ae) || ae.Code != acp.CodeInvalidParams {
			t.Errorf("%+v: %v, want invalid params", bad, err)
		}
	}
	if err := e.call(api.MWorkspaceFileHistory, api.WorkspaceFileHistoryParams{Workspace: "web/feat", Path: "new.txt", Repo: "nope"}, nil); !errors.As(err, &ae) || ae.Code != api.CodeNotFound {
		t.Errorf("an unknown repo: %v", err)
	}

	// Archived: read in the project's folder, by the path relative to the
	// repo or by the worktree's path it had.
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/feat", Stop: true, Force: true}, nil)
	for _, p := range []string{"new.txt", filepath.Join(dir, "new.txt")} {
		out := e.fileHistory(api.WorkspaceFileHistoryParams{Workspace: w.ID, Path: p})
		if got := entryNames(out.Entries); !slices.Equal(got, want) || out.Error != "" || out.Note != "" {
			t.Fatalf("archived, %s: %v (%+v)", p, got, out)
		}
		if a := out.Entries[1].Attribution; a == nil || !a.Archived {
			t.Fatalf("archived: the session is not marked: %+v", a)
		}
	}
}

// shownTitle is the title a workspace is shown with.
func shownTitle(w store.Workspace) string {
	if w.Title != "" {
		return w.Title
	}
	return w.Name
}
