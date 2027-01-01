package daemon

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	// project.usage buckets days in the client's zone; a daemon host
	// without system zone files (a slim Linux image) would reject every
	// tz and leave the Usage window empty.
	_ "time/tzdata"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/harness"
	"github.com/gethash/sulky/internal/ids"
	"github.com/gethash/sulky/internal/keystore"
	"github.com/gethash/sulky/internal/paths"
	"github.com/gethash/sulky/internal/store"
)

// registerSettings serves what the app's Settings window changes. Every
// write follows project.add: config.toml is edited as text under its lock
// (comments survive), must load and validate, is written atomically and
// reloaded (project.changed); the result is the new state.
func (d *Daemon) registerSettings() {
	h := d.api.Handle
	h(api.MProjectConfig, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.ProjectRef
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		return d.projectConfig(q.Project)
	})
	h(api.MProjectUpdate, d.projectUpdate)
	h(api.MProjectActivity, d.projectActivity)
	h(api.MProjectUsage, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.ProjectUsageParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		if q.Project != "" { // "": every project
			if _, err := d.store.Project(q.Project); err != nil { // also one gone from config.toml
				return nil, noProject(q.Project)
			}
		}
		loc, err := time.LoadLocation(q.TZ) // "": UTC
		if err != nil || q.TZ == "Local" {  // Local would be the daemon's zone, not the client's
			return nil, &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("unknown time zone %q", q.TZ)}
		}
		days := q.Days
		switch {
		case days < 0:
			return nil, &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("days must not be negative, not %d", days)}
		case days == 0:
			days = api.UsageDays
		case days > api.MaxUsageDays:
			days = api.MaxUsageDays
		}
		acct := store.UsageAccount{Harness: q.Harness, AuthMode: q.AuthMode}
		res := api.ProjectUsageResult{Project: q.Project, Since: q.Since}
		if res.Rows, err = d.store.Usage(q.Project, q.Since, acct); err != nil {
			return nil, err
		}
		if res.ByModel, err = d.store.UsageByModel(q.Project, q.Since, acct); err != nil {
			return nil, err
		}
		if res.ByWorkspace, err = d.store.UsageByWorkspace(q.Project, q.Since, acct); err != nil {
			return nil, err
		}
		now := time.Now().In(loc)
		if res.ByDay, err = d.store.UsageByDay(q.Project, now.AddDate(0, 0, 1-days), now, loc, acct); err != nil {
			return nil, err
		}
		return res, nil
	})
	h(api.MProjectAddRepo, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.ProjectAddRepoParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		if _, err := d.projectConfig(q.Project); err != nil {
			return nil, err
		}
		abs, err := filepath.Abs(paths.ExpandHome(q.Repo.Path))
		if err != nil {
			return nil, err
		}
		if fi, err := os.Stat(abs); err != nil || !fi.IsDir() {
			return nil, &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("repo path %s is not a directory", abs)}
		}
		r := config.Repo{Name: q.Repo.Name, Path: abs, DefaultBranch: q.Repo.DefaultBranch}
		if err := d.editRepos(q.Project, func(names []string, blocks []string) ([]string, error) {
			if slices.Contains(names, r.Name) {
				return nil, fmt.Errorf("project %s already has a repo %q", q.Project, r.Name)
			}
			return append(blocks, config.RepoBlock(q.Project, r)), nil
		}); err != nil {
			return nil, err
		}
		return d.changedProject(q.Project, "existing workspaces get the new repo only when created again; the main workspace has it now")
	})
	h(api.MProjectRemoveRepo, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.ProjectRemoveRepoParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		if _, err := d.projectConfig(q.Project); err != nil {
			return nil, err
		}
		if err := d.editRepos(q.Project, func(names []string, blocks []string) ([]string, error) {
			i := slices.Index(names, q.Name)
			switch {
			case i < 0:
				return nil, &api.Error{Code: api.CodeNotFound, Message: fmt.Sprintf("project %s has no repo %q", q.Project, q.Name)}
			case len(blocks) == 1:
				return nil, fmt.Errorf("%s is the last repo of project %s; a project needs one", q.Name, q.Project)
			}
			return slices.Delete(blocks, i, i+1), nil
		}); err != nil {
			return nil, err
		}
		return d.changedProject(q.Project, "workspaces created with the repo keep their worktree of it until they are archived")
	})
	h(api.MProjectRemove, d.projectRemove)
	h(api.MHarnessSetKey, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		return d.harnessKey(p, true)
	})
	h(api.MHarnessDeleteKey, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		return d.harnessKey(p, false)
	})
	h(api.MForgeSetToken, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		return d.forgeToken(ctx, p, true)
	})
	h(api.MForgeLogout, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		return d.forgeToken(ctx, p, false)
	})
}

