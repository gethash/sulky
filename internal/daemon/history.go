package daemon

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/ids"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// The history of archived workspaces: read by id (names can repeat),
// brought back as a new workspace by workspace.restore, or purged.

// resolveWSHistory finds a workspace for a read of its history
// (workspace.sessions, workspace.diff, workspace.commits, the search
// filter): an archived one too, by its id or by a ref no active workspace
// has (the newest archived one of that name). Nothing that changes a
// workspace or reads its working tree may use it: those use resolveWS.
func (d *Daemon) resolveWSHistory(ref string) (store.Workspace, error) {
	w, err := d.ws.ResolveAny(ref)
	if errors.Is(err, store.ErrNotFound) {
		return w, &api.Error{Code: api.CodeNotFound, Message: err.Error()}
	}
	return w, err
}

// resolveRestore finds the archived workspace workspace.restore brings
// back: by its id, else by ref the newest archived workspace of that name,
// even while an active one has the name (the restore then needs another
// name). A ref that only an active workspace has resolves to it, which
// the restore refuses as not archived.
func (d *Daemon) resolveRestore(ref string) (store.Workspace, error) {
	if ref != "" && !strings.Contains(ref, "/") {
		if w, err := d.store.Workspace(ref); err == nil {
			return w, nil
		}
	}
	if p, n, ok := strings.Cut(ref, "/"); ok {
		if w, err := d.store.ArchivedByName(p, n); err == nil {
			return w, nil
		}
	}
	return d.resolveWSHistory(ref)
}

// archivedError refuses a change (or a read of the working tree) asked of
// an archived workspace.
func archivedError(w store.Workspace) error {
	return &api.Error{Code: api.CodeNotFound,
		Message: fmt.Sprintf("workspace %s (%s) is archived: only its history can be read – restore it with `sulky ws restore %s`", w.Ref(), w.ID, w.ID),
		Msg:     msg.New(msg.WorkspaceArchived, "workspace", w.Ref(), "id", w.ID)}
}

// historyRepos points an archived workspace's git repos at the project's
// repo folders: its worktrees are gone, its commits and snapshots are in
// the object store they shared.
func (d *Daemon) historyRepos(w store.Workspace) (store.Workspace, error) {
	repos, err := d.store.AllRepos(w.ProjectID)
	if err != nil {
		return w, err
	}
	return workspace.AtRepos(w, repos), nil
}

// sessionsAcrossRestores is workspace.sessions: w's sessions before before,
// newest first, and once they run out those of the archived workspace w
// was restored from, and so on back.
func (d *Daemon) sessionsAcrossRestores(w store.Workspace, before int64, limit int) (api.WorkspaceSessionsResult, error) {
	res := api.WorkspaceSessionsResult{Workspace: w.Ref(), Sessions: []store.Session{}}
	chain := map[string]store.Workspace{}
	var order []string
	seen := map[string]bool{}
	for cur := w; ; {
		seen[cur.ID] = true
		ss, err := d.store.SessionsBefore(cur.ID, before, limit+1-len(res.Sessions))
		if err != nil {
			return res, err
		}
		res.Sessions = append(res.Sessions, ss...)
		if cur.ID != w.ID {
			chain[cur.ID] = cur
			order = append(order, cur.ID)
		}
		if len(res.Sessions) > limit || cur.RestoredFrom == "" || seen[cur.RestoredFrom] {
			break
		}
		prev, err := d.store.Workspace(cur.RestoredFrom)
		if err != nil {
			break // gone from the store: the chain ends here
		}
		cur = prev
	}
	if len(res.Sessions) > limit {
		res.Sessions, res.More = res.Sessions[:limit], true
	}
	on := map[string]bool{}
	for _, s := range res.Sessions {
		on[s.WorkspaceID] = true
	}
	for _, id := range order {
		if on[id] {
			res.RestoredFrom = append(res.RestoredFrom, chain[id])
		}
	}
	return res, nil
}

