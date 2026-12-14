package main

import (
	"fmt"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/gethash/sulky/internal/api"
)

// policyCmd edits a project's approval rules through the API, like the
// app's Settings: the first matching rule wins, so the order is shown and
// can be changed.
func policyCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "policy",
		Short: "List, change and test a project's approval rules",
		Long: long("Rules answer permission requests before they reach the inbox: allow, deny or ask (wait for " +
			"you). The first rule that matches decides, so their order matters; a request no rule decides waits " +
			"in the inbox. A rule matches by tool kind, shell command, paths or MCP tool; what it leaves empty " +
			"matches anything."),
	}
	var rule api.Policy
	var at int
	ruleFlags := func(cmd *cobra.Command) {
		cmd.Flags().StringVar(&rule.Name, "name", "", "a name the rule's decisions show (e.g. lint)")
		cmd.Flags().StringVar(&rule.Kind, "kind", "", "the tool `kind`: read, edit, delete, move, search, execute, think, fetch, switch_mode or other (default: any)")
		cmd.Flags().StringVar(&rule.Command, "command", "", "a regular expression the shell command must match")
		cmd.Flags().StringVar(&rule.Path, "path", "", "a regular expression on the paths (an allow rule must match all of them)")
		cmd.Flags().StringVar(&rule.Tool, "tool", "", "one MCP tool as `server.tool`, e.g. sulky.commit")
		cmd.Flags().BoolVar(&rule.AllowCompound, "compound", false, "let an allow rule match chained or redirected commands too")
	}
	ls := &cobra.Command{
		Use:   "ls <project>",
		Short: "List a project's rules in order",
		Long:  long("Each with its index and how often it decided in the last 7 days."),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var r api.PolicyListResult
			if err := call(api.MPolicyList, api.ProjectRef{Project: args[0]}, &r); err != nil {
				return err
			}
			printPolicies(r)
			return nil
		},
	}
	add := &cobra.Command{
		Use:   "add <project> allow|deny|ask",
		Short: "Add a rule",
		Long:  long("After the last rule, or at the position --at gives."),
		Example: examples(
			"sulky policy add web allow --kind execute --command '^npm (test|run lint)$' --name lint",
			`sulky policy add web deny --kind edit --path '\.env$' --at 0`,
		),
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			rule.Action = args[1]
			q := api.PolicyAddParams{Project: args[0], Rule: rule}
			if cmd.Flags().Changed("at") {
				q.Index = &at
			}
			return policyWrite(api.MPolicyAdd, q)
		},
	}
	ruleFlags(add)
	add.Flags().IntVar(&at, "at", 0, "insert it at this `index` (0: first)")
	set := &cobra.Command{
		Use:   "set <project> <index> allow|deny|ask",
		Short: "Replace a rule",
		Long:  long("The rule at <index>, as `sulky policy ls` numbers them, becomes the one the flags describe."),
		Args:  cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			i, err := strconv.Atoi(args[1])
			if err != nil {
				return fmt.Errorf("index %q is not a number", args[1])
			}
			rule.Action = args[2]
			return policyWrite(api.MPolicyUpdate, api.PolicyUpdateParams{Project: args[0], Index: &i, Hash: ruleHash(args[0], i), Rule: rule})
		},
	}
	ruleFlags(set)
	rm := &cobra.Command{
		Use:   "rm <project> <index>",
		Short: "Remove a rule",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			i, err := strconv.Atoi(args[1])
			if err != nil {
				return fmt.Errorf("index %q is not a number", args[1])
			}
			return policyWrite(api.MPolicyRemove, api.PolicyRemoveParams{Project: args[0], Index: &i, Hash: ruleHash(args[0], i)})
		},
	}
	mv := &cobra.Command{
		Use:   "mv <project> <from> <to>",
		Short: "Move a rule to another position",
		Args:  cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			from, err1 := strconv.Atoi(args[1])
			to, err2 := strconv.Atoi(args[2])
			if err1 != nil || err2 != nil {
				return fmt.Errorf("positions must be numbers: %q %q", args[1], args[2])
			}
			return policyWrite(api.MPolicyMove, api.PolicyMoveParams{Project: args[0], From: &from, To: &to, Hash: ruleHash(args[0], from)})
		},
	}
	var test api.PolicyTestParams
	testCmd := &cobra.Command{
		Use:   "test <project>",
		Short: "Show what the rules decide for a request",
		Long: long("Prints the decision, then the rules of that kind that did not decide, and why. With --stop " +
			"also what that stop does once no rule decides."),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			test.Project = args[0]
			var r api.PolicyTestResult
			if err := call(api.MPolicyTest, test, &r); err != nil {
				return err
			}
			fmt.Printf("%s (%s)\n", r.Action, r.Reason)
			// The rules for this kind that did not decide, and why; rules
			// for other kinds are left out. Then the stop's rule, if one
			// was asked for and had its say.
			for _, c := range r.Trace {
				if c.Stop != "" {
					why := map[string]string{"match": "allows it (once)", "kind": "answers only edits", "outside": "answers only edits inside the worktree",
						"asks": "answers nothing itself"}[c.Outcome]
					fmt.Printf("  stop %s: %s\n", c.Stop, why)
					continue
				}
				why := map[string]string{"command": "command does not match", "path": "path does not match", "tool": "names another tool",
					"chained": "does not cover chained commands"}[c.Outcome]
				if why != "" {
					fmt.Printf("  rule %d: %s\n", c.Rule, why)
				}
			}
			return nil
		},
	}
	testCmd.Flags().StringVar(&test.Kind, "kind", "", "the request's tool `kind`, e.g. execute or edit")
	testCmd.Flags().StringVar(&test.Command, "command", "", "the request's shell command")
	testCmd.Flags().StringArrayVar(&test.Paths, "path", nil, "a `path` the request touches (repeatable)")
	testCmd.Flags().StringVar(&test.Tool, "tool", "", "the request's MCP tool as `server.tool`, e.g. sulky.commit")
	stopFlag(testCmd, &test.Stop)
	workspaceFlag(testCmd, &test.Workspace, "with --stop: the `workspace` whose worktree counts (default: the main one)")
	c.AddCommand(ls, add, set, rm, mv, testCmd)
	return c
}

