package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/forge"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/testhook"
	"github.com/gethash/sulky/internal/workspace"
)

// openPRs pushes every worktree repo with commits and opens (or finds) one
// pull request per repo; several PRs of a workspace link each other.
func (d *Daemon) openPRs(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.WorkspacePRParams
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	w, err := d.gitWS(q.Workspace)
	if err != nil {
		return nil, err
	}
	return d.openPRsOf(ctx, w, q)
}

// openPRsOf opens the pull requests of a worktree workspace; an agent's
// proposal fills a missing title and body (and the draft flag) and ends
// once the pull requests are open.
func (d *Daemon) openPRsOf(ctx context.Context, w store.Workspace, q api.WorkspacePRParams) (api.WorkspacePRResult, error) {
	proposal, perr := d.store.PRProposal(w.ID)
	if perr == nil && q.Title == "" && q.Body == "" {
		q.Title, q.Body, q.Draft = proposal.Title, proposal.Body, q.Draft || proposal.Draft
	}
	res, err := d.makePRs(ctx, w, q)
	if perr == nil {
		switch {
		case err == nil:
			if gone, _ := d.store.DeletePRProposal(w.ID); gone {
				d.bus.Publish(bus.Event{Type: bus.InboxChanged})
			}
		default:
			// A rejected push stays on the proposal's inbox entry, so every
			// client shows why and can send it back to the agent; any other
			// failure is the result line's alone, and Open is its retry.
			var ae *api.Error
			if errors.As(err, &ae) && ae.Msg != nil && ae.Msg.ID == msg.PushRejected {
				if ok, _ := d.store.SetPRProposalFailure(w.ID, ae.Message, ae.Msg); ok {
					d.bus.Publish(bus.Event{Type: bus.InboxChanged})
				}
			}
		}
	}
	return res, err
}

// makePRs pushes and opens the pull requests of w. One open per workspace
// runs at a time: another call (the person's, the agent's in auto mode)
// while it runs is refused at once, since both would push and race to
// create the same pull request.
func (d *Daemon) makePRs(ctx context.Context, w store.Workspace, q api.WorkspacePRParams) (api.WorkspacePRResult, error) {
	res := api.WorkspacePRResult{}
	if _, busy := d.prBusy.LoadOrStore(w.ID, struct{}{}); busy {
		return res, &api.Error{Code: api.CodeApp, Message: "a pull request is already being opened in " + w.Ref(), Msg: msg.New(msg.PRInProgress, "workspace", w.Ref())}
	}
	defer d.prBusy.Delete(w.ID)
	type made struct {
		f      forge.Forge
		repo   forge.Repo
		pr     *forge.PR
		body   string
		create bool
	}
	var all []made
	// A folder worked in directly needs a branch of its own: a pull
	// request from the default branch into itself is refused, before
	// anything is pushed, and so is one whose default branch is unknown.
	if err := firstUnknown(w, d.liveDefaults(ctx, &w)); err != nil {
		return res, err
	}
	if r, bad := onDefaultBranch(w); bad {
		return res, defaultBranchRefusal(r)
	}
	for _, r := range w.Repos {
		if r.HasGit() && r.Branch == r.Base {
			return res, defaultBranchRefusal(r)
		}
	}
	for _, r := range w.Repos {
		if !r.HasGit() {
			continue
		}
		item := api.RepoPR{Repo: r.RepoID, Forge: forgeKind(d.forgeAccounts(), d.remoteHost(r))}
		n, err := workspace.Ahead(r)
		if err != nil || n == 0 {
			item.Skipped = "no commits on " + r.Branch + " (commit first: sulky ws commit)"
			item.SkippedMessage = msg.New(msg.NoCommits, "repo", r.RepoID, "branch", r.Branch)
			res.PRs = append(res.PRs, item)
			continue
		}
		acct, repo, err := d.forgeFor(r)
		if err != nil {
			return res, err
		}
		if _, _, err := acct.token(); err != nil { // fail before pushing anything
			return res, acct.noToken(err)
		}
		f := acct.f
		if err := workspace.Push(r); err != nil {
			return res, pushError(r, err)
		}
		d.kickGit(w.ID) // the push moves origin/<branch>: the check re-reads it at once
		cctx, cancel := context.WithTimeout(ctx, forgeCallTimeout)
		pr, err := f.FindPR(cctx, repo, r.Branch, r.Base)
		body := q.Body
		created := false
		if err == nil && pr == nil {
			subjects := workspace.CommitSubjects(r)
			title := q.Title
			if title == "" {
				title = w.Name
				if len(subjects) == 1 {
					title = subjects[0]
				}
			}
			if body == "" {
				body = prBody(w, subjects)
			}
			pr, err = f.CreatePR(cctx, repo, forge.NewPR{Title: title, Body: body, Head: r.Branch, Base: r.Base, Draft: q.Draft})
			created = true
		}
		cancel()
		if err != nil {
			return res, fmt.Errorf("%s: %w", r.RepoID, err)
		}
		if err := d.store.SetRepoPR(w.ID, r.RepoID, r.Branch, pr.Number, pr.URL, pr.State); err != nil {
			d.log.Error("set repo PR", "workspace", w.Ref(), "repo", r.RepoID, "branch", r.Branch, "err", err)
		}
		item.Number, item.URL, item.State, item.Created, item.Forge = pr.Number, pr.URL, pr.State, created, acct.kind
		res.PRs = append(res.PRs, item)
		all = append(all, made{f, repo, pr, body, created})
	}
	// Link the pull requests of a multi-repo workspace with each other.
	if len(all) > 1 {
		for i, m := range all {
			if !m.create {
				continue
			}
			var related []string
			for j, o := range all {
				if i != j {
					related = append(related, "- "+o.f.Ref(o.repo, o.pr.Number))
				}
			}
			body := m.body + "\n\nRelated pull requests of this workspace:\n" + strings.Join(related, "\n")
			cctx, cancel := context.WithTimeout(ctx, forgeCallTimeout)
			if err := m.f.UpdateBody(cctx, m.repo, m.pr.Number, body); err != nil {
				d.log.Warn("link pull requests", "pr", m.pr.URL, "err", err)
			}
			cancel()
		}
	}
	d.publishWS(w)
	d.kickPRs()
	return res, nil
}

