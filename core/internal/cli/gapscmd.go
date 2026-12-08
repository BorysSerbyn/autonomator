package cli

import (
	"fmt"
	"io"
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
