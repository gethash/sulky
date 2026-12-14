package main

import (
	"cmp"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

func sessionSubagentsCmd() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{
		Use:   "subagents <target>",
		Short: "List a session's subagents",
		Long: long("Each with its status, task, type, duration, tools, files and, where the agent reports them, "+
			"tokens. A nested subagent is indented under the one that started it.",
			"The ID column is what `sulky s attach --subagent` and `sulky s cancel --subagent` take. An agent that "+
				"does not report when its subagents end leaves them unknown after the run that started them."),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var res api.SessionSubagentsResult
			if err := call(api.MSessionSubagents, target(args[0]), &res); err != nil {
				return err
			}
			if asJSON {
				return printJSON(res)
			}
			if len(res.Subagents) == 0 {
				fmt.Println("no subagents")
				return nil
			}
			tokens, unknown := false, false
			for _, a := range res.Subagents {
				tokens = tokens || a.Tokens != nil
				unknown = unknown || a.Status == attention.SubagentUnknown
			}
			res.Subagents = orderSubagents(res.Subagents)
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			head := "STATUS\tTASK\tTYPE\tDURATION\tTOOLS\tFILES"
			if tokens {
				head += "\tTOKENS"
			}
			fmt.Fprintln(tw, head+"\tID")
			for _, a := range res.Subagents {
				task := trunc(cmp.Or(a.Task, "(no description)"), 60)
				if a.Depth > 1 {
					task = strings.Repeat("  ", a.Depth-2) + "↳ " + task
				}
				status := a.Status
				if a.Waiting != "" {
					status += " (approval)"
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\t%d", status, task, a.Type, subagentDuration(a), a.Tools, len(a.Files))
				if tokens {
					t := ""
					if a.Tokens != nil {
						t = fmt.Sprintf("%d in, %d out", a.Tokens.InputTokens, a.Tokens.OutputTokens)
					}
					fmt.Fprintf(tw, "\t%s", t)
				}
				fmt.Fprintf(tw, "\t%s\n", a.ID)
			}
			if err := tw.Flush(); err != nil {
				return err
			}
			if unknown {
				fmt.Println("unknown: this agent does not report when a subagent ends")
			}
			return nil
		},
	}
	jsonFlag(c, &asJSON)
	return c
}

// orderSubagents puts each subagent directly after the one that started it
// (Parent), its children in the order they started, the way the table
// indents them; subagents whose parent is not in the list come last.
func orderSubagents(in []api.Subagent) []api.Subagent {
	known := map[string]bool{}
	for _, a := range in {
		known[a.ID] = true
	}
	children := map[string][]api.Subagent{}
	var roots []api.Subagent
	for _, a := range in {
		if a.Parent == "" {
			roots = append(roots, a)
		} else if known[a.Parent] {
			children[a.Parent] = append(children[a.Parent], a)
		}
	}
	out := make([]api.Subagent, 0, len(in))
	seen := map[string]bool{}
	var walk func(a api.Subagent)
	walk = func(a api.Subagent) {
		if seen[a.ID] {
			return
		}
		seen[a.ID] = true
		out = append(out, a)
		for _, c := range children[a.ID] {
			walk(c)
		}
	}
	for _, a := range roots {
		walk(a)
	}
	for _, a := range in { // orphans, and anything in a parent cycle
		walk(a)
	}
	return out
}

// subagentDuration is how long a subagent ran, or has been running: "" for
// one that ended without a known end (its length is not known either).
func subagentDuration(a api.Subagent) string {
	end := a.EndedAt
	switch {
	case end != 0:
	case a.Status == attention.SubagentRunning || a.Status == attention.SubagentWaits:
		end = time.Now().UnixMilli()
	default:
		return ""
	}
	return (time.Duration(end-a.StartedAt) * time.Millisecond).Truncate(time.Second).String()
}

// printSubagentTranscript prints one subagent's task, its entries and its
// report: the history only, not followed live.
func printSubagentTranscript(t api.Target, id string, history int) error {
	var s store.Session
	if err := call(api.MSessionGet, t, &s); err != nil {
		return err
	}
	var res api.SessionTranscriptResult
	if err := call(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Session: s.ID}, Limit: history, Subagent: id}, &res); err != nil {
		return err
	}
	if a := res.Subagent; a != nil {
		fmt.Printf("── subagent %s · %s · %s ──\n", a.ID, cmp.Or(a.Task, "(no description)"), a.Status)
		if a.Prompt != "" {
			fmt.Printf("task: %s\n", a.Prompt)
		}
	}
	p := &printer{}
	for _, e := range res.Entries {
		p.entry(e)
	}
	p.flush()
	if a := res.Subagent; a != nil && a.Report != "" {
		fmt.Printf("── report ──\n%s\n", a.Report)
	}
	return nil
}
