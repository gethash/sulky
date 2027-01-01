package daemon

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// registerPlaces serves what workspaces add around where they work:
// branches to pick from, titles, earlier runs and terminal titles.
func (d *Daemon) registerPlaces() {
	h := d.api.Handle
	h(api.MProjectBranches, d.projectBranches)
	h(api.MWorkspaceRename, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.WorkspaceRenameParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		w, err := d.resolveWS(q.Workspace)
		if err != nil {
			return nil, err
		}
		title := strings.TrimSpace(q.Title)
		if err := oneLine("title", title, 200); err != nil {
			return nil, err
		}
		if err := d.store.SetWorkspaceTitle(w.ID, title); err != nil {
			return nil, err
		}
		d.publishWS(w)
		fresh, err := d.store.Workspace(w.ID)
		if err == nil {
			d.withGit(&fresh, map[string]string{})
		}
		return fresh, err
	})
	h(api.MWorkspaceSessions, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.WorkspaceSessionsParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		w, err := d.resolveWSHistory(q.Workspace)
		if err != nil {
			return nil, err
		}
		limit := q.Limit
		if limit <= 0 {
			limit = 50
		}
		return d.sessionsAcrossRestores(w, q.Before, limit)
	})
	h(api.MTerminalRename, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.TerminalRenameParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		t, err := d.terms.Get(q.ID)
		if err != nil {
			return nil, &api.Error{Code: api.CodeNotFound, Message: err.Error()}
		}
		title := strings.TrimSpace(q.Title)
		if err := oneLine("title", title, 80); err != nil {
			return nil, err
		}
		i := t.Info()
		if err := d.store.SetTerminalTitle(i.ID, i.WorkspaceID, title); err != nil {
			return nil, err
		}
		d.terms.SetTitle(i.ID, title)
		i = t.Info()
		if w, err := d.store.Workspace(i.WorkspaceID); err == nil {
			d.bus.Publish(bus.Event{Type: bus.WorkspaceChanged, ProjectID: w.ProjectID, WorkspaceID: w.ID, Data: map[string]any{"terminal": i}})
		}
		return i, nil
	})
}

// projectBranches serves project.branches through background reads only
// (refs, commits, git's worktree records): no repo code runs.
func (d *Daemon) projectBranches(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.ProjectBranchesParams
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
	limit := q.Limit
	if limit <= 0 {
		limit = 200
	}
	res := api.ProjectBranchesResult{Project: q.Project, Repos: []api.RepoBranches{}}
	for _, r := range repos {
		if !r.IsGit {
			continue
		}
		rb := api.RepoBranches{Repo: r.ID, DefaultBranch: r.DefaultBranch, Branches: []workspace.Branch{}}
		bs, err := workspace.Branches(r.Path, r.DefaultBranch, limit+1)
		if err != nil {
			rb.Error = err.Error()
			res.Repos = append(res.Repos, rb)
			continue
		}
		if len(bs) > limit {
			bs, rb.Truncated = bs[:limit], true
		}
		rb.NoCommits = len(bs) == 0 && !workspace.HasCommits(r.Path)
		held := workspace.CheckedOut(r.Path)
		for i := range bs {
			if path, ok := held[bs[i].Name]; ok && bs[i].Remote == "" {
				bs[i].CheckedOut = d.ws.Holder(q.Project, path)
			}
		}
		rb.Branches = bs
		res.Repos = append(res.Repos, rb)
	}
	return res, nil
}

// noCommits gives a new worktree refused for a repo without commits its
// message id, so that clients say it in their own words and can offer a
// direct workspace; any other error passes through unchanged.
func noCommits(err error) error {
	var nc *workspace.NoCommitsError
	if !errors.As(err, &nc) {
		return err
	}
	return &api.Error{Code: acp.CodeInvalidParams, Message: err.Error(), Msg: nc.Message()}
}

// needCommits refuses a new worktree in the project before anything is
// proposed or made when one of its git repos has no commit yet: an agent
// learns it from its tool call, and a proposal accepted later gets the
// same refusal and stays in the inbox. The agent is told only to make a
// first commit, since it cannot start a direct workspace itself.
func (d *Daemon) needCommits(projectID string) error {
	repos, err := d.store.Repos(projectID)
	if err != nil {
		return err
	}
	for _, r := range repos {
		if r.IsGit && !workspace.HasCommits(r.Path) {
			nc := &workspace.NoCommitsError{Repo: r.ID, Name: r.Name}
			return &api.Error{Code: acp.CodeInvalidParams, Message: r.Name + " has no commits yet – make a first commit", Msg: nc.Message()}
		}
	}
	return nil
}

