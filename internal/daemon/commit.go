package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/harness"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// pushError is a failed git push. A push origin refused because its
// branch has commits the local one lacks says so (msg.PushRejected: how
// many, and whether the branch was rewritten or someone else pushed; sulky
// asks origin for that, on the person's own push); any other failure
// carries git's words as the detail (msg.PushFailed).
func pushError(r store.WorkspaceRepo, err error) error {
	var rej *workspace.PushRejected
	if errors.As(err, &rej) {
		commits, rewritten, ferr := workspace.RemoteOnly(r)
		cause, n := "", ""
		if ferr == nil && commits > 0 {
			cause, n = "moved", strconv.Itoa(commits)
			if rewritten {
				cause = "rewritten"
			}
		}
		what := "commits that are not here"
		switch commits {
		case 0:
		case 1:
			what = "1 commit that is not here"
		default:
			what = fmt.Sprintf("%d commits that are not here", commits)
		}
		text := fmt.Sprintf("push rejected in %s: origin/%s has %s", r.RepoID, r.Branch, what)
		switch cause {
		case "rewritten":
			text += " – the branch was rebased or amended after it was pushed"
		case "moved":
			text += " – someone else pushed"
		}
		return &api.Error{Code: api.CodeApp, Message: text, Msg: msg.New(msg.PushRejected, "repo", r.RepoID, "branch", r.Branch, "commits", n, "cause", cause)}
	}
	detail := strings.TrimPrefix(err.Error(), r.RepoID+": ")
	return &api.Error{Code: api.CodeApp, Message: err.Error(), Msg: msg.New(msg.PushFailed, "repo", r.RepoID, "detail", detail)}
}

