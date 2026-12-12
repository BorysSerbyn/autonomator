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
	cmd := &cobra.Command{
		Use:     "routines",
		Aliases: []string{"hooks"},
		Short:   "Routines and hooks: each an LLM prompt (a .prompt file) or a program (an executable), run on a schedule or on a stream's events",
		Long: "Everything that runs, by name: a routine runs on its schedule (or by hand), a hook when a stream prints an event " +
			"(`" + product.Command + " streams`). Each is a prompt or a program, and the same commands list, show, trust, pause, " +
			"resume, export and delete either; those for one trigger (`run` and `start` for a schedule, `fire` for events) say so " +
			"when given the other. How to write one: `" + product.Command + " guide routines`, `" + product.Command + " guide hooks`.",
	}
	var kind string
	var scope listScope
	list := &cobra.Command{
		Use:         "list",
		Annotations: readOnly(),
		Short:       "List routines and hooks with what sets them off and their enabled state (--kind llm or program: only that kind)",
		Args:        cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			listed, err := listedKind(kind)
			if err != nil {
				return err
			}
			rows, err := scoped(cmd, a, scope, "routines", func() ([]engine.HookView, error) {
				all, broken, err := a.Runnables()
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
			if len(rows) == 0 {
				fmt.Fprintf(out, "No routines or hooks. Add a routine: %s routines create <name> --from <file> (an LLM prompt, <name>.prompt, or a program's program.yaml)\n", product.Command)
				return nil
			}
			table := [][]string{{"NAME", "KIND", "ENABLED", "RUNS", "NEXT", "LAST RUN"}}
			for _, r := range rows {
				next := "-"
				if r.Next != nil {
					next = r.Next.Format("Mon Jan 2 15:04")
				}
				table = append(table, []string{rowName(r.Name, r.RemoteState), kindCell(r.Kind), fmt.Sprint(r.Enabled), runsWhen(r), next, lastRunCell(r.LastRun)})
			}
			_ = writeTable(out, table)
			fmt.Fprintf(out, "\nFolders: %s, %s\n", a.Layout.Routines(), a.Layout.Hooks())
			return nil
		}),
	}
	list.Flags().StringVar(&kind, "kind", "", "only this kind: llm or program (default: both)")
	jsonFlag(list.Flags(), []engine.HookView{})
	scope.flags(list)
	cmd.AddCommand(list, newRoutinesShowCmd(), newRoutinesCreateCmd(), newHooksAddCmd(), newRoutinesUpdateCmd(), newRoutinesDeleteCmd(),
		newRoutinesCheckCmd(), newTrustCmd(), newPauseCmd(false), newPauseCmd(true), newFireCmd(), newLogsCmd(), newReportCmd(),
		newCatchUpCmd(), newBackfillCmd(), newDismissCmd())
	return cmd
}

func runsWhen(r engine.HookView) string {
	if r.On != nil {
		return r.On.When()
	}
	return cmp.Or(r.Schedule, "(manual)")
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
