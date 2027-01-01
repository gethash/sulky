package daemon_test

import (
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/forge/forgetest"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// TestForgeWorkflow covers commit with Assisted-by trailer (never
// copy_files), push without force, pull request on a (fake) GitHub, conflict
// warning between workspaces, prune of merged workspaces.
func TestForgeWorkflow(t *testing.T) {
	e := newEnv(t)
	home := e.layout.Home
	gh := forgetest.New()
	srv := httptest.NewServer(gh)
	defer srv.Close()

	tmp := t.TempDir()
	site := filepath.Join(tmp, "site")
	gitRepo(t, site)
	git := func(dir string, args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@t", "-c", "user.name=t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return string(out)
	}
	os.WriteFile(filepath.Join(site, "index.html"), []byte("v1\n"), 0o644)
	os.WriteFile(filepath.Join(site, "notes.txt"), []byte("1\n2\n3\n4\n5\n6\n"), 0o644)
	git(site, "add", ".")
	git(site, "commit", "-qm", "index")
	bare := filepath.Join(tmp, "origin.git")
	gh.SetBare("site", bare)
	git(tmp, "init", "-q", "--bare", bare)
	git(site, "remote", "add", "origin", "https://gh.test/acme/site.git")
	git(site, "remote", "set-url", "--push", "origin", bare)
	os.WriteFile(filepath.Join(site, ".env"), []byte("SECRET=1\n"), 0o600) // not ignored on purpose

	keyfile := filepath.Join(home, "keys.json")
	os.WriteFile(keyfile, []byte(`{"forge:github":"gh-test-token"}`), 0o600)
	cfg := fmt.Sprintf(`
[daemon]
conflict_check = "200ms"

[notify]
macos = false

[forge.github]
api_url = %q
hosts   = ["gh.test"]

[harness.claude]
command = [%q]
auth    = "provider"

[project.web]
harness    = "claude"
copy_files = [".env"]
[[project.web.repo]]
name = "site"
path = %q
`, srv.URL, fakeBin, site)
	e.writeConfig(cfg)
	e.extraEnv = []string{"SULKY_TEST_PR_CHECK=200ms"}
	e.startDaemon()

	var st api.ForgeStatusResult
	e.must(api.MForgeStatus, nil, &st)
	if st.User != "octo" || st.TokenSource != "keychain" {
		t.Fatalf("forge status %+v", st)
	}

	var a, b store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "a"}, &a)
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "b"}, &b)
	if r := e.workspace("web/a").Repos[0]; r.Forge != "github" || r.ForgeHost != "gh.test" {
		t.Fatalf("forge of a GitHub repo: %q %q", r.Forge, r.ForgeHost)
	}
	e.must(api.MForgeStatus, api.ForgeStatusParams{Project: "web"}, &st)
	if len(st.Forges) != 1 || st.Forges[0].Forge != "github" || st.User != "octo" {
		t.Fatalf("forge status of web: %+v", st)
	}
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/a", Prompt: "hello"}, nil)
	e.waitState("web/a", attention.AwaitingInput)
	if s := e.session("web/a"); s.Model != "a" || s.ModelName != "Fake A" {
		t.Fatalf("model captured: %q %q", s.Model, s.ModelName)
	}

	// --- conflict warning ---
	// index.html: the same line in both; notes.txt: different lines
	os.WriteFile(filepath.Join(a.Path, "index.html"), []byte("from a\n"), 0o644)
	os.WriteFile(filepath.Join(b.Path, "index.html"), []byte("from b\n"), 0o644)
	os.WriteFile(filepath.Join(a.Path, "notes.txt"), []byte("one\n2\n3\n4\n5\n6\n"), 0o644)
	os.WriteFile(filepath.Join(b.Path, "notes.txt"), []byte("1\n2\n3\n4\n5\nsix\n"), 0o644)
	deadline := time.Now().Add(10 * time.Second)
	var status api.StatusResult
	for time.Now().Before(deadline) {
		e.must(api.MStatus, nil, &status)
		if c := status.Conflicts["web/a"]; len(c) == 1 && len(c[0].Files) == 2 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if c := status.Conflicts["web/a"]; len(c) != 1 || c[0].With != "web/b" || strings.Join(c[0].Files, ",") != "index.html,notes.txt" ||
		strings.Join(c[0].SameLines, ",") != "index.html" || len(c[0].Ranges["index.html"]) != 1 {
		t.Fatalf("conflicts: %+v", status.Conflicts)
	}
	git(a.Path, "checkout", "--", "notes.txt")
	git(b.Path, "checkout", "--", "notes.txt")

	// --- commit: trailer, never .env; the main workspace on its default
	// branch: no push, no pull request ---
	var mp api.WorkspacePushResult
	e.must(api.MWorkspacePush, api.WorkspaceRef{Workspace: "web"}, &mp)
	if len(mp.Pushed) != 0 || len(mp.SkippedMessages) != 1 || mp.SkippedMessages[0].ID != "on_default_branch" {
		t.Fatalf("push of the main workspace on its default branch: %+v", mp)
	}
	if err := e.call(api.MWorkspacePR, api.WorkspacePRParams{Workspace: "web"}, nil); err == nil || !strings.Contains(err.Error(), "default branch main") {
		t.Fatalf("a pull request from the default branch: %v", err)
	}
	var cr api.WorkspaceCommitResult
	e.must(api.MWorkspaceCommit, api.WorkspaceCommitParams{Workspace: "web/a", Message: "Rework index"}, &cr)
	if len(cr.Commits) != 1 || cr.Commits[0].Commit == "" || strings.Join(cr.Commits[0].Files, ",") != "index.html" {
		t.Fatalf("commit: %+v", cr)
	}
	msg := git(a.Path, "log", "-1", "--format=%B")
	if !strings.Contains(msg, "Rework index\n\nAssisted-by: Claude Fake A") || strings.Contains(msg, "Co-Authored-By") {
		t.Fatalf("commit message %q", msg)
	}

	// --- pull request (push without force, find existing on rerun) ---
	var pr api.WorkspacePRResult
	e.must(api.MWorkspacePR, api.WorkspacePRParams{Workspace: "web/a"}, &pr)
	if len(pr.PRs) != 1 || !pr.PRs[0].Created || pr.PRs[0].Number != 1 {
		t.Fatalf("pr: %+v", pr)
	}
	if refs := git(bare, "for-each-ref", "--format=%(refname)"); strings.TrimSpace(refs) != "refs/heads/sulky/a" {
		t.Fatalf("pushed refs %q", refs)
	}
	created := gh.Pulls("site")[0]
	if created["title"] != "Rework index" || created["base"] != "main" || created["head"].(map[string]any)["ref"] != "sulky/a" || !strings.Contains(created["body"].(string), "- Rework index") {
		t.Fatalf("created PR %+v", created)
	}
	var again api.WorkspacePRResult
	e.must(api.MWorkspacePR, api.WorkspacePRParams{Workspace: "web/a"}, &again)
	if again.PRs[0].Created || again.PRs[0].Number != 1 || len(gh.Pulls("site")) != 1 {
		t.Fatalf("existing PR must be found: %+v", again)
	}
	if w := e.workspace("web/a"); w.Repos[0].PRNumber != 1 || w.Repos[0].PRState != "open" {
		t.Fatalf("PR not recorded: %+v", w.Repos[0])
	}

	// --- the pull request in the inbox: ready to merge while its checks
	// pass (or it has none) and it has no conflicts ---
	prEntry := func() *api.InboxEntry {
		for _, x := range e.inboxAll() {
			if x.Review != nil && x.Review.Kind == api.ReviewPRReady {
				return &x
			}
		}
		return nil
	}
	e.eventually(10*time.Second, "ready to merge without checks", func() bool { p := prEntry(); return p != nil && p.Review.Checks == "" })
	if p := prEntry(); p.Workspace != "web/a" || p.Review.PRNumber != 1 || p.Review.Repo != e.workspace("web/a").Repos[0].RepoID || p.ID == "" {
		t.Fatalf("ready entry: %+v", p)
	}
	gh.SetChecks("pending")
	e.eventually(10*time.Second, "checks running", func() bool { return prEntry() == nil && e.workspace("web/a").Repos[0].PRChecks == "pending" })
	sid := e.session("web/a").ID
	var held api.InboxResult
	e.must(api.MInboxSnooze, api.InboxSnoozeParams{Entry: "session:" + sid, Until: api.UntilChecks}, &held)
	if n := len(held.Entries); n == 0 || held.Entries[n-1].Snoozed == nil || held.Entries[n-1].Snoozed.UntilKind != api.UntilChecks {
		t.Fatalf("snoozed until checks: %+v", held.Entries)
	}
	gh.SetChecks("success")
	e.eventually(10*time.Second, "ready with checks passing", func() bool { p := prEntry(); return p != nil && p.Review.Checks == "success" })
	e.eventually(10*time.Second, "back when the checks finished", func() bool {
		for _, x := range e.inboxAll() {
			if x.ID == "session:"+sid {
				return x.Snoozed == nil
			}
		}
		return false
	})
	for _, x := range e.inbox() {
		if x.Review != nil && x.Review.Kind == api.ReviewPRReady {
			t.Fatalf("a ready pull request in the inbox of older clients: %+v", x)
		}
	}
	gh.SetDraft("site", 1, true)
	e.eventually(10*time.Second, "a draft is not ready", func() bool { return prEntry() == nil })
	gh.SetDraft("site", 1, false)
	e.eventually(10*time.Second, "ready again", func() bool { return prEntry() != nil })
	gh.SetUnmergeable(true)
	e.eventually(10*time.Second, "not ready with conflicts", func() bool { return prEntry() == nil })
	if err := e.call(api.MInboxSnooze, api.InboxSnoozeParams{Entry: "session:" + sid, Until: api.UntilChecks}, nil); err == nil {
		t.Fatal("snoozed until checks that do not run")
	}
	var dg api.DigestResult
	e.must(api.MDigest, api.DigestParams{}, &dg)
	if len(dg.Opened) != 1 || dg.Opened[0].Workspace != "web/a" || dg.Opened[0].Number != 1 || len(dg.Merged) != 0 {
		t.Fatalf("digest of pull requests: %+v", dg)
	}

	// --- prune: merged PR, but the session is still active ---
	gh.SetMerged(true)
	e.eventually(10*time.Second, "the merge in the digest", func() bool {
		var dg api.DigestResult
		e.must(api.MDigest, api.DigestParams{}, &dg)
		return len(dg.Merged) == 1 && dg.Merged[0].Number == 1
	})
	// The poll has seen the merge by now (its head is cached), so the
	// prune counts it without asking the forge again.
	var pres api.WorkspacePruneResult
	e.must(api.MWorkspacePrune, api.WorkspacePruneParams{}, &pres)
	if len(pres.Items) != 1 || pres.Items[0].Workspace != "web/a" || pres.Items[0].Reason != "pull request merged" || pres.Items[0].Keep != "session active" {
		t.Fatalf("prune dry run: %+v", pres)
	}
	landed := func() store.WorkspaceRepo {
		var wss []store.Workspace
		e.must(api.MWorkspaceList, api.WorkspaceListParams{Project: "web", Landed: true}, &wss)
		for _, w := range wss {
			if w.Name == "a" {
				return w.Repos[0]
			}
		}
		t.Fatal("web/a not listed")
		return store.WorkspaceRepo{}
	}
	if r := landed(); !r.Landed || r.LandedBy != "pr" || !r.OwnCommits {
		t.Fatalf("landed by the merged PR, with commits of its own: %+v", r)
	}
	// A fresh worktree's branch is its base: landed, but nothing of its own
	// landed (the app offers no clean-up for it).
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "fresh"}, nil)
	{
		var wss []store.Workspace
		e.must(api.MWorkspaceList, api.WorkspaceListParams{Project: "web", Landed: true}, &wss)
		var fresh *store.WorkspaceRepo
		for _, w := range wss {
			if w.Name == "fresh" {
				fresh = &w.Repos[0]
			}
		}
		if fresh == nil || !fresh.Landed || fresh.OwnCommits {
			t.Fatalf("a fresh worktree: landed without commits of its own: %+v", fresh)
		}
	}
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/fresh", DeleteBranch: true}, nil)
	// The archive dry run sees the merged PR as well; only the waiting
	// agent holds, and with stop it would be stopped.
	var ar api.WorkspaceArchiveCheckResult
	e.must(api.MWorkspaceArchiveCheck, api.WorkspaceArchiveParams{Workspace: "web/a", DeleteBranch: true}, &ar)
	if len(ar.Checks) != 2 || ar.Checks[0].Kind != "stop" || ar.Checks[0].OK || ar.Checks[1] != (workspace.ArchiveCheck{Repo: "web/site", OK: true}) {
		t.Fatalf("archive dry run: %+v", ar)
	}
	e.must(api.MWorkspaceArchiveCheck, api.WorkspaceArchiveParams{Workspace: "web/a", DeleteBranch: true, Stop: true}, &ar)
	if len(ar.Checks) != 2 || ar.Checks[0].Kind != "stop" || !ar.Checks[0].OK {
		t.Fatalf("archive dry run with stop: %+v", ar)
	}
	if _, err := os.Stat(a.Path); err != nil {
		t.Fatal("a dry run removed the worktree")
	}
	e.must(api.MSessionStop, api.Target{Workspace: "web/a"}, nil)
	e.waitState("web/a", attention.Stopped)
	e.waitEnded("web/a")
	// A commit after the merge is not in the merged pull request: the
	// branch must stay.
	git(a.Path, "commit", "-q", "--allow-empty", "-m", "after merge")
	if r := landed(); r.Landed || r.LandedBy != "" {
		t.Fatalf("a commit after the merge has not landed: %+v", r)
	}
	e.must(api.MWorkspaceArchiveCheck, api.WorkspaceArchiveParams{Workspace: "web/a", DeleteBranch: true}, &ar)
	if len(ar.Checks) != 1 || ar.Checks[0].Kind != "branch" || ar.Checks[0].OK {
		t.Fatalf("archive dry run after the merge: %+v", ar)
	}
	e.must(api.MWorkspacePrune, api.WorkspacePruneParams{Apply: true}, &pres)
	if len(pres.Items) != 1 || pres.Items[0].Done || !strings.Contains(pres.Items[0].Keep, "commits not merged") {
		t.Fatalf("prune with commits after merge: %+v", pres)
	}
	git(a.Path, "reset", "-q", "--hard", "HEAD~1")
	e.must(api.MWorkspacePrune, api.WorkspacePruneParams{Apply: true}, &pres)
	if len(pres.Items) != 1 || !pres.Items[0].Done {
		t.Fatalf("prune apply: %+v", pres)
	}
	if _, err := os.Stat(a.Path); !os.IsNotExist(err) {
		t.Fatal("worktree of pruned workspace still there")
	}
	if br := git(site, "branch", "--list", "sulky/a"); strings.TrimSpace(br) != "" {
		t.Fatalf("merged branch not deleted: %q", br)
	}
	if _, err := os.Stat(b.Path); err != nil {
		t.Fatal("unrelated dirty workspace must stay")
	}
}

