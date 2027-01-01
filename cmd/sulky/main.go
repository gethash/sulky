// Command sulky is the daemon, the CLI client and (hidden) the per-session shim.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/agentmcp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/daemon"
	"github.com/gethash/sulky/internal/paths"
	"github.com/gethash/sulky/internal/shim"
	"github.com/gethash/sulky/internal/terminal"
)

var version = "dev"

func main() {
	daemon.Version = version
	shim.Version = version
	if err := newRoot().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "sulky:", err)
		os.Exit(1)
	}
}

// The groups of `sulky --help`, in the order they are shown; every visible
// top-level command belongs to one (TestCLILint).
const (
	groupAttention = "attention"
	groupWorkspace = "workspaces"
	groupSession   = "sessions"
	groupProject   = "projects"
	groupAccounts  = "accounts"
	groupSetup     = "setup"
)

// newRoot builds the whole command tree; TestCLIReference renders it.
func newRoot() *cobra.Command {
	root := &cobra.Command{
		Use:   "sulky",
		Short: "Run coding agents in worktrees, answer them in one inbox",
		Long: long(
			"sulky runs coding agents (Claude Code, OpenCode, Codex, Antigravity CLI) over the Agent Client Protocol in git worktrees "+
				"across many projects. A daemon drives them; sessions survive its restarts, and everything that waits "+
				"for you collects in one inbox. The commands talk to the running daemon: start it with `sulky install` "+
				"(or the app), check the setup with `sulky doctor`.",
			"Arguments name things the same way in every command:",
			"  <project>    a project's id, as in config.toml\n"+
				"  <workspace>  <project>/<name>, or <project> alone for its main workspace\n"+
				"  <target>     a session id, or a <workspace> for its newest session",
		),
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.PersistentFlags().StringVar(&socketFlag, "socket", "", "the daemon socket to use (default $SULKY_SOCKET, else $SULKY_HOME/run/sulky.sock); for a daemon reached over an SSH socket forward")
	root.AddGroup(
		&cobra.Group{ID: groupAttention, Title: "Inbox and overview:"},
		&cobra.Group{ID: groupWorkspace, Title: "Workspaces:"},
		&cobra.Group{ID: groupSession, Title: "Sessions:"},
		&cobra.Group{ID: groupProject, Title: "Projects and policies:"},
		&cobra.Group{ID: groupAccounts, Title: "Harnesses and forges:"},
		&cobra.Group{ID: groupSetup, Title: "Daemon and setup:"},
	)
	// Short, then Long: cobra shows only Long where there is one, and the
	// Long texts go on from the Short.
	root.SetHelpTemplate(`{{with .Short}}{{. | trimTrailingWhitespaces}}

{{end}}{{with .Long}}{{. | trimTrailingWhitespaces}}

{{end}}{{if or .Runnable .HasSubCommands}}{{.UsageString}}{{end}}`)
	root.SetHelpCommandGroupID(groupSetup)
	root.SetCompletionCommandGroupID(groupSetup)
	add := func(group string, cmds ...*cobra.Command) {
		for _, c := range cmds {
			c.GroupID = group
			root.AddCommand(c)
		}
	}
	add(groupAttention, statusCmd(), inboxCmd(), approveCmd("approve", "allow_once"), approveCmd("deny", "reject_once"), answerCmd(), uiCmd())
	add(groupWorkspace, wsCmd())
	add(groupSession, sessionCmd(), searchCmd())
	add(groupProject, projectCmd(), policyCmd())
	add(groupAccounts, harnessCmd(), forgeCmd())
	add(groupSetup, installCmd(), uninstallCmd(), doctorCmd(), logCmd(), pathCmd(), notifyCmd(), daemonCmd())
	root.AddCommand(shimCmd(), tshimCmd(), mcpCmd())             // hidden: the daemon starts them
	root.AddCommand(sshGuardCmd(), sshAskpassCmd(), editorCmd()) // hidden: the Mac app runs them
	refuseUnknownSubcommands(root)
	// A group runs only to show its help (refuseUnknownSubcommands), so
	// its usage leaves out the line that would offer it as a command.
	root.SetUsageTemplate(strings.Replace(root.UsageTemplate(), "{{if .Runnable}}",
		`{{if and .Runnable (not (index .Annotations "`+groupAnnotation+`"))}}`, 1))
	return root
}

// groupAnnotation marks a command that only holds others.
const groupAnnotation = "sulky.group"

// refuseUnknownSubcommands gives every command under c that only holds
// others an Args that fails on a word naming none of them. cobra would print
// such a command's help and exit 0, so `sulky ws archiv x` looked like it
// worked; running one without a word still shows its help.
func refuseUnknownSubcommands(c *cobra.Command) {
	for _, s := range c.Commands() {
		refuseUnknownSubcommands(s)
	}
	if c.Runnable() || !c.HasSubCommands() {
		return
	}
	c.Args = noSubcommand
	c.RunE = func(c *cobra.Command, _ []string) error { return c.Help() }
	if c.Annotations == nil {
		c.Annotations = map[string]string{}
	}
	c.Annotations[groupAnnotation] = "true"
}

// isGroup reports whether c only holds other commands.
func isGroup(c *cobra.Command) bool { return c.Annotations[groupAnnotation] != "" }

// noSubcommand is the Args of a command whose only words are its
// subcommands' names: anything else is an error, with cobra's suggestions.
func noSubcommand(c *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}
	if c.SuggestionsMinimumDistance <= 0 {
		c.SuggestionsMinimumDistance = 2
	}
	text := fmt.Sprintf("unknown command %q for %q", args[0], c.CommandPath())
	if s := c.SuggestionsFor(args[0]); len(s) > 0 {
		text += "\n\nDid you mean this?\n\t" + strings.Join(s, "\n\t")
	}
	return errors.New(text)
}