// projectHasGit reports whether a repo of the project is under git.
func (d *Daemon) projectHasGit(id string) bool {
	repos, err := d.store.Repos(id)
	if err != nil {
		return true // unknown: do not claim otherwise
	}
	for _, r := range repos {
		if r.IsGit {
			return true
		}
	}
	return false
}

// recheckGit syncs the project again when a repo of it was no git repo at
// the last sync: a folder the person ran `git init` in since then gets
// worktree workspaces without a config reload. The sync only reads git
// (rev-parse, the default branch); it runs under reloadMu, so it never
// interleaves with a reload's.
func (d *Daemon) recheckGit(id string) {
	repos, err := d.store.Repos(id)
	if err != nil || !slices.ContainsFunc(repos, func(r store.Repo) bool { return !r.IsGit }) {
		return
	}
	d.reloadMu.Lock()
	defer d.reloadMu.Unlock()
	p, ok := d.config().Project[id]
	if !ok {
		return
	}
	if err := d.ws.SyncProject(id, p); err != nil {
		d.log.Warn("sync project", "project", id, "err", err)
		return
	}
	if now, err := d.store.Repos(id); err == nil && slices.ContainsFunc(now, func(r store.Repo) bool {
		return r.IsGit && !slices.ContainsFunc(repos, func(o store.Repo) bool { return o.ID == r.ID && o.IsGit })
	}) {
		d.bus.Publish(bus.Event{Type: bus.ProjectChanged}) // clients drop "no git"
	}
}

// placeFor is where a new workspace works when the call names no place:
// the project's branching.
func placeFor(p config.Project) string {
	switch p.BranchingOrDefault() {
	case config.BranchingPick:
		return workspace.PlaceBranch
	case config.BranchingDirect:
		return workspace.PlaceDirect
	}
	return workspace.PlaceNew
}

// createOptions resolves workspace.create's name and place.
func (d *Daemon) createOptions(q *api.WorkspaceCreateParams, p config.Project) (workspace.CreateOptions, error) {
	d.recheckGit(q.Project)
	opt := workspace.CreateOptions{CopyFiles: p.CopyFiles, Setup: p.Setup != "", Ports: portRange(d.config()),
		Place: q.Place, Branch: strings.TrimSpace(q.Branch), Base: strings.TrimSpace(q.Base)}
	if opt.Place == "" {
		opt.Place = placeFor(p)
		if opt.Place == workspace.PlaceBranch && opt.Branch == "" && d.projectHasGit(q.Project) {
			return opt, &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("project %s works on a branch picked for each workspace (branching = \"pick\"): name it (branch), or choose place new or direct", q.Project)}
		}
	}
	if q.Name == "" {
		opt.BranchAuto = nothingTyped(*q)
		name, err := d.derivedName(*q)
		if err != nil {
			return opt, err
		}
		q.Name = name
	}
	return opt, nil
}

// nothingTyped: workspace.create came with no name, no prompt and no
// attachments, so no agent starts yet and the workspace takes a word
// (board 501).
func nothingTyped(q api.WorkspaceCreateParams) bool {
	return q.Name == "" && strings.TrimSpace(q.Prompt) == "" && len(q.Attachments) == 0
}

// derivedName is the name of a workspace created without one: from the
// prompt's first words, else the next free word.
func (d *Daemon) derivedName(q api.WorkspaceCreateParams) (string, error) {
	if nothingTyped(q) {
		return d.ws.FreeWord(q.Project)
	}
	return d.ws.FreeName(q.Project, workspace.Slug(q.Prompt))
}

// nameFromFirstPrompt renames the branch of a workspace created with
// nothing typed from the first prompt that starts its agent, before the
// agent runs (workspace.RenameAutoBranch). Any start ends the chance: an
// agent that runs works on the branch as it is. A branch that cannot be
// renamed keeps its word, which is no error for the start.
func (d *Daemon) nameFromFirstPrompt(w store.Workspace, prompt string) store.Workspace {
	if !w.BranchAuto {
		return w
	}
	took, err := d.store.TakeBranchAuto(w.ID)
	if err != nil || !took {
		return w
	}
	w.BranchAuto = false
	base := workspace.Slug(prompt)
	if base == "" {
		return w
	}
	renamed, err := d.ws.RenameAutoBranch(w, base)
	if err != nil {
		if !errors.Is(err, workspace.ErrNotAutoBranch) {
			d.log.Warn("naming the branch from the first prompt", "workspace", w.Ref(), "err", err)
		}
		return w
	}
	if fresh, err := d.store.Workspace(renamed.ID); err == nil {
		renamed = fresh
	}
	d.publishWS(renamed)
	return renamed
}

