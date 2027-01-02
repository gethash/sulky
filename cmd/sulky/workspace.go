package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/terminal"
	"github.com/gethash/sulky/internal/workspace"
)

// followSetup streams the setup terminal until it ends and reports the result.
func followSetup(w store.Workspace) error {
	c, err := client()
	if err != nil {
		return err
	}
	defer c.Close()
	fmt.Println("── setup ──")
	code, exited, err := attachTerminal(c, terminal.ID(w.ID, "setup"), false)
	if err != nil {
		return err
	}
	if !exited {
		fmt.Printf("\n(setup keeps running in the background: sulky ws term %s setup)\n", w.Ref())
		return fmt.Errorf("setup not finished")
	}
	// The daemon records the state right after the exit; give it a moment.
	for i := 0; i < 20; i++ {
		var ws []store.Workspace
		if err := c.Call(context.Background(), api.MWorkspaceList, api.WorkspaceListParams{Project: w.ProjectID}, &ws); err == nil {
			for _, x := range ws {
				if x.ID == w.ID && x.State != store.WSSettingUp {
					// A held start refused right after the setup ended well
					// (start_failed) is no failed setup: waitStarted says it.
					if x.State == store.WSError && (x.StateMessage == nil || x.StateMessage.ID != msg.StartFailed) {
						return fmt.Errorf("%s", x.StateDetail)
					}
					fmt.Printf("── setup ok (exit %d) ──\n", code)
					return nil
				}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("setup exited with %d", code)
}

// resolveWorkspace finds an active workspace by its ref ("project/name", or
// "project" for main).
func resolveWorkspace(ref string) (store.Workspace, error) {
	proj, name, ok := strings.Cut(ref, "/")
	if !ok {
		name = "main"
	}
	var wss []store.Workspace
	if err := call(api.MWorkspaceList, api.WorkspaceListParams{Project: proj}, &wss); err != nil {
		return store.Workspace{}, err
	}
	for _, w := range wss {
		if w.Name == name {
			return w, nil
		}
	}
	return store.Workspace{}, fmt.Errorf("no workspace %s", ref)
}

func wsSetupCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "setup <workspace>",
		Short: "Run the project's setup script again",
		Long: long("For example after it failed. A session start held for the workspace runs once the setup " +
			"succeeded; the command waits for it and exits non-zero if the start is refused."),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			// A start held for the workspace runs once the setup ends well (or
			// at once after it was refused, start_failed): follow it, so its
			// refusal shows here too.
			held := false
			if before, err := resolveWorkspace(args[0]); err == nil {
				held = before.StartPending
			}
			var w store.Workspace
			if err := call(api.MWorkspaceSetup, api.WorkspaceRef{Workspace: args[0]}, &w); err != nil {
				return err
			}
			if w.State != store.WSSettingUp {
				if held {
					return waitStarted(w, "", "")
				}
				fmt.Println("no setup script configured – workspace marked ready")
				return nil
			}
			if err := followSetup(w); err != nil || !held {
				return err
			}
			return waitStarted(w, "", "")
		},
	}
}

func wsRunCmd() *cobra.Command {
	var stop, restart, detach bool
	c := &cobra.Command{
		Use:   "run <workspace>",
		Short: "Start the project's run script and attach to it",
		Long: long("The run script (a dev server, say) runs in a terminal the daemon holds; Ctrl-] detaches and " +
			"leaves it running, `sulky ws term <workspace> run` attaches again."),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var info terminal.Info
			if err := call(api.MWorkspaceRun, api.WorkspaceRunParams{Workspace: args[0], Stop: stop, Restart: restart}, &info); err != nil {
				return err
			}
			if stop {
				fmt.Printf("run script stopped (%s)\n", exitText(info))
				return nil
			}
			if detach {
				fmt.Printf("run script started (pid %d) – attach with: sulky ws term %s run\n", info.PID, args[0])
				return nil
			}
			return attachInteractive(info.ID)
		},
	}
	c.Flags().BoolVar(&stop, "stop", false, "stop the run script")
	c.Flags().BoolVar(&restart, "restart", false, "restart it if it already runs")
	c.Flags().BoolVarP(&detach, "detach", "d", false, "start without attaching")
	return c
}

func wsTermCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "term <workspace> [<terminal>]",
		Short: "Attach to a terminal of a workspace",
		Long: long("The daemon holds the terminals, so they outlive it; Ctrl-] detaches. <terminal> is shell (the "+
			"default, a login shell), run, setup or teardown for the project's scripts (only while their terminal "+
			"exists), or any other name for a login shell of that name.",
			"`sulky ws term rename` is the rename command below; to attach to a workspace named rename (such as "+
				"the main workspace of a project named rename), write it as project/workspace: rename/main."),
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := "shell"
			if len(args) == 2 {
				name = args[1]
			}
			p := api.TerminalOpenParams{Workspace: args[0], Name: name}
			if w, h, err := term.GetSize(int(os.Stdout.Fd())); err == nil {
				p.Rows, p.Cols = uint16(h), uint16(w)
			}
			var info terminal.Info
			if err := call(api.MTerminalOpen, p, &info); err != nil {
				return err
			}
			return attachInteractive(info.ID)
		},
	}
	c.AddCommand(wsTermRenameCmd())
	return c
}

func attachInteractive(id string) error {
	c, err := client()
	if err != nil {
		return err
	}
	defer c.Close()
	fmt.Fprintf(os.Stderr, "── attached to %s · Ctrl-] detaches ──\r\n", id)
	code, exited, err := attachTerminal(c, id, true)
	if err != nil {
		return err
	}
	if exited {
		fmt.Fprintf(os.Stderr, "\r\n── exited (%d) ──\r\n", code)
	} else {
		fmt.Fprintf(os.Stderr, "\r\n── detached (still running) ──\r\n")
	}
	return nil
}

func exitText(i terminal.Info) string {
	if i.ExitCode != nil {
		return fmt.Sprintf("exit %d", *i.ExitCode)
	}
	return "stopping"
}

func wsOpenCmd() *cobra.Command {
	var printOnly bool
	var repo, ed string
	c := &cobra.Command{
		Use:   "open <workspace> [<path>[:<line>]]",
		Short: "Open a workspace in your editor",
		Long: long("Opens it in the editor the daemon found on this machine or [editor] in config.toml names: VS Code, " +
			"Grok Build, Windsurf, VSCodium, Zed, Sublime Text, the JetBrains IDEs, Nova, BBEdit or Xcode. A workspace " +
			"with several repos opens as one window where the editor can. With a path it opens that file too, " +
			"with :<line> at that line. --editor takes one of them for this call. For a daemon on another machine the " +
			"editor is one installed here that can open files over SSH (VS Code, Grok Build, Windsurf, Zed; [editor] remote " +
			"picks one), told the SSH host by SULKY_SSH_HOST, which the app sets in the terminals it opens for that daemon; " +
			"without it, or without such an editor, the paths there are printed."),
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			remote, err := daemonRemote()
			if err != nil {
				return err
			}
			// For a daemon on another machine the editor is one of this
			// machine's, so the daemon resolves none.
			q := api.WorkspaceOpenParams{Workspace: args[0], Repo: repo, Remote: remote}
			if !remote {
				q.Editor = ed
			}
			if len(args) == 2 {
				q.Path, q.Line = splitLine(args[1])
			}
			var res api.WorkspaceOpenResult
			if err := call(api.MWorkspaceOpen, q, &res); err != nil {
				return err
			}
			if remote {
				return openRemoteEditor(res, printOnly, ed)
			}
			if printOnly {
				fmt.Println(res.Target)
				if res.File != "" {
					fmt.Println(gotoArg(res))
				}
				if len(res.Argv) > 0 {
					fmt.Println(shellLine(res.Argv))
				}
				return nil
			}
			return openWith(res)
		},
	}
	c.Flags().BoolVar(&printOnly, "print", false, "only print the paths and the command")
	c.Flags().StringVar(&ed, "editor", "", "the `editor` for this call (an id like zed, vscode, goland), instead of [editor]")
	repoFlag(c, &repo)
	return c
}

// openWith runs what workspace.open answered: the command the daemon built
// for its editor, the error when it found none, or, from an older daemon
// that knows no editor but VS Code (neither Argv nor a message), the guess
// the CLI made before.
func openWith(res api.WorkspaceOpenResult) error {
	switch {
	case len(res.Argv) > 0:
		return runEditor(res)
	case res.Msg != nil || res.Note != "":
		return errors.New(cmp.Or(res.Note, "no editor found – set [editor] in config.toml"))
	}
	return openInVSCode(res)
}

