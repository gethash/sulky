package main

import (
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/store"
)

// searchCmd searches the transcripts of all sessions (session.search).
func searchCmd() *cobra.Command {
	var q api.SessionSearchParams
	c := &cobra.Command{
		Use:   "search <words…>",
		Short: "Search the transcripts of all sessions",
		Long: long(`Every word must occur, each also as the start of a longer one (pay finds payment); "quoted ` +
			`phrases" match as written. Prompts, replies, tool calls, approvals and errors are searched; a turn ` +
			`shows up once it has ended.`),
		Example: examples(
			"sulky search login password",
			`sulky search '"rate limit"' --project web`,
		),
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			q.Query = strings.Join(args, " ")
			var r api.SessionSearchResult
			if err := call(api.MSessionSearch, q, &r); err != nil {
				return err
			}
			if len(r.Hits) == 0 {
				fmt.Println("nothing found")
				return nil
			}
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			for _, h := range r.Hits {
				ref := h.Workspace
				if h.Archived { // its history: sulky ws sessions <id>
					ref += " (archived)"
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", ref, h.SessionID, time.UnixMilli(h.TS).Format("01-02 15:04"), h.Kind, marked(h))
			}
			return tw.Flush()
		},
	}
	projectFlag(c, &q.Project, "")
	workspaceFlag(c, &q.Workspace, "only this `workspace` (<project>/<name>, or an archived one's id)")
	c.Flags().IntVar(&q.Limit, "limit", 20, "at most this many hits, up to 200")
	return c
}

// marked puts the matches of a hit's snippet in brackets.
func marked(h store.SearchHit) string {
	r := []rune(h.Snippet)
	var b strings.Builder
	at := 0
	for _, hl := range h.Highlights {
		if hl.From < at || hl.To > len(r) {
			continue
		}
		b.WriteString(string(r[at:hl.From]) + "[" + string(r[hl.From:hl.To]) + "]")
		at = hl.To
	}
	b.WriteString(string(r[at:]))
	return b.String()
}
