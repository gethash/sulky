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

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/forge/forgetest"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
)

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
