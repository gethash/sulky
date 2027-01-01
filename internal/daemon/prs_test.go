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
)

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