// listArchived is workspace.list {archived}: the archived workspaces, the
// most recently archived first, each worktree repo with whether its
// branch is still there.
func (d *Daemon) listArchived(q api.WorkspaceListParams) ([]store.Workspace, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 50
	}
	wss, err := d.store.ArchivedWorkspaces(q.Project, q.Before, limit)
	if err != nil {
		return nil, err
	}
	repos := map[string][]store.Repo{}
	for i := range wss {
		w := &wss[i]
		rs, ok := repos[w.ProjectID]
		if !ok {
			rs, _ = d.store.AllRepos(w.ProjectID)
			repos[w.ProjectID] = rs
		}
		state := map[string]string{}
		for _, r := range workspace.AtRepos(*w, rs).Repos {
			state[r.RepoID] = workspace.BranchStateOf(r)
		}
		for j := range w.Repos {
			w.Repos[j].BranchState = state[w.Repos[j].RepoID]
		}
	}
	if wss == nil {
		wss = []store.Workspace{}
	}
	return wss, nil
}

// restoreWorkspace serves workspace.restore: the archived workspace comes
// back as a new one, through the same create as workspace.create. Its
// worktrees continue the old branches where they still exist (sulky's own
// when it made them for the archived workspace), else new ones from the
// old base; a direct workspace works in the project folder again.
func (d *Daemon) restoreWorkspace(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.WorkspaceRestoreParams
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	old, err := d.resolveRestore(q.Workspace)
	if err != nil {
		return nil, err
	}
	if old.ArchivedAt == 0 {
		return nil, &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("workspace %s is not archived", old.Ref())}
	}
	unlock, err := d.sup.LockWorkspace(ctx, old.ID)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if old, err = d.store.Workspace(old.ID); err != nil {
		return nil, err
	}
	proj, ok := d.config().Project[old.ProjectID]
	if !ok {
		return nil, noProject(old.ProjectID)
	}
	name := cmp.Or(strings.TrimSpace(q.Name), old.Name)
	res := api.WorkspaceRestoreResult{Repos: []api.RestoredRepo{}}
	if _, err := d.store.WorkspaceByName(old.ProjectID, name); err == nil {
		res.SuggestedName, _ = d.ws.FreeName(old.ProjectID, name)
		return res, &api.Error{Code: acp.CodeInvalidParams,
			Message: fmt.Sprintf("workspace %s/%s exists: restore under another name (name), e.g. %s", old.ProjectID, name, res.SuggestedName),
			Msg:     msg.New(msg.WorkspaceNameTaken, "name", name, "suggestion", res.SuggestedName)}
	}
	branch := strings.TrimSpace(q.Branch)
	cq := api.WorkspaceCreateParams{Project: old.ProjectID, Name: name, Prompt: q.Prompt, Place: q.Place, Branch: branch}
	if cq.Place == "" {
		// Where the archived one worked. An archived main comes back as a
		// direct workspace in the project folder: main exists again, so
		// it cannot be main.
		// A branch named makes it a worktree all the same.
		cq.Place = workspace.PlaceNew
		if (old.Kind == store.KindDirect || old.Kind == store.KindMain) && branch == "" {
			cq.Place = workspace.PlaceDirect
		}
	}
	// The same checks as workspace.create's (place, branch name), and a
	// direct workspace takes no branch.
	opt, err := d.createOptions(&cq, proj)
	if err != nil {
		return nil, err
	}
	opt.RestoreBranch = branch
	res.Place = cq.Place
	if cq.Place == workspace.PlaceDirect && old.Kind == store.KindWorktree {
		// The result says whether the work still has its branch to go on
		// from (a background read of refs only).
		if h, err := d.historyRepos(old); err == nil {
			state := map[string]string{}
			for _, r := range h.Repos {
				state[r.RepoID] = workspace.BranchStateOf(r)
			}
			for i := range old.Repos {
				old.Repos[i].BranchState = state[old.Repos[i].RepoID]
			}
		}
	}
	opt.RestoredFrom, opt.Title, opt.TitleByPerson = old.ID, old.Title, old.TitleByPerson
	if old.Kind == store.KindWorktree && cq.Place != workspace.PlaceDirect {
		opt.Restore = map[string]workspace.RestoreRepo{}
		for _, r := range old.Repos {
			if r.IsWorktree {
				opt.Restore[r.RepoID] = workspace.RestoreRepo{Branch: r.Branch, Base: r.Base, Head: r.Head}
			}
		}
	}
	// The old branch under the old name holds other work since: the same
	// refusal as a taken name, with a name whose branch is free.
	// A branch the person chose that holds other work: refused with a
	// branch no repo has.
	holdsOther := func(err error) (any, error) {
		if !errors.Is(err, workspace.ErrBranchHoldsOther) {
			return nil, noCommits(err)
		}
		var chosen interface{ ChosenBranch() bool }
		if errors.As(err, &chosen) && chosen.ChosenBranch() {
			res.SuggestedBranch, _ = d.ws.FreeBranch(old.ProjectID, branch)
			return res, &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("%v, e.g. %s", err, res.SuggestedBranch)}
		}
		res.SuggestedName, _ = d.ws.FreeName(old.ProjectID, name)
		return res, &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("%v, e.g. %s", err, res.SuggestedName)}
	}
	if q.DryRun {
		w, err := d.ws.Preview(old.ProjectID, name, opt)
		if err != nil {
			return holdsOther(err)
		}
		w.RestoredFrom, w.Title, w.TitleByPerson = old.ID, old.Title, old.TitleByPerson
		res.Workspace, res.Repos = w, restoredRepos(old, w, branch)
		return res, nil
	}
	w, err := d.ws.Create(old.ProjectID, name, opt)
	if err != nil {
		return holdsOther(err)
	}
	res.Repos = restoredRepos(old, w, branch)
	res.Workspace, err = d.created(w, cq, proj, nil)
	return res, err
}

