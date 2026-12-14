package main

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/gethash/sulky/internal/api"
)

// sessionOptionsCmd: `sulky s options <target>`.
func sessionOptionsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "options <target>",
		Short: "Show the options the agent offers and those in effect",
		Long: long("Model, mode, effort and whatever else the agent offers, with the values to choose from; * marks " +
			"modes that still ask before edits and commands. Then the stops, the current one in brackets."),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var v api.SessionOptionsResult
			if err := call(api.MSessionOptions, target(args[0]), &v); err != nil {
				return err
			}
			printOptions(v)
			return nil
		},
	}
}

func printOptions(v api.SessionOptionsResult) {
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "OPTION\tKIND\tCURRENT\tVALUES")
	for _, o := range v.Options {
		vals := make([]string, 0, len(o.Values))
		for _, x := range o.Values {
			s := x.Value
			if x.Asks {
				s += "*"
			}
			vals = append(vals, s)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", o.ID, o.Kind, o.Current, strings.Join(vals, " "))
	}
	_ = tw.Flush()
	if len(v.Stops) > 0 {
		parts := make([]string, 0, len(v.Stops))
		for _, st := range v.Stops {
			x := st.ID
			switch {
			case st.Current:
				x = "[" + x + "]"
			case !st.Available:
				x += " (n/a)"
			case st.Locked:
				x += " (--yes)"
			}
			parts = append(parts, x)
		}
		fmt.Println("stops: " + strings.Join(parts, " · "))
	}
	if v.Guarded {
		fmt.Println("* modes that ask before edits and commands; leaving them needs --yes (approvals = \"ask\")")
	}
	if v.ApprovalsOff {
		fmt.Println("! approvals are off: the current mode does not ask")
	}
}

// sessionSetCmd: `sulky s set <target> --mode … --effort … --model …`.
func sessionSetCmd() *cobra.Command {
	var p api.SessionConfigureParams
	var opts []string
	c := &cobra.Command{
		Use:   "set <target>",
		Short: "Change a running session's model, mode or other options",
		Long: long("--stop sets a stop (plan, ask, edits or auto): a mode together with how sulky answers "+
			"permission requests; it does not go with --mode. `sulky s options` lists what the agent offers.",
			"In a project with approvals = \"ask\", a mode or stop that does not ask needs --yes."),
		Example: examples(
			"sulky s set web/fix-login --model haiku",
			"sulky s set web/fix-login --stop plan",
			"sulky s set web/fix-login --option fast=on",
		),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p.Target = target(args[0])
			for _, kv := range opts {
				k, v, ok := strings.Cut(kv, "=")
				if !ok || k == "" {
					return fmt.Errorf("--option wants id=value, got %q", kv)
				}
				if p.Options == nil {
					p.Options = map[string]string{}
				}
				p.Options[k] = v
			}
			if p.Model == "" && p.Mode == "" && p.Effort == "" && p.Stop == "" && len(p.Options) == 0 {
				return errors.New("nothing to change: give --stop, --model, --mode, --effort or --option (see `sulky s options`)")
			}
			var res api.SessionConfigureResult
			if err := call(api.MSessionConfigure, p, &res); err != nil {
				var ae *api.Error
				if errors.As(err, &ae) && ae.Code == api.CodeConfirm {
					return fmt.Errorf("%s – add --yes", ae.Message)
				}
				return err
			}
			var parts []string
			for _, o := range res.Options.Options {
				if o.Kind != "other" || p.Options[o.ID] != "" {
					parts = append(parts, o.ID+" "+o.Current)
				}
			}
			sort.Strings(parts)
			if res.Options.Stop != "" {
				parts = append([]string{"stop " + res.Options.Stop}, parts...)
			}
			fmt.Printf("%s: %s\n", res.Session.ID, strings.Join(parts, ", "))
			for _, w := range res.Warnings {
				fmt.Fprintf(os.Stderr, "  ! %s\n", w)
			}
			if res.Options.ApprovalsOff {
				fmt.Fprintln(os.Stderr, "  ! approvals are off: the current mode does not ask")
			}
			return nil
		},
	}
	agentFlags(c, nil, &p.Model, &p.Mode, &p.Effort, "")
	stopFlag(c, &p.Stop)
	c.Flags().StringArrayVar(&opts, "option", nil, "another option as `id=value` (repeatable)")
	yesFlag(c, &p.Confirm, "confirm a mode or stop that does not ask in a project with approvals = \"ask\"")
	return c
}