// editorWait is how long the command of an editor may run before it is left
// to run on: most return at once, some (a JetBrains launcher) stay while
// the IDE starts.
const editorWait = 10 * time.Second

// runEditor starts the command the daemon built. A failure within
// editorWait is the editor's error; after it the editor is left alone.
func runEditor(res api.WorkspaceOpenResult) error {
	cmd := exec.Command(res.Argv[0], res.Argv[1:]...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("could not start %s: %v – open %s yourself", res.Editor, err, res.Target)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("%s: %v: %s", res.Editor, err, strings.TrimSpace(out.String()))
		}
	case <-time.After(editorWait):
	}
	return nil
}

// shellLine writes argv as one line a shell would read back as it is.
func shellLine(argv []string) string {
	q := make([]string, len(argv))
	for i, a := range argv {
		q[i] = a
		if a == "" || strings.ContainsAny(a, " \t\n'\"\\$`&;|<>()*?[]{}!#~") {
			q[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
	}
	return strings.Join(q, " ")
}

// splitLine takes "path", "path:line" or "path:line:col" (as compilers
// print it); a colon that is part of the name stays in it.
func splitLine(arg string) (string, int) {
	path, line := arg, 0
	for range 2 {
		i := strings.LastIndex(path, ":")
		if i < 0 {
			break
		}
		n, err := strconv.Atoi(path[i+1:])
		if err != nil || n < 0 {
			break
		}
		path, line = path[:i], n // with a column, the line is the one before it
	}
	return path, line
}

// gotoArg is the file and line for `code --goto`.
func gotoArg(res api.WorkspaceOpenResult) string {
	if res.Line > 0 {
		return fmt.Sprintf("%s:%d", res.File, res.Line)
	}
	return res.File
}

// openInVSCode is what an older daemon leaves to the client, which knows
// no editor but VS Code.
func openInVSCode(res api.WorkspaceOpenResult) error {
	args := []string{res.Target}
	if res.File != "" {
		args = append(args, "--goto", gotoArg(res))
	}
	candidates := []string{"code", "/Applications/Visual Studio Code.app/Contents/Resources/app/bin/code"}
	for _, bin := range candidates {
		if p, err := exec.LookPath(bin); err == nil {
			return exec.Command(p, args...).Run()
		}
	}
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("VS Code's `code` command not found – open %s manually", res.Target)
	}
	// open -a takes no --goto: the folder opens, the file with it if given.
	open := []string{"-a", "Visual Studio Code", res.Target}
	if res.File != "" {
		open = append(open, res.File)
	}
	if out, err := exec.Command("open", open...).CombinedOutput(); err != nil {
		return fmt.Errorf("could not start VS Code (%v: %s) – open %s manually", err, strings.TrimSpace(string(out)), res.Target)
	}
	return nil
}

func wsCatCmd() *cobra.Command {
	var q api.WorkspaceFileParams
	c := &cobra.Command{
		Use:   "cat <workspace> <path>",
		Short: "Show the start of a file in a workspace",
		Long:  long("Read-only: links are not followed and binary files are not shown. In an archived workspace, read the newest snapshot or select a finished turn."),
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			var f workspace.FileContent
			q.Workspace, q.Path = args[0], args[1]
			if err := call(api.MWorkspaceFile, q, &f); err != nil {
				return err
			}
			switch {
			case f.Link != "":
				fmt.Printf("%s is a link to %s\n", f.Path, f.Link)
			case f.Binary:
				fmt.Printf("%s is a binary file (%s)\n", f.Path, humanSize(f.Size))
			default:
				fmt.Print(f.Text)
				if f.Truncated {
					fmt.Fprintf(os.Stderr, "\n… %s of %s shown\n", humanSize(int64(len(f.Text))), humanSize(f.Size))
				}
			}
			return nil
		},
	}
	repoFlag(c, &q.Repo)
	c.Flags().IntVar(&q.MaxBytes, "max-bytes", 0, "show at most this many bytes (default 256 KiB, at most 1 MiB)")
	c.Flags().Int64Var(&q.Turn, "turn", 0, "read the archived turn ending at this sequence")
	c.Flags().StringVar(&q.Session, "session", "", "session of the archived turn (default: newest for --turn)")
	return c
}