// projectConfig is [project.<id>] as the daemon has it loaded.
func (d *Daemon) projectConfig(id string) (api.ProjectConfig, error) {
	cfg := d.config()
	p, ok := cfg.Project[id]
	if !ok {
		return api.ProjectConfig{}, noProject(id)
	}
	out := api.ProjectConfig{
		ID: id, Name: p.Name, Harness: p.Harness, Model: p.Model, Mode: p.Mode, Effort: p.Effort, DefaultStop: p.Stop, Approvals: p.Approvals,
		CopyFiles: p.CopyFiles, Setup: p.Setup, Run: p.Run, Teardown: p.Teardown,
		Notify: p.NotifyEnabled(), CommitTrailer: p.TrailerEnabled(),
		SulkyTools: p.SulkyToolsEnabled(), AgentPRs: cmp.Or(p.AgentPRs, config.AgentPRsPropose),
		AgentWorkspaces: p.AgentWorkspacesOrDefault(), MaxAgentWorkspaces: p.MaxAgentWorkspacesOrDefault(),
		Branching: p.BranchingOrDefault(), ArchiveLanded: p.ArchiveLandedOrDefault(), NoGit: !d.projectHasGit(id),
		Guarded: config.ModeGuarded(p, cfg.Harness[p.Harness]),
	}
	for _, r := range p.Repo {
		out.Repos = append(out.Repos, api.ProjectRepo{Name: r.Name, Path: r.Path, DefaultBranch: r.DefaultBranch})
	}
	for _, m := range p.MCP {
		out.MCP = append(out.MCP, api.MCPInfo{Name: m.Name, Type: m.Type, Command: m.Command, URL: redactURL(m.URL),
			EnvKeys: keysOrNil(m.Env), HeaderKeys: keysOrNil(m.Headers)})
	}
	if len(p.Policy) > 0 {
		out.Policies = d.policyRules(id, p.Policy)
	}
	return out, nil
}

// redactURL hides what in an MCP URL may be a secret: the user info and
// the values of the query.
func redactURL(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "(not shown: not a valid URL)"
	}
	if u.User != nil {
		u.User = url.User("***")
	}
	if u.RawQuery != "" {
		q := u.Query()
		for k := range q {
			q[k] = []string{"***"}
		}
		u.RawQuery = q.Encode()
	}
	return u.String()
}

func keysOrNil(m map[string]string) []string {
	if len(m) == 0 {
		return nil
	}
	return slices.Sorted(maps.Keys(m))
}

// changedProject reloads after a write and returns the project's new state.
func (d *Daemon) changedProject(id, note string) (api.ProjectConfig, error) {
	reloadErr := d.reload()
	pc, err := d.projectConfig(id)
	if err != nil {
		return pc, err
	}
	pc.Note = note
	return pc, reloadErr
}

