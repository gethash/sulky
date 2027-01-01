package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/workspace"
)

func wsCommitCmd() *cobra.Command {
	var message string
	var noTrailer, trailer, dryRun bool
	c := &cobra.Command{
		Use:   "commit <workspace> -m <message>",
		Short: "Commit all changes in a workspace's repos",
		Long: long("Takes every change except the files from copy_files (such as .env). Adds one Assisted-by line "+
			"per agent that worked in the workspace, unless the project turns that off (commit_trailer = false); "+
			"--trailer and --no-trailer decide for one commit.",
			"In the main workspace and a direct one it commits everything in the project folder, your own "+
				"uncommitted work included."),
		Example: examples(
			`sulky ws commit web/fix-login -m "Keep the password field after a failed login"`,
			"sulky ws commit web/fix-login --dry-run",
		),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if message == "" && !dryRun {
				return fmt.Errorf("a commit message is required (-m), or use --dry-run")
			}
			var res api.WorkspaceCommitResult
			method := api.MWorkspaceCommit
			if dryRun {
				method = api.MWorkspaceCommitCheck // an older daemon refuses instead of committing
			}
			if noTrailer && trailer {
				return fmt.Errorf("--trailer and --no-trailer exclude each other")
			}
			err := call(method, api.WorkspaceCommitParams{Workspace: args[0], Message: message, NoTrailer: noTrailer, Trailer: trailer}, &res)
			printCommits(res)
			return err
		},
	}
	c.Flags().StringVarP(&message, "message", "m", "", "the commit message (required unless --dry-run)")
	c.Flags().BoolVar(&noTrailer, "no-trailer", false, "add no Assisted-by trailer to this commit")
	c.Flags().BoolVar(&trailer, "trailer", false, "add the Assisted-by trailer though the project turns it off")
	dryRunFlag(c, &dryRun)
	return c
}

func printCommits(res api.WorkspaceCommitResult) {
	for _, rc := range res.Commits {
		switch {
		case rc.Commit != "":
			fmt.Printf("%s: %s (%d files)\n", rc.Repo, rc.Commit, len(rc.Files))
		case rc.Skipped != "":
			fmt.Printf("%s: %s\n", rc.Repo, rc.Skipped)
		case res.DryRun:
			fmt.Printf("%s: would commit %d files\n", rc.Repo, len(rc.Files))
			for _, f := range rc.Files {
				fmt.Println("  " + f)
			}
		}
		for _, f := range rc.Excluded {
			fmt.Printf("  %s (copy_files, not committed)\n", f)
		}
	}
	for _, t := range res.Trailers {
		fmt.Println("  " + t)
	}
}

func wsPushCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "push <workspace>",
		Short: "Push a workspace's branches to origin",
		Long:  long("Never forced. The main workspace and direct ones never push the default branch."),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var res api.WorkspacePushResult
			err := call(api.MWorkspacePush, api.WorkspaceRef{Workspace: args[0]}, &res)
			for _, r := range res.Pushed { // also what was pushed before an error
				fmt.Println("pushed", r)
			}
			for _, s := range res.Skipped {
				fmt.Println("skipped", s)
			}
			return err
		},
	}
}

func projectFetchCmd() *cobra.Command {
	var repos []string
	c := &cobra.Command{
		Use:   "fetch <project>",
		Short: "Fetch origin in a project's git repos",
		Long: long("sulky never fetches by itself; this is the one fetch, and only when you ask. It updates " +
			"the origin/* branches (so `behind_origin` counts what the remote has now) and nothing else: no local branch " +
			"moves, no working tree changes, no hook or submodule fetch runs, nothing is pruned. " +
			"Like a push it uses the repo's credential helper and ssh settings."),
		Example: examples(
			`sulky project fetch web`,
			`sulky project fetch web --repo api`,
		),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var res api.ProjectFetchResult
			err := call(api.MProjectFetch, api.ProjectFetchParams{Project: args[0], Repos: repos}, &res)
			for _, r := range res.Fetched { // also what was fetched before an error
				fmt.Println("fetched", r)
			}
			for _, s := range res.Skipped {
				fmt.Println("skipped", s)
			}
			return err
		},
	}
	c.Flags().StringArrayVar(&repos, "repo", nil, "fetch only this `repo` (repeatable; default: every git repo of the project)")
	return c
}