// proposePR is sulky's MCP tool pull_request: the agent of a session
// proposes a pull request for its workspace. It needs commits to propose;
// the project decides whether the person opens it (the default) or sulky
// does at once.
func (d *Daemon) proposePR(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.WorkspaceProposePRParams
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	s, err := d.resolveSession(api.Target{Session: q.Session})
	if err != nil {
		return nil, err
	}
	w, err := d.store.Workspace(s.WorkspaceID)
	if err != nil {
		return nil, err
	}
	if !w.HasGit() {
		return nil, invalid("%s has no git repo: there is no pull request to propose", w.Ref())
	}
	if strings.TrimSpace(q.Title) == "" {
		return nil, invalid("a pull request needs a title")
	}
	liveBranches(&w)
	if err := firstUnknown(w, d.liveDefaults(ctx, &w)); err != nil {
		return nil, err
	}
	if r, bad := onDefaultBranch(w); bad {
		return nil, defaultBranchRefusal(r)
	}
	commits := 0
	for _, r := range w.Repos {
		if n, err := workspace.Ahead(r); err == nil && r.HasGit() {
			commits += n
		}
	}
	if commits == 0 {
		return nil, invalid("no commits on the workspace's branches yet: commit first (sulky's commit tool)")
	}
	proj, err := d.project(w)
	if err != nil {
		return nil, err
	}
	res := api.WorkspaceProposePRResult{Workspace: w.Ref()}
	if proj.AgentPRs == config.AgentPRsOpen {
		prs, err := d.makePRs(ctx, w, api.WorkspacePRParams{Workspace: w.Ref(), Title: q.Title, Body: q.Body, Draft: q.Draft})
		res.Opened, res.PRs = err == nil, prs.PRs
		return res, err
	}
	if err := d.store.SetPRProposal(store.PRProposal{WorkspaceID: w.ID, SessionID: s.ID, Title: strings.TrimSpace(q.Title), Body: q.Body, Draft: q.Draft}); err != nil {
		return nil, err
	}
	d.bus.Publish(bus.Event{Type: bus.InboxChanged, ProjectID: w.ProjectID, WorkspaceID: w.ID})
	return res, nil
}

func prBody(w store.Workspace, subjects []string) string {
	var b strings.Builder
	if len(subjects) > 0 {
		b.WriteString("Commits:\n")
		for _, s := range subjects {
			b.WriteString("- " + s + "\n")
		}
	}
	return strings.TrimSpace(b.String())
}

// prKey keys a pull request in Daemon.prHeads.
func prKey(wsID string, r store.WorkspaceRepo) string {
	return fmt.Sprintf("%s/%s#%d", wsID, r.RepoID, r.PRNumber)
}

// prSeenTTL is how long the pull request poll's answer about a pull
// request is trusted: the auto-archive sweep runs right after the poll,
// and a pull request the poll saw open or closed moments ago is not
// merged, so the sweep does not ask the forge again.
// An answer older than this is asked again; merged is final and cached
// in mergedCache.
const prSeenTTL = 30 * time.Second

// prSeenEntry is what the pull request poll last saw for a pull request.
type prSeenEntry struct {
	state string
	at    time.Time
}

