package cli

import (
	"fmt"
	"os"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/cli/internal/browser"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

const logsDefault = 5

func logFlags(cmd *cobra.Command, o *engine.LogOptions) {
	cmd.Flags().IntVar(&o.Runs, "runs", logsDefault, "the latest this many runs")
	cmd.Flags().StringVar(&o.Since, "since", "", "only runs started after this: a duration back (7d, 12h) or a date (2026-11-17)")
}

func newLogsCmd() *cobra.Command {
	o := engine.LogOptions{Noun: edge.Noun}
	var out string
	cmd := (&cobra.Command{
		Use:         "logs <" + edge.Noun + ">",
		Annotations: readOnly(),
		Short:       "Export an " + edge.Noun + "'s recent logs as a zip: its runs, its file and the app's log lines about them, with secrets redacted",
		Long: "Writes a zip of its latest runs (each as `runs show` prints it, and its record), its file, and " +
			"the daemon's and frontends' log lines from those runs or naming it. What looks like a token, key or password " +
			"is replaced with [redacted] and the home folder is written ~, but the runs' text and tool results are kept: " +
			"read it before sharing it.",
		Example: "  " + product.Command + " " + edge.Tree + " logs standup\n  " + product.Command + " " + edge.Tree + " logs standup --since 2d --out ~/Desktop/standup.zip",
		Args:    cobra.ExactArgs(1),
		RunE: withCommandsOwn(func(cmd *cobra.Command, own *engine.CommandsOwn, args []string) error {
			res, err := remoteLogs(cmd, own, args, out)
			if res == nil && err == nil {
				res, err = own.ExportLogs(cmd.Context(), args[0], o, out, time.Now())
			}
			if err != nil {
				return err
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), res)
			}
			w := cmd.OutOrStdout()
			fmt.Fprintln(w, res.Path)
			for _, f := range res.Files {
				fmt.Fprintf(w, "  %-28s %s\n", f.Name, byteSize(f.Bytes))
			}
			return nil
		}),
	})
	logFlags(cmd, &o)
	cmd.Flags().StringVar(&out, "out", "", "write the zip here (default: the app's reports folder, kept a week)")
	hideFromTools(cmd, "out")
	jsonFlag(cmd.Flags(), engine.LogsOutput{})
	return annotate(served(forwarded(cmd), false), annFileOut, "out")
}

func remoteLogs(cmd *cobra.Command, own *engine.CommandsOwn, args []string, out string) (*engine.LogsOutput, error) {
	var logs engine.LogsOutput
	res, ok, err := remoteAnswer(cmd, own.Client, args, commandKey(cmd), nil, &logs)
	if !ok || err != nil {
		return nil, err
	}
	if logs.Path, err = own.LogsPath(args[0], out, time.Now()); err != nil {
		return nil, err
	}
	return &logs, os.WriteFile(logs.Path, res.File, 0o600)
}

func newReportCmd() *cobra.Command {
	o := engine.LogOptions{Noun: edge.Noun}
	var title, description string
	var includeLogs, dryRun bool
	cmd := (&cobra.Command{
		Use:   "report <" + edge.Noun + ">",
		Short: "Report a bug in an " + edge.Noun + ": opens a new issue on the app's GitHub repository, filled in, to file from your own account",
		Long: "Fills in a new issue (the title, what happened, the app's version and OS, its latest runs) and " +
			"opens it in the browser: you read it and submit it from your GitHub account. With --include-logs, its " +
			"logs (as `" + edge.Tree + " logs` exports them) are saved too and shown in the file manager: drag the zip onto " +
			"the issue (GitHub's page can't be handed a file). Issues on a public repository are public.",
		Example: "  " + product.Command + " " + edge.Tree + " report standup --title \"Posts twice\" --description \"It posted the report twice at 9:20.\" --include-logs",
		Args:    cobra.ExactArgs(1),
		RunE: withCommandsOwn(func(cmd *cobra.Command, own *engine.CommandsOwn, args []string) error {
			res, err := own.BugReport(cmd.Context(), args[0], o, title, description, includeLogs, time.Now())
			if err != nil {
				return err
			}
			var problems []string
			if !dryRun {
				res.Opened = true
				if err := browser.Open(res.URL); err != nil {
					res.Opened = false
					problems = append(problems, "can't open the browser: "+err.Error())
				}
				if res.Logs != nil {
					if err := browser.Reveal(res.Logs.Path); err != nil {
						problems = append(problems, "can't show the logs: "+err.Error())
					}
				}
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), res)
			}
			w := cmd.OutOrStdout()
			for _, p := range problems {
				fmt.Fprintln(cmd.ErrOrStderr(), "warning:", p)
			}
			if res.Opened {
				fmt.Fprintf(w, "Opened a new issue on %s: read it, then submit it.\n", res.Repo)
			} else {
				fmt.Fprintf(w, "Open this to file it on %s:\n%s\n", res.Repo, res.URL)
			}
			if res.Logs != nil {
				fmt.Fprintf(w, "Drag the logs onto the issue before submitting it: %s\n", res.Logs.Path)
			}
			return nil
		}),
	})
	logFlags(cmd, &o)
	cmd.Flags().StringVar(&title, "title", "", "the issue's title (default: \"<name>: \", to finish on the page)")
	cmd.Flags().StringVar(&description, "description", "", "what happened, and what you expected")
	cmd.Flags().BoolVar(&includeLogs, "include-logs", false, "also export the logs to attach (read them first: the issue may be public)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "only print the page's address (and export the logs): open nothing")
	jsonFlag(cmd.Flags(), engine.ReportOutput{})
	return cmd
}

func byteSize(n int) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}
