package daemon

import (
	"cmp"
	"fmt"
	"sync"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// snapshot records the working tree of a workspace at a turn boundary
// (workspace.Snapshot) and what it is in the store. A failed repo is left
// out of the row, so a diff of that turn misses it, and logged; nothing
// else depends on it.
func (d *Daemon) snapshot(wsID, sessionID, kind string, seq int64) {
	if !d.snapBegin() {
		return
	}
	defer d.snaps.Done()
	mu := d.snapLock(wsID)
	mu.Lock()
	defer mu.Unlock()
	d.takeSnapshot(wsID, sessionID, kind, seq)
}

// snapshotLater takes the workspace's snapshot lock now and the snapshot
// on its own goroutine: a turn's end is recorded from the session's read
// loop, which must not wait for git, yet a prompt sent right after must
// find the end snapshot taken before its own start snapshot.
func (d *Daemon) snapshotLater(wsID, sessionID, kind string, seq int64) {
	if !d.snapBegin() {
		return
	}
	mu := d.snapLock(wsID)
	mu.Lock()
	go func() {
		defer d.snaps.Done()
		defer mu.Unlock()
		d.takeSnapshot(wsID, sessionID, kind, seq)
	}()
}

// snapshotWait bounds how long a stopping daemon waits for snapshots in
// flight; each git call has its own timeout besides.
const snapshotWait = 5 * time.Second

// snapBegin counts a snapshot in, unless the daemon is stopping.
func (d *Daemon) snapBegin() bool {
	d.snapGate.RLock()
	defer d.snapGate.RUnlock()
	if d.snapStop {
		return false
	}
	d.snaps.Add(1)
	return true
}

// waitSnapshots refuses new snapshots and waits up to max for those in
// flight: their git children write into the repos (write-tree,
// commit-tree, update-ref), which must be done when the daemon is gone.
// It waits on sulky's own git processes, never on an agent.
func (d *Daemon) waitSnapshots(max time.Duration) {
	d.snapGate.Lock()
	d.snapStop = true
	d.snapGate.Unlock()
	done := make(chan struct{})
	go func() {
		d.snaps.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(max):
		d.log.Warn("snapshots still running at stop", "waited", max)
	}
}

func (d *Daemon) snapLock(wsID string) *sync.Mutex {
	mu, _ := d.snapMu.LoadOrStore(wsID, &sync.Mutex{})
	return mu.(*sync.Mutex)
}

func (d *Daemon) takeSnapshot(wsID, sessionID, kind string, seq int64) {
	w, err := d.store.Workspace(wsID)
	if err != nil || w.ArchivedAt != 0 {
		return
	}
	msg := fmt.Sprintf("sulky %s snapshot of %s (session %s", kind, w.Ref(), sessionID)
	if seq > 0 {
		msg += fmt.Sprintf(", seq %d", seq)
	}
	commits, err := workspace.Snapshot(w, msg+")", d.config().Project[w.ProjectID].CopyFiles)
	if err != nil {
		d.log.Warn("snapshot", "workspace", w.Ref(), "kind", kind, "err", err)
	}
	if len(commits) == 0 {
		return
	}
	shared, _ := d.store.SharedWith(wsID)
	if _, err := d.store.AddSnapshot(store.Snapshot{WorkspaceID: wsID, SessionID: sessionID, Kind: kind, Seq: seq, Commits: commits, Shared: len(shared) > 0}); err != nil {
		d.log.Warn("record snapshot", "workspace", w.Ref(), "err", err)
	}
}

// diffScope turns workspace.diff's scope into what workspace.Diff compares:
// the merge-base (base), HEAD (uncommitted), snapshots (turn, session), a
// commit and its parent (commit) or the merge-base and HEAD (commits).
//
// An archived workspace (w's repos in their project folders, historyRepos)
// has no working tree: only the scopes between commits (turn, session,
// commit) work there.
func (d *Daemon) diffScope(w store.Workspace, q api.WorkspaceDiffParams) (workspace.DiffOptions, error) {
	o := workspace.DiffOptions{Patch: q.Patch, CopyFiles: d.config().Project[w.ProjectID].CopyFiles, Uncommitted: true}
	archived := w.ArchivedAt != 0
	if archived {
		switch q.Scope {
		case api.DiffTurn, api.DiffSession, api.DiffCommit:
			o.Uncommitted = false // the commits say nothing about a working tree
		default:
			return o, &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("workspace %s is archived: no working tree, so no scope %q – only turn, session and commit", w.Ref(), cmp.Or(q.Scope, api.DiffBase)),
				Msg: msg.New(msg.WorkspaceArchived, "workspace", w.Ref(), "id", w.ID)}
		}
	}
	if q.Against != "" && q.Scope != api.DiffCommit {
		return o, &api.Error{Code: acp.CodeInvalidParams, Message: "against works with scope commit only"}
	}
	var snaps []store.Snapshot
	need := q.Scope == api.DiffTurn || q.Scope == api.DiffSession || (q.Patch && q.Provenance)
	if need {
		var err error
		if snaps, err = d.store.Snapshots(w.ID); err != nil {
			return o, err
		}
	}
	if q.Patch && q.Provenance {
		o.TurnOf = map[string]workspace.TurnRef{}
		for c, s := range turnCommits(snaps) {
			o.TurnOf[c] = workspace.TurnRef{Seq: s.Seq, Session: s.SessionID}
		}
	}
	sessionID := q.Session
	latest, latestErr := d.store.LatestSession(w.ID)
	if sessionID == "" && (q.Scope == api.DiffTurn || q.Scope == api.DiffSession) {
		if latestErr != nil {
			return o, &api.Error{Code: api.CodeNotFound, Message: "no session in " + w.Ref()}
		}
		sessionID = latest.ID
	}
	switch q.Scope {
	case "", api.DiffBase:
	case api.DiffUncommitted:
		o.From = workspace.Heads(w)
	case api.DiffTurn:
		for i, s := range snaps {
			if s.Kind != store.SnapshotEnd || s.SessionID != sessionID || s.Seq != q.Turn {
				continue
			}
			if i == 0 {
				return o, &api.Error{Code: api.CodeNotFound, Message: fmt.Sprintf("no snapshot before turn %d – it began before sulky took them", q.Turn)}
			}
			o.From, o.To = snaps[i-1].Commits, s.Commits
			return o, nil
		}
		return o, &api.Error{Code: api.CodeNotFound, Message: fmt.Sprintf("no snapshot of turn %d in %s (taken when a turn ends; not for turns before this daemon version or ended while it was down)", q.Turn, w.Ref())}
	case api.DiffSession:
		first, last := -1, -1
		for i, s := range snaps {
			if s.SessionID == sessionID {
				if first < 0 {
					first = i
				}
				last = i
			}
		}
		if first < 0 {
			return o, &api.Error{Code: api.CodeNotFound, Message: "no snapshot of this session in " + w.Ref()}
		}
		from := first
		if snaps[first].Kind == store.SnapshotEnd { // a run the agent began itself: from the one before
			if from = first - 1; from < 0 {
				return o, &api.Error{Code: api.CodeNotFound, Message: "no snapshot before the session's first turn"}
			}
		}
		o.From = snaps[from].Commits
		if archived || latestErr != nil || latest.ID != sessionID {
			o.To = snaps[last].Commits // an older session (or no working tree): up to its last turn
		}
	case api.DiffCommit:
		return commitScope(w, q.Commit, q.Against, o)
	case api.DiffCommits:
		o.Committed, o.Uncommitted = true, false
	default:
		return o, &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("unknown scope %q (base, uncommitted, turn, session, commit or commits)", q.Scope)}
	}
	return o, nil
}

