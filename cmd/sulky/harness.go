package main

import (
	"bufio"
	"cmp"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/harness"
	"github.com/gethash/sulky/internal/store"
)

func harnessCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "harness",
		Short: "Inspect and update the coding agents sulky drives",
		Long: long("A harness is a coding agent sulky drives over ACP: Claude Code, OpenCode, Codex, Antigravity CLI or one of " +
			"your own from [harness.<name>] in config.toml."),
	}
	ls := &cobra.Command{
		Use:   "ls",
		Short: "List harnesses with version, auth and how they ask",
		Long: long("AUTH is the billing mode (subscription, api_key, provider); ASK VIA says how approvals = " +
			"\"ask\" is enforced: through a mode or through the environment."),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			var hs []api.HarnessInfo
			if err := call(api.MHarnessList, nil, &hs); err != nil {
				return err
			}
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "HARNESS\tVERSION\tAUTH\tASK VIA\tCOMMAND")
			for _, h := range hs {
				ver := h.Version
				if !h.Installed {
					ver = "✗ not installed"
				}
				auth := h.Auth
				if h.Auth == "api_key" {
					if h.KeyStored {
						auth += " (key ✓)"
					} else {
						auth += " (no key!)"
					}
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", h.Name, ver, auth, h.Ask, strings.Join(h.Command, " "))
			}
			return tw.Flush()
		},
	}
	var version string
	update := &cobra.Command{
		Use:   "update <harness>",
		Short: "Pin a harness's npx adapter to a newer version",
		Long:  long("Writes the version into the harness's command in config.toml; new sessions use it."),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var res api.HarnessUpdateResult
			if err := call(api.MHarnessUpdate, api.HarnessUpdateParams{Name: args[0], Version: version}, &res); err != nil {
				return err
			}
			if res.From != "" && res.From != res.To {
				fmt.Printf("%s: %s %s → %s\n", res.Name, res.Package, res.From, res.To)
			}
			if res.Note != "" {
				fmt.Println(res.Note)
			}
			return nil
		},
	}
	update.Flags().StringVar(&version, "version", "", "the exact version to pin (default: the latest)")

	key := &cobra.Command{
		Use:   "key",
		Short: "Store or remove a harness's API key",
		Long: long("For harnesses with auth = \"api_key\". The key goes through the daemon, which must be " +
			"running, into the key store of the machine it runs on: the macOS keychain, systemd-creds or a 0600 file " +
			"(`key_store` under [daemon] in config.toml; `sulky doctor` says which)."),
	}
	keySet := &cobra.Command{
		Use:   "set <harness>",
		Short: "Store a harness's API key in the key store",
		Long:  long("Reads the key from stdin without echoing it."),
		Args:  cobra.ExactArgs(1),
		RunE:  runHarnessKeySet,
	}
	keyRm := &cobra.Command{
		Use:   "rm <harness>",
		Short: "Remove a harness's API key from the key store",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := call(api.MHarnessDeleteKey, api.HarnessKeyParams{Name: args[0]}, nil); err != nil {
				return err
			}
			fmt.Println("removed")
			return nil
		},
	}
	key.AddCommand(keySet, keyRm)
	limits := &cobra.Command{
		Use:   "limits",
		Short: "Show how much of each subscription's plan is used",
		Long: long("The plan windows (five hours, seven days, …) of each subscription, with how much is used and " +
			"when they reset. Claude reports a window when its limit comes up, so one may be old or missing; " +
			"Codex and Antigravity are asked by the daemon after their turns and every few minutes while one of their " +
			"sessions is open. LIMIT names a limit beside the account's main one: a Codex model, an Antigravity " +
			"model group, Claude's week for Opus or Sonnet."),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			var r api.AccountUsageResult
			if err := call(api.MAccountUsage, nil, &r); err != nil {
				return err
			}
			if len(r.Windows) == 0 {
				fmt.Println("no plan limits yet: Claude reports them when a limit comes up, Codex and Antigravity after a turn")
				return nil
			}
			return printLimits(os.Stdout, r.Windows)
		},
	}
	c.AddCommand(ls, update, key, limits)
	return c
}

// runHarnessKeySet reads an API key without echoing it and stores it in the
// key store of the machine the daemon runs on.
func runHarnessKeySet(cmd *cobra.Command, args []string) error {
	var secret string
	if term.IsTerminal(int(os.Stdin.Fd())) {
		fmt.Fprintf(os.Stderr, "API key for %s: ", args[0])
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return err
		}
		secret = string(b)
	} else {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return err
		}
		secret = line
	}
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return fmt.Errorf("empty key")
	}
	// Through the daemon: the key belongs in the key store of the
	// machine the daemon runs on (also over an SSH socket forward).
	var info api.HarnessInfo
	if err := call(api.MHarnessSetKey, api.HarnessKeyParams{Name: args[0], Key: secret}, &info); err != nil {
		return err
	}
	fmt.Printf("stored in the key store of the daemon's machine (account %q)\n", args[0])
	if info.Auth != "api_key" {
		fmt.Printf("note: harness %s uses auth %q; the key is used once it is set to api_key\n", args[0], info.Auth)
	}
	return nil
}

