package main

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
)

func inboxCmd() *cobra.Command {
	var asJSON, watch bool
	c := &cobra.Command{
		Use:   "inbox",
		Short: "List everything waiting for you, most urgent first",
		Long: long("Approvals, errors, rate limits, stalled sessions, agents waiting for your next prompt, failed setups, "+
			"finished work to look at, pull requests and workspaces an agent proposed, pull requests ready to merge: most urgent and oldest first, "+
			"entries put aside last.",
			"Each entry ends its first line with its id, for `sulky inbox ack` (and `sulky inbox start` for a "+
				"proposed workspace), and says the commands that answer it."),
		Args: noSubcommand,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !watch {
				var res api.InboxResult
				if err := call(api.MInboxList, api.InboxListParams{All: true}, &res); err != nil {
					return err
				}
				if asJSON {
					return printJSON(res)
				}
				printInbox(res.Entries)
				return nil
			}
			return watchInbox()
		},
	}
	jsonFlag(c, &asJSON)
	c.Flags().BoolVarP(&watch, "watch", "w", false, "keep the inbox on screen and refresh on changes")
	var reason string
	ack := &cobra.Command{
		Use:   "ack <entry-id>",
		Short: "Put an inbox entry aside until something new happens",
		Long: long("`sulky inbox` ends each entry's first line with its id: session:<id>, setup:<id>, pr:<id>/<repo>, " +
			"proposal:<id> or wsproposal:<id>. A pull request (proposal:…) or a workspace (wsproposal:…) an agent " +
			"proposed is declined instead; --reason tells the agent why after its turn."),
		Example: examples(
			"sulky inbox ack session:k3v7q2m4x8ab",
			`sulky inbox ack proposal:p5n2r7t4w6yc --reason "split it into two pull requests"`,
			`sulky inbox ack wsproposal:w4k8m2q7x3dn --reason "do the cart first"`,
		),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := call(api.MInboxAcknowledge, api.InboxEntryParams{Entry: args[0], Reason: reason}, nil); err != nil {
				return err
			}
			switch {
			case reason != "":
				fmt.Println("declined; the agent gets the reason after its turn")
			case strings.HasPrefix(args[0], "proposal:"), strings.HasPrefix(args[0], "wsproposal:"):
				fmt.Println("declined")
			default:
				fmt.Println("acknowledged")
			}
			return nil
		},
	}
	ack.Flags().StringVar(&reason, "reason", "", "why a proposed pull request or workspace is declined, for its agent")
	sendBack := &cobra.Command{
		Use:   "send-back <entry-id>",
		Short: "Tell the agent why its proposed pull request failed to open",
		Long: long("When `sulky ws pr` fails for a pull request an agent proposed (a rejected push, a missing token), the proposal " +
			"stays in the inbox with the reason. This sends the agent that reason and what to do about it, after its turn; " +
			"for a push origin rejected it names `git pull --rebase`, since sulky never force-pushes. The agent then proposes the pull request again."),
		Example: examples("sulky inbox send-back proposal:p5n2r7t4w6yc"),
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := call(api.MInboxSendBack, api.InboxSendBackParams{Entry: args[0]}, nil); err != nil {
				return err
			}
			fmt.Println("sent back; the agent hears it after its turn")
			return nil
		},
	}
	c.AddCommand(ack, sendBack, inboxStartCmd())
	return c
}

