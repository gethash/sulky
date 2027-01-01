package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/eventlog"
	"github.com/gethash/sulky/internal/flight"
	"github.com/gethash/sulky/internal/harness"
	"github.com/gethash/sulky/internal/keystore"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/supervisor"
	"github.com/gethash/sulky/internal/workspace"
)

func (d *Daemon) registerHarness() {
	h := d.api.Handle
	h(api.MAccountUsage, d.accountUsage)
	h(api.MHarnessList, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		cfg := d.config()
		names := make([]string, 0, len(cfg.Harness))
		for n := range cfg.Harness {
			names = append(names, n)
		}
		sortHarnesses(names)
		var out []api.HarnessInfo
		for _, n := range names {
			out = append(out, d.harnessInfo(n))
		}
		return out, nil
	})
	h(api.MHarnessUpdate, d.harnessUpdate)
	h(api.MProjectCheck, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.WorkspaceRef
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		w, err := d.resolveWS(q.Workspace)
		if err != nil {
			return nil, err
		}
		dirs := map[string]string{}
		for _, r := range w.Repos {
			dirs[r.RepoID] = r.Path
		}
		f := harness.CheckInstructions(dirs)
		sort.Slice(f, func(i, j int) bool { return f[i].Repo < f[j].Repo })
		for _, r := range w.Repos {
			if r.IsGit && !r.IsWorktree && !workspace.HasCommits(r.Path) {
				_, name, _ := strings.Cut(r.RepoID, "/") // project/name
				nc := &workspace.NoCommitsError{Repo: r.RepoID, Name: name}
				f = append(f, harness.Finding{Repo: r.RepoID, Level: "warn", Msg: nc.Message(),
					Message: nc.Error()})
			}
		}
		cfg := d.config()
		if proj, ok := cfg.Project[w.ProjectID]; ok {
			if msg := config.MCPWarning(proj, cfg.Harness[proj.Harness], proj.Harness); msg != "" {
				f = append(f, harness.Finding{Repo: "", Level: "warn", Message: msg})
			}
			if msg := supervisor.SulkyNameWarning(proj); msg != "" {
				f = append(f, harness.Finding{Repo: "", Level: "warn", Message: msg})
			}
		}
		return f, nil
	})
}

