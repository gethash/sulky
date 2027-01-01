package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/flight"
	"github.com/gethash/sulky/internal/forge"
	"github.com/gethash/sulky/internal/harness"
	"github.com/gethash/sulky/internal/keystore"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/supervisor"
	"github.com/gethash/sulky/internal/testhook"
	"github.com/gethash/sulky/internal/workspace"
)

// forgeKeychainAccount is the keychain account of the GitHub token
// (service "sulky", like the harness API keys). A GitLab or Forgejo
// instance has its own: forge:gitlab:<host>, forge:forgejo:<host>.
const forgeKeychainAccount = "forge:github"

// forgeAccount is one forge sulky talks to: GitHub (one API for all its
// hosts) or one GitLab or Forgejo instance. Its token goes only to its API.
type forgeAccount struct {
	kind  string // config.ForgeGitHub, …
	host  string // GitLab, Forgejo: the instance
	api   string
	hosts []string // the remote hosts it serves
	// env are the environment variables that may hold its token
	// (accountTokenEnv), none when no variable is meant for this account.
	env []string
	f   forge.Forge
	// keys holds the account's token (the daemon's key store).
	keys harness.Keychain
}

// label names the account for people: GitHub, GitLab (git.example.org).
func (a forgeAccount) label() string {
	name := map[string]string{config.ForgeGitHub: "GitHub", config.ForgeGitLab: "GitLab", config.ForgeForgejo: "Forgejo"}[a.kind]
	if a.host != "" {
		return name + " (" + a.host + ")"
	}
	return name
}

func (a forgeAccount) keychainAccount() string {
	if a.kind == config.ForgeGitHub {
		return forgeKeychainAccount
	}
	return "forge:" + a.kind + ":" + a.host
}

// tokenEnv are the environment variables that may carry the token.
var tokenEnv = map[string][]string{
	config.ForgeGitHub:  {"GH_TOKEN", "GITHUB_TOKEN"},
	config.ForgeGitLab:  {"GITLAB_TOKEN"},
	config.ForgeForgejo: {"FORGEJO_TOKEN"},
}

// ghEnterpriseTokenEnv carry a GitHub Enterprise token, as for gh.
var ghEnterpriseTokenEnv = []string{"GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"}

// githubAPI is GitHub's own API, the default of [forge.github] api_url.
const githubAPI = "https://api.github.com"

// accountTokenEnv are the variables that may hold the token of an account,
// so a token never goes to an instance it was not made for: GitHub's
// GH_TOKEN and GITHUB_TOKEN only to api.github.com, any other api_url
// (GitHub Enterprise) only the enterprise variables; GitLab's and
// Forgejo's only when the kind has one host.
func accountTokenEnv(kind, api string, hosts int) []string {
	switch {
	case kind != config.ForgeGitHub:
		if hosts == 1 {
			return tokenEnv[kind]
		}
		return nil
	case strings.EqualFold(strings.TrimRight(api, "/"), githubAPI):
		return tokenEnv[kind]
	default:
		return ghEnterpriseTokenEnv
	}
}

// forgeTokenTTL is how long a resolved token is kept: the pull request
// poll asks for it per repo per tick and every HTTP request asks again,
// while a token change in the keychain shows within the TTL (and sulky
// forge login and logout drop the account's answer at once). The token
// stays in daemon memory only and is never logged.
const forgeTokenTTL = 30 * time.Second

// Bounds on one call to a forge's API. A read of one pull request or a
// branch head is cheap; a search, a compare or a write may take longer.
// landedDeadline bounds withLanded as a whole, all git calls in it together.
const (
	forgeCallTimeout = 30 * time.Second
	forgeReadTimeout = 15 * time.Second
	landedDeadline   = 20 * time.Second
)

// forgeTokenAnswer is one resolved token: the token, where it came from,
// the error when there is none, and when it was resolved.
type forgeTokenAnswer struct {
	token  string
	source string
	err    error
	at     time.Time
}

