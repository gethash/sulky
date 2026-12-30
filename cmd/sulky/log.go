package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"time"

	"github.com/spf13/cobra"

	"github.com/gethash/sulky/internal/api"
)

func logCmd() *cobra.Command {
	var n int
	var follow bool
	c := &cobra.Command{
		Use:   "log",
		Short: "Show the daemon's log, also from another machine",
		Long: long("Prints the last lines of the daemon's log ($SULKY_HOME/logs/sulky.log on the machine the daemon runs on), "+
			"read through the daemon, so it works over a forwarded socket too. When the file holds fewer lines, the one "+
			"before the last rotation fills up. Lines that look like a key or token are redacted, long lines are cut.",
			"The daemon writes the file only when it was started with --log, as `sulky install` and the app start it. "+
				"-f keeps printing new lines until Ctrl-C."),
		Example: examples("sulky log", "sulky log -n 1000", "sulky log -f"),
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !follow {
				var r api.SystemLogResult
				if err := call(api.MSystemLog, api.SystemLogParams{Lines: n}, &r); err != nil {
					return err
				}
				printLog(r)
				return nil
			}
			return followLog(n)
		},
	}
	c.Flags().IntVarP(&n, "lines", "n", 0, "how many of the last lines to show (default 200, at most 5000)")
	c.Flags().BoolVarP(&follow, "follow", "f", false, "keep printing lines as the daemon writes them")
	return c
}

func printLog(r api.SystemLogResult) {
	if r.Truncated {
		fmt.Fprintln(os.Stderr, "(older lines left out: the answer stops at 1 MiB)")
	}
	for _, l := range r.Lines {
		fmt.Println(l)
	}
}

// followLog prints the last n lines, then what the daemon appends, until
// Ctrl-C ends the follow.
func followLog(n int) error {
	c, err := client()
	if err != nil {
		return err
	}
	defer c.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	var r api.SystemLogResult
	if err := c.Call(ctx, api.MSystemLog, api.SystemLogParams{Lines: n, Follow: true}, &r); err != nil {
		return olderDaemon(api.MSystemLog, err)
	}
	printLog(r)
	for {
		select {
		case <-ctx.Done():
			stop, done := context.WithTimeout(context.Background(), 2*time.Second)
			defer done()
			_ = c.Call(stop, api.MSystemLogStop, api.SystemLogStopParams{FollowID: r.FollowID}, nil)
			return nil
		case m, ok := <-c.Notifications:
			if !ok {
				return errors.New("daemon connection closed")
			}
			if m.Method != api.NSystemLogLines {
				continue
			}
			var lines api.SystemLogLines
			if json.Unmarshal(m.Params, &lines) != nil || lines.FollowID != r.FollowID {
				continue
			}
			for _, l := range lines.Lines {
				fmt.Println(l)
			}
		}
	}
}