func wsFilesCmd() *cobra.Command {
	var q api.WorkspaceFilesParams
	c := &cobra.Command{
		Use:   "files <workspace> [<dir>]",
		Short: "List a directory of a workspace with git's status",
		Long:  long("One level of one repo, each entry with its git status and size. In an archived workspace, list the newest snapshot or select a finished turn."),
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			q.Workspace, q.Dir = args[0], ""
			if len(args) == 2 {
				q.Dir = args[1]
			}
			var res api.WorkspaceFilesResult
			if err := call(api.MWorkspaceFiles, q, &res); err != nil {
				return err
			}
			for _, e := range res.Entries {
				name, size := e.Name, ""
				if e.Dir {
					name += "/"
				} else {
					size = humanSize(e.Size)
				}
				fmt.Printf("  %-1s %8s  %s\n", e.Status, size, name)
			}
			if res.Truncated {
				fmt.Printf("  … more than %d entries\n", workspace.MaxFileEntries)
			}
			return nil
		},
	}
	repoFlag(c, &q.Repo)
	c.Flags().BoolVar(&q.Ignored, "ignored", false, "also list ignored files (active workspace only)")
	c.Flags().Int64Var(&q.Turn, "turn", 0, "read the archived turn ending at this sequence")
	c.Flags().StringVar(&q.Session, "session", "", "session of the archived turn (default: newest for --turn)")
	return c
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

func wsDiffCmd() *cobra.Command {
	var stat bool
	var q api.WorkspaceDiffParams
	c := &cobra.Command{
		Use:   "diff <workspace>",
		Short: "Show a workspace's changes per repo",
		Long: long("By default against the base branch: committed, uncommitted and untracked changes. --scope "+
			"uncommitted compares with HEAD; --turn shows what one turn changed (its seq from `sulky s turns`), "+
			"--scope session everything since the session began, --commit one commit against its parent, --scope commits what the branch committed (without the working tree).",
			"An archived workspace (its id from `sulky ws ls --archived`, or its ref) has no working tree: "+
				"--turn, --scope session and --commit still show its history."),
		Example: examples(
			"sulky ws diff web/fix-login --stat",
			"sulky ws diff <id> --turn 42 --session <session>",
			"sulky ws diff web/fix-login -w -U 10 --path src/login.go",
		),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			q.Workspace, q.Patch = args[0], !stat
			if q.Turn != 0 && q.Scope == "" {
				q.Scope = api.DiffTurn
			}
			if q.Commit != "" && q.Scope == "" {
				q.Scope = api.DiffCommit
			}
			var diffs []workspace.RepoDiff
			if err := call(api.MWorkspaceDiff, q, &diffs); err != nil {
				return err
			}
			color := term.IsTerminal(int(os.Stdout.Fd()))
			for _, d := range diffs {
				head := fmt.Sprintf("■ %s  %s ← %s", d.Repo, d.Base, cmp.Or(d.Branch, "working tree"))
				if q.Scope != "" && q.Scope != api.DiffBase {
					head = fmt.Sprintf("■ %s  %s", d.Repo, q.Scope)
					switch q.Scope {
					case api.DiffTurn:
						head += fmt.Sprintf(" %d", q.Turn)
					case api.DiffCommit:
						head += " " + q.Commit
					}
				}
				if pos := position(d.Ahead, d.Behind, d.BehindOrigin); pos != "" {
					head += "  " + pos
				}
				if color {
					head = "\033[1m" + head + "\033[0m"
				}
				fmt.Println(head)
				if d.Error != "" {
					fmt.Println("  !", d.Error)
					continue
				}
				if len(d.Files) == 0 {
					fmt.Println("  no changes")
					continue
				}
				if stat {
					printNumstat(d)
					continue
				}
				printPatch(d.Patch, color)
				if d.Truncated {
					fmt.Println("… (patch truncated)")
				}
			}
			return nil
		},
	}
	c.Flags().BoolVar(&stat, "stat", false, "only lines added and deleted per file")
	c.Flags().StringVar(&q.Scope, "scope", "", "what to compare: base, uncommitted, turn, session, commit or commits (default: base)")
	c.Flags().Int64Var(&q.Turn, "turn", 0, "the turn to show, by its `seq` from sulky s turns (implies --scope turn)")
	c.Flags().StringVar(&q.Session, "session", "", "the session `id` for --scope turn or session (default: the workspace's newest)")
	c.Flags().StringVar(&q.Commit, "commit", "", "the commit to show, by its `sha` (implies --scope commit)")
	c.Flags().StringVar(&q.Repo, "repo", "", "only this `repo`'s changes (default: every repo)")
	c.Flags().StringVar(&q.Path, "path", "", "only this `file` or folder, relative to the repo")
	c.Flags().BoolVarP(&q.IgnoreWhitespace, "ignore-whitespace", "w", false, "leave changes in whitespace out of the patch (files and --stat still count them)")
	c.Flags().IntVarP(&q.Context, "context", "U", 0, "`lines` of context around each change (default: git's 3)")
	return c
}

