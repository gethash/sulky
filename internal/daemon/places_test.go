package daemon_test

import (
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/forge/forgetest"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/terminal"
	"github.com/gethash/sulky/internal/testenv"
	"github.com/gethash/sulky/internal/workspace"
)

// TestWorkspacePlaces covers workspace placement and naming: a name
// from the first prompt, the agent's title and the person's, an existing
// branch (checked out elsewhere: said, refused; archive never deletes
// it), project.branches, two direct workspaces at once in the project
// folder (shared, no files rewind), commit and pull request there, and
// the list of a workspace's runs.
func TestWorkspacePlaces(t *testing.T) {
	e := newEnv(t)
	gh := forgetest.New()
	srv := httptest.NewServer(gh)
	defer srv.Close()
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "site")
	gitRepo(t, repo)
	git := func(dir string, args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@t", "-c", "user.name=t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return string(out)
	}
	bare := filepath.Join(tmp, "site.git")
	git(tmp, "init", "-q", "--bare", bare)
	git(repo, "remote", "add", "origin", "https://gh.test/acme/site.git")
	git(repo, "remote", "set-url", "--push", "origin", bare)
	gh.SetBare("site", bare)
	git(repo, "branch", "feature/x")
	os.WriteFile(filepath.Join(e.layout.Home, "keys.json"), []byte(`{"forge:github":"gh-test-token"}`), 0o600)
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
harness = "claude"
setup   = "true"
[[project.web.repo]]
name = "site"
path = %q
`, from, to, srv.URL, fakeBin, repo))
	e.startDaemon()

	// A name from the prompt; the prompt starts the first session once
	// the setup ran.
	var pre, w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Prompt: "Fix the header, please", DryRun: true}, &pre)
	if pre.Name != "fix-the-header-please" || pre.ID != "" {
		t.Fatalf("dry run name: %+v", pre)
	}
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Prompt: "Fix the header, please"}, &w)
	if w.Name != "fix-the-header-please" || w.Kind != store.KindWorktree || !w.Repos[0].CreatedBranch {
		t.Fatalf("created: %+v", w)
	}
	e.waitSession("web/fix-the-header-please")
	e.waitSummary("web/fix-the-header-please", "echo: Fix the header, please")
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Prompt: "fix the header", DryRun: true}, &pre)
	if pre.Name != "fix-the-header" {
		t.Fatalf("second name: %s", pre.Name)
	}
	// Nothing typed takes a word (TestWorkspaceCreateNothingTyped).
	var nothing store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", DryRun: true}, &nothing)
	if nothing.Name != "linden" {
		t.Fatalf("a workspace without name and prompt takes a word: %s", nothing.Name)
	}

	// The title follows the agent until the person sets one.
	ref := "web/fix-the-header-please"
	title := func() store.Workspace { return e.workspace("web/fix-the-header-please") }
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: ref}, Text: "TITLE:Headerfix"}, nil)
	e.eventually(10*time.Second, "the agent's title", func() bool { return title().Title == "Headerfix" })
	var renamed store.Workspace
	e.must(api.MWorkspaceRename, api.WorkspaceRenameParams{Workspace: ref, Title: "My header"}, &renamed)
	if renamed.Title != "My header" || !renamed.TitleByPerson {
		t.Fatalf("renamed: %+v", renamed)
	}
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: ref}, Text: "TITLE:Other"}, nil)
	e.waitSummary(ref, "titled Other")
	if w := title(); w.Title != "My header" {
		t.Fatalf("the agent took the person's title: %q", w.Title)
	}
	if err := e.call(api.MWorkspaceRename, api.WorkspaceRenameParams{Workspace: ref, Title: "two\nlines"}, nil); err == nil {
		t.Fatal("a title of two lines")
	}
	var back store.Workspace
	e.must(api.MWorkspaceRename, api.WorkspaceRenameParams{Workspace: ref, Title: ""}, &back)
	if back.Title != "Other" || back.TitleByPerson {
		t.Fatalf("back to the agent's title: %+v", back)
	}

	// An existing branch: a worktree on it; the dry run says where it is
	// checked out once it is.
	var br store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "x", Place: api.PlaceBranch, Branch: "feature/x"}, &br)
	if br.Repos[0].Branch != "feature/x" || br.Repos[0].CreatedBranch {
		t.Fatalf("on a branch: %+v", br.Repos[0])
	}
	e.waitWS("web/x", store.WSReady)
	e.must(api.MWorkspaceRename, api.WorkspaceRenameParams{Workspace: "web/x", Title: "Feature X"}, nil)
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "y", Place: api.PlaceBranch, Branch: "feature/x", DryRun: true}, &pre)
	if h := pre.Repos[0].CheckedOut; h == nil || h.WorkspaceID != br.ID || h.Title != "Feature X" {
		t.Fatalf("checked out in: %+v", pre.Repos[0].CheckedOut)
	}
	if err := e.call(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "y", Place: api.PlaceBranch, Branch: "feature/x"}, nil); err == nil {
		t.Fatal("a branch checked out elsewhere")
	}
	var branches api.ProjectBranchesResult
	e.must(api.MProjectBranches, api.ProjectBranchesParams{Project: "web"}, &branches)
	byName := map[string]workspace.Branch{}
	for _, b := range branches.Repos[0].Branches {
		byName[b.Name] = b
	}
	if b := byName["feature/x"]; b.CheckedOut == nil || b.CheckedOut.Workspace != "web/x" || b.CommittedAt == 0 {
		t.Fatalf("branches: %+v", branches)
	}
	if b := byName["main"]; !b.Default || b.CheckedOut == nil || !b.CheckedOut.Main {
		t.Fatalf("the default branch: %+v", b)
	}

	// Archive keeps a branch sulky did not create, even forced.
	var checks api.WorkspaceArchiveCheckResult
	e.must(api.MWorkspaceArchiveCheck, api.WorkspaceArchiveParams{Workspace: "web/x", DeleteBranch: true}, &checks)
	if !slices.ContainsFunc(checks.Checks, func(c workspace.ArchiveCheck) bool { return c.Kind == "branch_kept" && c.OK }) {
		t.Fatalf("archive checks: %+v", checks)
	}
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/x", DeleteBranch: true, Force: true}, nil)
	if exec.Command("git", "-C", repo, "rev-parse", "--verify", "--quiet", "refs/heads/feature/x").Run() != nil {
		t.Fatal("archive deleted the person's branch")
	}

	// Two direct workspaces in the project folder at once: no setup,
	// ports of their own, each sees the other.
	var d1, d2 store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "d1", Place: api.PlaceDirect, Prompt: "hello one"}, &d1)
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "d2", Place: api.PlaceDirect, Prompt: "hello two"}, &d2)
	if d1.Kind != store.KindDirect || d1.Path != repo || d1.State != store.WSReady || d1.PortBase == 0 || d1.PortBase == d2.PortBase {
		t.Fatalf("direct: %+v %+v", d1, d2)
	}
	e.waitSession("web/d1")
	e.waitSession("web/d2")
	e.waitSummary("web/d1", "echo: hello one")
	e.waitSummary("web/d2", "echo: hello two")
	if s := e.session("web/d1"); fmt.Sprint(s.SharedWith) != "[web/d2]" {
		t.Fatalf("shared with: %v", s.SharedWith)
	}
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/d1"}, Text: "WRITE:shared.txt"}, nil)
	e.waitSummary("web/d1", "wrote shared.txt")
	var hist api.SessionContextHistoryResult
	e.eventually(10*time.Second, "a shared turn", func() bool {
		e.must(api.MSessionContextHistory, api.Target{Workspace: "web/d1"}, &hist)
		return len(hist.Turns) == 2 && hist.Turns[1].Shared
	})
	err := e.call(api.MSessionFork, api.SessionForkParams{Target: api.Target{Workspace: "web/d1"}, AfterTurn: hist.Turns[0].Seq, Files: true, Confirm: true}, nil)
	if err == nil || !strings.Contains(err.Error(), "web/d2") {
		t.Fatalf("files rewind in a shared folder: %v", err)
	}

	// Commit and pull request in a direct workspace: on the folder's
	// branch, with the trailer; never from the default branch.
	if err := e.call(api.MWorkspacePR, api.WorkspacePRParams{Workspace: "web/d1"}, nil); err == nil || !strings.Contains(err.Error(), "default branch") {
		t.Fatalf("a pull request from the default branch: %v", err)
	}
	git(repo, "checkout", "-q", "-b", "topic")
	var cr api.WorkspaceCommitResult
	e.must(api.MWorkspaceCommit, api.WorkspaceCommitParams{Workspace: "web/d1", Message: "Shared change"}, &cr)
	if len(cr.Commits) != 1 || cr.Commits[0].Commit == "" {
		t.Fatalf("commit in direct: %+v", cr)
	}
	if m := git(repo, "log", "-1", "--format=%B"); !strings.Contains(m, "Shared change\n\nAssisted-by: Claude Fake A") {
		t.Fatalf("commit message: %q", m)
	}
	if w := e.workspace("web/d1"); w.Repos[0].Branch != "topic" {
		t.Fatalf("live branch: %+v", w.Repos[0])
	}
	var pr api.WorkspacePRResult
	e.must(api.MWorkspacePR, api.WorkspacePRParams{Workspace: "web/d1", Title: "Topic"}, &pr)
	if p := gh.Pulls("site"); len(pr.PRs) != 1 || len(p) != 1 || p[0]["head"].(map[string]any)["ref"] != "topic" || p[0]["base"] != "main" {
		t.Fatalf("pull request from direct: %+v %v", pr, p)
	}
	// The agent's tools are there too.
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/d2"}, Text: "MCP"}, nil)
	e.waitSummary("web/d2", "mcp=sulky")

	// The runs of a workspace, newest first.
	e.must(api.MSessionStop, api.Target{Workspace: "web/d2"}, nil)
	e.waitEnded("web/d2")
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/d2", Prompt: "again"}, nil)
	e.waitSummary("web/d2", "echo: again")
	var runs api.WorkspaceSessionsResult
	e.must(api.MWorkspaceSessions, api.WorkspaceSessionsParams{Workspace: "web/d2"}, &runs)
	if len(runs.Sessions) != 2 || runs.Sessions[0].EndedAt != 0 || runs.Sessions[1].EndedAt == 0 || runs.Sessions[0].Harness != "claude" {
		t.Fatalf("runs: %+v", runs)
	}
	e.must(api.MWorkspaceSessions, api.WorkspaceSessionsParams{Workspace: "web/d2", Limit: 1}, &runs)
	if len(runs.Sessions) != 1 || !runs.More {
		t.Fatalf("a page of runs: %+v", runs)
	}
	var older api.WorkspaceSessionsResult
	e.must(api.MWorkspaceSessions, api.WorkspaceSessionsParams{Workspace: "web/d2", Before: runs.Sessions[0].CreatedAt}, &older)
	if len(older.Sessions) != 1 || older.More || older.Sessions[0].EndedAt == 0 {
		t.Fatalf("the page before: %+v", older)
	}
	// An earlier run is not brought back behind a newer one, even ended:
	// the runs keep the order they were created in.
	e.must(api.MSessionStop, api.Target{Workspace: "web/d2"}, nil)
	e.waitEnded("web/d2")
	if err := e.call(api.MSessionReclaim, api.Target{Session: older.Sessions[0].ID}, nil); err == nil || !strings.Contains(err.Error(), "earlier run") {
		t.Fatalf("reclaim of an earlier run: %v", err)
	}
	e.waitState("web/d1", attention.AwaitingInput)
}

// A terminal's title survives a daemon restart.
func TestTerminalRename(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "app")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.p]
harness = "fake"
[[project.p.repo]]
name = "app"
path = %q
`, fakeBin, repo))
	e.startDaemon()
	var ti terminal.Info
	e.must(api.MTerminalOpen, api.TerminalOpenParams{Workspace: "p", Name: "dev"}, &ti)
	e.must(api.MTerminalRename, api.TerminalRenameParams{ID: ti.ID, Title: "Dev server"}, &ti)
	if ti.Title != "Dev server" {
		t.Fatalf("renamed: %+v", ti)
	}
	if err := e.call(api.MTerminalRename, api.TerminalRenameParams{ID: "nope:x", Title: "x"}, nil); err == nil {
		t.Fatal("rename of a terminal that does not exist")
	}
	e.stopDaemon()
	e.startDaemon()
	var list []terminal.Info
	e.must(api.MTerminalList, api.WorkspaceRef{Workspace: "p"}, &list)
	if len(list) != 1 || list[0].Title != "Dev server" || !list[0].Running {
		t.Fatalf("after a restart: %+v", list)
	}
	if r := e.statusRow("p/main"); len(r.Terminals) != 1 || r.Terminals[0].Title != "Dev server" {
		t.Fatalf("status: %+v", r.Terminals)
	}
	var cleared terminal.Info
	e.must(api.MTerminalRename, api.TerminalRenameParams{ID: ti.ID, Title: ""}, &cleared)
	if cleared.ID != ti.ID || cleared.Title != "" {
		t.Fatalf("title removed: %+v", cleared)
	}
}

