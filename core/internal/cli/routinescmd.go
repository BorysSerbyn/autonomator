package cli

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/schedule"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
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
			kinds, err := listedKinds(kind)
			if err != nil {
				return err
			}
			rows, err := scoped(cmd, a, scope, "routines", func() ([]RoutineInfo, error) {
				all, broken, err := a.All(kinds...)
				if err != nil {
					return nil, err
				}
				warnBroken(cmd, broken)
				status, err := a.RunStatus()
				if err != nil {
					fmt.Fprintf(cmd.ErrOrStderr(), "warning: can't read run status: %v\n", err)
				}
				now := time.Now()
				b, err := a.Backend()
				if err != nil {
					return nil, err
				}
				rows := make([]RoutineInfo, 0, len(all))
				for _, x := range all {
					rows = append(rows, routineInfo(cmd, a, b, status, x, now))
				}
				return rows, nil
			})
			if err != nil {
				return err
			}
			rows = slices.DeleteFunc(rows, func(r RoutineInfo) bool {
				return r.Remote != "" && !slices.ContainsFunc(kinds, func(k engine.Kind) bool { return k.Written() == r.Kind })
			})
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
	jsonFlag(list.Flags(), []RoutineInfo{})
	scope.flags(list)
	cmd.AddCommand(list, newRoutinesShowCmd(), newRoutinesCreateCmd(), newRoutinesUpdateCmd(), newRoutinesDeleteCmd(), newRoutinesCheckCmd(), newRoutinesTrustCmd(), newPauseCmd(routineGroup, false), newPauseCmd(routineGroup, true),
		newLogsCmd(routineGroup), newReportCmd(routineGroup), newCatchUpCmd(routineGroup), newBackfillCmd(), newDismissCmd(routineGroup))
	return cmd
}

func listedKinds(kind string) ([]engine.Kind, error) {
	if kind == "" || kind == "all" {
		return engine.Kinds, nil
	}
	k, err := engine.ParseKind(kind)
	if err != nil {
		return nil, fmt.Errorf("--kind %q: llm or program", kind)
	}
	return []engine.Kind{k}, nil
}

func routineInfo(cmd *cobra.Command, a *engine.App, b llm.Backend, status *runstatus.Status, x *engine.Hook, now time.Time) RoutineInfo {
	f := viewOf(cmd, a, status, x)
	c := f.Readiness.Config
	if f.Readiness.ConfigErr == nil && f.Readiness.TrustErr != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s: %v\n", x.Name(), f.Readiness.TrustErr)
	}
	row := RoutineInfo{
		Name: x.Name(), Kind: x.Kind().Written(), Path: x.Path(), Description: x.Description(),
		Servers: []string{}, Tools: []string{}, BuiltinTools: []string{},
		Enabled: c.Enabled, Schedule: string(c.Schedule), Timeout: settings.DurationText(c.Timeout), Folder: c.WorkFolder,
		Permissions: f.Permissions, Apps: f.Apps, Trusted: f.Trusted, Untrusted: f.Untrusted, TurnOn: f.TurnOn, Program: f.Program,
		LastRun: f.Entry.LastRun, Health: f.Entry.Health, Summary: f.Entry.Summary, Running: f.Entry.Running,
	}
	row.EachRun, row.CatchUpWindow = eachRunOf(c)
	if c.Schedule != "" {
		row.Staleness = settings.DurationText(c.Staleness)
		row.ScheduleText = schedule.Text(string(c.Schedule))
	}
	row.Next = c.Next(x.Name(), now)
	if c.StandsAlone {
		row.Gaps, row.CatchingUp = f.Entry.Gaps, f.Entry.CatchingUp
	}
	if r := x.Prompt(); r != nil {
		llmInfo(cmd, a, b, *r, &row)
	}
	row.Actions = origin{}.actions(row.rowState())
	return row
}

func llmInfo(cmd *cobra.Command, a *engine.App, b llm.Backend, r routines.Routine, row *RoutineInfo) {
	row.Servers, row.Tools, row.Model = r.Servers, r.Tools, r.Model
	row.Session = "discard"
	if row.Servers == nil {
		row.Servers = []string{}
	}
	if row.Tools == nil {
		row.Tools = []string{}
	}
	c, err := a.LLMConfig(r)
	if err == nil {
		row.Effort, row.Folder = c.Effort, c.Folder
		if c.SaveSession {
			row.Session = "save"
		}
		if c.BuiltinTools != nil {
			row.BuiltinTools = c.BuiltinTools
		}
	}
	if row.AgentModel, err = b.AgentModel(r.Model); err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s: %v\n", r.Name, err)
	}
	if row.Effort != "default" {
		row.AgentEffort = row.Effort
	}
}

func warnBroken(cmd *cobra.Command, broken []engine.Broken) {
	for _, b := range broken {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: skipping %v\n", b)
	}
}