// trailers returns one "Assisted-by: <agent> <model>" line per agent/model
// that worked in the workspace (the person's own convention, following the
// Linux kernel's rules for coding assistants).
//
// A main or direct workspace commits the whole project folder, which it
// shares with the project's other main and direct workspaces: their
// agents' changes go into the commit too. So it names every agent of
// those workspaces that worked there since the folder's last commit (see
// workedSince); without a commit, all of them.
func (d *Daemon) trailers(w store.Workspace) []string {
	sessions, err := d.store.WorkspaceSessions(w.ID)
	var since int64
	if w.Kind != store.KindWorktree {
		sessions, err = d.store.FolderSessions(w.ID)
		since = lastFolderCommit(w)
	}
	if err != nil {
		return nil
	}
	var out []string
	for _, s := range sessions {
		if s.LastSummary == "" {
			continue // never produced output or a tool call: did no work
		}
		if since > 0 && !d.workedSince(s, since) {
			continue // its work is in a commit already
		}
		t := "Assisted-by: " + harness.AssistedBy(s.Harness, d.config().Harness[s.Harness], s.ModelName)
		if !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

// sessionTrailers name the session that commits through sulky's commit
// tool and its running turn, as its shim numbers it for the git hooks
// (supervisor.WriteGitHooks): the turn only while the shim keeps the
// file, which shims from before it do not.
func (d *Daemon) sessionTrailers(w store.Workspace, id string) ([]string, error) {
	s, err := d.store.Session(id)
	if err != nil {
		return nil, noSession(id)
	}
	if s.WorkspaceID != w.ID {
		return nil, invalid("session %s does not work in %s", id, w.Ref())
	}
	out := []string{"Sulky-Session: " + id}
	if b, err := os.ReadFile(d.opts.Layout.TurnFile(id)); err == nil {
		if n, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && n > 0 {
			out = append(out, "Sulky-Turn: "+strconv.Itoa(n))
		}
	}
	return out, nil
}

// workedSince reports whether session s may have changed files since
// (unix ms): a turn runs, a turn ended at or after it, or the session
// is live and its state changed since (a turn that just ended, before the
// index has its row). Commit times have whole seconds, so a turn within
// the second before a commit counts once more: rather a trailer too many
// than a missing one.
func (d *Daemon) workedSince(s store.Session, since int64) bool {
	if s.TurnStartedAt != 0 || (s.EndedAt == 0 && s.StateSince >= since) {
		return true
	}
	turns, _ := d.store.Turns(s.ID)
	for _, t := range turns {
		if t.TS >= since {
			return true
		}
	}
	return false
}

// lastFolderCommit is the oldest of the last commits of the git repos a
// main or direct workspace works in (unix ms): an agent that ended after
// it may have changes in one of them. 0 when a repo has no commit yet.
func lastFolderCommit(w store.Workspace) int64 {
	var oldest int64
	for _, r := range w.Repos {
		if r.IsWorktree || !r.IsGit {
			continue
		}
		at := workspace.LastCommitAt(r.Path)
		if at == 0 {
			return 0
		}
		if oldest == 0 || at < oldest {
			oldest = at
		}
	}
	return oldest
}

// gitWS resolves a workspace for commit, push and pull requests: any
// workspace with a git repo (a worktree, or the project folder of a main
// or direct workspace, whose branch is read live).
func (d *Daemon) gitWS(ref string) (store.Workspace, error) {
	w, err := d.resolveWS(ref)
	if err != nil {
		return w, err
	}
	if !w.HasGit() {
		return w, invalid("%s has no git repo: there is nothing to commit, push or open a pull request for", w.Ref())
	}
	liveBranches(&w)
	return w, nil
}

// workspaceCommit is workspace.commit, or with check workspace.commit_check:
// a preview of the commits with the trailers they would get.
func (d *Daemon) workspaceCommit(check bool) api.Handler {
	return func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.WorkspaceCommitParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		w, err := d.gitWS(q.Workspace)
		if err != nil {
			return nil, err
		}
		proj, err := d.project(w)
		if err != nil {
			return nil, err
		}
		var trailers []string
		// The project's default, unless this commit says otherwise.
		if !q.NoTrailer && (q.Trailer || proj.TrailerEnabled()) {
			trailers = d.trailers(w)
			if q.Session != "" {
				st, err := d.sessionTrailers(w, q.Session)
				if err != nil {
					return nil, err
				}
				trailers = append(trailers, st...)
			}
		}
		if check || q.DryRun {
			commits, err := workspace.CommitPreview(w, proj.CopyFiles)
			return api.WorkspaceCommitResult{Commits: commits, Trailers: trailers, DryRun: true}, err
		}
		commits, err := workspace.Commit(w, q.Message, trailers, proj.CopyFiles)
		d.publishWS(w)
		d.kickGit(w.ID)
		return api.WorkspaceCommitResult{Commits: commits, Trailers: trailers}, err
	}
}

// workspacePush is workspace.push: each git repo's branch to origin, never
// forced. A repo without commits ahead, on its default branch or whose
// default is unknown is skipped with the reason.
func (d *Daemon) workspacePush(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.WorkspaceRef
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	w, err := d.gitWS(q.Workspace)
	if err != nil {
		return nil, err
	}
	res := api.WorkspacePushResult{}
	unknown := d.liveDefaults(ctx, &w)
	for _, r := range w.Repos {
		if !r.HasGit() {
			continue
		}
		if u, ok := unknown[r.RepoID]; ok {
			res.Skipped = append(res.Skipped, u.why)
			res.SkippedMessages = append(res.SkippedMessages, u.msg)
			continue
		}
		if !r.IsWorktree && (r.Branch == "" || r.Branch == r.Base) {
			why, m := defaultBranchSkip(r)
			res.Skipped = append(res.Skipped, why)
			res.SkippedMessages = append(res.SkippedMessages, m)
			continue
		}
		if n, err := workspace.Ahead(r); err != nil || n == 0 {
			res.Skipped = append(res.Skipped, r.RepoID+": no commits")
			res.SkippedMessages = append(res.SkippedMessages, *msg.New(msg.NothingToPush, "repo", r.RepoID))
			continue
		}
		if err := workspace.Push(r); err != nil {
			return res, pushError(r, err)
		}
		res.Pushed = append(res.Pushed, r.RepoID)
		d.kickGit(w.ID) // the push moves origin/<branch>: the check re-reads it at once
	}
	return res, nil
}

// projectFetch is project.fetch: git fetch of origin in the project's git
// repos (all, or those named), once per repo folder, which its worktrees
// share. Afterwards every workspace of the project is checked again, so
// behind_origin and the origin hints are current, and the forge is asked
// again.
func (d *Daemon) projectFetch(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.ProjectFetchParams
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	if _, ok := d.config().Project[q.Project]; !ok {
		return nil, noProject(q.Project)
	}
	repos, err := d.store.Repos(q.Project)
	if err != nil {
		return nil, err
	}
	for _, name := range q.Repos {
		if !slices.ContainsFunc(repos, func(r store.Repo) bool { return r.IsGit && (r.ID == name || r.Name == name) }) {
			return nil, invalid("%s has no git repo %q", q.Project, name)
		}
	}
	res := api.ProjectFetchResult{Fetched: []string{}}
	var first error
	for _, r := range repos {
		if !r.IsGit || (len(q.Repos) > 0 && !slices.Contains(q.Repos, r.ID) && !slices.Contains(q.Repos, r.Name)) {
			continue
		}
		wr := store.WorkspaceRepo{RepoID: r.ID, Path: r.Path}
		err := workspace.Fetch(wr)
		switch {
		case errors.Is(err, workspace.ErrNoOrigin):
			res.Skipped = append(res.Skipped, r.ID+": no remote \"origin\"")
			res.SkippedMessages = append(res.SkippedMessages, *msg.New(msg.FetchNoOrigin, "repo", r.ID))
		case err != nil:
			if first == nil {
				detail := strings.TrimPrefix(err.Error(), r.ID+": ")
				first = &api.Error{Code: api.CodeApp, Message: err.Error(), Msg: msg.New(msg.FetchFailed, "repo", r.ID, "detail", detail)}
			}
		default:
			res.Fetched = append(res.Fetched, r.ID)
		}
	}
	if len(res.Fetched) > 0 {
		if wss, err := d.store.Workspaces(q.Project); err == nil {
			for _, w := range wss {
				d.kickGit(w.ID)
			}
		}
		d.kickPRs()
		d.bus.Publish(bus.Event{Type: bus.ProjectChanged, ProjectID: q.Project})
	}
	return res, first
}