// forgeTokenCache caches the token each forge account resolved, so the
// pull request poll and every HTTP request do not read the keychain
// again (each read spawns /usr/bin/security). An answer — a token or the
// error that there is none — lives for the TTL; an answer that rests on a
// lookup that failed (errTokenUnsure) is not kept.
//
// The resolution runs outside mu, so a slow one (a keychain prompt, `gh
// auth token`'s timeout) holds up neither other accounts nor drop and
// clear. Concurrent misses of one account share one resolution (flights).
// drop and clear bump epoch: a resolution that started before them does
// not store its answer, and a caller after them starts a fresh one.
type forgeTokenCache struct {
	mu      sync.Mutex
	ttl     time.Duration
	m       map[string]forgeTokenAnswer
	epoch   uint64
	flights flight.Group[forgeTokenAnswer]
}

// errTokenUnsure marks a "no token" answer that rests on a failed lookup
// (the keychain did not answer, gh timed out): the account may well have
// a token, so the answer is returned but not cached.
var errTokenUnsure = errors.New("a token lookup failed")

// unsureToken is a "no token" error marked errTokenUnsure; its text is the
// error's own.
type unsureToken struct{ error }

func (e unsureToken) Unwrap() error        { return e.error }
func (e unsureToken) Is(target error) bool { return target == errTokenUnsure }

// resolve returns the cached answer for key, resolving it with fn when
// none is cached or the answer is older than the TTL. A burst of forge
// calls for one account asks the keychain once.
func (c *forgeTokenCache) resolve(key string, fn func() (string, string, error)) (string, string, error) {
	c.mu.Lock()
	if a, ok := c.m[key]; ok && time.Since(a.at) < c.ttl {
		c.mu.Unlock()
		return a.token, a.source, a.err
	}
	epoch := c.epoch
	c.mu.Unlock()
	a := c.flights.Do(key+"\x00"+strconv.FormatUint(epoch, 10), func() forgeTokenAnswer {
		// A flight that ended between the look above and this one stored
		// its answer: use it rather than resolve once more.
		c.mu.Lock()
		if a, ok := c.m[key]; ok && c.epoch == epoch && time.Since(a.at) < c.ttl {
			c.mu.Unlock()
			return a
		}
		c.mu.Unlock()
		t, src, err := fn()
		a := forgeTokenAnswer{token: t, source: src, err: err, at: time.Now()}
		if !errors.Is(err, errTokenUnsure) {
			c.mu.Lock()
			if c.epoch == epoch {
				c.m[key] = a
			}
			c.mu.Unlock()
		}
		return a
	})
	return a.token, a.source, a.err
}

// drop forgets the account's answer, so the next call resolves it again
// (sulky forge login and logout).
func (c *forgeTokenCache) drop(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.m, key)
	c.epoch++
}

// clear forgets every answer (another key store was chosen).
func (c *forgeTokenCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.m)
	c.epoch++
}

// forgeTokens caches the tokens of the daemon's forge accounts.
var forgeTokens = &forgeTokenCache{ttl: forgeTokenTTL, m: map[string]forgeTokenAnswer{}}

// tokenKey names the account in the token cache: its keychain account and
// the hosts it serves, so a config change shows at once, not within the TTL.
func (a forgeAccount) tokenKey() string {
	return a.keychainAccount() + "\x00" + strings.Join(a.hosts, ",")
}

// token finds the account's token: keychain first, then the forge's
// environment variables from the daemon's environment, then for GitHub
// the GitHub CLI's login (ghtoken.go). The answer is cached for
// forgeTokenTTL, so a burst of forge calls reads the keychain once.
func (a forgeAccount) token() (token, source string, err error) {
	return forgeTokens.resolve(a.tokenKey(), a.resolveToken)
}