func (d *Daemon) projectUpdate(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.ProjectUpdateParams
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	if _, err := d.projectConfig(q.Project); err != nil {
		return nil, err
	}
	table := "project." + q.Project
	err := config.Edit(d.opts.Layout.Config(), func(cfg []byte) ([]byte, error) {
		e := &keyEdit{cfg: cfg}
		set := func(key string, v any, remove bool) { e.setOrDelete(table, key, v, remove) }
		for _, f := range []struct {
			key string
			v   *string
		}{{"name", q.Name}, {"harness", q.Harness}, {"model", q.Model}, {"mode", q.Mode}, {"effort", q.Effort},
			{"stop", q.DefaultStop}, {"approvals", q.Approvals}, {"setup", q.Setup}, {"run", q.Run}, {"teardown", q.Teardown}, {"agent_prs", q.AgentPRs},
			{"agent_workspaces", q.AgentWorkspaces}, {"branching", q.Branching}, {"archive_landed", q.ArchiveLanded}} {
			if f.v != nil {
				set(f.key, *f.v, *f.v == "")
			}
		}
		if q.CopyFiles != nil {
			set("copy_files", *q.CopyFiles, len(*q.CopyFiles) == 0)
		}
		if q.Notify != nil {
			set("notify", *q.Notify, false)
		}
		if q.CommitTrailer != nil {
			set("commit_trailer", *q.CommitTrailer, false)
		}
		if q.SulkyTools != nil {
			set("sulky_tools", *q.SulkyTools, false)
		}
		if q.MaxAgentWorkspaces != nil {
			set("max_agent_workspaces", *q.MaxAgentWorkspaces, *q.MaxAgentWorkspaces < 0)
		}
		if e.err != nil {
			return nil, e.err
		}
		cfg = e.cfg
		parsed, err := config.Parse(cfg)
		if err != nil {
			return nil, &api.Error{Code: acp.CodeInvalidParams, Message: err.Error()}
		}
		np, nh := parsed.Project[q.Project], parsed.Harness[parsed.Project[q.Project].Harness]
		// approvals = "ask" needs a harness that can be made to ask (checked
		// when this change touches it: a name change must not fail over a
		// file written by hand).
		if (q.Approvals != nil || q.Harness != nil) && np.Approvals == "ask" && nh.AskMode == "" && len(nh.AskEnv) == 0 {
			return nil, &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("harness %s has neither ask_mode nor ask_env, so approvals = \"ask\" cannot be enforced", np.Harness)}
		}
		// A guarded project's default mode must ask; leaving the asking
		// modes is a confirmed switch of a running session, never a default.
		if config.ModeGuarded(np, nh) && np.Mode != "" && !nh.Asks(np.Mode) {
			return nil, &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("mode %q does not ask, and project %s has approvals = \"ask\" (asking modes: %s)", np.Mode, q.Project, strings.Join(nh.AskModes, ", "))}
		}
		if err := stopRefusal(q.Project, np, nh); err != nil {
			return nil, err
		}
		// copy_files are copied into each new worktree: they stay inside it.
		for _, f := range np.CopyFiles {
			if c := filepath.Clean(f); filepath.IsAbs(f) || c == ".." || strings.HasPrefix(c, "../") {
				return nil, &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("copy_files entry %q must be a path inside the repo", f)}
			}
		}
		// Ending the guard is the person's decision: confirm.
		oldCfg := d.config()
		op := oldCfg.Project[q.Project]
		wasAsking := op.Approvals == "ask" && (oldCfg.Harness[op.Harness].AskMode != "" || len(oldCfg.Harness[op.Harness].AskEnv) > 0)
		nowAsking := np.Approvals == "ask" && (nh.AskMode != "" || len(nh.AskEnv) > 0)
		if wasAsking && !nowAsking && !q.Confirm {
			return nil, &api.Error{Code: api.CodeConfirm, Message: fmt.Sprintf("project %s would stop asking before edits and commands (approvals = \"ask\") – confirm to go ahead", q.Project)}
		}
		return cfg, nil
	})
	if err != nil {
		return nil, err
	}
	note := ""
	if q.Harness != nil || q.Model != nil || q.Mode != nil || q.Effort != nil || q.Approvals != nil || q.DefaultStop != nil {
		note = "running sessions keep their harness, model, mode and effort until they are started again or reclaimed"
	}
	return d.changedProject(q.Project, note)
}

