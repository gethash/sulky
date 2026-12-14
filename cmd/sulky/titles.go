package main

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/terminal"
)

func wsRenameCmd() *cobra.Command {
	var reset bool
	c := &cobra.Command{
		Use:   "rename <workspace> <title…>",
		Short: "Give a workspace a title",
		Long: long("One line, up to 200 characters. It replaces the agent's title everywhere and the agent no " +
			"longer changes it; --reset follows the agent's title again."),
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			title := strings.TrimSpace(strings.Join(args[1:], " "))
			if reset == (title != "") {
				return fmt.Errorf("give a title, or --reset to follow the agent's title again")
			}
			var w store.Workspace
			if err := call(api.MWorkspaceRename, api.WorkspaceRenameParams{Workspace: args[0], Title: title}, &w); err != nil {
				return err
			}
			switch {
			case reset && w.Title != "":
				fmt.Printf("%s follows the agent's title again: %s\n", w.Ref(), w.Title)
			case reset:
				fmt.Printf("%s follows the agent's title again (none yet)\n", w.Ref())
			default:
				fmt.Printf("%s is titled %s\n", w.Ref(), w.Title)
			}
			return nil
		},
	}
	c.Flags().BoolVar(&reset, "reset", false, "drop the title you gave and follow the agent's")
	return c
}

// wsTermRenameCmd is a subcommand of `ws term`; it only collides with
// `ws term <workspace>` for a project that is itself called "rename".
func wsTermRenameCmd() *cobra.Command {
	var reset bool
	c := &cobra.Command{
		Use:   "rename <workspace> <terminal> <title…>",
		Short: "Give a terminal of a workspace a title",
		Long: long("<terminal> is shell, run, setup, teardown or a terminal's own name; the title has up to 80 " +
			"characters. --reset removes it."),
		Args: cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			title := strings.TrimSpace(strings.Join(args[2:], " "))
			if reset == (title != "") {
				return fmt.Errorf("give a title, or --reset to remove it")
			}
			var terms []terminal.Info
			if err := call(api.MTerminalList, api.WorkspaceRef{Workspace: args[0]}, &terms); err != nil {
				return err
			}
			for _, t := range terms {
				if t.Name != args[1] {
					continue
				}
				var info terminal.Info
				if err := call(api.MTerminalRename, api.TerminalRenameParams{ID: t.ID, Title: title}, &info); err != nil {
					return err
				}
				if info.Title == "" {
					fmt.Printf("terminal %s of %s has no title\n", info.Name, args[0])
				} else {
					fmt.Printf("terminal %s of %s is titled %s\n", info.Name, args[0], info.Title)
				}
				return nil
			}
			return fmt.Errorf("%s has no terminal %q (open one with `sulky ws term %s %s`)", args[0], args[1], args[0], args[1])
		},
	}
	c.Flags().BoolVar(&reset, "reset", false, "remove the title")
	return c
}