// resolveToken finds the account's token without the cache.
func (a forgeAccount) resolveToken() (token, source string, err error) {
	// unsure: a lookup failed rather than found nothing, so "no token"
	// may be wrong and is not cached.
	unsure := false
	// "keychain" names the OS key store, whichever one it is (the app
	// keys its logout button on it).
	if a.keys != nil {
		t, err := a.keys.Get(harness.KeychainService, a.keychainAccount())
		if err == nil && t != "" {
			return t, "keychain", nil
		}
		unsure = err != nil && !errors.Is(err, keystore.ErrNotFound)
	}
	for _, env := range a.env {
		if t := os.Getenv(env); t != "" {
			return t, env, nil
		}
	}
	if a.kind == config.ForgeGitHub && len(a.hosts) > 0 {
		t, sure := ghToken(a.hosts[0])
		if t != "" {
			return t, ghTokenSource, nil
		}
		unsure = unsure || !sure
	}
	login := a.kind
	if a.host != "" {
		login += " --host " + a.host
	}
	err = fmt.Errorf("%w for %s – run `sulky forge login %s`", forge.ErrNoToken, a.label(), login)
	if unsure {
		err = unsureToken{err}
	}
	return "", "", err
}

// noToken is the API error for an account without a token.
func (a forgeAccount) noToken(err error) error {
	return &api.Error{Code: api.CodeApp, Message: err.Error(), Msg: msg.New(msg.NoToken, "forge", a.label())}
}

// forgeAccounts lists every configured forge: GitHub, then each GitLab
// and Forgejo host.
func (d *Daemon) forgeAccounts() []forgeAccount {
	fc := d.config().Forge
	gh := forgeAccount{kind: config.ForgeGitHub, api: fc.GitHub.APIURL, hosts: fc.GitHub.Hosts, keys: d.keys,
		env: accountTokenEnv(config.ForgeGitHub, fc.GitHub.APIURL, len(fc.GitHub.Hosts))}
	gh.f = &forge.GitHub{APIURL: gh.api, Hosts: gh.hosts, Token: gh.tokenOnly}
	out := []forgeAccount{gh}
	for _, kind := range []string{config.ForgeGitLab, config.ForgeForgejo} {
		hf, _ := fc.Hosted(kind)
		for _, h := range hf.Hosts {
			a := forgeAccount{kind: kind, host: strings.ToLower(h), api: hf.API(kind, h), hosts: []string{h}, env: accountTokenEnv(kind, "", len(hf.Hosts)), keys: d.keys}
			if kind == config.ForgeGitLab {
				a.f = &forge.GitLab{Host: a.host, APIURL: a.api, Token: a.tokenOnly}
			} else {
				a.f = &forge.Forgejo{Host: a.host, APIURL: a.api, Token: a.tokenOnly}
			}
			out = append(out, a)
		}
	}
	return out
}

func (a forgeAccount) tokenOnly() (string, error) {
	t, _, err := a.token()
	return t, err
}

// forgeAccount finds the account of a forge kind and host ("" for GitHub,
// or for the only host of the kind).
func (d *Daemon) forgeAccount(kind, host string) (forgeAccount, error) {
	var match []forgeAccount
	for _, a := range d.forgeAccounts() {
		if a.kind == kind && (host == "" || kind == config.ForgeGitHub || strings.EqualFold(a.host, host)) {
			match = append(match, a)
		}
	}
	switch {
	case len(match) == 1:
		return match[0], nil
	case len(match) == 0 && host != "":
		return forgeAccount{}, fmt.Errorf("%s is not a host of forge.%s", host, kind)
	case len(match) == 0:
		return forgeAccount{}, fmt.Errorf("unknown forge %q (github, gitlab or forgejo)", kind)
	}
	return forgeAccount{}, fmt.Errorf("forge.%s has several hosts – name one", kind)
}