func wsPRCmd() *cobra.Command {
	var title, body, message string
	var draft bool
	c := &cobra.Command{
		Use:   "pr <workspace>",
		Short: "Push and open a pull request per repo",
		Long: long("A pull request that is already open is found, not opened twice. With -m it first commits " +
			"pending changes, like `sulky ws commit`. The forge needs a token: `sulky forge login`."),
		Example: examples(
			`sulky ws pr web/fix-login -m "Keep the password field after a failed login"`,
			`sulky ws pr web/fix-login --draft --title "Login form keeps the password"`,
		),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if message != "" {
				var cr api.WorkspaceCommitResult
				err := call(api.MWorkspaceCommit, api.WorkspaceCommitParams{Workspace: args[0], Message: message}, &cr)
				printCommits(cr)
				if err != nil {
					return err
				}
			}
			var res api.WorkspacePRResult
			err := call(api.MWorkspacePR, api.WorkspacePRParams{Workspace: args[0], Title: title, Body: body, Draft: draft}, &res)
			for _, p := range res.PRs { // also those handled before an error
				switch {
				case p.Skipped != "":
					fmt.Printf("%s: %s\n", p.Repo, p.Skipped)
				case p.Created:
					fmt.Printf("%s: opened #%d %s\n", p.Repo, p.Number, p.URL)
				default:
					fmt.Printf("%s: already open #%d %s\n", p.Repo, p.Number, p.URL)
				}
			}
			return err
		},
	}
	c.Flags().StringVar(&title, "title", "", "the title (default: the only commit's subject, else the workspace name)")
	c.Flags().StringVar(&body, "body", "", "the description (default: the list of commits)")
	c.Flags().StringVarP(&message, "message", "m", "", "commit pending changes with this message first")
	c.Flags().BoolVar(&draft, "draft", false, "open it as a draft")
	return c
}

func wsPruneCmd() *cobra.Command {
	var olderThan, project string
	var yes, stop bool
	c := &cobra.Command{
		Use:   "prune",
		Short: "Find workspaces whose work landed or that were never used",
		Long: long("Only reports, unless --yes archives them: never a workspace with an active session or "+
			"uncommitted changes, and branches are deleted only once their work landed. Directories without a "+
			"workspace are listed, never removed.",
			"--stop also archives a workspace whose agent waits for you, stopping it first; an agent mid-turn "+
				"keeps its workspace."),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := config.ParseAge(olderThan); err != nil {
				return err
			}
			var res api.WorkspacePruneResult
			if err := call(api.MWorkspacePrune, api.WorkspacePruneParams{OlderThan: olderThan, Apply: yes, Project: project, Stop: stop}, &res); err != nil {
				return err
			}
			if len(res.Items) == 0 {
				fmt.Println("nothing to clean up")
			}
			for _, it := range res.Items {
				status := "would archive"
				switch {
				case it.Keep != "":
					status = "keeps (" + it.Keep + ")"
				case it.Error != "":
					status = "failed: " + it.Error
				case it.Done && it.Stops:
					status = "stopped and archived"
				case it.Done:
					status = "archived"
				case it.Stops:
					status = "would stop and archive"
				}
				fmt.Printf("%-28s %-40s %s\n", it.Workspace, it.Reason, status)
			}
			if len(res.Orphans) > 0 {
				fmt.Println("\ndirectories without workspace (not touched – remove them yourself if they are not needed):")
				for _, o := range res.Orphans {
					fmt.Println("  " + o)
				}
			}
			if !res.Applied && len(res.Items) > 0 {
				fmt.Println("\ndry run – run again with --yes to archive (worktrees removed, merged/unused branches deleted)")
			}
			return nil
		},
	}
	c.Flags().StringVar(&olderThan, "older-than", "14d", "how long a workspace without commits must be unused (whole days or a duration, e.g. 7d or 36h)")
	yesFlag(c, &yes, "archive the candidates")
	c.Flags().BoolVar(&stop, "stop", false, "also archive workspaces whose agent waits for you, stopping it")
	projectFlag(c, &project, "p")
	return c
}

// forgeNames are the forges sulky opens pull requests on.
var forgeNames = map[string]string{"github": "GitHub", "gitlab": "GitLab", "forgejo": "Forgejo"}

// forgeHelp says which token each forge needs.
var forgeHelp = map[string]string{
	"github":  "Fine-grained token for your repositories: Pull requests read/write, Contents read, Checks read and Commit statuses read.",
	"gitlab":  "Personal access token with the scope api (merge requests, pipelines).",
	"forgejo": "Access token with the scopes write:repository and read:user.",
}

func forgeArg(args []string) (string, error) {
	if _, ok := forgeNames[args[0]]; !ok {
		return "", fmt.Errorf("unknown forge %q: github, gitlab or forgejo", args[0])
	}
	return args[0], nil
}

func forgeCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "forge",
		Short: "Log in to GitHub, GitLab or Forgejo for pull requests",
		Long: long("sulky opens pull requests and reads their checks on these forges (`sulky ws pr`, the agent's " +
			"pull_request tool). Tokens live in the key store of the daemon's machine (the macOS keychain, systemd-creds " +
			"or a 0600 file; see `sulky doctor`). Without one there, the daemon " +
			"takes GH_TOKEN or GITHUB_TOKEN (GH_ENTERPRISE_TOKEN for a GitHub Enterprise api_url), GITLAB_TOKEN or " +
			"FORGEJO_TOKEN from its environment, and for GitHub " +
			"last the GitHub CLI's login (gh auth token). `sulky forge status` names where each token comes from."),
	}
	var host string
	login := &cobra.Command{
		Use:   "login github|gitlab|forgejo",
		Short: "Store a forge token in the key store",
		Long: long("Reads the token from stdin without echoing it, stores it in the key store of the daemon's " +
			"machine and checks it. A GitLab or Forgejo instance is named with --host (gitlab.com and codeberg.org " +
			"without); a host the config does not list yet is added to [forge.gitlab] or [forge.forgejo] hosts."),
		Example: examples(
			"sulky forge login github",
			"sulky forge login gitlab --host git.example.org",
		),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			kind, err := forgeArg(args)
			if err != nil {
				return err
			}
			fmt.Fprintln(os.Stderr, forgeHelp[kind])
			var tok string
			if term.IsTerminal(int(os.Stdin.Fd())) {
				fmt.Fprintf(os.Stderr, "%s token: ", forgeNames[kind])
				b, err := term.ReadPassword(int(os.Stdin.Fd()))
				fmt.Fprintln(os.Stderr)
				if err != nil {
					return err
				}
				tok = string(b)
			} else {
				line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
				tok = line
			}
			tok = strings.TrimSpace(tok)
			if tok == "" {
				return fmt.Errorf("empty token")
			}
			var st api.ForgeStatusResult
			if err := call(api.MForgeSetToken, api.ForgeTokenParams{Forge: kind, Host: host, Token: tok}, &st); err != nil {
				return err
			}
			a := findAccount(st, kind, host)
			switch {
			case a == nil:
				fmt.Println("stored in the key store of the daemon's machine")
			case a.User != "":
				fmt.Printf("stored; signed in to %s as %s\n", accountName(*a), a.User)
			case a.Error != "":
				return fmt.Errorf("stored, but %s rejects it: %s", accountName(*a), a.Error)
			default:
				fmt.Println("stored in the key store of the daemon's machine")
			}
			return nil
		},
	}
	hostFlag(login, &host)
	logout := &cobra.Command{
		Use:   "logout github|gitlab|forgejo",
		Short: "Remove a forge token from the key store",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			kind, err := forgeArg(args)
			if err != nil {
				return err
			}
			var st api.ForgeStatusResult
			if err := call(api.MForgeLogout, api.ForgeTokenParams{Forge: kind, Host: host}, &st); err != nil {
				return err
			}
			fmt.Println("removed")
			if a := findAccount(st, kind, host); a != nil && a.TokenSource != "" {
				fmt.Printf("note: a token from %s is still used\n", a.TokenSource)
			}
			return nil
		},
	}
	hostFlag(logout, &host)
	status := &cobra.Command{
		Use:   "status",
		Short: "Show the configured forges and whether their tokens work",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			var st api.ForgeStatusResult
			if err := call(api.MForgeStatus, nil, &st); err != nil {
				return err
			}
			for _, a := range st.Forges {
				fmt.Printf("%s  api %s  hosts %s\n", accountName(a), a.APIURL, strings.Join(a.Hosts, ","))
				if a.TokenSource != "" {
					fmt.Printf("  token from %s", a.TokenSource)
					if a.User != "" {
						fmt.Printf(", signed in as %s", a.User)
					}
					fmt.Println()
				}
				switch {
				case a.Error != "" && a.TokenSource == "": // not set up: no fault
					fmt.Println("  " + a.Error)
				case a.Error != "":
					fmt.Println("  ! " + a.Error)
				}
			}
			return nil
		},
	}
	c.AddCommand(login, logout, status)
	return c
}

func accountName(a api.ForgeAccount) string {
	if a.Host != "" {
		return a.Forge + " " + a.Host
	}
	return a.Forge
}

// findAccount picks the account a login or logout meant; GitHub has one API for all its hosts.
func findAccount(st api.ForgeStatusResult, kind, host string) *api.ForgeAccount {
	var match []api.ForgeAccount
	for _, a := range st.Forges {
		// "github" matches any host, like the daemon's forgeAccount (internal/daemon/forge.go).
		if a.Forge == kind && (host == "" || kind == "github" || strings.EqualFold(a.Host, host)) {
			match = append(match, a)
		}
	}
	if len(match) != 1 {
		return nil
	}
	return &match[0]
}

// printConflicts lists overlapping changes between workspaces.
func printConflicts(cs map[string][]workspace.Conflict) {
	if len(cs) == 0 {
		return
	}
	fmt.Println("\noverlapping changes (merge conflicts likely):")
	seen := map[string]bool{}
	for ref, list := range cs {
		for _, c := range list {
			pair := ref + "|" + c.With + "|" + c.Repo
			if seen[c.With+"|"+ref+"|"+c.Repo] {
				continue
			}
			seen[pair] = true
			fmt.Printf("  ⚠ %s ↔ %s in %s: %s\n", ref, c.With, c.Repo, strings.Join(c.Files, ", "))
			if len(c.SameLines) > 0 {
				fmt.Printf("    same lines: %s\n", strings.Join(c.SameLines, ", "))
			}
		}
	}
}
