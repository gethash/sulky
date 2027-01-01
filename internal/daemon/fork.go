package daemon

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/supervisor"
	"github.com/gethash/sulky/internal/workspace"
)

// registerFork handles requests to rewind the conversation, workspace
// files, or both.
func (d *Daemon) registerFork() {
	d.api.Handle(api.MSessionFork, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.SessionForkParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		src, err := d.resolveSession(q.Target)
		if err != nil {
			return nil, err
		}
		return d.fork(ctx, src, q)
	})
}

func (d *Daemon) fork(ctx context.Context, src store.Session, q api.SessionForkParams) (api.SessionForkResult, error) {
	var out api.SessionForkResult
	files := q.Files || q.FilesOnly
	ws, err := d.store.Workspace(src.WorkspaceID)
	if err != nil {
		return out, err
	}
	if q.BeforeFirst && q.AfterTurn != 0 {
		return out, &api.Error{Code: acp.CodeInvalidParams, Message: "before_first goes back to before the first turn: leave after_turn out"}
	}
	to := fmt.Sprintf("the end of turn %d", q.AfterTurn)
	if q.BeforeFirst {
		to = "before the first turn"
	}
	var target map[string]string
	if files {
		if q.AfterTurn <= 0 && !q.BeforeFirst {
			return out, &api.Error{Code: acp.CodeInvalidParams, Message: "files need after_turn (the turn whose end the files go back to) or before_first"}
		}
		if err := d.forkSharedRefusal(ws); err != nil {
			return out, err
		}
		if q.BeforeFirst {
			target, err = d.firstSnapshot(ws.ID, src.ID, nil)
		} else {
			target, err = d.turnSnapshot(ws.ID, src.ID, q.AfterTurn)
		}
		if err != nil {
			return out, err
		}
		if !q.Confirm {
			return out, &api.Error{Code: api.CodeConfirm, Message: fmt.Sprintf("the files of %s go back to %s; what they hold now stays in a new workspace %s – confirm to go ahead", ws.Ref(), to, beforeRewindName(ws.Name))}
		}
	}
	if q.FilesOnly {
		return out, d.rewindFilesOnly(ctx, ws.ID, src, to, target, &out)
	}
	req := supervisor.ForkRequest{Source: src.ID, AfterTurn: q.AfterTurn, BeforeFirst: q.BeforeFirst}
	if files {
		req.BeforeStart = func() error {
			w, err := d.store.Workspace(ws.ID)
			if err != nil {
				return err
			}
			// A session in a folder it shares may have started while
			// the source stopped.
			if err := d.forkSharedRefusal(w); err != nil {
				return err
			}
			return d.rewindFiles(w, src, to, target, &out)
		}
	}
	res, err := d.sup.Fork(ctx, req)
	if err != nil {
		return out, err
	}
	out.Session, out.Method = &res.Session, res.Method
	out.Note = strings.TrimSpace(strings.Join([]string{out.Note, res.Note}, " "))
	return out, nil
}

// rewindFilesOnly rewinds the files and leaves the conversation: under
// the workspace's lock, so no agent starts or comes back meanwhile, and
// only while no agent of the workspace works – the one that does may be
// a newer session than src – nor one in a folder it shares.
func (d *Daemon) rewindFilesOnly(ctx context.Context, wsID string, src store.Session, to string, target map[string]string, out *api.SessionForkResult) error {
	unlock, err := d.sup.LockWorkspace(ctx, wsID)
	if err != nil {
		return err
	}
	defer unlock()
	ws, err := d.store.Workspace(wsID)
	if err != nil {
		return err
	}
	if err := d.forkSharedRefusal(ws); err != nil {
		return err
	}
	// A prompt takes no workspace lock, but the snapshot before it goes
	// out takes this one: a prompt not on its way at the look below waits
	// for the rewind.
	mu := d.snapLock(wsID)
	mu.Lock()
	defer mu.Unlock()
	if s, err := d.store.LatestSession(wsID); err == nil && s.EndedAt == 0 &&
		(midTurn(s.State) || s.State == attention.NeedsApproval || d.sup.Busy(s.ID)) {
		// Cancelling lifts it, confirm cannot: no CodeConfirm.
		return &api.Error{Code: api.CodeApp, Message: fmt.Sprintf("session %s is in a turn – cancel it first, the agent could write while the files go back", s.ID)}
	}
	return d.rewindFilesLocked(ws, src, to, target, out)
}

// turnSnapshot is the snapshot taken when the session's turn that ended
// at seq ended, per repo id.
func (d *Daemon) turnSnapshot(wsID, sessionID string, seq int64) (map[string]string, error) {
	snaps, err := d.store.Snapshots(wsID)
	if err != nil {
		return nil, err
	}
	for _, s := range snaps {
		if s.Kind == store.SnapshotEnd && s.SessionID == sessionID && s.Seq == seq {
			return s.Commits, nil
		}
	}
	return nil, &api.Error{Code: api.CodeNotFound, Message: fmt.Sprintf("no snapshot of turn %d (taken when a turn ends; not for turns before this daemon version or ended while it was down)", seq)}
}