// pushError is a failed git push. A push origin refused because its
// branch has commits the local one lacks says so (msg.PushRejected: how
// many, and whether the branch was rewritten or someone else pushed; sulky
// asks origin for that, on the person's own push); any other failure
// carries git's words as the detail (msg.PushFailed).
func pushError(r store.WorkspaceRepo, err error) error {
	var rej *workspace.PushRejected
	if errors.As(err, &rej) {
		commits, rewritten, ferr := workspace.RemoteOnly(r)
		cause, n := "", ""
		if ferr == nil && commits > 0 {
			cause, n = "moved", strconv.Itoa(commits)
			if rewritten {
				cause = "rewritten"
			}
		}
		what := "commits that are not here"
		switch commits {
		case 0:
		case 1:
			what = "1 commit that is not here"
		default:
			what = fmt.Sprintf("%d commits that are not here", commits)
		}
		text := fmt.Sprintf("push rejected in %s: origin/%s has %s", r.RepoID, r.Branch, what)
		switch cause {
		case "rewritten":
			text += " – the branch was rebased or amended after it was pushed"
		case "moved":
			text += " – someone else pushed"
		}
		return &api.Error{Code: api.CodeApp, Message: text, Msg: msg.New(msg.PushRejected, "repo", r.RepoID, "branch", r.Branch, "commits", n, "cause", cause)}
	}
	detail := strings.TrimPrefix(err.Error(), r.RepoID+": ")
	return &api.Error{Code: api.CodeApp, Message: err.Error(), Msg: msg.New(msg.PushFailed, "repo", r.RepoID, "detail", detail)}
}

// forgeFor resolves the forge account and repository of a workspace
// repo's origin.
func (d *Daemon) forgeFor(r store.WorkspaceRepo) (forgeAccount, forge.Repo, error) {
	remote, err := workspace.RemoteURL(r)
	if err != nil {
		return forgeAccount{}, forge.Repo{}, err
	}
	repo, ok := forge.ParseRemote(remote)
	if !ok {
		return forgeAccount{}, forge.Repo{}, fmt.Errorf("%s: cannot read owner/name from remote %q", r.RepoID, forge.Redact(remote))
	}
	for _, a := range d.forgeAccounts() {
		if a.f.Handles(repo.Host) {
			return a, repo, nil
		}
	}
	return forgeAccount{}, repo, fmt.Errorf("%s: no forge configured for %s (add it to the hosts of [forge.github], [forge.gitlab] or [forge.forgejo])", r.RepoID, repo.Host)
}