// A project without git: every workspace works in its folder, the files
// come from the folder, and there is nothing to commit.
func TestWorkspaceWithoutGit(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(t.TempDir(), "notes")
	os.MkdirAll(filepath.Join(dir, "drafts"), 0o755)
	os.WriteFile(filepath.Join(dir, "todo.md"), []byte("- one\n"), 0o644)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.n]
harness   = "fake"
setup     = "exit 1"
branching = "pick"
[[project.n.repo]]
name = "notes"
path = %q
`, fakeBin, dir))
	e.startDaemon()
	var pc api.ProjectConfig
	e.must(api.MProjectConfig, api.ProjectRef{Project: "n"}, &pc)
	if !pc.NoGit || pc.Branching != "pick" {
		t.Fatalf("project config: %+v", pc)
	}
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "n", Prompt: "Sort the notes"}, &w)
	if w.Kind != store.KindDirect || w.Path != dir || w.Name != "sort-the-notes" {
		t.Fatalf("workspace without git: %+v", w)
	}
	e.waitSession("n/sort-the-notes")
	e.waitSummary("n/sort-the-notes", "echo: Sort the notes")
	var files api.WorkspaceFilesResult
	e.must(api.MWorkspaceFiles, api.WorkspaceFilesParams{Workspace: "n/sort-the-notes"}, &files)
	if len(files.Entries) != 2 || files.Entries[0].Name != "drafts" || files.Entries[1].Name != "todo.md" {
		t.Fatalf("files: %+v", files)
	}
	if err := e.call(api.MWorkspaceCommit, api.WorkspaceCommitParams{Workspace: "n/sort-the-notes", Message: "x"}, nil); err == nil || !strings.Contains(err.Error(), "no git repo") {
		t.Fatalf("commit without git: %v", err)
	}
	// sulky's MCP server comes without its git tools (--no-git: pr_status
	// fails in the server, not in the daemon), with read_terminal and the
	// orchestration tools.
	for _, c := range []struct{ text, want string }{
		{"MCP", "mcp=sulky"},
		{"MCPCALL:sulky.read_terminal {}", "mcp ok: "},
		{"MCPCALL:sulky.harnesses {}", "mcp ok: "},
		{"MCPCALL:sulky.pr_status {}", "mcp error: this workspace has no git repo"},
	} {
		e.prompt("n/sort-the-notes", c.text, "")
		if got := answerOf(e, "n/sort-the-notes"); !strings.HasPrefix(got, c.want) {
			t.Fatalf("%s: %q, want %q", c.text, got, c.want)
		}
	}
	var br api.ProjectBranchesResult
	e.must(api.MProjectBranches, api.ProjectBranchesParams{Project: "n"}, &br)
	if len(br.Repos) != 0 {
		t.Fatalf("branches without git: %+v", br)
	}
	if s := e.session("n/sort-the-notes"); s.SharedWith != nil {
		t.Fatalf("shared with nobody yet: %v", s.SharedWith)
	}
}

// A folder that becomes a git repo while the daemon runs (`git init` and a
// commit) gets worktree workspaces at the next create, without a reload;
// the project's config no longer says "no git" from then on.
func TestFolderBecomesGit(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(t.TempDir(), "notes")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "todo.md"), []byte("- one\n"), 0o644)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.n]
harness = "fake"
[[project.n.repo]]
name = "notes"
path = %q
`, fakeBin, dir))
	e.startDaemon()
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "n", Name: "before"}, &w)
	if w.Kind != store.KindDirect {
		t.Fatalf("a folder without git: %+v", w)
	}
	gitRepo(t, dir)
	// A preview sees it as well as a create.
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "n", Name: "after", DryRun: true}, &w)
	if w.Kind != store.KindWorktree || len(w.Repos) != 1 || !w.Repos[0].IsWorktree || w.Repos[0].Base != "main" {
		t.Fatalf("preview after git init: %+v", w)
	}
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "n", Name: "after"}, &w)
	if w.Kind != store.KindWorktree || len(w.Repos) != 1 || !w.Repos[0].IsWorktree || w.Repos[0].Branch == "" {
		t.Fatalf("workspace after git init: %+v", w)
	}
	if _, err := os.Stat(filepath.Join(w.Repos[0].Path, "todo.md")); err == nil {
		t.Fatal("the worktree has an uncommitted file of the folder")
	}
	var pc api.ProjectConfig
	e.must(api.MProjectConfig, api.ProjectRef{Project: "n"}, &pc)
	if pc.NoGit {
		t.Fatalf("project config after git init: %+v", pc)
	}
}

