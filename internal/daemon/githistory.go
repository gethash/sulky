package daemon

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/forge"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// registerGitHistory serves the commit log of a workspace's repos
// (workspace.history), a file's timeline (workspace.file_history,
// filehistory.go) and the lease that keeps its refs watched
// (workspace.watch, refwatch.go).
func (d *Daemon) registerGitHistory() {
	d.api.Handle(api.MWorkspaceHistory, d.workspaceHistory)
	d.api.Handle(api.MWorkspaceFileHistory, d.workspaceFileHistory)
	d.api.Handle(api.MWorkspaceWatch, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.WorkspaceWatchParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		w, err := d.resolveWSHistory(q.Workspace)
		if err != nil {
			return nil, err
		}
		if w.ArchivedAt != 0 {
			return struct{}{}, nil // an archived workspace's refs do not move through it
		}
		d.watchRefs(c, w, q.On)
		return struct{}{}, nil
	})
}

// workspaceHistory is workspace.history. Reads only commits and refs, an
// archived workspace's in the project's repo folders (as workspace.commits
// does), and passes the request's context down, so a cancelled request
// kills its git processes.
func (d *Daemon) workspaceHistory(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.WorkspaceHistoryParams
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	invalid := func(format string, a ...any) error {
		return &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf(format, a...)}
	}
	scope := workspace.LogScope(q.Scope)
	switch scope {
	case "":
		scope = workspace.LogBranch
	case workspace.LogBranch, workspace.LogBase, workspace.LogAll:
	default:
		return nil, invalid("scope %q: want branch, base or all", q.Scope)
	}
	if q.Cursor != "" && q.Repo == "" {
		return nil, invalid("a cursor belongs to one repo: name it with repo")
	}
	w, err := d.resolveWSHistory(q.Workspace)
	if err != nil {
		return nil, err
	}
	archived := w.ArchivedAt != 0
	if archived { // read in the repo folders: the worktrees are gone
		if w, err = d.historyRepos(w); err != nil {
			return nil, err
		}
	}
	if w, err = onlyRepo(w, q.Repo); err != nil {
		return nil, err
	}
	who := &attributions{d: d, sessions: map[string]*attributionSession{}}
	res := api.WorkspaceHistoryResult{}
	for _, r := range w.Repos {
		if !r.HasGit() {
			continue
		}
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if archived {
			switch workspace.BranchStateOf(r) {
			case workspace.BranchKept:
			case workspace.BranchDeleted:
				res = append(res, noHistory(r, "branch "+r.Branch+" was deleted: its commits are no longer listed"))
				continue
			default:
				res = append(res, noHistory(r, "the workspace worked in the project folder: it had no branch of its own"))
				continue
			}
		} else if !r.IsWorktree {
			// A main or direct workspace is on whatever branch the folder
			// has now ("" detached).
			r.Branch = workspace.CurrentBranch(r.Path)
			// On its own base there is no "since the base": the log of the
			// branch is the whole of it.
			if r.Branch == r.Base {
				r.Base = ""
			}
		}
		rl := workspace.Log(ctx, r, workspace.LogOpts{Scope: scope, Cursor: q.Cursor, Limit: q.Limit})
		res = append(res, d.repoHistory(ctx, r, rl, who))
	}
	return res, ctx.Err()
}

// commitURLPrefix is where the forge of kind shows a commit of repo, the
// commit's id left off. A host no forge is configured for still gets one
// when it is the public service of a kind sulky speaks; any other gets "".
func commitURLPrefix(remote string, repo forge.Repo, kind string) string {
	if kind == "" {
		kind = map[string]string{"github.com": config.ForgeGitHub, "gitlab.com": config.ForgeGitLab, "codeberg.org": config.ForgeForgejo}[repo.Host]
	}
	path := "/commit/"
	switch kind {
	case config.ForgeGitLab:
		path = "/-/commit/"
	case config.ForgeGitHub, config.ForgeForgejo:
	default:
		return ""
	}
	// An https or http remote names the web host, its port included; an
	// ssh one only the host, its port being ssh's.
	scheme, host := "https://", repo.Host
	if u, err := url.Parse(strings.TrimSpace(remote)); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
		scheme, host = u.Scheme+"://", strings.ToLower(u.Host)
	}
	return scheme + host + "/" + repo.Owner + "/" + repo.Name + path
}

func noHistory(r store.WorkspaceRepo, note string) api.RepoHistory {
	return api.RepoHistory{Repo: r.RepoID, Branch: r.Branch, Base: r.Base, State: workspace.LogStateOK, Commits: []api.HistoryCommit{}, Note: note}
}

