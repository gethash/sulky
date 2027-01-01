package daemon

import (
	"context"
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/forge"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/supervisor"
	"github.com/gethash/sulky/internal/workspace"
)

// conflictSnapshot returns the published map itself, not a copy: it is
// never edited in place (see Daemon.conflicts).
func (d *Daemon) conflictSnapshot() (int64, map[string][]workspace.Conflict) {
	d.conflictMu.Lock()
	defer d.conflictMu.Unlock()
	return d.conflictAt, d.conflicts
}

// withGit adds the last git check's facts and each repo's forge to w's
// repos and returns the revision of those facts. branches lives for one
// request so direct workspaces sharing a checkout read its HEAD once.
func (d *Daemon) withGit(w *store.Workspace, branches map[string]string) int64 {
	d.conflictMu.Lock()
	facts := d.gitFacts[w.ID]
	revision := d.gitRevisions[w.ID]
	d.conflictMu.Unlock()
	var accts []forgeAccount
	for i := range w.Repos {
		r := &w.Repos[i]
		if f, ok := facts[r.RepoID]; ok {
			r.Ahead, r.Behind, r.BehindOrigin = f.Ahead, f.Behind, f.BehindOrigin
			r.OriginMoved, r.BranchMoved = f.OriginMoved, f.BranchMoved
			r.OriginNew, r.BranchNew = f.OriginNew, f.BranchNew
			r.Added, r.Deleted, r.Changed = f.Added, f.Deleted, f.Changed
			// Landing as the git check saw it, without the forge
			// (workspace.list {landed} asks it and overrides this).
			r.Landed, r.LandedBy, r.OwnCommits = f.Landed, f.LandedBy, f.OwnCommits
		}
		if w.State == store.WSArchived { // its worktree is gone
			continue
		}
		if !r.IsWorktree && r.IsGit {
			branch, ok := branches[r.Path]
			if !ok {
				branch = workspace.CurrentBranch(r.Path)
				branches[r.Path] = branch
			}
			r.Branch = branch
			if r.PRNumber != 0 && r.PRBranch != r.Branch {
				// The folder moved to another branch: its pull request is
				// not this branch's (the record stays for when it is back).
				r.PRNumber, r.PRURL, r.PRState, r.PRChecks, r.PRMergeable, r.PRSince, r.PRBranch = 0, "", "", "", nil, 0, ""
			}
		}
		if accts == nil {
			accts = d.forgeAccounts()
		}
		e := d.remote(*r)
		r.ForgeHost, r.HasOrigin = e.repo.Host, e.has
		r.Forge = forgeKind(accts, r.ForgeHost)
	}
	return revision
}

// workspaceConflicts is workspace.conflicts: the git check's last
// conflict snapshot, taken now when there is none yet.
func (d *Daemon) workspaceConflicts(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	at, cs := d.conflictSnapshot()
	if at == 0 {
		d.checkGit(nil)
		at, cs = d.conflictSnapshot()
	}
	return api.ConflictsResult{CheckedAt: at, Conflicts: cs}, nil
}

// gitDiffWorkers bounds how many workspaces one git check diffs at once:
// each diff runs several git processes, and four keep a pass quick
// without flooding the machine.
const gitDiffWorkers = 4