// harnessInfo describes one harness: command, installation, how approvals
// are enforced and whether its API key is stored.
func (d *Daemon) harnessInfo(n string) api.HarnessInfo {
	hc := d.config().Harness[n]
	info := api.HarnessInfo{Name: n, Command: hc.Command, Auth: hc.Auth, KeyEnv: hc.KeyEnv, AskSkipsMCP: hc.SkipsMCP(),
		SkipEndsTurn: hc.SkipEndsTurn != nil && *hc.SkipEndsTurn}
	if path, err := harness.Executable(hc); err != nil {
		info.Error = err.Error()
	} else {
		info.Installed, info.Path = true, path
		info.Version = harness.Version(hc)
		info.CLIVersion = harness.CLIVersion(hc)
	}
	info.Options = d.harnessOptions(n)
	if hc.KeyEnv != "" {
		_, info.KeyInEnv = os.LookupEnv(hc.KeyEnv)
	}
	switch {
	case hc.AskMode != "":
		info.Ask = "mode " + hc.AskMode
	case len(hc.AskEnv) > 0:
		keys := make([]string, 0, len(hc.AskEnv))
		for k := range hc.AskEnv {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		info.Ask = "env " + strings.Join(keys, ",")
	}
	if hc.Auth == "api_key" {
		info.KeyStored = d.keyStored(n)
	}
	info.Login, info.LoginChecked = harness.LoginWith(hc, d.keychainHas)
	info.LoginProvider = hc.LoginProvider
	info.LoginCommand = hc.LoginCommand
	return info
}

// harnessUpdate moves an npx-pinned harness to a newer adapter version by
// rewriting the pin in config.toml (§8.1: updates only on purpose).
func (d *Daemon) harnessUpdate(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.HarnessUpdateParams
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	hc, ok := d.config().Harness[q.Name]
	if !ok {
		return nil, fmt.Errorf("unknown harness %q", q.Name)
	}
	pkg, from := harness.PinnedPackage(hc.Command)
	if pkg == "" {
		bin := ""
		if len(hc.Command) > 0 {
			bin = hc.Command[0]
		}
		if hc.UpdateCommand != "" {
			return api.HarnessUpdateResult{Name: q.Name, Note: fmt.Sprintf("%s is not an npx-pinned adapter – update it with `%s`", filepath.Base(bin), hc.UpdateCommand)}, nil
		}
		return api.HarnessUpdateResult{Name: q.Name, Note: fmt.Sprintf("%s is not an npx-pinned adapter – update it with its own tool (e.g. `%s upgrade` or your package manager)", bin, bin)}, nil
	}
	to := q.Version
	if to == "" {
		cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
		out, err := exec.CommandContext(cctx, "npm", "view", pkg, "version").Output()
		if err != nil {
			return nil, fmt.Errorf("npm view %s: %w", pkg, err)
		}
		to = strings.TrimSpace(string(out))
	}
	// The version ends up in config.toml and in a command line.
	if !versionRe.MatchString(to) {
		return nil, fmt.Errorf("invalid version %q", to)
	}
	res := api.HarnessUpdateResult{Name: q.Name, Package: pkg, From: from, To: to}
	if to == from {
		res.Note = "already pinned to the latest version"
		return res, nil
	}
	// Only this harness's command is rewritten, from the file's own text:
	// another harness on the same pin, or a pin in a comment, stays as it is.
	// Parse gives the command the harness runs (the built-in one when the
	// file sets none), which is then pinned explicitly.
	changed := false
	if err := config.Edit(d.opts.Layout.Config(), func(cfg []byte) ([]byte, error) {
		cur, err := config.Parse(cfg)
		if err != nil {
			return nil, err
		}
		fc, ok := cur.Harness[q.Name]
		if !ok {
			return nil, fmt.Errorf("unknown harness %q", q.Name)
		}
		newCmd := make([]string, len(fc.Command))
		for i, a := range fc.Command {
			newCmd[i] = strings.Replace(a, pkg+"@"+from, pkg+"@"+to, 1)
		}
		if slices.Equal(newCmd, fc.Command) {
			return cfg, nil
		}
		changed = true
		return config.SetKeyText(cfg, "harness."+q.Name, "command", newCmd)
	}); err != nil {
		return nil, err
	}
	if !changed {
		res.Note = fmt.Sprintf("the command of %s in config.toml no longer carries %s@%s – nothing was changed", q.Name, pkg, from)
		return res, nil
	}
	if err := d.reload(); err != nil {
		return res, err
	}
	res.Note = "new sessions use the new version; running sessions keep theirs"
	return res, nil
}

var versionRe = regexp.MustCompile(`^\d+\.\d+\.\d+([-+][0-9A-Za-z.-]+)?$`)

// accountUsage is account.usage: the plan windows the harnesses reported,
// or the daemon last asked them for. Windows of a harness it asks (Codex)
// that are older than limitsStale are asked for again; the answer comes as
// an account.usage event.
func (d *Daemon) accountUsage(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	d.staleLimits()
	ws, err := d.store.PlanWindows()
	if err != nil {
		return nil, err
	}
	ran, err := d.store.HarnessesRunSince(time.Now().Add(-silentSince).UnixMilli())
	if err != nil {
		return nil, err
	}
	return planAccounts(ws, d.config().Harness, ran, time.Now()), nil
}

// silentSince: a harness without plan windows is named silent when it ran
// this recently.
const silentSince = 30 * 24 * time.Hour

// harnessOrder is the order every picker offers the agents in: the
// built-in harnesses as the person meets them, then their own by name
// (by name alone, Antigravity CLI would come first).
var harnessOrder = map[string]int{"claude": 0, "codex": 1, "opencode": 2, "antigravity": 3}

// sortHarnesses puts harness names in harness.list's order.
func sortHarnesses(names []string) {
	sort.Slice(names, func(i, j int) bool {
		a, aok := harnessOrder[names[i]]
		b, bok := harnessOrder[names[j]]
		switch {
		case aok && bok:
			return a < b
		case aok != bok:
			return aok
		}
		return names[i] < names[j]
	})
}

// planAccounts is account.usage from the windows, the configured
// harnesses and those that ran lately: the accounts in order with their
// binding window, the windows in the accounts' order, and the harnesses
// that cannot say.
func planAccounts(ws []store.PlanWindow, harnesses map[string]config.Harness, ran []string, now time.Time) api.AccountUsageResult {
	by := map[string][]store.PlanWindow{}
	var names []string
	for _, w := range ws {
		if _, ok := by[w.Harness]; !ok {
			names = append(names, w.Harness)
		}
		by[w.Harness] = append(by[w.Harness], w)
	}
	// The harnesses with an account order first, in it (the built-in
	// subscriptions, and accounts running their adapters); the rest by
	// name (config.toml's order is not kept).
	order := func(n string) int {
		if o := harnesses[n].AccountOrder; o > 0 {
			return o
		}
		return math.MaxInt
	}
	sort.SliceStable(names, func(i, j int) bool {
		if a, b := order(names[i]), order(names[j]); a != b {
			return a < b
		}
		return names[i] < names[j]
	})
	res := api.AccountUsageResult{Windows: make([]store.PlanWindow, 0, len(ws)), Accounts: []api.PlanAccountSummary{}}
	for _, n := range names {
		res.Windows = append(res.Windows, by[n]...)
		res.Accounts = append(res.Accounts, api.PlanAccountSummary{Harness: n, Binding: store.Binding(by[n], now)})
	}
	for _, n := range ran {
		h, ok := harnesses[n]
		if !ok || len(by[n]) > 0 {
			continue
		}
		// Claude's adapter reports its windows over ACP, when a limit
		// comes up; asked harnesses have limits_args or limits_command.
		// Only a subscription has a plan.
		if h.Auth == "subscription" && (h.ReportsLimits || h.HasLimits()) {
			continue
		}
		res.Silent = append(res.Silent, n)
	}
	return res
}

// harnessOptions are the options the newest session of a harness was last
// offered, folded from its log (the source of truth, also for an ended
// session). harness.list runs whenever a client connects, settings open or
// the composer asks, and an active session's log grows with every event,
// so the fold is kept per harness and continued from the byte offset it
// reached (optionsFold). A harness without a session has what a probe of
// it found, if one ran (probe.go); this never starts one.
func (d *Daemon) harnessOptions(name string) []attention.SessionOption {
	s, err := d.store.LatestSessionOfHarness(name)
	if errors.Is(err, store.ErrNotFound) {
		return d.probedOptions(context.Background(), name, 0)
	}
	if err != nil {
		return nil
	}
	v, _ := d.optionsCache.LoadOrStore(name, &optionsFold{})
	// Which modes ask is the harness's (ask_modes), not the session's: a
	// client marks them for a project that asks before a session runs.
	opts, err := v.(*optionsFold).options(s.ID, s.CreatedAt, d.opts.Layout.Events(s.ID), d.config().Harness[name].Asks)
	if err != nil {
		return nil
	}
	return opts
}

// optionsFold is one session's attention fold up to a byte offset of its
// events.jsonl. Continuing it equals a full fold: the fold is a pure
// function of the envelope stream and the log only grows (the writer cuts
// a partial last line only beyond what a reader counted as complete). A
// new session, a shorter or replaced file, or bytes after the offset that
// do not continue the folded seqs fold again from the start. Memory only,
// rebuilt from the log.
type optionsFold struct {
	mu   sync.Mutex // one reader at a time
	id   string
	st   *attention.State
	off  int64       // end of the last complete line folded into st
	file os.FileInfo // the file folded, to notice a replaced one
}

// options returns the session's options as its log at path has them now,
// with the modes asks names marked.
func (f *optionsFold) options(id string, createdAt int64, path string, asks func(mode string) bool) ([]attention.SessionOption, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.id != id {
		f.reset(id)
	}
	if err := f.catchUp(createdAt, path); err != nil {
		// fold again from the start, once: a replaced or broken file
		f.reset(id)
		if err = f.catchUp(createdAt, path); err != nil {
			f.reset("")
			return nil, err
		}
	}
	return attention.Views(f.st.Options, asks), nil
}

func (f *optionsFold) reset(id string) { f.id, f.st, f.off, f.file = id, nil, 0, nil }

// catchUp folds what the log gained since the last call. An error leaves
// the fold half done: the caller resets it.
func (f *optionsFold) catchUp(createdAt int64, path string) error {
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	if f.st != nil && (fi.Size() < f.off || !os.SameFile(fi, f.file)) {
		return errOtherLog
	}
	if f.st == nil {
		f.st, f.off = attention.New(f.id, createdAt), 0
	}
	if fi.Size() == f.off {
		f.file = fi
		return nil
	}
	st, first := f.st, f.off > 0
	off, err := eventlog.ReadOffset(path, f.off, 0, func(e eventlog.Envelope) error {
		// The first envelope after the offset must continue the seqs
		// folded; later ones go to Fold as in a full fold, which skips
		// what it already applied.
		if first && e.Seq <= st.LastSeq {
			return errOtherLog
		}
		first = false
		st.Fold(e)
		return nil
	})
	if err != nil {
		return err
	}
	f.off, f.file = off, fi
	return nil
}

// keychainTTL: how long harness.list uses an answer of the keychain (an
// item there or none) again. Every lookup on macOS runs
// /usr/bin/security, and harness.list asks for each harness at every
// client connect; a login made in a harness's own tool should still show
// within moments. Keys sulky stores or removes itself show at once
// (keychainSeen.forget).
const keychainTTL = 30 * time.Second

// presenceCache remembers, per key, whether something was found, for
// keychainTTL. It holds no secrets: only whether a keychain item exists.
// The lookup runs outside mu (a keychain read can wait on a dialog until
// its timeout), so a slow key holds up no other; concurrent misses of one
// key share one lookup (flights). forget and clear bump epoch, so a lookup
// that started before them does not store its answer.
type presenceCache struct {
	mu      sync.Mutex
	m       map[string]presence
	epoch   uint64
	flights flight.Group[bool]
	now     func() time.Time // tests
}

type presence struct {
	found bool
	at    time.Time
}

func (c *presenceCache) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

// has returns the cached answer for key, or look's answer. look reports
// whether it found the item and whether its answer is sure; an answer
// that is not (the store failed or timed out) is returned as not found
// and not kept.
func (c *presenceCache) has(key string, look func() (found, sure bool)) bool {
	c.mu.Lock()
	if p, ok := c.m[key]; ok && c.clock().Sub(p.at) < keychainTTL {
		c.mu.Unlock()
		return p.found
	}
	epoch := c.epoch
	c.mu.Unlock()
	return c.flights.Do(key+"\x00"+strconv.FormatUint(epoch, 10), func() bool {
		c.mu.Lock()
		if p, ok := c.m[key]; ok && c.epoch == epoch && c.clock().Sub(p.at) < keychainTTL {
			c.mu.Unlock()
			return p.found // stored by a lookup that just ended
		}
		c.mu.Unlock()
		found, sure := look()
		if sure {
			c.mu.Lock()
			if c.epoch == epoch {
				if c.m == nil {
					c.m = map[string]presence{}
				}
				c.m[key] = presence{found: found, at: c.clock()}
			}
			c.mu.Unlock()
		}
		return found
	})
}

// forget drops the answer for key, so the next lookup asks again.
func (c *presenceCache) forget(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.m, key)
	c.epoch++
}