// restoreStart names the commit a restore onto a chosen branch starts
// from: the one the archived worktree had, else its old branch's tip.
func restoreStart(o store.WorkspaceRepo) string {
	if o.Head == "" {
		return "the tip of " + o.Branch
	}
	return "the archived commit " + o.Head[:min(len(o.Head), 8)]
}

// restoredRepos says how restoring old as w took up each repo; branch is
// the one the person chose ("": none).
func restoredRepos(old, w store.Workspace, branch string) []api.RestoredRepo {
	out := []api.RestoredRepo{}
	now := map[string]store.WorkspaceRepo{}
	for _, r := range w.Repos {
		now[r.RepoID] = r
	}
	had := map[string]bool{}
	for _, o := range old.Repos {
		had[o.RepoID] = true
		if !o.HasGit() {
			continue // a plain folder is linked again, nothing to say
		}
		r, ok := now[o.RepoID]
		switch {
		case !ok:
			out = append(out, api.RestoredRepo{Repo: o.RepoID, How: api.RestoreLeftOut, OldBranch: o.Branch,
				Note: "no longer in the project: left out"})
		case !r.IsWorktree && o.IsWorktree && o.Branch != "":
			direct := api.RestoredRepo{Repo: o.RepoID, How: api.RestoreDirect, OldBranch: o.Branch}
			switch o.BranchState {
			case workspace.BranchKept:
				direct.Note = fmt.Sprintf("works in the project folder; the archived work stays on %s – check it out there to go on with it", o.Branch)
			case workspace.BranchDeleted:
				direct.OldBranchDeleted = true
				direct.Note = fmt.Sprintf("works in the project folder; branch %s was deleted, so the archived work is on no branch (restore onto a branch to have it on one)", o.Branch)
			default:
				direct.OldBranchUnknown = true
				direct.Note = fmt.Sprintf("works in the project folder; could not check branch %s", o.Branch)
			}
			out = append(out, direct)
		case !r.IsWorktree:
			out = append(out, api.RestoredRepo{Repo: o.RepoID, How: api.RestoreDirect, Note: "works in the project folder again"})
		case !o.IsWorktree: // a direct or main workspace now in a worktree
			how, note := api.RestoreNew, fmt.Sprintf("worked in the project folder: starts %s from %s", r.Branch, r.Base)
			if r.Reused {
				how, note = api.RestoreContinued, fmt.Sprintf("worked in the project folder: continues %s", r.Branch)
			}
			out = append(out, api.RestoredRepo{Repo: o.RepoID, How: how, Branch: r.Branch, Base: r.Base, Note: note})
		case r.Restored == api.RestoreBranched:
			out = append(out, api.RestoredRepo{Repo: o.RepoID, How: api.RestoreBranched, Branch: r.Branch, OldBranch: o.Branch, Base: r.Base,
				Note: fmt.Sprintf("starts %s at %s: the work goes on there", r.Branch, restoreStart(o))})
		case r.Restored == api.RestoreNew && branch != "":
			out = append(out, api.RestoredRepo{Repo: o.RepoID, How: api.RestoreNew, Branch: r.Branch, OldBranch: o.Branch, Base: r.Base,
				Note: fmt.Sprintf("the archived commit is gone: starts %s from %s", r.Branch, r.Base)})
		case r.Restored == api.RestoreContinued:
			out = append(out, api.RestoredRepo{Repo: o.RepoID, How: api.RestoreContinued, Branch: r.Branch, OldBranch: o.Branch, Base: r.Base,
				Note: "continues " + r.Branch})
		case r.Restored == api.RestoreFromRemote:
			out = append(out, api.RestoredRepo{Repo: o.RepoID, How: api.RestoreFromRemote, Branch: r.Branch, OldBranch: o.Branch, Base: r.Base,
				Note: fmt.Sprintf("continues %s from its remote (the local branch was deleted)", r.Branch)})
		default: // gone, or no longer the archived work: a new branch
			why := fmt.Sprintf("branch %s was deleted", o.Branch)
			switch r.RestoredWhy {
			case workspace.RestoredRecreated:
				why = fmt.Sprintf("branch %s was re-created since", o.Branch)
			case workspace.RestoredLanded:
				why = fmt.Sprintf("the work of %s is in %s already", o.Branch, r.Base)
			}
			note := fmt.Sprintf("%s: starts %s from %s", why, r.Branch, r.Base)
			if r.Reused { // sulky/<name> exists: continued
				note = fmt.Sprintf("%s: continues %s, which exists", why, r.Branch)
			}
			out = append(out, api.RestoredRepo{Repo: o.RepoID, How: api.RestoreNew, Branch: r.Branch, OldBranch: o.Branch, Base: r.Base, Note: note})
		}
	}
	for _, r := range w.Repos {
		if had[r.RepoID] || !r.IsWorktree {
			continue
		}
		how, note := api.RestoreNew, fmt.Sprintf("new in the project: starts %s from %s", r.Branch, r.Base)
		if r.Reused {
			how, note = api.RestoreContinued, fmt.Sprintf("new in the project: continues %s", r.Branch)
		}
		out = append(out, api.RestoredRepo{Repo: r.RepoID, How: how, Branch: r.Branch, Base: r.Base, Note: note})
	}
	return out
}