// checkGit diffs ready workspaces: their facts (ahead, behind, change size)
// for the API, and overlapping changes between workspaces of a project.
// only names the workspaces to diff again (nil: all); the others keep
// their last diff. A workspace whose facts changed gets a
// workspace.changed event, changed conflicts a workspace.conflicts.
// Checks run one at a time (gitCheckMu), so an older one never overwrites
// a newer; within one pass the fresh workspaces' diffs run at the same
// time, bounded by gitDiffWorkers.
func (d *Daemon) checkGit(only map[string]bool) {
	d.gitCheckMu.Lock()
	defer d.gitCheckMu.Unlock()
	wss, err := d.store.Workspaces("")
	if err != nil {
		return
	}
	cfg := d.config()
	d.conflictMu.Lock()
	prev := maps.Clone(d.gitFacts) // a copy: purgeArchive deletes from d.gitFacts under this lock, and prev is read after it is released
	d.conflictMu.Unlock()
	byProject := map[string][]store.Workspace{}
	var fresh []store.Workspace
	for _, w := range wss {
		if w.State != store.WSReady && w.State != store.WSError {
			continue
		}
		byProject[w.ProjectID] = append(byProject[w.ProjectID], w)
		if _, ok := d.gitDiffs[w.ID]; !ok || only == nil || only[w.ID] {
			fresh = append(fresh, w)
		}
	}
	// Each diff goes to its own slot of results, so no two goroutines
	// write the same map key; git reads of one workspace never wait on
	// another's.
	results := make([][]workspace.RepoDiff, len(fresh))
	var wg sync.WaitGroup
	sem := make(chan struct{}, gitDiffWorkers)
	for i, w := range fresh {
		wg.Add(1)
		go func(i int, w store.Workspace) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[i] = workspace.Diff(w, workspace.DiffOptions{CopyFiles: cfg.Project[w.ProjectID].CopyFiles, NoStat: true})
		}(i, w)
	}
	wg.Wait()
	diffs := map[string][]workspace.RepoDiff{}
	facts := map[string]map[string]store.WorkspaceRepo{}
	freshAt := map[string]int{}
	for i, w := range fresh {
		freshAt[w.ID] = i
	}
	for _, w := range wss {
		if w.State != store.WSReady && w.State != store.WSError {
			continue
		}
		var fresh bool
		if i, ok := freshAt[w.ID]; ok {
			diffs[w.ID] = results[i]
			d.dropFileIndex(w.ID) // its file search lists afresh
			fresh = true
		} else {
			diffs[w.ID] = d.gitDiffs[w.ID]
		}
		facts[w.ID] = repoFacts(diffs[w.ID])
		d.movedFacts(w, diffs[w.ID], facts[w.ID])
		d.landedFacts(w, facts[w.ID], prev[w.ID], fresh)
	}
	d.gitDiffs = diffs
	var candidates []store.Workspace
	for _, list := range byProject {
		if len(list) >= 2 {
			candidates = append(candidates, list...)
		}
	}
	byID := workspace.Conflicts(candidates, diffs)
	workspace.ConflictLines(candidates, diffs, byID)
	out := map[string][]workspace.Conflict{}
	for _, w := range candidates {
		if cs := byID[w.ID]; len(cs) > 0 {
			out[w.Ref()] = cs
		}
	}
	d.conflictMu.Lock()
	changed := !reflect.DeepEqual(out, d.conflicts)
	old := d.gitFacts
	d.conflicts, d.gitFacts, d.conflictAt = out, facts, time.Now().UnixMilli()
	d.gitRevision++
	if d.gitRevisions == nil {
		d.gitRevisions = make(map[string]int64)
	}
	// A patch can change while its file list and line counts stay the same.
	for _, w := range fresh {
		d.gitRevisions[w.ID] = d.gitRevision
	}
	d.conflictMu.Unlock()
	if changed {
		d.bus.Publish(bus.Event{Type: bus.ConflictsChanged, Data: out})
	}
	landed := false
	notified := changed
	for _, w := range wss {
		if f, ok := facts[w.ID]; ok && !reflect.DeepEqual(f, old[w.ID]) {
			landed = landed || newlyLanded(f, old[w.ID])
			d.bus.Publish(bus.Event{Type: bus.WorkspaceChanged, ProjectID: w.ProjectID, WorkspaceID: w.ID, Data: map[string]any{"git": w.Ref()}})
			notified = true
		}
	}
	if !notified && len(fresh) > 0 {
		d.bus.Publish(bus.Event{Type: bus.WorkspaceGitChecked})
	}
	if landed {
		d.kickSweep()
	}
}

// newlyLanded reports whether a repo's branch landed since old.
func newlyLanded(facts, old map[string]store.WorkspaceRepo) bool {
	for id, f := range facts {
		if f.Landed && !old[id].Landed {
			return true
		}
	}
	return false
}

// originTip is what the forge says a workspace's base branch points to,
// as the last forge pass read it.
type originTip struct {
	workspace string
	base      string
	sha       string
}

// movedFacts sets OriginMoved and BranchMoved in a workspace's facts by
// comparing what the forge last said (Daemon.originTips, Daemon.prHeads;
// filled by checkPRs, no git network call) with the commits the diff
// resolved locally. A forge commit the repository does not have counts as
// new. Behind each flag it also wants a commit count (OriginNew,
// BranchNew, see wantCompare).
func (d *Daemon) movedFacts(w store.Workspace, diffs []workspace.RepoDiff, facts map[string]store.WorkspaceRepo) {
	for _, rd := range diffs {
		f, ok := facts[rd.Repo]
		if !ok {
			continue
		}
		var wr store.WorkspaceRepo // the workspace's repo, for its remote
		for _, r := range w.Repos {
			if r.RepoID == rd.Repo {
				wr = r
			}
		}
		originTo, branchTo := "", ""
		if v, ok := d.originTips.Load(w.ID + "/" + rd.Repo); ok {
			t := v.(originTip)
			f.OriginMoved = t.base == rd.Base && t.sha != "" && rd.OriginTip != "" && t.sha != rd.OriginTip &&
				!workspace.IsAncestor(rd.Path, t.sha, rd.OriginTip)
			originTo = t.sha
		}
		if wr.IsWorktree && wr.PRNumber != 0 && rd.BranchTip != "" {
			if v, ok := d.prHeads.Load(prKey(w.ID, wr)); ok {
				f.BranchMoved = !workspace.IsAncestor(rd.Path, v.(string), rd.BranchTip)
				branchTo = v.(string)
			}
		}
		// The local side of a count is a ref the forge has too: where the
		// remote-tracking branches were at the last fetch or push, never
		// the local branch.
		f.OriginNew = d.wantCompare(w.ID, wr, "origin", rd.OriginTip, originTo, f.OriginMoved)
		f.BranchNew = d.wantCompare(w.ID, wr, "branch", rd.UpstreamTip, branchTo, f.BranchMoved)
		facts[rd.Repo] = f
	}
}