// printLimits is the table of `sulky harness limits`, in account.usage's
// order.
func printLimits(out io.Writer, ws []store.PlanWindow) error {
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "HARNESS\tLIMIT\tWINDOW\tUSED\tSTATUS\tRESETS\tREPORTED")
	for _, w := range ws {
		resets := "–"
		if w.ResetsAt > 0 {
			resets = time.Unix(w.ResetsAt, 0).Format("Mon 15:04")
		}
		used := "–" // not reported: far from the limit
		if w.Utilization != nil {
			used = fmt.Sprintf("%.0f%%", *w.Utilization*100)
		}
		limit := cmp.Or(w.LimitName, w.Limit, "–")
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", w.Harness, limit, w.Window, used, w.Status, resets,
			time.UnixMilli(w.TS).Format("Mon 15:04"))
	}
	return tw.Flush()
}

func projectCheckCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "check <project>",
		Short: "Check that a project's instructions suit every harness",
		Long: long("AGENTS.md should be the single source of instructions, so every harness reads the same. " +
			"The check also warns where a harness would run MCP tools without asking, and about a repo without " +
			"commits, where only a direct workspace works until the first commit."),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var fs []harness.Finding
			if err := call(api.MProjectCheck, api.WorkspaceRef{Workspace: args[0]}, &fs); err != nil {
				return err
			}
			icon := map[string]string{"ok": "✓", "info": "·", "warn": "!"}
			for _, f := range fs {
				where := f.Repo
				if where == "" {
					where = args[0] // about the whole project
				}
				fmt.Printf("%s %s: %s\n", icon[f.Level], where, f.Message)
			}
			return nil
		},
	}
}

func doctorCmd() *cobra.Command {
	var credentials bool
	c := &cobra.Command{
		Use:   "doctor",
		Short: "Check what sulky needs and say how to fix what is missing",
		Long: long("Where the daemon runs and who started it, its PATH, git, Node.js, each harness (installed, "+
			"logged in, API key), where API keys and forge tokens are kept, the sulky command, sessions still on an "+
			"older version and sessions of projects no longer in config.toml (with the stop that ends them); on Linux "+
			"also linger (running after logout) and the ntfy topic. Exits 1 if a configured project lacks something "+
			"it needs.",
			"--credentials also asks each project's origin, with `git ls-remote` and every prompt off, whether a push "+
				"would find its credentials: ok, missing, passphrase (an ssh key no agent holds), unreachable or no_origin (the repo has no origin). It talks "+
				"to the network, so it runs only when asked; it never changes anything."),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			var r api.SystemCheckResult
			if err := call(api.MSystemCheck, api.SystemCheckParams{Credentials: credentials}, &r); err != nil {
				return err
			}
			by := map[string]string{"install": "launchd (sulky install)", "app": "the sulky app", "manual": "hand"}[r.Owner]
			if r.Owner == "install" && r.OS != "" && !strings.HasPrefix(r.OS, "macOS") {
				by = "systemd (sulky install)" // the daemon may run on another machine
			}
			fmt.Printf("sulky %s (API %d), daemon started by %s\n", r.Daemon, r.API, by)
			if r.Host != "" { // older daemons do not say
				fmt.Printf("on %s, %s %s\n", r.Host, r.OS, r.Arch)
			}
			fmt.Println()
			mark := map[string]string{api.CheckOK: "✓", api.CheckInfo: "·", api.CheckWarn: "!", api.CheckError: "✗"}
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			errs := 0
			for _, it := range r.Items {
				fmt.Fprintf(tw, "%s\t%s\t%s\n", mark[it.Status], it.Title, it.Detail)
				if it.Fix != "" && it.Status != api.CheckOK {
					fmt.Fprintf(tw, "\t\t→ %s\n", it.Fix)
				}
				if it.Status == api.CheckError {
					errs++
				}
			}
			if err := tw.Flush(); err != nil {
				return err
			}
			if credentials {
				printCredentials(os.Stdout, r)
			}
			if errs > 0 {
				return fmt.Errorf("%d requirement(s) missing", errs)
			}
			return nil
		},
	}
	c.Flags().BoolVar(&credentials, "credentials", false, "also check that each project's origin can be reached with the credentials at hand (talks to the network)")
	return c
}

// printCredentials is the section `sulky doctor --credentials` adds: one
// line per repository, and for each that fails what to do.
func printCredentials(out io.Writer, r api.SystemCheckResult) {
	fmt.Fprintln(out)
	if !r.CredentialsChecked {
		// An older daemon drops the param: no answer is not "nothing found".
		fmt.Fprintln(out, "push credentials: this daemon cannot check them – update it")
		return
	}
	cs := r.Credentials
	if len(cs) == 0 {
		fmt.Fprintln(out, "push credentials: no git repository in any project")
		return
	}
	fmt.Fprintln(out, "push credentials (git ls-remote origin, no prompts):")
	mark := map[string]string{api.CredentialOK: "✓", api.CredentialNoOrigin: "·"}
	fix := map[string]string{
		api.CredentialMissing:     "log in or add the key on that machine: `ssh-add` for ssh remotes, a credential helper or `gh auth login` for https",
		api.CredentialPassphrase:  "put the key into an ssh agent on that machine: `ssh-add` (`sulky install` passes the agent's socket to the daemon)",
		api.CredentialUnreachable: "",
	}
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	for _, c := range cs {
		m := mark[c.State]
		if m == "" {
			m = "✗"
		}
		detail := c.State
		if c.Remote != "" {
			detail += "  " + c.Remote
		}
		fmt.Fprintf(tw, "%s\t%s/%s\t%s\n", m, c.Project, c.Repo, detail)
		if c.Detail != "" && c.State != api.CredentialOK {
			fmt.Fprintf(tw, "\t\t%s\n", c.Detail)
		}
		if f := fix[c.State]; f != "" {
			fmt.Fprintf(tw, "\t\t→ %s\n", f)
		}
	}
	tw.Flush()
}
