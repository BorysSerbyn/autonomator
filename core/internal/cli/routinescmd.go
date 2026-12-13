package cli

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/vocabulary"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

func newClockCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   vocabulary.ClockNouns,
		Short: vocabulary.ClockTitles + " installed on this device: each an LLM prompt (a .prompt file) or a program (an executable), run on a schedule or by hand",
		Long: "A " + vocabulary.ClockNoun + " runs on its schedule, or when started: its action is a prompt (an LLM " + vocabulary.ClockNoun + ") or a program. " +
			"Ones that act on a stream's events are " + vocabulary.EventNouns + " (`" + product.Command + " " + vocabulary.EventNouns + "`). How to write one: `" +
			product.Command + " guide " + vocabulary.ClockNouns + "`.",
	}
	g := clockGroup
	cmd.AddCommand(newRunnablesListCmd(g), newClockShowCmd(g), newClockCreateCmd(g), newClockAddCmd(g), newClockUpdateCmd(g),
		newClockDeleteCmd(g), newClockCheckCmd(), newTrustCmd(g), newPauseCmd(g, false), newPauseCmd(g, true), newLogsCmd(g),
		newReportCmd(g), newCatchUpCmd(g), newBackfillCmd(), newDismissCmd(g))
	return cmd
}

func newHooksCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   vocabulary.EventNouns,
		Short: vocabulary.EventTitles + ": prompts or programs run when a stream prints an event, instead of on a schedule",
		Long: "A " + vocabulary.EventNoun + " acts on a stream's events (`" + product.Command + " streams`): its action is a prompt (an LLM " + vocabulary.EventNoun + ") or a " +
			"program. " + vocabulary.EventTitles + " aren't " + vocabulary.ClockNouns + ": they have no schedule and never show among them. How to write one: `" +
			product.Command + " guide " + vocabulary.EventNouns + "`.",
	}
	g := hookGroup
	cmd.AddCommand(newRunnablesListCmd(g), newClockShowCmd(g), newClockCreateCmd(g), newClockAddCmd(g), newClockUpdateCmd(g),
		newClockDeleteCmd(g), newTrustCmd(g), newPauseCmd(g, false), newPauseCmd(g, true), newHooksFireCmd(), newLogsCmd(g),
		newReportCmd(g), newCatchUpCmd(g), newDismissCmd(g))
	return cmd
}

func newRunnablesListCmd(g group) *cobra.Command {
	var scope listScope
	var kind string
	short := "List " + vocabulary.ClockNouns + " of both kinds with their schedule and enabled state (--kind llm or program: only that kind)"
	if g.hook() {
		short = "List " + vocabulary.EventNouns + ": what each acts on, whether it's on, and its last run"
	}
	list := &cobra.Command{
		Use:         "list",
		Annotations: readOnly(),
		Short:       short,
		Args:        cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			called, err := calledOf(kind)
			if err != nil {
				return err
			}
			rows, err := scoped(cmd, a, scope, g.name(), func() ([]engine.HookView, error) {
				all, broken, err := g.all(a)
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
			rows = slices.DeleteFunc(rows, func(r engine.HookView) bool { return called != "" && r.Called != called })
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), rows)
			}
			out := cmd.OutOrStdout()
			if g.hook() {
				if len(rows) == 0 {
					fmt.Fprintf(out, "No "+vocabulary.EventNouns+". Add one with `%s "+vocabulary.EventNouns+" add <name> --from <file>` (`%s guide "+vocabulary.EventNouns+"`).\n", product.Command, product.Command)
					return nil
				}
				table := [][]string{{"NAME", "KIND", "ENABLED", "RUNS", "LAST RUN"}}
				for _, r := range rows {
					table = append(table, []string{rowName(r.Name, r.RemoteState), kindCell(r.Called), fmt.Sprint(r.Enabled), r.When, lastRunCell(r.LastRun)})
				}
				return writeTable(out, table)
			}
			if len(rows) == 0 {
				fmt.Fprintf(out, "No "+vocabulary.ClockNouns+". Add one: %s "+vocabulary.ClockNouns+" create <name> --from <file> (an LLM prompt, <name>.prompt), or %s "+vocabulary.ClockNouns+" add <name> --from <folder>/"+vocabulary.ClockNoun+".yaml (a program)\n", product.Command, product.Command)
				return nil
			}
			table := [][]string{{"NAME", "KIND", "ENABLED", "SCHEDULE", "NEXT", "LAST RUN"}}
			for _, r := range rows {
				sched, next := cmp.Or(r.Schedule, "(manual)"), "-"
				if r.NextRunAt != nil {
					next = r.NextRunAt.Format("Mon Jan 2 15:04")
				}
				table = append(table, []string{rowName(r.Name, r.RemoteState), kindCell(r.Called), fmt.Sprint(r.Enabled), sched, next, lastRunCell(r.LastRun)})
			}
			_ = writeTable(out, table)
			fmt.Fprintf(out, "\nFolder: %s\n", a.Layout.Clocked())
			return nil
		}),
	}
	if !g.hook() {
		list.Flags().StringVar(&kind, "kind", "", "only this kind: llm or program (default: both)")
	}
	jsonFlag(list.Flags(), []engine.HookView{})
	scope.flags(list)
	return served(list, true)
}

func calledOf(kind string) (string, error) {
	switch kind {
	case "", "all":
		return "", nil
	case "llm":
		return "prompt", nil
	case "program":
		return "program", nil
	}
	return "", fmt.Errorf("--kind %q: llm or program", kind)
}

func kindCell(called string) string {
	if called == "prompt" {
		return "llm"
	}
	return called
}

func warnBroken(cmd *cobra.Command, broken []engine.Broken) {
	for _, b := range broken {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: skipping %v\n", b)
	}
}