// compareKey names one comparison the forge is asked for: the commits of
// to that from does not have, in one repository of one account.
type compareKey struct {
	acct     string // forgeAccount.keychainAccount
	repo     forge.Repo
	from, to string
}

// compareWant is a comparison a workspace's git check needs.
type compareWant struct {
	key       compareKey
	workspace string
}

// wantCompare says what a hint's commit count is: the answer to from..to
// when the forge gave it, else 0 and, for a comparison not wanted before,
// a request for checkCompares. With on false, or without both commits or
// a forge, or when the two are the same commit (nothing is new), the workspace's want of that kind (origin or branch) is
// dropped. It never waits for the forge.
func (d *Daemon) wantCompare(wsID string, r store.WorkspaceRepo, kind, from, to string, on bool) int {
	wk := wsID + "/" + r.RepoID + "/" + kind
	if !on || from == "" || to == "" || from == to {
		d.compareWant.Delete(wk)
		return 0
	}
	acct, repo, ok := d.forgeOf(r)
	if !ok {
		d.compareWant.Delete(wk)
		return 0
	}
	k := compareKey{acct.keychainAccount(), repo, from, to}
	old, had := d.compareWant.Swap(wk, compareWant{k, wsID})
	if n, ok := d.compareCounts.Load(k); ok {
		return n.(int)
	}
	if !had || old.(compareWant).key != k {
		select {
		case d.compareKick <- struct{}{}:
		default:
		}
	}
	return 0
}

// compareFailTTL is how long a failed comparison is left alone: a
// compare answer can exceed the body cap after a big move of the base
// branch, and asking it again every pass downloads the same megabytes
// each time. The key holds both commits, so a moved branch asks anew.
const compareFailTTL = 10 * time.Minute // not for a 404, see checkCompares

// checkCompares asks the forge each comparison the git checks want and
// have no answer for (one call per distinct comparison, however many
// workspaces share it), only for an account with a token and silently
// otherwise. A failed one is asked again only after compareFailTTL; counts
// nobody wants any more are dropped, and so are wants of workspaces that are
// gone. The workspaces whose count arrived get a git check, which puts it
// into their facts.
func (d *Daemon) checkCompares(ctx context.Context, wss []store.Workspace) {
	live := map[string]bool{}
	for _, w := range wss {
		if w.State == store.WSReady || w.State == store.WSError {
			live[w.ID] = true
		}
	}
	want := map[compareKey][]string{}
	d.compareWant.Range(func(k, v any) bool {
		cw := v.(compareWant)
		if !live[cw.workspace] {
			d.compareWant.Delete(k)
			return true
		}
		want[cw.key] = append(want[cw.key], cw.workspace)
		return true
	})
	d.compareCounts.Range(func(k, _ any) bool {
		if _, ok := want[k.(compareKey)]; !ok {
			d.compareCounts.Delete(k)
		}
		return true
	})
	d.compareFailed.Range(func(k, at any) bool {
		if _, ok := want[k.(compareKey)]; !ok || time.Since(at.(time.Time)) >= compareFailTTL {
			d.compareFailed.Delete(k)
		}
		return true
	})
	var accts []forgeAccount
	for k, workspaces := range want {
		if _, ok := d.compareCounts.Load(k); ok {
			continue
		}
		if _, failed := d.compareFailed.Load(k); failed {
			continue
		}
		if accts == nil {
			accts = d.forgeAccounts()
		}
		i := slices.IndexFunc(accts, func(a forgeAccount) bool { return a.keychainAccount() == k.acct })
		if i < 0 {
			continue
		}
		if _, _, err := accts[i].token(); err != nil {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, forgeCallTimeout)
		n, err := accts[i].f.Compare(cctx, k.repo, k.from, k.to)
		cancel()
		if err != nil {
			d.log.Debug("compare", "repo", k.repo.String(), "from", k.from, "to", k.to, "err", err)
			// A 404 is a forge that does not know the commits yet, a cheap
			// answer the next pass may get a count for; anything else (an
			// oversized body, a timeout) would cost the same again.
			if !forge.IsNotFound(err) {
				d.compareFailed.Store(k, time.Now())
			}
			continue
		}
		d.forgeRead(accts[i])
		d.compareCounts.Store(k, n)
		for _, id := range workspaces {
			d.kickGit(id)
		}
	}
}

