package cli

import (
	"cmp"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Dismissed struct {
	Routine   string          `json:"routine"`
	Hook      bool            `json:"hook,omitempty" desc:"Hook is true when Routine names a hook."`
	Dismissed []runstatus.Gap `json:"dismissed" desc:"Dismissed are the gaps it dismissed, oldest first."`
	Gaps      int             `json:"gaps" desc:"Gaps is how many gaps it has left."`
}

func gapsTarget(hook bool) (what, group string, find func(*engine.App, string) (*engine.Hook, error)) {
	if hook {
		return "hook", "hooks", func(a *engine.App, name string) (*engine.Hook, error) { return a.FindHook(name) }
	}
	return "routine", "routines", func(a *engine.App, name string) (*engine.Hook, error) { return a.Find(name) }
}

func newDismissCmd(hook bool) *cobra.Command {
	what, _, find := gapsTarget(hook)
	var all bool
	cmd := &cobra.Command{
		Use:   "dismiss <" + what + "> [<occurrence>]",
		Short: "Count a gap of a " + what + " whose runs stand alone as done, as a success would, without running it (one, by its occurrence, or --all)",
		Long: "A gap is an occurrence (a time it was due" + map[bool]string{false: "", true: ": an event"}[hook] +
			") within its catch-up window that no run succeeded at, whatever the reason. Dismissing it " +
			"closes it for good, as a success would. The occurrence is as `show` lists it.",
		Args: cobra.RangeArgs(1, 2),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			out, err := remoteOr(cmd, a, args, func() (Dismissed, error) {
				if len(args) == 2 == all {
					return Dismissed{}, fmt.Errorf("give one gap's occurrence or --all")
				}
				x, err := find(a, args[0])
				if err != nil {
					return Dismissed{}, err
				}
				occurrence := ""
				if len(args) == 2 {
					occurrence = args[1]
				}
				now := time.Now()
				gaps, err := a.Dismiss(x, occurrence, all, now)
				if err != nil {
					return Dismissed{}, err
				}
				left, _ := a.Gaps(x, now)
				return Dismissed{Routine: x.Name(), Hook: hook, Dismissed: gaps, Gaps: len(left)}, nil
			})
			if err != nil {
				return err
			}
			text := fmt.Sprintf("Dismissed %d gap(s) of %s; %d left.", len(out.Dismissed), out.Routine, out.Gaps)
			if len(out.Dismissed) == 0 {
				text = "No gaps."
			}
			return emit(cmd, out, text)
		}),
	}
	cmd.Flags().BoolVar(&all, "all", false, "dismiss every gap")
	jsonFlag(cmd.Flags(), Dismissed{})
	return forwarded(cmd)
}

type CatchUpOutput struct {
	Routine string          `json:"routine"`
	Hook    bool            `json:"hook,omitempty" desc:"Hook is true when Routine names a hook."`
	DryRun  bool            `json:"dryRun,omitempty" desc:"DryRun is true when it only lists the gaps it would take."`
	Gaps    []runstatus.Gap `json:"gaps" desc:"Gaps are the gaps it takes (would take), oldest first: at most 20. A\nbackfill's occurrence that never ran is one with no run."`
	Left    int             `json:"left" desc:"Left is how many are left beyond them, for another catch-up."`
	Warning string          `json:"warning,omitempty" desc:"Warning is why it may be held back but isn't: usage over the limit."`
	Log     string          `json:"log,omitempty" desc:"Log is where its runs' output goes; how it went is in run status\n(catchingUp while it runs), the run history and its notification."`
}

func newCatchUpCmd(hook bool) *cobra.Command {
	what, _, _ := gapsTarget(hook)
	return catchUpCmd(hook, false, &cobra.Command{
		Use:   "catch-up <" + what + ">",
		Short: "Run the oldest 20 gaps of a " + what + " whose runs stand alone, in the background, one at a time",
		Long: "Runs each gap as it would have run at its occurrence" + map[bool]string{false: " (as of its time)",
			true: " (with the event it missed, as it was)"}[hook] + ", oldest first, one after another, detached " +
			"so it keeps going whatever started it. Every gap taken is tried: one that fails stays a gap. " +
			"Its runs never count as its last run, so a failed one doesn't turn it red. Run status shows it " +
			"(catchingUp), `stop` ends it (the gaps not yet run stay gaps), and one notification says how it went. " +
			"With more than 20 gaps, catching up again takes the next ones. It's refused while it isn't trusted " +
			"or ready, and while a catch-up of it runs; over the usage limit it warns and runs anyway.",
	})
}

func newBackfillCmd() *cobra.Command {
	return catchUpCmd(false, true, &cobra.Command{
		Use:   "backfill <routine>",
		Short: "Make occurrences of a routine whose runs stand alone at past times (before it existed, or outside its schedule) and catch them up",
		Long: "Makes occurrences: its schedule's from --from to --to (one day without --to), and each --at " +
			"time, whether its schedule has it or not. Each is a gap until a run of it succeeds or I dismiss it, " +
			"and then they're caught up as `catch-up` does: the oldest 20 gaps, each as of its time, in the " +
			"background one at a time; catching up again takes the ones left. A routine covering the previous " +
			"workday is backfilled with the day after the one to cover: for a Friday, the following Monday.",
		Example: "  " + product.Command + " routines backfill timesheet --from 2026-11-16 --to 2026-11-20\n" +
			"  " + product.Command + " routines backfill timesheet --at 2026-11-21T09:00   # a Saturday, off its schedule",
	})
}