// inboxStartCmd starts a workspace an agent proposed (a wsproposal:… entry),
// with the agent, model or name the person picks instead of the proposed ones;
// several entries, or --all-from a planner, start as proposed
// (workspace.accept_proposals).
func inboxStartCmd() *cobra.Command {
	var harnessName, model, effort, name, stop, allFrom string
	c := &cobra.Command{
		Use:   "start <entry-id>…",
		Short: "Start workspaces an agent proposed",
		Long: long("The entry (wsproposal:<id>, as `sulky inbox` shows it; the id alone works too) is a workspace a planning "+
			"agent asked for with sulky's start_workspace tool: a harness, a model and a first prompt. Starting it creates "+
			"the workspace and runs the prompt there; the planning agent is told after its turn.",
			"--harness, --model, --effort, --name and --stop replace the proposed ones. Another harness drops the proposed "+
				"model and effort unless you give them too; the stop stays. A project with approvals = \"ask\" starts only in "+
				"plan or ask. Decline with `sulky inbox ack`.",
			"Several entries, or --all-from <planner workspace> for every open proposal of that planner, start as proposed, "+
				"one after the other: one line per proposal, and one that cannot start stays in the inbox without stopping "+
				"the others (exit 1). The planning agent hears once about all of them."),
		Example: examples(
			"sulky inbox start wsproposal:w4k8m2q7x3dn",
			"sulky inbox start w4k8m2q7x3dn --harness opencode --model deepseek-v4.1-flash-free",
			"sulky inbox start w4k8m2q7x3dn --stop plan",
			"sulky inbox start --all-from web/plan",
		),
		Args: func(cmd *cobra.Command, args []string) error {
			switch {
			case allFrom != "" && len(args) > 0:
				return fmt.Errorf("give entries or --all-from, not both")
			case allFrom == "" && len(args) == 0:
				return fmt.Errorf("give the entry to start, or --all-from <planner workspace>")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if allFrom != "" || len(args) > 1 {
				if harnessName != "" || model != "" || effort != "" || name != "" || stop != "" {
					return fmt.Errorf("--harness, --model, --effort, --name and --stop are for one proposal; several start as proposed")
				}
				p := api.WorkspaceAcceptProposalsParams{From: allFrom}
				for _, a := range args {
					p.Proposals = append(p.Proposals, strings.TrimPrefix(a, "wsproposal:"))
				}
				var res api.WorkspaceAcceptProposalsResult
				if err := call(api.MWorkspaceAcceptProposals, p, &res); err != nil {
					return err
				}
				failed := 0
				for _, it := range res.Items {
					switch {
					case it.Done:
						fmt.Printf("✓ wsproposal:%s → %s\n", it.Proposal, it.Workspace)
					default:
						failed++
						fmt.Printf("! wsproposal:%s: %s\n", it.Proposal, it.Error)
					}
				}
				if failed > 0 {
					return fmt.Errorf("%d of %d proposal(s) not started", failed, len(res.Items))
				}
				fmt.Println("their agents get the first prompt once each workspace is ready")
				return nil
			}
			var ws store.Workspace
			p := api.WorkspaceAcceptProposalParams{Proposal: strings.TrimPrefix(args[0], "wsproposal:"),
				Harness: harnessName, Model: model, Effort: effort, Name: name, Stop: stop}
			if err := call(api.MWorkspaceAcceptProposal, p, &ws); err != nil {
				return err
			}
			fmt.Printf("started workspace %s; its agent gets the first prompt once the workspace is ready\n", ws.Ref())
			return nil
		},
	}
	c.Flags().StringVar(&harnessName, "harness", "", "start with this harness instead of the proposed one")
	c.Flags().StringVar(&model, "model", "", "start with this model instead of the proposed one")
	c.Flags().StringVar(&effort, "effort", "", "start with this effort instead of the proposed one")
	c.Flags().StringVar(&name, "name", "", "name the workspace this instead")
	c.Flags().StringVar(&stop, "stop", "", "start its agent in this stop instead of the proposed one: plan, ask, edits or auto")
	c.Flags().StringVar(&allFrom, "all-from", "", "start every open proposal of this planner workspace")
	return c
}

var stateLabel = map[string]string{
	attention.NeedsApproval: "APPROVAL",
	attention.Error:         "ERROR",
	attention.RateLimited:   "LIMIT",
	attention.Stalled:       "STALLED",
	attention.AwaitingInput: "WAITING",
	attention.SetupFailed:   "SETUP FAILED",
}

func printInbox(entries []api.InboxEntry) {
	if len(entries) == 0 {
		fmt.Println("inbox empty – nothing waits for you")
		return
	}
	for i, e := range entries {
		if e.Review != nil && e.Review.Kind == api.ReviewPRReady {
			printInboxHead(i+1, "READY", e)
			fmt.Printf("   pull request #%d ready to merge   %s\n", e.Review.PRNumber, e.Review.PRURL)
			continue
		}
		if e.Review != nil && e.Review.Kind == api.ReviewPRProposed {
			printInboxHead(i+1, "PROPOSED", e)
			draft := ""
			if e.Review.Draft {
				draft = " (draft)"
			}
			fmt.Printf("   the agent proposes a pull request%s: %s\n", draft, trunc(e.Review.Title, 80))
			if e.LastError != "" {
				fmt.Printf("   ! opening it failed: %s\n", trunc(e.LastError, 100))
				if e.Review.SentBackAt > 0 {
					fmt.Printf("   sent back to the agent at %s\n", time.Unix(e.Review.SentBackAt, 0).Format("15:04"))
				} else {
					fmt.Printf("   send it back to the agent: sulky inbox send-back %s\n", e.ID)
				}
			}
			fmt.Printf("   open it: sulky ws pr %s   decline: sulky inbox ack %s [--reason …]\n", e.Workspace, e.ID)
			continue
		}
		if e.Review != nil && e.Review.Kind == api.ReviewWorkspaceProposed {
			printWorkspaceProposal(i+1, e)
			continue
		}
		label := stateLabel[e.State]
		startFailed := e.State == attention.SetupFailed && e.LastErrorMessage != nil && e.LastErrorMessage.ID == msg.StartFailed
		if startFailed {
			label = "START FAILED"
		}
		if e.Snoozed != nil {
			label = "(" + strings.ToLower(label) + ")"
		}
		printInboxHead(i+1, label, e)
		if e.Snoozed != nil {
			fmt.Printf("   snoozed until %s\n", snoozedUntil(*e.Snoozed))
			continue
		}
		switch e.State {
		case attention.NeedsApproval:
			for _, a := range e.Approvals {
				if a.Question != nil {
					// a question is answered, not approved (sulky answer)
					fmt.Printf("   [%s] %s\n", a.ToolKind, trunc(answerHead(a), 90))
					fmt.Printf("   → sulky answer %s   sulky answer %s --decline\n", a.ID, a.ID)
					continue
				}
				fmt.Printf("   [%s] %s\n", a.ToolKind, trunc(a.Title, 90))
				if a.Subagent != "" {
					fmt.Printf("   via subagent: %s\n", trunc(a.Subagent, 90))
				}
				if a.Detail != "" && !strings.Contains(a.Title, a.Detail) {
					fmt.Printf("   %s\n", trunc(a.Detail, 90))
				}
				fmt.Printf("   → sulky approve %s   sulky approve --always %s   sulky deny %s\n", a.ID, a.ID, a.ID)
			}
		case attention.AwaitingInput:
			if e.Summary != "" {
				fmt.Printf("   %s\n", trunc(e.Summary, 100))
			}
			fmt.Printf("   → sulky s prompt %s \"…\"   sulky s attach %s\n", e.Workspace, e.Workspace)
		case attention.Error, attention.RateLimited:
			fmt.Printf("   ! %s\n", trunc(e.LastError, 100))
			if e.RateLimitResetsAt > 0 {
				fmt.Printf("   resets at %s\n", time.Unix(e.RateLimitResetsAt, 0).Format("15:04"))
			}
			switch {
			case e.PromptQueuedFor > 0:
				fmt.Printf("   prompt queued for %s   → sulky s unqueue %s   (drop it)\n", time.Unix(e.PromptQueuedFor, 0).Format("15:04"), e.Workspace)
			case e.State == attention.RateLimited && e.RateLimitResetsAt > 0 && !e.Ended:
				fmt.Printf("   → sulky s prompt %s --after-reset \"…\"   (sent when the limit ends)\n", e.Workspace)
			}
			if e.Ended {
				fmt.Printf("   → sulky s reclaim %s   (resume)   sulky s stop %s   (dismiss)\n", e.Workspace, e.Workspace)
			} else {
				fmt.Printf("   → sulky s prompt %s \"…\"   sulky s stop %s\n", e.Workspace, e.Workspace)
			}
		case attention.SetupFailed:
			fmt.Printf("   ! %s\n", trunc(e.LastError, 100))
			if startFailed {
				fmt.Printf("   → sulky ws setup %s   (start the agent again)\n", e.Workspace)
				break
			}
			fmt.Printf("   → sulky ws term %s setup   (output)   sulky ws setup %s   (run again)\n", e.Workspace, e.Workspace)
		case attention.Stalled:
			fmt.Printf("   no output for a while; last: %s\n", trunc(e.Summary, 80))
			fmt.Printf("   → sulky s attach %s   sulky s cancel %s\n", e.Workspace, e.Workspace)
		}
	}
}

// printInboxHead is an entry's first line. It ends with the entry's id
// (session:<id>, setup:<id>, pr:<id>/<repo>, proposal:<id> or
// wsproposal:<id>), as `sulky inbox ack` and `sulky inbox start` take it.
// It replaced the session id there, which session:<id> still shows.
func printInboxHead(n int, label string, e api.InboxEntry) {
	fmt.Printf("%d. %-12s %-24s %6s  %s\n", n, label, e.Workspace, ago(e.Since), e.ID)
}

// printWorkspaceProposal: an agent asks for a workspace; nothing starts until
// the person says so.
func printWorkspaceProposal(n int, e api.InboxEntry) {
	r := e.Review
	printInboxHead(n, "PROPOSED", e)
	what := cmp.Or(r.Harness, "project harness")
	if r.Model != "" {
		what += "/" + r.Model
	}
	if r.Effort != "" {
		what += " · " + r.Effort
	}
	if r.Stop != "" {
		what += " · stop " + r.Stop
	}
	fmt.Printf("   workspace %s · %s\n", r.Title, what)
	fmt.Printf("   %s\n", trunc(strings.Join(strings.Fields(r.Body), " "), 100))
	if r.PlannerArchived {
		fmt.Printf("   %s was archived, so it can only be declined → sulky inbox ack %s\n", e.Workspace, e.ID)
		return
	}
	fmt.Printf("   → start: sulky inbox start %s [--harness … --model … --stop …]   decline: sulky inbox ack %s [--reason …]\n", e.ID, e.ID)
}

func watchInbox() error {
	c, err := client()
	if err != nil {
		return err
	}
	defer c.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if err := c.Call(ctx, api.MSubscribe, api.SubscribeParams{Topics: []string{"all"}}, nil); err != nil {
		return err
	}
	render := func() error {
		var res api.InboxResult
		if err := c.Call(ctx, api.MInboxList, api.InboxListParams{All: true}, &res); err != nil {
			return err
		}
		fmt.Print("\033[H\033[2J")
		fmt.Printf("sulky inbox · %s · Ctrl-C to quit\n\n", time.Now().Format("15:04:05"))
		printInbox(res.Entries)
		return nil
	}
	if err := render(); err != nil {
		return err
	}
	tick := time.NewTicker(30 * time.Second) // keep "since" fresh
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case _, ok := <-c.Events:
			if !ok {
				return fmt.Errorf("daemon connection closed")
			}
			// Coalesce bursts of events into one redraw.
			time.Sleep(150 * time.Millisecond)
			for len(c.Events) > 0 {
				<-c.Events
			}
		case <-tick.C:
		}
		if err := render(); err != nil {
			return err
		}
	}
}

// snoozedUntil says what a snoozed entry waits for.
func snoozedUntil(h store.InboxHold) string {
	switch h.UntilKind {
	case api.UntilReset:
		return "the rate limit resets at " + time.Unix(h.UntilAt, 0).Format("15:04")
	case api.UntilChecks:
		return "the pull request's checks finish"
	case api.UntilSession:
		return "session " + h.UntilRef + " is done"
	}
	return time.Unix(h.UntilAt, 0).Format("15:04")
}
