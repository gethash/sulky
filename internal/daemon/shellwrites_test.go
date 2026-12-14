package daemon_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// shellEnv runs a daemon at debug level (its "shell" lines say what it
// decided about each execute call) with a project "web" in worktrees, a
// project "dir" whose workspaces share their folder, and a project "n"
// without git.
func shellEnv(t *testing.T) *env {
	e := newEnv(t)
	e.args = []string{"--debug"}
	tmp := t.TempDir()
	site, shared, notes := filepath.Join(tmp, "site"), filepath.Join(tmp, "shared"), filepath.Join(tmp, "notes")
	gitRepo(t, site)
	gitRepo(t, shared)
	os.MkdirAll(notes, 0o755)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%[1]q]
auth    = "provider"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "site"
path = %[2]q

[project.dir]
harness   = "fake"
branching = "direct"
[[project.dir.repo]]
name = "shared"
path = %[3]q

[project.n]
harness   = "fake"
branching = "pick"
[[project.n.repo]]
name = "notes"
path = %[4]q
`, fakeBin, site, shared, notes))
	e.startDaemon()
	return e
}

// waitLog waits until the daemon's log has a line with every part.
func (e *env) waitLog(what string, parts ...string) {
	e.t.Helper()
	e.eventually(10*time.Second, what, func() bool {
		b, _ := os.ReadFile(filepath.Join(e.layout.Home, "daemon-test.log"))
		for _, l := range strings.Split(string(b), "\n") {
			ok := true
			for _, p := range parts {
				ok = ok && strings.Contains(l, p)
			}
			if ok {
				return true
			}
		}
		return false
	})
}

// allow answers the open approval of ref's session (another than skip).
func (e *env) allowNext(ref, skip string) string {
	e.t.Helper()
	var id string
	e.eventually(10*time.Second, ref+": an approval", func() bool {
		var aps []store.Approval
		if e.call(api.MApprovalList, api.ApprovalListParams{Session: e.session(ref).ID}, &aps) != nil {
			return false
		}
		for _, a := range aps {
			if a.ID != skip {
				id = a.ID
				return true
			}
		}
		return false
	})
	e.must(api.MApprovalDecide, api.ApprovalDecideParams{ID: id, Decision: "allow_once"}, nil)
	return id
}

func (e *env) filesRead(ref string) []api.FileReadInfo {
	e.t.Helper()
	var r api.SessionFilesReadResult
	e.must(api.MSessionFilesRead, api.Target{Workspace: ref}, &r)
	return r.Files
}

// TestShellWrites: a file an execute call (the agent's shell) creates is
// recorded as edited by that call, with what it holds; two execute calls
// at once, in one session or in two sessions of one folder, record
// nothing, as does a workspace without git.
func TestShellWrites(t *testing.T) {
	e := shellEnv(t)

	// One call: the file it made is its edit.
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "one"}, &w)
	var s store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/one", Prompt: "SHELLWRITE:made.txt"}, &s)
	e.waitLog("the before of sh1", `msg="shell before"`, "session="+s.ID, "call=sh1")
	e.allowNext("web/one", "")
	e.waitSummary("web/one", "shell wrote made.txt")
	e.waitLog("sh1 decided", `msg="shell call"`, "session="+s.ID, "call=sh1", "files=1")
	e.eventually(10*time.Second, "the shell's file recorded with its hash", func() bool {
		f := e.filesRead("web/one")
		return len(f) == 1 && f[0].Hash != "" && f[0].Turn > 0
	})
	f := e.filesRead("web/one")[0]
	if f.Kind != "edit" || f.Rel != "made.txt" || f.Repo != "web/site" || f.Path != filepath.Join(w.Repos[0].Path, "made.txt") || f.Size != 6 || f.Stale {
		t.Fatalf("shell write: %+v", f)
	}
	// The turn's file count has the file the shell wrote, in the history
	// (sulky s turns) and in the inbox's review of the ended turn.
	e.eventually(10*time.Second, "the turn counts the shell's file", func() bool {
		var h api.SessionContextHistoryResult
		e.must(api.MSessionContextHistory, api.Target{Workspace: "web/one"}, &h)
		return len(h.Turns) == 1 && h.Turns[0].Files == 1
	})
	review := func() int {
		for _, x := range e.inbox() {
			if x.Workspace == "web/one" && x.Review != nil && x.Review.Kind == api.ReviewTurnEnded {
				return x.Review.Files
			}
		}
		return -1
	}
	if n := review(); n != 1 {
		t.Fatalf("the inbox reviews the turn with %d files, want 1", n)
	}

	// Two calls side by side in one session: neither is told.
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "two"}, &w)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/two", Prompt: "SHELLWRITE:a.txt,b.txt"}, &s)
	for _, call := range []string{"call=sh1", "call=sh2"} {
		e.waitLog("the before of "+call, `msg="shell before"`, "session="+s.ID, call)
	}
	first := e.allowNext("web/two", "")
	e.allowNext("web/two", first)
	e.waitSummary("web/two", "shell wrote a.txt, wrote b.txt")
	for _, call := range []string{"call=sh1", "call=sh2"} {
		e.waitLog(call+" decided", `msg="shell call"`, "session="+s.ID, call, `skipped="overlaps`)
	}
	if f := e.filesRead("web/two"); len(f) != 0 {
		t.Fatalf("overlapping shell calls recorded: %+v", f)
	}

	// Two sessions in one folder, their calls side by side.
	var a, b store.Session
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "dir", Name: "a"}, nil)
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "dir", Name: "b"}, nil)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "dir/a", Prompt: "SHELLWRITE:a.txt"}, &a)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "dir/b", Prompt: "SHELLWRITE:b.txt"}, &b)
	e.waitLog("the before of a", `msg="shell before"`, "session="+a.ID)
	e.waitLog("the before of b", `msg="shell before"`, "session="+b.ID)
	e.allowNext("dir/a", "")
	e.waitSummary("dir/a", "shell wrote a.txt")
	e.allowNext("dir/b", "")
	e.waitSummary("dir/b", "shell wrote b.txt")
	for _, id := range []string{a.ID, b.ID} {
		e.waitLog("decided", `msg="shell call"`, "session="+id, `skipped="overlaps`)
	}
	if f := append(e.filesRead("dir/a"), e.filesRead("dir/b")...); len(f) != 0 {
		t.Fatalf("shell calls of two sessions in one folder recorded: %+v", f)
	}

	// Without git: nothing.
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "n", Name: "plain"}, &w)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "n/plain", Prompt: "SHELLWRITE:x.txt"}, &s)
	e.allowNext("n/plain", "")
	e.waitSummary("n/plain", "shell wrote x.txt")
	e.waitLog("decided without git", `msg="shell call"`, "session="+s.ID, `skipped="no git"`)
	if _, err := os.Stat(filepath.Join(w.Path, "x.txt")); err != nil {
		t.Fatal(err)
	}
	if f := e.filesRead("n/plain"); len(f) != 0 {
		t.Fatalf("shell call without git recorded: %+v", f)
	}
}

