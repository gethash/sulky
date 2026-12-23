package daemon_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// historyEnv is a project "web" with one repo "site" on main.
func historyEnv(t *testing.T, extraEnv ...string) (*env, string) {
	t.Helper()
	e := newEnv(t)
	e.extraEnv = extraEnv
	repo := filepath.Join(t.TempDir(), "site")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "site"
path = %q
`, fakeBin, repo))
	e.startDaemon()
	return e, repo
}

// commitFile commits a new file in dir; trailers are added as the message's
// last paragraph.
func commitFile(t *testing.T, dir, name, subject string, trailers ...string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(name+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", name)
	msg := subject
	if len(trailers) > 0 {
		msg += "\n\n" + strings.Join(trailers, "\n")
	}
	gitIn(t, dir, "commit", "-qm", msg)
}

func (e *env) history(q api.WorkspaceHistoryParams) []api.RepoHistory {
	e.t.Helper()
	var res []api.RepoHistory
	e.must(api.MWorkspaceHistory, q, &res)
	return res
}

func sameSet(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

func subjects(h api.RepoHistory) []string {
	var out []string
	for _, c := range h.Commits {
		out = append(out, c.Subject)
	}
	return out
}

// TestWorkspaceHistory: workspace.history gives a workspace's commit log
// per repo with a graph, ref chips, the position against the base and the
// session behind each commit, as resolved from its trailers: a known
// session by title, harness and the seq of its turn, an unknown one flagged
// and never guessed at. What the base gained says who landed it; pages
// follow their cursor; main and archived workspaces read like the rest.
func TestWorkspaceHistory(t *testing.T) {
	e, repo := historyEnv(t)
	var feat, other store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &feat)
	// A session with one finished turn, in the workspace that will land its commit.
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "other", Prompt: "hi"}, &other)
	e.waitSession("web/other")
	e.waitSummary("web/other", "echo: hi")
	var sess store.Session
	var ctxh api.SessionContextHistoryResult
	e.eventually(10*time.Second, "the turn is recorded", func() bool {
		ctxh = api.SessionContextHistoryResult{}
		e.must(api.MSessionContextHistory, api.Target{Workspace: "web/other"}, &ctxh)
		sess = ctxh.Session
		return len(ctxh.Turns) == 1
	})

	fdir, odir := feat.Repos[0].Path, other.Repos[0].Path
	commitFile(t, fdir, "a.txt", "add a")
	commitFile(t, fdir, "b.txt", "add b")

	// The workspace's own commits against its base.
	h := e.history(api.WorkspaceHistoryParams{Workspace: "web/feat"})
	if len(h) != 1 {
		t.Fatalf("history: %+v", h)
	}
	r := h[0]
	if r.Repo != feat.Repos[0].RepoID || r.Branch != feat.Repos[0].Branch || r.Base != "main" || r.State != workspace.LogStateOK || r.Error != "" ||
		r.AheadBase != 2 || r.BehindBase != 0 || r.Upstream != "" || r.AheadUpstream != nil || r.NextCursor != "" || r.PR != 0 ||
		!reflect.DeepEqual(subjects(r), []string{"add b", "add a"}) {
		t.Fatalf("branch history: %+v", r)
	}
	if c := r.Commits[0]; c.Attribution != nil || len(c.Parents) != 1 || c.Graph.Lane != 0 || len(c.Refs) != 1 || c.Refs[0].Name != r.Branch || c.Refs[0].Kind != workspace.RefHead {
		t.Fatalf("newest commit: %+v", c)
	}

	// The other workspace commits for its session, then main takes it in
	// (a fast-forward): feat is behind by three commits.
	commitFile(t, odir, "c1.txt", "by the session", "Sulky-Session: "+sess.ID, "Sulky-Turn: 1")
	commitFile(t, odir, "c2.txt", "by a stranger", "Sulky-Session: s-no-such-session", "Sulky-Turn: 3")
	commitFile(t, odir, "c3.txt", "in the running turn", "Sulky-Session: "+sess.ID, "Sulky-Turn: 2")
	gitIn(t, repo, "merge", "--ff-only", other.Repos[0].Branch)

	h = e.history(api.WorkspaceHistoryParams{Workspace: "web/feat", Scope: api.HistoryBase})
	r = h[0]
	if r.BehindBase != 3 || r.AheadBase != 2 || r.MergeBase == "" {
		t.Fatalf("position: %+v", r)
	}
	// Topological order: the two lines run one after the other.
	all := subjects(r)
	want := []string{"in the running turn", "by a stranger", "by the session", "add b", "add a", "init"}
	if !sameSet(all, want) {
		t.Fatalf("base scope: %v, want the branch's, the incoming and the base's older ones", all)
	}
	by := map[string]api.HistoryCommit{}
	for _, c := range r.Commits {
		by[c.Subject] = c
	}
	for _, s := range []string{"in the running turn", "by a stranger", "by the session"} {
		if !by[s].Incoming || !by[s].OnBase {
			t.Errorf("%s: incoming %v on base %v", s, by[s].Incoming, by[s].OnBase)
		}
	}
	if by["add b"].Incoming || by["add b"].OnBase || !by["init"].OnBase || by["init"].Incoming {
		t.Errorf("marks: %+v %+v", by["add b"], by["init"])
	}
	// The workspace shows the title its agent reported until a person sets one.
	wantTitle := e.workspace("web/other").Title
	s1 := by["by the session"].Attribution
	if s1 == nil || s1.Unknown || s1.Session != sess.ID || s1.Turn != 1 || s1.Seq != ctxh.Turns[0].Seq || s1.StartSeq != ctxh.Turns[0].StartSeq ||
		s1.Workspace != other.ID || s1.WorkspaceRef != "web/other" || wantTitle == "" || s1.WorkspaceTitle != wantTitle || s1.Harness != "fake" || s1.Archived || s1.SessionTitle != sess.Title {
		t.Fatalf("attribution of a known session: %+v (turns %+v)", s1, ctxh.Turns)
	}
	if s1.Seq == 0 {
		t.Fatal("the turn's seq is missing")
	}
	if a := by["in the running turn"].Attribution; a == nil || a.Turn != 2 || a.Seq != 0 || a.Session != sess.ID || a.Unknown {
		t.Fatalf("a turn that has not ended: %+v", a)
	}
	if a := by["by a stranger"].Attribution; a == nil || !a.Unknown || a.Session != "s-no-such-session" || a.Turn != 3 || a.Workspace != "" || a.Harness != "" {
		t.Fatalf("an unknown session must be flagged and nothing else: %+v", a)
	}
	if a := by["add b"].Attribution; a != nil {
		t.Fatalf("a commit without a trailer is nobody's: %+v", a)
	}
	// The base's head chip sits on the newest incoming commit.
	if refs := by["in the running turn"].Refs; len(refs) == 0 {
		t.Fatalf("no ref chips on the base's head: %+v", by["in the running turn"])
	}
	// Who landed what the base gained: the known session once; the
	// stranger is not named, whatever the scope.
	for _, scope := range []string{api.HistoryBase, api.HistoryBranch, ""} {
		h = e.history(api.WorkspaceHistoryParams{Workspace: "web/feat", Scope: scope})
		if lb := h[0].LandedBy; len(lb) != 1 || lb[0].Session != sess.ID || lb[0].WorkspaceRef != "web/other" || lb[0].Unknown || lb[0].Turn != 0 || lb[0].Seq != 0 {
			t.Errorf("landed_by in scope %q: %+v", scope, lb)
		}
	}

	// Pages: a cursor belongs to one repo, and the pages join up.
	h = e.history(api.WorkspaceHistoryParams{Workspace: "web/feat", Scope: api.HistoryBase, Repo: "site", Limit: 4})
	if len(h) != 1 || len(h[0].Commits) != 4 || h[0].NextCursor == "" {
		t.Fatalf("first page: %+v", h)
	}
	first := subjects(h[0])
	if err := e.call(api.MWorkspaceHistory, api.WorkspaceHistoryParams{Workspace: "web/feat", Scope: api.HistoryBase, Cursor: h[0].NextCursor}, nil); err == nil {
		t.Fatal("a cursor without a repo")
	}
	h = e.history(api.WorkspaceHistoryParams{Workspace: "web/feat", Scope: api.HistoryBase, Repo: "site", Limit: 4, Cursor: h[0].NextCursor})
	if len(h) != 1 || h[0].NextCursor != "" || !reflect.DeepEqual(append(first, subjects(h[0])...), all) {
		t.Fatalf("second page: %+v after %v", h, first)
	}

	// Bad parameters.
	var ae *api.Error
	for _, q := range []api.WorkspaceHistoryParams{{Workspace: "web/feat", Scope: "everything"}, {Workspace: "web/feat", Repo: "nope"}, {Workspace: "web/missing"}} {
		if err := e.call(api.MWorkspaceHistory, q, nil); err == nil {
			t.Errorf("%+v: no error", q)
		} else if q.Scope != "" {
			if !errors.As(err, &ae) || ae.Code != acp.CodeInvalidParams {
				t.Errorf("%+v: %v, want invalid params", q, err)
			}
		}
	}

	// The project folder: everything main has, on the branch it has now.
	h = e.history(api.WorkspaceHistoryParams{Workspace: "web"})
	if len(h) != 1 || h[0].Branch != "main" || h[0].State != workspace.LogStateOK || h[0].Error != "" ||
		!reflect.DeepEqual(subjects(h[0]), []string{"in the running turn", "by a stranger", "by the session", "init"}) {
		t.Fatalf("main history: %+v", h)
	}
	if a := h[0].Commits[2].Attribution; a == nil || a.Session != sess.ID {
		t.Fatalf("main shows attributions too: %+v", h[0].Commits[2])
	}

	// An archived workspace is read in the project's repo folder, its
	// branch still there; one that was merged shows nothing of its own.
	commitFile(t, fdir, "d.txt", "last on feat")
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/feat"}, nil)
	h = e.history(api.WorkspaceHistoryParams{Workspace: feat.ID})
	if len(h) != 1 || h[0].Error != "" || h[0].Note != "" || h[0].Branch != feat.Repos[0].Branch ||
		!reflect.DeepEqual(subjects(h[0]), []string{"last on feat", "add b", "add a"}) {
		t.Fatalf("archived history: %+v", h)
	}
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/other", Stop: true}, nil)
	h = e.history(api.WorkspaceHistoryParams{Workspace: other.ID, Scope: api.HistoryBase, Limit: 1})
	if len(h) != 1 || len(h[0].Commits) != 1 {
		t.Fatalf("archived, base scope: %+v", h)
	}
	if a := h[0].Commits[0].Attribution; a == nil || !a.Archived || a.WorkspaceRef != "web/other" {
		t.Fatalf("the session of an archived workspace is marked: %+v", a)
	}
}

// TestRepoHistoryMirrorsRepoLog: RepoHistory repeats the fields of
// workspace.RepoLog (Go cannot embed it with another commits field), so a
// field added to one must come to the other.
func TestRepoHistoryMirrorsRepoLog(t *testing.T) {
	names := func(v any) map[string]bool {
		out := map[string]bool{}
		ty := reflect.TypeOf(v)
		for i := 0; i < ty.NumField(); i++ {
			out[strings.Split(ty.Field(i).Tag.Get("json"), ",")[0]] = true
		}
		return out
	}
	have := names(api.RepoHistory{})
	for n := range names(workspace.RepoLog{}) {
		if n == "next" {
			n = "next_cursor"
		}
		if !have[n] {
			t.Errorf("RepoHistory lacks %q of workspace.RepoLog", n)
		}
	}
}

func TestGitCheckRevisionFollowsWorkspaceAndSharedBase(t *testing.T) {
	e, repo := historyEnv(t, "SULKY_TEST_REFWATCH_POLL=50ms")
	var a, b store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "one"}, &a)
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "two"}, &b)

	checks := func() (one, two int64) {
		var status api.StatusResult
		e.must(api.MStatus, nil, &status)
		for _, row := range status.Rows {
			if row.GitCheckRevision == nil {
				t.Fatal("status omitted the Git check revision")
			}
			switch row.Workspace.ID {
			case a.ID:
				one = *row.GitCheckRevision
			case b.ID:
				two = *row.GitCheckRevision
			}
		}
		return
	}
	e.eventually(10*time.Second, "both workspaces checked", func() bool {
		one, two := checks()
		return one > 0 && two > 0
	})
	watcher, err := api.Dial(e.layout.APISocket())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { watcher.Close() })
	for _, id := range []string{a.ID, b.ID} {
		if err := watcher.Call(context.Background(), api.MWorkspaceWatch, api.WorkspaceWatchParams{Workspace: id, On: true}, nil); err != nil {
			t.Fatal(err)
		}
	}
	one, two := checks()
	commitFile(t, b.Repos[0].Path, "only-two.txt", "move the second branch")
	e.eventually(10*time.Second, "the second workspace was checked again", func() bool {
		_, next := checks()
		return next > two
	})
	if next, _ := checks(); next != one {
		t.Fatalf("the other branch advanced the first workspace revision: %d → %d", one, next)
	}

	one, two = checks()
	commitFile(t, repo, "shared.txt", "advance the common base")
	e.eventually(10*time.Second, "the base moved for both workspaces", func() bool {
		nextOne, nextTwo := checks()
		return nextOne > one && nextTwo > two
	})
}

// TestRefWatch: a connection that holds a lease on a workspace gets
// workspace.changed {"refs": ref} when a ref of its repos moves, and while
// it holds none nothing is watched: a released lease, a closed connection
// and one that is not renewed all end it. Renewing keeps it going.
func TestRefWatch(t *testing.T) {
	e, _ := historyEnv(t, "SULKY_TEST_REFWATCH_POLL=50ms", "SULKY_TEST_REFWATCH_LEASE=700ms")
	var feat store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &feat)
	dir := feat.Repos[0].Path
	n := 0
	commit := func() {
		n++
		commitFile(t, dir, fmt.Sprintf("f%d.txt", n), fmt.Sprintf("commit %d", n))
	}
	dial := func() *api.Client {
		t.Helper()
		c, err := api.Dial(e.layout.APISocket())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	watch := func(c *api.Client, on bool) {
		t.Helper()
		if err := c.Call(context.Background(), api.MWorkspaceWatch, api.WorkspaceWatchParams{Workspace: "web/feat", On: on}, nil); err != nil {
			t.Fatal(err)
		}
	}
	// obs holds no lease: it only watches the events every client gets.
	obs := dial()
	if err := obs.Call(context.Background(), api.MSubscribe, api.SubscribeParams{Topics: []string{"all"}}, nil); err != nil {
		t.Fatal(err)
	}
	// refs counts (and takes off the channel) the refs events seen so far.
	refs := func() int {
		got := 0
		for {
			select {
			case ev := <-obs.Events:
				if m, ok := ev.Data.(map[string]any); ok && ev.Type == "workspace.changed" && m["refs"] == "web/feat" && ev.WorkspaceID == feat.ID {
					got++
				}
			default:
				return got
			}
		}
	}
	// quiet: no refs event within a window of many polls and the debounce.
	quiet := func(what string) {
		t.Helper()
		time.Sleep(900 * time.Millisecond)
		if got := refs(); got != 0 {
			t.Fatalf("%s: %d refs events without a lease", what, got)
		}
	}
	// moves: a commit while the watch is on is reported.
	moves := func(what string) {
		t.Helper()
		commit()
		e.eventually(10*time.Second, what+": no refs event", func() bool { return refs() > 0 })
	}

	// A lease, a commit, an event; the status' ahead follows (kickGit).
	a := dial()
	watch(a, true)
	moves("leased")
	e.eventually(10*time.Second, "the status follows the commit", func() bool {
		w := e.workspace("web/feat")
		return len(w.Repos) == 1 && w.Repos[0].Ahead == n
	})

	// Released: nothing is watched. Taken again: the baseline is the state
	// at that moment, a commit after it is reported.
	watch(a, false)
	commit()
	quiet("released")
	watch(a, true)
	moves("leased again")

	// A closed connection takes its lease with it.
	a.Close()
	e.eventually(5*time.Second, "the connection is gone", func() bool {
		select {
		case <-a.Done():
			return true
		default:
			return false
		}
	})
	time.Sleep(300 * time.Millisecond) // the daemon notices the close
	commit()
	quiet("closed connection")

	// A lease nobody renews ends by itself.
	b := dial()
	watch(b, true)
	time.Sleep(1200 * time.Millisecond) // past the lease (700 ms) and a poll
	commit()
	quiet("expired lease")

	// Renewing keeps it: past the lease's length, still watched.
	c := dial()
	watch(c, true)
	for i := 0; i < 6; i++ {
		time.Sleep(250 * time.Millisecond)
		watch(c, true)
	}
	moves("renewed lease")

	// An archived workspace has nothing to watch and nothing to refuse.
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/feat"}, nil)
	if err := c.Call(context.Background(), api.MWorkspaceWatch, api.WorkspaceWatchParams{Workspace: feat.ID, On: true}, nil); err != nil {
		t.Fatalf("watch of an archived workspace: %v", err)
	}
}

// TestDiffCommitAgainst: scope commit compares a commit with the
// merge-base of the base (all the branch did up to it), with the branch's
// upstream or with another commit instead of its parent; against needs
// scope commit, and what does not resolve is not found, never guessed.
func TestDiffCommitAgainst(t *testing.T) {
	e, repo := historyEnv(t)
	var feat store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &feat)
	dir := feat.Repos[0].Path
	commitFile(t, dir, "a.txt", "add a")
	a := strings.TrimSpace(gitIn(t, dir, "rev-parse", "HEAD"))
	commitFile(t, dir, "b.txt", "add b")
	b := strings.TrimSpace(gitIn(t, dir, "rev-parse", "HEAD"))
	commitFile(t, repo, "m.txt", "on main") // main moves on: not part of the branch's work

	files := func(q api.WorkspaceDiffParams) []string {
		t.Helper()
		q.Workspace, q.Scope = "web/feat", api.DiffCommit
		var diffs []workspace.RepoDiff
		e.must(api.MWorkspaceDiff, q, &diffs)
		if len(diffs) != 1 {
			t.Fatalf("%+v: %+v", q, diffs)
		}
		return diffs[0].Files
	}
	if got := files(api.WorkspaceDiffParams{Commit: b}); !sameSet(got, []string{"b.txt"}) {
		t.Fatalf("against its parent: %v", got)
	}
	if got := files(api.WorkspaceDiffParams{Commit: b, Against: api.AgainstBase, Patch: true}); !sameSet(got, []string{"a.txt", "b.txt"}) {
		t.Fatalf("against the base: %v, want what the branch did up to b", got)
	}
	if got := files(api.WorkspaceDiffParams{Commit: b, Against: a[:8]}); !sameSet(got, []string{"b.txt"}) {
		t.Fatalf("against a commit: %v", got)
	}
	var ae *api.Error
	if err := e.call(api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: "web/feat", Scope: api.DiffCommit, Commit: b, Against: api.AgainstUpstream}, nil); !errors.As(err, &ae) || ae.Code != api.CodeNotFound || !strings.Contains(ae.Message, "no upstream") {
		t.Fatalf("against an upstream the branch lacks: %v", err)
	}
	// With main as its upstream: the branch's commit against main's tip.
	gitIn(t, dir, "branch", "--set-upstream-to=main")
	if got := files(api.WorkspaceDiffParams{Commit: b, Against: api.AgainstUpstream}); !sameSet(got, []string{"a.txt", "b.txt", "m.txt"}) {
		t.Fatalf("against the upstream: %v", got)
	}
	for _, q := range []api.WorkspaceDiffParams{
		{Workspace: "web/feat", Scope: api.DiffBase, Against: api.AgainstBase},
		{Workspace: "web/feat", Scope: api.DiffCommit, Commit: b, Against: "--all"},
	} {
		if err := e.call(api.MWorkspaceDiff, q, nil); !errors.As(err, &ae) || ae.Code != acp.CodeInvalidParams {
			t.Errorf("%+v: %v, want invalid params", q, err)
		}
	}
	if err := e.call(api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: "web/feat", Scope: api.DiffCommit, Commit: b, Against: "deadbeef"}, nil); !errors.As(err, &ae) || ae.Code != api.CodeNotFound {
		t.Fatalf("against a commit nobody has: %v", err)
	}

	// The web address of a commit follows origin; without one there is none.
	if h := e.history(api.WorkspaceHistoryParams{Workspace: "web/feat"}); h[0].CommitURL != "" {
		t.Fatalf("a repo without origin has a commit URL: %q", h[0].CommitURL)
	}
	gitIn(t, repo, "remote", "add", "origin", "git@github.com:acme/site.git")
	if h := e.history(api.WorkspaceHistoryParams{Workspace: "web/feat"}); h[0].CommitURL != "https://github.com/acme/site/commit/" {
		t.Fatalf("commit URL: %q", h[0].CommitURL)
	}
}
