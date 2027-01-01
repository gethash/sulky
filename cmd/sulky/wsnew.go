package main

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
)

// ---- ws new ----

// wsNewFlags are the flags of `ws new`.
type wsNewFlags struct {
	prompt, place, branch, base  string
	group                        string
	harness, model, mode, effort string
	attach                       []string
	noSession, dryRun            bool
}

// wsNewCmd creates a workspace and, unless --no-session, starts its first
// session. Forms: `ws new <project> <name> [first prompt…]` and
// `ws new <project> [name] -p <prompt>` (no name: the daemon makes one from
// the prompt). Several projects (`a,b,c`) or `--group <name>` create the
// same workspace in each (workspace.create_many); with --group the
// project argument is left out.
func wsNewCmd() *cobra.Command {
	var flags wsNewFlags
	c := &cobra.Command{
		Use:   "new <project>[,<project>…] [<name>] [<prompt>…]",
		Short: "Create a workspace and start a session in it",
		Long: long("The words after <name> are the first prompt. Without a name the workspace is named after "+
			"the prompt given with -p. With neither, it takes a word (linden, rowan, …) and no agent starts: the "+
			"first prompt `sulky s start` sends renames its branch sulky/<word> from its words, while nothing is pushed.",
			"--place decides where it works: new (a worktree on a new branch sulky/<name>, from --base), branch "+
				"(a worktree on the existing --branch, which no other workspace has checked out) or direct (the "+
				"project folder itself: no worktree, no setup). Without --place the project's branching key decides.",
			"The workspace gets its ports, copy_files and the project's setup script; the session starts once "+
				"the setup succeeded.",
			"Several projects, comma-separated, or --group <sidebar group> (then without the project argument) "+
				"create the same workspace with the same first prompt in each, on a new branch from each repo's "+
				"default branch (or --base). Every project gets the same name; where it is taken, or a repo has no "+
				"commits yet, that project is reported and skipped. Exits 1 if any project was skipped.",
			"--dry-run says what would be created and starts nothing."),
		Example: examples(
			`sulky ws new web fix-login "the login form loses the password on error"`,
			`sulky ws new web -p "fix the login form"`,
			"sulky ws new web hotfix --place branch --branch release/1.2 --no-session",
			`sulky ws new web --dry-run -p "try the new router"`,
			`sulky ws new site-a,site-b builder-bump -p "update the builder to v1.4 and fix what breaks"`,
			`sulky ws new --group sites builder-bump --dry-run -p "update the builder to v1.4"`,
		),
		Args: func(cmd *cobra.Command, args []string) error {
			if flags.group != "" {
				return nil
			}
			return cobra.MinimumNArgs(1)(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if flags.group != "" {
				return runWsNewMany(nil, args, &flags)
			}
			if strings.Contains(args[0], ",") {
				return runWsNewMany(strings.Split(args[0], ","), args[1:], &flags)
			}
			return runWsNew(args, &flags)
		},
	}
	c.Flags().StringVar(&flags.group, "group", "", "create the workspace in every project of this sidebar group")
	c.Flags().StringVarP(&flags.prompt, "prompt", "p", "", "the first prompt; without a name the workspace is named after it")
	c.Flags().StringVar(&flags.place, "place", "", "where it works: new, branch or direct (default: the project's branching)")
	c.Flags().StringVar(&flags.branch, "branch", "", "the existing branch for --place branch (local, or a remote's)")
	c.Flags().StringVar(&flags.base, "base", "", "the branch --place new starts from (default: each repo's default branch)")
	dryRunFlag(c, &flags.dryRun)
	agentFlags(c, &flags.harness, &flags.model, &flags.mode, &flags.effort, "the project's")
	c.Flags().BoolVar(&flags.noSession, "no-session", false, "only create the workspace, start no session")
	attachFlag(c, &flags.attach)
	return c
}

// runWsNew creates the workspace the arguments and flags name and starts its
// first session in it, unless --no-session says otherwise.
func runWsNew(args []string, flags *wsNewFlags) error {
	var name string
	var words []string
	if len(args) > 1 {
		name, words = args[1], args[2:]
	}
	text := strings.Join(words, " ")
	if flags.prompt != "" {
		if text != "" {
			return fmt.Errorf("give the first prompt either with -p or after the name, not both")
		}
		text = flags.prompt
	}
	// Nothing typed: the daemon names it with a word and starts nothing;
	// the first prompt (sulky start) names its branch.
	bare := name == "" && text == "" && len(flags.attach) == 0
	switch flags.place {
	case "", api.PlaceNew, api.PlaceBranch, api.PlaceDirect:
	default:
		return fmt.Errorf("--place must be new, branch or direct, got %q", flags.place)
	}
	// --branch alone means the existing branch; the daemon names a new
	// one itself (sulky/<name>), so a branch name with place new or
	// direct has no meaning.
	if flags.branch != "" && flags.place == "" {
		flags.place = api.PlaceBranch
	}
	if flags.branch != "" && flags.place != api.PlaceBranch {
		return fmt.Errorf("--branch is the existing branch of --place branch; a new workspace's own branch is sulky/<name>")
	}
	if flags.place == api.PlaceBranch && flags.branch == "" {
		return fmt.Errorf("--place branch needs --branch <existing branch> (see `sulky project branches`)")
	}
	if flags.base != "" && (flags.place == api.PlaceBranch || flags.place == api.PlaceDirect) {
		return fmt.Errorf("--base is the branch --place new starts from")
	}
	plan, err := planAttachmentsFor(flags.attach)
	if err != nil {
		return err
	}
	defer plan.close()
	q := api.WorkspaceCreateParams{Project: args[0], Name: name, Place: flags.place, Branch: flags.branch, Base: flags.base}

	if flags.dryRun {
		q.DryRun, q.Prompt, q.Harness, q.Model, q.Effort = true, text, flags.harness, flags.model, flags.effort
		var w store.Workspace
		if err := call(api.MWorkspaceCreate, q, &w); err != nil {
			return err
		}
		printPreview(w, flags.place)
		return nil
	}

	// The daemon starts the session itself when the create call carries
	// the prompt, but only after the workspace's setup ended well; a
	// start it cannot make then waits as start_failed (waitStarted says
	// so, `ws setup` tries again). So the prompt goes along only
	// when a setup runs (the dry run says: setting_up) and the session
	// has no mode to set (workspace.create takes harness, model and
	// effort, no mode). Otherwise the CLI calls session.start itself,
	// so a refusal and the start's warnings come back here. Either way
	// exactly one side starts the session.
	candidate := !flags.noSession && (text != "" || plan.count() > 0) && flags.mode == ""
	var w store.Workspace
	var handOver bool
	// A name made from the prompt may be taken by another create in the
	// meantime: ask again and create again (up to three times).
	for attempt := 0; ; attempt++ {
		q.Name = name
		handOver = false
		if !bare && (name == "" || candidate) {
			// Only the daemon knows the name a prompt gives. The dry run
			// carries the prompt for that and starts nothing.
			pq := q
			pq.DryRun, pq.Prompt = true, text
			var pw store.Workspace
			if err := call(api.MWorkspaceCreate, pq, &pw); err != nil {
				return err
			}
			q.Name = pw.Name
			// Files that are uploaded need the workspace to exist: they go
			// with the session's start, after the create.
			handOver = candidate && pw.State == store.WSSettingUp && !plan.hasUploads()
		}
		q.Prompt, q.Harness, q.Model, q.Effort, q.Attachments = "", "", "", "", nil
		if handOver {
			q.Prompt, q.Harness, q.Model, q.Effort, q.Attachments = text, flags.harness, flags.model, flags.effort, plan.direct()
		}
		err := call(api.MWorkspaceCreate, q, &w)
		var ae *api.Error
		if name == "" && !bare && attempt < 2 && errors.As(err, &ae) && ae.Msg != nil && ae.Msg.ID == msg.WorkspaceNameTaken {
			continue
		}
		if err != nil {
			return err
		}
		break
	}
	fmt.Printf("workspace %s created at %s", w.Ref(), w.Path)
	if w.PortBase > 0 {
		fmt.Printf(" (PORT=%d)", w.PortBase)
	}
	fmt.Println()
	if w.State == store.WSSettingUp {
		if err := followSetup(w); err != nil {
			if handOver {
				fmt.Printf("the first prompt waits and starts after `sulky ws setup %s` succeeds\n", w.Ref())
			}
			return err
		}
	}
	switch {
	case bare:
		fmt.Printf("no agent yet: `sulky s start %s <prompt>` starts it, and that first prompt names the branch\n", w.Ref())
		return nil
	case flags.noSession:
		return nil
	case handOver:
		return waitStarted(w, flags.model, flags.effort)
	}
	return startSession(w.Ref(), flags.harness, flags.model, flags.mode, flags.effort, text, plan)
}

// runWsNewMany creates the same workspace in several projects, or in a
// sidebar group's, through workspace.create_many: one line per project.
// rest is what follows the projects: [<name>] [<prompt>…].
func runWsNewMany(projects, rest []string, flags *wsNewFlags) error {
	if len(projects) > 0 && flags.group != "" {
		return fmt.Errorf("give several projects or --group, not both")
	}
	var name string
	if len(rest) > 0 {
		name, rest = rest[0], rest[1:]
	}
	text := strings.Join(rest, " ")
	if flags.prompt != "" {
		if text != "" {
			return fmt.Errorf("give the first prompt either with -p or after the name, not both")
		}
		text = flags.prompt
	}
	switch {
	case name == "" && text == "":
		return fmt.Errorf("the workspaces need a name, or a prompt (-p) to take one from")
	case flags.place != "" && flags.place != api.PlaceNew, flags.branch != "":
		return fmt.Errorf("in several projects a workspace works on a new branch (--place new, from --base)")
	case flags.mode != "":
		return fmt.Errorf("--mode is for one workspace; in several projects each starts in its project's stop")
	case len(flags.attach) > 0:
		return fmt.Errorf("--attach is for one workspace")
	case flags.noSession && text != "":
		return fmt.Errorf("--no-session takes no prompt")
	}
	q := api.WorkspaceCreateManyParams{Projects: projects, Group: flags.group, Name: name, Prompt: text, Base: flags.base,
		Harness: flags.harness, Model: flags.model, Effort: flags.effort, DryRun: flags.dryRun}
	var res api.WorkspaceCreateManyResult
	if err := call(api.MWorkspaceCreateMany, q, &res); err != nil {
		return err
	}
	verb := "created"
	if flags.dryRun {
		verb = "would create"
	}
	fmt.Printf("%s %s in %d project(s):\n", verb, res.Name, len(res.Items))
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	failed := 0
	for _, it := range res.Items {
		if it.Error != "" {
			failed++
			fmt.Fprintf(tw, "  !\t%s\t%s\n", it.Project, it.Error)
			continue
		}
		what := it.Project + "/" + res.Name
		if it.Workspace != nil {
			what = it.Workspace.Ref()
			var bases []string
			for _, r := range it.Workspace.Repos {
				if r.IsWorktree && r.Base != "" && !slices.Contains(bases, r.Base) {
					bases = append(bases, r.Base)
				}
			}
			if len(bases) > 0 {
				what += " from " + strings.Join(bases, ", ")
			}
		}
		fmt.Fprintf(tw, "  ✓\t%s\t%s\n", it.Project, what)
	}
	tw.Flush()
	if failed > 0 {
		return fmt.Errorf("%d of %d project(s) skipped", failed, len(res.Items))
	}
	return nil
}

// printPreview is workspace.create's dry run in words.
func printPreview(w store.Workspace, place string) {
	fmt.Printf("would create %s (%s) at %s", w.Ref(), w.Kind, w.Path)
	if w.PortBase > 0 {
		fmt.Printf(" (PORT=%d)", w.PortBase)
	}
	fmt.Println()
	if w.State == store.WSSettingUp {
		fmt.Println("  runs the project's setup first")
	}
	for _, r := range w.Repos {
		repo := strings.TrimPrefix(r.RepoID, w.ProjectID+"/")
		switch {
		case !r.IsGit:
			fmt.Printf("  %s: not under git, linked as it is\n", repo)
		case !r.IsWorktree:
			fmt.Printf("  %s: works in the project folder itself\n", repo)
		case r.CheckedOut != nil:
			fmt.Printf("  %s: branch %s is checked out in %s (%s) – no workspace can use it meanwhile\n", repo, r.Branch, cmp.Or(r.CheckedOut.Workspace, "another worktree"), r.CheckedOut.Path)
		case place == api.PlaceBranch && r.Reused:
			fmt.Printf("  %s: continues the branch %s\n", repo, r.Branch)
		case place == api.PlaceBranch:
			fmt.Printf("  %s: branch %s (from its remote)\n", repo, r.Branch)
		case r.Reused:
			fmt.Printf("  %s: continues the branch %s\n", repo, r.Branch)
		default:
			fmt.Printf("  %s: new branch %s from %s\n", repo, r.Branch, cmp.Or(r.Base, "HEAD"))
		}
	}
	if st := w.Start; st != nil {
		var with []string
		for _, kv := range [][2]string{{"harness", st.Harness}, {"model", st.Model}, {"effort", st.Effort}, {"stop", st.Stop}} {
			if kv[1] != "" {
				with = append(with, kv[0]+" "+kv[1])
			}
		}
		if len(with) > 0 {
			fmt.Printf("  the first session starts with %s\n", strings.Join(with, ", "))
		}
	}
}

// waitStarted waits for the session the daemon starts for a workspace
// created with a prompt, after its setup. The row appears before the
// handshake: the line is printed once the session is past `starting`. A
// held start the daemon cannot start puts the workspace into `error`
// (start_failed) and stays held, as does a failed setup rerun: either ends
// the wait with the workspace's own words. When nothing is held any more
// and no session shows up for a few seconds, it says so too.
//
// model and effort are what the start asked for ("": nothing): a held start
// has nobody to give its warnings to, so a value the agent did not take is
// said here. The agent's options settle just after the session leaves
// starting: the handshake sets them before it sends the first prompt, so
// they are final once the prompt is in the log. A difference counts then,
// or once it lasted 3 s (a prompt the agent refused is never sent).
func waitStarted(w store.Workspace, model, effort string) error {
	deadline := time.Now().Add(60 * time.Second)
	var idleSince, startedAt time.Time
	var seen int64 // the session's events already looked at for the prompt
	for time.Now().Before(deadline) {
		var s store.Session
		if err := call(api.MSessionGet, target(w.Ref()), &s); err == nil && s.ID != "" {
			idleSince = time.Time{}
			if s.State != attention.Starting || s.EndedAt != 0 {
				if startedAt.IsZero() {
					startedAt = time.Now()
				}
				differs := model != "" && s.Model != model || effort != "" && s.Effort != effort
				if differs && s.EndedAt == 0 && time.Since(startedAt) < 3*time.Second {
					if !prompted(s.ID, &seen) {
						time.Sleep(150 * time.Millisecond)
						continue
					}
					// The row read before the prompt may predate the options.
					var fresh store.Session
					if call(api.MSessionGet, api.Target{Session: s.ID}, &fresh) == nil {
						s = fresh
					}
				}
				printStarted(w.Ref(), s)
				for _, kv := range [][3]string{{"model", model, s.Model}, {"effort", effort, s.Effort}} {
					if kv[1] != "" && kv[1] != kv[2] {
						fmt.Fprintf(os.Stderr, "  ! %s %s not offered – the agent uses %s\n", kv[0], kv[1], cmp.Or(kv[2], "its own"))
					}
				}
				return nil
			}
		} else {
			// The daemon clears the held start just before the session's row
			// exists; only a pause that lasts means the start failed.
			var all []store.Workspace
			if err := call(api.MWorkspaceList, api.WorkspaceListParams{Project: w.ProjectID}, &all); err == nil {
				pending := false
				for _, x := range all {
					if x.ID != w.ID {
						continue
					}
					pending = x.StartPending
					if x.State == store.WSError {
						if x.StateMessage != nil && x.StateMessage.ID == msg.StartFailed {
							return fmt.Errorf("%s – fix it and run `sulky ws setup %s`", x.StateDetail, w.Ref())
						}
						return fmt.Errorf("%s", x.StateDetail)
					}
				}
				switch {
				case pending:
					idleSince = time.Time{}
				case idleSince.IsZero():
					idleSince = time.Now()
				case time.Since(idleSince) > 3*time.Second:
					return fmt.Errorf("the daemon could not start the session in %s (see the daemon log: $SULKY_HOME/logs/sulky.log under launchd, else the terminal running `sulky daemon`); start it with `sulky s start %s`", w.Ref(), w.Ref())
				}
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	return fmt.Errorf("no session started in %s yet – see `sulky status` and `sulky inbox`", w.Ref())
}

// prompted reports whether the session's first prompt reached its log.
// The handshake sets the options and waits for each answer before it
// sends that prompt, and the supervisor stores an envelope's options
// before the event row, so the row read after this says true holds what
// the handshake set. seen carries the last event looked at between calls.
func prompted(sessionID string, seen *int64) bool {
	var res api.SessionEventsResult
	if call(api.MSessionEvents, api.SessionEventsParams{Target: api.Target{Session: sessionID}, AfterSeq: *seen}, &res) != nil {
		return false
	}
	for _, e := range res.Events {
		if e.Kind == attention.KindPrompt {
			return true
		}
		*seen = e.Seq
	}
	return false
}

// ---- project branches ----

func projectBranchesCmd() *cobra.Command {
	var limit int
	var asJSON bool
	c := &cobra.Command{
		Use:   "branches <project>",
		Short: "List each repo's branches and where they are checked out",
		Long: long("Newest first, with the last commit and its age; these are the choices for " +
			"`sulky ws new --branch`."),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var res api.ProjectBranchesResult
			if err := call(api.MProjectBranches, api.ProjectBranchesParams{Project: args[0], Limit: limit}, &res); err != nil {
				return err
			}
			if asJSON {
				return printJSON(res)
			}
			if len(res.Repos) == 0 {
				fmt.Printf("%s has no git repo\n", args[0])
				return nil
			}
			for i, r := range res.Repos {
				if i > 0 {
					fmt.Println()
				}
				head := r.Repo
				if r.DefaultBranch != "" {
					head += " (default " + r.DefaultBranch + ")"
				}
				fmt.Println(head)
				if r.Error != "" {
					fmt.Printf("  ! %s\n", r.Error)
					continue
				}
				tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
				for _, b := range r.Branches {
					var note []string
					if b.Default {
						note = append(note, "default")
					}
					if b.Remote != "" {
						note = append(note, "only on "+b.Remote)
					}
					if h := b.CheckedOut; h != nil {
						where := cmp.Or(h.Workspace, h.Path)
						if h.Main {
							where += " (project folder)"
						}
						note = append(note, "checked out in "+where)
					}
					fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\t%s\n", b.Name, b.Commit, ago(b.CommittedAt), strings.Join(note, ", "), trunc(b.Subject, 60))
				}
				tw.Flush()
				if r.Truncated {
					fmt.Println("  … more (raise --limit)")
				}
			}
			return nil
		},
	}
	c.Flags().IntVar(&limit, "limit", 0, "at most this many branches per repo (default 200)")
	jsonFlag(c, &asJSON)
	return c
}
