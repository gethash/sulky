package daemon_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/terminal"
	"github.com/gethash/sulky/internal/workspace"
)

// TestFilesTheAgentSaw: what the agent read or edited is recorded with
// what the file held (session.files_read, Session.files_read), marked in
// workspace.files and stale once the file changes outside the session;
// the rows survive a restart. workspace.files searches across the repos,
// workspace.grep finds lines, workspace.file says which turn wrote which
// lines, and an ignored folder is one counted row.
func TestFilesTheAgentSaw(t *testing.T) {
	e := factsEnv(t)
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &w)
	root := w.Repos[0].Path
	os.WriteFile(filepath.Join(root, "notes.md"), []byte("# notes\nround(x)\n"), 0o644)
	os.MkdirAll(filepath.Join(root, "src", "cart"), 0o755)
	os.WriteFile(filepath.Join(root, "src", "cart", "total.ts"), []byte("total\n"), 0o644)

	var s store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/feat", Prompt: "READ:notes.md"}, &s)
	e.waitSummary("web/feat", "read notes.md")
	filesRead := func() api.SessionFilesReadResult {
		var r api.SessionFilesReadResult
		e.must(api.MSessionFilesRead, api.Target{Workspace: "web/feat"}, &r)
		return r
	}
	e.eventually(10*time.Second, "the read recorded with its turn", func() bool {
		r := filesRead()
		return len(r.Files) == 1 && r.Files[0].Turn > 0 && r.Files[0].Hash != ""
	})
	r := filesRead()
	f := r.Files[0]
	if r.Session != s.ID || f.Kind != "read" || f.Repo != "web/site" || f.Rel != "notes.md" || f.Stale || f.Size != 17 || !strings.HasSuffix(f.Path, "/notes.md") {
		t.Fatalf("files read: %+v", r)
	}
	if n := e.session("web/feat").FilesRead; n != 1 {
		t.Fatalf("Session.files_read: %d", n)
	}

	// The search: across the workspace, the read file marked.
	search := func(q string) []workspace.FileEntry {
		var l api.WorkspaceFilesResult
		e.must(api.MWorkspaceFiles, api.WorkspaceFilesParams{Workspace: "web/feat", Query: q}, &l)
		return l.Entries
	}
	got := search("nts")
	if len(got) == 0 || got[0].Path != "notes.md" || got[0].Repo != "site" || !got[0].Read || got[0].ReadTurn != f.Turn || got[0].Stale || got[0].Why != "changed" ||
		got[0].Added != 2 || got[0].Deleted != 0 {
		t.Fatalf("search: %+v", got)
	}
	if got := search("tot"); len(got) != 1 || got[0].Path != "src/cart/total.ts" || got[0].Read {
		t.Fatalf("search tot: %+v", got)
	}
	// The listing marks it too; then the person changes the file (after
	// the turn's end snapshot, which is taken on its own goroutine).
	e.eventually(10*time.Second, "the turn's snapshot", func() bool {
		return e.call(api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: "web/feat", Scope: api.DiffTurn, Turn: f.Turn}, nil) == nil
	})
	os.WriteFile(filepath.Join(root, "notes.md"), []byte("# notes\nround(y)\nmore\n"), 0o644)
	var top api.WorkspaceFilesResult
	e.must(api.MWorkspaceFiles, api.WorkspaceFilesParams{Workspace: "web/feat"}, &top)
	i := slices.IndexFunc(top.Entries, func(x workspace.FileEntry) bool { return x.Name == "notes.md" })
	if i < 0 || !top.Entries[i].Read || !top.Entries[i].Stale {
		t.Fatalf("listing after a change: %+v", top.Entries)
	}
	if r := filesRead(); !r.Files[0].Stale {
		t.Fatalf("files read after a change: %+v", r)
	}

	// An edit by the agent: it knows the file as it is now.
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/feat"}, Text: "WRITE:notes.md"}, nil)
	e.waitSummary("web/feat", "wrote notes.md")
	e.eventually(10*time.Second, "the edit recorded", func() bool {
		r := filesRead()
		return len(r.Files) == 1 && r.Files[0].Kind == "edit" && r.Files[0].Hash != "" && !r.Files[0].Stale && r.Files[0].Turn > f.Turn
	})
	edit := filesRead().Files[0]

	// Which turn wrote which lines: the edit's line, not the person's.
	e.eventually(10*time.Second, "line turns", func() bool {
		var fc workspace.FileContent
		e.must(api.MWorkspaceFile, api.WorkspaceFileParams{Workspace: "web/feat", Path: "notes.md", Turns: true}, &fc)
		return slices.Equal(fc.Turns, []workspace.LineTurns{{From: 4, To: 4, Turn: edit.Turn, Session: s.ID}})
	})
	var fc workspace.FileContent
	if e.must(api.MWorkspaceFile, api.WorkspaceFileParams{Workspace: "web/feat", Path: "notes.md"}, &fc); fc.Turns != nil {
		t.Fatalf("turns without asking: %+v", fc.Turns)
	}

	// The rows outlive the daemon.
	e.killDaemon()
	e.startDaemon()
	if r := filesRead(); len(r.Files) != 1 || r.Files[0].Hash != edit.Hash || r.Files[0].Stale {
		t.Fatalf("files read after a restart: %+v", r)
	}

	// grep: tracked and untracked files, case, regex, only changed files.
	grep := func(p api.WorkspaceGrepParams) api.WorkspaceGrepResult {
		var g api.WorkspaceGrepResult
		p.Workspace = "web/feat"
		e.must(api.MWorkspaceGrep, p, &g)
		return g
	}
	if g := grep(api.WorkspaceGrepParams{Query: "ROUND("}); len(g.Hits) != 1 || g.Hits[0] != (workspace.GrepHit{Repo: "site", Path: "notes.md", Line: 2, Column: 1, Text: "round(y)"}) {
		t.Fatalf("grep: %+v", g)
	}
	if g := grep(api.WorkspaceGrepParams{Query: "ROUND(", MatchCase: true}); len(g.Hits) != 0 {
		t.Fatalf("grep with case: %+v", g)
	}
	if g := grep(api.WorkspaceGrepParams{Query: `^writ+en [0-9]`, Regex: true, ChangedOnly: true}); len(g.Hits) != 1 || g.Hits[0].Line != 4 {
		t.Fatalf("grep regex: %+v", g)
	}
	if err := e.call(api.MWorkspaceGrep, api.WorkspaceGrepParams{Workspace: "web/feat", Query: "(", Regex: true}, nil); err == nil {
		t.Fatal("a broken regex gave no error")
	}

	// An ignored folder: one row with a count, its contents on request.
	os.WriteFile(filepath.Join(root, ".gitignore"), []byte("build/\n"), 0o644)
	for _, n := range []string{"a.js", "b.js", "c.js"} {
		os.MkdirAll(filepath.Join(root, "build", "x"), 0o755)
		os.WriteFile(filepath.Join(root, "build", "x", n), []byte(n), 0o644)
	}
	e.must(api.MWorkspaceFiles, api.WorkspaceFilesParams{Workspace: "web/feat", Ignored: true}, &top)
	i = slices.IndexFunc(top.Entries, func(x workspace.FileEntry) bool { return x.Name == "build" })
	if i < 0 || !top.Entries[i].Ignored || top.Entries[i].Count != 3 {
		t.Fatalf("ignored folder: %+v", top.Entries)
	}
	var in api.WorkspaceFilesResult
	if e.must(api.MWorkspaceFiles, api.WorkspaceFilesParams{Workspace: "web/feat", Dir: "build", Ignored: true}, &in); len(in.Entries) != 1 || in.Entries[0].Path != "build/x" {
		t.Fatalf("inside the ignored folder: %+v", in)
	}
}