func catchUpCmd(hook, backfill bool, cmd *cobra.Command) *cobra.Command {
	_, group, find := gapsTarget(hook)
	verb := strings.Fields(cmd.Use)[0]
	var dryRun, here bool
	var from, to string
	var at []string
	cmd.Annotations = map[string]string{annReadOnlyWith: "dry-run"}
	cmd.Args = cobra.ExactArgs(1)
	cmd.RunE = withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
		if here {
			x, err := find(a, args[0])
			if err != nil {
				return err
			}
			res, err := a.CatchUp(cmd.Context(), x, cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s: caught up %d of %d; %d failed; %d not run\n", x.Name(), res.Done, res.Taken, res.Failed, res.Left)
			return nil
		}
		out, err := remoteOr(cmd, a, args, func() (CatchUpOutput, error) {
			x, err := find(a, args[0])
			if err != nil {
				return CatchUpOutput{}, err
			}
			now := time.Now()
			var made []time.Time
			if backfill {
				b, err := engine.ParseBackfill(from, to, at, now)
				if err != nil {
					return CatchUpOutput{}, err
				}
				if made, err = a.BackfillOccurrences(x, b, now); err != nil {
					return CatchUpOutput{}, err
				}
			}
			if !dryRun {
				if err := a.CheckCatchUp(x); err != nil {
					return CatchUpOutput{}, err
				}
			}
			gaps, left, err := a.CatchUpPlan(x, made, now)
			out := CatchUpOutput{Routine: x.Name(), Hook: hook, DryRun: dryRun, Gaps: gaps, Left: left}
			if err != nil || dryRun {
				return out, err
			}
			if len(gaps) == 0 {
				return out, fmt.Errorf("%s has nothing to %s", x.Name(), strings.ReplaceAll(verb, "-", " "))
			}
			if err := a.AddBackfilled(x, made); err != nil {
				return out, err
			}
			out.Warning, out.Log = a.UsageWarning(cmd.Context(), x, now), a.Layout.StartLog()
			return out, startDetached(a, []string{group, "catch-up", x.Name(), "--here"})
		})
		if err != nil {
			return err
		}
		if out.Warning != "" && !wantsJSON(cmd) {
			fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s; running anyway, as you started it\n", out.Warning)
		}
		return emit(cmd, out, catchUpText(out))
	})
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "list what it would take, in order, without running it")
	if backfill {
		cmd.Flags().StringVar(&from, "from", "", "the first day to take its schedule's occurrences of, YYYY-MM-DD")
		cmd.Flags().StringVar(&to, "to", "", "the last day, YYYY-MM-DD (default: --from)")
		cmd.Flags().StringSliceVar(&at, "at", nil, "a time to run as of, YYYY-MM-DDTHH:MM, on its schedule or not (repeatable)")
	}
	if !backfill {
		cmd.Flags().BoolVar(&here, "here", false, "run it in this process (what the background process runs)")
		_ = cmd.Flags().MarkHidden("here")
	}
	jsonFlag(cmd.Flags(), CatchUpOutput{})
	return forwarded(cmd)
}

func catchUpText(out CatchUpOutput) string {
	var b strings.Builder
	if out.DryRun {
		fmt.Fprintf(&b, "Would catch up %d of %s, oldest first:\n", len(out.Gaps), out.Routine)
	} else {
		fmt.Fprintf(&b, "Catching up %d of %s in the background", len(out.Gaps), out.Routine)
		if out.Log != "" {
			fmt.Fprintf(&b, " (log: %s)", out.Log)
		}
		b.WriteString(":\n")
	}
	for _, g := range out.Gaps {
		fmt.Fprintln(&b, "  "+gapLine(g))
	}
	if out.Left > 0 {
		fmt.Fprintf(&b, "%d more left after them.\n", out.Left)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func gapList(cmd *cobra.Command, a *engine.App, x *engine.Hook) []runstatus.Gap {
	gaps, err := a.Gaps(x, time.Now())
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s: gaps: %v\n", x.Name(), err)
	}
	return gaps
}

func printGaps(out io.Writer, gaps []runstatus.Gap) {
	if len(gaps) == 0 {
		return
	}
	fmt.Fprintf(out, "  gaps      %s\n", runstatus.GapCount(len(gaps)))
	for _, g := range gaps[:min(len(gaps), engine.CatchUpMax)] {
		fmt.Fprintln(out, "    "+gapLine(g))
	}
	if n := len(gaps) - engine.CatchUpMax; n > 0 {
		more := fmt.Sprint(n)
		if len(gaps) >= runstatus.MaxGaps {
			more += "+"
		}
		fmt.Fprintf(out, "    and %s more\n", more)
	}
}

func gapLine(g runstatus.Gap) string {
	line := g.At.Local().Format("Mon 2 Jan 15:04") + "  " + g.Occurrence
	line += "  " + cmp.Or(string(g.Outcome), "not run yet")
	if g.Reason != "" && g.Outcome != "" {
		line += "  " + g.Reason
	}
	if g.Run != "" {
		line += " (" + g.Run + ")"
	}
	return line
}
