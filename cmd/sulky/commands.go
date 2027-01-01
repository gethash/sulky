package main

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/harness"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/supervisor"
)

// ---- status ----

func statusCmd() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{
		Use:   "status",
		Short: "Show the board: projects, workspaces and their sessions",
		Long: long("One row per workspace with its session's state, since when, harness and version, billing mode and " +
			"what happened last; pending approvals and conflicts between workspaces below."),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			var res api.StatusResult
			if err := call(api.MStatus, nil, &res); err != nil {
				return err
			}
			if asJSON {
				return printJSON(res)
			}
			printBoard(res)
			printConflicts(res.Conflicts)
			return nil
		},
	}
	jsonFlag(c, &asJSON)
	return c
}

func printBoard(res api.StatusResult) {
	if len(res.Rows) == 0 {
		fmt.Println("no projects – add one with `sulky project add <id> --repo <name>=<path>`")
		return
	}
	summary := map[string]api.ProjectSummary{}
	for _, p := range res.Projects {
		summary[p.ID] = p
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "WORKSPACE\tSTATE\tSINCE\tHARNESS\tAUTH\tSESSION\tLAST")
	var pending []store.Approval
	current := ""
	for _, r := range res.Rows {
		if r.Project.ID != current {
			current = r.Project.ID
			ps := summary[current]
			head := "■ " + r.Project.ID
			if r.Project.Name != r.Project.ID {
				head += " · " + r.Project.Name
			}
			fmt.Fprintf(tw, "%s\t%s\t\t\t\t\t%s\n", head, mark(ps.State), ps.Label)
		}
		ref := "  " + r.Workspace.Name
		if t := r.Workspace.Title; t != "" && t != r.Workspace.Name {
			ref += " · " + trunc(t, 30)
		}
		if r.Workspace.State == store.WSError || r.Workspace.State == store.WSSettingUp {
			// The workspace's own state comes first: no session can start
			// before its setup went through.
			state, last := attention.SetupFailed, "! "+r.Workspace.StateDetail
			if r.Workspace.State == store.WSSettingUp {
				state, last = "setting_up", ""
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t\t\t\t%s\n", ref, mark(state), ago(r.Workspace.StateSince), trunc(last, 70))
			if r.Session == nil || r.Session.EndedAt != 0 && !attention.InInbox(r.Session.State) {
				continue
			}
			ref = "    ↳ session" // a session that lives on while setup reruns
		}
		if r.Session == nil {
			fmt.Fprintf(tw, "%s\t  -\t\t\t\t\t\n", ref)
			continue
		}
		s := r.Session
		state := s.State
		if s.EndedAt != 0 && attention.InInbox(s.State) {
			state += " (ended)"
		}
		last := s.LastSummary
		if s.LastError != "" && (s.State == attention.Error || s.State == attention.RateLimited) {
			last = "! " + s.LastError
		}
		if s.State == attention.RateLimited && s.RateLimitResetsAt > 0 {
			last = "resets " + time.Unix(s.RateLimitResetsAt, 0).Format("15:04") + " " + last
			if s.PromptQueuedFor > 0 {
				last = "prompt queued · " + last
			}
		}
		if s.State == attention.External && s.ResumeHint != "" {
			last = "→ " + s.ResumeHint
		}
		hv := strings.TrimSpace(s.Harness + " " + harness.ShortVersion(s.AdapterVersion, s.HarnessVersion))
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", ref, mark(state), ago(s.StateSince), hv, s.AuthMode, s.ID, trunc(last, 70))
		pending = append(pending, r.Approvals...)
	}
	tw.Flush()
	if len(pending) > 0 {
		fmt.Println("\nwaiting for approval:")
		for _, a := range pending {
			fmt.Printf("  %s  [%s] %s  %s\n", a.ID, a.ToolKind, trunc(a.Title, 50), trunc(a.Detail, 60))
		}
		fmt.Println("  → sulky approve <id> [--always] | sulky deny <id>")
	}
}

func mark(state string) string {
	if attention.InInbox(state) || state == attention.SetupFailed {
		return "● " + state
	}
	return "  " + state
}

// ---- project ----

// projectAddFlags are the flags of `project add`.
type projectAddFlags struct {
	repos []string
	name  string
	agent projectAgentFlags
}

// projectAgentFlags are the agent settings a new project starts with, the
// flags `project add` and `project clone` share.
type projectAgentFlags struct {
	harness, model, mode, effort, branching string
	trailer                                 bool
}

// register adds the flags to c.
func (f *projectAgentFlags) register(c *cobra.Command) {
	c.Flags().StringVar(&f.harness, "harness", "", withDefault("the harness to run", "claude"))
	agentFlags(c, nil, &f.model, &f.mode, &f.effort, "the agent's")
	c.Flags().StringVar(&f.branching, "branching", "", "where new workspaces work: new, pick or direct (default: new)")
	c.Flags().BoolVar(&f.trailer, "commit-trailer", true, "add Assisted-by trailers to commits; =false for none")
}

// params is what the flags say; the commit trailer goes along only when it
// was given, so the daemon's default (on) stands otherwise.
func (f *projectAgentFlags) params(cmd *cobra.Command) api.ProjectAgent {
	a := api.ProjectAgent{Harness: f.harness, Model: f.model, Mode: f.mode, Effort: f.effort, Branching: f.branching}
	if cmd.Flags().Changed("commit-trailer") {
		a.CommitTrailer = &f.trailer
	}
	return a
}

func projectCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "project",
		Short: "Add, change and inspect projects",
		Long: long("A project is one or more git repos (or a plain folder) that workspaces are made from. " +
			"config.toml is the source of truth: these commands change it as text, so its comments survive, " +
			"and the daemon loads the change at once."),
	}
	var flags projectAddFlags
	add := &cobra.Command{
		Use:   "add <project> --repo <name>=<path>…",
		Short: "Add a project to config.toml and load it",
		Long: long("<project> is the new project's id. Each --repo names one repo and its folder; a relative path "+
			"is taken from here, ~ means the daemon's home. The project's main workspace works in these folders.",
			"--branching decides where new workspaces work: new (a worktree on a new branch, the default), pick "+
				"(a worktree on an existing branch) or direct (the project folder itself). --harness, --model, --mode "+
				"and --effort set what the project's sessions start with; `sulky project set` changes them later."),
		Example: examples(
			"sulky project add web --repo site=~/src/web",
			"sulky project add shop --repo api=~/src/shop-api --repo app=~/src/shop-app --harness opencode",
		),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runProjectAdd(cmd, args, &flags)
		},
	}
	add.Flags().StringArrayVar(&flags.repos, "repo", nil, "a repo as `name=path` (repeatable)")
	add.Flags().StringVar(&flags.name, "name", "", "the display name (default: the id)")
	flags.agent.register(add)
	ls := &cobra.Command{
		Use:   "ls",
		Short: "List projects in their order, with their groups",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			var ps []store.Project
			if err := call(api.MProjectList, nil, &ps); err != nil {
				return err
			}
			layout, err := currentLayout()
			if err != nil {
				return err
			}
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "ID\tNAME\tGROUP\tHARNESS\tMODEL\tMODE")
			for _, p := range ps {
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", p.ID, p.Name, groupOf(layout, p.ID), p.Harness, p.Model, p.Mode)
			}
			return tw.Flush()
		},
	}
	var yes bool
	rm := &cobra.Command{
		Use:   "rm <project>",
		Short: "Remove a project from config.toml",
		Long: long("Removes the project's [project.<id>] table and the tables under it. Worktrees and branches "+
			"stay: adding the project again with the same id brings its workspaces back.",
			"With an active session or a workspace not archived it asks first; --yes skips that. Its active sessions "+
				"are stopped, also mid-turn: nothing would show or end them once the project is gone. A session handed "+
				"off to your terminal or waiting for an approval refuses it until you reclaim or answer it."),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			q := api.ProjectRemoveParams{Project: args[0], Confirm: yes}
			var res api.ProjectRemoveResult
			err := call(api.MProjectRemove, q, &res)
			var ae *api.Error
			if errors.As(err, &ae) && ae.Code == api.CodeConfirm {
				if !term.IsTerminal(int(os.Stdin.Fd())) {
					return fmt.Errorf("%s (run again with --yes)", ae.Message)
				}
				fmt.Fprintf(os.Stderr, "%s\nRemove %s? [y/N] ", ae.Message, args[0])
				line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
				if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
					return errors.New("not removed")
				}
				q.Confirm = true
				err = call(api.MProjectRemove, q, &res)
			}
			if err != nil {
				return err
			}
			fmt.Printf("project %s removed from config.toml\n", res.Project)
			if len(res.Stopped) > 0 {
				fmt.Printf("stopped %s\n", strings.Join(res.Stopped, ", "))
			}
			if res.Note != "" {
				fmt.Println(res.Note)
			}
			return nil
		},
	}
	yesFlag(rm, &yes, "remove it without asking, stopping its active sessions and leaving workspaces not archived")
	reload := &cobra.Command{
		Use:   "reload",
		Short: "Reload config.toml",
		Long:  long("Needed only after editing config.toml by hand; the daemon also reloads it on SIGHUP."),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return call(api.MConfigReload, nil, nil)
		},
	}
	c.AddCommand(add, ls, rm, reload, projectMoveCmd(), projectGroupCmd(), projectCheckCmd(), projectShowCmd(), projectSetCmd(), projectBranchesCmd(), projectFetchCmd(), projectCloneCmd(), projectInspectCmd(), projectRepoCmd(), projectUsageCmd(), projectActivityCmd())
	return c
}