// stopRefusal refuses a project's default stop that its harness lacks, or
// edits and auto under approvals = "ask": they answer requests themselves,
// which a guarded project allows only when the person switches a running
// session (session.configure with confirm). project.add and
// project.update share it.
func stopRefusal(id string, np config.Project, nh config.Harness) error {
	if np.Approvals == "ask" && np.Stop != "" && !config.StopAsks(np.Stop) {
		return &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("stop %q answers permission requests itself, and project %s has approvals = \"ask\" (stops that ask: plan, ask)", np.Stop, id)}
	}
	if np.Stop != "" && len(nh.StopSettings(np.Stop)) == 0 {
		return &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("harness %s has no stop %q", np.Harness, np.Stop)}
	}
	return nil
}

// projectRemove takes [project.<id>] and its tables out of config.toml
// and reloads, which archives the project in the store (as a removed repo
// is). Worktrees and branches stay on disk. An active session or a
// worktree not archived yet needs confirm, since the project then vanishes
// from every list while its work is still there; with confirm its active
// sessions are stopped first, because nothing would show or end them
// afterwards. A handed-off session or an open approval refuses it, as it
// refuses an archive.
func (d *Daemon) projectRemove(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.ProjectRemoveParams
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	if _, err := d.projectConfig(q.Project); err != nil {
		return nil, err
	}
	wss, err := d.store.Workspaces(q.Project)
	if err != nil {
		return nil, err
	}
	var active []store.Session
	var sessions, midTurn, worktrees, refused []string
	for _, w := range wss {
		if s, err := d.store.LatestSession(w.ID); err == nil && s.EndedAt == 0 {
			active = append(active, s)
			sessions = append(sessions, s.ID)
			switch c := sessionCheck(s, true); {
			case c.Kind == "session":
				refused = append(refused, c.Reason)
			case c.MidTurn:
				midTurn = append(midTurn, s.ID)
			}
		}
		if w.Kind == "worktree" {
			worktrees = append(worktrees, w.Name)
		}
	}
	if len(refused) > 0 {
		return nil, fmt.Errorf("project %s not removed: %s", q.Project, strings.Join(refused, "; "))
	}
	if !q.Confirm && len(sessions)+len(worktrees) > 0 {
		var what []string
		if len(sessions) > 0 {
			s := fmt.Sprintf("%d active session(s) (%s), which removing stops", len(sessions), strings.Join(sessions, ", "))
			if len(midTurn) > 0 {
				s += fmt.Sprintf(" – %s mid-turn", strings.Join(midTurn, ", "))
			}
			what = append(what, s)
		}
		if len(worktrees) > 0 {
			what = append(what, fmt.Sprintf("%d workspace(s) not archived (%s), which stay on disk but leave every list", len(worktrees), strings.Join(worktrees, ", ")))
		}
		return nil, &api.Error{Code: api.CodeConfirm, Message: fmt.Sprintf("project %s has %s; confirm to remove it anyway", q.Project, strings.Join(what, " and "))}
	}
	// Every session stops before config.toml changes: a stop that fails
	// leaves the project in place, in every list, rather than hidden with
	// an agent still running.
	// What it stopped before a failure goes along as error.data: the
	// stopped agents stay stopped, and the person must learn which.
	res := api.ProjectRemoveResult{Project: q.Project}
	for _, s := range active {
		if err := d.stopForRemove(ctx, s); err != nil {
			if len(res.Stopped) > 0 {
				return res, fmt.Errorf("project %s not removed: %w (already stopped: %s)", q.Project, err, strings.Join(res.Stopped, ", "))
			}
			return nil, fmt.Errorf("project %s not removed: %w", q.Project, err)
		}
		res.Stopped = append(res.Stopped, s.ID)
	}
	table := "project." + q.Project
	err = config.Edit(d.opts.Layout.Config(), func(cfg []byte) ([]byte, error) {
		out, err := config.DeleteTablesText(cfg, table)
		if err != nil {
			return nil, err
		}
		parsed, err := config.Parse(out)
		if err != nil {
			return nil, err
		}
		if _, ok := parsed.Project[q.Project]; ok {
			return nil, fmt.Errorf("project %s is not all written as [%s] tables: edit config.toml by hand", q.Project, table)
		}
		// Its id leaves [sidebar] too, so adding it again does not bring back an old place.
		return config.RemoveFromSidebarText(out, q.Project)
	})
	if err != nil {
		if len(res.Stopped) > 0 {
			return res, fmt.Errorf("project %s not removed: %w (already stopped: %s)", q.Project, err, strings.Join(res.Stopped, ", "))
		}
		return nil, err
	}
	reloadErr := d.reload()
	res.Note = "its workspaces, worktrees and branches stay on disk; adding the project again with the same id brings them back"
	return res, reloadErr
}

