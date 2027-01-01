package daemon

import (
	"context"
	"encoding/json"
	"sort"
	"sync"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/flight"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// maxActivityWindow bounds project.activity: the status history is read
// whole for the window, commits per repo.
const maxActivityWindow = 31 * 24 * time.Hour

// activityLogCache keeps the activity log of each repo: the commits of its
// range (workspace.ActivityLog), newest first, with the range they were read
// at. The Activity tab asks project.activity at least once a second and
// the cache spares a git log per repo (~20 ms) on each answer; the log changes
// only when the range's refs move, so a repeated request whose refs did not
// move reads the cache and applies the window itself — no git log. The
// window is not part of the key: it slides with every request (to is "now"),
// and keying on it would miss every time. The daemon serves many
// connections at once, so the map is guarded; one entry per repo path, the
// newest range read for it. The git log runs outside the mutex, so one slow
// repo never holds up another's requests; concurrent misses for one range
// share one log (reads), and a log that failed is not kept.
type activityLogCache struct {
	mu    sync.Mutex
	m     map[string]activityLogEntry
	reads flight.Group[activityLogRead]
	// read is workspace.ActivityLog; tests stand in.
	read func(store.WorkspaceRepo) ([]workspace.CommitInfo, error)
}

type activityLogEntry struct {
	base, tip string
	log       []workspace.CommitInfo
}

type activityLogRead struct {
	log []workspace.CommitInfo
	err error
}

// activityCommits are the repo's commits in [from, to): the cached log when
// its range still is the repo's, else a fresh git log. A range that does not
// resolve (a deleted branch) reads the log anyway, which then fails as it
// always did.
func (d *Daemon) activityCommits(r store.WorkspaceRepo, from, to time.Time) []workspace.CommitInfo {
	base, tip, ok := workspace.ActivityRange(r)
	if !ok {
		return workspace.Commits(r, from, to)
	}
	return workspace.ActivityIn(d.actLogs.log(r, base, tip), from, to)
}

// log is the repo's activity log at the range base..tip: the cached one,
// or one read now (without the mutex) and kept when it could be read.
func (c *activityLogCache) log(r store.WorkspaceRepo, base, tip string) []workspace.CommitInfo {
	c.mu.Lock()
	e, ok := c.m[r.Path]
	c.mu.Unlock()
	if ok && e.base == base && e.tip == tip {
		return e.log
	}
	res := c.reads.Do(r.Path+"\x00"+base+"\x00"+tip, func() activityLogRead {
		c.mu.Lock()
		e, ok := c.m[r.Path]
		c.mu.Unlock()
		if ok && e.base == base && e.tip == tip {
			return activityLogRead{log: e.log} // stored by a read that just ended
		}
		read := c.read
		if read == nil {
			read = workspace.ActivityLog
		}
		log, err := read(r)
		if err == nil {
			c.mu.Lock()
			if c.m == nil {
				c.m = map[string]activityLogEntry{}
			}
			c.m[r.Path] = activityLogEntry{base: base, tip: tip, log: log}
			c.mu.Unlock()
		}
		return activityLogRead{log: log, err: err}
	})
	return res.log
}

// projectActivity serves the app's Activity tab: per workspace the time
// its sessions spent in each status and its commits, so the client does
// not read every session's events.
func (d *Daemon) projectActivity(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.ProjectActivityParams
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	if _, err := d.store.Project(q.Project); err != nil {
		return nil, noProject(q.Project)
	}
	to := time.Now()
	if q.To > 0 {
		to = time.UnixMilli(q.To)
	}
	from := to.Add(-24 * time.Hour)
	if q.From > 0 {
		from = time.UnixMilli(q.From)
	}
	switch {
	case !from.Before(to):
		return nil, &api.Error{Code: acp.CodeInvalidParams, Message: "from must be before to"}
	case to.Sub(from) > maxActivityWindow:
		return nil, &api.Error{Code: acp.CodeInvalidParams, Message: "the window is longer than 31 days"}
	}
	spans, err := d.store.StateSpans(q.Project, from.UnixMilli(), to.UnixMilli())
	if err != nil {
		return nil, err
	}
	active, err := d.store.Workspaces(q.Project)
	if err != nil {
		return nil, err
	}
	res := api.ProjectActivityResult{Project: q.Project, From: from.UnixMilli(), To: to.UnixMilli(), Lanes: []api.ActivityLane{}}
	seen := map[string]bool{}
	lane := func(w store.Workspace) {
		seen[w.ID] = true
		l := api.ActivityLane{Workspace: w.Ref(), WorkspaceID: w.ID, Archived: w.ArchivedAt != 0, Spans: spans[w.ID]}
		if l.Spans == nil {
			l.Spans = []store.StateSpan{}
		}
		if !l.Archived {
			for _, r := range w.Repos {
				if ctx.Err() != nil {
					break
				}
				l.Commits = append(l.Commits, d.activityCommits(r, from, to)...)
			}
			sort.Slice(l.Commits, func(i, j int) bool { return l.Commits[i].Time > l.Commits[j].Time })
		}
		if len(l.Spans) > 0 || len(l.Commits) > 0 || !l.Archived {
			res.Lanes = append(res.Lanes, l)
		}
	}
	for _, w := range active {
		lane(w)
	}
	for id := range spans {
		if seen[id] {
			continue
		}
		if w, err := d.store.Workspace(id); err == nil { // archived since
			lane(w)
		}
	}
	sort.SliceStable(res.Lanes, func(i, j int) bool { return res.Lanes[i].Workspace < res.Lanes[j].Workspace })
	return res, ctx.Err()
}
