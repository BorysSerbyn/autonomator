package cli

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/store"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/spf13/cobra"
)

func newAutomationsCmds() []*cobra.Command {
	out := []*cobra.Command{newAutomationsCmd(edge.Tree, autos)}
	for _, former := range formerTrees {
		cmd := newAutomationsCmd(former, group{section: former})
		cmd.Hidden = true
		out = append(out, cmd)
	}
	return out
}

func newAutomationsCmd(use string, g group) *cobra.Command {
	cmd := &cobra.Command{
		Use:   use,
		Short: edge.Titles + " installed on this device: each an LLM prompt (a .prompt file) or a program (an executable), run on a schedule, by hand, or when a stream prints an event",
		Long: "An " + edge.Noun + " runs on its schedule (a " + edge.ClockNoun + "), when a stream prints an event it listens for (a " + edge.EventNoun + ", `on`), or when started; " +
			"its action is a prompt (an LLM " + edge.Noun + ") or a program. Its file says which. How to write one: `" + product.Command + " guide " + edge.Tree + "`.",
	}
	cmd.AddCommand(newRunnablesListCmd(g), newClockShowCmd(g), newClockCreateCmd(g), newClockUpdateCmd(g),
		newClockDeleteCmd(g), newClockCheckCmd(), newTrustCmd(g), newPauseCmd(g, false), newPauseCmd(g, true), newFireCmd(), newLogsCmd(),
		newReportCmd(), newCatchUpCmd(g), newBackfillCmd(), newDismissCmd(g))
	return cmd
}

func newRunnablesListCmd(g group) *cobra.Command {
	var scope listScope
	var kind string
	list := &cobra.Command{
		Use:         "list",
		Annotations: readOnly(),
		Short:       "List " + edge.Tree + " with what sets each off, its enabled state and last run (--kind llm or program: only that kind)",
		Args:        cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			called, err := calledOf(kind)
			if err != nil {
				return err
			}
			rows, err := scoped(cmd, a, scope, g.name(), func() ([]views.HookView, error) {
				all, broken, err := g.all(a)
				if err != nil {
					return nil, err
				}
				warnBroken(cmd, broken)
				status, err := a.RunStatus()
				if err != nil {
					fmt.Fprintf(cmd.ErrOrStderr(), "warning: can't read run status: %v\n", err)
				}
				rows := make([]views.HookView, 0, len(all))
				for _, x := range all {
					rows = append(rows, hookView(cmd, a, status, x))
				}
				return rows, nil
			})
			if err != nil {
				return err
			}
			rows = slices.DeleteFunc(rows, func(r views.HookView) bool { return called != "" && r.Called != called || !g.shows(r.Section) })
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), rows)
			}
			out := cmd.OutOrStdout()
			if len(rows) == 0 {
				fmt.Fprintf(out, "No "+edge.Tree+". Add one: %s "+edge.Tree+" create <name> --from <file> (an LLM prompt, <name>.prompt, or a program's %s)\n", product.Command, store.ProgramFile)
				return nil
			}
			table := [][]string{{"NAME", "KIND", "ENABLED", "SCHEDULE", "NEXT", "LAST RUN"}}
			for _, r := range rows {
				sched, next := cmp.Or(r.Schedule, onCell(r.On), "(manual)"), "-"
				if r.NextRunAt != nil {
					next = r.NextRunAt.Format("Mon Jan 2 15:04")
				}
				table = append(table, []string{rowName(r.Name, r.RemoteState), kindCell(r.Called), fmt.Sprint(r.Enabled), sched, next, lastRunCell(r.LastRun)})
			}
			_ = writeTable(out, table)
			fmt.Fprintf(out, "\nFolder: %s\n", a.Layout.Automations())
			return nil
		}),
	}
	list.Flags().StringVar(&kind, "kind", "", "only this kind: llm or program (default: both)")
	jsonFlag(list.Flags(), []views.HookView{})
	scope.flags(list)
	return served(list, true)
}

func onCell(on *hooks.On) string {
	if on == nil {
		return ""
	}
	return on.When()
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
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: skipping %v\n", views.Worded(b))
	}
}
