package main

import (
	"os"

	"github.com/spf13/cobra"

	"github.com/gethash/sulky/internal/sshhelper"
)

// sshGuardCmd and sshAskpassCmd are the Mac app's helpers around its own ssh
// connection to a remote daemon; the app runs them from its bundled sulky.
// Both take their arguments verbatim (no flag parsing: ssh's own flags and
// prompts pass through) and exit with their own status.

func sshGuardCmd() *cobra.Command {
	return &cobra.Command{
		Use:                "ssh-guard -- <command> [args…]",
		Short:              "Run a command until stdin closes",
		Long:               long("The app's lifeline for its ssh tunnel: the command gets /dev/null as stdin and this process's stdout and stderr; when this process's stdin ends (the app quit or died) the command gets SIGTERM, then SIGKILL after 3 seconds. SIGTERM, SIGINT and SIGHUP are passed on. Exits with the command's status, 128+signal when a signal ended it."),
		Hidden:             true,
		DisableFlagParsing: true,
		Args:               cobra.ArbitraryArgs,
		Run: func(cmd *cobra.Command, args []string) {
			os.Exit(sshhelper.GuardMain(args))
		},
	}
}

func sshAskpassCmd() *cobra.Command {
	return &cobra.Command{
		Use:                "ssh-askpass <prompt>",
		Short:              "Ask the app one of ssh's questions",
		Long:               long("ssh's SSH_ASKPASS for the app's connection: sends the prompt to the app over SULKY_ASKPASS_SOCKET and prints exactly yes when the app answers yes; anything else exits 1 with nothing printed. A notice (SSH_ASKPASS_PROMPT=none) waits until ssh ends it or the app closes it."),
		Hidden:             true,
		DisableFlagParsing: true,
		Args:               cobra.ArbitraryArgs,
		Run: func(cmd *cobra.Command, args []string) {
			os.Exit(sshhelper.AskpassMain(args))
		},
	}
}