// TestStaleWriter: a file session A read and another sulky session on the
// same folder changed since is stale with when (its modification time)
// and who (changed_by): an edit tool call of B, then a shell write of C;
// in session.files_read and in workspace.files. Once the person writes
// it directly, it is stale with nobody named.
func TestStaleWriter(t *testing.T) {
	e := shellEnv(t)
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "dir", Name: "a"}, &w)
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "dir", Name: "b"}, nil)
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "dir", Name: "c"}, nil)
	notes := filepath.Join(w.Repos[0].Path, "notes.md")
	os.WriteFile(notes, []byte("# notes\n"), 0o644)

	var a, b, c store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "dir/a", Prompt: "READ:notes.md"}, &a)
	e.waitSummary("dir/a", "read notes.md")
	e.eventually(10*time.Second, "A's read hashed", func() bool {
		f := e.filesRead("dir/a")
		return len(f) == 1 && f[0].Hash != "" && !f[0].Stale
	})
	mtime := func() int64 {
		fi, err := os.Stat(notes)
		if err != nil {
			t.Fatal(err)
		}
		return fi.ModTime().UnixMilli()
	}
	entry := func() workspace.FileEntry {
		var l api.WorkspaceFilesResult
		e.must(api.MWorkspaceFiles, api.WorkspaceFilesParams{Workspace: "dir/a"}, &l)
		for _, x := range l.Entries {
			if x.Path == "notes.md" {
				return x
			}
		}
		t.Fatalf("no notes.md in %+v", l.Entries)
		return workspace.FileEntry{}
	}
	changedBy := func(s store.Session, ref string) {
		t.Helper()
		want := store.FileWriter{Session: s.ID, Workspace: ref, Harness: "fake"}
		e.eventually(10*time.Second, "A's read changed by "+ref, func() bool {
			f := e.filesRead("dir/a")
			return len(f) == 1 && f[0].Stale && f[0].ChangedBy != nil && *f[0].ChangedBy == want && f[0].ChangedAt == mtime()
		})
		if x := entry(); !x.Stale || x.ChangedBy == nil || *x.ChangedBy != want || x.ChangedAt != mtime() {
			t.Fatalf("workspace.files: %+v", x)
		}
	}

	// B's edit tool call.
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "dir/b", Prompt: "WRITE:notes.md"}, &b)
	e.waitSummary("dir/b", "wrote notes.md")
	changedBy(b, "dir/b")

	// C's shell.
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "dir/c", Prompt: "SHELLWRITE:notes.md"}, &c)
	e.waitLog("the before of C's call", `msg="shell before"`, "session="+c.ID, "call=sh1")
	e.allowNext("dir/c", "")
	e.waitSummary("dir/c", "shell wrote notes.md")
	e.waitLog("C's call decided", `msg="shell call"`, "session="+c.ID, "call=sh1", "files=1")
	changedBy(c, "dir/c")

	// The person, outside sulky: stale, nobody named.
	os.WriteFile(notes, []byte("# notes\nby hand\n"), 0o644)
	f := e.filesRead("dir/a")
	if len(f) != 1 || !f[0].Stale || f[0].ChangedBy != nil || f[0].ChangedAt != mtime() {
		t.Fatalf("changed by hand: %+v", f)
	}
	if x := entry(); !x.Stale || x.ChangedBy != nil || x.ChangedAt != mtime() {
		t.Fatalf("workspace.files after a change by hand: %+v", x)
	}
}