// long joins paragraphs with a blank line and wraps each at 80 columns, so
// help texts read the same in every terminal and in docs/reference/cli.md.
// A paragraph whose lines start with two spaces is kept as written.
func long(paragraphs ...string) string {
	out := make([]string, 0, len(paragraphs))
	for _, p := range paragraphs {
		if strings.HasPrefix(p, "  ") {
			out = append(out, p)
			continue
		}
		var lines []string
		line := ""
		for _, w := range strings.Fields(p) {
			if line != "" && len([]rune(line))+1+len([]rune(w)) > 80 {
				lines = append(lines, line)
				line = w
				continue
			}
			if line != "" {
				line += " "
			}
			line += w
		}
		out = append(out, strings.Join(append(lines, line), "\n"))
	}
	return strings.Join(out, "\n\n")
}

// examples indents invocations the way cobra's help shows them. Each one
// must run as written (TestCLILint parses them).
func examples(lines ...string) string {
	return "  " + strings.Join(lines, "\n  ")
}

// Flags several commands share, worded once.

func jsonFlag(c *cobra.Command, v *bool) {
	c.Flags().BoolVar(v, "json", false, "print the API result as JSON")
}

// withDefault adds what an empty value means.
func withDefault(usage, def string) string {
	if def == "" {
		return usage
	}
	return usage + " (default: " + def + ")"
}

// agentFlags are --harness, --model, --mode and --effort of a command
// that starts or changes a session (harness nil: it cannot change); def
// says what an empty value means.
func agentFlags(c *cobra.Command, harness, model, mode, effort *string, def string) {
	if harness != nil {
		c.Flags().StringVar(harness, "harness", "", withDefault("the harness to run", def))
	}
	c.Flags().StringVar(model, "model", "", withDefault("the model, as the agent names it", def))
	c.Flags().StringVar(mode, "mode", "", withDefault("the mode, e.g. default or plan", def))
	c.Flags().StringVar(effort, "effort", "", withDefault("the reasoning effort, e.g. low or high", def))
}

