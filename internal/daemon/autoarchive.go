package daemon

import (
	"context"
	"math"
	"slices"
	"time"

	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/terminal"
	"github.com/gethash/sulky/internal/workspace"
)

// Auto-archive: a project with archive_landed (config.Project) lets the
// daemon archive a worktree workspace whose work has landed once it has
// rested for the set age. Like Prune's "stop agents that wait for you", it
// stops an agent that only waits for its next prompt (sessions do not end
// after a turn, so without that nothing would ever go); it never stops a
// turn, an open approval or a handed-off session, and it never purges. A
// branch goes only under the Landed rule, as in prune. A running terminal
// (a dev server, the person's shell) keeps the workspace: archive would
// end it, and what runs there is no activity the rest rule sees.

func (d *Daemon) kickSweep() {
	select {
	case d.sweepKick <- struct{}{}:
	default:
	}
}

// archiveLoop runs the sweep whenever something may have changed: after each
// pull request pass (which also lets an age run out) and when the git check
// sees a branch land. It is its own goroutine so that a slow teardown or
// forge call holds up neither loop.
func (d *Daemon) archiveLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-d.sweepKick:
			d.sweepLanded(ctx)
		}
	}
}

// lastActivity is the latest moment anything happened in w: a session's
// state change or end, the workspace's own state change, a pull request
// changing state or checks (unix ms).
func lastActivity(w store.Workspace, sessions []store.Session) int64 {
	last := max(w.CreatedAt, w.StateSince)
	for _, s := range sessions {
		last = max(last, s.StateSince, s.EndedAt)
	}
	for _, r := range w.Repos {
		last = max(last, r.PRSince)
	}
	return last
}

// restedLong reports whether nothing happened in w for after.
func restedLong(w store.Workspace, sessions []store.Session, after time.Duration, now time.Time) bool {
	return now.Sub(time.UnixMilli(lastActivity(w, sessions))) >= after
}

// sweepStop reports whether the sweep may take a workspace whose sessions
// are these, and whether it must stop an agent to do so: an agent that only
// waits for its next prompt is stopped; one mid-turn, waiting for an
// approval or handed off keeps the workspace.
func sweepStop(sessions []store.Session) (ok, stop bool) {
	for _, s := range sessions {
		if s.EndedAt != 0 {
			continue
		}
		if c := sessionCheck(s, true); c.Kind == "session" || c.MidTurn {
			return false, false
		}
		stop = true
	}
	return true, stop
}

// sweepLanded archives the workspaces archive_landed allows. It takes no
// workspace lock itself (archive does) and treats every refusal as "not
// now": the next kick looks again.
func (d *Daemon) sweepLanded(ctx context.Context) {
	cfg := d.config()
	wss, err := d.store.Workspaces("")
	if err != nil {
		return
	}
	for _, w := range wss {
		if ctx.Err() != nil {
			return
		}
		after, ok := cfg.Project[w.ProjectID].ArchiveLandedAfter()
		if !ok || w.Kind != store.KindWorktree || w.State == store.WSSettingUp || w.StartPending {
			continue
		}
		sessions, err := d.store.WorkspaceSessions(w.ID)
		if err != nil || !restedLong(w, sessions, after, time.Now()) {
			continue
		}
		if slices.ContainsFunc(d.terms.List(w.ID), func(i terminal.Info) bool { return i.Running }) {
			continue
		}
		take, stop := sweepStop(sessions)
		if !take {
			continue
		}
		// Never "never committed": an unused workspace is not landed work.
		var heads map[string]string
		if hasWorktree(w) {
			heads = d.mergedHeads(ctx, w, true)
		}
		reason := d.pruneReason(w, time.Duration(math.MaxInt64), heads)
		if reason != pruneMergedPR && reason != pruneMergedBranch {
			continue
		}
		if len(workspace.Dirty(w, cfg.Project[w.ProjectID].CopyFiles)) > 0 {
			continue
		}
		if _, open := unlanded(w, heads); open {
			continue
		}
		// archive checks again under the lock; an agent that started a turn
		// since the look above is refused there (By auto), not stopped.
		opt := workspace.ArchiveOptions{DeleteBranch: true, MergedHeads: heads, Stop: stop, By: store.ArchivedByAuto}
		if _, err := d.archive(ctx, w, opt); err != nil {
			d.log.Debug("auto-archive skipped", "workspace", w.Ref(), "err", err)
			continue
		}
		d.log.Info("auto-archived", "workspace", w.Ref(), "reason", reason, "archive_landed", cfg.Project[w.ProjectID].ArchiveLandedOrDefault())
	}
}