// commitScope diffs one commit against its first parent (a root commit
// against the empty tree), or against what against names, in each repo of
// w that has both: the same shape as every other scope, a tree-to-tree
// diff without the working tree.
func commitScope(w store.Workspace, commit, against string, o workspace.DiffOptions) (workspace.DiffOptions, error) {
	if !workspace.IsCommitID(commit) {
		return o, &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("scope commit needs a commit id (4 to 64 hex digits), not %q", commit)}
	}
	switch against {
	case "", api.AgainstBase, api.AgainstUpstream:
	default:
		if !workspace.IsCommitID(against) {
			return o, &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("against %q: want base, upstream or a commit id", against)}
		}
	}
	o.Uncommitted = false // a commit of the past says nothing about the working tree
	o.From, o.To = map[string]string{}, map[string]string{}
	var lastErr error
	for _, r := range w.Repos {
		if !r.HasGit() {
			continue
		}
		var sha, from string
		var err error
		if against == "" {
			sha, from, err = workspace.CommitParent(r, commit)
		} else {
			sha, from, err = workspace.CommitAgainst(r, commit, against)
		}
		if err != nil {
			lastErr = err
			continue
		}
		o.From[r.RepoID], o.To[r.RepoID] = from, sha
	}
	if len(o.From) == 0 {
		m := fmt.Sprintf("no commit %s in %s", commit, w.Ref())
		if against != "" && lastErr != nil {
			m = lastErr.Error()
		}
		return o, &api.Error{Code: api.CodeNotFound, Message: m}
	}
	return o, nil
}

// turnCommits maps each snapshot commit a turn's end made new to that
// end snapshot, per repo. A turn that changed nothing ends on the commit
// before it (an unchanged tree reuses the commit), so that commit keeps
// the turn that wrote it, not the later one that only ended on it.
func turnCommits(snaps []store.Snapshot) map[string]store.Snapshot {
	out := map[string]store.Snapshot{}
	prev := map[string]string{} // repo id → the commit of its last snapshot
	for _, s := range snaps {
		for repo, c := range s.Commits {
			if _, known := out[c]; s.Kind == store.SnapshotEnd && c != prev[repo] && !known {
				out[c] = s
			}
			prev[repo] = c
		}
	}
	return out
}
