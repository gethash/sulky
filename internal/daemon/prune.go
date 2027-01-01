package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/testhook"
	"github.com/gethash/sulky/internal/workspace"
)

// prune finds worktree workspaces whose work has landed (branch merged,
// pull request merged) or that were never used, and archives them when
// apply is set; with stop also those whose agent waits for you, stopping
// it first. With only, it looks at those workspaces alone. Directories
// without workspace are only reported.
func (d *Daemon) prune(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.WorkspacePruneParams
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	olderThan := 14 * 24 * time.Hour
	if q.OlderThan != "" {
		v, err := config.ParseAge(q.OlderThan)
		if err != nil {
			return nil, err
		}
		olderThan = v
	}
	projects := d.config().ProjectOrder()
	if q.Project != "" {
		if _, ok := d.config().Project[q.Project]; !ok {
			return nil, noProject(q.Project)
		}
		projects = []string{q.Project}
	}
	wss, err := d.store.Workspaces(q.Project)
	if err != nil {
		return nil, err
	}
	res := api.WorkspacePruneResult{Applied: q.Apply}
	// A confirmed report binds the apply: a workspace the person did not
	// see is not touched, not even asked about at the forge.
	var candidates []store.Workspace
	for _, w := range wss {
		if w.Kind != store.KindWorktree || w.State == store.WSSettingUp {
			continue
		}
		if len(q.Only) > 0 && !slices.Contains(q.Only, w.Ref()) {
			continue
		}
		candidates = append(candidates, w)
	}
	heads := d.mergedHeadsOf(ctx, candidates, false)
	for _, w := range candidates {
		mergedHeads := heads[w.ID]
		reason := d.pruneReason(w, olderThan, mergedHeads)
		if reason == "" {
			continue
		}
		item := api.PruneItem{Workspace: w.Ref(), Reason: reason}
		if s, err := d.store.LatestSession(w.ID); err == nil && s.EndedAt == 0 {
			// With stop, an agent that waits for you goes with its
			// workspace; one mid-turn is still working on something.
			switch c := sessionCheck(s, q.Stop); {
			case !q.Stop:
				item.Keep = "session active"
			case c.Kind == "session" && s.State == attention.NeedsApproval:
				item.Keep = "approval waits"
			case c.Kind == "session":
				item.Keep = "handed off"
			case c.MidTurn:
				item.Keep = "agent working"
			default:
				item.Stops = true
			}
		}
		if item.Keep == "" {
			if dirty := workspace.Dirty(w, d.config().Project[w.ProjectID].CopyFiles); len(dirty) > 0 {
				item.Keep, item.Stops = "uncommitted changes", false
			} else if r, ok := unlanded(w, mergedHeads); ok {
				item.Keep, item.Stops = "commits not merged in "+r, false
			}
		}
		if q.Apply && item.Keep == "" {
			// The branches hold nothing that isn't elsewhere (checked by
			// unlanded above and again in Archive), so they go too.
			if _, err := d.archive(ctx, w, workspace.ArchiveOptions{DeleteBranch: true, MergedHeads: mergedHeads, Stop: item.Stops}); err != nil {
				item.Error = err.Error()
			} else {
				item.Done = true
			}
		}
		res.Items = append(res.Items, item)
	}
	if q.Apply {
		for _, pid := range projects {
			repos, _ := d.store.Repos(pid)
			for _, r := range repos {
				if r.IsGit {
					_ = workspace.PruneStale(r.Path)
				}
			}
		}
	}
	active, _ := d.store.Workspaces("")
	for _, dir := range d.ws.OrphanDirs(active) {
		if q.Project == "" || filepath.Base(filepath.Dir(dir)) == q.Project {
			res.Orphans = append(res.Orphans, dir)
		}
	}
	return res, nil
}

// unlanded names the first repo whose workspace branch has commits that are
// neither in its base nor in a merged pull request.
func unlanded(w store.Workspace, mergedHeads map[string]string) (string, bool) {
	for _, r := range w.Repos {
		if r.IsWorktree && r.Branch != "" && !workspace.Landed(r, mergedHeads[r.RepoID]) {
			return r.RepoID, true
		}
	}
	return "", false
}

// mergedHeads asks the forge, per git repo with a pull request, for
// the head commit of that pull request if it is merged (also squash
// merges, which git cannot see as ancestry). Only the live state from the
// forge counts for deleting: its head commit is what landed. A merged
// head is cached, as merged is final. With trustPoll, a pull request the
// poll saw open or closed moments ago (prSeen) is not asked again: only
// the auto-archive sweep, which runs right after the poll, passes it.
// What the person asks for (the list, archive, prune) asks live, since a
// pull request merged since the last poll must show at once.
func (d *Daemon) mergedHeads(ctx context.Context, w store.Workspace, trustPoll bool) map[string]string {
	ctx, cancel := context.WithTimeout(ctx, forgeAskDeadline())
	defer cancel()
	heads := map[string]string{}
	for _, r := range w.Repos {
		if !r.HasGit() || r.PRNumber == 0 {
			continue
		}
		key := prKey(w.ID, r)
		if sha, ok := d.mergedCache.Load(key); ok {
			heads[r.RepoID] = sha.(string)
			continue
		}
		// The poll may have seen this pull request moments ago: an open
		// or closed one is not merged, so the sweep does not ask again.
		if trustPoll {
			if state, ok := d.prSeenFresh(key); ok && state != "merged" {
				continue
			}
		}
		if acct, repo, err := d.forgeFor(r); err == nil {
			cctx, cancel := context.WithTimeout(ctx, forgeReadTimeout)
			if pr, err := acct.f.GetPR(cctx, repo, r.PRNumber); err == nil {
				_, _ = d.store.UpdatePRState(w.ID, r.RepoID, r.PRNumber, pr.State)
				if pr.State == "merged" && pr.HeadSHA != "" {
					heads[r.RepoID] = pr.HeadSHA
					d.mergedCache.Store(key, pr.HeadSHA)
				}
			}
			cancel()
		}
	}
	return heads
}