// trailers returns one "Assisted-by: <agent> <model>" line per agent/model
// that worked in the workspace (the person's own convention, following the
// Linux kernel's rules for coding assistants).
//
// A main or direct workspace commits the whole project folder, which it
// shares with the project's other main and direct workspaces: their
// agents' changes go into the commit too. So it names every agent of
// those workspaces that worked there since the folder's last commit (see
// workedSince); without a commit, all of them.
func (d *Daemon) trailers(w store.Workspace) []string {
	sessions, err := d.store.WorkspaceSessions(w.ID)
	var since int64
	if w.Kind != store.KindWorktree {
		sessions, err = d.store.FolderSessions(w.ID)
		since = lastFolderCommit(w)
	}
	if err != nil {
		return nil
	}
	var out []string
	for _, s := range sessions {
		if s.LastSummary == "" {
			continue // never produced output or a tool call: did no work
		}
		if since > 0 && !d.workedSince(s, since) {
			continue // its work is in a commit already
		}
		t := "Assisted-by: " + harness.AssistedBy(s.Harness, d.config().Harness[s.Harness], s.ModelName)
		if !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

// sessionTrailers name the session that commits through sulky's commit
// tool and its running turn, as its shim numbers it for the git hooks
// (supervisor.WriteGitHooks): the turn only while the shim keeps the
// file, which shims from before it do not.
func (d *Daemon) sessionTrailers(w store.Workspace, id string) ([]string, error) {
	s, err := d.store.Session(id)
	if err != nil {
		return nil, noSession(id)
	}
	if s.WorkspaceID != w.ID {
		return nil, invalid("session %s does not work in %s", id, w.Ref())
	}
	out := []string{"Sulky-Session: " + id}
	if b, err := os.ReadFile(d.opts.Layout.TurnFile(id)); err == nil {
		if n, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && n > 0 {
			out = append(out, "Sulky-Turn: "+strconv.Itoa(n))
		}
	}
	return out, nil
}

// workedSince reports whether session s may have changed files since
// (unix ms): a turn runs, a turn ended at or after it, or the session
// is live and its state changed since (a turn that just ended, before the
// index has its row). Commit times have whole seconds, so a turn within
// the second before a commit counts once more: rather a trailer too many
// than a missing one.
func (d *Daemon) workedSince(s store.Session, since int64) bool {
	if s.TurnStartedAt != 0 || (s.EndedAt == 0 && s.StateSince >= since) {
		return true
	}
	turns, _ := d.store.Turns(s.ID)
	for _, t := range turns {
		if t.TS >= since {
			return true
		}
	}
	return false
}

// lastFolderCommit is the oldest of the last commits of the git repos a
// main or direct workspace works in (unix ms): an agent that ended after
// it may have changes in one of them. 0 when a repo has no commit yet.
func lastFolderCommit(w store.Workspace) int64 {
	var oldest int64
	for _, r := range w.Repos {
		if r.IsWorktree || !r.IsGit {
			continue
		}
		at := workspace.LastCommitAt(r.Path)
		if at == 0 {
			return 0
		}
		if oldest == 0 || at < oldest {
			oldest = at
		}
	}
	return oldest
}

// gitWS resolves a workspace for commit, push and pull requests: any
// workspace with a git repo (a worktree, or the project folder of a main
// or direct workspace, whose branch is read live).
func (d *Daemon) gitWS(ref string) (store.Workspace, error) {
	w, err := d.resolveWS(ref)
	if err != nil {
		return w, err
	}
	if !w.HasGit() {
		return w, invalid("%s has no git repo: there is nothing to commit, push or open a pull request for", w.Ref())
	}
	liveBranches(&w)
	return w, nil
}

func (d *Daemon) registerForge() {
	h := d.api.Handle
	commit := func(check bool) api.Handler {
		return func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
			var q api.WorkspaceCommitParams
			if err := api.Decode(p, &q); err != nil {
				return nil, err
			}
			w, err := d.gitWS(q.Workspace)
			if err != nil {
				return nil, err
			}
			proj, err := d.project(w)
			if err != nil {
				return nil, err
			}
			var trailers []string
			// The project's default, unless this commit says otherwise.
			if !q.NoTrailer && (q.Trailer || proj.TrailerEnabled()) {
				trailers = d.trailers(w)
				if q.Session != "" {
					st, err := d.sessionTrailers(w, q.Session)
					if err != nil {
						return nil, err
					}
					trailers = append(trailers, st...)
				}
			}
			if check || q.DryRun {
				commits, err := workspace.CommitPreview(w, proj.CopyFiles)
				return api.WorkspaceCommitResult{Commits: commits, Trailers: trailers, DryRun: true}, err
			}
			commits, err := workspace.Commit(w, q.Message, trailers, proj.CopyFiles)
			d.publishWS(w)
			d.kickGit(w.ID)
			return api.WorkspaceCommitResult{Commits: commits, Trailers: trailers}, err
		}
	}
	h(api.MWorkspaceCommit, commit(false))
	h(api.MWorkspaceCommitCheck, commit(true))
	h(api.MWorkspacePush, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.WorkspaceRef
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		w, err := d.gitWS(q.Workspace)
		if err != nil {
			return nil, err
		}
		res := api.WorkspacePushResult{}
		unknown := d.liveDefaults(ctx, &w)
		for _, r := range w.Repos {
			if !r.HasGit() {
				continue
			}
			if u, ok := unknown[r.RepoID]; ok {
				res.Skipped = append(res.Skipped, u.why)
				res.SkippedMessages = append(res.SkippedMessages, u.msg)
				continue
			}
			if !r.IsWorktree && (r.Branch == "" || r.Branch == r.Base) {
				why, m := defaultBranchSkip(r)
				res.Skipped = append(res.Skipped, why)
				res.SkippedMessages = append(res.SkippedMessages, m)
				continue
			}
			if n, err := workspace.Ahead(r); err != nil || n == 0 {
				res.Skipped = append(res.Skipped, r.RepoID+": no commits")
				res.SkippedMessages = append(res.SkippedMessages, *msg.New(msg.NothingToPush, "repo", r.RepoID))
				continue
			}
			if err := workspace.Push(r); err != nil {
				return res, pushError(r, err)
			}
			res.Pushed = append(res.Pushed, r.RepoID)
			d.kickGit(w.ID) // the push moves origin/<branch>: the check re-reads it at once
		}
		return res, nil
	})
	h(api.MProjectFetch, d.projectFetch)
	h(api.MWorkspacePR, d.openPRs)
	h(api.MWorkspaceProposePR, d.proposePR)
	h(api.MWorkspaceConflicts, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		at, cs := d.conflictSnapshot()
		if at == 0 {
			d.checkGit(nil)
			at, cs = d.conflictSnapshot()
		}
		return api.ConflictsResult{CheckedAt: at, Conflicts: cs}, nil
	})
	h(api.MWorkspacePrune, d.prune)
	h(api.MForgeStatus, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.ForgeStatusParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		if q.Project == "" {
			return d.forgeStatus(ctx, d.forgeAccounts()), nil
		}
		proj, ok := d.config().Project[q.Project]
		if !ok {
			return nil, noProject(q.Project)
		}
		var accts []forgeAccount
		for _, a := range d.forgeAccounts() {
			if slices.ContainsFunc(proj.Repo, func(r config.Repo) bool {
				h := d.remoteHost(store.WorkspaceRepo{RepoID: r.Name, Path: r.Path})
				return h != "" && a.f.Handles(h)
			}) {
				accts = append(accts, a)
			}
		}
		return d.forgeStatus(ctx, accts), nil
	})
}