// TestWorkspaceDiffOptions: workspace.diff's path keeps every repo diffed
// to that file (an absolute one picks its repo), ignore_whitespace hides
// whitespace-only lines from the patch, and paths that leave a repo or a
// negative context are refused.
func TestWorkspaceDiffOptions(t *testing.T) {
	e := newEnv(t)
	repos := t.TempDir()
	gitRepo(t, filepath.Join(repos, "site"))
	gitRepo(t, filepath.Join(repos, "api"))
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "site"
path = %q
[[project.web.repo]]
name = "api"
path = %q
`, fakeBin, filepath.Join(repos, "site"), filepath.Join(repos, "api")))
	e.startDaemon()
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &w)
	for _, r := range w.Repos {
		os.WriteFile(filepath.Join(r.Path, "loose.txt"), []byte("loose\n"), 0o644)
	}
	var site store.WorkspaceRepo
	for _, r := range w.Repos {
		if strings.HasSuffix(r.RepoID, "site") {
			site = r
		}
	}
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", site.Path, "-c", "user.email=t@t", "-c", "user.name=t"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	os.WriteFile(filepath.Join(site.Path, "index.html"), []byte("one\ntwo\n"), 0o644)
	git("add", "index.html")
	git("commit", "-qm", "page")
	os.WriteFile(filepath.Join(site.Path, "index.html"), []byte("one  \ntwo\nthree\n"), 0o644)

	var diffs []workspace.RepoDiff
	e.must(api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: "web/feat", Patch: true, Path: "index.html"}, &diffs)
	if len(diffs) != 2 {
		t.Fatalf("relative path, both repos: %+v", diffs)
	}
	for _, d := range diffs {
		want := []string(nil)
		if d.Repo == site.RepoID {
			want = []string{"index.html"}
		}
		if !slices.Equal(d.Files, want) || strings.Contains(d.Patch, "loose") {
			t.Fatalf("path index.html in %s: %+v", d.Repo, d)
		}
	}
	e.must(api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: "web/feat", Patch: true, IgnoreWhitespace: true, Context: 1, Path: filepath.Join(site.Path, "loose.txt")}, &diffs)
	if len(diffs) != 1 || diffs[0].Repo != site.RepoID || !slices.Equal(diffs[0].Files, []string{"loose.txt"}) || !strings.Contains(diffs[0].Patch, "+loose") {
		t.Fatalf("absolute path of an untracked file: %+v", diffs)
	}
	for _, ignore := range []bool{false, true} {
		e.must(api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: "web/feat", Scope: api.DiffUncommitted, Patch: true, IgnoreWhitespace: ignore, Repo: "site"}, &diffs)
		if len(diffs) != 1 || !strings.Contains(diffs[0].Patch, "+three") || strings.Contains(diffs[0].Patch, "+one") == ignore ||
			!slices.Contains(diffs[0].Files, "index.html") {
			t.Fatalf("ignore whitespace %v: %+v", ignore, diffs)
		}
	}
	var ae *api.Error
	for _, q := range []api.WorkspaceDiffParams{
		{Workspace: "web/feat", Path: "../site/index.html"},
		{Workspace: "web/feat", Path: "a/../../x"},
		{Workspace: "web/feat", Path: filepath.Join(repos, "site", "index.html")}, // the project folder, not the worktree
		{Workspace: "web/feat", Path: filepath.Join(site.Path, "index.html"), Repo: "api"},
		{Workspace: "web/feat", Context: -1},
	} {
		if err := e.call(api.MWorkspaceDiff, q, nil); !errors.As(err, &ae) || ae.Code != acp.CodeInvalidParams {
			t.Errorf("%+v: %v, want invalid params", q, err)
		}
	}
}

// TestWorkspaceCommits: workspace.commits lists each git repo's own
// commits since its base, newest first, with their files (repo: only that
// one); workspace.diff scope commit gives one commit's patch in the shape
// of every other scope, a root commit against nothing, and refuses ids it
// cannot find or that are none.
func TestWorkspaceCommits(t *testing.T) {
	e := newEnv(t)
	repos := t.TempDir()
	gitRepo(t, filepath.Join(repos, "site"))
	gitRepo(t, filepath.Join(repos, "api"))
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "site"
path = %q
[[project.web.repo]]
name = "api"
path = %q
`, fakeBin, filepath.Join(repos, "site"), filepath.Join(repos, "api")))
	e.startDaemon()
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &w)
	var site store.WorkspaceRepo
	for _, r := range w.Repos {
		if strings.HasSuffix(r.RepoID, "site") {
			site = r
		}
	}
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", site.Path, "-c", "user.email=t@t", "-c", "user.name=t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	os.WriteFile(filepath.Join(site.Path, "index.html"), []byte("first\n"), 0o644)
	git("add", "index.html")
	git("commit", "-qm", "add the page")
	os.WriteFile(filepath.Join(site.Path, "index.html"), []byte("first\nsecond\n"), 0o644)
	git("commit", "-qam", "extend the page")
	os.WriteFile(filepath.Join(site.Path, "index.html"), []byte("uncommitted\n"), 0o644)

	var res api.WorkspaceCommitsResult
	e.must(api.MWorkspaceCommits, api.WorkspaceCommitsParams{Workspace: "web/feat"}, &res)
	if len(res) != 2 {
		t.Fatalf("commits: %+v", res)
	}
	var got workspace.RepoCommits
	for _, rc := range res {
		if rc.Repo == site.RepoID {
			got = rc
		} else if len(rc.Commits) != 0 || rc.Error != "" {
			t.Errorf("a repo without commits: %+v", rc)
		}
	}
	if got.Branch != site.Branch || got.Base != "main" || got.Truncated || len(got.Commits) != 2 ||
		got.Commits[0].Subject != "extend the page" || got.Commits[1].Subject != "add the page" {
		t.Fatalf("site commits: %+v", got)
	}
	if f := got.Commits[0].Files; len(f) != 1 || f[0].Path != "index.html" || f[0].Added != 1 || f[0].Deleted != 0 || f[0].Status != "M" {
		t.Fatalf("files of the newest commit: %+v", f)
	}
	e.must(api.MWorkspaceCommits, api.WorkspaceCommitsParams{Workspace: "web/feat", Repo: "api"}, &res)
	if len(res) != 1 || res[0].Repo == site.RepoID {
		t.Fatalf("commits of one repo: %+v", res)
	}
	if err := e.call(api.MWorkspaceCommits, api.WorkspaceCommitsParams{Workspace: "web/feat", Repo: "nope"}, nil); err == nil {
		t.Fatal("commits of an unknown repo")
	}

	// One commit's patch, without the uncommitted change on top.
	var diffs []workspace.RepoDiff
	e.must(api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: "web/feat", Scope: api.DiffCommit, Commit: got.Commits[0].SHA[:10], Patch: true}, &diffs)
	if len(diffs) != 1 || diffs[0].Repo != site.RepoID || diffs[0].MergeBase != got.Commits[1].SHA ||
		len(diffs[0].Numstat) != 1 || diffs[0].Numstat[0].Added != 1 || diffs[0].Numstat[0].Uncommitted ||
		!strings.Contains(diffs[0].Patch, "+second") || strings.Contains(diffs[0].Patch, "uncommitted") || len(diffs[0].Untracked) != 0 {
		t.Fatalf("diff of a commit: %+v", diffs)
	}
	// What the branch committed: both commits against the base, without
	// the uncommitted change or an untracked file; the repo without
	// commits of its own has none. Provenance is taken (no snapshots here).
	os.WriteFile(filepath.Join(site.Path, "loose.txt"), []byte("loose\n"), 0o644)
	var committed []workspace.RepoDiff
	e.must(api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: "web/feat", Scope: api.DiffCommits, Patch: true, Provenance: true}, &committed)
	if len(committed) != 2 {
		t.Fatalf("commits diff: %+v", committed)
	}
	for _, d := range committed {
		if d.Repo != site.RepoID {
			if len(d.Files) != 0 || d.Error != "" {
				t.Fatalf("commits diff of a repo without commits: %+v", d)
			}
			continue
		}
		if d.MergeBase != git("merge-base", "HEAD", "main") || !slices.Equal(d.Files, []string{"index.html"}) || len(d.Untracked) != 0 ||
			d.Numstat[0].Added != 2 || d.Numstat[0].Uncommitted || !strings.Contains(d.Patch, "+second") || strings.Contains(d.Patch, "uncommitted") ||
			len(d.Hunks) != 1 || d.Hunks[0].NewLines != 2 {
			t.Fatalf("commits diff of site: %+v", d)
		}
	}
	os.Remove(filepath.Join(site.Path, "loose.txt"))
	// The root commit: the test repos begin with the same empty commit, so
	// both repos have it, each diffed against nothing.
	root := git("rev-list", "--max-parents=0", "HEAD")
	var rootDiffs []workspace.RepoDiff
	e.must(api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: "web/feat", Scope: api.DiffCommit, Commit: root, Patch: true}, &rootDiffs)
	if len(rootDiffs) != 2 || len(rootDiffs[0].Files)+len(rootDiffs[1].Files) != 0 || rootDiffs[0].Error+rootDiffs[1].Error != "" {
		t.Fatalf("diff of the root commit: %+v", rootDiffs)
	}
	// A repo that does not have the commit.
	var ae *api.Error
	if err := e.call(api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: "web/feat", Scope: api.DiffCommit, Commit: got.Commits[0].SHA, Repo: "api"}, nil); !errors.As(err, &ae) || ae.Code != api.CodeNotFound {
		t.Fatalf("a commit the repo does not have: %v", err)
	}
	if err := e.call(api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: "web/feat", Scope: api.DiffCommit, Commit: "--all"}, nil); !errors.As(err, &ae) || ae.Code != acp.CodeInvalidParams {
		t.Fatalf("no commit id: %v", err)
	}
}