// movedEnv is a daemon with a project "web" (see movedSetup) and the
// handles a test needs: the fake forge, the repo's folder and its bare
// origin, and a second clone where "someone else" works.
type movedEnv struct {
	*env
	fake        *forgetest.Server
	site, bare  string
	other       string // a second clone of the bare, where "someone else" works
	git         func(dir string, args ...string) string
	siteRepo    func(ref string) store.WorkspaceRepo
	firstCommit string
}

// movedSetup starts a project "web" with a GitLab repo "site" whose origin
// is a bare repository the fake forge serves (a file:// URL for host
// gl.test: git fetches from the bare while sulky reads the forge's
// repository from the URL) and a repo "local" without origin. The daemon
// has the forge token only when withToken. extra is more config, appended
// to the project (policies).
func movedSetup(t *testing.T, withToken bool, extra ...string) *movedEnv {
	e := newEnv(t)
	fake := forgetest.NewForge("gitlab")
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	m := &movedEnv{env: e, fake: fake}
	m.git = func(dir string, args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@t", "-c", "user.name=t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return string(out)
	}
	tmp := t.TempDir()
	m.site = filepath.Join(tmp, "site")
	gitRepo(t, m.site)
	remotes := filepath.Join(tmp, "remotes")
	os.MkdirAll(remotes, 0o755)
	m.bare = filepath.Join(remotes, "site.git")
	m.git(tmp, "init", "-q", "--bare", m.bare)
	m.git(m.site, "remote", "add", "origin", "file://gl.test"+m.bare)
	m.git(m.site, "push", "-q", "origin", "main")
	m.git(m.site, "fetch", "-q", "origin")
	m.firstCommit = strings.TrimSpace(m.git(m.site, "rev-parse", "HEAD"))
	fake.SetBare("site", m.bare)
	local := filepath.Join(tmp, "local")
	gitRepo(t, local)
	m.other = filepath.Join(tmp, "other")
	m.git(tmp, "clone", "-q", "-b", "main", m.bare, m.other)
	env := []string{"SULKY_TEST_PR_CHECK=200ms", "GH_TOKEN=", "GITLAB_TOKEN=", "FORGEJO_TOKEN="}
	if withToken {
		os.WriteFile(filepath.Join(e.layout.Home, "keys.json"), []byte(fmt.Sprintf(`{"forge:gitlab:gl.test":%q}`, forgetest.Token)), 0o600)
	}
	e.extraEnv = env
	e.writeConfig(fmt.Sprintf(`
[daemon]
conflict_check = "200ms"

[forge.gitlab]
hosts   = ["gl.test"]
api_url = %q

[harness.claude]
command = [%q]
auth    = "provider"

[project.web]
harness = "claude"
[[project.web.repo]]
name = "site"
path = %q
[[project.web.repo]]
name = "local"
path = %q
`+strings.Join(extra, "\n"), srv.URL, fakeBin, m.site, local))
	e.startDaemon()
	m.siteRepo = func(ref string) store.WorkspaceRepo {
		for _, r := range e.workspace(ref).Repos {
			if r.Forge == "gitlab" {
				return r
			}
		}
		t.Fatalf("%s has no GitLab repo", ref)
		return store.WorkspaceRepo{}
	}
	return m
}