// runProjectAdd adds the project the arguments and flags describe to
// config.toml and loads it.
func runProjectAdd(cmd *cobra.Command, args []string, flags *projectAddFlags) error {
	p := api.ProjectAddParams{ID: args[0], Name: flags.name, ProjectAgent: flags.agent.params(cmd)}
	for _, r := range flags.repos {
		n, path, ok := strings.Cut(r, "=")
		if !ok {
			return fmt.Errorf("--repo must be <name>=<path>, got %q", r)
		}
		p.Repos = append(p.Repos, api.ProjectRepo{Name: n, Path: clientPath(path)})
	}
	if len(p.Repos) == 0 {
		return fmt.Errorf("at least one --repo <name>=<path> required")
	}
	var res store.Project
	if err := call(api.MProjectAdd, p, &res); err != nil {
		return err
	}
	fmt.Printf("project %s added (harness %s); main workspace: %s/main\n", res.ID, res.Harness, res.ID)
	// What `project check` warns about is said now, not at the first
	// workspace that fails (a repo without commits); the project is
	// added either way.
	var fs []struct{ Repo, Level, Message string } // harness.Finding; --harness shadows the package
	if call(api.MProjectCheck, api.WorkspaceRef{Workspace: res.ID}, &fs) == nil {
		for _, f := range fs {
			if f.Level == "warn" {
				fmt.Printf("! %s: %s\n", cmp.Or(f.Repo, res.ID), f.Message)
			}
		}
	}
	return nil
}

// clientPath makes a relative path absolute here, where it was typed;
// "~" is left for the daemon, whose home it means (also over an SSH
// socket forward).
func clientPath(p string) string {
	if p == "" || filepath.IsAbs(p) || p == "~" || strings.HasPrefix(p, "~/") {
		return p
	}
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}

func projectShowCmd() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{
		Use:   "show <project>",
		Short: "Show a project's settings",
		Long:  long("As config.toml has them, with the rules and MCP servers; MCP env and headers as names only, secrets in an MCP URL or command hidden."),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var pc api.ProjectConfig
			if err := call(api.MProjectConfig, api.ProjectRef{Project: args[0]}, &pc); err != nil {
				return err
			}
			if asJSON {
				return printJSON(pc)
			}
			printProjectConfig(pc)
			return nil
		},
	}
	jsonFlag(c, &asJSON)
	return c
}

func printProjectConfig(pc api.ProjectConfig) {
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	row := func(k, v string) {
		if v != "" {
			fmt.Fprintf(tw, "%s\t%s\n", k, v)
		}
	}
	row("project", pc.ID)
	row("name", pc.Name)
	row("harness", pc.Harness)
	row("model", pc.Model)
	row("mode", pc.Mode)
	row("stop", pc.DefaultStop)
	row("effort", pc.Effort)
	approvals := cmp.Or(pc.Approvals, "harness")
	if pc.Guarded {
		approvals += " (guarded)"
	}
	row("approvals", approvals)
	row("copy_files", strings.Join(pc.CopyFiles, ", "))
	for _, k := range []struct{ name, script string }{{"setup", pc.Setup}, {"run", pc.Run}, {"teardown", pc.Teardown}} {
		row(k.name, strings.ReplaceAll(strings.TrimSpace(k.script), "\n", " ⏎ "))
	}
	row("notify", strconv.FormatBool(pc.Notify))
	row("commit_trailer", strconv.FormatBool(pc.CommitTrailer))
	row("branching", pc.Branching)
	if pc.ArchiveLanded != "" { // "" from a daemon before the key
		row("archive_landed", pc.ArchiveLanded)
	}
	if pc.NoGit {
		row("git", "none: every workspace works in the project folder")
	}
	if pc.AgentPRs != "" { // a daemon before sulky's agent tools says nothing about them
		row("sulky_tools", strconv.FormatBool(pc.SulkyTools))
		row("agent_prs", pc.AgentPRs)
		row("agent_workspaces", pc.AgentWorkspaces) // "" from a daemon before it
		if pc.AgentWorkspaces == "start" {
			limit := strconv.Itoa(pc.MaxAgentWorkspaces)
			if pc.MaxAgentWorkspaces == 0 {
				limit = "0 (no limit)"
			}
			row("max_agent_workspaces", limit)
		}
	}
	for _, r := range pc.Repos {
		row("repo "+r.Name, strings.TrimSpace(r.Path+" "+r.DefaultBranch))
	}
	for _, m := range pc.MCP {
		what := cmp.Or(m.URL, strings.Join(m.Command, " "))
		if keys := append(append([]string{}, m.EnvKeys...), m.HeaderKeys...); len(keys) > 0 {
			what += "  (secrets: " + strings.Join(keys, ", ") + ")"
		}
		row("mcp "+m.Name, what)
	}
	for _, r := range pc.Policies {
		row(fmt.Sprintf("policy %d", r.Index), policyText(r))
	}
	tw.Flush()
	if pc.AgentWorkspaces == "start" && pc.Approvals == "ask" {
		// The daemon decides per harness; say why a start may still wait.
		fmt.Println("note: with approvals = \"ask\", an agent whose tools run without asking (OpenCode) still proposes its workspaces")
	}
	if pc.Note != "" {
		fmt.Println("note:", pc.Note)
	}
}

// policyText is one rule in a line: "allow execute ^npm test".
func policyText(r api.PolicyRule) string {
	parts := []string{r.Action, cmp.Or(r.Kind, "any")}
	if r.Command != "" {
		parts = append(parts, "command "+r.Command)
	}
	if r.Path != "" {
		parts = append(parts, "path "+r.Path)
	}
	if r.Tool != "" {
		parts = append(parts, "tool "+r.Tool)
	}
	if r.AllowCompound {
		parts = append(parts, "(compound allowed)")
	}
	if r.Name != "" {
		parts = append(parts, fmt.Sprintf("“%s”", r.Name))
	}
	return strings.Join(parts, " ")
}

// projectKeys are the keys `project set` changes; the rest of a project
// (repos, policies, MCP) has commands or stays in config.toml.
var projectKeys = []string{"name", "harness", "model", "mode", "stop", "effort", "approvals", "copy_files", "setup", "run", "teardown", "notify", "commit_trailer", "sulky_tools", "agent_prs", "agent_workspaces", "max_agent_workspaces", "branching", "archive_landed"}