// clear drops every answer (another key store was chosen).
func (c *presenceCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.m)
	c.epoch++
}

// storedLook is a presenceCache lookup of account in the key store: found
// when it has a secret, sure unless the store failed (ErrNotFound is a
// sure "no"). The secret is read and dropped at once, never kept.
func storedLook(kc keystore.Store, account string) func() (found, sure bool) {
	return func() (bool, bool) {
		_, err := kc.Get(harness.KeychainService, account)
		if err == nil {
			return true, true
		}
		return false, errors.Is(err, keystore.ErrNotFound)
	}
}

// keyStoredKey and loginItemKey are presenceCache keys: sulky's API key
// for a harness (service KeychainService, account the harness), and a
// keychain item a harness's own login keeps (by service).
func keyStoredKey(harnessName string) string { return "key\x00" + harnessName }
func loginItemKey(service string) string     { return "login\x00" + service }

// keyStored reports whether the key store holds sulky's API key for the
// harness. The key itself is read and dropped at once, never kept.
func (d *Daemon) keyStored(harnessName string) bool {
	return d.keychainSeen.has(keyStoredKey(harnessName), storedLook(d.keys, harnessName))
}

// keychainHas is harness.KeychainLookup, cached.
func (d *Daemon) keychainHas(service string) bool {
	return d.keychainSeen.has(loginItemKey(service), func() (bool, bool) { return harness.KeychainLookup(service) })
}
