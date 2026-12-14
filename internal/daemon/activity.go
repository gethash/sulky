package daemon

import (
	"context"
	"encoding/json"
	"sort"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// maxActivityWindow bounds project.activity: the status history is read
// whole for the window, commits per repo.
const maxActivityWindow = 31 * 24 * time.Hour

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
				l.Commits = append(l.Commits, workspace.Commits(r, from, to)...)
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