func projectSetCmd() *cobra.Command {
	var yes bool
	c := &cobra.Command{
		Use:   "set <project> <key>=<value>…",
		Short: "Change a project's settings in config.toml",
		Long: long("Keys: "+strings.Join(projectKeys, ", ")+". <key>= with nothing after it removes the key.",
			"copy_files takes a comma-separated list; notify, commit_trailer and sulky_tools true or false; "+
				"agent_prs propose or open; agent_workspaces propose, start or off (whether agents start workspaces on other "+
				"harnesses: propose waits in the inbox, start does it at once, off hides the tools); "+
				"max_agent_workspaces a number (default 3, 0 for no limit: how many workspaces an agent starts at once "+
				"under start before the next one waits in the inbox); branching new, pick or direct (where new workspaces work); "+
				"archive_landed never (the default), now or an age such as 1d or 36h (the daemon archives a workspace "+
				"whose work has landed once it has rested that long; it never stops an agent).",
			"Running sessions keep their settings until they are started again or reclaimed. Ending "+
				"approvals = \"ask\" needs --yes; a project that asks cannot default to a mode that does not."),
		Example: examples(
			"sulky project set web effort=low copy_files=.env,config/local.yml",
			"sulky project set web model=",
		),
		Args: cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			q := api.ProjectUpdateParams{Project: args[0]}
			for _, kv := range args[1:] {
				k, v, ok := strings.Cut(kv, "=")
				if !ok {
					return fmt.Errorf("%q: expected <key>=<value>", kv)
				}
				v = strings.TrimSpace(v)
				str := func() *string { return &v }
				switch k {
				case "name":
					q.Name = str()
				case "harness":
					q.Harness = str()
				case "model":
					q.Model = str()
				case "mode":
					q.Mode = str()
				case "stop":
					q.DefaultStop = str()
				case "effort":
					q.Effort = str()
				case "approvals":
					q.Approvals = str()
				case "setup":
					q.Setup = str()
				case "run":
					q.Run = str()
				case "teardown":
					q.Teardown = str()
				case "copy_files":
					list := []string{} // [] removes the key; null would leave it
					for _, f := range strings.Split(v, ",") {
						if f = strings.TrimSpace(f); f != "" {
							list = append(list, f)
						}
					}
					q.CopyFiles = &list
				case "agent_prs":
					q.AgentPRs = str()
				case "agent_workspaces":
					q.AgentWorkspaces = str()
				case "max_agent_workspaces":
					n := -1 // removes the key
					if v != "" {
						var err error
						if n, err = strconv.Atoi(v); err != nil || n < 0 {
							return fmt.Errorf("max_agent_workspaces must be a number, 0 (no limit) or more")
						}
					}
					q.MaxAgentWorkspaces = &n
				case "branching":
					q.Branching = str()
				case "archive_landed":
					q.ArchiveLanded = str()
				case "notify", "commit_trailer", "sulky_tools":
					b, err := strconv.ParseBool(v)
					if err != nil {
						return fmt.Errorf("%s must be true or false", k)
					}
					switch k {
					case "notify":
						q.Notify = &b
					case "commit_trailer":
						q.CommitTrailer = &b
					default:
						q.SulkyTools = &b
					}
				default:
					return fmt.Errorf("unknown key %q (keys: %s)", k, strings.Join(projectKeys, ", "))
				}
			}
			q.Confirm = yes
			var pc api.ProjectConfig
			if err := call(api.MProjectUpdate, q, &pc); err != nil {
				var ae *api.Error
				if errors.As(err, &ae) && ae.Code == api.CodeConfirm {
					return fmt.Errorf("%s (run again with --yes)", ae.Message)
				}
				return err
			}
			printProjectConfig(pc)
			return nil
		},
	}
	yesFlag(c, &yes, "confirm a change that stops approval requests (approvals = \"ask\")")
	return c
}

func projectRepoCmd() *cobra.Command {
	c := &cobra.Command{Use: "repo", Short: "Add or remove a project's repos"}
	var branch string
	add := &cobra.Command{
		Use:   "add <project> <name>=<path>",
		Short: "Add a repo to a project",
		Long: long("New workspaces get it, the main workspace at once; workspaces made before keep the repos " +
			"they were created with."),
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			n, path, ok := strings.Cut(args[1], "=")
			if !ok {
				return fmt.Errorf("expected <name>=<path>, got %q", args[1])
			}
			var pc api.ProjectConfig
			if err := call(api.MProjectAddRepo, api.ProjectAddRepoParams{Project: args[0], Repo: api.ProjectRepo{Name: n, Path: clientPath(path), DefaultBranch: branch}}, &pc); err != nil {
				return err
			}
			printProjectConfig(pc)
			return nil
		},
	}
	add.Flags().StringVar(&branch, "branch", "", "the repo's default branch (default: its current branch)")
	rm := &cobra.Command{
		Use:   "rm <project> <repo>",
		Short: "Remove a repo from a project",
		Long:  long("Workspaces that have it keep their worktree of it until they are archived."),
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			var pc api.ProjectConfig
			if err := call(api.MProjectRemoveRepo, api.ProjectRemoveRepoParams{Project: args[0], Name: args[1]}, &pc); err != nil {
				return err
			}
			printProjectConfig(pc)
			return nil
		},
	}
	c.AddCommand(add, rm)
	return c
}

// ---- workspaces ----

func wsCmd() *cobra.Command {
	c := &cobra.Command{
		Use:     "ws",
		Aliases: []string{"workspace"},
		Short:   "Create, inspect, commit and archive workspaces",
		Long: long("A workspace is one task in a project: a worktree on a new branch, a worktree on an existing "+
			"branch, or the project folder itself, with its ports, terminals and sessions.",
			"<workspace> is <project>/<name>, or <project> alone for the project's main workspace, which works "+
				"in the project's own folders."),
	}
	c.AddCommand(wsNewCmd())
	var archived bool
	var before int64
	var limit int
	ls := &cobra.Command{
		Use:   "ls [<project>]",
		Short: "List workspaces",
		Long: long("With title, kind, state, port, path and each repo's branch, changes, position against its base "+
			"and pull request; all projects, or one.",
			"A workspace an agent started says by whom: “↳ <project>/<workspace>” after its title.",
			"--archived lists the archived workspaces instead, the most recently archived first, with their id "+
				"and each branch's status (kept, deleted or unknown). Their history stays readable by that id (`sulky ws "+
				"sessions`, `sulky ws diff`), and `sulky ws restore` brings one back."),
		Example: examples(
			"sulky ws ls web",
			"sulky ws ls web --archived",
		),
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p := api.WorkspaceListParams{Archived: archived}
			if len(args) == 1 {
				p.Project = args[0]
			}
			if archived {
				p.Before, p.Limit = before, limit
				return listArchived(p, args)
			}
			var wss []store.Workspace
			if err := call(api.MWorkspaceList, p, &wss); err != nil {
				return err
			}
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "WORKSPACE\tTITLE\tKIND\tSTATE\tPORT\tPATH\tREPOS")
			for _, w := range wss {
				var rs []string
				for _, r := range w.Repos {
					s := strings.TrimPrefix(r.RepoID, w.ProjectID+"/")
					if r.Branch != "" {
						s += "@" + r.Branch
					} else if w.Kind != "main" {
						s += " (no worktree)"
					}
					if r.Changed > 0 {
						s += fmt.Sprintf(" +%d −%d", r.Added, r.Deleted)
					}
					if pos := position(r.Ahead, r.Behind, r.BehindOrigin); pos != "" {
						s += " (" + pos + ")"
					}
					if r.PRNumber > 0 {
						s += fmt.Sprintf(" PR #%d %s", r.PRNumber, r.PRState)
					}
					rs = append(rs, s)
				}
				port := ""
				if w.PortBase > 0 {
					port = strconv.Itoa(w.PortBase)
				}
				state := w.State
				if w.StateDetail != "" {
					state += ": " + w.StateDetail
				}
				title := trunc(w.Title, 40)
				if w.SpawnedByWorkspace != "" { // started by an agent: say whose
					title = strings.TrimSpace(title + " ↳ " + w.SpawnedByWorkspace)
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", w.Ref(), title, w.Kind, state, port, w.Path, strings.Join(rs, ", "))
			}
			return tw.Flush()
		},
	}
	ls.Flags().BoolVar(&archived, "archived", false, "list the archived workspaces instead")
	ls.Flags().Int64Var(&before, "before", 0, "with --archived: only those archived before this `time` (unix ms, as the hint under a full page prints it)")
	ls.Flags().IntVar(&limit, "limit", 0, "with --archived: at most this many (default 50)")
	c.AddCommand(ls, wsRenameCmd(), wsSessionsCmd(), wsSetupCmd(), wsRunCmd(), wsTermCmd(), wsOpenCmd(), wsFilesCmd(), wsCatCmd(), wsGetCmd(), wsDiffCmd(), wsArchiveCmd(),
		wsRestoreCmd(), wsPurgeCmd(), wsCommitCmd(), wsPushCmd(), wsPRCmd(), wsPruneCmd())
	return c
}