// repoHistory turns a repo's log into its API shape: attributions resolved,
// the pull request of the branch, and who landed what the base gained.
func (d *Daemon) repoHistory(ctx context.Context, r store.WorkspaceRepo, rl workspace.RepoLog, who *attributions) api.RepoHistory {
	h := api.RepoHistory{
		Repo: rl.Repo, Branch: rl.Branch, Base: rl.Base, Upstream: rl.Upstream, State: rl.State, Shallow: rl.Shallow,
		MergeBase: rl.MergeBase, AheadBase: rl.AheadBase, BehindBase: rl.BehindBase,
		AheadUpstream: rl.AheadUpstream, BehindUpstream: rl.BehindUpstream,
		Commits: make([]api.HistoryCommit, 0, len(rl.Commits)), NextCursor: rl.Next, Error: rl.Error,
	}
	for _, c := range rl.Commits {
		h.Commits = append(h.Commits, api.HistoryCommit{LogCommit: c, Attribution: who.of(c.Session, c.Turn)})
	}
	if remote, err := workspace.RemoteURL(r); err == nil {
		if repo, ok := forge.ParseRemote(remote); ok {
			h.CommitURL = commitURLPrefix(remote, repo, forgeKind(d.forgeAccounts(), repo.Host))
		}
	}
	// The record of a pull request holds for the branch it was opened from.
	if r.PRNumber != 0 && (r.PRBranch == "" || r.PRBranch == rl.Branch) {
		h.PR = r.PRNumber
	}
	if rl.BehindBase > 0 && ctx.Err() == nil {
		seen := map[string]bool{}
		for _, c := range workspace.Incoming(ctx, r) {
			if c.Session == "" || seen[c.Session] {
				continue
			}
			seen[c.Session] = true
			// A session is named once; the turn of one of its commits would
			// say little about the others, and a stranger's id nothing.
			if a := who.of(c.Session, 0); a != nil && !a.Unknown {
				h.LandedBy = append(h.LandedBy, *a)
			}
		}
	}
	return h
}

// attributions resolves the Sulky-Session and Sulky-Turn trailers of a
// request's commits, each session looked up once.
type attributions struct {
	d        *Daemon
	sessions map[string]*attributionSession
}

// attributionSession is what one lookup of a session found.
type attributionSession struct {
	known bool
	s     store.Session
	w     store.Workspace
	turns []store.Turn // loaded when a commit names a turn
	got   bool         // turns was read
}

// of is the attribution of a commit with these trailers; nil when it
// names no session.
func (a *attributions) of(session string, turn int) *api.Attribution {
	if session == "" {
		return nil
	}
	e := a.session(session)
	out := &api.Attribution{Session: session, Turn: max(turn, 0)}
	if !e.known {
		out.Unknown = true
		return out
	}
	out.Harness, out.Model, out.SessionTitle = e.s.Harness, e.s.Model, e.s.Title
	out.Workspace = e.s.WorkspaceID
	if e.w.ID != "" {
		out.WorkspaceRef = e.w.Ref()
		out.WorkspaceTitle = e.w.Title
		if out.WorkspaceTitle == "" {
			out.WorkspaceTitle = e.w.Name
		}
		out.Archived = e.w.ArchivedAt != 0
	}
	if turn > 0 {
		turns := a.turns(e)
		// The n-th turn that ended; the running turn (n one past the last
		// that ended) has no seq yet.
		if turn <= len(turns) {
			out.Seq, out.StartSeq = turns[turn-1].Seq, turns[turn-1].StartSeq
		}
	}
	return out
}

// session looks a session up once.
func (a *attributions) session(id string) *attributionSession {
	e := a.sessions[id]
	if e == nil {
		e = &attributionSession{}
		if s, err := a.d.store.Session(id); err == nil {
			e.known, e.s = true, s
			if w, err := a.d.store.Workspace(s.WorkspaceID); err == nil {
				e.w = w
			}
		}
		a.sessions[id] = e
	}
	return e
}

// turns are the session's turns that ended, in order, read once.
func (a *attributions) turns(e *attributionSession) []store.Turn {
	if !e.got && e.known {
		e.got = true
		e.turns, _ = a.d.store.Turns(e.s.ID)
		slices.SortFunc(e.turns, func(x, y store.Turn) int { return cmp.Compare(x.Seq, y.Seq) })
	}
	return e.turns
}

// turnOf is the number n (as Sulky-Turn counts) of the turn of session a
// call completed at seq belongs to: the first turn that ended at or after
// it; one past the last that ended for a call of a turn still running.
func (a *attributions) turnOf(session string, seq int64) int {
	turns := a.turns(a.session(session))
	i, _ := slices.BinarySearchFunc(turns, seq, func(t store.Turn, seq int64) int { return cmp.Compare(t.Seq, seq) })
	return i + 1
}