// projectFetch is project.fetch: git fetch of origin in the project's git
// repos (all, or those named), once per repo folder, which its worktrees
// share. Afterwards every workspace of the project is checked again, so
// behind_origin and the origin hints are current, and the forge is asked
// again.
func (d *Daemon) projectFetch(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.ProjectFetchParams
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
	for _, name := range q.Repos {
		if !slices.ContainsFunc(repos, func(r store.Repo) bool { return r.IsGit && (r.ID == name || r.Name == name) }) {
			return nil, invalid("%s has no git repo %q", q.Project, name)
		}
	}
	res := api.ProjectFetchResult{Fetched: []string{}}
	var first error
	for _, r := range repos {
		if !r.IsGit || (len(q.Repos) > 0 && !slices.Contains(q.Repos, r.ID) && !slices.Contains(q.Repos, r.Name)) {
			continue
		}
		wr := store.WorkspaceRepo{RepoID: r.ID, Path: r.Path}
		err := workspace.Fetch(wr)
		switch {
		case errors.Is(err, workspace.ErrNoOrigin):
			res.Skipped = append(res.Skipped, r.ID+": no remote \"origin\"")
			res.SkippedMessages = append(res.SkippedMessages, *msg.New(msg.FetchNoOrigin, "repo", r.ID))
		case err != nil:
			if first == nil {
				detail := strings.TrimPrefix(err.Error(), r.ID+": ")
				first = &api.Error{Code: api.CodeApp, Message: err.Error(), Msg: msg.New(msg.FetchFailed, "repo", r.ID, "detail", detail)}
			}
		default:
			res.Fetched = append(res.Fetched, r.ID)
		}
	}
	if len(res.Fetched) > 0 {
		if wss, err := d.store.Workspaces(q.Project); err == nil {
			for _, w := range wss {
				d.kickGit(w.ID)
			}
		}
		d.kickPRs()
		d.bus.Publish(bus.Event{Type: bus.ProjectChanged, ProjectID: q.Project})
	}
	return res, first
}