// purgeWorkspace is workspace.purge: one archive's history, or the
// archives a filter picks. Without Workspace the filter must say All or
// ArchivedBefore, so an empty call never reaches every archive.
func (d *Daemon) purgeWorkspace(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.WorkspacePurgeParams
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	filter := q.All || q.ArchivedBefore != 0 || q.Project != ""
	switch {
	case q.Workspace != "" && filter:
		return nil, &api.Error{Code: acp.CodeInvalidParams, Message: "purge either one archive or by filter (all, archived_before, project), not both"}
	case q.Workspace != "":
	case q.All && q.ArchivedBefore != 0:
		return nil, &api.Error{Code: acp.CodeInvalidParams, Message: "purge all or those archived before a time, not both"}
	case q.ArchivedBefore < 0:
		return nil, &api.Error{Code: acp.CodeInvalidParams, Message: "archived_before must be a time (unix ms)"}
	case q.All || q.ArchivedBefore > 0:
		return d.purgeFiltered(ctx, q)
	default:
		return nil, &api.Error{Code: acp.CodeInvalidParams, Message: "purge needs an archive, or all or archived_before"}
	}
	if !q.Confirm {
		return nil, &api.Error{Code: acp.CodeInvalidParams, Message: "purging archive history requires confirmation"}
	}
	w, err := d.resolveRestore(q.Workspace)
	if err != nil {
		return nil, err
	}
	return d.purgeArchive(ctx, w)
}