// TestTerminalOffsetsAndSizes: output chunks carry byte offsets that
// follow each other, a view reattaches from where it was, and the PTY
// takes the smallest size of the connections attached to it.
func TestTerminalOffsetsAndSizes(t *testing.T) {
	e := factsEnv(t)
	var term terminal.Info
	e.must(api.MTerminalOpen, api.TerminalOpenParams{Workspace: "web", Rows: 40, Cols: 120}, &term)
	dial := func() *api.Client {
		c, err := api.Dial(e.layout.APISocket())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	ctx := context.Background()
	a, b := dial(), dial()
	var att api.TerminalAttachResult
	if err := a.Call(ctx, api.MTerminalAttach, api.TerminalAttachParams{ID: term.ID}, &att); err != nil {
		t.Fatal(err)
	}
	if att.NextOffset != att.Offset+int64(len(att.Snapshot)) || att.StartedAt == 0 {
		t.Fatalf("attach: %+v", att)
	}
	at := att.NextOffset
	var out strings.Builder
	// read follows a's output until it contains want, checking that each
	// chunk starts where the last one ended.
	read := func(want string) {
		t.Helper()
		deadline := time.After(10 * time.Second)
		for !strings.Contains(out.String(), want) {
			select {
			case m := <-a.Notifications:
				if m.Method != api.NTerminalOutput {
					continue
				}
				var o api.TerminalOutput
				json.Unmarshal(m.Params, &o)
				if o.Offset != at {
					t.Fatalf("chunk at %d, want %d", o.Offset, at)
				}
				at += int64(len(o.Data))
				out.Write(o.Data)
			case <-deadline:
				t.Fatalf("waiting for %q in %q", want, out.String())
			}
		}
	}
	resize := func(c *api.Client, rows, cols uint16) api.TerminalResizeResult {
		t.Helper()
		var r api.TerminalResizeResult
		if err := c.Call(ctx, api.MTerminalResize, api.TerminalResizeParams{ID: term.ID, Rows: rows, Cols: cols}, &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	write := func(s string) { e.must(api.MTerminalWrite, api.TerminalWriteParams{ID: term.ID, Data: []byte(s)}, nil) }

	if r := resize(a, 30, 100); r != (api.TerminalResizeResult{Rows: 30, Cols: 100}) {
		t.Fatalf("resize a: %+v", r)
	}
	if err := b.Call(ctx, api.MTerminalAttach, api.TerminalAttachParams{ID: term.ID}, nil); err != nil {
		t.Fatal(err)
	}
	if r := resize(b, 20, 120); r != (api.TerminalResizeResult{Rows: 20, Cols: 100}) {
		t.Fatalf("resize b: %+v", r)
	}
	write("stty size; echo m''ark1\n")
	read("mark1")
	if !strings.Contains(out.String(), "20 100") {
		t.Fatalf("size with two views: %q", out.String())
	}
	// b goes: a's size again.
	if err := b.Call(ctx, api.MTerminalDetach, api.TerminalID{ID: term.ID}, nil); err != nil {
		t.Fatal(err)
	}
	e.eventually(5*time.Second, "a's size back", func() bool {
		write("stty size; echo m''ark2\n")
		read("mark2")
		ok := strings.Contains(out.String()[strings.LastIndex(out.String(), "stty size"):], "30 100")
		out.Reset()
		return ok
	})

	// Reattach from where a was: only what came since.
	if err := a.Call(ctx, api.MTerminalDetach, api.TerminalID{ID: term.ID}, nil); err != nil {
		t.Fatal(err)
	}
	write("echo m''ark3\n")
	e.eventually(5*time.Second, "mark3 in the buffer", func() bool {
		var r api.TerminalReadResult
		e.must(api.MTerminalRead, api.TerminalID{ID: term.ID}, &r)
		return strings.Contains(string(r.Output), "mark3")
	})
	c := dial()
	var again api.TerminalAttachResult
	if err := c.Call(ctx, api.MTerminalAttach, api.TerminalAttachParams{ID: term.ID, Offset: at}, &again); err != nil {
		t.Fatal(err)
	}
	if again.Offset != at || !strings.Contains(string(again.Snapshot), "mark3") || strings.Contains(string(again.Snapshot), "mark2") {
		t.Fatalf("reattach from %d: %+v %q", at, again, again.Snapshot)
	}
}
