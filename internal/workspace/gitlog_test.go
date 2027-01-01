package workspace

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/gethash/sulky/internal/store"
)

// commitFile writes a file and commits it with msg; it returns the new id.
func commitFile(t *testing.T, dir, name, content, msg string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "add", name)
	run(t, dir, "commit", "-qm", msg)
	return revParse(t, dir, "HEAD")
}

func revParse(t *testing.T, dir, rev string) string {
	t.Helper()
	return strings.TrimSpace(run(t, dir, "rev-parse", rev))
}

func subjects(cs []LogCommit) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Subject)
	}
	return out
}

func chipsOf(c LogCommit) []string {
	var out []string
	for _, r := range c.Refs {
		out = append(out, r.Kind+":"+r.Name)
	}
	return out
}

// mainRepo is a repo whose project folder is the workspace (Branch "": the
// branch checked out there).
func mainRepo(t *testing.T) (string, store.WorkspaceRepo) {
	t.Helper()
	dir := t.TempDir()
	gitInit(t, dir)
	return dir, store.WorkspaceRepo{RepoID: "p/r", Path: dir}
}

func TestLogLinearWorktreeBranch(t *testing.T) {
	t.Parallel()
	repo, r := worktreeRepo(t)
	root := revParse(t, repo, "trunk")
	commitFile(t, r.Path, "a.txt", "1\n", "one")
	commitFile(t, r.Path, "b.txt", "2\n", "two")
	tipID := commitFile(t, r.Path, "c.txt", "3\n", "three")

	l := Log(t.Context(), r, LogOpts{})
	if l.Error != "" || l.State != LogStateOK || l.Shallow {
		t.Fatalf("log: %+v", l)
	}
	if got := subjects(l.Commits); !slices.Equal(got, []string{"three", "two", "one"}) {
		t.Fatalf("subjects %v: the branch's own commits, newest first", got)
	}
	if l.Branch != "sulky/x" || l.Base != "trunk" || l.MergeBase != root || l.AheadBase != 3 || l.BehindBase != 0 {
		t.Fatalf("position: %+v", l)
	}
	if l.Upstream != "" || l.AheadUpstream != nil || l.BehindUpstream != nil {
		t.Fatalf("no upstream must stay nil, not 0: %+v", l)
	}
	if l.Next != "" {
		t.Fatalf("next %q at the end", l.Next)
	}
	c := l.Commits[0]
	if c.SHA != tipID || len(c.Parents) != 1 || c.Author == "" || c.AuthorEmail == "" || c.Time == 0 || c.CommitTime == 0 {
		t.Fatalf("commit: %+v", c)
	}
	if got := chipsOf(c); !slices.Equal(got, []string{"head:sulky/x"}) {
		t.Fatalf("chips of the tip: %v", got)
	}
	for i, c := range l.Commits {
		if c.Graph.Lane != 0 || c.Graph.Lanes != 1 || c.Incoming || c.OnBase {
			t.Fatalf("row %d of a linear branch: %+v", i, c)
		}
	}
	if c.Session != "" || c.Turn != 0 || len(c.AssistedBy) != 0 {
		t.Fatalf("a commit without trailers has no session: %+v", c)
	}
}