// purgeFiltered lists the archives q's filter picks and, with Confirm,
// purges them one after the other: one that fails keeps its archive and
// says why, and the rest still go.
func (d *Daemon) purgeFiltered(ctx context.Context, q api.WorkspacePurgeParams) (api.WorkspacePurgeResult, error) {
	res := api.WorkspacePurgeResult{Repos: []string{}, Items: []api.PurgeItem{}, Applied: q.Confirm}
	// A project gone from config.toml may still have archives in the store.
	if q.Project != "" {
		if _, err := d.store.Project(q.Project); err != nil {
			return res, &api.Error{Code: api.CodeNotFound, Message: fmt.Sprintf("unknown project %q", q.Project)}
		}
	}
	wss, err := d.store.ArchivedWorkspaces(q.Project, q.ArchivedBefore, 0)
	if err != nil {
		return res, err
	}
	repos := map[string][]store.Repo{}
	for _, w := range wss {
		item := api.PurgeItem{ID: w.ID, Workspace: w.Ref(), Title: w.Title, ArchivedAt: w.ArchivedAt}
		if ss, err := d.store.WorkspaceSessions(w.ID); err == nil {
			item.Runs = len(ss)
		}
		rs, ok := repos[w.ProjectID]
		if !ok {
			rs, _ = d.store.AllRepos(w.ProjectID)
			repos[w.ProjectID] = rs
		}
		for _, r := range workspace.AtRepos(w, rs).Repos {
			if state := workspace.BranchStateOf(r); state != "" {
				item.Branches = append(item.Branches, api.PurgeBranch{Repo: r.RepoID, Branch: r.Branch, State: state})
			}
		}
		res.Items = append(res.Items, item)
	}
	if !q.Confirm {
		return res, nil
	}
	for i := range res.Items {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		w, err := d.store.Workspace(res.Items[i].ID)
		if err == nil {
			_, err = d.purgeArchive(ctx, w)
		}
		if err != nil {
			res.Items[i].Error = err.Error()
			continue
		}
		res.Items[i].Done = true
	}
	return res, nil
}

// forgetGitCache drops a purged workspace's git check entries: they are
// only read for workspaces the store still knows. d.conflicts stays as it
// is: it is keyed by ref and holds only active workspaces, so the purged
// ref is either absent or an active workspace's of the same name, and
// readers encode it outside conflictMu (see its declaration).
func (d *Daemon) forgetGitCache(w store.Workspace) {
	d.gitCheckMu.Lock()
	defer d.gitCheckMu.Unlock()
	delete(d.gitDiffs, w.ID)
	d.conflictMu.Lock()
	delete(d.gitFacts, w.ID)
	delete(d.gitRevisions, w.ID)
	d.conflictMu.Unlock()
	// the pull request poll's per-pull-request entries (prKey: "<id>/...")
	for _, m := range []*sync.Map{&d.mergedCache, &d.prSeen} {
		m.Range(func(k, _ any) bool {
			if key, ok := k.(string); ok && strings.HasPrefix(key, w.ID+"/") {
				m.Delete(k)
			}
			return true
		})
	}
}

// purgeArchive deletes only w's history. Each ref deletion and session
// directory removal can safely be retried.
func (d *Daemon) purgeArchive(ctx context.Context, w store.Workspace) (*api.WorkspacePurgeResult, error) {
	unlock, err := d.sup.LockWorkspace(ctx, w.ID)
	if err != nil {
		return nil, err
	}
	defer unlock()
	w, err = d.store.Workspace(w.ID)
	if err != nil {
		return nil, err
	}
	if w.ArchivedAt == 0 {
		return nil, &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("workspace %s is not archived", w.Ref())}
	}
	snap := d.snapLock(w.ID)
	snap.Lock()
	defer snap.Unlock()
	history, err := d.historyRepos(w)
	if err != nil {
		return nil, err
	}
	if len(history.Repos) != len(w.Repos) {
		return nil, fmt.Errorf("some repositories of %s are missing from the project", w.Ref())
	}
	sessions, err := d.store.WorkspaceSessions(w.ID)
	if err != nil {
		return nil, err
	}
	for _, s := range sessions {
		if !ids.ValidSlug(s.ID) {
			return nil, fmt.Errorf("invalid stored session id %q", s.ID)
		}
	}
	res := &api.WorkspacePurgeResult{ID: w.ID, Workspace: w.Ref(), Repos: []string{}}
	for _, r := range history.Repos {
		if !r.HasGit() {
			continue
		}
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if err := workspace.DropSnapshots(r.Path, w.ID); err != nil {
			return res, err
		}
		res.Repos = append(res.Repos, r.RepoID)
	}
	for _, s := range sessions {
		if err := os.RemoveAll(d.opts.Layout.SessionDir(s.ID)); err != nil {
			return res, err
		}
	}
	if err := d.store.PurgeWorkspace(w.ID); err != nil {
		return res, err
	}
	d.removeUploads(w) // a folder that stays (main, direct) keeps nothing of the purged workspace's
	d.forgetGitCache(w)
	d.gitKickMu.Lock()
	delete(d.gitPending, w.ID)
	d.gitKickMu.Unlock()
	d.setupMu.Lock()
	delete(d.setupGen, w.ID)
	d.setupMu.Unlock()
	d.dropFileIndex(w.ID)
	d.publishWS(w)
	return res, nil
}