func printPatch(p string, color bool) {
	if !color {
		fmt.Print(p)
		return
	}
	for _, l := range strings.SplitAfter(p, "\n") {
		switch {
		case strings.HasPrefix(l, "diff --git"), strings.HasPrefix(l, "+++"), strings.HasPrefix(l, "---"):
			fmt.Print("\033[1m" + l + "\033[0m")
		case strings.HasPrefix(l, "@@"):
			fmt.Print("\033[36m" + l + "\033[0m")
		case strings.HasPrefix(l, "+"):
			fmt.Print("\033[32m" + l + "\033[0m")
		case strings.HasPrefix(l, "-"):
			fmt.Print("\033[31m" + l + "\033[0m")
		default:
			fmt.Print(l)
		}
	}
}

func wsArchiveCmd() *cobra.Command {
	var force, deleteBranch, dryRun, stop bool
	c := &cobra.Command{
		Use:   "archive <workspace>",
		Short: "Archive a workspace and remove its worktrees",
		Long: long("Runs the teardown script, stops the terminals, removes the worktrees and frees the ports; "+
			"the session history stays. Uncommitted changes refuse it unless --force.",
			"An active agent refuses it unless --stop, which stops it first: one that waits for you, and one mid-turn "+
				"(that turn ends unfinished). An open approval and a handed-off agent refuse it even then.",
			"--delete-branch also deletes the branches sulky created for the workspace, once their work landed "+
				"(--force: also before). A direct workspace leaves the project folder alone, and so does main: "+
				"a fresh main follows it right away.",
			"The history stays readable by the workspace's id (`sulky ws ls --archived`): its sessions, the diff of "+
				"each turn and run, and its commits while the branch exists. `sulky ws restore` brings it back."),
		Example: examples(
			"sulky ws archive web/fix-login --dry-run",
			"sulky ws archive web/fix-login --delete-branch",
			"sulky ws archive web/fix-login --stop",
		),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var res api.WorkspaceArchiveResult
			c, err := client()
			if err != nil {
				return err
			}
			defer c.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			defer cancel()
			q := api.WorkspaceArchiveParams{Workspace: args[0], Force: force, DeleteBranch: deleteBranch, Stop: stop}
			if dryRun {
				// A method of its own: a daemon without it refuses instead
				// of archiving.
				var chk api.WorkspaceArchiveCheckResult
				if err := c.Call(ctx, api.MWorkspaceArchiveCheck, q, &chk); err != nil {
					return err
				}
				refused := false
				for _, ch := range chk.Checks {
					switch {
					case ch.Kind == "":
						fmt.Printf("  ok      %s\n", ch.Repo)
					case ch.OK && ch.Kind == "stop":
						fmt.Printf("  stops   %s\n", ch.Reason)
					case ch.OK:
						fmt.Printf("  forced  %s\n", ch.Reason)
					default:
						refused = true
						fmt.Printf("  refused %s\n", ch.Reason)
					}
				}
				if refused {
					return fmt.Errorf("archive would be refused")
				}
				fmt.Printf("workspace %s can be archived\n", args[0])
				return nil
			}
			if err := c.Call(ctx, api.MWorkspaceArchive, q, &res); err != nil {
				return err
			}
			if res.Stopped != "" {
				fmt.Println("stopped session", res.Stopped)
			}
			if res.Teardown != "" {
				fmt.Println("teardown:", res.Teardown)
			}
			fmt.Printf("workspace %s archived\n", args[0])
			if res.Main != "" {
				fmt.Printf("a fresh %s starts empty\n", res.Main)
			}
			return nil
		},
	}
	c.Flags().BoolVar(&force, "force", false, "archive even with uncommitted changes, which are lost")
	c.Flags().BoolVar(&deleteBranch, "delete-branch", false, "also delete the branches sulky created for it")
	c.Flags().BoolVar(&stop, "stop", false, "stop its agent first, also mid-turn")
	dryRunFlag(c, &dryRun)
	return c
}