// ruleHash is the hash of the rule at i as the daemon has the rules
// loaded, so a write is refused if config.toml has another rule there now
// (edited by hand since the last reload). Empty if it cannot tell.
func ruleHash(project string, i int) string {
	var r api.PolicyListResult
	if call(api.MPolicyList, api.ProjectRef{Project: project}, &r) != nil || i < 0 || i >= len(r.Rules) {
		return ""
	}
	return r.Rules[i].Hash
}

func policyWrite(method string, params any) error {
	var r api.PolicyListResult
	if err := call(method, params, &r); err != nil {
		return err
	}
	printPolicies(r)
	fmt.Println("(applies to new requests; approvals already waiting stay in the inbox)")
	return nil
}

func printPolicies(r api.PolicyListResult) {
	if len(r.Rules) == 0 {
		fmt.Printf("%s has no rules: every request waits in the inbox\n", r.Project)
		return
	}
	for _, p := range r.Rules {
		hits := ""
		if p.Hits7d > 0 {
			hits = fmt.Sprintf("  (%d in 7 days)", p.Hits7d)
		}
		fmt.Printf("%d  %s%s\n", p.Index, policyText(p), hits)
	}
}

// notifyCmd tries the notification setup.
func notifyCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "notify",
		Short: "Try the notifications set up in config.toml",
		Long:  long("sulky notifies through Notification Center and ntfy as [notify] in config.toml says."),
	}
	var sender string
	test := &cobra.Command{
		Use:   "test",
		Short: "Send a test notification through each sender",
		Long:  long("Through Notification Center and ntfy, as [notify] in config.toml configures them."),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			var r api.NotifyTestResult
			if err := call(api.MNotifyTest, api.NotifyTestParams{Sender: sender}, &r); err != nil {
				return err
			}
			failed := 0
			for _, s := range r.Sent {
				line := s.Sender + ": " + s.Status
				if s.Detail != "" {
					line += " – " + s.Detail
				}
				fmt.Println(line)
				if s.Status == "failed" {
					failed++
				}
			}
			if failed > 0 {
				return fmt.Errorf("%d sender(s) failed", failed)
			}
			return nil
		},
	}
	test.Flags().StringVar(&sender, "sender", "", "only this sender: macos or ntfy")
	c.AddCommand(test)
	return c
}