// forgeAskParallel and forgeAskDeadline bound the questions a request
// puts to the forge about merged pull requests: so many at once and this
// long in all, so a hanging forge does not hold workspace.list, prune or
// archive for minutes. A pull request not answered in time counts as not
// merged, never as merged.
const forgeAskParallel = 4

// forgeAskDeadline is the overall time of those questions (20 seconds;
// SULKY_TEST_FORGE_ASK shortens it for tests).
func forgeAskDeadline() time.Duration {
	if v := testhook.Duration("SULKY_TEST_FORGE_ASK"); v > 0 {
		return v
	}
	return 20 * time.Second
}

// mergedHeadsOf is mergedHeads for several workspaces, by workspace id:
// forgeAskParallel at a time and forgeAskDeadline in all. A workspace
// left unasked has no merged heads, so its branches count as not landed.
func (d *Daemon) mergedHeadsOf(ctx context.Context, wss []store.Workspace, trustPoll bool) map[string]map[string]string {
	ctx, cancel := context.WithTimeout(ctx, forgeAskDeadline())
	defer cancel()
	var mu sync.Mutex
	out := map[string]map[string]string{}
	sem := make(chan struct{}, forgeAskParallel)
	var wg sync.WaitGroup
	for _, w := range wss {
		if !hasWorktree(w) {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			heads := d.mergedHeads(ctx, w, trustPoll)
			mu.Lock()
			out[w.ID] = heads
			mu.Unlock()
		}()
	}
	wg.Wait()
	return out
}

// hasWorktree reports whether one of w's repos is a worktree of its own.
func hasWorktree(w store.Workspace) bool {
	return slices.ContainsFunc(w.Repos, func(r store.WorkspaceRepo) bool { return r.IsWorktree })
}

// withLanded fills Landed/LandedBy of the worktree branches of wss: four
// workspaces at a time and 20 seconds in all, so a hanging forge does not
// hold workspace.list for minutes (a branch left unchecked counts as not
// landed). Like archive, it asks the main repo: a broken worktree must
// not change the answer.
func (d *Daemon) withLanded(ctx context.Context, wss []store.Workspace) {
	ctx, cancel := context.WithTimeout(ctx, landedDeadline)
	defer cancel()
	mainPath := map[string]string{}
	for _, w := range wss {
		if repos, err := d.store.AllRepos(w.ProjectID); err == nil {
			for _, r := range repos {
				mainPath[r.ID] = r.Path
			}
		}
	}
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i := range wss {
		if wss[i].Kind != store.KindWorktree {
			continue
		}
		wg.Add(1)
		go func(w *store.Workspace) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			heads := d.mergedHeads(ctx, *w, false)
			for j, r := range w.Repos {
				if !r.IsWorktree || r.Branch == "" || mainPath[r.RepoID] == "" {
					continue
				}
				r.Path = mainPath[r.RepoID]
				by := workspace.LandedBy(r, heads[r.RepoID])
				w.Repos[j].Landed, w.Repos[j].LandedBy = by != "", by
				w.Repos[j].OwnCommits = workspace.HasOwnCommits(r)
			}
		}(&wss[i])
	}
	wg.Wait()
}

// The reasons pruneReason gives for work that landed; the others (never
// committed) are no landing.
const (
	pruneMergedPR     = "pull request merged"
	pruneMergedBranch = "branch merged into base"
)

// pruneReason says why w could go ("" if it stays); heads is, per repo,
// the head commit of its merged pull request (mergedHeads).
func (d *Daemon) pruneReason(w store.Workspace, olderThan time.Duration, heads map[string]string) string {
	var worktrees []store.WorkspaceRepo
	for _, r := range w.Repos {
		if r.IsWorktree {
			worktrees = append(worktrees, r)
		}
	}
	if len(worktrees) == 0 {
		return ""
	}
	if len(heads) == len(worktrees) {
		return pruneMergedPR
	}
	merged, own := 0, 0
	for _, r := range worktrees {
		if workspace.HasOwnCommits(r) {
			own++
			if workspace.Merged(r) {
				merged++
			}
		}
	}
	if own > 0 && merged == own {
		return pruneMergedBranch
	}
	if own == 0 {
		last := w.CreatedAt
		if ss, err := d.store.WorkspaceSessions(w.ID); err == nil {
			for _, s := range ss {
				last = max(last, s.StateSince, s.EndedAt)
			}
		}
		if age := time.Since(time.UnixMilli(last)); age >= olderThan {
			return fmt.Sprintf("never committed, unused for %s", roundAge(age))
		}
	}
	return ""
}

func roundAge(d time.Duration) string {
	if d >= 48*time.Hour {
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
	if d >= time.Hour {
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dm", int(d.Minutes()))
}