// printNumstat lists +/− per file; copy_files are marked, as a commit never
// takes them.
func printNumstat(d workspace.RepoDiff) {
	var added, deleted int
	for _, f := range d.Numstat {
		size := fmt.Sprintf("+%d −%d", f.Added, f.Deleted)
		if f.Binary {
			size = "binary"
		}
		note := ""
		if slices.Contains(d.CopyFiles, f.Path) {
			note = "  (copy_files, never committed)"
		} else if slices.Contains(d.Untracked, f.Path) {
			note = "  (untracked)"
		}
		path := f.Path
		if f.OldPath != "" {
			path = f.OldPath + " → " + f.Path
		}
		st := f.Status
		if st == "" {
			st = " "
		}
		fmt.Printf("  %-12s %s %s%s\n", size, st, path, note)
		added += f.Added
		deleted += f.Deleted
	}
	fmt.Printf("  %d files, +%d −%d\n", len(d.Numstat), added, deleted)
}

// position says where a branch stands: "2 ahead · 1 behind · origin 3 newer".
func position(ahead, behind, behindOrigin int) string {
	var parts []string
	if ahead > 0 {
		parts = append(parts, fmt.Sprintf("%d ahead", ahead))
	}
	if behind > 0 {
		parts = append(parts, fmt.Sprintf("%d behind", behind))
	}
	if behindOrigin > 0 {
		parts = append(parts, fmt.Sprintf("origin %d newer", behindOrigin))
	}
	return strings.Join(parts, " · ")
}

func wsSessionsCmd() *cobra.Command {
	var before int64
	var limit int
	c := &cobra.Command{
		Use:   "sessions <workspace>",
		Short: "List a workspace's sessions, newest first",
		Long: long("Each session is one run of the workspace's agent. A full page ends with the command that "+
			"lists the older ones (--before).",
			"An archived workspace's sessions are listed by its id (`sulky ws ls --archived`) or its ref. A "+
				"restored workspace goes on with the runs of the one it was restored from, after a line that says so."),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var res api.WorkspaceSessionsResult
			if err := call(api.MWorkspaceSessions, api.WorkspaceSessionsParams{Workspace: args[0], Before: before, Limit: limit}, &res); err != nil {
				return err
			}
			if len(res.Sessions) == 0 {
				fmt.Println("no sessions yet")
				return nil
			}
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "SESSION\tHARNESS\tSTATE\tSTARTED\tENDED\tTITLE")
			wsID := ""
			for _, s := range res.Sessions {
				if s.WorkspaceID != wsID { // the runs of a workspace it was restored from
					wsID = s.WorkspaceID
					for _, w := range res.RestoredFrom {
						if w.ID == wsID {
							fmt.Fprintf(tw, "── restored from archive · %s (%s), archived %s ──\n", w.Ref(), w.ID, time.UnixMilli(w.ArchivedAt).Format("01-02 15:04"))
						}
					}
				}
				ended := "running"
				if s.EndedAt != 0 {
					ended = time.UnixMilli(s.EndedAt).Format("01-02 15:04")
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", s.ID, s.Harness, s.State, time.UnixMilli(s.CreatedAt).Format("01-02 15:04"), ended, trunc(s.Title, 50))
			}
			if err := tw.Flush(); err != nil {
				return err
			}
			if res.More {
				last := res.Sessions[len(res.Sessions)-1]
				fmt.Printf("older ones: sulky ws sessions %s --before %d\n", args[0], last.CreatedAt)
			}
			return nil
		},
	}
	c.Flags().Int64Var(&before, "before", 0, "only sessions started before this `time` (unix ms, as the hint under a full page prints it)")
	c.Flags().IntVar(&limit, "limit", 0, "at most this many sessions (default 50)")
	return c
}