func startSession(ref, harnessName, model, mode, effort, prompt string, plan *attachPlan) error {
	atts, prompt, err := plan.send(ref, prompt)
	if err != nil {
		return err
	}
	var s store.Session
	if err := call(api.MSessionStart, api.SessionStartParams{Workspace: ref, Harness: harnessName, Model: model, Mode: mode, Effort: effort, Prompt: prompt, Attachments: atts}, &s); err != nil {
		return err
	}
	printStarted(ref, s)
	return nil
}

// printStarted says which session runs in the workspace and how.
func printStarted(ref string, s store.Session) {
	fmt.Printf("session %s started in %s (%s %s, %s", s.ID, ref, s.Harness, harness.ShortVersion(s.AdapterVersion, s.HarnessVersion), s.AuthMode)
	for _, kv := range [][2]string{{"model", s.Model}, {"mode", s.Mode}, {"stop", s.Stop}, {"effort", s.Effort}} {
		if kv[1] != "" {
			fmt.Printf(", %s %s", kv[0], kv[1])
		}
	}
	fmt.Println(")")
	if s.ResumeHint != "" {
		fmt.Printf("  resume outside sulky: %s\n", s.ResumeHint)
	}
	for _, w := range s.Warnings {
		fmt.Fprintf(os.Stderr, "  ! %s\n", w)
	}
}

// ---- sessions ----

func sessionCmd() *cobra.Command {
	c := &cobra.Command{
		Use:     "s",
		Aliases: []string{"session"},
		Short:   "Start, prompt, follow and stop agent sessions",
		Long: long("A session is one run of an agent in a workspace. <target> names it: a session id, or a "+
			"<workspace> (<project>/<name>, or <project> for its main workspace) for that workspace's newest session.",
			"`sulky s options` shows what the agent offers for --model, --mode and --effort."),
	}
	c.AddCommand(sessionStartCmd(), sessionPromptCmd(), sessionQueueCmd(), sessionUnqueueCmd(), sessionRequeueCmd(), sessionCommandsCmd(), sessionAttachCmd(), sessionShowCmd(), sessionHandoffCmd(), sessionReclaimCmd(), sessionTurnsCmd(), sessionForkCmd(), sessionSubagentsCmd(), sessionOptionsCmd(), sessionSetCmd(),
		sessionCancelCmd(),
		sessionActionCmd("stop", "Stop a session's agent", long("Ends the harness process; the session's history stays. "+
			"On a session that has already ended, it dismisses the session from the inbox."), api.MSessionStop))
	return c
}

func sessionStartCmd() *cobra.Command {
	var harness, model, mode, effort string
	var startAttach []string
	start := &cobra.Command{
		Use:   "start <workspace> [<prompt>…]",
		Short: "Start a new session in a workspace",
		Long: long("The words after <workspace> are the first prompt. Only one agent runs in a workspace at a " +
			"time; `sulky s reclaim` brings an ended session back instead."),
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			plan, err := planAttachmentsFor(startAttach)
			if err != nil {
				return err
			}
			defer plan.close()
			return startSession(args[0], harness, model, mode, effort, strings.Join(args[1:], " "), plan)
		},
	}
	agentFlags(start, &harness, &model, &mode, &effort, "the project's")
	attachFlag(start, &startAttach)
	return start
}

func sessionPromptCmd() *cobra.Command {
	var promptAttach []string
	var afterReset, afterTurn, releaseHeld bool
	prompt := &cobra.Command{
		Use:   "prompt <target> [<text>…]",
		Short: "Send a message to a session",
		Long: long("Text that starts with /<name> runs the agent's slash command (`sulky s commands` lists them).",
			"--attach sends files and images along: a file inside the workspace as a link, an image as an image, "+
				"a text file outside it embedded. To a daemon on another machine (--socket) a picture or text "+
				"that fits goes as content; any other file, and a folder (as one .tar), is uploaded to the "+
				"workspace's .sulky/uploads first and the agent gets a link to it.",
			"While the session is rate limited, --after-reset holds the message back and sends it when the limit "+
				"ends; while a turn runs, --after-turn sends it when the turn ends. Held messages wait in a queue "+
				"per session that survives daemon restarts: `sulky s queue` lists it.",
			"--release-held sends despite the rate limit, but after the messages held for its end: the first "+
				"goes out now, the others and then this one each when the turn before ends."),
		Example: examples(
			`sulky s prompt web/fix-login "add a test for the error case"`,
			"sulky s prompt web/fix-login /review",
			`sulky s prompt web/fix-login --attach screenshot.png "the button overlaps the field here"`,
			`sulky s prompt web/fix-login --after-turn "then update the changelog"`,
		),
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			plan, err := planAttachmentsFor(promptAttach)
			if err != nil {
				return err
			}
			defer plan.close()
			atts, text, err := plan.send(args[0], strings.Join(args[1:], " "))
			if err != nil {
				return err
			}
			var s store.Session
			if err := call(api.MSessionPrompt, api.SessionPromptParams{Target: target(args[0]), Text: text, Attachments: atts, AfterReset: afterReset, AfterTurn: afterTurn, ReleaseHeld: releaseHeld}, &s); err != nil {
				return err
			}
			// Held, it went to the end of the list.
			n := len(s.PromptsQueued)
			if n == 0 || (!afterReset && !afterTurn && !releaseHeld) {
				return nil
			}
			q, line := s.PromptsQueued[n-1], ""
			if n > 1 {
				line = fmt.Sprintf(", behind %d more", n-1)
			}
			drop := fmt.Sprintf("sulky s unqueue %s %s drops it", args[0], q.ID)
			if q.After == api.QueueAfterReset {
				fmt.Printf("held back until %s, when the rate limit has ended%s (%s)\n", time.Unix(q.QueuedFor, 0).Format("15:04"), line, drop)
			} else {
				fmt.Printf("held back until the turn ends%s (%s)\n", line, drop)
			}
			return nil
		},
	}
	attachFlag(prompt, &promptAttach)
	prompt.Flags().BoolVar(&afterReset, "after-reset", false, "while the session is rate limited, send it when the limit ends")
	prompt.Flags().BoolVar(&afterTurn, "after-turn", false, "while a turn runs, send it when the turn ends")
	prompt.Flags().BoolVar(&releaseHeld, "release-held", false, "send despite the rate limit, after the messages held for its end")
	prompt.MarkFlagsMutuallyExclusive("after-reset", "release-held")
	prompt.MarkFlagsMutuallyExclusive("after-turn", "release-held")
	return prompt
}

func sessionUnqueueCmd() *cobra.Command {
	unqueue := &cobra.Command{
		Use:   "unqueue <target> [<held-id>]",
		Short: "Drop a held-back message",
		Long:  long("Without an id the first one goes; `sulky s queue` lists the ids."),
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			p := api.SessionUnqueueParams{Target: target(args[0])}
			if len(args) > 1 {
				p.ID = args[1]
			}
			if err := call(api.MSessionUnqueue, p, nil); err != nil {
				return err
			}
			fmt.Println("dropped")
			return nil
		},
	}
	return unqueue
}

func sessionQueueCmd() *cobra.Command {
	queue := &cobra.Command{
		Use:   "queue <target>",
		Short: "List the held-back messages in the order they go out",
		Long: long("Messages sent with --after-reset or --after-turn wait here, each with its id, until the rate " +
			"limit or the turn ends."),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var s store.Session
			if err := call(api.MSessionGet, target(args[0]), &s); err != nil {
				return err
			}
			printQueue(s)
			return nil
		},
	}
	return queue
}

