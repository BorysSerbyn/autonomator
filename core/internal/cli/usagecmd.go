package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/statusline"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

func newUsageCmd() *cobra.Command {
	var watch bool
	cmd := &cobra.Command{
		Use:   "usage [<provider>]",
		Short: "A provider's usage against its limit: the Claude plan's, or the spend on Anthropic's API; none on Codex",
		Long: "Of the provider named, or of those enabled, the one most automations that are on run on. `providers list` has the usage of each. " +
			"On a Claude plan (claude-code), the plan's 5-hour and weekly usage against its provider's usage-limit, as " +
			"Claude Code's /usage reports it (read again when the last reading is over 10 minutes old; no tokens " +
			"used); the app never works out a cost for it. On Anthropic's API, what runs spent at " +
			"list prices against the " +
			"budgets of that provider (budget-window-usd, budget-weekly-usd). Past the limit, scheduled runs don't start and are recorded as skipped; runs " +
			"started by hand still run. On Codex, or an OpenAI-compatible API, the app has no usage to read, so there's no limit (kind none).",
		Annotations: readOnly(),
		Args:        cobra.MaximumNArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			if watch && len(args) > 0 {
				return errors.New("--watch follows the usage of the provider most used: `" + product.Command + " providers list --watch` follows each")
			}
			if watch {
				ctx, say := eachOnALine(cmd.Context(), cmd.OutOrStdout())
				client.WatchUsage(ctx, sayOrWhyNot(say, func(is engine.AsOf[usage.Report]) views.UsageReport { return views.Usage(is.Is, is.Day) }))
				return nil
			}
			r, err := client.Usage(cmd.Context(), strings.Join(args, ""))
			if err != nil {
				return err
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), views.Usage(r, time.Now()))
			}
			w := cmd.OutOrStdout()
			switch r.Kind {
			case usage.KindPlan:
				printPlan(w, r)
			case usage.KindNone:
				fmt.Fprintln(w, "No usage limit with this provider: the app can't read its usage, and its runs have no cost.")
			default:
				printBudget(w, r)
			}
			if r.Over {
				fmt.Fprintf(w, "\nScheduled runs don't start: %s.\n", r.Reason)
			}
			return nil
		}),
	}
	watchFlag(cmd, &watch)
	jsonFlag(cmd.Flags(), views.UsageReport{})
	cmd.AddCommand(newStatusLineCmd())
	return cmd
}

func printPlan(w io.Writer, r usage.Report) {
	fmt.Fprintf(w, "Claude plan usage (scheduled runs stop past %g%%):\n", r.LimitPercent)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	if len(r.Windows) == 0 {
		fmt.Fprint(tw, "  5h\tnot known\n  7d\tnot known\n")
	}
	for _, win := range r.Windows {
		if win.UsedPercent == nil {
			fmt.Fprintf(tw, "  %s\tnot known\n", win.Length)
			continue
		}
		fmt.Fprintf(tw, "  %s\t%.0f%%\tresets %s\n", win.Length, *win.UsedPercent, win.ResetsAt.Local().Format("Mon 15:04"))
	}
	_ = tw.Flush()
	for _, m := range r.Models {
		fmt.Fprintf(w, "  (%s weekly: %.0f%%, not applied)\n", m.Model, m.UsedPercent)
	}
	if r.FetchedAt != nil {
		fmt.Fprintf(w, "As of %s.\n", r.FetchedAt.Local().Format("Mon 15:04"))
	}
	if r.ReadError != "" {
		fmt.Fprintf(w, "Couldn't read it just now: %s\n", r.ReadError)
	}
}

func printBudget(w io.Writer, r usage.Report) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ON "+strings.ToUpper(r.Provider)+"\tSPENT\tBUDGET")
	for _, win := range r.Windows {
		budget := "none"
		if *win.BudgetUSD > 0 {
			budget = fmt.Sprintf("$%.2f", *win.BudgetUSD)
		}
		fmt.Fprintf(tw, "last %s\t$%.2f\t%s\n", win.Length, *win.SpentUSD, budget)
	}
	_ = tw.Flush()
}

func newStatusLineCmd() *cobra.Command {
	var carried string
	cmd := &cobra.Command{
		Use:   "statusline",
		Short: "Claude Code runs this as its status line: it records the plan's usage, then runs yours",
		Long: "While the app can't read the Claude plan's usage from Claude Code's /usage, it reads it from Claude " +
			"Code's status line instead. `usage statusline install` makes Claude Code run this command as its " +
			"status line (in ~/.claude/settings.json, changing nothing else); it runs the status line you had with " +
			"the same input, so it looks the same. `uninstall` puts yours back. Run with no subcommand, it's the " +
			"status line itself: it reads Claude Code's input on stdin, and never fails.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			in, _ := io.ReadAll(io.LimitReader(cmd.InOrStdin(), 1<<20))
			l, err := layoutOf(cmd)
			if err != nil {
				return nil
			}
			mine, told := commandsOwn(l).StatusLineSees(in, carried)
			defer told()
			if shown, once := statusline.ShownOnce(mine); mine != "" && once {
				_ = runShell(mine, bytes.NewReader(in), cmd.OutOrStdout(), cmd.ErrOrStderr(), shown)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&carried, statusline.WrapsFlag, "", "the status line you had, as install writes it here")
	_ = cmd.Flags().MarkHidden(statusline.WrapsFlag)
	switchCmd := func(install bool) *cobra.Command {
		use, short := "uninstall", "Put back the Claude Code status line you had"
		if install {
			use, short = "install", "Have Claude Code's status line record the plan's usage (yours keeps showing)"
		}
		c := &cobra.Command{
			Use: use, Short: short, Args: cobra.NoArgs,
			RunE: withCommandsOwn(func(cmd *cobra.Command, own *engine.CommandsOwn, _ []string) error {
				command := ""
				if install {
					var err error
					if command, err = statusLineCommand(own.Layout); err != nil {
						return err
					}
				}
				out, err := own.SetStatusLine(command)
				if err != nil {
					return err
				}
				if wantsJSON(cmd) {
					return writeJSON(cmd.OutOrStdout(), out)
				}
				switch {
				case out.Installed && out.Wraps != "":
					fmt.Fprintf(cmd.OutOrStdout(), "Claude Code's status line now records the plan's usage, and still shows yours (%s).\n", out.Wraps)
				case out.Installed:
					fmt.Fprintln(cmd.OutOrStdout(), "Claude Code's status line now records the plan's usage (it shows nothing).")
				default:
					fmt.Fprintln(cmd.OutOrStdout(), "Your Claude Code status line is back as it was.")
				}
				return nil
			}),
		}
		jsonFlag(c.Flags(), engine.StatusLineOutput{})
		return c
	}
	cmd.AddCommand(switchCmd(true), switchCmd(false))
	return cmd
}

func statusLineCommand(l engine.Layout) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	command := shellQuote(exe)
	if !l.AtUsualPath() {
		command += " --config " + shellQuote(l.Config())
	}
	return command, nil
}