// forgeStatus says, per forge of accts, where its token comes from and
// whether the forge accepts it; the forges are asked at the same time.
// The top-level fields are GitHub's when it is among accts.
func (d *Daemon) forgeStatus(ctx context.Context, accts []forgeAccount) api.ForgeStatusResult {
	res := api.ForgeStatusResult{Forges: make([]api.ForgeAccount, len(accts))}
	var wg sync.WaitGroup
	for i, a := range accts {
		fa := api.ForgeAccount{Forge: a.kind, Host: a.host, APIURL: a.api, Hosts: a.hosts}
		_, src, err := a.token()
		if err != nil {
			fa.Error = err.Error()
			res.Forges[i] = fa
			continue
		}
		fa.TokenSource = src
		if v, ok := d.forgeReadAt.Load(a.keychainAccount()); ok {
			fa.CheckedAt = v.(int64)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, forgeReadTimeout)
			defer cancel()
			var err error
			if fa.User, err = a.f.User(cctx); err != nil {
				fa.Error = err.Error()
			}
			res.Forges[i] = fa
		}()
	}
	wg.Wait()
	if len(accts) > 0 && accts[0].kind == config.ForgeGitHub { // as before there were other forges
		gh := res.Forges[0]
		res.Name, res.APIURL, res.Hosts, res.TokenSource, res.User, res.Error = gh.Forge, gh.APIURL, gh.Hosts, gh.TokenSource, gh.User, gh.Error
	}
	return res
}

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

// ---- git check: facts per workspace and conflicts ----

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

// remoteTTL is how long a repo's origin host is kept: a remote changed
// by hand shows within it.
const remoteTTL = 5 * time.Minute

type remoteEntry struct {
	repo forge.Repo // zero without an origin sulky can read
	has  bool       // origin exists, even with a URL no forge parses
	at   time.Time
}

// remoteRepo is the forge repository a repo's origin names (false without
// one sulky can read), cached per path for remoteTTL. git remote get-url
// reads only config, no working tree, so no filter or hook of the repo
// runs.
func (d *Daemon) remoteRepo(r store.WorkspaceRepo) (forge.Repo, bool) {
	e := d.remote(r)
	return e.repo, e.repo.Host != ""
}

func (d *Daemon) remote(r store.WorkspaceRepo) remoteEntry {
	if v, ok := d.remotes.Load(r.Path); ok && time.Since(v.(remoteEntry).at) < remoteTTL {
		return v.(remoteEntry)
	}
	e := remoteEntry{at: time.Now()}
	if remote, err := workspace.RemoteURL(r); err == nil {
		e.has = true
		e.repo, _ = forge.ParseRemote(remote)
	}
	d.remotes.Store(r.Path, e)
	return e
}

// remoteHost is the host of a repo's origin ("" without one sulky can
// read).
func (d *Daemon) remoteHost(r store.WorkspaceRepo) string {
	return d.remote(r).repo.Host
}

// forgeKind names the kind of the account that serves host ("" none).
func forgeKind(accts []forgeAccount, host string) string {
	if host == "" {
		return ""
	}
	for _, a := range accts {
		if a.f.Handles(host) {
			return a.kind
		}
	}
	return ""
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

// forgeOf is the forge account and repository a repo's origin names.
func (d *Daemon) forgeOf(r store.WorkspaceRepo) (forgeAccount, forge.Repo, bool) {
	repo, ok := d.remoteRepo(r)
	if !ok {
		return forgeAccount{}, forge.Repo{}, false
	}
	for _, a := range d.forgeAccounts() {
		if a.f.Handles(repo.Host) {
			return a, repo, true
		}
	}
	return forgeAccount{}, forge.Repo{}, false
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

// forgeRead notes that the account's forge answered a read just now.
func (d *Daemon) forgeRead(a forgeAccount) {
	d.forgeReadAt.Store(a.keychainAccount(), time.Now().UnixMilli())
}

// prKey keys a pull request in Daemon.prHeads.
func prKey(wsID string, r store.WorkspaceRepo) string {
	return fmt.Sprintf("%s/%s#%d", wsID, r.RepoID, r.PRNumber)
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

// ---- prune ----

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