// pushOther commits on branch in the second clone and pushes it: someone
// else's work reaches the remote while sulky's clone has not fetched.
func (m *movedEnv) pushOther(branch, file string) string {
	m.git(m.other, "fetch", "-q", "origin")
	if branch != "main" {
		m.git(m.other, "checkout", "-q", "-B", branch, "origin/"+branch)
	} else {
		m.git(m.other, "checkout", "-q", "main")
		m.git(m.other, "merge", "-q", "--ff-only", "origin/main")
	}
	os.WriteFile(filepath.Join(m.other, file), []byte(file+"\n"), 0o644)
	m.git(m.other, "add", file)
	m.git(m.other, "commit", "-qm", "other: "+file)
	m.git(m.other, "push", "-q", "origin", branch)
	return strings.TrimSpace(m.git(m.other, "rev-parse", "HEAD"))
}

// TestCompareFailureNotRepeated: a comparison the forge answers with a
// body over the client's cap fails; it is remembered for a while instead
// of being downloaded again at the end of every pull request pass. The hint
// still shows that the base moved, without a number.
func TestCompareFailureNotRepeated(t *testing.T) {
	m := movedSetup(t, true)
	var a store.Workspace
	m.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "a"}, &a)
	site := m.siteRepo("web/a")
	os.WriteFile(filepath.Join(site.Path, "work.txt"), []byte("work\n"), 0o644)
	m.git(site.Path, "add", "work.txt")
	m.git(site.Path, "commit", "-qm", "work")
	m.git(site.Path, "push", "-q", "-u", "origin", "sulky/a")
	m.fake.Open("site", "sulky/a", "main", "Work")
	m.eventually(10*time.Second, "the pull request adopted", func() bool { return m.siteRepo("web/a").PRNumber == 1 })

	mainTip := m.pushOther("main", "upstream.txt")
	m.fake.SetCompareTooLarge("site", m.firstCommit, mainTip)
	m.eventually(10*time.Second, "the compare asked", func() bool { return m.fake.CompareRequests() >= 1 })
	// Several more passes run (each reads the pull request); none asks
	// the forge for the comparison again.
	polls := m.fake.GetPRRequests()
	m.eventually(10*time.Second, "more pull request passes", func() bool { return m.fake.GetPRRequests() >= polls+3 })
	if n := m.fake.CompareRequests(); n != 1 {
		t.Fatalf("a failed comparison was asked %d times, want once", n)
	}
	if r := m.siteRepo("web/a"); !r.OriginMoved || r.OriginNew != 0 {
		t.Fatalf("the hint without a count: %+v", r)
	}
}

// project.fetch is the only fetch: it brings behind_origin up to date and
// moves nothing else. The forge's word on the base tip (origin_moved) and
// on an open pull request's head (branch_moved) show what a fetch would
// bring, without a git network call, and go away once it is fetched.
func TestProjectFetchAndMoved(t *testing.T) {
	m := movedSetup(t, true)
	var a store.Workspace
	m.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "a"}, &a)
	site := m.siteRepo("web/a")
	// A pushed branch with a pull request opened outside sulky; the next
	// poll adopts it.
	os.WriteFile(filepath.Join(site.Path, "work.txt"), []byte("work\n"), 0o644)
	m.git(site.Path, "add", "work.txt")
	m.git(site.Path, "commit", "-qm", "work")
	m.git(site.Path, "push", "-q", "-u", "origin", "sulky/a")
	m.fake.Open("site", "sulky/a", "main", "Work")
	m.eventually(10*time.Second, "the pull request adopted", func() bool { return m.siteRepo("web/a").PRNumber == 1 })

	// Nothing moved: the forge agrees with the clone.
	if r := m.siteRepo("web/a"); r.OriginMoved || r.BranchMoved || r.BehindOrigin != 0 {
		t.Fatalf("nothing moved yet: %+v", r)
	}

	// Someone pushes to main: the forge says so, the clone does not know
	// (sulky never fetches by itself).
	pushed := strings.TrimSpace(m.git(site.Path, "rev-parse", "HEAD")) // origin/sulky/a, as pushed
	mainTip := m.pushOther("main", "upstream.txt")
	m.eventually(10*time.Second, "origin_moved", func() bool { return m.siteRepo("web/a").OriginMoved })
	if r := m.siteRepo("web/a"); r.BehindOrigin != 0 || r.BranchMoved {
		t.Fatalf("before the fetch: %+v", r)
	}
	// Until the forge can count (its answer is a 404 for commits it does
	// not know), the hint has no number; the next pass asks again.
	if r := m.siteRepo("web/a"); r.OriginNew != 0 {
		t.Fatalf("a count nobody gave: %+v", r)
	}
	m.fake.SetCompare("site", m.firstCommit, mainTip, 3)
	m.eventually(10*time.Second, "origin_new", func() bool { return m.siteRepo("web/a").OriginNew == 3 })
	if r := m.siteRepo("web/a"); r.BranchNew != 0 {
		t.Fatalf("a branch that did not move has no count: %+v", r)
	}
	// A forge that lags behind the clone (its tip is in origin/main) is not
	// news; one that is ahead is.
	m.fake.SetBranchTip("site", "main", m.firstCommit)
	m.eventually(10*time.Second, "an older tip is no news", func() bool {
		r := m.siteRepo("web/a")
		return !r.OriginMoved && r.OriginNew == 0
	})
	m.fake.SetBranchTip("site", "main", "")
	m.eventually(10*time.Second, "origin_moved again", func() bool {
		r := m.siteRepo("web/a")
		return r.OriginMoved && r.OriginNew == 3
	})

	// Someone pushes to the pull request's branch; the count starts from
	// origin/sulky/a, not from the local branch.
	headTip := m.pushOther("sulky/a", "teammate.txt")
	m.fake.SetCompare("site", pushed, headTip, 2)
	m.eventually(10*time.Second, "branch_moved", func() bool {
		r := m.siteRepo("web/a")
		return r.BranchMoved && r.BranchNew == 2
	})
	// The forge was read: its account says when.
	var st api.ForgeStatusResult
	m.must(api.MForgeStatus, api.ForgeStatusParams{}, &st)
	checked := int64(0)
	for _, a := range st.Forges {
		if a.Forge == "gitlab" {
			checked = a.CheckedAt
		}
	}
	if checked == 0 || time.Since(time.UnixMilli(checked)) > time.Minute {
		t.Fatalf("checked_at after forge reads: %d (%+v)", checked, st.Forges)
	}

	// The fetch: named repos only, a repo without origin is skipped.
	var res api.ProjectFetchResult
	if err := m.call(api.MProjectFetch, api.ProjectFetchParams{Project: "web", Repos: []string{"nope"}}, &res); err == nil {
		t.Fatal("fetch of a repo the project does not have")
	}
	m.must(api.MProjectFetch, api.ProjectFetchParams{Project: "web", Repos: []string{"local"}}, &res)
	if len(res.Fetched) != 0 || len(res.Skipped) != 1 || len(res.SkippedMessages) != 1 || res.SkippedMessages[0].ID != msg.FetchNoOrigin {
		t.Fatalf("fetch of a repo without origin: %+v", res)
	}
	if err := m.call(api.MProjectFetch, api.ProjectFetchParams{Project: "nope"}, &res); err == nil {
		t.Fatal("fetch of an unknown project")
	}
	res = api.ProjectFetchResult{}
	m.must(api.MProjectFetch, api.ProjectFetchParams{Project: "web"}, &res)
	if len(res.Fetched) != 1 || !strings.HasSuffix(res.Fetched[0], "site") || len(res.SkippedMessages) != 1 || res.SkippedMessages[0].Args["repo"] == "" {
		t.Fatalf("fetch: %+v", res)
	}
	// behind_origin counts what the remote has now (the two branches moved
	// separately: main by one commit, the pull request's by another).
	m.eventually(10*time.Second, "behind_origin after the fetch", func() bool {
		r := m.siteRepo("web/a")
		return r.BehindOrigin == 1 && !r.OriginMoved && r.OriginNew == 0
	})
	// The pull request's head is here now, but the branch still lacks it:
	// the hint stays, nothing is new on the forge any more.
	if r := m.siteRepo("web/a"); !r.BranchMoved || r.BranchNew != 0 {
		t.Fatalf("the fetch moved the branch: %+v", r)
	}
	if got := strings.TrimSpace(m.git(site.Path, "rev-parse", "HEAD")); got == strings.TrimSpace(m.git(m.other, "rev-parse", "origin/sulky/a")) {
		t.Fatal("the fetch moved the local branch")
	}
	m.git(site.Path, "merge", "-q", "--ff-only", "origin/sulky/a")
	m.eventually(10*time.Second, "branch_moved gone once the branch has the head", func() bool { return !m.siteRepo("web/a").BranchMoved })
}

