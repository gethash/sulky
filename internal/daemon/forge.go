package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/flight"
	"github.com/gethash/sulky/internal/forge"
	"github.com/gethash/sulky/internal/harness"
	"github.com/gethash/sulky/internal/keystore"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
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

func (d *Daemon) registerForge() {
	h := d.api.Handle
	h(api.MWorkspaceCommit, d.workspaceCommit(false))
	h(api.MWorkspaceCommitCheck, d.workspaceCommit(true))
	h(api.MWorkspacePush, d.workspacePush)
	h(api.MProjectFetch, d.projectFetch)
	h(api.MWorkspacePR, d.openPRs)
	h(api.MWorkspaceProposePR, d.proposePR)
	h(api.MWorkspaceConflicts, d.workspaceConflicts)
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

// forgeRead notes that the account's forge answered a read just now.
func (d *Daemon) forgeRead(a forgeAccount) {
	d.forgeReadAt.Store(a.keychainAccount(), time.Now().UnixMilli())
}