func TestLogStates(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		setup func(t *testing.T) store.WorkspaceRepo
		check func(t *testing.T, l RepoLog)
	}{
		{"detached", func(t *testing.T) store.WorkspaceRepo {
			dir, r := mainRepo(t)
			commitFile(t, dir, "a.txt", "1\n", "one")
			run(t, dir, "checkout", "-q", "--detach", "HEAD")
			commitFile(t, dir, "b.txt", "2\n", "two")
			return r
		}, func(t *testing.T, l RepoLog) {
			if l.State != LogStateDetached || l.Branch != "" || len(l.Commits) != 3 {
				t.Fatalf("detached: %+v", l)
			}
			if got := chipsOf(l.Commits[0]); !slices.Equal(got, []string{"head:HEAD"}) {
				t.Fatalf("chips %v: HEAD marks the detached tip", got)
			}
		}},
		{"empty repo", func(t *testing.T) store.WorkspaceRepo {
			dir := t.TempDir()
			run(t, dir, "init", "-q", "-b", "trunk")
			return store.WorkspaceRepo{RepoID: "p/r", Path: dir}
		}, func(t *testing.T, l RepoLog) {
			if l.State != LogStateEmpty || l.Error != "" || l.Branch != "trunk" || l.Commits == nil || len(l.Commits) != 0 {
				t.Fatalf("empty: %+v", l)
			}
		}},
		{"empty repo with a branch named", func(t *testing.T) store.WorkspaceRepo {
			dir := t.TempDir()
			run(t, dir, "init", "-q", "-b", "trunk")
			return store.WorkspaceRepo{RepoID: "p/r", Path: dir, Branch: "trunk", Base: "trunk"}
		}, func(t *testing.T, l RepoLog) {
			if l.State != LogStateEmpty || l.Error != "" {
				t.Fatalf("empty: %+v", l)
			}
		}},
		{"shallow clone", func(t *testing.T) store.WorkspaceRepo {
			tmp := t.TempDir()
			src := filepath.Join(tmp, "src")
			os.MkdirAll(src, 0o755)
			gitInit(t, src)
			commitFile(t, src, "a.txt", "1\n", "one")
			commitFile(t, src, "a.txt", "2\n", "two")
			clone := filepath.Join(tmp, "clone")
			run(t, tmp, "clone", "-q", "--depth", "1", "file://"+src, clone)
			return store.WorkspaceRepo{RepoID: "p/r", Path: clone}
		}, func(t *testing.T, l RepoLog) {
			if !l.Shallow || l.Error != "" || l.State != LogStateOK || len(l.Commits) != 1 {
				t.Fatalf("shallow: %+v", l)
			}
			// The cut-off parent is not in the repo: no line runs to it.
			if g := l.Commits[0].Graph; len(g.Edges) != 0 || g.Lanes != 1 {
				t.Fatalf("graph of the shallow root: %+v", g)
			}
		}},
		{"missing branch", func(t *testing.T) store.WorkspaceRepo {
			dir, r := mainRepo(t)
			commitFile(t, dir, "a.txt", "1\n", "one")
			r.Branch = "gone"
			return r
		}, func(t *testing.T, l RepoLog) {
			if l.Error == "" {
				t.Fatalf("a branch that does not exist is an error: %+v", l)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.check(t, Log(t.Context(), tt.setup(t), LogOpts{}))
		})
	}
}

func TestLogUpstream(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	bare := filepath.Join(tmp, "origin.git")
	run(t, tmp, "init", "-q", "--bare", "-b", "trunk", bare)
	a := filepath.Join(tmp, "a")
	run(t, tmp, "clone", "-q", bare, a)
	commitFile(t, a, "f.txt", "1\n", "one")
	run(t, a, "push", "-q", "origin", "HEAD:trunk")
	run(t, a, "branch", "-q", "--set-upstream-to=origin/trunk", "trunk")
	b := filepath.Join(tmp, "b")
	run(t, tmp, "clone", "-q", bare, b)
	// a is one ahead; b pushes two that a fetches: two behind.
	local := commitFile(t, a, "f.txt", "2\n", "local")
	commitFile(t, b, "g.txt", "1\n", "remote one")
	commitFile(t, b, "g.txt", "2\n", "remote two")
	run(t, b, "push", "-q", "origin", "HEAD:trunk")
	run(t, a, "fetch", "-q")

	r := store.WorkspaceRepo{RepoID: "p/r", Path: a, Branch: "trunk"}
	l := Log(t.Context(), r, LogOpts{Scope: LogAll})
	if l.Error != "" || l.Upstream != "origin/trunk" || l.AheadUpstream == nil || l.BehindUpstream == nil {
		t.Fatalf("upstream: %+v", l)
	}
	if *l.AheadUpstream != 1 || *l.BehindUpstream != 2 {
		t.Fatalf("ahead %d behind %d, want 1 and 2", *l.AheadUpstream, *l.BehindUpstream)
	}
	var found bool
	for _, c := range l.Commits {
		if c.SHA == local && slices.Contains(chipsOf(c), "head:trunk") {
			found = true
		}
		if c.Subject == "remote two" && !slices.Contains(chipsOf(c), "upstream:origin/trunk") {
			t.Fatalf("chips of the upstream tip: %v", chipsOf(c))
		}
	}
	if !found {
		t.Fatalf("the head chip is missing: %+v", l.Commits)
	}
}