func attachFlag(c *cobra.Command, v *[]string) {
	c.Flags().StringArrayVar(v, "attach", nil, "a `file` or image to send with the prompt (repeatable)")
}

func dryRunFlag(c *cobra.Command, v *bool) {
	c.Flags().BoolVar(v, "dry-run", false, "only show what would happen; change nothing")
}

func repoFlag(c *cobra.Command, v *string) {
	c.Flags().StringVar(v, "repo", "", "the `repo` meant, when the workspace has several")
}

func stopFlag(c *cobra.Command, v *string) {
	c.Flags().StringVar(v, "stop", "", "the `stop`: plan, ask, edits or auto")
}

func subagentFlag(c *cobra.Command, v *string) {
	c.Flags().StringVar(v, "subagent", "", "only this subagent, by its `id` from sulky s subagents")
}

// yesFlag is -y/--yes of a command that asks before it goes ahead, or that
// wants a confirm for a step the person must mean (removing, restoring
// files, ending the approvals guard). It only answers that question:
// overriding a check is a flag of its own, such as ws archive --force.
func yesFlag(c *cobra.Command, v *bool, usage string) {
	c.Flags().BoolVarP(v, "yes", "y", false, usage)
}

// workspaceFlag is --workspace, a <workspace> a command narrows to. --ws,
// the spelling sulky search had, still works but is no longer shown.
func workspaceFlag(c *cobra.Command, v *string, usage string) {
	c.Flags().StringVar(v, "workspace", "", usage)
	c.Flags().StringVar(v, "ws", "", usage)
	_ = c.Flags().MarkHidden("ws")
}

// projectFlag is --project, which narrows a list to one project. -p means
// the prompt (sulky ws new); a command that once took -p for the project
// passes oldShort "p" and keeps it working, hidden and with a deprecation
// note.
func projectFlag(c *cobra.Command, v *string, oldShort string) {
	c.Flags().StringVarP(v, "project", oldShort, "", "only this project")
	if oldShort != "" {
		_ = c.Flags().MarkShorthandDeprecated("project", "use --project; -p is the prompt of sulky ws new")
	}
}

func hostFlag(c *cobra.Command, v *string) {
	c.Flags().StringVar(v, "host", "", "the GitLab or Forgejo instance, e.g. git.example.org (default: gitlab.com, codeberg.org); GitHub has one account for every host")
}

func layout() paths.Layout {
	l, err := paths.Default()
	if err != nil {
		fmt.Fprintln(os.Stderr, "sulky:", err)
		os.Exit(1)
	}
	return l
}

func daemonCmd() *cobra.Command {
	var debug, logFile bool
	c := &cobra.Command{
		Use:   "daemon",
		Short: "Run the daemon in the foreground",
		Long: long("Runs the daemon in this terminal until it is interrupted. Sessions and terminals run in "+
			"processes of their own, so stopping the daemon ends none of them; the next daemon takes them over.",
			"`sulky install` runs the daemon as a launchd agent (macOS) or systemd user unit (Linux) instead."),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			opts := daemon.Options{Layout: layout()}
			if logFile {
				l := layout()
				if err := l.Ensure(); err != nil {
					return err
				}
				if err := logToFile(l.DaemonLog()); err != nil {
					return err
				}
				opts.LogFile = l.DaemonLog()
			}
			lvl := slog.LevelInfo
			if debug {
				lvl = slog.LevelDebug
			}
			log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: lvl}))
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			opts.Log = log
			return daemon.Run(ctx, opts)
		},
	}
	c.Flags().BoolVar(&debug, "debug", false, "log at debug level")
	c.Flags().BoolVar(&logFile, "log", false, "write the log to $SULKY_HOME/logs/sulky.log instead of the terminal (as sulky install runs it)")
	return c
}

func tshimCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "tshim <spec>",
		Short:  "Run one terminal so it outlives the daemon",
		Hidden: true,
		Args:   cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			signal.Ignore(syscall.SIGHUP, syscall.SIGPIPE)
			return terminal.RunShim(args[0])
		},
	}
}

