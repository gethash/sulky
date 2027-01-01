package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/bus"
)

func projectCloneCmd() *cobra.Command {
	var id, name string
	var agent projectAgentFlags
	c := &cobra.Command{
		Use:   "clone <url> [dir]",
		Short: "Clone a repository and add it as a project",
		Long: long("<url> is an https://, ssh://, git:// or file:// URL, an scp-like user@host:path, or a path to a local "+
			"repository. [dir] is where to clone to; by default [daemon] clone_dir (~/src) plus the repository's name. "+
			"It must not exist or be an empty folder. The project is added as `sulky project add` does, with the clone "+
			"as its one repo; --id and --name choose its id and display name (default: made from the repository's name). "+
			"--harness, --model, --mode, --effort, --branching and --commit-trailer set what the project starts with, "+
			"as for `sulky project add`; they are checked before git starts, so a setting the daemon refuses clones nothing.",
			"git runs as it does for you on the daemon's machine, with its ssh agent and credential helpers, but without "+
				"a prompt. It runs no code of the repository: no hooks, no filters (Git LFS files arrive as pointer "+
				"files), no submodules. A clone that fails or is cancelled (Ctrl-C) leaves nothing behind."),
		Example: examples(
			"sulky project clone git@github.com:gethash/sulky.git",
			"sulky project clone https://example.org/team/shop.git ~/work/shop --id shop --name Shop",
			"sulky project clone git@github.com:gethash/sulky.git --harness opencode --branching direct",
		),
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			q := api.ProjectCloneParams{URL: args[0], ID: id, Name: name, ProjectAgent: agent.params(cmd)}
			if len(args) == 2 {
				q.Dir = clientPath(args[1])
			}
			return runProjectClone(q)
		},
	}
	c.Flags().StringVar(&id, "id", "", "the project's id (default: from the repository's name)")
	c.Flags().StringVar(&name, "name", "", "the display name (default: the id)")
	agent.register(c)
	return c
}

// runProjectClone starts the clone and follows it until the daemon says it
// ended. The progress is drawn on one line when stderr is a terminal; Ctrl-C
// cancels the clone and waits for it to clean up.
func runProjectClone(q api.ProjectCloneParams) error {
	c, err := client()
	if err != nil {
		return err
	}
	defer c.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	// Subscribed first: events can arrive before the answer to the call.
	if err := c.Call(ctx, api.MSubscribe, api.SubscribeParams{Topics: []string{"all"}}, nil); err != nil {
		return err
	}
	var res api.ProjectCloneResult
	if err := olderDaemon(api.MProjectClone, c.Call(ctx, api.MProjectClone, q, &res)); err != nil {
		return err
	}
	fmt.Printf("cloning %s into %s\n", q.URL, res.Dir)
	tty := term.IsTerminal(int(os.Stderr.Fd()))
	cancelled := false
	var timeout <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			if !cancelled {
				cancelled = true
				cctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				_ = c.Call(cctx, api.MProjectCloneCancel, api.ProjectCloneRef{CloneID: res.CloneID}, nil)
				cancel()
				timeout = time.After(30 * time.Second) // the daemon removes the folder, then says so
			}
			ctx = context.Background() // wait for the end, not for another Ctrl-C
		case <-timeout:
			return errors.New("the clone did not end after it was cancelled; it may still be running on the daemon")
		case e, ok := <-c.Events:
			if !ok {
				return errors.New("daemon connection closed")
			}
			switch e.Type {
			case bus.ProjectCloneProgress:
				var p api.CloneProgress
				remarshal(e.Data, &p)
				if p.CloneID == res.CloneID && tty {
					fmt.Fprintf(os.Stderr, "\r\x1b[K%s", progressLine(p))
				}
			case bus.ProjectCloneDone:
				var d api.CloneDone
				remarshal(e.Data, &d)
				if d.CloneID != res.CloneID {
					continue
				}
				if tty {
					fmt.Fprint(os.Stderr, "\r\x1b[K")
				}
				switch {
				case d.Cancelled:
					return errors.New("clone cancelled; nothing is left of it")
				case d.Error != "" && d.Project == "":
					return errors.New(d.Error)
				}
				// An empty harness is the daemon's default, claude, as in project add.
				fmt.Printf("project %s added (harness %s); main workspace: %s/main\n", d.Project, cmp.Or(q.Harness, "claude"), d.Project)
				return nil
			}
		}
	}
}

func progressLine(p api.CloneProgress) string {
	label := map[string]string{
		api.ClonePhaseStarting: "starting", api.ClonePhaseCounting: "counting objects", api.ClonePhaseCompressing: "compressing objects",
		api.ClonePhaseReceiving: "receiving objects", api.ClonePhaseResolving: "resolving deltas", api.ClonePhaseCheckout: "checking out files",
	}[p.Phase]
	if label == "" {
		label = p.Phase
	}
	if p.Percent < 0 {
		return label + "…"
	}
	return fmt.Sprintf("%s %3d%%", label, p.Percent)
}

func projectInspectCmd() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{
		Use:   "inspect <path>",
		Short: "Say what a folder is, git facts included",
		Long: long("For a folder that is not a project yet: whether it exists, whether it is a git repo, its default and " +
			"current branch, its local branches and remotes, whether it has commits, and which project has it already. " +
			"The daemon reads this with its own git runner (no hooks, no filters). ~ is the daemon's home."),
		Example: examples(
			"sulky project inspect ~/src/web",
			"sulky project inspect ~/src/web --json",
		),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var res api.ProjectInspectResult
			if err := call(api.MProjectInspect, api.ProjectInspectParams{Path: clientPath(args[0])}, &res); err != nil {
				return err
			}
			if asJSON {
				return printJSON(res)
			}
			printInspect(res)
			return nil
		},
	}
	jsonFlag(c, &asJSON)
	return c
}

func printInspect(r api.ProjectInspectResult) {
	yes := func(b bool) string {
		if b {
			return "yes"
		}
		return "no"
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	row := func(k, v string) {
		if v != "" {
			fmt.Fprintf(tw, "%s\t%s\n", k, v)
		}
	}
	row("path", r.Path)
	row("exists", yes(r.Exists))
	if r.Exists {
		row("folder", yes(r.IsDir))
	}
	if r.IsDir {
		row("git repo", yes(r.IsGit))
	}
	if r.IsGit {
		row("commits", yes(r.HasCommits))
		row("default", r.DefaultBranch)
		row("current", r.CurrentBranch)
		row("branches", strings.Join(r.Branches, ", "))
		for _, m := range r.Remotes {
			row("remote "+m.Name, m.URL)
		}
	}
	if r.Project != "" {
		row("project", r.Project+" (already a project)")
	}
	row("error", r.Error)
	tw.Flush()
}