// firstSnapshot is the snapshot from before the session's first turn, per
// repo id: its earliest start snapshot, as long as no finished turn of it
// began before that (a fork's copied turns, history a reclaim replayed, a
// run the agent began itself) – it would be before a later turn then.
// turns are the session's (nil: read here).
func (d *Daemon) firstSnapshot(wsID, sessionID string, turns []store.Turn) (map[string]string, error) {
	none := &api.Error{Code: api.CodeNotFound, Message: "no snapshot from before the first turn (taken before the first prompt goes out; not for sessions before this daemon version, forked or reclaimed ones, or without git)"}
	snaps, err := d.store.Snapshots(wsID)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(snaps, func(s store.Snapshot) bool { return s.Kind == store.SnapshotStart && s.SessionID == sessionID })
	if i < 0 || len(snaps[i].Commits) == 0 {
		return nil, none
	}
	if turns == nil {
		if turns, err = d.store.Turns(sessionID); err != nil {
			return nil, err
		}
	}
	if len(turns) > 0 && cmp.Or(turns[0].StartedAt, turns[0].TS) < snaps[i].TS {
		return nil, none
	}
	return snaps[i].Commits, nil
}

// beforeRewindName is the name of the workspace that keeps what a rewind
// replaced.
func beforeRewindName(name string) string { return name + "-before-rewind" }

// maxRestored bounds the paths listed per repo in the result.
const maxRestored = 200

// rewindFiles takes what the workspace's files hold now as a snapshot,
// keeps it as a new workspace (a worktree on a new branch at the current
// HEAD, the files uncommitted on top) and then writes the files of target
// into the workspace. Nothing is restored unless the snapshot and the new
// workspace exist.
func (d *Daemon) rewindFiles(ws store.Workspace, src store.Session, to string, target map[string]string, out *api.SessionForkResult) error {
	mu := d.snapLock(ws.ID)
	mu.Lock()
	defer mu.Unlock()
	return d.rewindFilesLocked(ws, src, to, target, out)
}

// rewindFilesLocked is rewindFiles for a caller that holds the
// workspace's snapshot lock.
func (d *Daemon) rewindFilesLocked(ws store.Workspace, src store.Session, to string, target map[string]string, out *api.SessionForkResult) error {
	p, err := d.project(ws)
	if err != nil {
		return err
	}
	now, err := workspace.Snapshot(ws, fmt.Sprintf("sulky rewind snapshot of %s (session %s, before going back to %s)", ws.Ref(), src.ID, to), p.CopyFiles)
	if err != nil {
		return fmt.Errorf("saving the current files: %w", err)
	}
	heads := workspace.Heads(ws)

	// A name whose branches are new in every repo: the new worktree's
	// branch is moved to the current HEAD, which must never hit a branch
	// of an archived workspace.
	name := ""
	for i := 1; i <= 20 && name == ""; i++ {
		n := beforeRewindName(ws.Name)
		if i > 1 {
			n = fmt.Sprintf("%s-%d", n, i)
		}
		pre, err := d.ws.Preview(ws.ProjectID, n, workspace.CreateOptions{Ports: portRange(d.config())})
		if errors.As(err, new(*workspace.NoCommitsError)) {
			return noCommits(err) // no name helps
		}
		if err != nil {
			continue
		}
		reused := false
		for _, r := range pre.Repos {
			reused = reused || r.Reused
		}
		if !reused {
			name = n
		}
	}
	if name == "" {
		return fmt.Errorf("no free name for the workspace that keeps the current files (%s…)", beforeRewindName(ws.Name))
	}
	nw, err := d.ws.Create(ws.ProjectID, name, workspace.CreateOptions{CopyFiles: p.CopyFiles, Ports: portRange(d.config())})
	if err != nil {
		return fmt.Errorf("creating %s: %w", name, err)
	}
	for _, r := range nw.Repos {
		if !r.IsWorktree || heads[r.RepoID] == "" || now[r.RepoID] == "" {
			continue
		}
		if err := workspace.CheckoutAt(r.Path, heads[r.RepoID]); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if _, err := workspace.RestoreTree(r.Path, heads[r.RepoID], now[r.RepoID]); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	d.bus.Publish(bus.Event{Type: bus.WorkspaceCreated, ProjectID: nw.ProjectID, WorkspaceID: nw.ID, Data: nw})
	out.Workspace = &nw

	var missing []string
	for _, r := range ws.Repos {
		from, to := now[r.RepoID], target[r.RepoID]
		if from == "" {
			continue // a plain folder
		}
		if to == "" {
			missing = append(missing, r.Path)
			continue
		}
		paths, err := workspace.RestoreTree(r.Path, from, to)
		if len(paths) > 0 {
			if out.Restored == nil {
				out.Restored = map[string][]string{}
			}
			out.Restored[r.Path] = paths[:min(len(paths), maxRestored)]
		}
		if err != nil {
			return fmt.Errorf("restoring %s: %w", r.Path, err)
		}
	}
	if len(missing) > 0 {
		out.Note = "not restored (no snapshot of that turn): " + strings.Join(missing, ", ")
	}
	d.publishWS(ws)
	return nil
}
