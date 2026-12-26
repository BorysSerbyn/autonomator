package cli

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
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
	cmd.AddCommand(newRunnablesListCmd(g), newClockShowCmd(g), newClockCreateCmd(), newClockUpdateCmd(g),
		newClockDeleteCmd(g), newClockCheckCmd(), newTrustCmd(g), newPauseCmd(g, false), newPauseCmd(g, true), newFireCmd(), newLogsCmd(),
		newReportCmd(), newCatchUpCmd(g), newBackfillCmd(), newDismissCmd(g))
	return cmd
}

func newRunnablesListCmd(g group) *cobra.Command {
	var scope listScope
	var kind string
	var watch bool
	list := &cobra.Command{
		Use:         "list",
		Annotations: readOnly(),
		Short:       "List " + edge.Tree + " with what sets each off, its enabled state and last run",
		Args:        cobra.NoArgs,
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, _ []string) error {
			called, err := calledOf(kind)
			if err != nil {
				return err
			}
			listed := func() ([]views.HookView, error) {
				rows, err := scoped(cmd, client, scope, g.name(), func() ([]views.HookView, error) {
					all, err := client.ListHooks()
					if !watch {
						warnBroken(cmd, all.Broken)
					}
					return hookViews(all.Rows), err
				})
				rows = slices.DeleteFunc(rows, func(r views.HookView) bool { return called != "" && r.Called != called || !g.shows(r.Section) })
				slices.SortStableFunc(rows, func(a, b views.HookView) int { return runstatus.ByWhatMatters(a.Entry, b.Entry) })
				return rows, err
			}
			if watch {
				return watchRows(cmd.Context(), client, listed, cmd.OutOrStdout())
			}
			rows, err := listed()
			if err != nil {
				return err
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), rows)
			}
			for _, r := range rows {
				warnOf(cmd, r)
			}
			out := cmd.OutOrStdout()
			if len(rows) == 0 {
				fmt.Fprintf(out, "No "+edge.Tree+". Add one: %s "+edge.Tree+" create <name> --from <file> (an LLM prompt, <name>.prompt, or a program's %s)\n", product.Command, automations.ProgramFile)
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
			l, err := layoutOf(cmd)
			if err != nil {
				return err
			}
			fmt.Fprintf(out, "\nFolder: %s\n", l.Automations())
			return nil
		}),
	}
	list.Flags().StringVar(&kind, "kind", "", "only this kind: llm or program (default: both)")
	list.Flags().BoolVar(&watch, "watch", false, "print it again, as one JSON line, each time it changes (until stopped)")
	hideFromTools(list, "watch")
	jsonFlag(list.Flags(), []views.HookView{})
	scope.flags(list)
	return mcpTool(list)
}

func onCell(on *automations.On) string {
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

func warnOf(cmd *cobra.Command, r views.HookView) {
	for _, w := range r.Warnings {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s: %s\n", r.Name, w)
	}
}

func warnBroken(cmd *cobra.Command, broken []installation.Broken) {
	for _, b := range broken {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: skipping %v\n", views.Worded(b))
	}
}

const betweenListings = time.Second

func watchRows[T any](ctx context.Context, client *engine.Client, listed func() ([]T, error), w io.Writer) error {
	judged := make(chan struct{}, 1)
	go client.WatchJudgements(ctx, func() {
		select {
		case judged <- struct{}{}:
		default:
		}
	})
	var last []byte
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-judged:
		}
		rows, err := listed()
		if err != nil {
			rows = []T{}
		}
		b, err := json.Marshal(rows)
		if err != nil {
			return err
		}
		if !bytes.Equal(b, last) {
			if _, err := w.Write(append(b, '\n')); err != nil {
				return err
			}
			last = b
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(betweenListings):
		}
	}
}
