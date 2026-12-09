package cli

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/browser"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
)

func newRunsCmd() *cobra.Command {
	var since, before, remoteName string
	var limit int
	cmd := &cobra.Command{
		Use:         "runs [<routine>]",
		Annotations: readOnly(),
		Short:       "List past runs (which ran, how they ended and why), newest first",
		Example: "  " + product.Command + " runs\n  " + product.Command + " runs standup --since 7d\n" +
			"  " + product.Command + " runs show standup/2026-11-19T092022",
		Args: cobra.MaximumNArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			page, err := listRuns(cmd, a, args, remoteName, func(f history.Filter) (history.RunsPage, error) {
				f.Limit = limit
				if since != "" {
					var err error
					if f.Since, err = parseSince(since, time.Now()); err != nil {
						return history.RunsPage{}, err
					}
				}
				return a.RunsPage(f, before)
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
				trig := r.Trigger
				if (occurrence.Occurrence{Trigger: r.Trigger}).CatchesUp() && r.For != nil {
					trig += " " + r.For.Local().Format("Jan 2")
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", r.ID, r.StartedAt.Local().Format("Mon Jan 2 15:04"),
					trig, r.Outcome, oneLine(r.Reason, 70))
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
	return forwarded(cmd)
}

func listRuns(cmd *cobra.Command, a *engine.App, args []string, remoteName string, local func(history.Filter) (history.RunsPage, error)) (history.RunsPage, error) {
	var f history.Filter
	if len(args) == 1 {
		theirs, name := remote.Split(args[0])
		if theirs != "" && remoteName != "" && theirs != remoteName {
			return history.RunsPage{}, fmt.Errorf("%s is on %s, not --remote %s", args[0], theirs, remoteName)
		}
		remoteName, f.Routine = cmp.Or(theirs, remoteName), name
	}
	if remoteName == "" {
		return local(f)
	}
	var page history.RunsPage
	res, err := forward(cmd, a, remoteName, "runs", slices.DeleteFunc([]string{f.Routine}, func(s string) bool { return s == "" }), nil)
	if err == nil {
		err = decodeAnswer(a, res, remoteName, &page)
	}
	return page, err
}

func newRunsShowCmd() *cobra.Command {
	var open bool
	cmd := &cobra.Command{
		Use:         "show <id>",
		Annotations: readOnly(),
		Short:       "Show one run in full: what it covered, how it ended, its tool calls and writes, and its final text (a program's: its exit code, summary and output)",
		Args:        cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			e, err := remoteOr(cmd, a, args, func() (*history.Entry, error) { return a.RunEntry(args[0]) })
			if err != nil {
				return err
			}
			if open {
				path, err := openRunReport(a, e)
				if err != nil {
					return err
				}
				fmt.Fprintln(cmd.OutOrStdout(), path)
				return nil
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), e)
			}
			printRun(cmd.OutOrStdout(), e)
			return nil
		}),
	}
	jsonFlag(cmd.Flags(), history.Entry{})
	cmd.Flags().BoolVar(&open, "open", false, "open a readable report of the run in the default app (frontends showing a run)")
	hideFromMCP(cmd, "open") // opening on my desktop isn't a client's business
	cmd.MarkFlagsMutuallyExclusive("open", "json")
	return forwarded(cmd)
}