// landedFacts adds to a worktree's facts what git alone says about
// landing: the branch tip in base or origin/<base> (or in the head of a
// merged pull request the daemon already knows, never asked for here) and
// whether the branch had commits of its own. Like withLanded it asks the
// main repo. A workspace not diffed again keeps its last answer.
func (d *Daemon) landedFacts(w store.Workspace, facts, prev map[string]store.WorkspaceRepo, fresh bool) {
	if w.Kind != store.KindWorktree {
		return
	}
	var mainPath map[string]string
	for _, r := range w.Repos {
		f, ok := facts[r.RepoID]
		if !ok || !r.IsWorktree || r.Branch == "" {
			continue
		}
		if !fresh {
			p := prev[r.RepoID]
			f.Landed, f.LandedBy, f.OwnCommits = p.Landed, p.LandedBy, p.OwnCommits
			facts[r.RepoID] = f
			continue
		}
		if mainPath == nil {
			mainPath = map[string]string{}
			if repos, err := d.store.AllRepos(w.ProjectID); err == nil {
				for _, m := range repos {
					mainPath[m.ID] = m.Path
				}
			}
		}
		if mainPath[r.RepoID] == "" {
			continue
		}
		head := ""
		if r.PRNumber != 0 {
			if sha, ok := d.mergedCache.Load(prKey(w.ID, r)); ok {
				head = sha.(string)
			}
		}
		r.Path = mainPath[r.RepoID]
		f.LandedBy = workspace.LandedBy(r, head)
		f.Landed = f.LandedBy != ""
		f.OwnCommits = workspace.HasOwnCommits(r)
		facts[r.RepoID] = f
	}
}

// repoFacts sums a workspace's diff per repo; copy_files do not count as
// work (a commit never takes them).
func repoFacts(diffs []workspace.RepoDiff) map[string]store.WorkspaceRepo {
	out := map[string]store.WorkspaceRepo{}
	for _, d := range diffs {
		f := store.WorkspaceRepo{Ahead: d.Ahead, Behind: d.Behind, BehindOrigin: d.BehindOrigin}
		for _, s := range d.Numstat {
			if slices.Contains(d.CopyFiles, s.Path) {
				continue
			}
			f.Added += s.Added
			f.Deleted += s.Deleted
			f.Changed++
		}
		out[d.Repo] = f
	}
	return out
}

// kickGit asks the git loop to diff workspace wsID again now; kicks while
// one is pending fold into it.
func (d *Daemon) kickGit(wsID string) {
	d.gitKickMu.Lock()
	if d.gitPending == nil {
		d.gitPending = map[string]bool{}
	}
	d.gitPending[wsID] = true
	d.gitKickMu.Unlock()
	select {
	case d.gitKick <- struct{}{}:
	default:
	}
}

// turnEnded: states a session reaches when its turn is over (its changes
// are complete), as opposed to running, starting and needs_approval.
var turnEnded = map[string]bool{attention.AwaitingInput: true, attention.Stopped: true, attention.Error: true, attention.RateLimited: true}

// gitLoop runs the git check for every workspace each [daemon]
// conflict_check, and for one workspace right after a turn ends there, so
// the board is current when the person looks.
func (d *Daemon) gitLoop(ctx context.Context) {
	sub := d.bus.Subscribe("all")
	defer d.bus.Unsubscribe(sub)
	go func() {
		for {
			var ev bus.Event
			select {
			case <-ctx.Done():
				return
			case ev = <-sub.C:
			}
			switch ev.Type {
			case bus.SessionStateChanged:
				if snap, ok := ev.Data.(supervisor.StateSnapshot); ok && turnEnded[snap.State] && ev.WorkspaceID != "" {
					d.kickGit(ev.WorkspaceID)
				}
			case bus.WorkspaceCreated:
				d.kickGit(ev.WorkspaceID)
			}
		}
	}()
	next := time.Now()
	for {
		interval := d.config().Daemon.ConflictCheckInterval()
		if interval > 0 && !time.Now().Before(next) {
			d.checkGit(nil)
			next = time.Now().Add(interval)
		}
		wait := time.Minute // disabled: look at the setting again later
		if interval > 0 {
			wait = time.Until(next)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		case <-d.gitKick:
			d.gitKickMu.Lock()
			only := d.gitPending
			d.gitPending = nil
			d.gitKickMu.Unlock()
			if interval > 0 && len(only) > 0 {
				d.checkGit(only)
			}
		}
	}
}