// listArchived prints workspace.list {archived}: id, ref, title, when it
// was archived and each repo's branch status.
func listArchived(p api.WorkspaceListParams, args []string) error {
	var wss []store.Workspace
	if err := call(api.MWorkspaceList, p, &wss); err != nil {
		return err
	}
	if len(wss) == 0 {
		fmt.Println("no archived workspaces")
		return nil
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tWORKSPACE\tTITLE\tARCHIVED\tBRANCHES")
	for _, w := range wss {
		var bs []string
		for _, r := range w.Repos {
			switch {
			case r.BranchState != "":
				bs = append(bs, r.Branch+" "+r.BranchState)
			case w.Kind == store.KindDirect && r.IsGit:
				bs = append(bs, "(project folder)")
			}
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", w.ID, w.Ref(), trunc(w.Title, 40), time.UnixMilli(w.ArchivedAt).Format("01-02 15:04"), strings.Join(bs, ", "))
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	limit := cmp.Or(p.Limit, 50)
	if len(wss) == limit {
		cmd := "sulky ws ls --archived"
		if len(args) == 1 {
			cmd += " " + args[0]
		}
		fmt.Printf("older ones: %s --before %d\n", cmd, wss[len(wss)-1].ArchivedAt)
	}
	return nil
}

func wsRestoreCmd() *cobra.Command {
	var q api.WorkspaceRestoreParams
	c := &cobra.Command{
		Use:   "restore <id|workspace>",
		Short: "Bring an archived workspace back",
		Long: long("Makes a new workspace from an archived one (its id from `sulky ws ls --archived`, or its "+
			"ref for the most recently archived of that name, even while an active workspace has the name): a "+
			"worktree on its old branch where that still exists and holds the archived work, else on a new "+
			"sulky/<name> from its base; a direct workspace works in the project folder again. The setup runs "+
			"as for `sulky ws new`.",
			"--place chooses where it works instead: new (a worktree), branch (a worktree on the existing "+
				"--branch) or direct (the project folder, which stays as it is; the archived work stays on its "+
				"branch). --branch names the branch every repo works on: one that holds the archived work is "+
				"continued, a new one starts at the commit the archived worktree had, so the work goes on there. "+
				"A branch with other work is refused, with a free one to take.",
			"Its earlier runs stay readable: `sulky ws sessions` goes on into them. An agent starts only with "+
				"--prompt. A name an active workspace has is refused, with a free one to take (--name); so is "+
				"the old name when its branch was made again since and holds other work."),
		Example: examples(
			"sulky ws restore web/fix-login --dry-run",
			"sulky ws restore <id> --name fix-login-2 --prompt 'finish the tests'",
			"sulky ws restore web/fix-login --branch fix-login-redo",
			"sulky ws restore web/fix-login --place direct",
		),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			switch q.Place {
			case "", api.PlaceNew, api.PlaceBranch, api.PlaceDirect:
			default:
				return fmt.Errorf("--place must be new, branch or direct, got %q", q.Place)
			}
			if q.Place == api.PlaceBranch && q.Branch == "" {
				return fmt.Errorf("--place branch needs --branch <existing branch> (see `sulky project branches`)")
			}
			if q.Place == api.PlaceDirect && q.Branch != "" {
				return fmt.Errorf("--place direct works on what the project folder has checked out: it takes no --branch")
			}
			q.Workspace = args[0]
			var res api.WorkspaceRestoreResult
			err := call(api.MWorkspaceRestore, q, &res)
			if err != nil {
				if res.SuggestedName != "" {
					return fmt.Errorf("%v\n  → sulky ws restore %s --name %s", err, args[0], res.SuggestedName)
				}
				if res.SuggestedBranch != "" {
					return fmt.Errorf("%v\n  → sulky ws restore %s --branch %s", err, args[0], res.SuggestedBranch)
				}
				return err
			}
			for _, r := range res.Repos {
				fmt.Printf("  %-8s %s\n", strings.TrimPrefix(r.Repo, res.Workspace.ProjectID+"/"), r.Note)
			}
			if q.DryRun {
				fmt.Printf("%s can be restored as %s%s\n", args[0], res.Workspace.Ref(), restorePlace(res.Workspace))
				return nil
			}
			fmt.Printf("workspace %s restored (from %s)\n", res.Workspace.Ref(), res.Workspace.RestoredFrom)
			if res.Workspace.State == store.WSSettingUp {
				return followSetup(res.Workspace)
			}
			return nil
		},
	}
	c.Flags().StringVar(&q.Name, "name", "", "the restored workspace's `name` (default: the archived one's)")
	c.Flags().StringVar(&q.Prompt, "prompt", "", "start an agent with this `prompt` once the workspace is ready")
	c.Flags().StringVar(&q.Place, "place", "", "where it works: new, branch or direct (default: where the archived one worked)")
	c.Flags().StringVar(&q.Branch, "branch", "", "the `branch` every repo works on (default: the archived one's, else sulky/<name>)")
	dryRunFlag(c, &q.DryRun)
	return c
}

// restorePlace says where a restored workspace works, for the dry run.
func restorePlace(w store.Workspace) string {
	if w.Kind != store.KindWorktree {
		return " in the project folder"
	}
	return " in a worktree"
}

func wsPurgeCmd() *cobra.Command {
	var yes, all bool
	var before, project string
	c := &cobra.Command{
		Use:   "purge [<id|project/workspace>]",
		Short: "Delete the history of archived workspaces",
		Long: long("Permanently removes the archived workspace's sessions, turn history, and snapshot refs. "+
			"Branches and the commits on them stay. Use the archive id from `sulky ws ls --archived` to choose a "+
			"specific archive, or the full ref to choose the newest archive of that name. Requires --yes.",
			"--all or --archived-before <age> (e.g. 30d, 36h) pick the archives instead, optionally of one project. "+
				"Without --yes they only list what would go: each archive with the time it was archived, its runs "+
				"and its branches. With --yes the archives are purged one after the other; one that fails stays "+
				"archived and is named."),
		Example: examples(
			"sulky ws purge web/fix-login --yes",
			"sulky ws purge --archived-before 30d",
			"sulky ws purge --all --project web --yes"),
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("archived-before") && before == "" {
				return fmt.Errorf("--archived-before needs an age (e.g. 30d, 36h)")
			}
			filter := all || before != "" || project != ""
			if len(args) == 1 && filter {
				return fmt.Errorf("purge either one archive or by --all / --archived-before, not both")
			}
			if len(args) == 0 {
				return purgeFiltered(all, before, project, yes)
			}
			if !yes {
				return fmt.Errorf("purging archive history requires --yes")
			}
			var res api.WorkspacePurgeResult
			if err := call(api.MWorkspacePurge, api.WorkspacePurgeParams{Workspace: args[0], Confirm: yes}, &res); err != nil {
				if len(res.Repos) > 0 {
					fmt.Fprintf(cmd.ErrOrStderr(), "snapshot refs removed from %s\n", strings.Join(res.Repos, ", "))
				}
				return err
			}
			fmt.Printf("purged history for %s (%s)\n", res.Workspace, res.ID)
			return nil
		},
	}
	yesFlag(c, &yes, "confirm deleting the archived history")
	c.Flags().BoolVar(&all, "all", false, "every archive (of --project, if given)")
	c.Flags().StringVar(&before, "archived-before", "", "the archives archived longer ago than this (whole days or a duration, e.g. 30d or 36h)")
	projectFlag(c, &project, "")
	return c
}

// purgeFiltered is ws purge with --all or --archived-before: a report, or
// with yes the purge, one line per archive.
func purgeFiltered(all bool, before, project string, yes bool) error {
	q := api.WorkspacePurgeParams{All: all, Project: project, Confirm: yes}
	switch {
	case all && before != "":
		return fmt.Errorf("--all or --archived-before, not both")
	case before != "":
		age, err := config.ParseAge(before)
		if err != nil {
			return err
		}
		q.ArchivedBefore = time.Now().Add(-age).UnixMilli()
	case !all:
		return fmt.Errorf("name an archive, or pick them with --all or --archived-before <age>")
	}
	var res api.WorkspacePurgeResult
	err := call(api.MWorkspacePurge, q, &res)
	if len(res.Items) == 0 {
		if err != nil {
			return err
		}
		fmt.Println("no archive to purge")
		return nil
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	failed := 0
	for _, it := range res.Items {
		runs := fmt.Sprintf("%d runs", it.Runs)
		if it.Runs == 1 {
			runs = "1 run"
		}
		facts := []string{"archived " + time.UnixMilli(it.ArchivedAt).Format("01-02 15:04"), runs}
		for _, b := range it.Branches {
			facts = append(facts, b.Branch+" "+b.State)
		}
		status := "would purge"
		switch {
		case it.Error != "":
			status, failed = "failed: "+it.Error, failed+1
		case it.Done:
			status = "purged"
		case res.Applied:
			status = "not purged"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\n", it.Workspace, strings.Join(facts, " · "), status)
	}
	_ = tw.Flush()
	if err != nil {
		return err
	}
	if !res.Applied {
		fmt.Println("\ndry run – run again with --yes to purge (sessions, turn history and snapshots; branches and their commits stay)")
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d archives not purged", failed, len(res.Items))
	}
	return nil
}
