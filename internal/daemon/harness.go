package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/eventlog"
	"github.com/gethash/sulky/internal/harness"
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
		sort.Strings(names)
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
					Message: nc.Name + " has no commits yet: a new workspace needs a first commit; a direct workspace works now"})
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
	info := api.HarnessInfo{Name: n, Command: hc.Command, Auth: hc.Auth, KeyEnv: hc.KeyEnv, AskSkipsMCP: hc.SkipsMCP()}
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
		_, err := harness.APIKey(harness.OSKeychain, n)
		info.KeyStored = err == nil
	}
	info.Login, info.LoginChecked = harness.Login(hc)
	info.LoginProvider = hc.LoginProvider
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
		if filepath.Base(bin) == "agy" {
			return api.HarnessUpdateResult{Name: q.Name, Note: "agy is not an npx-pinned adapter – update it with `agy update`"}, nil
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
	newCmd := make([]string, len(hc.Command))
	for i, a := range hc.Command {
		newCmd[i] = strings.Replace(a, pkg+"@"+from, pkg+"@"+to, 1)
	}
	if err := config.Edit(d.opts.Layout.Config(), func(cfg []byte) ([]byte, error) {
		if strings.Contains(string(cfg), pkg+"@"+from) {
			return []byte(strings.ReplaceAll(string(cfg), pkg+"@"+from, pkg+"@"+to)), nil
		}
		// built-in default: pin explicitly in config.toml
		return config.SetKeyText(cfg, "harness."+q.Name, "command", newCmd)
	}); err != nil {
		return nil, err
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

// accountOrder: the built-in subscriptions first, in this order; the rest
// by name (config.toml's order is not kept).
var accountOrder = map[string]int{"claude": 0, "codex": 1, "antigravity": 2}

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
	sort.SliceStable(names, func(i, j int) bool {
		a, aok := accountOrder[names[i]]
		b, bok := accountOrder[names[j]]
		switch {
		case aok && bok:
			return a < b
		case aok != bok:
			return aok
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
		if h.Auth == "subscription" && (n == "claude" || h.HasLimits()) {
			continue
		}
		res.Silent = append(res.Silent, n)
	}
	return res
}

// harnessOptions are the options the newest session of a harness was last
// offered, folded from its log (the source of truth, also for an ended
// session). The fold is kept per session and log size: harness.list runs
// whenever settings open, and a log can be long. A harness without a
// session has what a probe of it found, if one ran (probe.go); this
// never starts one.
func (d *Daemon) harnessOptions(name string) []attention.SessionOption {
	s, err := d.store.LatestSessionOfHarness(name)
	if errors.Is(err, store.ErrNotFound) {
		return d.probedOptions(context.Background(), name, 0)
	}
	if err != nil {
		return nil
	}
	path := d.opts.Layout.Events(s.ID)
	st, err := os.Stat(path)
	if err != nil {
		return nil
	}
	key := fmt.Sprintf("%s:%d", s.ID, st.Size())
	if v, ok := d.optionsCache.Load(name); ok && v.(harnessOpts).key == key {
		return v.(harnessOpts).options
	}
	fold := attention.New(s.ID, s.CreatedAt)
	if err := eventlog.Read(path, 0, func(e eventlog.Envelope) error { fold.Fold(e); return nil }); err != nil {
		return nil
	}
	// Which modes ask is the harness's (ask_modes), not the session's: a
	// client marks them for a project that asks before a session runs.
	opts := attention.Views(fold.Options, d.config().Harness[name].Asks)
	d.optionsCache.Store(name, harnessOpts{key: key, options: opts})
	return opts
}

type harnessOpts struct {
	key     string
	options []attention.SessionOption
}
