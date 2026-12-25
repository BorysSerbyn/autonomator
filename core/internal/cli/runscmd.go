package cli

import (
	"cmp"
	"fmt"
	"slices"
	"text/tabwriter"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/cli/internal/browser"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
)

func newRunsCmd() *cobra.Command {
	var since, before, remoteName string
	var limit int
	cmd := &cobra.Command{
		Use:         "runs [<" + edge.ClockNoun + ">]",
		Annotations: readOnly(),
		Short:       "List past runs (which ran, how they ended and why), newest first",
		Example: "  " + product.Command + " runs\n  " + product.Command + " runs standup --since 7d\n" +
			"  " + product.Command + " runs show standup/2026-11-19T172022Z",
		Args: cobra.MaximumNArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			page, err := listRuns(cmd, client, args, remoteName, func(f history.Filter) (history.RunsPage, error) {
				f.Limit = limit
				if since != "" {
					var err error
					if f.Since, err = engine.ParseSince(since, time.Now()); err != nil {
						return history.RunsPage{}, err
					}
				}
				return client.RunsPage(f, before)
			})
			if err != nil {
				return err
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), page)
			}
			runs := page.Runs
			out := cmd.OutOrStdout()
			if len(runs) == 0 {
				fmt.Fprintln(out, "No runs.")
				return nil
			}
			tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "ID\tSTARTED\tTRIGGER\tOUTCOME\tREASON")
			for _, r := range runs {
				origin := r.Origin
				if occurrence.CatchesUp(r.Origin) && r.For != nil {
					origin += " " + r.For.Local().Format("Jan 2")
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", r.ID, r.StartedAt.Local().Format("Mon Jan 2 15:04"),
					origin, r.Outcome, oneLine(r.Reason, 70))
			}
			if err := tw.Flush(); err != nil {
				return err
			}
			if page.More {
				fmt.Fprintf(out, "\nMore: --before %s\n", page.Next)
			}
			return nil
		}),
	}
	jsonFlag(cmd.Flags(), history.RunsPage{})
	cmd.Flags().StringVar(&since, "since", "", "only runs started after this: a duration back (7d, 12h) or a date (2026-11-17)")
	cmd.Flags().IntVar(&limit, "limit", 50, "at most this many runs (0 = all)")
	cmd.Flags().StringVar(&before, "before", "", "the page after this run (a run ID, as next gives it)")
	cmd.Flags().StringVar(&remoteName, "remote", "", "this remote's runs, asked of it now")
	cmd.AddCommand(newRunsShowCmd())
	return mcpTool(served(forwarded(cmd), true))
}

func listRuns(cmd *cobra.Command, client *engine.Client, args []string, remoteName string, local func(history.Filter) (history.RunsPage, error)) (history.RunsPage, error) {
	var f history.Filter
	if len(args) == 1 {
		theirs, name := remote.Split(args[0])
		if theirs != "" && remoteName != "" && theirs != remoteName {
			return history.RunsPage{}, fmt.Errorf("%s is on %s, not --remote %s", args[0], theirs, remoteName)
		}
		remoteName, f.Hook = cmp.Or(theirs, remoteName), name
	}
	if remoteName == "" {
		return local(f)
	}
	var page history.RunsPage
	res, err := forward(cmd, client, remoteName, "runs", slices.DeleteFunc([]string{f.Hook}, func(s string) bool { return s == "" }), nil)
	if err == nil {
		err = decodeAnswer(cmd, client, res, remoteName, &page)
	}
	return page, err
}

func newRunsShowCmd() *cobra.Command {
	var open bool
	cmd := &cobra.Command{
		Use:         "show <id>",
		Annotations: readOnly(),
		Short:       "Show one run in full: what it covered, how it ended, its tool calls and writes, and its final text",
		Long:        "Shows one run in full: what it covered, how it ended and why, its tool calls and writes, and its final text; a program's run, its exit code, summary and output.",
		Args:        cobra.ExactArgs(1),
		RunE: withCommandsOwn(func(cmd *cobra.Command, own *engine.CommandsOwn, args []string) error {
			found, err := remoteOr(cmd, own.Client, args, func() (history.Entry, error) {
				e, err := own.RunEntry(args[0])
				if err != nil {
					return history.Entry{}, err
				}
				return *e, nil
			})
			if err != nil {
				return err
			}
			e := &found
			views.RunRecord(e)
			if open {
				path, err := own.RunReport(e, time.Now())
				if err == nil {
					err = browser.Open(path)
				}
				if err != nil {
					return err
				}
				if !wantsJSON(cmd) {
					fmt.Fprintln(cmd.OutOrStdout(), path)
					return nil
				}
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), e)
			}
			e.WriteText(cmd.OutOrStdout())
			return nil
		}),
	}
	jsonFlag(cmd.Flags(), history.Entry{})
	cmd.Flags().BoolVar(&open, "open", false, "open a readable report of the run in the default app (frontends showing a run)")
	hideFromTools(cmd, "open")
	return mcpTool(served(forwarded(cmd), true))
}