func printRun(w io.Writer, e *history.Entry) {
	fmt.Fprintf(w, "%s\n", e.ID)
	fmt.Fprintf(w, "  trigger   %s\n", e.Trigger)
	if e.For != nil && e.Trigger != occurrence.Manual {
		fmt.Fprintf(w, "  for       %s\n", e.For.Local().Format("Mon Jan 2 15:04"))
	}
	fmt.Fprintf(w, "  started   %s\n", e.StartedAt.Local().Format("Mon Jan 2 15:04:05"))
	if e.FinishedAt != nil {
		fmt.Fprintf(w, "  finished  %s (%s)\n", e.FinishedAt.Local().Format("15:04:05"), e.FinishedAt.Sub(e.StartedAt).Round(time.Second))
	}
	fmt.Fprintf(w, "  outcome   %s\n", e.Outcome)
	if e.Result != nil && e.Result.Output != nil {
		if b, err := json.MarshalIndent(e.Result.Output, "            ", "  "); err == nil {
			fmt.Fprintf(w, "  output    %s\n", b)
		}
	}
	if e.SessionID != "" {
		fmt.Fprintf(w, "  session   %s\n", e.SessionID)
	}
	if e.Reason != "" {
		fmt.Fprintf(w, "  reason    %s\n", e.Reason)
	}
	for _, k := range []string{"today", "since"} {
		if v, ok := e.Inputs[k]; ok {
			fmt.Fprintf(w, "  %-9s %v\n", k, v)
		}
	}
	if p := e.Program; p != nil {
		fmt.Fprintf(w, "\n[program · exit %d]\n", p.ExitCode)
		if p.Summary != "" {
			fmt.Fprintf(w, "  summary   %s\n", p.Summary)
		}
		if out := strings.TrimSpace(p.Output); out != "" {
			fmt.Fprintf(w, "\n%s\n", out)
		}
		if p.OutputTruncated {
			fmt.Fprintln(w, "[output past this isn't kept]")
		}
		for _, n := range p.Notified {
			fmt.Fprintf(w, "  notified  %s\n", n)
		}
		for _, n := range p.NotifyProblems {
			fmt.Fprintf(w, "  notify    %s\n", n)
		}
	}
	r := e.Result
	if r == nil {
		return
	}
	fmt.Fprintf(w, "\n[%s]\n", r.Summary())
	if r.Case != "" {
		fmt.Fprintf(w, "  case      %s\n", r.Case)
	}
	if r.Evidence != "" {
		fmt.Fprintf(w, "  evidence  %s\n", r.Evidence)
	}
	if len(r.Calls) > 0 {
		printCalls(w, r.Calls)
	} else {
		// Records from before every call was kept: only the writes.
		for _, wr := range r.Writes {
			status := "done"
			switch {
			case r.DryRun:
				status = "intercepted (dry run)"
			case wr.Error != "":
				status = "failed: " + wr.Error
			}
			fmt.Fprintf(w, "  write %s: %s\n", wr.Tool, status)
		}
	}
	if text := strings.TrimSpace(r.Text); text != "" {
		fmt.Fprintf(w, "\n%s\n", text)
	}
}

// printCalls is the run's tool-call record: each call, its arguments, and
// what it returned or its error (as kept: clipped past the record's caps).
func printCalls(w io.Writer, calls []llm.Call) {
	fmt.Fprintf(w, "\ntool calls (%d):\n", len(calls))
	for i, c := range calls {
		at := ""
		if c.At != nil {
			at = c.At.Local().Format("15:04:05") + " "
		}
		kind := ""
		switch {
		case c.Intercepted:
			kind = " [write, intercepted: dry run]"
		case c.Write:
			kind = " [write]"
		}
		args, _ := json.Marshal(c.Args)
		fmt.Fprintf(w, "  %d. %s%s%s %s\n", i+1, at, c.Tool, kind, args)
		out, label := c.Result, "→"
		if c.Error != "" {
			out, label = c.Error, "✗"
		}
		if out != "" {
			fmt.Fprintf(w, "     %s %s\n", label, strings.ReplaceAll(strings.TrimSpace(out), "\n", "\n       "))
		}
		if c.Truncated {
			fmt.Fprintf(w, "     [clipped: %d of %d bytes kept]\n", len(out), c.ResultSize)
		}
	}
}

// parseSince reads "7d", "12h" (back from now) or a date "2026-11-17" (local).
func parseSince(s string, now time.Time) (time.Time, error) {
	if n, ok := strings.CutSuffix(s, "d"); ok {
		var days int
		if _, err := fmt.Sscanf(n, "%d", &days); err == nil && days >= 0 {
			return now.AddDate(0, 0, -days), nil
		}
	}
	if d, err := time.ParseDuration(s); err == nil && d >= 0 {
		return now.Add(-d), nil
	}
	if t, err := time.ParseInLocation("2006-01-02", s, now.Location()); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("--since %q: want a duration (7d, 12h) or a date (2026-11-17)", s)
}

func oneLine(s string, width int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len([]rune(s)) > width {
		return string([]rune(s)[:width-1]) + "…"
	}
	return s
}

// reportsKept is how long a run report written for opening is kept.
const reportsKept = 7 * 24 * time.Hour

// pruneReports removes reports written more than reportsKept ago: they're
// only for opening, and the run history holds the runs.
func pruneReports(dir string, now time.Time) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && now.Sub(info.ModTime()) > reportsKept {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// openRunReport writes a readable report of a run (as `runs show` prints it)
// and opens it (`runs show --open`).
func openRunReport(a *engine.App, e *history.Entry) (string, error) {
	dir := a.Layout.Reports()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	pruneReports(dir, time.Now())
	path := filepath.Join(dir, strings.NewReplacer("/", "_", ":", "_").Replace(e.ID)+".txt")
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	printRun(f, e)
	if err := f.Close(); err != nil {
		return "", err
	}
	return path, browser.Open(path)
}
