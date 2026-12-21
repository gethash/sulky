package daemon_test

import (
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/forge/forgetest"
	"github.com/gethash/sulky/internal/store"
)

// TestForgeTokenCached: the resolved token is kept for forgeTokenTTL, so
// a burst of forge calls reads the keychain once and a keychain change
// shows within the TTL, not at once. A login (forge.set_token) drops the
// answer, so the new token shows at once.
func TestForgeTokenCached(t *testing.T) {
	e := newEnv(t)
	gh := forgetest.New()
	srv := httptest.NewServer(gh)
	defer srv.Close()
	keyfile := filepath.Join(e.layout.Home, "keys.json")
	os.WriteFile(keyfile, []byte(`{"forge:github":"`+forgetest.Token+`"}`), 0o600)
	e.writeConfig(fmt.Sprintf(`
[forge.github]
api_url = %q
hosts   = ["gh.test"]
`, srv.URL))
	e.startDaemon()

	var fs api.ForgeStatusResult
	e.must(api.MForgeStatus, nil, &fs)
	if fs.User != forgetest.User || fs.TokenSource != "keychain" || fs.Error != "" {
		t.Fatalf("forge status: %+v", fs)
	}
	// The token is cached: the keychain now holds another token, but the
	// answer of the first status is still used.
	os.WriteFile(keyfile, []byte(`{"forge:github":"rotated"}`), 0o600)
	fs = api.ForgeStatusResult{}
	e.must(api.MForgeStatus, nil, &fs)
	if fs.User != forgetest.User || fs.Error != "" {
		t.Fatalf("the cached token must still be used: %+v", fs)
	}
	// A login drops the cache: the status reads the keychain again. The
	// fake forge only knows gh-test-token, so the rotated one is refused
	// — which proves the cache was dropped, not used.
	fs = api.ForgeStatusResult{}
	e.must(api.MForgeSetToken, api.ForgeTokenParams{Forge: "github", Token: "rotated"}, &fs)
	if fs.User != "" || fs.Error == "" {
		t.Fatalf("the login must show at once: %+v", fs)
	}
}

// TestPersonSeesMergeAfterPoll: the pull request poll sees an open pull
// request and remembers it (prSeen), so the auto-archive sweep right after
// it does not ask the forge again; what the person asks for (the landed
// list, prune) still asks live and sees a merge that happened since. The daemon is
// restarted so the poll that runs at its start is the one that sees the
// pull request, and the long check interval keeps that the only poll.
func TestPersonSeesMergeAfterPoll(t *testing.T) {
	e := newEnv(t)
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
	git(site, "add", ".")
	git(site, "commit", "-qm", "index")
	bare := filepath.Join(tmp, "origin.git")
	gh.SetBare("site", bare)
	git(tmp, "init", "-q", "--bare", bare)
	git(site, "remote", "add", "origin", "https://gh.test/acme/site.git")
	git(site, "remote", "set-url", "--push", "origin", bare)

	os.WriteFile(filepath.Join(e.layout.Home, "keys.json"), []byte(`{"forge:github":"`+forgetest.Token+`"}`), 0o600)
	e.writeConfig(fmt.Sprintf(`
[notify]
macos = false

[forge.github]
api_url = %q
hosts   = ["gh.test"]

[harness.fake]
command = [%q]
auth    = "provider"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "site"
path = %q
`, srv.URL, fakeBin, site))
	// Only the poll that runs when the daemon starts asks the forge.
	e.extraEnv = []string{"SULKY_TEST_PR_CHECK=1h"}
	e.startDaemon()

	var a store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "a"}, &a)
	os.WriteFile(filepath.Join(a.Path, "index.html"), []byte("from a\n"), 0o644)
	var cr api.WorkspaceCommitResult
	e.must(api.MWorkspaceCommit, api.WorkspaceCommitParams{Workspace: "web/a", Message: "Rework index"}, &cr)
	var pr api.WorkspacePRResult
	e.must(api.MWorkspacePR, api.WorkspacePRParams{Workspace: "web/a"}, &pr)
	if len(pr.PRs) != 1 || !pr.PRs[0].Created || pr.PRs[0].Number != 1 {
		t.Fatalf("pr: %+v", pr)
	}

	// Restart: the poll that runs at the start of the new daemon sees the
	// open pull request. It records its mergeable state (pr_mergeable),
	// which it writes after remembering the state (prSeen), so the poll
	// is done — and prSeen holds — when that shows. The next poll is an
	// hour away.
	e.stopDaemon()
	e.startDaemon()
	e.eventually(10*time.Second, "the poll processed the pull request", func() bool {
		return e.workspace("web/a").Repos[0].PRMergeable != nil
	})
	// The pull request merges right after that poll. What the person
	// asks for asks the forge live: the landed list and the prune
	// report show the merge although the poll saw it open moments ago.
	gh.SetMerged(true)
	before := gh.GetPRRequests()
	var wss []store.Workspace
	e.must(api.MWorkspaceList, api.WorkspaceListParams{Project: "web", Landed: true}, &wss)
	landed := false
	for _, w := range wss {
		if w.Name == "a" {
			landed = w.Repos[0].Landed && w.Repos[0].LandedBy == "pr"
		}
	}
	if !landed {
		t.Fatalf("web/a not landed by its pull request after the merge: %+v", wss)
	}
	var pres api.WorkspacePruneResult
	e.must(api.MWorkspacePrune, api.WorkspacePruneParams{}, &pres)
	if len(pres.Items) != 1 || pres.Items[0].Reason != "pull request merged" {
		t.Fatalf("prune: %+v", pres)
	}
	if got := gh.GetPRRequests(); got == before {
		t.Fatalf("the person's requests did not ask the forge: %d requests", got)
	}
}