func TestLogMergeLanes(t *testing.T) {
	t.Parallel()
	dir, r := mainRepo(t)
	commitFile(t, dir, "a.txt", "1\n", "base")
	run(t, dir, "checkout", "-q", "-b", "side")
	commitFile(t, dir, "s.txt", "1\n", "side")
	run(t, dir, "checkout", "-q", "trunk")
	commitFile(t, dir, "t.txt", "1\n", "trunk")
	run(t, dir, "merge", "-q", "--no-ff", "-m", "merge side", "side")

	l := Log(t.Context(), r, LogOpts{})
	if l.Error != "" || len(l.Commits) != 5 {
		t.Fatalf("log: %+v", l)
	}
	m := l.Commits[0]
	if m.Subject != "merge side" || len(m.Parents) != 2 || m.Graph.Lane != 0 {
		t.Fatalf("merge commit: %+v", m)
	}
	// The merge's node forks into the first parent's column and a new one.
	forks := 0
	for _, e := range m.Graph.Edges {
		if e.Kind == "fork" {
			forks++
			if e.From != 0 {
				t.Fatalf("fork from %d, want the node's column", e.From)
			}
		}
	}
	if forks != 2 || m.Graph.Lanes != 2 {
		t.Fatalf("merge graph: %+v", m.Graph)
	}
	// A line in column 1 must run from the merge to the side commit and
	// join in at the common ancestor; nothing may dangle at the end.
	last := l.Commits[len(l.Commits)-1]
	if last.Subject != "init" || len(last.Graph.Edges) != 1 || last.Graph.Edges[0].Kind != "merge" {
		t.Fatalf("root row: %+v", last.Graph)
	}
	var sideRow LogCommit
	for _, c := range l.Commits {
		if c.Subject == "side" {
			sideRow = c
		}
	}
	if sideRow.Graph.Lane != 1 {
		t.Fatalf("side commit's lane %d, want 1", sideRow.Graph.Lane)
	}
}

func TestLanes(t *testing.T) {
	t.Parallel()
	c := func(sha string, parents ...string) LogCommit { return LogCommit{SHA: sha, Parents: parents} }
	e := func(kind string, from, to int) GraphEdge { return GraphEdge{From: from, To: to, Kind: kind} }
	tests := []struct {
		name    string
		commits []LogCommit
		want    []GraphRow
	}{
		{"linear", []LogCommit{c("c", "b"), c("b", "a"), c("a")}, []GraphRow{
			{Lane: 0, Lanes: 1, Edges: []GraphEdge{e("fork", 0, 0)}},
			{Lane: 0, Lanes: 1, Edges: []GraphEdge{e("merge", 0, 0), e("fork", 0, 0)}},
			{Lane: 0, Lanes: 1, Edges: []GraphEdge{e("merge", 0, 0)}},
		}},
		{"merge and join", []LogCommit{c("m", "a", "b"), c("a", "r"), c("b", "r"), c("r")}, []GraphRow{
			{Lane: 0, Lanes: 2, Edges: []GraphEdge{e("fork", 0, 0), e("fork", 0, 1)}},
			{Lane: 0, Lanes: 2, Edges: []GraphEdge{e("merge", 0, 0), e("pass", 1, 1), e("fork", 0, 0)}},
			{Lane: 1, Lanes: 2, Edges: []GraphEdge{e("pass", 0, 0), e("merge", 1, 1), e("fork", 1, 0)}},
			{Lane: 0, Lanes: 1, Edges: []GraphEdge{e("merge", 0, 0)}},
		}},
		{"two tips converge", []LogCommit{c("x", "r"), c("y", "r"), c("r")}, []GraphRow{
			{Lane: 0, Lanes: 1, Edges: []GraphEdge{e("fork", 0, 0)}},
			{Lane: 1, Lanes: 2, Edges: []GraphEdge{e("pass", 0, 0), e("fork", 1, 0)}},
			{Lane: 0, Lanes: 1, Edges: []GraphEdge{e("merge", 0, 0)}},
		}},
		{"octopus reuses a free column", []LogCommit{c("o", "a", "b", "c"), c("a"), c("b"), c("c")}, []GraphRow{
			{Lane: 0, Lanes: 3, Edges: []GraphEdge{e("fork", 0, 0), e("fork", 0, 1), e("fork", 0, 2)}},
			{Lane: 0, Lanes: 3, Edges: []GraphEdge{e("merge", 0, 0), e("pass", 1, 1), e("pass", 2, 2)}},
			{Lane: 1, Lanes: 3, Edges: []GraphEdge{e("merge", 1, 1), e("pass", 2, 2)}},
			{Lane: 2, Lanes: 3, Edges: []GraphEdge{e("merge", 2, 2)}},
		}},
		{"a parent below the list keeps its line", []LogCommit{c("b", "a"), c("c", "z")}, []GraphRow{
			{Lane: 0, Lanes: 1, Edges: []GraphEdge{e("fork", 0, 0)}},
			{Lane: 1, Lanes: 2, Edges: []GraphEdge{e("pass", 0, 0), e("fork", 1, 1)}},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := Lanes(tt.commits)
			if fmt.Sprint(got) != fmt.Sprint(tt.want) {
				t.Fatalf("lanes:\n got %v\nwant %v", got, tt.want)
			}
		})
	}
	// With a known-set, a parent that never comes gets no line.
	got := lanesWithin([]LogCommit{c("b", "a"), c("c", "z")}, func(s string) bool { return s != "z" })
	if len(got[1].Edges) != 1 || got[1].Edges[0].Kind != "pass" || got[1].Lanes != 2 {
		t.Fatalf("untracked parent: %+v", got[1])
	}
}