// mcpCmd is sulky's own MCP server for an agent session; the daemon puts
// it into every session's session/new (with --no-git where the workspace
// has no git repo).
func mcpCmd() *cobra.Command {
	var session string
	var noCommit, noGit, orchestrate bool
	var maxWait int
	c := &cobra.Command{
		Use:    "mcp --session <id>",
		Short:  "Serve sulky's agent tools over MCP on stdio",
		Long:   long("The tools commit, pull_request, pr_status and read_terminal for one agent session; the daemon adds this server to every session unless the project sets sulky_tools = false, with --no-git where the workspace has no git repo."),
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if session == "" {
				return fmt.Errorf("--session is required")
			}
			if maxWait < 0 {
				return fmt.Errorf("--max-wait must not be negative")
			}
			s := &agentmcp.Server{Session: session, NoCommit: noCommit, NoGit: noGit, Orchestrate: orchestrate, WaitCap: maxWait, Call: localCall, Version: version}
			return s.Serve(os.Stdin, os.Stdout)
		},
	}
	c.Flags().StringVar(&session, "session", "", "the session the tools act for")
	c.Flags().BoolVar(&noCommit, "no-commit", false, "leave out the commit tool")
	c.Flags().BoolVar(&noGit, "no-git", false, "leave out the git tools commit, pull_request and pr_status")
	c.Flags().BoolVar(&orchestrate, "orchestrate", false, "offer the tools that start and follow agents in other workspaces")
	c.Flags().IntVar(&maxWait, "max-wait", 0, fmt.Sprintf("seconds one call of the tool wait blocks at most (0: %d)", agentmcp.MaxWait))
	return c
}

func shimCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "shim <session-id>",
		Short:  "Run one agent session so it outlives the daemon",
		Hidden: true,
		Args:   cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return shim.Run(layout(), args[0])
		},
	}
}

// socketFlag is --socket: the daemon socket clients connect to. Empty means
// $SULKY_SOCKET, else the layout's socket.
var socketFlag string

// client connects to the daemon: --socket, else $SULKY_SOCKET, else the
// layout's socket. It refuses a daemon whose API range does not take this
// sulky (api.CheckVersion): a daemon still running from before an update,
// or a remote host's, may speak another API.
func client() (*api.Client, error) {
	socket, _, err := paths.ResolveSocket(socketFlag, os.Getenv)
	if err != nil {
		fmt.Fprintln(os.Stderr, "sulky:", err)
		os.Exit(1)
	}
	c, err := api.Dial(socket)
	if err != nil {
		return nil, err
	}
	if err := checkAPI(c); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

// checkAPI asks the daemon for its API range and checks this sulky is in it.
func checkAPI(c *api.Client) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var v api.VersionResult
	if err := c.Call(ctx, api.MVersion, nil, &v); err != nil {
		return err
	}
	return api.CheckVersion(v)
}

func call(method string, params, result any) error {
	c, err := client()
	if err != nil {
		return err
	}
	defer c.Close()
	return callOn(c, method, params, result)
}

// localCall is call on the layout's socket, never --socket or
// SULKY_SOCKET: for the hidden commands the daemon itself starts (the
// agents' MCP server), which always talk to their own daemon.
func localCall(method string, params, result any) error {
	c, err := api.Dial(layout().APISocket())
	if err != nil {
		return err
	}
	defer c.Close()
	return callOn(c, method, params, result)
}

// callOn calls method on an open client.
func callOn(c *api.Client, method string, params, result any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	return olderDaemon(method, c.Call(ctx, method, params, result))
}

// olderDaemon says what "method not found" means: after an update the
// running daemon may still be the old binary.
func olderDaemon(method string, err error) error {
	var ae *api.Error
	if errors.As(err, &ae) && ae.Code == acp.CodeMethodNotFound {
		return fmt.Errorf("the daemon does not know %s: it is older than this sulky – restart it (sulky install, or quit and reopen the app)", method)
	}
	return err
}