// prSeenFresh reports the state the pull request poll last saw for key,
// when it saw it within prSeenTTL.
func (d *Daemon) prSeenFresh(key string) (string, bool) {
	v, ok := d.prSeen.Load(key)
	if !ok {
		return "", false
	}
	e := v.(prSeenEntry)
	if time.Since(e.at) >= prSeenTTL {
		return "", false
	}
	return e.state, true
}

// prCheckInterval is how often the daemon asks the forge about open pull
// requests: their state, checks and whether they can be merged.
const prCheckInterval = 2 * time.Minute

// prLoop keeps the facts of open pull requests current for the inbox
// (ready to merge), snoozes until checks finish and the digest (merged).
// Without a forge token it does nothing.
func (d *Daemon) prLoop(ctx context.Context) {
	interval := prCheckInterval
	if v := testhook.Duration("SULKY_TEST_PR_CHECK"); v > 0 {
		interval = v // tests: a fake forge answers at once
	}
	for {
		d.checkPRs(ctx)
		d.kickSweep() // the pass may have seen a merge; an age may have run out
		timer := time.NewTimer(interval)
		for due := false; !due; {
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
				due = true
			case <-d.prKick:
				due = true
			case <-d.compareKick:
				// A comparison was wanted: answer it now, the pull request
				// pass is not due.
				if wss, err := d.store.Workspaces(""); err == nil {
					d.checkCompares(ctx, wss)
				}
			}
		}
		timer.Stop()
	}
}

func (d *Daemon) kickPRs() {
	select {
	case d.prKick <- struct{}{}:
	default:
	}
}

func (d *Daemon) checkPRs(ctx context.Context) {
	wss, err := d.store.Workspaces("")
	if err != nil {
		return
	}
	d.checkOriginTips(ctx, wss)
	defer d.checkCompares(ctx, wss)
	for _, w := range wss {
		changed := false
		for _, r := range w.Repos {
			if (r.PRNumber == 0 || !r.IsWorktree) && d.adoptPR(ctx, w, &r) {
				changed = true
			}
			if r.PRNumber == 0 || r.PRState != "open" {
				d.setPRHead(w.ID, r, "")
				continue
			}
			acct, repo, err := d.forgeFor(r)
			if err != nil {
				continue
			}
			if _, _, err := acct.token(); err != nil {
				continue
			}
			f := acct.f
			cctx, cancel := context.WithTimeout(ctx, forgeCallTimeout)
			pr, err := f.GetPR(cctx, repo, r.PRNumber)
			checks := ""
			if err == nil && pr.State == "open" && pr.HeadSHA != "" {
				// A token that may read pull requests but not checks (a
				// fine-grained GitHub token without Checks and Commit
				// statuses in a private repo) still keeps the state current;
				// the checks stay unknown, so the pull request is not ready.
				var cerr error
				if checks, cerr = f.Checks(cctx, repo, pr.HeadSHA); cerr != nil {
					d.log.Debug("pull request checks", "workspace", w.Ref(), "repo", r.RepoID, "err", cerr)
					checks = ""
				}
			}
			cancel()
			if err != nil {
				d.log.Debug("pull request facts", "workspace", w.Ref(), "repo", r.RepoID, "err", err)
				continue
			}
			d.forgeRead(acct)
			// The sweep runs right after this pass: remember what the
			// forge said, so mergedHeads does not ask the same question
			// again for a pull request seen moments ago.
			d.prSeen.Store(prKey(w.ID, r), prSeenEntry{state: pr.State, at: time.Now()})
			if pr.State == "open" {
				d.setPRHead(w.ID, r, pr.HeadSHA)
			} else {
				d.setPRHead(w.ID, r, "")
			}
			if pr.State != r.PRState {
				if ok, err := d.store.UpdatePRState(w.ID, r.RepoID, r.PRNumber, pr.State); err == nil && ok {
					changed = true
				}
			}
			if pr.State == "merged" && pr.HeadSHA != "" {
				// Merged is final: the git check may count the head as
				// landed from now on (no forge call of its own).
				d.mergedCache.Store(prKey(w.ID, r), pr.HeadSHA)
				d.kickGit(w.ID)
			}
			if pr.State == "open" {
				if ok, err := d.store.SetPRChecks(w.ID, r.RepoID, r.PRNumber, checks, pr.Mergeable); err == nil && ok {
					changed = true
				}
			}
		}
		if changed {
			d.bus.Publish(bus.Event{Type: bus.WorkspaceChanged, ProjectID: w.ProjectID, WorkspaceID: w.ID, Data: map[string]string{"pr": w.Ref()}})
		}
	}
}