func sessionRequeueCmd() *cobra.Command {
	var requeueText, requeueBefore string
	var requeueLast bool
	requeue := &cobra.Command{
		Use:   "requeue <target> <held-id>",
		Short: "Change or move a held-back message",
		Long:  long("--text replaces the message's text; --before moves it before another held message, --last to the end."),
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			p := api.SessionRequeueParams{Target: target(args[0]), ID: args[1]}
			if cmd.Flags().Changed("text") {
				p.Text = &requeueText
			}
			switch {
			case requeueLast && requeueBefore != "":
				return fmt.Errorf("--before and --last exclude each other")
			case requeueLast:
				p.Before = new(string)
			case requeueBefore != "":
				p.Before = &requeueBefore
			}
			if p.Text == nil && p.Before == nil {
				return fmt.Errorf("nothing to change: give --text, --before or --last")
			}
			var s store.Session
			if err := call(api.MSessionRequeue, p, &s); err != nil {
				return err
			}
			printQueue(s)
			return nil
		},
	}
	requeue.Flags().StringVar(&requeueText, "text", "", "the message's new text")
	requeue.Flags().StringVar(&requeueBefore, "before", "", "move it before the held message with this `held-id`")
	requeue.Flags().BoolVar(&requeueLast, "last", false, "move it to the end")
	return requeue
}

func sessionCommandsCmd() *cobra.Command {
	commands := &cobra.Command{
		Use:   "commands <target>",
		Short: "List the agent's slash commands and skills",
		Long:  long("Run one with `sulky s prompt <target> /<name> …`."),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var v api.SessionCommandsResult
			if err := call(api.MSessionCommands, target(args[0]), &v); err != nil {
				return err
			}
			if len(v.Commands) == 0 {
				fmt.Println("the agent offers no commands")
				return nil
			}
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			for _, c := range v.Commands {
				name := "/" + c.Name
				if c.Hint != "" {
					name += " <" + c.Hint + ">"
				}
				fmt.Fprintf(tw, "%s\t%s\n", trunc(name, 36), trunc(strings.Join(strings.Fields(c.Description), " "), 90))
			}
			return tw.Flush()
		},
	}
	return commands
}

// sessionActionCmd calls a method on a session that answers with the
// session and prints its id.
func sessionActionCmd(use, short, long, method string) *cobra.Command {
	return &cobra.Command{
		Use: use + " <target>", Short: short, Long: long, Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var s store.Session
			if err := call(method, target(args[0]), &s); err != nil {
				return err
			}
			fmt.Printf("%s: %s\n", use, s.ID)
			return nil
		},
	}
}

func sessionShowCmd() *cobra.Command {
	show := &cobra.Command{
		Use:   "show <target>",
		Short: "Print a session's details as JSON",
		Long: long("State, harness and version, model, mode, effort, billing mode, context fill, cost, title " +
			"and last error, as the API has them."),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var s store.Session
			if err := call(api.MSessionGet, target(args[0]), &s); err != nil {
				return err
			}
			return printJSON(s)
		},
	}
	return show
}

func sessionAttachCmd() *cobra.Command {
	var history int
	var subagent string
	attach := &cobra.Command{
		Use:   "attach <target>",
		Short: "Follow a session live",
		Long: long("Prints the latest events, then each new one as it comes; subagents show as ◇ with their calls "+
			"indented. Ctrl-C detaches, the session keeps running.",
			"With --subagent it prints only that subagent's task, entries and report, and stops."),
		Example: examples(
			"sulky s attach web/fix-login",
			"sulky s attach web --history 200",
		),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if subagent != "" {
				return printSubagentTranscript(target(args[0]), subagent, history)
			}
			return attachSession(target(args[0]), history)
		},
	}
	attach.Flags().IntVar(&history, "history", 40, "how many past events to show first")
	subagentFlag(attach, &subagent)
	return attach
}

func sessionHandoffCmd() *cobra.Command {
	var wait time.Duration
	handoff := &cobra.Command{
		Use:   "handoff <target>",
		Short: "Hand a session over to continue it outside sulky",
		Long: long("Waits for the current turn to end, then prints the command that resumes the session in a " +
			"terminal or VS Code. sulky sends it nothing until `sulky s reclaim` takes it back. For a daemon on another " +
			"machine the command runs there; where SULKY_SSH_HOST names its SSH host, the line that runs it from here is printed too."),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := client()
			if err != nil {
				return err
			}
			defer c.Close()
			ctx, cancel := context.WithTimeout(context.Background(), wait)
			defer cancel()
			var res supervisor.HandoffResult
			fmt.Fprintln(os.Stderr, "waiting for the turn to end …")
			if err := c.Call(ctx, api.MSessionHandoff, target(args[0]), &res); err != nil {
				return err
			}
			fmt.Printf("session %s handed off – sulky will not touch it until `sulky s reclaim %s`\ncontinue with:\n  %s\n", res.Session.ID, args[0], res.ResumeHint)
			if res.Note != "" {
				fmt.Println("note: " + res.Note)
			}
			if remote, err := daemonRemote(); err == nil && remote {
				fmt.Println(handoffFromHere(os.Getenv(sshHostEnv), res.ResumeHint))
			}
			return nil
		},
	}
	handoff.Flags().DurationVar(&wait, "wait", 30*time.Minute, "how long to wait for the current turn to end")
	return handoff
}

func sessionReclaimCmd() *cobra.Command {
	reclaim := &cobra.Command{
		Use:   "reclaim <target>",
		Short: "Take a handed-off or ended session back into sulky",
		Long: long("Also a stopped or crashed one. The conversation comes back where the agent can resume or load it. " +
			"Only a workspace's newest session can be reclaimed; an earlier one can be forked (`sulky s fork`)."),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var res supervisor.ReclaimResult
			if err := call(api.MSessionReclaim, target(args[0]), &res); err != nil {
				return err
			}
			how := res.Note
			switch {
			case res.How == supervisor.ReclaimResume:
				how = "conversation resumed"
			case res.Restored:
				how = "conversation restored via session/load"
			}
			fmt.Printf("session %s reclaimed (%s)\n", res.Session.ID, how)
			return nil
		},
	}
	return reclaim
}

func sessionTurnsCmd() *cobra.Command {
	turns := &cobra.Command{
		Use:   "turns <target>",
		Short: "List a session's finished turns",
		Long: long("Each with its seq (what `sulky ws diff --turn` and `sulky s fork --turn` take), start, length, " +
			"tool calls, files, context fill and cost."),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var res api.SessionContextHistoryResult
			if err := call(api.MSessionContextHistory, target(args[0]), &res); err != nil {
				return err
			}
			if len(res.Turns) == 0 {
				fmt.Println("no finished turns yet")
			}
			for i, t := range res.Turns {
				line := fmt.Sprintf("%3d  seq %-6d", i+1, t.Seq)
				if t.StartedAt > 0 {
					line += fmt.Sprintf("  %s  %-6s", time.UnixMilli(t.StartedAt).Format("15:04"), time.Duration(t.TS-t.StartedAt)*time.Millisecond/time.Second*time.Second)
				}
				line += fmt.Sprintf("  %d tools, %d files", t.Tools, t.Files)
				if t.ContextSize > 0 {
					line += fmt.Sprintf("  context %d%%", t.ContextUsed*100/t.ContextSize)
				}
				if t.Cost > 0 {
					line += fmt.Sprintf("  %.2f %s", t.Cost, t.CostCurrency)
				}
				fmt.Println(line)
			}
			return nil
		},
	}
	return turns
}

func target(arg string) api.Target { return api.Target{Workspace: arg} }

// sessionCancelCmd cancels a session's turn, or with --subagent one
// subagent while the agent goes on.
func sessionCancelCmd() *cobra.Command {
	var subagent string
	c := &cobra.Command{
		Use:   "cancel <target>",
		Short: "Cancel a session's current turn",
		Long: long("Cancels the session's turn and answers its open approvals cancelled.",
			"With --subagent only that subagent stops, with its own approvals; the agent's turn goes on. Only "+
				"where the agent offers it (Claude): `sulky s subagents --json` says cancellable."),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var s store.Session
			if subagent != "" {
				if err := call(api.MSessionCancelSubagent, api.SessionCancelSubagentParams{Target: target(args[0]), Subagent: subagent}, &s); err != nil {
					return err
				}
				fmt.Printf("cancel: subagent %s of %s\n", subagent, s.ID)
				return nil
			}
			if err := call(api.MSessionCancel, target(args[0]), &s); err != nil {
				return err
			}
			fmt.Printf("cancel: %s\n", s.ID)
			return nil
		},
	}
	subagentFlag(c, &subagent)
	return c
}