// liveBranches fills Branch of the git repos a main or direct workspace
// works in directly: the branch checked out in the folder now, which the
// person may change at any time.
func liveBranches(w *store.Workspace) {
	for i := range w.Repos {
		if r := &w.Repos[i]; !r.IsWorktree && r.IsGit {
			r.Branch = workspace.CurrentBranch(r.Path)
		}
	}
}

// liveDefaults sets Base of each git repo a main or direct workspace works
// in directly to the repo's default branch as it is now, which the base
// recorded at creation (or the branch checked out at the last config
// sync) need not be: refs/remotes/origin/HEAD, else what the forge says
// when it has a token. A repo whose default branch cannot be told is in
// the result with the reason; sulky neither pushes it nor opens a pull
// request from it.
func (d *Daemon) liveDefaults(ctx context.Context, w *store.Workspace) map[string]defaultUnknown {
	var unknown map[string]defaultUnknown
	for i := range w.Repos {
		r := &w.Repos[i]
		if r.IsWorktree || !r.IsGit {
			continue
		}
		b := workspace.OriginHead(r.Path)
		if b == "" {
			b = d.forgeDefault(ctx, *r)
		}
		if b == "" {
			if unknown == nil {
				unknown = map[string]defaultUnknown{}
			}
			unknown[r.RepoID] = defaultUnknown{
				why: fmt.Sprintf("%s: cannot tell its default branch (no refs/remotes/origin/HEAD, no forge to ask) – run `git remote set-head origin --auto` in %s, or log in to its forge", r.RepoID, r.Path),
				msg: *msg.New(msg.DefaultBranchUnknown, "repo", r.RepoID, "path", r.Path)}
			continue
		}
		r.Base = b
	}
	return unknown
}

type defaultUnknown struct {
	why string
	msg msg.Message
}

func (u defaultUnknown) error() error {
	m := u.msg
	return &api.Error{Code: acp.CodeInvalidParams, Message: u.why, Msg: &m}
}

// firstUnknown is the refusal of a pull request when a repo's default
// branch is unknown, nil when every one is known.
func firstUnknown(w store.Workspace, unknown map[string]defaultUnknown) error {
	for _, r := range w.Repos {
		if u, ok := unknown[r.RepoID]; ok {
			return u.error()
		}
	}
	return nil
}

// forgeDefault asks the repo's forge for its default branch, "" without a
// forge, a token or an answer.
func (d *Daemon) forgeDefault(ctx context.Context, r store.WorkspaceRepo) string {
	acct, repo, err := d.forgeFor(r)
	if err != nil {
		return ""
	}
	if _, _, err := acct.token(); err != nil {
		return ""
	}
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	b, err := acct.f.DefaultBranch(cctx, repo)
	if err != nil {
		d.log.Warn("default branch from the forge", "repo", r.RepoID, "err", err)
		return ""
	}
	return b
}

// onDefaultBranch names the first repo of a main or direct workspace that
// has no branch of its own checked out: its default branch (Base, as
// liveDefaults set it), or none (detached). sulky neither pushes it nor
// opens a pull request from it.
func onDefaultBranch(w store.Workspace) (store.WorkspaceRepo, bool) {
	for _, r := range w.Repos {
		if !r.IsWorktree && r.IsGit && (r.Branch == "" || r.Branch == r.Base) {
			return r, true
		}
	}
	return store.WorkspaceRepo{}, false
}

// defaultBranchRefusal is the error a pull request from a folder on its
// default branch gets.
func defaultBranchRefusal(r store.WorkspaceRepo) error {
	what := "the default branch " + r.Branch
	if r.Branch == "" {
		what = "no branch (a detached HEAD)"
	}
	return &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("%s: the folder has %s checked out – a pull request needs a branch of its own: check one out or create one there first", r.RepoID, what)}
}

// defaultBranchSkip says why push skips a repo on its default branch.
func defaultBranchSkip(r store.WorkspaceRepo) (string, msg.Message) {
	return fmt.Sprintf("%s: %s is the default branch (sulky does not push it)", r.RepoID, cmp.Or(r.Branch, "HEAD")), *msg.New(msg.OnDefaultBranch, "repo", r.RepoID, "branch", r.Branch)
}

// forkSharedRefusal refuses to rewind files another agent works in.
func (d *Daemon) forkSharedRefusal(w store.Workspace) error {
	shared, err := d.store.SharedWith(w.ID)
	if err != nil || len(shared) == 0 {
		return err
	}
	return &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("the folder of %s is shared with %s, whose agent works there too: its files cannot go back while that runs", w.Ref(), strings.Join(shared, ", "))}
}