// setPRHead records the head commit the forge reports for a workspace
// repo's open pull request ("" forgets it) and asks for a git check where
// it changed, since BranchMoved follows from it.
func (d *Daemon) setPRHead(wsID string, r store.WorkspaceRepo, sha string) {
	key := prKey(wsID, r)
	var old any
	var had bool
	if sha == "" {
		old, had = d.prHeads.LoadAndDelete(key)
	} else {
		old, had = d.prHeads.Swap(key, sha)
	}
	if (had && old.(string) != sha) || (!had && sha != "") {
		d.kickGit(wsID)
	}
}

// checkOriginTips asks each forge for the tip of every base branch the
// workspaces' repos have (one call per forge repository and base, however
// many workspaces share them) and keeps the answers in d.originTips. A
// repo without a forge token is not asked, silently; a branch that cannot
// be read keeps its last answer; entries of workspaces or repos no longer
// asked about are dropped. Where an answer changed, the workspace gets a
// git check, which compares it with the local origin/<base>.
func (d *Daemon) checkOriginTips(ctx context.Context, wss []store.Workspace) {
	type pair struct{ forge, repo, base string }
	type answer struct {
		sha string
		ok  bool
	}
	asked := map[pair]answer{}
	hasToken := map[string]bool{}
	accts := d.forgeAccounts()
	seen := map[string]bool{}
	for _, w := range wss {
		if w.State != store.WSReady && w.State != store.WSError {
			continue
		}
		for _, r := range w.Repos {
			if !r.HasGit() || r.Base == "" {
				continue
			}
			repo, ok := d.remoteRepo(r)
			if !ok {
				continue
			}
			i := slices.IndexFunc(accts, func(a forgeAccount) bool { return a.f.Handles(repo.Host) })
			if i < 0 {
				continue
			}
			acct := accts[i]
			tok, known := hasToken[acct.keychainAccount()]
			if !known {
				_, _, err := acct.token()
				tok = err == nil
				hasToken[acct.keychainAccount()] = tok
			}
			if !tok {
				continue
			}
			key := w.ID + "/" + r.RepoID
			seen[key] = true
			p := pair{acct.keychainAccount(), repo.String() + "@" + repo.Host, r.Base}
			a, done := asked[p]
			if !done {
				cctx, cancel := context.WithTimeout(ctx, forgeCallTimeout)
				sha, err := acct.f.BranchHead(cctx, repo, r.Base)
				cancel()
				if err != nil {
					d.log.Debug("branch head", "repo", repo.String(), "branch", r.Base, "err", err)
				}
				a = answer{sha, err == nil && sha != ""}
				asked[p] = a
				if err == nil {
					d.forgeRead(acct)
				}
			}
			if !a.ok {
				continue // keeps the last answer, if any
			}
			now := originTip{workspace: w.ID, base: r.Base, sha: a.sha}
			if old, had := d.originTips.Swap(key, now); !had || old.(originTip) != now {
				d.kickGit(w.ID)
			}
		}
	}
	d.originTips.Range(func(k, v any) bool {
		if !seen[k.(string)] {
			d.originTips.Delete(k)
			d.kickGit(v.(originTip).workspace)
		}
		return true
	})
}

// adoptPR looks for an open pull request of a pushed worktree branch that
// sulky did not open (an agent ran gh or glab, a person used the browser)
// and records it, so its checks, readiness, merge and the branch's landing
// count like those of sulky's own. It reports whether it found one.
//
// A main or direct workspace works on the branch its folder has checked
// out now: its pull request is the one of that branch (into the default
// branch from refs/remotes/origin/HEAD; without it none is looked for),
// asked for whenever the branch has none recorded yet.
func (d *Daemon) adoptPR(ctx context.Context, w store.Workspace, r *store.WorkspaceRepo) bool {
	if !r.IsWorktree {
		if !r.IsGit || w.State == store.WSArchived {
			return false
		}
		live := *r
		live.Branch = workspace.CurrentBranch(r.Path)
		live.Base = workspace.OriginHead(r.Path)
		if live.Branch == "" || live.Base == "" || live.Branch == live.Base || (r.PRNumber != 0 && r.PRBranch == live.Branch) {
			return false
		}
		r.Branch, r.Base = live.Branch, live.Base
	}
	if !workspace.Pushed(*r) {
		return false
	}
	acct, repo, err := d.forgeFor(*r)
	if err != nil {
		return false
	}
	if _, _, err := acct.token(); err != nil {
		return false
	}
	cctx, cancel := context.WithTimeout(ctx, forgeCallTimeout)
	pr, err := acct.f.FindPR(cctx, repo, r.Branch, r.Base)
	cancel()
	if err != nil || pr == nil {
		return false
	}
	if err := d.store.SetRepoPR(w.ID, r.RepoID, r.Branch, pr.Number, pr.URL, pr.State); err != nil {
		return false
	}
	d.log.Info("adopted pull request", "workspace", w.Ref(), "repo", r.RepoID, "pr", pr.URL)
	r.PRNumber, r.PRState = pr.Number, pr.State
	return true
}