// stopForRemove stops s under its workspace's lock, checked again there:
// it may have ended, or come to wait for an approval, since the caller
// looked.
func (d *Daemon) stopForRemove(ctx context.Context, s store.Session) error {
	unlock, err := d.sup.LockWorkspace(ctx, s.WorkspaceID)
	if err != nil {
		return err
	}
	defer unlock()
	if s, err = d.store.Session(s.ID); err != nil {
		return err
	}
	if s.EndedAt != 0 {
		return nil
	}
	if c := sessionCheck(s, true); c.Kind == "session" {
		return errors.New(c.Reason)
	}
	if err := d.stopForArchive(ctx, s, false); err != nil {
		return err
	}
	// held prompts would otherwise go out if the project comes back
	d.dropQueued(s, "")
	return nil
}

// editRepos edits the [[project.<id>.repo]] blocks; fn gets the repo
// names and blocks in file order.
func (d *Daemon) editRepos(id string, fn func(names, blocks []string) ([]string, error)) error {
	return d.editBlocks(id, "repo", "repos", func(p config.Project) int { return len(p.Repo) }, func(p config.Project, blocks []string) ([]string, error) {
		var names []string
		for _, r := range p.Repo {
			names = append(names, r.Name)
		}
		return fn(names, blocks)
	})
}

// editBlocks edits the [[project.<id>.<kind>]] blocks; fn gets the
// project as the file has it and the blocks in file order. count says how
// many the project has: a project whose entries are not all written as
// such blocks (an inline array) is refused rather than half-edited.
func (d *Daemon) editBlocks(id, kind, plural string, count func(config.Project) int, fn func(p config.Project, blocks []string) ([]string, error)) error {
	return config.Edit(d.opts.Layout.Config(), func(cfg []byte) ([]byte, error) {
		parsed, err := config.Parse(cfg)
		if err != nil {
			return nil, err
		}
		p, ok := parsed.Project[id]
		if !ok {
			return nil, noProject(id)
		}
		return config.EditBlocksText(cfg, "project."+id+"."+kind, "project."+id, func(blocks []string) ([]string, error) {
			if len(blocks) != count(p) {
				return nil, fmt.Errorf("the %s of project %s are not all written as [[project.%s.%s]] blocks: edit config.toml by hand", plural, id, id, kind)
			}
			return fn(p, blocks)
		})
	})
}

// harnessKey stores or removes a harness's API key in the keychain of the
// daemon's machine. The key goes nowhere else: not into the result, the
// log or a session's events.
func (d *Daemon) harnessKey(p json.RawMessage, store bool) (api.HarnessInfo, error) {
	var q api.HarnessKeyParams
	if err := api.Decode(p, &q); err != nil {
		return api.HarnessInfo{}, err
	}
	// Storing needs a configured harness; removing also works for a key
	// whose harness has left config.toml (but never touches other
	// accounts, like the forge token's).
	if _, ok := d.config().Harness[q.Name]; !ok && (store || !ids.ValidSlug(q.Name)) {
		return api.HarnessInfo{}, &api.Error{Code: api.CodeNotFound, Message: fmt.Sprintf("no harness %q", q.Name)}
	}
	if store {
		key := strings.TrimSpace(q.Key)
		if key == "" || strings.ContainsAny(key, "\r\n") {
			return api.HarnessInfo{}, &api.Error{Code: acp.CodeInvalidParams, Message: "the key must be one non-empty line"}
		}
		if err := d.keys.Set(harness.KeychainService, q.Name, key); err != nil {
			return api.HarnessInfo{}, err
		}
	} else if err := d.keys.Delete(harness.KeychainService, q.Name); err != nil && !errors.Is(err, keystore.ErrNotFound) {
		return api.HarnessInfo{}, fmt.Errorf("remove the key of %s: %v", q.Name, err)
	}
	d.keychainSeen.forget(keyStoredKey(q.Name))
	d.bus.Publish(bus.Event{Type: bus.ProjectChanged}) // other clients refetch harnesses
	return d.harnessInfo(q.Name), nil
}

