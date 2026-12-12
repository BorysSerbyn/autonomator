package cli

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

func newRoutinesCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "routines", Short: "Routines installed on this device: each an LLM prompt (a .prompt file) or a program (an executable)"}
	var kind string
	var scope listScope
	list := &cobra.Command{
		Use:         "list",
		Annotations: readOnly(),
		Short:       "List routines of both kinds with their schedule and enabled state (--kind llm or program: only that kind)",
		Args:        cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			listed, err := listedKind(kind)
			if err != nil {
				return err
			}
			rows, err := scoped(cmd, a, scope, "routines", func() ([]engine.HookView, error) {
				all, broken, err := a.All()
				if err != nil {
					return nil, err
				}
				warnBroken(cmd, broken)
				status, err := a.RunStatus()
				if err != nil {
					fmt.Fprintf(cmd.ErrOrStderr(), "warning: can't read run status: %v\n", err)
				}
				rows := make([]engine.HookView, 0, len(all))
				for _, x := range all {
					rows = append(rows, hookView(cmd, a, status, x))
				}
				return rows, nil
			})
			if err != nil {
				return err
			}
			rows = slices.DeleteFunc(rows, func(r engine.HookView) bool { return !listed(r.Kind) })
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), rows)
			}
			out := cmd.OutOrStdout()
			dir := a.Layout.Routines()
			if len(rows) == 0 {
				fmt.Fprintf(out, "No routines. Add one: %s routines create <name> --from <file> (an LLM prompt, <name>.prompt, or a program's program.yaml)\n", product.Command)
				return nil
			}
			table := [][]string{{"NAME", "KIND", "ENABLED", "SCHEDULE", "NEXT", "LAST RUN"}}
			for _, r := range rows {
				sched, next := cmp.Or(r.Schedule, "(manual)"), "-"
				if r.Next != nil {
					next = r.Next.Format("Mon Jan 2 15:04")
				}
				table = append(table, []string{rowName(r.Name, r.RemoteState), kindCell(r.Kind), fmt.Sprint(r.Enabled), sched, next, lastRunCell(r.LastRun)})
			}
			_ = writeTable(out, table)
			fmt.Fprintf(out, "\nFolder: %s\n", dir)
			return nil
		}),
	}
	list.Flags().StringVar(&kind, "kind", "", "only this kind: llm or program (default: both)")
	jsonFlag(list.Flags(), []engine.HookView{})
	scope.flags(list)
	cmd.AddCommand(list, newRoutinesShowCmd(), newRoutinesCreateCmd(), newRoutinesUpdateCmd(), newRoutinesDeleteCmd(), newRoutinesCheckCmd(), newRoutinesTrustCmd(), newPauseCmd(routineGroup, false), newPauseCmd(routineGroup, true),
		newLogsCmd(routineGroup), newReportCmd(routineGroup), newCatchUpCmd(routineGroup), newBackfillCmd(), newDismissCmd(routineGroup))
	return cmd
}

var kindWords = map[string]string{"llm": "", "program": "program"}

func listedKind(kind string) (func(shown string) bool, error) {
	if kind == "" || kind == "all" {
		return func(string) bool { return true }, nil
	}
	word, ok := kindWords[kind]
	if !ok {
		return nil, fmt.Errorf("--kind %q: llm or program", kind)
	}
	return func(shown string) bool { return shown == word }, nil
}

func warnBroken(cmd *cobra.Command, broken []engine.Broken) {
	for _, b := range broken {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: skipping %v\n", b)
	}
}