// Without a forge token nothing is asked and neither hint shows, whatever
// the remote has; the fetch itself still works.
func TestMovedNeedsToken(t *testing.T) {
	m := movedSetup(t, false)
	m.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "a"}, nil)
	// has_origin comes from the repo's config, token or not.
	for _, r := range m.workspace("web/main").Repos {
		if want := r.Forge != "" || r.ForgeHost != ""; r.HasOrigin != want {
			t.Fatalf("has_origin of %s: %v, want %v", r.RepoID, r.HasOrigin, want)
		}
	}
	if !m.siteRepo("web/a").HasOrigin {
		t.Fatal("the worktree's repo has an origin")
	}
	m.pushOther("main", "upstream.txt")
	m.must(api.MProjectFetch, api.ProjectFetchParams{Project: "web"}, nil)
	m.eventually(10*time.Second, "behind_origin after the fetch", func() bool { return m.siteRepo("web/a").BehindOrigin == 1 })
	if r := m.siteRepo("web/a"); r.OriginMoved || r.BranchMoved || r.OriginNew != 0 || r.BranchNew != 0 {
		t.Fatalf("hints without a token: %+v", r)
	}
	m.pushOther("main", "more.txt")
	// Reading the repo once more after a git check: still none.
	m.must(api.MProjectFetch, api.ProjectFetchParams{Project: "web"}, nil)
	m.eventually(10*time.Second, "behind_origin again", func() bool { return m.siteRepo("web/a").BehindOrigin == 2 })
	if r := m.siteRepo("web/a"); r.OriginMoved || r.BranchMoved || r.OriginNew != 0 || r.BranchNew != 0 {
		t.Fatalf("hints without a token: %+v", r)
	}
	// Nothing was read, so nothing is dated.
	var st api.ForgeStatusResult
	m.must(api.MForgeStatus, api.ForgeStatusParams{}, &st)
	for _, a := range st.Forges {
		if a.CheckedAt != 0 {
			t.Fatalf("checked_at without a token: %+v", a)
		}
	}
}

// A fetch that fails says which repo and git's words, and the others
// are still fetched.
func TestProjectFetchFailure(t *testing.T) {
	m := movedSetup(t, false)
	local := m.workspace("web/main").Repos
	var localPath string
	for _, r := range local {
		if r.Forge == "" {
			localPath = r.Path
		}
	}
	m.git(localPath, "remote", "add", "origin", filepath.Join(filepath.Dir(m.site), "missing.git"))
	var res api.ProjectFetchResult
	err := m.call(api.MProjectFetch, api.ProjectFetchParams{Project: "web"}, &res)
	if err == nil || !strings.Contains(err.Error(), "git fetch") {
		t.Fatalf("fetch from a missing origin: %v", err)
	}
	if len(res.Fetched) != 1 || !strings.HasSuffix(res.Fetched[0], "site") {
		t.Fatalf("what was fetched before the failure: %+v", res)
	}
}

