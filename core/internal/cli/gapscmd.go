package cli

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

// Dismissed is the output of `routines dismiss` and `hooks dismiss --json`.
type Dismissed struct {
	Routine string `json:"routine"`
	// Hook is true when Routine names a hook.
	Hook bool `json:"hook,omitempty"`
	// Dismissed are the gaps it dismissed, oldest first.
	Dismissed []runstatus.Gap `json:"dismissed"`
	// Gaps is how many gaps it has left.
	Gaps int `json:"gaps"`
}

// newDismissCmd is `routines dismiss` (hook: `hooks dismiss`): closes a gap,
// or every one, without running it.
func newDismissCmd(hook bool) *cobra.Command {
	what, find := "routine", func(a *engine.App, name string) (engine.Runnable, error) { return a.Find(name) }
	if hook {
		what, find = "hook", func(a *engine.App, name string) (engine.Runnable, error) { return a.FindHook(name) }
	}
	var all bool
	cmd := &cobra.Command{
		Use:   "dismiss <" + what + "> [<occurrence>]",
		Short: "Close a gap of a " + what + " whose runs stand alone without running it (one, by its occurrence, or --all); kept in its history",
		Long: "A gap is an occurrence (a time it was due" + map[bool]string{false: "", true: ": an event"}[hook] +
			") within its catch-up window with no successful run: missed, failed or needing a sign-in. Dismissing it " +
			"records that it needs no run. The occurrence is as `show` lists it.",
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
			return emit(cmd, out, fmt.Sprintf("Dismissed %d gap(s) of %s; %d left.", len(out.Dismissed), out.Routine, out.Gaps))
		}),
	}
	cmd.Flags().BoolVar(&all, "all", false, "dismiss every gap")
	jsonFlag(cmd.Flags(), Dismissed{})
	return forwarded(cmd)
}

// CatchUpOutput is the output of `routines catch-up` and `hooks catch-up --json`.
type CatchUpOutput struct {
	Routine string `json:"routine"`
	// Hook is true when Routine names a hook.
	Hook bool `json:"hook,omitempty"`
	// DryRun is true when it only lists the gaps it would take.
	DryRun bool `json:"dryRun,omitempty"`
	// Gaps are the gaps it takes (would take), oldest first: at most 20.
	Gaps []runstatus.Gap `json:"gaps"`
	// Left is how many gaps are left beyond them, for another catch-up.
	Left int `json:"left"`
	// Warning is why it may be held back but isn't: usage over the limit.
	Warning string `json:"warning,omitempty"`
	// Log is where its runs' output goes; how it went is in run status
	// (catchingUp while it runs), the run history and its notification.
	Log string `json:"log,omitempty"`
}

// newCatchUpCmd is `routines catch-up` (hook: `hooks catch-up`): runs its
// oldest gaps in the background.
func newCatchUpCmd(hook bool) *cobra.Command {
	what, group, find := "routine", "routines", func(a *engine.App, name string) (engine.Runnable, error) { return a.Find(name) }
	if hook {
		what, group, find = "hook", "hooks", func(a *engine.App, name string) (engine.Runnable, error) { return a.FindHook(name) }
	}
	var dryRun, here bool
	cmd := &cobra.Command{
		Use:   "catch-up <" + what + ">",
		Short: "Run the oldest 20 gaps of a " + what + " whose runs stand alone, in the background, in batches of 5",
		Long: "Runs each gap as it would have run at its occurrence" + map[bool]string{false: " (as of its time, as `run --date` does)",
			true: " (with the event it missed, as it was)"}[hook] + ", in batches of 5 one after another, detached " +
			"so it keeps going whatever started it. Every gap taken is tried: one that fails again stays a gap. " +
			"Its runs never count as its last run, so a failed one doesn't turn it red. Run status shows it " +
			"(catchingUp), `stop` ends it (the gaps not yet run stay gaps), and one notification says how it went. " +
			"With more than 20 gaps, catching up again takes the next ones. It's refused while it isn't trusted " +
			"or ready, and while a catch-up of it runs; over the usage limit it warns and runs anyway.",
		Annotations: map[string]string{annReadOnlyWith: "dry-run"},
		Args:        cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			if here {
				x, err := find(a, args[0])
				if err != nil {
					return err
				}
				res, err := a.CatchUp(cmd.Context(), x, cmd.ErrOrStderr())
				if err != nil {
					return err
				}
				fmt.Fprintf(cmd.OutOrStdout(), "%s: caught up %d of %d; %d failed again; %d not run\n", x.Name(), res.Done, res.Taken, res.Failed, res.Left)
				return nil
			}
			out, err := remoteOr(cmd, a, args, func() (CatchUpOutput, error) {
				x, err := find(a, args[0])
				if err != nil {
					return CatchUpOutput{}, err
				}
				if !dryRun {
					if err := a.CheckCatchUp(x); err != nil {
						return CatchUpOutput{}, err
					}
				}
				now := time.Now()
				gaps, left, err := a.CatchUpPlan(x, now)
				out := CatchUpOutput{Routine: x.Name(), Hook: hook, DryRun: dryRun, Gaps: gaps, Left: left}
				if err != nil || dryRun {
					return out, err
				}
				if len(gaps) == 0 {
					return out, fmt.Errorf("%s has no gaps to catch up", x.Name())
				}
				out.Warning, out.Log = a.UsageWarning(cmd.Context(), x, now), a.Layout.StartLog()
				return out, startDetached(a, []string{group, "catch-up", x.Name(), "--here"})
			})
			if err != nil {
				return err
			}
			if out.Warning != "" && !wantsJSON(cmd) {
				fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s; catching up anyway, as you started it\n", out.Warning)
			}
			return emit(cmd, out, catchUpText(out))
		}),
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "list the gaps it would take, in order, without running them")
	cmd.Flags().BoolVar(&here, "here", false, "run the catch-up in this process (what the background process runs)")
	_ = cmd.Flags().MarkHidden("here")
	jsonFlag(cmd.Flags(), CatchUpOutput{})
	return forwarded(cmd)
}

func catchUpText(out CatchUpOutput) string {
	var b strings.Builder
	if out.DryRun {
		fmt.Fprintf(&b, "Would catch up %d gap(s) of %s, oldest first:\n", len(out.Gaps), out.Routine)
	} else {
		fmt.Fprintf(&b, "Catching up %d gap(s) of %s in the background", len(out.Gaps), out.Routine)
		if out.Log != "" {
			fmt.Fprintf(&b, " (log: %s)", out.Log)
		}
		b.WriteString(":\n")
	}
	for _, g := range out.Gaps {
		fmt.Fprintf(&b, "  %s  %s  %s\n", g.At.Local().Format("Mon 2 Jan 15:04"), g.Outcome, g.Occurrence)
	}
	fmt.Fprintf(&b, "%d more left after them.", out.Left)
	return b.String()
}

// gapList is x's gaps for its detail, none when its runs supersede.
func gapList(cmd *cobra.Command, a *engine.App, x engine.Runnable) []runstatus.Gap {
	gaps, err := a.Gaps(x, time.Now())
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s: gaps: %v\n", x.Name(), err)
	}
	return gaps
}

// printGaps lists gaps for show.
func printGaps(out io.Writer, gaps []runstatus.Gap) {
	if len(gaps) == 0 {
		return
	}
	fmt.Fprintf(out, "  gaps      %s\n", runstatus.GapCount(len(gaps)))
	for _, g := range gaps {
		fmt.Fprintf(out, "    %s  %s  %s (%s)\n", g.Occurrence, g.Outcome, g.Reason, g.Run)
	}
}