// forgeToken stores or removes a forge's token and reports the forges'
// state with it. Storing one for a GitLab or Forgejo host the config does
// not list yet adds the host to it.
func (d *Daemon) forgeToken(ctx context.Context, p json.RawMessage, store bool) (api.ForgeStatusResult, error) {
	var q api.ForgeTokenParams
	if err := api.Decode(p, &q); err != nil {
		return api.ForgeStatusResult{}, err
	}
	host := strings.ToLower(strings.TrimSpace(q.Host))
	tok := strings.TrimSpace(q.Token)
	if store && (tok == "" || strings.ContainsAny(tok, "\r\n")) {
		return api.ForgeStatusResult{}, &api.Error{Code: acp.CodeInvalidParams, Message: "the token must be one non-empty line"}
	}
	acct, err := d.forgeAccount(q.Forge, host)
	if err != nil && store && host != "" && d.config().Forge.Kind(host) == "" {
		if err := d.addForgeHost(q.Forge, host); err != nil {
			return api.ForgeStatusResult{}, err
		}
		acct, err = d.forgeAccount(q.Forge, host)
	}
	if err != nil {
		return api.ForgeStatusResult{}, &api.Error{Code: acp.CodeInvalidParams, Message: err.Error()}
	}
	if store {
		if err := d.keys.Set(harness.KeychainService, acct.keychainAccount(), tok); err != nil {
			return api.ForgeStatusResult{}, err
		}
	} else if err := d.keys.Delete(harness.KeychainService, acct.keychainAccount()); err != nil && !errors.Is(err, keystore.ErrNotFound) {
		return api.ForgeStatusResult{}, err
	}
	// The token cache holds the account's last answer: a login or logout
	// must show at once, not within forgeTokenTTL.
	forgeTokens.drop(acct.tokenKey())
	d.bus.Publish(bus.Event{Type: bus.ProjectChanged}) // other clients refetch the forge status
	return d.forgeStatus(ctx, d.forgeAccounts()), nil
}

// addForgeHost adds a host to [forge.<kind>] hosts as a text edit; a
// config without the key gets the default host besides it, which it had
// so far.
func (d *Daemon) addForgeHost(kind, host string) error {
	hf, ok := d.config().Forge.Hosted(kind)
	if !ok {
		return &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("forge %s has no hosts to add (github, gitlab or forgejo; GitHub Enterprise: [forge.github] hosts and api_url)", kind)}
	}
	if hf.APIURL != "" {
		return &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("forge.%s has an api_url for one host – add %s to the config by hand", kind, host)}
	}
	// The list is read from the file inside the edit: a host added by hand
	// since the last reload, or by a concurrent call, stays.
	if err := d.editKeys(func(e *keyEdit) {
		cur, err := config.Parse(e.cfg)
		if err != nil {
			e.err = err
			return
		}
		ch, _ := cur.Forge.Hosted(kind)
		if slices.ContainsFunc(ch.Hosts, func(h string) bool { return strings.EqualFold(h, host) }) {
			return
		}
		e.set("forge."+kind, "hosts", append(slices.Clone(ch.Hosts), host))
	}); err != nil {
		return err
	}
	return d.reload()
}