// sessionForkCmd rewinds a session over session.fork: a new session
// continues the conversation after a turn, the old one is stopped and
// kept. With --files the working tree goes back too; the daemon says
// what that replaces and wants --yes for it.
func sessionForkCmd() *cobra.Command {
	var q api.SessionForkParams
	c := &cobra.Command{
		Use:   "fork <target>",
		Short: "Continue a session in a new one after an earlier turn",
		Long: long("A new session continues the conversation after the turn given by --turn (its seq, as "+
			"`sulky s turns` lists it; without it, the whole session). The old session is stopped and kept.",
			"--before-first goes back to before the first turn instead: a new run starts with the same agent, "+
				"model, mode and effort, without the conversation.",
			"--files also puts the working tree back to the snapshot taken when that turn ended (with "+
				"--before-first: before the first prompt went out); what the files hold now stays in a new workspace "+
				"<name>-before-rewind. sulky says what it replaces first and goes ahead only with --yes. --files-only "+
				"restores the files and leaves the conversation alone."),
		Example: examples(
			"sulky s turns web/fix-login",
			"sulky s fork web/fix-login --turn 42",
			"sulky s fork web/fix-login --turn 42 --files --yes",
			"sulky s fork web/fix-login --before-first --files --yes",
		),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			q.Target = target(args[0])
			if q.BeforeFirst && q.AfterTurn != 0 {
				return errors.New("--before-first and --turn exclude each other: give one")
			}
			if (q.Files || q.FilesOnly) && q.AfterTurn == 0 && !q.BeforeFirst {
				return errors.New("--files needs --turn (the turn whose end the files go back to, its seq as in `sulky s turns`) or --before-first")
			}
			var res api.SessionForkResult
			if err := call(api.MSessionFork, q, &res); err != nil {
				var ae *api.Error
				if errors.As(err, &ae) && ae.Code == api.CodeConfirm && !q.Confirm {
					return fmt.Errorf("%s – add --yes", strings.TrimSuffix(ae.Message, " – confirm to go ahead"))
				}
				return err
			}
			if res.Session != nil {
				how := map[string]string{api.ForkMethodTurn: "forked by the agent", api.ForkMethodWhole: "the agent forked the whole session",
					api.ForkMethodTranscript: "the transcript went into its first prompt", api.ForkMethodNew: "a new run, before the first turn"}[res.Method]
				fmt.Printf("session %s continues %s (%s)\n", res.Session.ID, args[0], cmp.Or(how, res.Method))
			}
			if res.Workspace != nil {
				n := 0
				for _, files := range res.Restored {
					n += len(files)
				}
				fmt.Printf("restored %d files; what they held before is in workspace %s\n", n, res.Workspace.Ref())
			}
			if res.Note != "" {
				fmt.Fprintf(os.Stderr, "  ! %s\n", res.Note)
			}
			return nil
		},
	}
	c.Flags().Int64Var(&q.AfterTurn, "turn", 0, "the last turn the fork keeps, by its `seq` from sulky s turns (0: the whole session)")
	c.Flags().BoolVar(&q.BeforeFirst, "before-first", false, "go back to before the first turn: a new run with the same agent, model, mode and effort")
	c.Flags().BoolVar(&q.Files, "files", false, "also restore the working tree to the snapshot taken when that turn ended")
	c.Flags().BoolVar(&q.FilesOnly, "files-only", false, "only restore the files; the conversation stays")
	yesFlag(c, &q.Confirm, "go ahead with restoring the files")
	return c
}

func attachSession(t api.Target, history int) error {
	c, err := client()
	if err != nil {
		return err
	}
	defer c.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	var s store.Session
	if err := c.Call(ctx, api.MSessionGet, t, &s); err != nil {
		return err
	}
	if err := c.Call(ctx, api.MSubscribe, api.SubscribeParams{Topics: []string{"session:" + s.ID}}, nil); err != nil {
		return err
	}
	var hist api.SessionTranscriptResult
	if err := c.Call(ctx, api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Session: s.ID}, Limit: history}, &hist); err != nil {
		return err
	}
	fmt.Printf("── session %s · %s · %s · since %s ──\n", s.ID, s.Harness, s.State, ago(s.StateSince))
	p := &printer{}
	for _, e := range hist.Entries {
		p.entry(e)
	}
	p.flush()
	lastSeq := hist.LastSeq
	if s.EndedAt != 0 {
		fmt.Printf("(session ended: %s)\n", s.State)
		return nil
	}
	for {
		select {
		case <-ctx.Done():
			p.flush()
			fmt.Println("\ndetached")
			return nil
		case e, ok := <-c.Events:
			if !ok {
				return fmt.Errorf("daemon connection closed")
			}
			switch e.Type {
			case bus.Resync:
				p.flush()
				fmt.Println("── some output was skipped (this terminal fell behind); `sulky s show` has all of it ──")
			case bus.SessionEvent:
				var d supervisor.SessionEventData
				remarshal(e.Data, &d)
				if d.Seq <= lastSeq {
					continue
				}
				lastSeq = d.Seq
				p.event(d)
			case bus.SessionStateChanged:
				var st supervisor.StateSnapshot
				remarshal(e.Data, &st)
				p.flush()
				fmt.Printf("── %s", st.State)
				if st.LastError != "" {
					fmt.Printf(": %s", st.LastError)
				}
				fmt.Println(" ──")
				if st.Ended {
					return nil
				}
			case bus.ApprovalOpened:
				var a store.Approval
				remarshal(e.Data, &a)
				p.flush()
				if a.Question != nil {
					fmt.Printf("⏸ question %s: %s\n  → sulky answer %s | sulky answer %s --decline\n", a.ID, answerHead(a), a.ID, a.ID)
					break
				}
				fmt.Printf("⏸ approval %s: %s  %s\n  → sulky approve %s | sulky deny %s\n", a.ID, a.Title, a.Detail, a.ID, a.ID)
			}
		}
	}
}

// printer writes a transcript as text. A subagent's entries are indented
// under its start ("◇ subagent · <task>").
type printer struct{ inMsg bool }

func (p *printer) flush() {
	if p.inMsg {
		fmt.Println()
		p.inMsg = false
	}
}

// entry prints one transcript entry (history).
func (p *printer) entry(e attention.Entry) {
	switch e.Kind {
	case attention.KindMessage:
		p.flush()
		fmt.Println(strings.TrimRight(e.Text, "\n"))
	case attention.KindThought:
	case attention.KindPrompt:
		if e.From == nil { // the person's, the usual
			p.event(supervisor.SessionEventData{Seq: e.Seq, Kind: e.Kind, Summary: e.Text, Text: e.Text, Method: "session/prompt", Attachments: e.Attachments})
			break
		}
		// A planning agent sent it through sulky's tools: say whose.
		p.flush()
		fmt.Printf("» [from %s] %s\n", e.From.Workspace, e.Text)
		if len(e.Attachments) > 0 {
			fmt.Printf("  📎 %s\n", strings.Join(e.Attachments, ", "))
		}
	case "tool_failed":
		p.flush()
		fmt.Printf("⚙ %s\n", e.Text)
	default:
		d := supervisor.SessionEventData{Seq: e.Seq, Kind: e.Kind, Summary: e.Text, Text: e.Text, Method: "session/prompt", ToolCallID: e.ToolCallID, Parent: e.Parent, Attachments: e.Attachments}
		if e.Kind == attention.KindSubagent {
			d.Spawned = cmp.Or(e.Text, "subagent")
		}
		p.event(d)
	}
}

