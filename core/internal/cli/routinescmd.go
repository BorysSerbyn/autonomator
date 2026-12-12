package cli

import (
	"cmp"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

func newRoutinesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "routines",
		Short: "Routines: each an LLM prompt or a program, run on a schedule, by hand, or on a stream's events",
		Long: "Everything that runs, by name, each a folder in the routines folder: a prompt (routine.prompt) or a " +
			"program (routine.yaml beside its executable), set off by its schedule, by hand, or when a stream prints an " +
			"event (`" + product.Command + " streams`). The same commands list, show, trust, pause, resume and delete any; " +
			"`" + product.Command + " run` runs one now (one on events with a sample event). How to write one: `" +
			product.Command + " guide routines`.",
	}
	var scope listScope
	list := &cobra.Command{
		Use:         "list",
		Annotations: readOnly(),
		Short:       "List routines with what sets them off and their enabled state",
		Args:        cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			rows, err := scoped(cmd, a, scope, "routines", func() ([]engine.RoutineView, error) {
				all, broken, err := a.Runnables()
				if err != nil {
					return nil, err
				}
				warnBroken(cmd, broken)
				status, err := a.RunStatus()
				if err != nil {
					fmt.Fprintf(cmd.ErrOrStderr(), "warning: can't read run status: %v\n", err)
				}
				rows := make([]engine.RoutineView, 0, len(all))
				for _, x := range all {
					rows = append(rows, routineView(cmd, a, status, x))
				}
				return rows, nil
			})
			if err != nil {
				return err
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), rows)
			}
			out := cmd.OutOrStdout()
			if len(rows) == 0 {
				fmt.Fprintf(out, "No routines. Add one: %s routines create <name> --from <file>.prompt (a prompt), or %s routines add <name> --from <folder>/routine.yaml (a program)\n", product.Command, product.Command)
				return nil
			}
			table := [][]string{{"NAME", "ACTION", "ENABLED", "RUNS", "NEXT", "LAST RUN"}}
			for _, r := range rows {
				next := "-"
				if r.NextRunAt != nil {
					next = r.NextRunAt.Format("Mon Jan 2 15:04")
				}
				table = append(table, []string{rowName(r.Name, r.RemoteState), r.Called, fmt.Sprint(r.Enabled), runsWhen(r), next, lastRunCell(r.LastRun)})
			}
			_ = writeTable(out, table)
			fmt.Fprintf(out, "\nFolder: %s\n", a.Layout.Routines())
			return nil
		}),
	}
	jsonFlag(list.Flags(), []engine.RoutineView{})
	scope.flags(list)
	cmd.AddCommand(served(list, true), newRoutinesShowCmd(), newRoutinesCreateCmd(), newRoutinesAddCmd(), newRoutinesUpdateCmd(), newRoutinesDeleteCmd(),
		newRoutinesCheckCmd(), newTrustCmd(), newPauseCmd(false), newPauseCmd(true), newLogsCmd(), newReportCmd(),
		newCatchUpCmd(), newBackfillCmd(), newDismissCmd())
	return cmd
}

func runsWhen(r engine.RoutineView) string {
	if r.On != nil {
		return r.On.When()
	}
	return cmp.Or(r.Schedule, "(manual)")
}

func warnBroken(cmd *cobra.Command, broken []engine.Broken) {
	for _, b := range broken {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: skipping %v\n", b)
	}
}