func TestLogTrailers(t *testing.T) {
	t.Parallel()
	_, r := worktreeRepo(t)
	os.WriteFile(filepath.Join(r.Path, "a.txt"), []byte("1\n"), 0o644)
	run(t, r.Path, "add", "a.txt")
	run(t, r.Path, "commit", "-q", "-m", "tagged\n\nbody text\n\nSulky-Session: ses_123\nSulky-Turn: 7\nAssisted-by: Claude Opus 5\nAssisted-by: Codex gpt-5")
	commitFile(t, r.Path, "b.txt", "1\n", "plain")
	// Trailers in the body, not in the last paragraph, are no trailers.
	run(t, r.Path, "commit", "-q", "--allow-empty", "-m", "fake\n\nSulky-Session: nope\n\nnot a trailer block")
	run(t, r.Path, "commit", "-q", "--allow-empty", "-m", "bad turn\n\nSulky-Session: ses_9\nSulky-Turn: x")

	l := Log(t.Context(), r, LogOpts{})
	if l.Error != "" || len(l.Commits) != 4 {
		t.Fatalf("log: %+v", l)
	}
	byName := map[string]LogCommit{}
	for _, c := range l.Commits {
		byName[c.Subject] = c
	}
	if c := byName["tagged"]; c.Session != "ses_123" || c.Turn != 7 || !slices.Equal(c.AssistedBy, []string{"Claude Opus 5", "Codex gpt-5"}) {
		t.Fatalf("trailers: %+v", c)
	}
	if c := byName["plain"]; c.Session != "" || c.Turn != 0 || len(c.AssistedBy) != 0 {
		t.Fatalf("plain: %+v", c)
	}
	if c := byName["fake"]; c.Session != "" {
		t.Fatalf("a trailer-looking line outside the trailer block: %+v", c)
	}
	if c := byName["bad turn"]; c.Session != "ses_9" || c.Turn != 0 {
		t.Fatalf("unreadable turn: %+v", c)
	}
	// The body leaves out the trailer block, and only that.
	for subject, want := range map[string]string{
		"tagged":   "body text",
		"plain":    "",
		"fake":     "Sulky-Session: nope\n\nnot a trailer block",
		"bad turn": "",
	} {
		if got := byName[subject].Body; got != want {
			t.Errorf("body of %q = %q, want %q", subject, got, want)
		}
	}
}

func TestLogBodyWithSeparator(t *testing.T) {
	t.Parallel()
	_, r := worktreeRepo(t)
	commitFile(t, r.Path, "a.txt", "1\n", "first")
	run(t, r.Path, "commit", "-q", "--allow-empty", "-m", "odd\n\nholds \x1f and \x1e\nsecond line\n\nAssisted-by: Claude Opus 5.5")

	l := Log(t.Context(), r, LogOpts{})
	if l.Error != "" || len(l.Commits) != 2 {
		t.Fatalf("a body holding the field separator must not drop its commit: %+v", l)
	}
	c := l.Commits[0]
	if c.Subject != "odd" || c.Body != "holds \x1f and \x1e\nsecond line" || !slices.Equal(c.AssistedBy, []string{"Claude Opus 5.5"}) {
		t.Fatalf("commit: %+v", c)
	}

	run(t, r.Path, "mv", "a.txt", "b.txt")
	run(t, r.Path, "commit", "-q", "-m", "move\n\nwhy it moved\n\nSulky-Session: ses_1")
	p := FileLog(t.Context(), r, "b.txt", "", 0)
	if p.Error != "" || len(p.Entries) != 2 {
		t.Fatalf("file log: %+v", p)
	}
	if p.Entries[0].Body != "why it moved" || p.Entries[0].Session != "ses_1" || p.Entries[1].Body != "" {
		t.Fatalf("file log bodies: %+v", p.Entries)
	}
}