func (p *printer) event(d supervisor.SessionEventData) {
	in := ""
	if d.Parent != "" {
		in = "  │ "
	}
	switch d.Kind {
	case attention.KindSubagent:
		// Claude names the task only in an update after the start: print
		// it then.
		if d.Spawned != "" {
			p.flush()
			fmt.Printf("◇ subagent · %s\n", d.Spawned)
		}
	case attention.KindToolUpdate:
		if d.Spawned != "" { // the task's description, after the start
			p.flush()
			fmt.Printf("◇ subagent · %s\n", d.Spawned)
		}
	case attention.KindMessage:
		fmt.Print(d.Text)
		p.inMsg = true
	case attention.KindPrompt:
		p.flush()
		fmt.Printf("» %s\n", d.Summary)
		if len(d.Attachments) > 0 {
			fmt.Printf("  📎 %s\n", strings.Join(d.Attachments, ", "))
		}
	case attention.KindToolCall:
		p.flush()
		fmt.Printf("%s⚙ %s\n", in, d.Summary)
	case attention.KindPermission:
		p.flush()
		fmt.Printf("%s⏸ %s\n", in, d.Summary)
	case attention.KindDecision:
		p.flush()
		fmt.Printf("✓ %s\n", d.Summary)
	case attention.KindTurnEnd:
		p.flush()
		fmt.Printf("· turn end (%s)\n", d.Summary)
	case attention.KindError:
		p.flush()
		fmt.Printf("! %s\n", d.Summary)
	case attention.KindSystem:
		p.flush()
		fmt.Printf("· %s\n", d.Summary)
	}
}

// ---- approvals ----

func approveCmd(name, defaultDecision string) *cobra.Command {
	var always, yes bool
	var option string
	verb, alwaysUsage := "Allow", "allow it always (for this session), where the agent offers that"
	if name == "deny" {
		verb, alwaysUsage = "Reject", "reject it always (for this session), where the agent offers that"
	}
	c := &cobra.Command{
		Use:   name + " [<approval-id>]",
		Short: verb + " a pending permission request",
		Long: long("Without an id it lists the pending requests with their ids (also in `sulky inbox`).",
			"--always answers the same way for the rest of the session where the agent offers that; --option "+
				"picks one option by its id when the agent offers two of one kind."),
		Example: examples(
			"sulky "+name,
			"sulky "+name+" k3v7q2m4x8ab:17",
		),
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				var aps []store.Approval
				if err := call(api.MApprovalList, api.ApprovalListParams{}, &aps); err != nil {
					return err
				}
				if len(aps) == 0 {
					fmt.Println("no pending approvals")
					return nil
				}
				for _, a := range aps {
					fmt.Printf("%s  %s  [%s] %s  %s\n", a.ID, ago(a.RequestedAt), a.ToolKind, a.Title, trunc(a.Detail, 80))
					if a.Subagent != "" {
						fmt.Printf("    via subagent: %s\n", a.Subagent)
					}
				}
				return nil
			}
			decision := defaultDecision
			if always {
				decision = strings.Replace(decision, "_once", "_always", 1)
			}
			var a store.Approval
			if err := call(api.MApprovalDecide, api.ApprovalDecideParams{ID: args[0], Decision: decision, OptionID: option, Confirm: yes}, &a); err != nil {
				var ae *api.Error
				if errors.As(err, &ae) && ae.Code == api.CodeConfirm {
					return fmt.Errorf("%s – add --yes", ae.Message)
				}
				return err
			}
			fmt.Printf("%s: %s (%s)\n", a.Decision, a.Title, a.ID)
			return nil
		},
	}
	c.Flags().BoolVar(&always, "always", false, alwaysUsage)
	c.Flags().StringVar(&option, "option", "", "answer with the option of this `id` (e.g. exit-plan-bypass)")
	yesFlag(c, &yes, "confirm an answer that turns approvals off in a project with approvals = \"ask\"")
	return c
}

func answerCmd() *cobra.Command {
	var decline bool
	var other string
	c := &cobra.Command{
		Use:   "answer [<approval-id> [<field>=<answer>…]]",
		Short: "Answer a question an agent asks",
		Long: long("Without an id it lists the open questions with their fields and options. An answer names an option "+
			"by its number, its label or its value; a bare answer is the first field's, `field=answer` names the field "+
			"(repeat it for a multiple choice). --other gives the first field's free text (Other, a note); "+
			"--decline skips the question. An MCP server's or the harness's question says who asks. A confirmation "+
			"(`confirm:`) is answered with no words, which continues it; a page to open (`link:`) is answered the same "+
			"way once you opened it, and sulky prints its URL but never opens it.",
			"Stopping the turn (`sulky s cancel`) cancels a question instead."),
		Example: examples(
			"sulky answer",
			"sulky answer k3v7q2m4x8ab:17 2",
			"sulky answer k3v7q2m4x8ab:17 colour=Green sizes=S sizes=M",
			"sulky answer k3v7q2m4x8ab:17 --decline",
		),
		Args: cobra.ArbitraryArgs, // the id, then field=answer words
		RunE: func(cmd *cobra.Command, args []string) error {
			var aps []store.Approval
			if err := call(api.MApprovalList, api.ApprovalListParams{}, &aps); err != nil {
				return err
			}
			if len(args) == 0 {
				n := 0
				for _, a := range aps {
					if a.Question == nil {
						continue
					}
					n++
					fmt.Printf("%s  %s  %s\n", a.ID, ago(a.RequestedAt), answerHead(a))
					if l := a.Question.Link; l != nil && a.Question.Message != "" {
						fmt.Printf("    %s\n", a.Question.Message)
					}
					if a.Question.Confirm || a.Question.Link != nil {
						continue // its one synthetic field is no choice to make
					}
					for _, f := range a.Question.Fields {
						fmt.Printf("    %s (%s%s): %s\n", f.ID, f.Kind, map[bool]string{true: ", required"}[f.Required], f.Question)
						for i, o := range f.Options {
							fmt.Printf("      %d  %s%s\n", i+1, o.Label, map[bool]string{true: "  – " + o.Description}[o.Description != ""])
						}
						if f.Other != nil {
							fmt.Printf("      %s: %s\n", f.Other.ID, cmp.Or(f.Other.Label, "free text"))
						}
					}
				}
				if n == 0 {
					fmt.Println("no open questions")
				}
				return nil
			}
			var q *acp.Question
			for _, a := range aps {
				if a.ID == args[0] {
					q = a.Question
				}
			}
			if q == nil {
				return fmt.Errorf("no open question %s (`sulky answer` lists them)", args[0])
			}
			p := api.ApprovalAnswerParams{ID: args[0], Action: acp.ElicitDecline}
			if !decline {
				answers := map[string]any{}
				if q.Confirm || q.Link != nil {
					if len(args) > 1 || other != "" {
						return fmt.Errorf("a confirmation or a page takes no answer: `sulky answer %s` goes on, --decline declines", args[0])
					}
					if q.Link != nil {
						fmt.Printf("open this page yourself (sulky never opens it): %s\n", q.Link.URL)
					}
				} else {
					var err error
					if answers, err = cliAnswers(q, args[1:], other); err != nil {
						return err
					}
				}
				p.Action, p.Answers = acp.ElicitAccept, answers
			}
			var a store.Approval
			if err := call(api.MApprovalAnswer, p, &a); err != nil {
				return err
			}
			if a.Answer != "" {
				fmt.Printf("%s: %s (%s)\n", a.Decision, a.Answer, a.ID)
			} else {
				fmt.Printf("%s: %s (%s)\n", a.Decision, a.Title, a.ID)
			}
			return nil
		},
	}
	c.Flags().BoolVar(&decline, "decline", false, "skip the question without an answer")
	c.Flags().StringVar(&other, "other", "", "the first field's free `text` (Other, a note)")
	return c
}

// answerHead is a question's line in the listing of `sulky answer`: who
// asks where it is not the agent, and what: the question, "confirm: …" or
// "link: <url> (<host>)".
func answerHead(a store.Approval) string {
	head := a.Title
	switch q := a.Question; {
	case q.Link != nil:
		head = fmt.Sprintf("link: %s (%s)", q.Link.URL, q.Link.Host)
	case q.Confirm:
		head = "confirm: " + cmp.Or(q.Message, a.Title)
	}
	if who := a.Question.Asker(""); who != "" {
		head = who + ": " + head
	}
	return head
}