// When a multi-repo operation fails part-way, the caller learns what was
// done before the failure.
func TestPartialResultOnError(t *testing.T) {
	e := newEnv(t)
	tmp := t.TempDir()
	a, b := filepath.Join(tmp, "a"), filepath.Join(tmp, "b")
	gitRepo(t, a)
	gitRepo(t, b)
	bare := filepath.Join(tmp, "a.git")
	if out, err := exec.Command("git", "init", "-q", "--bare", bare).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	exec.Command("git", "-C", a, "remote", "add", "origin", bare).Run() // b has no origin
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"
[project.web]
harness = "fake"
[[project.web.repo]]
name = "a"
path = %q
[[project.web.repo]]
name = "b"
path = %q
`, fakeBin, a, b))
	e.startDaemon()
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "x"}, &w)
	for _, r := range w.Repos {
		os.WriteFile(filepath.Join(r.Path, "f.txt"), []byte("x\n"), 0o644)
	}
	e.must(api.MWorkspaceCommit, api.WorkspaceCommitParams{Workspace: "web/x", Message: "both"}, nil)
	// the error's data holds the partial result and the failure as a
	// message a client translates
	var res struct {
		api.WorkspacePushResult
		ErrorMessage *msg.Message `json:"error_message"`
	}
	err := e.call(api.MWorkspacePush, api.WorkspaceRef{Workspace: "web/x"}, &res)
	if err == nil || !strings.Contains(err.Error(), "web/b") {
		t.Fatalf("push without origin in b must fail: %v", err)
	}
	if len(res.Pushed) != 1 || res.Pushed[0] != "web/a" {
		t.Fatalf("partial result lost: %+v", res)
	}
	if m := res.ErrorMessage; m == nil || m.ID != msg.PushFailed || m.Args["repo"] != "web/b" || !strings.Contains(m.Args["detail"], "git push") {
		t.Fatalf("push failure message: %+v", m)
	}
	// nothing to push says so per repo
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "y"}, nil)
	var none api.WorkspacePushResult
	e.must(api.MWorkspacePush, api.WorkspaceRef{Workspace: "web/y"}, &none)
	if got := fmt.Sprint(none.SkippedMessages); got != "[{nothing_to_push map[repo:web/a]} {nothing_to_push map[repo:web/b]}]" {
		t.Fatalf("skipped messages: %s", got)
	}
}

// TestPROpenOnce: while one workspace.pr of a workspace is in flight (held
// by the fake forge's delay), a second one for the same workspace is refused
// at once with pr_in_progress; the first still opens exactly one pull
// request and ends the agent's proposal, and a call after it is not refused.
func TestPROpenOnce(t *testing.T) {
	e := newEnv(t)
	gh := forgetest.New()
	srv := httptest.NewServer(gh)
	defer srv.Close()
	tmp := t.TempDir()
	site, bare := filepath.Join(tmp, "site"), filepath.Join(tmp, "site.git")
	gitRepo(t, site)
	for _, args := range [][]string{{"-C", tmp, "init", "-q", "--bare", bare}, {"-C", site, "remote", "add", "origin", "https://gh.test/acme/site.git"}, {"-C", site, "remote", "set-url", "--push", "origin", bare}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	gh.SetBare("site", bare)
	os.WriteFile(filepath.Join(e.layout.Home, "keys.json"), []byte(`{"forge:github":"gh-test-token"}`), 0o600)
	e.writeConfig(fmt.Sprintf(`
[forge.github]
api_url = %q
hosts   = ["gh.test"]

[harness.claude]
command = [%q]
auth    = "provider"

[project.web]
harness = "claude"
[[project.web.repo]]
name = "site"
path = %q
[[project.web.policy]]
tool   = "sulky.commit"
action = "allow"
[[project.web.policy]]
tool   = "sulky.pull_request"
action = "allow"
`, srv.URL, fakeBin, site))
	e.startDaemon()

	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "a"}, &w)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/a", Prompt: "hello"}, nil)
	e.waitSummary("web/a", "echo: hello")
	// The new turn must have ended: an earlier summary may already hold want.
	say := func(text, want string) {
		t.Helper()
		before := e.session("web/a").StateSince
		e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/a"}, Text: text}, nil)
		e.eventually(20*time.Second, "the agent says "+want, func() bool {
			s := e.session("web/a")
			return s.State == attention.AwaitingInput && s.StateSince != before && strings.Contains(s.LastSummary, want)
		})
	}
	os.WriteFile(filepath.Join(w.Repos[0].Path, "f.txt"), []byte("x\n"), 0o644)
	say(`MCPCALL:sulky.commit {"message":"agent change"}`, "committed")
	say(`MCPCALL:sulky.pull_request {"title":"agent pr","body":"why"}`, "Proposed the pull request")
	proposed := func() bool {
		for _, x := range e.inboxAll() {
			if x.Workspace == "web/a" && x.Review != nil && x.Review.Kind == api.ReviewPRProposed {
				return true
			}
		}
		return false
	}
	if !proposed() {
		t.Fatal("no proposal in the inbox")
	}

	const delay = 1500 * time.Millisecond
	gh.SetDelay(delay)
	type outcome struct {
		res  api.WorkspacePRResult
		err  error
		took time.Duration
	}
	first := make(chan outcome, 1)
	start := time.Now()
	go func() {
		var o outcome
		o.err = e.call(api.MWorkspacePR, api.WorkspacePRParams{Workspace: "web/a"}, &o.res)
		o.took = time.Since(start)
		first <- o
	}()
	e.eventually(20*time.Second, "the forge holds the create request", func() bool { return gh.CreateRequests() == 1 })

	t0 := time.Now()
	err := e.call(api.MWorkspacePR, api.WorkspacePRParams{Workspace: "web/a"}, nil)
	ae, ok := err.(*api.Error)
	if !ok || ae.Msg == nil || ae.Msg.ID != msg.PRInProgress || ae.Msg.Args["workspace"] != "web/a" {
		t.Fatalf("a second open while the first runs: %#v", err)
	}
	if took := time.Since(t0); took >= delay {
		t.Fatalf("the refusal waited %v for the first open", took)
	}
	select {
	case <-first:
		t.Fatal("the first open ended before the delay")
	default:
	}

	o := <-first
	if o.err != nil || len(o.res.PRs) != 1 || !o.res.PRs[0].Created {
		t.Fatalf("first open: %+v %v", o.res, o.err)
	}
	if o.took < delay {
		t.Fatalf("the first open took %v, want at least %v", o.took, delay)
	}
	if p := gh.Pulls("site"); len(p) != 1 || p[0]["title"] != "agent pr" || p[0]["body"] != "why" {
		t.Fatalf("pull requests: %v", p)
	}
	if proposed() {
		t.Fatal("the proposal stays after the pull request opened")
	}

	// Free again: a third call finds the pull request, creates nothing.
	gh.SetDelay(0)
	var again api.WorkspacePRResult
	e.must(api.MWorkspacePR, api.WorkspacePRParams{Workspace: "web/a"}, &again)
	if len(again.PRs) != 1 || again.PRs[0].Created || again.PRs[0].Number != 1 || len(gh.Pulls("site")) != 1 {
		t.Fatalf("third open: %+v, pulls %v", again, gh.Pulls("site"))
	}
}

// TestForgeEnvTokenOnlyForGitHub: GH_TOKEN and GITHUB_TOKEN are made for
// github.com; a [forge.github] api_url elsewhere (GitHub Enterprise) never
// gets them, even though this one would accept the token.
func TestForgeEnvTokenOnlyForGitHub(t *testing.T) {
	e := newEnv(t)
	gh := forgetest.New()
	srv := httptest.NewServer(gh)
	defer srv.Close()
	e.extraEnv = []string{"GH_TOKEN=" + forgetest.Token, "GITHUB_TOKEN=" + forgetest.Token}
	e.writeConfig(fmt.Sprintf("[forge.github]\napi_url = %q\nhosts   = [\"ghe.test\"]\n", srv.URL))
	e.startDaemon()

	var fs api.ForgeStatusResult
	e.must(api.MForgeStatus, nil, &fs)
	if fs.TokenSource != "" || fs.User != "" || !strings.Contains(fs.Error, "no token") {
		t.Fatalf("a github.com token went to another api_url: %+v", fs)
	}
}

// TestForgeMore covers what TestForgeWorkflow leaves out (spec §10.3):
//   - a two-repo workspace opens a PR per repo and links them, and opens in
//     VS Code as a multi-root .code-workspace;
//   - one trailer per agent and model; none with --no-trailer or
//     commit_trailer = false;
//   - the token from GH_ENTERPRISE_TOKEN when the keychain has none and
//     api_url is not GitHub's own (GH_TOKEN stays unused);
//   - prune of a never-committed workspace with --older-than.
func TestForgeMore(t *testing.T) {
	e := newEnv(t)
	gh := forgetest.New()
	srv := httptest.NewServer(gh)
	defer srv.Close()
	tmp := t.TempDir()
	git := func(dir string, args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return string(out)
	}
	for _, name := range []string{"site", "theme", "plain"} {
		dir := filepath.Join(tmp, name)
		gitRepo(t, dir)
		bare := filepath.Join(tmp, name+".git")
		git(tmp, "init", "-q", "--bare", bare)
		git(dir, "remote", "add", "origin", "https://gh.test/acme/"+name+".git")
		git(dir, "remote", "set-url", "--push", "origin", bare)
		gh.SetBare(name, bare)
	}
	// keys.json has no forge token; a github.com token must not be taken.
	e.extraEnv = []string{"GH_TOKEN=github-com-token", "GH_ENTERPRISE_TOKEN=" + forgetest.Token}
	e.writeConfig(fmt.Sprintf(`
[forge.github]
api_url = %q
hosts   = ["gh.test"]

[harness.claude]
command = [%q]
auth    = "provider"

[harness.opencode]
command = [%q]
auth    = "provider"

[project.multi]
harness = "claude"
[[project.multi.repo]]
name = "site"
path = %q
[[project.multi.repo]]
name = "theme"
path = %q

[project.plain]
harness        = "claude"
commit_trailer = false
[[project.plain.repo]]
name = "plain"
path = %q

[editor]
name    = "vscode"
command = %q
`, srv.URL, fakeBin, fakeBin, filepath.Join(tmp, "site"), filepath.Join(tmp, "theme"), filepath.Join(tmp, "plain"), fakeEditor(t, "code")))
	e.startDaemon()

	var fs api.ForgeStatusResult
	e.must(api.MForgeStatus, nil, &fs)
	if fs.TokenSource != "GH_ENTERPRISE_TOKEN" || fs.User != "octo" {
		t.Fatalf("token from GH_ENTERPRISE_TOKEN: %+v", fs)
	}

	// Two agents worked in the workspace, one after the other.
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "multi", Name: "x"}, &w)
	for _, h := range []string{"claude", "opencode"} {
		e.must(api.MSessionStart, api.SessionStartParams{Workspace: "multi/x", Harness: h, Prompt: "hello"}, nil)
		e.waitSummary("multi/x", "echo: hello")
		e.must(api.MSessionStop, api.Target{Workspace: "multi/x"}, nil)
		e.waitEnded("multi/x")
	}
	for _, r := range w.Repos {
		os.WriteFile(filepath.Join(r.Path, "f.txt"), []byte("x\n"), 0o644)
	}
	var cr api.WorkspaceCommitResult
	e.must(api.MWorkspaceCommit, api.WorkspaceCommitParams{Workspace: "multi/x", Message: "Change both"}, &cr)
	if strings.Join(cr.Trailers, "|") != "Assisted-by: Claude Fake A|Assisted-by: OpenCode Fake A" {
		t.Fatalf("trailers: %q", cr.Trailers)
	}
	msg := git(w.Repos[1].Path, "log", "-1", "--format=%B")
	if !strings.Contains(msg, "Assisted-by: Claude Fake A\nAssisted-by: OpenCode Fake A") {
		t.Fatalf("theme commit message: %q", msg)
	}
	for _, r := range w.Repos {
		os.WriteFile(filepath.Join(r.Path, "g.txt"), []byte("y\n"), 0o644)
	}
	var nt api.WorkspaceCommitResult // fresh: omitempty leaves fields of a reused value alone
	e.must(api.MWorkspaceCommit, api.WorkspaceCommitParams{Workspace: "multi/x", Message: "No trailer", NoTrailer: true}, &nt)
	if len(nt.Trailers) != 0 || strings.Contains(git(w.Repos[0].Path, "log", "-1", "--format=%B"), "Assisted-by") {
		t.Fatalf("--no-trailer: %+v", nt)
	}

	// The project turns trailers off: none by default, the lines again
	// when this commit asks for them (the dry run too); no_trailer wins.
	off := false
	e.must(api.MProjectUpdate, api.ProjectUpdateParams{Project: "multi", CommitTrailer: &off}, nil)
	for _, r := range w.Repos {
		os.WriteFile(filepath.Join(r.Path, "h.txt"), []byte("z\n"), 0o644)
	}
	var dry api.WorkspaceCommitResult
	e.must(api.MWorkspaceCommitCheck, api.WorkspaceCommitParams{Workspace: "multi/x"}, &dry)
	if len(dry.Trailers) != 0 {
		t.Fatalf("project without trailers: %q", dry.Trailers)
	}
	dry = api.WorkspaceCommitResult{}
	e.must(api.MWorkspaceCommitCheck, api.WorkspaceCommitParams{Workspace: "multi/x", Trailer: true, NoTrailer: true}, &dry)
	if len(dry.Trailers) != 0 {
		t.Fatalf("no_trailer wins: %q", dry.Trailers)
	}
	dry = api.WorkspaceCommitResult{}
	e.must(api.MWorkspaceCommitCheck, api.WorkspaceCommitParams{Workspace: "multi/x", Trailer: true}, &dry)
	if strings.Join(dry.Trailers, "|") != "Assisted-by: Claude Fake A|Assisted-by: OpenCode Fake A" {
		t.Fatalf("trailer per commit, dry run: %q", dry.Trailers)
	}
	var on api.WorkspaceCommitResult
	e.must(api.MWorkspaceCommit, api.WorkspaceCommitParams{Workspace: "multi/x", Message: "With trailer", Trailer: true}, &on)
	if msg := git(w.Repos[0].Path, "log", "-1", "--format=%B"); !strings.Contains(msg, "Assisted-by: Claude Fake A") || strings.Contains(msg, "Co-Authored-By") {
		t.Fatalf("trailer per commit: %q", msg)
	}

	// One PR per repo, each pointing at the other.
	var pr api.WorkspacePRResult
	e.must(api.MWorkspacePR, api.WorkspacePRParams{Workspace: "multi/x", Draft: true}, &pr)
	if len(pr.PRs) != 2 || !pr.PRs[0].Created || !pr.PRs[1].Created {
		t.Fatalf("PRs: %+v", pr)
	}
	site, theme := gh.Pulls("site"), gh.Pulls("theme")
	if len(site) != 1 || len(theme) != 1 || site[0]["title"] != "x" {
		t.Fatalf("created: %v %v", site, theme)
	}
	if b := fmt.Sprint(site[0]["body"]); !strings.Contains(b, "acme/theme#1") || !strings.Contains(b, "- Change both") {
		t.Fatalf("site PR body: %q", b)
	}
	if b := fmt.Sprint(theme[0]["body"]); !strings.Contains(b, "acme/site#1") {
		t.Fatalf("theme PR body: %q", b)
	}

	// VS Code: a multi-root workspace file listing both worktrees, and the
	// command that opens it, at a line of one repo's file.
	var open api.WorkspaceOpenResult
	e.must(api.MWorkspaceOpen, api.WorkspaceRef{Workspace: "multi/x"}, &open)
	cw, _ := os.ReadFile(open.Target)
	if !strings.HasSuffix(open.Target, ".code-workspace") || !strings.Contains(string(cw), w.Repos[0].Path) || !strings.Contains(string(cw), w.Repos[1].Path) {
		t.Fatalf("open target %s:\n%s", open.Target, cw)
	}
	if len(open.Argv) != 2 || filepath.Base(open.Argv[0]) != "code" || open.Argv[1] != open.Target || open.Editor != "VS Code" {
		t.Fatalf("open argv: %+v", open)
	}
	os.WriteFile(filepath.Join(w.Repos[0].Path, "index.html"), []byte("x\n"), 0o644)
	open = api.WorkspaceOpenResult{}
	e.must(api.MWorkspaceOpen, api.WorkspaceOpenParams{Workspace: "multi/x", Repo: "site", Path: "index.html", Line: 2}, &open)
	if len(open.Argv) != 4 || open.Argv[1] != open.Target || open.Argv[2] != "--goto" || open.Argv[3] != filepath.Join(w.Repos[0].Path, "index.html")+":2" {
		t.Fatalf("open argv with a file: %+v", open)
	}

	// commit_trailer = false: no trailer although an agent worked here.
	var pw store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "plain", Name: "y"}, &pw)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "plain/y", Prompt: "hello"}, nil)
	e.waitSummary("plain/y", "echo: hello")
	os.WriteFile(filepath.Join(pw.Path, "f.txt"), []byte("x\n"), 0o644)
	var pc api.WorkspaceCommitResult
	e.must(api.MWorkspaceCommit, api.WorkspaceCommitParams{Workspace: "plain/y", Message: "plain"}, &pc)
	if len(pc.Trailers) != 0 || pc.Commits[0].Commit == "" {
		t.Fatalf("commit_trailer = false: %+v", pc)
	}
	e.must(api.MSessionStop, api.Target{Workspace: "plain/y"}, nil)
	e.waitEnded("plain/y")

	// Prune: a workspace without any commit, unused for longer than 0d.
	var idle store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "plain", Name: "idle"}, &idle)
	var pres api.WorkspacePruneResult
	// Limited to another project, it finds nothing of plain's.
	e.must(api.MWorkspacePrune, api.WorkspacePruneParams{OlderThan: "0d", Project: "multi"}, &pres)
	for _, it := range pres.Items {
		if !strings.HasPrefix(it.Workspace, "multi/") {
			t.Fatalf("prune of project multi lists %s", it.Workspace)
		}
	}
	if err := e.call(api.MWorkspacePrune, api.WorkspacePruneParams{Project: "nope"}, nil); err == nil || !strings.Contains(err.Error(), `unknown project "nope"`) {
		t.Fatalf("prune of an unknown project: %v", err)
	}
	for _, age := range []string{"0.5d", "106752d"} {
		if err := e.call(api.MWorkspacePrune, api.WorkspacePruneParams{OlderThan: age, Apply: true}, nil); err == nil {
			t.Fatalf("prune accepted %q", age)
		}
	}
	e.must(api.MWorkspacePrune, api.WorkspacePruneParams{OlderThan: "0d", Apply: true}, &pres)
	var got *api.PruneItem
	for i := range pres.Items {
		if pres.Items[i].Workspace == "plain/idle" {
			got = &pres.Items[i]
		}
		if pres.Items[i].Workspace == "plain/y" && pres.Items[i].Done {
			t.Fatal("a workspace with an unmerged commit was pruned")
		}
	}
	if got == nil || !got.Done || !strings.HasPrefix(got.Reason, "never committed") {
		t.Fatalf("prune never committed: %+v", pres)
	}
	if out := git(filepath.Join(tmp, "plain"), "branch", "--list", "sulky/idle"); out != "" {
		t.Fatal("branch of the never-committed workspace not deleted")
	}
	if err := e.call(api.MWorkspacePrune, api.WorkspacePruneParams{OlderThan: "soon"}, nil); err == nil {
		t.Fatal("invalid --older-than must fail")
	}
}

// TestForgeKinds runs pull requests on GitLab (a project in a subgroup)
// and Forgejo: each host's token from its own keychain account, drafts by
// the title, links in the forge's own form, ready to merge by the checks,
// landed by the merged pull request.
func TestForgeKinds(t *testing.T) {
	for _, kind := range []string{"gitlab", "forgejo"} {
		t.Run(kind, func(t *testing.T) {
			e := newEnv(t)
			fake := forgetest.NewForge(kind)
			srv := httptest.NewServer(fake)
			defer srv.Close()
			host, ns, link, draft := "gl.test", "acme/web", "acme/web/theme!1", "Draft: Change both"
			if kind == "forgejo" {
				host, ns, link, draft = "fj.test", "acme", "acme/theme#1", "WIP: Change both"
			}
			tmp := t.TempDir()
			git := func(dir string, args ...string) string {
				out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
				if err != nil {
					t.Fatalf("git %v: %v %s", args, err, out)
				}
				return string(out)
			}
			for _, name := range []string{"site", "theme"} {
				dir := filepath.Join(tmp, name)
				gitRepo(t, dir)
				bare := filepath.Join(tmp, name+".git")
				git(tmp, "init", "-q", "--bare", bare)
				git(dir, "remote", "add", "origin", "git@"+host+":"+ns+"/"+name+".git")
				git(dir, "remote", "set-url", "--push", "origin", bare)
				fake.SetBare(name, bare)
			}
			gitRepo(t, filepath.Join(tmp, "local")) // no origin
			os.WriteFile(filepath.Join(e.layout.Home, "keys.json"), []byte(fmt.Sprintf(`{"forge:%s:%s":%q}`, kind, host, forgetest.Token)), 0o600)
			e.extraEnv = []string{"SULKY_TEST_PR_CHECK=200ms", "GH_TOKEN=", "GITLAB_TOKEN=", "FORGEJO_TOKEN="}
			e.writeConfig(fmt.Sprintf(`
[forge.%s]
hosts   = [%q]
api_url = %q

[harness.claude]
command = [%q]
auth    = "provider"

[project.multi]
harness = "claude"
[[project.multi.repo]]
name = "site"
path = %q
[[project.multi.repo]]
name = "theme"
path = %q

[project.local]
harness = "claude"
[[project.local.repo]]
name = "local"
path = %q
`, kind, host, srv.URL, fakeBin, filepath.Join(tmp, "site"), filepath.Join(tmp, "theme"), filepath.Join(tmp, "local")))
			e.startDaemon()

			var fs api.ForgeStatusResult
			e.must(api.MForgeStatus, nil, &fs)
			var acct *api.ForgeAccount
			for i, a := range fs.Forges {
				if a.Forge == kind {
					acct = &fs.Forges[i]
				}
			}
			if acct == nil || acct.Host != host || acct.User != forgetest.User || acct.TokenSource != "keychain" || fs.Forges[0].Forge != "github" || fs.Forges[0].TokenSource != "" {
				t.Fatalf("forge status: %+v", fs.Forges)
			}

			// Per project only the forges its repos' origins point at; a
			// project without a remote has none.
			e.must(api.MForgeStatus, api.ForgeStatusParams{Project: "multi"}, &fs)
			if len(fs.Forges) != 1 || fs.Forges[0].Forge != kind || fs.Forges[0].Host != host || fs.Forges[0].User != forgetest.User || fs.Name != "" {
				t.Fatalf("forge status of multi: %+v", fs)
			}
			e.must(api.MForgeStatus, api.ForgeStatusParams{Project: "local"}, &fs)
			if len(fs.Forges) != 0 {
				t.Fatalf("forge status of local: %+v", fs)
			}
			if err := e.call(api.MForgeStatus, api.ForgeStatusParams{Project: "nope"}, nil); err == nil {
				t.Fatal("forge status of an unknown project")
			}

			var w store.Workspace
			e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "multi", Name: "x"}, &w)
			// Each repo names its forge and host, in workspace.list and
			// status; a repo without origin names none.
			for _, r := range e.workspace("multi/x").Repos {
				if r.Forge != kind || r.ForgeHost != host {
					t.Fatalf("forge of %s: %q %q", r.RepoID, r.Forge, r.ForgeHost)
				}
			}
			if r := e.workspace("local/main").Repos[0]; r.Forge != "" || r.ForgeHost != "" {
				t.Fatalf("forge without origin: %+v", r)
			}
			var st api.StatusResult
			e.must(api.MStatus, nil, &st)
			for _, row := range st.Rows {
				if row.Workspace.ProjectID == "multi" && (row.Workspace.Repos[0].Forge != kind || row.Workspace.Repos[0].ForgeHost != host) {
					t.Fatalf("forge in status: %+v", row.Workspace.Repos)
				}
			}
			for _, r := range w.Repos {
				os.WriteFile(filepath.Join(r.Path, "f.txt"), []byte("x\n"), 0o644)
			}
			e.must(api.MWorkspaceCommit, api.WorkspaceCommitParams{Workspace: "multi/x", Message: "Change both"}, nil)
			var pr api.WorkspacePRResult
			e.must(api.MWorkspacePR, api.WorkspacePRParams{Workspace: "multi/x", Draft: true}, &pr)
			if len(pr.PRs) != 2 || !pr.PRs[0].Created || pr.PRs[0].Number != 1 || !strings.Contains(pr.PRs[0].URL, "/site/") || pr.PRs[0].Forge != kind || pr.PRs[1].Forge != kind {
				t.Fatalf("PRs: %+v", pr)
			}
			site := fake.Pulls("site")
			if len(site) != 1 || site[0]["title"] != draft || site[0]["draft"] != true || site[0]["base"] != "main" {
				t.Fatalf("created: %v", site)
			}
			if b := fmt.Sprint(site[0]["body"]); !strings.Contains(b, "- "+link) {
				t.Fatalf("site body: %q", b)
			}
			var again api.WorkspacePRResult
			e.must(api.MWorkspacePR, api.WorkspacePRParams{Workspace: "multi/x"}, &again)
			if again.PRs[0].Created || len(fake.Pulls("site")) != 1 {
				t.Fatalf("existing PR must be found: %+v", again)
			}

			// A pull request opened outside sulky (glab, tea, the browser)
			// for a pushed branch is adopted by the next poll.
			var y store.Workspace
			e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "multi", Name: "y"}, &y)
			os.WriteFile(filepath.Join(y.Repos[0].Path, "g.txt"), []byte("y\n"), 0o644)
			git(y.Repos[0].Path, "add", "g.txt")
			git(y.Repos[0].Path, "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "by hand")
			git(y.Repos[0].Path, "push", "-q", "-u", "origin", "sulky/y")
			fake.Open("site", "sulky/y", "main", "By hand")
			e.eventually(10*time.Second, "adopted", func() bool {
				r := e.workspace("multi/y").Repos[0]
				return r.PRNumber == 2 && r.PRState == "open"
			})
			if r := e.workspace("multi/y").Repos[1]; r.PRNumber != 0 {
				t.Fatalf("a branch never pushed got a pull request: %+v", r)
			}

			prReady := func() int {
				n := 0
				for _, x := range e.inboxAll() {
					if x.Review != nil && x.Review.Kind == api.ReviewPRReady && x.Review.Checks == "success" && x.Workspace == "multi/x" {
						n++
					}
				}
				return n
			}
			fake.SetChecks("success")
			e.eventually(10*time.Second, "drafts are not ready", func() bool { return e.workspace("multi/x").Repos[0].PRChecks == "success" })
			if prReady() != 0 {
				t.Fatal("a draft is ready to merge")
			}
			fake.SetDraft("site", 1, false)
			fake.SetDraft("theme", 1, false)
			e.eventually(10*time.Second, "ready with checks passing", func() bool { return prReady() == 2 })

			// A token that may not read checks: not ready, but the merge
			// still reaches the store.
			fake.SetChecksForbidden(true)
			e.eventually(10*time.Second, "checks unknown", func() bool {
				r := e.workspace("multi/x").Repos
				return r[0].PRChecks == "" && r[1].PRChecks == ""
			})
			if prReady() != 0 {
				t.Fatal("ready with checks that cannot be read")
			}
			fake.SetMerged(true)
			e.eventually(10*time.Second, "merged without checks", func() bool { return e.workspace("multi/x").Repos[0].PRState == "merged" })
			e.eventually(10*time.Second, "landed by the merged pull request", func() bool {
				var wss []store.Workspace
				e.must(api.MWorkspaceList, api.WorkspaceListParams{Project: "multi", Landed: true}, &wss)
				for _, x := range wss {
					if x.Name == "x" {
						return x.Repos[0].Landed && x.Repos[0].LandedBy == "pr"
					}
				}
				return false
			})
		})
	}
}

// TestAgentTools: a worktree session gets sulky's MCP server. Its agent
// commits through it (with the trailer) and proposes a pull request that
// waits in the inbox until the person opens it (with the agent's title
// and body) or declines it; with agent_prs = "open" it opens at once.
// pr_status reports both. The main workspace gets the server too (it has
// git); sulky_tools = false gets none.
func TestAgentTools(t *testing.T) {
	e := newEnv(t)
	gh := forgetest.New()
	srv := httptest.NewServer(gh)
	defer srv.Close()
	tmp := t.TempDir()
	git := func(dir string, args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return string(out)
	}
	for _, name := range []string{"site", "auto", "plain"} {
		dir := filepath.Join(tmp, name)
		gitRepo(t, dir)
		bare := filepath.Join(tmp, name+".git")
		git(tmp, "init", "-q", "--bare", bare)
		git(dir, "remote", "add", "origin", "https://gh.test/acme/"+name+".git")
		git(dir, "remote", "set-url", "--push", "origin", bare)
		gh.SetBare(name, bare)
	}
	os.WriteFile(filepath.Join(e.layout.Home, "keys.json"), []byte(`{"forge:github":"gh-test-token"}`), 0o600)
	posted := filepath.Join(e.layout.Home, "osascript.log")
	fake := filepath.Join(e.layout.Home, "osascript")
	os.WriteFile(fake, []byte("#!/bin/sh\necho \"$@\" >> "+posted+"\n"), 0o755)
	e.extraEnv = []string{"SULKY_TEST_OSASCRIPT=" + fake, "SULKY_TEST_NOTIFY_SETTLE=300ms"}
	e.writeConfig(fmt.Sprintf(`
[notify]
macos = true

[forge.github]
api_url = %q
hosts   = ["gh.test"]

[harness.claude]
command = [%q]
auth    = "provider"

[project.web]
harness = "claude"
stop    = "ask"
[[project.web.repo]]
name = "site"
path = %q
# Claude asks before each MCP tool; this one by name.
[[project.web.policy]]
tool   = "sulky.commit"
action = "allow"

[project.auto]
harness   = "claude"
agent_prs = "open"
[[project.auto.repo]]
name = "auto"
path = %q

[project.plain]
harness     = "claude"
sulky_tools = false
[[project.plain.repo]]
name = "plain"
path = %q
`, srv.URL, fakeBin, filepath.Join(tmp, "site"), filepath.Join(tmp, "auto"), filepath.Join(tmp, "plain")))
	e.startDaemon()

	// The new turn must have ended: an earlier summary may already hold want.
	say := func(ref, text, want string) string {
		t.Helper()
		before := e.session(ref).StateSince
		e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: ref}, Text: text}, nil)
		var s store.Session
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			if s = e.session(ref); s.State == attention.AwaitingInput && s.StateSince != before && strings.Contains(s.LastSummary, want) {
				return s.LastSummary
			}
		}
		t.Fatalf("%s: want %q in the summary, have %q (%s)", ref, want, s.LastSummary, s.State)
		return ""
	}
	start := func(ref string) store.Workspace {
		var w store.Workspace
		if strings.Contains(ref, "/") {
			p, n, _ := strings.Cut(ref, "/")
			e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: p, Name: n}, &w)
		}
		e.must(api.MSessionStart, api.SessionStartParams{Workspace: ref, Prompt: "hello"}, nil)
		e.waitSummary(ref, "echo: hello")
		return w
	}

	a := start("web/a")
	say("web/a", "MCP", "mcp=sulky")
	// A policy allows sulky's commit tool by name (Claude's
	// mcp__sulky__commit); its other tools still ask.
	say("web/a", "PERMIT:mcp:sulky.commit", "permission: allow")
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/a"}, Text: "PERMIT:mcp:sulky.pull_request"}, nil)
	ap := e.waitApproval("web/a")
	// The UIs word it as sulky's call, without its "{}" (issue #48).
	if ap.Title != "sulky: pull_request" || ap.MCP != "sulky.pull_request" || ap.Detail != "" {
		t.Fatalf("approval for another tool: %+v", ap)
	}
	e.must(api.MApprovalDecide, api.ApprovalDecideParams{ID: ap.ID, Decision: "reject_once"}, nil)
	e.waitSummary("web/a", "permission: reject")
	var aps []store.Approval
	e.must(api.MApprovalList, api.ApprovalListParams{Session: e.session("web/a").ID, All: true}, &aps)
	byPolicy := false
	for _, x := range aps {
		byPolicy = byPolicy || (x.Title == "sulky: commit" && x.DecidedBy == "policy")
	}
	if !byPolicy {
		t.Fatalf("the commit tool was not allowed by the policy: %+v", aps)
	}
	say("web/a", `MCPCALL:sulky.pull_request {"title":"too early"}`, "mcp error: no commits")
	os.WriteFile(filepath.Join(a.Repos[0].Path, "f.txt"), []byte("x\n"), 0o644)
	say("web/a", `MCPCALL:sulky.commit {"message":"agent change"}`, "web/site: committed")
	if m := git(a.Repos[0].Path, "log", "-1", "--format=%B"); !strings.Contains(m, "agent change\n\nAssisted-by: Claude Fake A") {
		t.Fatalf("agent commit message %q", m)
	}
	say("web/a", `MCPCALL:sulky.pull_request {"title":"agent pr","body":"why it changed","draft":true}`, "mcp ok: Proposed the pull request")
	if len(gh.Pulls("site")) != 0 {
		t.Fatal("a proposal opened a pull request")
	}
	proposal := func(ref string) *api.InboxEntry {
		for _, x := range e.inboxAll() {
			if x.Workspace == ref && x.Review != nil && x.Review.Kind == api.ReviewPRProposed {
				return &x
			}
		}
		return nil
	}
	if p := proposal("web/a"); p == nil || p.Review.Title != "agent pr" || p.Review.Body != "why it changed" || !p.Review.Draft || p.SessionID == "" {
		t.Fatalf("proposal in the inbox: %+v", p)
	}
	for _, x := range e.inbox() {
		if x.Review != nil && x.Review.Kind == api.ReviewPRProposed {
			t.Fatal("a proposal in the inbox of older clients")
		}
	}
	say("web/a", `MCPCALL:sulky.pr_status {}`, `proposed, waiting for the person: "agent pr"`)
	// The person hears of it (after the settle, like a waiting session).
	e.eventually(10*time.Second, "a notification of the pull request proposal", func() bool {
		b, _ := os.ReadFile(posted)
		return strings.Contains(string(b), `display notification "Pull request proposed: agent pr" with title "sulky · web/a"`)
	})

	// The person opens it: the agent's title, body and draft flag.
	var pr api.WorkspacePRResult
	e.must(api.MWorkspacePR, api.WorkspacePRParams{Workspace: "web/a"}, &pr)
	if p := gh.Pulls("site"); len(p) != 1 || p[0]["title"] != "agent pr" || p[0]["body"] != "why it changed" || p[0]["draft"] != true {
		t.Fatalf("opened from the proposal: %v", p)
	}
	if proposal("web/a") != nil {
		t.Fatal("the proposal stays after the pull request opened")
	}
	say("web/a", `MCPCALL:sulky.pr_status {}`, "web/site (sulky/a): #1 https://gh.test/acme/site/pull/1, open")

	// Declined: acknowledge removes it.
	b := start("web/b")
	os.WriteFile(filepath.Join(b.Repos[0].Path, "g.txt"), []byte("y\n"), 0o644)
	say("web/b", `MCPCALL:sulky.commit {"message":"other change"}`, "committed")
	say("web/b", `MCPCALL:sulky.pull_request {"title":"not wanted"}`, "Proposed")
	p := proposal("web/b")
	if p == nil {
		t.Fatal("no proposal of web/b")
	}
	// A reason goes only with a declined proposal, and to its agent.
	if err := e.call(api.MInboxAcknowledge, api.InboxEntryParams{Entry: "session:" + e.session("web/b").ID, Reason: "no"}, nil); err == nil || !strings.Contains(err.Error(), "reason") {
		t.Fatalf("a reason for an entry that is no proposal: %v", err)
	}
	e.must(api.MInboxAcknowledge, api.InboxEntryParams{Entry: p.ID, Reason: " one change per pull request "}, nil)
	if proposal("web/b") != nil || len(gh.Pulls("site")) != 1 {
		t.Fatal("declined proposal still there, or opened")
	}
	e.waitSummary("web/b", `echo: I declined your pull request proposal "not wanted". Reason: one change per pull request`)

	// agent_prs = "open": pushed and opened at once.
	c := start("auto/c")
	os.WriteFile(filepath.Join(c.Repos[0].Path, "h.txt"), []byte("z\n"), 0o644)
	say("auto/c", `MCPCALL:sulky.commit {"message":"auto change"}`, "committed")
	say("auto/c", `MCPCALL:sulky.pull_request {"title":"auto pr"}`, "mcp ok: auto/auto: opened #1 https://gh.test/acme/auto/pull/1")
	if p := gh.Pulls("auto"); len(p) != 1 || p[0]["title"] != "auto pr" {
		t.Fatalf("opened at once: %v", p)
	}

	// The main workspace has the tools too (it has git); no server with
	// sulky_tools = false.
	start("web")
	say("web", "MCP", "mcp=sulky")
	start("plain/d")
	say("plain/d", "MCP", "mcp=")
	if s := e.session("plain/d"); s.LastSummary != "mcp=" {
		t.Fatalf("sulky_tools = false: %q", s.LastSummary)
	}
}

// rejectedSetup is movedSetup for an agent whose commits and pull request
// proposals go through sulky's tools; say sends it a prompt and waits for
// that turn to end with a summary that contains want (the turn before may
// have ended with the same words).
func rejectedSetup(t *testing.T) (m *movedEnv, say func(text, want string)) {
	m = movedSetup(t, true, `
[[project.web.policy]]
tool   = "sulky.commit"
action = "allow"
[[project.web.policy]]
tool   = "sulky.pull_request"
action = "allow"
`)
	var w store.Workspace
	m.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "a"}, &w)
	m.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/a", Prompt: "hello"}, nil)
	m.waitSummary("web/a", "echo: hello")
	say = func(text, want string) {
		t.Helper()
		before := m.session("web/a").StateSince
		m.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/a"}, Text: text}, nil)
		m.eventually(20*time.Second, "the agent says "+want, func() bool {
			s := m.session("web/a")
			return s.State == attention.AwaitingInput && s.StateSince != before && strings.Contains(s.LastSummary, want)
		})
	}
	return m, say
}

// proposalEntry is the inbox entry of web/a's proposed pull request.
func (e *env) proposalEntry() (api.InboxEntry, bool) {
	e.t.Helper()
	for _, x := range e.inboxAll() {
		if x.Workspace == "web/a" && x.Review != nil && x.Review.Kind == api.ReviewPRProposed {
			return x, true
		}
	}
	return api.InboxEntry{}, false
}

// TestProposalPushRejected: when the person opens an agent's proposed pull
// request and origin refuses the push because its branch has commits the
// branch does not, the error says how many and why (someone else pushed, or
// the branch was rewritten after its first push), the proposal stays with
// that failure for every client, and inbox.send_back tells the agent what
// to do. Nothing is forced.
func TestProposalPushRejected(t *testing.T) {
	open := func(t *testing.T, m *movedEnv) *api.Error {
		t.Helper()
		err := m.call(api.MWorkspacePR, api.WorkspacePRParams{Workspace: "web/a"}, nil)
		ae, ok := err.(*api.Error)
		if !ok || ae.Msg == nil || ae.Msg.ID != msg.PushRejected {
			t.Fatalf("open: want push_rejected, got %#v", err)
		}
		return ae
	}
	commit := func(t *testing.T, m *movedEnv, say func(string, string), file string) {
		t.Helper()
		os.WriteFile(filepath.Join(m.siteRepo("web/a").Path, file), []byte(file+"\n"), 0o644)
		say(`MCPCALL:sulky.commit {"message":"agent `+file+`"}`, "committed")
	}
	propose := func(say func(string, string)) {
		say(`MCPCALL:sulky.pull_request {"title":"agent pr","body":"why"}`, "Proposed the pull request")
	}

	t.Run("someone else pushed", func(t *testing.T) {
		m, say := rejectedSetup(t)
		commit(t, m, say, "one.txt")
		m.must(api.MWorkspacePush, api.WorkspaceRef{Workspace: "web/a"}, nil)
		branch := m.siteRepo("web/a").Branch
		other := m.pushOther(branch, "theirs.txt")
		commit(t, m, say, "two.txt")
		propose(say)

		ae := open(t, m)
		if a := ae.Msg.Args; a["repo"] != "web/site" || a["branch"] != branch || a["commits"] != "1" || a["cause"] != "moved" {
			t.Fatalf("args: %v", a)
		}
		want := "push rejected in web/site: origin/" + branch + " has 1 commit that is not here – someone else pushed"
		if ae.Message != want {
			t.Fatalf("message %q, want %q", ae.Message, want)
		}
		if got := strings.TrimSpace(m.git(m.bare, "rev-parse", branch)); got != other {
			t.Fatalf("origin's branch moved to %s, want %s: the push was forced", got, other)
		}

		x, ok := m.proposalEntry()
		if !ok {
			t.Fatal("the proposal left the inbox")
		}
		if x.LastError != want || x.LastErrorMessage == nil || x.LastErrorMessage.ID != msg.PushRejected || x.Review.SentBackAt != 0 {
			t.Fatalf("entry: %+v", x)
		}

		var res api.InboxResult
		m.must(api.MInboxSendBack, api.InboxSendBackParams{Entry: x.ID}, &res)
		m.eventually(20*time.Second, "the agent hears the failure", func() bool {
			s := m.session("web/a")
			return s.State == attention.AwaitingInput && strings.Contains(s.LastSummary, "has 1 commit your branch does not have (someone else pushed them)")
		})
		if x, _ := m.proposalEntry(); x.Review == nil || x.Review.SentBackAt == 0 || x.LastError != want {
			t.Fatalf("after send_back: %+v", x)
		}

		propose(say) // the agent proposes again: the old failure is gone
		if x, ok := m.proposalEntry(); !ok || x.LastError != "" || x.LastErrorMessage != nil || x.Review.SentBackAt != 0 {
			t.Fatalf("after a new proposal: %+v", x)
		}
		err := m.call(api.MInboxSendBack, api.InboxSendBackParams{Entry: x.ID}, nil)
		if ae, ok := err.(*api.Error); !ok || ae.Code != acp.CodeInvalidParams {
			t.Fatalf("send_back without a failure: %#v", err)
		}
		err = m.call(api.MInboxSendBack, api.InboxSendBackParams{Entry: "session:" + m.session("web/a").ID}, nil)
		if ae, ok := err.(*api.Error); !ok || ae.Code != acp.CodeInvalidParams {
			t.Fatalf("send_back of another entry: %#v", err)
		}
	})

	t.Run("branch rewritten", func(t *testing.T) {
		m, say := rejectedSetup(t)
		commit(t, m, say, "one.txt")
		m.must(api.MWorkspacePush, api.WorkspaceRef{Workspace: "web/a"}, nil)
		r := m.siteRepo("web/a")
		m.git(r.Path, "commit", "-q", "--amend", "-m", "agent one, reworded")
		propose(say)

		ae := open(t, m)
		if a := ae.Msg.Args; a["commits"] != "1" || a["cause"] != "rewritten" {
			t.Fatalf("args: %v", a)
		}
		if !strings.HasSuffix(ae.Message, "has 1 commit that is not here – the branch was rebased or amended after it was pushed") {
			t.Fatalf("message %q", ae.Message)
		}
		x, _ := m.proposalEntry()
		var res api.InboxResult
		m.must(api.MInboxSendBack, api.InboxSendBackParams{Entry: x.ID}, &res)
		m.eventually(20*time.Second, "the agent hears the failure", func() bool {
			s := m.session("web/a")
			return s.State == attention.AwaitingInput && strings.Contains(s.LastSummary, "has 1 commit your branch does not have (they look like an earlier version")
		})
	})
}