// branching in project.add, project.update and project.config, and what
// workspace.create makes of it.
func TestBranchingSetting(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "app")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.p]
harness = "fake"
[[project.p.repo]]
name = "app"
path = %q
`, fakeBin, repo))
	e.startDaemon()
	var pc api.ProjectConfig
	e.must(api.MProjectConfig, api.ProjectRef{Project: "p"}, &pc)
	if pc.Branching != "new" || pc.NoGit || !pc.CommitTrailer {
		t.Fatalf("defaults: %+v", pc)
	}
	for m, p := range map[string]any{
		api.MProjectBranches:   api.ProjectBranchesParams{Project: "nope"},
		api.MWorkspaceRename:   api.WorkspaceRenameParams{Workspace: "p/nope", Title: "x"},
		api.MWorkspaceSessions: api.WorkspaceSessionsParams{Workspace: "p/nope"},
	} {
		if err := e.call(m, p, nil); err == nil || !strings.Contains(err.Error(), "nope") {
			t.Fatalf("%s of something unknown: %v", m, err)
		}
	}
	pick, bad, direct := "pick", "sideways", "direct"
	if err := e.call(api.MProjectUpdate, api.ProjectUpdateParams{Project: "p", Branching: &bad}, nil); err == nil {
		t.Fatal("an unknown branching")
	}
	e.must(api.MProjectUpdate, api.ProjectUpdateParams{Project: "p", Branching: &pick}, &pc)
	if pc.Branching != "pick" {
		t.Fatalf("updated: %+v", pc)
	}
	if b, _ := os.ReadFile(filepath.Join(e.layout.Home, "config.toml")); !strings.Contains(string(b), "branching = 'pick'") {
		t.Fatalf("config.toml:\n%s", b)
	}
	if err := e.call(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "p", Name: "a"}, nil); err == nil || !strings.Contains(err.Error(), "branch") {
		t.Fatalf("pick without a branch: %v", err)
	}
	e.must(api.MProjectUpdate, api.ProjectUpdateParams{Project: "p", Branching: &direct}, &pc)
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "p", Name: "a"}, &w)
	if w.Kind != store.KindDirect {
		t.Fatalf("the project's branching: %+v", w)
	}
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "p", Name: "b", Place: api.PlaceNew}, &w)
	if w.Kind != store.KindWorktree {
		t.Fatalf("an explicit place: %+v", w)
	}

	other := filepath.Join(t.TempDir(), "other")
	gitRepo(t, other)
	off := false
	e.must(api.MProjectAdd, api.ProjectAddParams{ID: "q", Harness: "fake", Branching: "direct", CommitTrailer: &off, Repos: []api.ProjectRepo{{Name: "o", Path: other}}}, nil)
	e.must(api.MProjectConfig, api.ProjectRef{Project: "q"}, &pc)
	if pc.Branching != "direct" || pc.CommitTrailer {
		t.Fatalf("added: %+v", pc)
	}
	if err := e.call(api.MProjectAdd, api.ProjectAddParams{ID: "r", Harness: "fake", Branching: "sideways", Repos: []api.ProjectRepo{{Name: "o", Path: other}}}, nil); err == nil {
		t.Fatal("project.add with an unknown branching")
	}
}

// waitSession waits until a workspace has a session: one started from
// workspace.create's prompt starts in the background.
func (e *env) waitSession(ref string) {
	e.t.Helper()
	e.eventually(10*time.Second, "a session in "+ref, func() bool {
		return e.call(api.MSessionGet, api.Target{Workspace: ref}, nil) == nil
	})
}