// cliAnswers turns `field=answer` words (a bare answer is the first
// field's) into an answer by field id: an option by its number, label or
// value; yes or no; a number; text.
func cliAnswers(q *acp.Question, words []string, other string) (map[string]any, error) {
	out := map[string]any{}
	field := func(id string) *acp.QuestionField {
		for i := range q.Fields {
			if q.Fields[i].ID == id {
				return &q.Fields[i]
			}
		}
		return nil
	}
	for _, w := range words {
		id, val, named := strings.Cut(w, "=")
		f := &q.Fields[0]
		if named {
			if f = field(id); f == nil {
				isOther := false
				for _, x := range q.Fields {
					isOther = isOther || (x.Other != nil && x.Other.ID == id)
				}
				if !isOther {
					return nil, fmt.Errorf("no field %q", id)
				}
				out[id] = val
				continue
			}
		} else {
			val = w
		}
		switch f.Kind {
		case acp.FieldChoice, acp.FieldMulti:
			v, ok := cliOption(f, val)
			if !ok {
				return nil, fmt.Errorf("%s: no option %q", f.ID, val)
			}
			if f.Kind == acp.FieldChoice {
				out[f.ID] = v
			} else {
				list, _ := out[f.ID].([]any)
				out[f.ID] = append(list, v)
			}
		case acp.FieldBool:
			switch strings.ToLower(val) {
			case "y", "yes", "true", "1":
				out[f.ID] = true
			case "n", "no", "false", "0":
				out[f.ID] = false
			default:
				return nil, fmt.Errorf("%s: answer yes or no", f.ID)
			}
		case acp.FieldNumber:
			n, err := strconv.ParseFloat(val, 64)
			if err != nil {
				return nil, fmt.Errorf("%s: want a number", f.ID)
			}
			out[f.ID] = n
		default:
			out[f.ID] = val
		}
	}
	if other != "" {
		if q.Fields[0].Other == nil {
			return nil, fmt.Errorf("%s takes no free text", q.Fields[0].ID)
		}
		out[q.Fields[0].Other.ID] = other
	}
	return out, nil
}

// cliOption finds an option by its number (from 1), its value or its
// label (case ignored).
func cliOption(f *acp.QuestionField, s string) (string, bool) {
	if n, err := strconv.Atoi(s); err == nil && n >= 1 && n <= len(f.Options) && !slices.ContainsFunc(f.Options, func(o acp.QuestionOption) bool { return o.Value == s }) {
		return f.Options[n-1].Value, true
	}
	for _, o := range f.Options {
		if o.Value == s || strings.EqualFold(o.Label, s) {
			return o.Value, true
		}
	}
	return "", false
}

// ---- helpers ----

func ago(ms int64) string {
	if ms == 0 {
		return ""
	}
	d := time.Since(time.UnixMilli(ms))
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

func trunc(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func remarshal(in, out any) {
	b, _ := json.Marshal(in)
	_ = json.Unmarshal(b, out)
}

func projectUsageCmd() *cobra.Command {
	var since string
	c := &cobra.Command{
		Use:   "usage [project]",
		Short: "Show sessions and their cost per harness",
		Long: long("Per harness and billing mode: the sessions, the cost the agents reported (sulky never estimates " +
			"one; 0.00 is a reported cost too, as an own provider has it) and their tokens. A subscription session's cost is what the use would cost, marked not billed. " +
			"OUT/S is the output speed of the turns that ran without a tool call, shown once they add up to ten seconds; " +
			"CONTEXT the fullest context an agent reported (used/size). Without a project: summed over all projects."),
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var q api.ProjectUsageParams
			if len(args) > 0 {
				q.Project = args[0]
			}
			if since != "" {
				t, err := parseSince(since, time.Now())
				if err != nil {
					return err
				}
				q.Since = t.UnixMilli()
			}
			var r api.ProjectUsageResult
			if err := call(api.MProjectUsage, q, &r); err != nil {
				return err
			}
			if len(r.Rows) == 0 {
				fmt.Println("no sessions")
				return nil
			}
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "HARNESS\tBILLING\tSESSIONS\tCOST\tTOKENS\tOUT/S\tCONTEXT")
			for _, u := range r.Rows {
				cost := "–"
				if u.Costed > 0 {
					cost = fmt.Sprintf("%.2f %s", u.Cost, u.Currency)
					if u.Costed < u.Sessions {
						cost += fmt.Sprintf(" (%d of them)", u.Costed)
					}
					if u.AuthMode == "subscription" {
						cost += " (not billed: subscription)"
					}
				}
				tokens := "–"
				if u.InputTokens+u.OutputTokens > 0 {
					out := fmt.Sprintf("%d out", u.OutputTokens)
					if u.ThoughtTokens > 0 { // part of the output
						out += fmt.Sprintf(" (%d thinking)", u.ThoughtTokens)
					}
					tokens = fmt.Sprintf("%d in, %s, %d cache", u.InputTokens, out, u.CacheReadTokens+u.CacheWriteTokens)
				}
				// Below ten seconds of generating the speed is mostly the wait for
				// the first token (store.TurnSpeed).
				speed := "–"
				if u.GenMS >= 10000 {
					speed = fmt.Sprintf("≈ %.0f", float64(u.GenTokens)/float64(u.GenMS)*1000)
				}
				context := "–"
				if u.ContextPeak > 0 {
					context = fmt.Sprintf("%d/%d", u.ContextPeak, u.ContextSize)
				}
				fmt.Fprintf(tw, "%s\t%s\t%d\t%s\t%s\t%s\t%s\n", u.Harness, u.AuthMode, u.Sessions, cost, tokens, speed, context)
			}
			return tw.Flush()
		},
	}
	c.Flags().StringVar(&since, "since", "", "only sessions started since this `time`: 7d, 12h, 30m or a date (2026-12-01)")
	return c
}

// parseSince reads a time back from now ("7d", "12h") or a date.
func parseSince(s string, now time.Time) (time.Time, error) {
	if n, ok := strings.CutSuffix(s, "d"); ok {
		if days, err := strconv.Atoi(n); err == nil && days >= 0 {
			return now.AddDate(0, 0, -days), nil
		}
	}
	if d, err := time.ParseDuration(s); err == nil && d >= 0 {
		return now.Add(-d), nil
	}
	if t, err := time.ParseInLocation("2006-01-02", s, time.Local); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("--since %q: use a time back from now like 12h (d for days, m for minutes) or a date like 2026-12-01", s)
}

func projectActivityCmd() *cobra.Command {
	var since string
	c := &cobra.Command{
		Use:   "activity <project>",
		Short: "Show what each workspace did: session states and commits",
		Long: long("Per workspace: when its sessions ran, waited for an approval or for you, and its commits, " +
			"for the last day or since --since (at most 31 days)."),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			q := api.ProjectActivityParams{Project: args[0]}
			if since != "" {
				t, err := parseSince(since, time.Now())
				if err != nil {
					return err
				}
				q.From = t.UnixMilli()
			}
			var r api.ProjectActivityResult
			if err := call(api.MProjectActivity, q, &r); err != nil {
				return err
			}
			when := func(ms int64) string { return time.UnixMilli(ms).Format("01-02 15:04") }
			for _, l := range r.Lanes {
				name := l.Workspace
				if l.Archived {
					name += " (archived)"
				}
				fmt.Println(name)
				if len(l.Spans) == 0 && len(l.Commits) == 0 {
					fmt.Println("  nothing")
				}
				for _, sp := range l.Spans {
					fmt.Printf("  %s – %s  %-15s %s\n", when(sp.From), when(sp.To), sp.State, sp.Session)
				}
				for _, c := range l.Commits {
					fmt.Printf("  %s  commit %.7s %s\n", when(c.Time), c.SHA, c.Subject)
				}
			}
			return nil
		},
	}
	c.Flags().StringVar(&since, "since", "", "the `time` the window starts: 7d, 12h, 30m or a date (default: a day ago)")
	return c
}

// printQueue lists a session's held prompts in the order they go out.
func printQueue(s store.Session) {
	if len(s.PromptsQueued) == 0 {
		fmt.Println("nothing held back")
		return
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	for i, q := range s.PromptsQueued {
		after := "after the turn"
		if q.After == api.QueueAfterReset {
			after = "after the limit, " + time.Unix(q.QueuedFor, 0).Format("15:04")
		}
		text := q.Text
		if q.Attachments > 0 {
			text += fmt.Sprintf(" (+%d attached)", q.Attachments)
		}
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\n", i+1, q.ID, after, trunc(text, 70))
	}
	tw.Flush()
}