func TestCleanBody(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("ä", maxBody) // two bytes each: the cut lands inside one
	for _, tc := range []struct{ in, want string }{
		{"", ""},
		{"\n\n  \n", ""},
		{"one paragraph\n", "one paragraph"},
		{"a\r\nb\r\n", "a\nb"},
		{"text\n\nSigned-off-by: A <a@b>\nCo-Authored-By: B", "text"},
		{"Assisted-by: Claude", ""},
		{"text\n\nSulky-Turn: 3\n  folded on\nAssisted-by: x", "text"},
		{"text\n\nnot: a trailer block\nbecause of this line", "text\n\nnot: a trailer block\nbecause of this line"},
		{"text\n\nTwo words: no trailer", "text\n\nTwo words: no trailer"},
	} {
		if got := cleanBody(tc.in); got != tc.want {
			t.Errorf("cleanBody(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	got := cleanBody(long)
	if !strings.HasSuffix(got, "…") || len(got) > maxBody+len("…") || !utf8.ValidString(got) {
		t.Fatalf("long body: %d bytes, valid %v, tail %q", len(got), utf8.ValidString(got), got[len(got)-8:])
	}
}

func TestLogPagingStaysStable(t *testing.T) {
	t.Parallel()
	_, r := worktreeRepo(t)
	for i := 1; i <= 7; i++ {
		commitFile(t, r.Path, "f.txt", fmt.Sprint(i, "\n"), fmt.Sprint("c", i))
	}
	full := Log(t.Context(), r, LogOpts{Limit: 100})
	if len(full.Commits) != 7 || full.Next != "" {
		t.Fatalf("full: %+v", full)
	}

	p1 := Log(t.Context(), r, LogOpts{Limit: 3})
	if len(p1.Commits) != 3 || p1.Next == "" {
		t.Fatalf("page 1: %+v", p1)
	}
	// A commit arrives between the pages: the pinned tips keep it out.
	commitFile(t, r.Path, "f.txt", "new\n", "arrived")
	p2 := Log(t.Context(), r, LogOpts{Limit: 3, Cursor: p1.Next})
	if len(p2.Commits) != 3 || p2.Next == "" {
		t.Fatalf("page 2: %+v", p2)
	}
	p3 := Log(t.Context(), r, LogOpts{Limit: 3, Cursor: p2.Next})
	if len(p3.Commits) != 1 || p3.Next != "" || p3.Error != "" {
		t.Fatalf("page 3: %+v", p3)
	}
	var got []LogCommit
	got = append(append(append(got, p1.Commits...), p2.Commits...), p3.Commits...)
	if fmt.Sprint(got) != fmt.Sprint(full.Commits) {
		t.Fatalf("pages differ from the whole log:\n%v\n%v", subjects(got), subjects(full.Commits))
	}
	// The next call without a cursor sees the new commit.
	if l := Log(t.Context(), r, LogOpts{Limit: 1}); l.Commits[0].Subject != "arrived" {
		t.Fatalf("fresh log: %+v", l.Commits)
	}
	// A cursor from another scope, or none at all, is refused, not guessed.
	for _, c := range []string{"nonsense", p1.Next} {
		sc := LogAll
		if c == "nonsense" {
			sc = LogBranch
		}
		if l := Log(t.Context(), r, LogOpts{Scope: sc, Cursor: c}); l.Error == "" {
			t.Fatalf("cursor %q accepted: %+v", c, l)
		}
	}
}

// The preamble of Log — the shallow flag, the position against the base,
// the upstream, the ref chips — follows from the repo's refs alone, not from
// the cursor, so a later page reuses it instead of reading it again. The
// second page therefore starts fewer git processes than the first, and the
// position it reports is the same. (Not parallel: countGit puts a git on
// PATH for the whole process while it runs.)
func TestLogPreambleCached(t *testing.T) {
	_, r := worktreeRepo(t)
	for i := 1; i <= 7; i++ {
		commitFile(t, r.Path, "f.txt", fmt.Sprint(i, "\n"), fmt.Sprint("c", i))
	}
	var p1, p2 RepoLog
	calls1 := countGit(t, func() { p1 = Log(t.Context(), r, LogOpts{Limit: 3}) })
	calls2 := countGit(t, func() { p2 = Log(t.Context(), r, LogOpts{Limit: 3, Cursor: p1.Next}) })
	if p1.Error != "" || p2.Error != "" || len(p1.Commits) != 3 || len(p2.Commits) != 3 {
		t.Fatalf("pages: %+v %+v", p1, p2)
	}
	if len(calls2) >= len(calls1) {
		t.Fatalf("page 2 started %d git processes, page 1 %d: the preamble was not reused\npage 1: %v\npage 2: %v", len(calls2), len(calls1), calls1, calls2)
	}
	if p1.MergeBase != p2.MergeBase || p1.AheadBase != p2.AheadBase || p1.BehindBase != p2.BehindBase || p1.Shallow != p2.Shallow {
		t.Fatalf("the cached preamble differs across pages:\n%+v\n%+v", p1, p2)
	}
}

// TestLogPreambleNotCachedOnCancel: a preamble whose reads were cancelled
// is not marked complete, so Log never caches its zero facts; a complete
// one of a branch without an upstream is (no upstream is an answer).
func TestLogPreambleNotCachedOnCancel(t *testing.T) {
	t.Parallel()
	_, r := worktreeRepo(t)
	commitFile(t, r.Path, "f.txt", "1\n", "one")
	commitFile(t, r.Path, "f.txt", "2\n", "two")
	ids, err := resolveCtx(t.Context(), r.Path, r.Branch, "HEAD", r.Base)
	if err != nil {
		t.Fatal(err)
	}
	refs, err := gitReadCtx(t.Context(), r.Path, "", "for-each-ref", "--format=%(objectname)%00%(*objectname)%00%(refname)", "refs/heads", "refs/remotes", "refs/tags")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if f := logPreamble(ctx, r, refs, r.Branch, ids[0], ids[1], ids[2], false); f.ok {
		t.Fatalf("a cancelled preamble is complete: %+v", f)
	}
	f := logPreamble(t.Context(), r, refs, r.Branch, ids[0], ids[1], ids[2], false)
	if !f.ok || f.aheadBase != 2 || f.mergeBase != ids[2] || f.upstream != "" {
		t.Fatalf("preamble: %+v", f)
	}
	if l := Log(t.Context(), r, LogOpts{}); l.Error != "" || l.AheadBase != 2 || l.MergeBase != ids[2] {
		t.Fatalf("log: %+v", l)
	}
}

func TestLogPagesKeepLinesAcrossTheBoundary(t *testing.T) {
	t.Parallel()
	dir, r := mainRepo(t)
	commitFile(t, dir, "a.txt", "1\n", "base")
	run(t, dir, "checkout", "-q", "-b", "side")
	commitFile(t, dir, "s.txt", "1\n", "side 1")
	commitFile(t, dir, "s.txt", "2\n", "side 2")
	run(t, dir, "checkout", "-q", "trunk")
	commitFile(t, dir, "t.txt", "1\n", "trunk 1")
	run(t, dir, "merge", "-q", "--no-ff", "-m", "merge side", "side")
	commitFile(t, dir, "t.txt", "2\n", "trunk 2")

	full := Log(t.Context(), r, LogOpts{Limit: 100})
	var paged []LogCommit
	cursor := ""
	for range 10 {
		p := Log(t.Context(), r, LogOpts{Limit: 2, Cursor: cursor})
		if p.Error != "" {
			t.Fatal(p.Error)
		}
		paged = append(paged, p.Commits...)
		if cursor = p.Next; cursor == "" {
			break
		}
	}
	if len(paged) != len(full.Commits) {
		t.Fatalf("paged %d commits, whole %d", len(paged), len(full.Commits))
	}
	for i := range paged {
		if fmt.Sprint(paged[i].Graph) != fmt.Sprint(full.Commits[i].Graph) {
			t.Fatalf("row %d (%s): paged %+v, whole %+v", i, paged[i].Subject, paged[i].Graph, full.Commits[i].Graph)
		}
	}
}

func TestLogScopeBase(t *testing.T) {
	t.Parallel()
	repo, r := worktreeRepo(t)
	root := revParse(t, repo, "trunk")
	own1 := commitFile(t, r.Path, "w1.txt", "1\n", "own 1")
	own2 := commitFile(t, r.Path, "w2.txt", "1\n", "own 2")
	// base moves on after the branch was made: two incoming commits
	in1 := commitFile(t, repo, "t1.txt", "1\n", "incoming 1")
	in2 := commitFile(t, repo, "t2.txt", "1\n", "incoming 2")

	b := Log(t.Context(), r, LogOpts{Scope: LogBranch})
	if got := subjects(b.Commits); !slices.Equal(got, []string{"own 2", "own 1"}) {
		t.Fatalf("branch scope: %v", got)
	}
	if b.AheadBase != 2 || b.BehindBase != 2 || b.MergeBase != root {
		t.Fatalf("position: %+v", b)
	}

	l := Log(t.Context(), r, LogOpts{Scope: LogBase})
	if l.Error != "" || len(l.Commits) != 5 {
		t.Fatalf("base scope: %+v", l)
	}
	type marks struct{ incoming, onBase bool }
	want := map[string]marks{
		own1: {false, false}, own2: {false, false},
		in1: {true, true}, in2: {true, true},
		root: {false, true},
	}
	for _, c := range l.Commits {
		if w, ok := want[c.SHA]; !ok || w != (marks{c.Incoming, c.OnBase}) {
			t.Fatalf("%s (%s): incoming=%v on_base=%v, want %+v", c.Subject, c.SHA[:7], c.Incoming, c.OnBase, w)
		}
	}
	// The base's own chip sits on its tip; the root is below the merge base.
	if got := chipsOf(l.Commits[slices.IndexFunc(l.Commits, func(c LogCommit) bool { return c.SHA == in2 })]); !slices.Equal(got, []string{"base:trunk"}) {
		t.Fatalf("chips of the base tip: %v", got)
	}
	// Two lines, since the base's commits are a second history.
	if wide := slices.ContainsFunc(l.Commits, func(c LogCommit) bool { return c.Graph.Lanes >= 2 }); !wide {
		t.Fatalf("no row has two lines: %+v", l.Commits)
	}

	a := Log(t.Context(), r, LogOpts{Scope: LogAll})
	if len(a.Commits) != 5 {
		t.Fatalf("all scope: %v", subjects(a.Commits))
	}
	// All marks incoming as Base does: the base's commits the branch lacks.
	for _, c := range a.Commits {
		if w := want[c.SHA]; w != (marks{c.Incoming, c.OnBase}) {
			t.Fatalf("all scope %s: incoming=%v on_base=%v, want %+v", c.Subject, c.Incoming, c.OnBase, w)
		}
	}

	// A workspace on the base branch itself has nothing incoming, in
	// either scope, though other branches exist.
	m := store.WorkspaceRepo{RepoID: "p/r", Path: repo, Branch: "trunk", Base: "trunk"}
	for _, sc := range []LogScope{LogBase, LogAll} {
		l := Log(t.Context(), m, LogOpts{Scope: sc})
		if l.Error != "" || len(l.Commits) == 0 {
			t.Fatalf("%s scope on the base: %+v", sc, l)
		}
		for _, c := range l.Commits {
			if c.Incoming {
				t.Fatalf("%s scope on the base: %s is incoming", sc, c.Subject)
			}
		}
	}
}

func TestFileLogFollowsRenames(t *testing.T) {
	t.Parallel()
	_, r := worktreeRepo(t)
	content := strings.Repeat("a line that git can recognise\n", 10)
	commitFile(t, r.Path, "old.txt", content, "add")
	commitFile(t, r.Path, "other.txt", "x\n", "unrelated")
	run(t, r.Path, "mv", "old.txt", "dir-new.txt")
	run(t, r.Path, "commit", "-qm", "rename\n\nSulky-Session: ses_1\nSulky-Turn: 2")
	commitFile(t, r.Path, "dir-new.txt", content+"more\n", "edit")
	run(t, r.Path, "rm", "-q", "dir-new.txt")
	run(t, r.Path, "commit", "-qm", "delete")

	p := FileLog(t.Context(), r, "dir-new.txt", "", 0)
	if p.Error != "" || p.Next != "" {
		t.Fatalf("file log: %+v", p)
	}
	type row struct{ subject, path, old, status string }
	var got []row
	for _, e := range p.Entries {
		got = append(got, row{e.Subject, e.Path, e.OldPath, e.Status})
	}
	want := []row{
		{"delete", "dir-new.txt", "", "D"},
		{"edit", "dir-new.txt", "", "M"},
		{"rename", "dir-new.txt", "old.txt", "R"},
		{"add", "old.txt", "", "A"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("entries:\n got %v\nwant %v", got, want)
	}
	if e := p.Entries[2]; e.Session != "ses_1" || e.Turn != 2 || e.Author == "" || e.Time == 0 {
		t.Fatalf("rename entry: %+v", e)
	}

	// Pages of one: the rename's page leaves the next on the old path.
	var paged []row
	cursor := ""
	for range len(want) + 1 {
		p := FileLog(t.Context(), r, "dir-new.txt", cursor, 1)
		for _, e := range p.Entries {
			paged = append(paged, row{e.Subject, e.Path, e.OldPath, e.Status})
		}
		if cursor = p.Next; cursor == "" {
			break
		}
	}
	if !slices.Equal(paged, want) {
		t.Fatalf("pages of one:\n got %v\nwant %v", paged, want)
	}

	if bad := FileLog(t.Context(), r, "../x", "", 0); bad.Error == "" {
		t.Fatal("a path outside the repo must be refused")
	}
	if none := FileLog(t.Context(), r, "never-existed.txt", "", 0); none.Error != "" || len(none.Entries) != 0 {
		t.Fatalf("a file without history: %+v", none)
	}
}

func TestFileLogPages(t *testing.T) {
	t.Parallel()
	repo, r := worktreeRepo(t)
	// The commits of one file, in one fast-import instead of one git per
	// commit: the pages read the log, not the worktree.
	var stream strings.Builder
	stream.WriteString("reset refs/heads/sulky/x\nfrom refs/heads/trunk\n\n")
	for i := range fileLogPage + 5 {
		msg := fmt.Sprintf("c%d", i)
		content := fmt.Sprintf("%d\n", i)
		fmt.Fprintf(&stream, "commit refs/heads/sulky/x\ncommitter t <t@t> %d +0000\ndata %d\n%s\nM 644 inline f.txt\ndata %d\n%s\n\n", 1000+i, len(msg), msg, len(content), content)
	}
	cmd := exec.Command("git", "-C", repo, "fast-import", "--quiet")
	cmd.Stdin = strings.NewReader(stream.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fast-import: %v %s", err, out)
	}
	p1 := FileLog(t.Context(), r, "f.txt", "", 0)
	if len(p1.Entries) != fileLogPage || p1.Next == "" {
		t.Fatalf("page 1: %d entries, next %q", len(p1.Entries), p1.Next)
	}
	commitFile(t, r.Path, "f.txt", "late\n", "late") // must not shift the pages
	p2 := FileLog(t.Context(), r, "", p1.Next, 0)
	if len(p2.Entries) != 5 || p2.Next != "" || p2.Path != "f.txt" || p2.Entries[0].SHA == p1.Entries[len(p1.Entries)-1].SHA {
		t.Fatalf("page 2: %+v", p2)
	}
	// A page size of its own, kept by the cursor's offset.
	q1 := FileLog(t.Context(), r, "f.txt", "", 2)
	q2 := FileLog(t.Context(), r, "", q1.Next, 2)
	if len(q1.Entries) != 2 || len(q2.Entries) != 2 || q2.Next == "" || q1.Entries[0].Subject != "late" || q2.Entries[0].Subject != fmt.Sprint("c", fileLogPage+3) {
		t.Fatalf("pages of 2: %+v %+v", q1, q2)
	}
}

func TestLogCancel(t *testing.T) {
	t.Parallel()
	_, r := worktreeRepo(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	start := time.Now()
	if l := Log(ctx, r, LogOpts{}); l.Error == "" {
		t.Fatalf("a cancelled log has no result: %+v", l)
	}
	if fl := FileLog(ctx, r, "a.txt", "", 0); fl.Error == "" {
		t.Fatalf("a cancelled file log has no result: %+v", fl)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("took %v", d)
	}

	// A git that hangs (an alias that sleeps) dies with its process group
	// when ctx ends, long before GitTimeout.
	ctx, cancel = context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	start = time.Now()
	go func() {
		_, _, err := gitExecCtx(ctx, r.Path, "", nil, "-c", "alias.hang=!sleep 60", "hang")
		done <- err
	}()
	time.AfterFunc(100*time.Millisecond, cancel)
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("the hanging git reported success")
		}
	case <-time.After(20 * time.Second):
		t.Fatal("cancel did not stop git")
	}
	if d := time.Since(start); d > 15*time.Second {
		t.Fatalf("took %v", d)
	}
}

// A fetch that moves the upstream, or a new tag, changes the ref chips and
// the upstream counts while the branch, HEAD and base stay put: the cached
// preamble must not hide that.
func TestLogPreambleFollowsRefs(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	bare := filepath.Join(tmp, "origin.git")
	run(t, tmp, "init", "-q", "--bare", "-b", "trunk", bare)
	a := filepath.Join(tmp, "a")
	run(t, tmp, "clone", "-q", bare, a)
	commitFile(t, a, "f.txt", "1\n", "one")
	run(t, a, "push", "-q", "origin", "HEAD:trunk")
	run(t, a, "branch", "-q", "--set-upstream-to=origin/trunk", "trunk")
	b := filepath.Join(tmp, "b")
	run(t, tmp, "clone", "-q", bare, b)
	r := store.WorkspaceRepo{RepoID: "p/r", Path: a, Branch: "trunk"}

	l := Log(t.Context(), r, LogOpts{Scope: LogAll})
	if l.Error != "" || l.BehindUpstream == nil || *l.BehindUpstream != 0 {
		t.Fatalf("before the fetch: %+v", l)
	}
	commitFile(t, b, "g.txt", "1\n", "remote one")
	run(t, b, "push", "-q", "origin", "HEAD:trunk")
	run(t, a, "fetch", "-q")
	l = Log(t.Context(), r, LogOpts{Scope: LogAll})
	if l.Error != "" || l.BehindUpstream == nil || *l.BehindUpstream != 1 {
		t.Fatalf("after the fetch the upstream count is stale: %+v", l)
	}

	head := revParse(t, a, "HEAD")
	run(t, a, "tag", "v1")
	l = Log(t.Context(), r, LogOpts{Scope: LogAll})
	for _, c := range l.Commits {
		if c.SHA == head && !slices.Contains(chipsOf(c), "tag:v1") {
			t.Fatalf("the new tag is missing from the chips: %v", chipsOf(c))
		}
	}
}
