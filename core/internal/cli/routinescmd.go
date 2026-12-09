package cli

import (
	"fmt"
	"slices"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/schedule"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/signin"
)

type RoutineInfo struct {
	Name          string                  `json:"name"`
	Remote        string                  `json:"remote,omitempty"`
	RemoteState   runstatus.RemoteState   `json:"remoteState,omitempty" jsonschema:"enum=connected,enum=unreachable,enum=incompatible"`
	Kind          string                  `json:"kind,omitempty" jsonschema:"enum=llm,enum=program" desc:"Kind is program for a program; absent for an LLM routine (llm)."`
	Path          string                  `json:"path" desc:"Path is its file: an LLM routine's .prompt file, a program's\ndescription file (in the app's copy)."`
	Description   string                  `json:"description,omitempty" desc:"Description is what its file says it does."`
	Servers       []string                `json:"servers"`
	Tools         []string                `json:"tools"`
	Model         string                  `json:"model,omitempty" desc:"Model is the routine's model as written in its file (empty: the backend's default)."`
	Enabled       bool                    `json:"enabled"`
	Schedule      string                  `json:"schedule,omitempty" desc:"Schedule is the cron schedule; absent for routines run only by hand."`
	ScheduleText  string                  `json:"scheduleText,omitempty" desc:"ScheduleText is the schedule in plain words (\"At 09:20, Monday through Friday\")."`
	Staleness     string                  `json:"staleness,omitempty"`
	Timeout       string                  `json:"timeout"`
	EachRun       string                  `json:"eachRun,omitempty" jsonschema:"enum=supersedes-previous,enum=stands-alone" desc:"EachRun is how its runs relate: supersedes-previous (a run that works\nmakes earlier failures irrelevant) or stands-alone (each run's result\nis its own: one that didn't succeed is a gap); absent from an older core."`
	CatchUpWindow string                  `json:"catchUpWindow,omitempty" desc:"CatchUpWindow is how far back an occurrence can be a gap (stands-alone only)."`
	Gaps          int                     `json:"gaps,omitempty" desc:"Gaps is how many gaps it has (stands-alone only), as run status has them."`
	CatchingUp    *runstatus.CatchingUp   `json:"catchingUp,omitempty" desc:"CatchingUp is its catch-up while one runs, as run status has it."`
	Effort        string                  `json:"effort" desc:"Effort is the routine's effort setting (\"default\" leaves it to the\nbackend); empty for a program."`
	Folder        string                  `json:"folder,omitempty" desc:"Folder is where its runs work (absent: a temporary folder; a\nprogram's data folder); frontends can filter routines by it."`
	Session       string                  `json:"session" desc:"Session is \"save\" when runs keep their agent CLI session, else\n\"discard\"; empty for a program."`
	BuiltinTools  []string                `json:"builtinTools" desc:"BuiltinTools are the agent CLI built-in tools its runs may use."`
	Trusted       bool                    `json:"trusted" desc:"Trusted is whether it may run for real (what it can reach is what I\ntrusted); Untrusted says why not."`
	Untrusted     string                  `json:"untrusted,omitempty"`
	TurnOn        bool                    "json:\"turnOn,omitempty\" desc:\"TurnOn is true while turning it on (`routines trust <name> --yes\\n--resume`) has something to do: it isn't trusted, or it's paused with\\na schedule. Frontends offer Turn On… while it is.\""
	AgentModel    string                  `json:"agentModel,omitempty" desc:"AgentModel and AgentEffort are the model and effort as the configured\nbackend's agent CLI takes them (claude --model/--effort; codex --model and\nmodel_reasoning_effort), worked out by the core so frontends never\ntranslate; empty means the CLI's default."`
	AgentEffort   string                  `json:"agentEffort,omitempty"`
	Next          *time.Time              `json:"next,omitempty" desc:"Next is the next scheduled run (absent when disabled or manual-only)."`
	LastRun       *runstatus.Run          `json:"lastRun,omitempty" desc:"LastRun is the latest outcome from run status."`
	Health        runstatus.Health        `json:"health,omitempty" jsonschema:"enum=ok,enum=error,enum=attention,enum=none" desc:"Health and Summary are its own verdict and its state in a few words,\nas run status has them (a remote's, as its last status had them)."`
	Summary       string                  `json:"summary,omitempty"`
	Running       bool                    `json:"running,omitempty" desc:"Running is true while a run of it is going, as run status has it\n(never on a remote that isn't connected)."`
	Actions       []string                "json:\"actions,omitempty\" jsonschema:\"enum=run,enum=dry-run,enum=stop,enum=turn-on,enum=pause,enum=resume,enum=logs,enum=report,enum=fire,enum=fire-dry-run,enum=sign-in,enum=catch-up,enum=dismiss,enum=edit,enum=delete\" desc:\"Actions are what this core takes on it now (sign-in: `auth login <name> --kind program`).\""
	Program       *ProgramInfo            `json:"program,omitempty" desc:"Program is a program's own: what runs and with what."`
	Permissions   []engine.PermissionNeed `json:"permissions,omitempty" desc:"Permissions are what the OS must allow it before it can work: its plugins' for an\nLLM routine, its own for a program (what declares each, and what the scheduler last found); absent when none."`
}

type ProgramInfo struct {
	Executable string          `json:"executable" desc:"Executable is the app's copy, the one that runs."`
	Checksum   string          `json:"checksum,omitempty" desc:"Checksum is the executable's SHA-256 (trust is keyed to it)."`
	Args       []string        `json:"args"`
	Writes     bool            `json:"writes" desc:"Writes is whether it can change anything: a dry run passes it\n--dry-run; one that doesn't write runs as it is."`
	Secrets    []ProgramSecret `json:"secrets"`
}

type ProgramSecret struct {
	Name   string `json:"name"`
	Env    string `json:"env" desc:"Env is the environment variable it's passed as."`
	Stored bool   `json:"stored"`
}

func (r RoutineInfo) rowState() rowState {
	return rowState{routineRow, r.Enabled, r.Trusted, r.TurnOn, r.Program != nil && len(r.Program.Secrets) > 0, r.Gaps > 0, r.CatchingUp != nil}
}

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
				status, err := runstatus.Load(a.Layout.RunStatus())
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
			tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "NAME\tKIND\tENABLED\tSCHEDULE\tNEXT\tLAST RUN")
			for _, r := range rows {
				sched, next, last := r.Schedule, "-", "-"
				if sched == "" {
					sched = "(manual)"
				}
				if r.Next != nil {
					next = r.Next.Format("Mon Jan 2 15:04")
				}
				if l := r.LastRun; l != nil {
					last = fmt.Sprintf("%s %s", l.Outcome, l.StartedAt.Local().Format("Mon Jan 2 15:04"))
				}
				k := r.Kind
				if k == "" {
					k = string(engine.KindLLM)
				}
				fmt.Fprintf(tw, "%s\t%s\t%v\t%s\t%s\t%s\n", rowName(r.Name, r.RemoteState), k, r.Enabled, sched, next, last)
			}
			_ = tw.Flush()
			fmt.Fprintf(out, "\nFolder: %s\n", dir)
			return nil
		}),
	}
	list.Flags().StringVar(&kind, "kind", "", "only this kind: llm or program (default: both)")
	jsonFlag(list.Flags(), []RoutineInfo{})
	scope.flags(list)
	cmd.AddCommand(list, newRoutinesShowCmd(), newRoutinesCreateCmd(), newRoutinesUpdateCmd(), newRoutinesDeleteCmd(), newRoutinesCheckCmd(), newRoutinesTrustCmd(), newRoutinesPauseCmd(false), newRoutinesPauseCmd(true),
		newLogsCmd(false), newReportCmd(false), newCatchUpCmd(false), newBackfillCmd(), newDismissCmd(false))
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
	rd := a.Assess(x)
	c := rd.Config
	if rd.ConfigErr != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s: %v\n", x.Name(), rd.ConfigErr)
	}
	row := RoutineInfo{
		Name: x.Name(), Kind: x.Kind().Written(), Path: x.Path(), Description: x.Description(),
		Servers: []string{}, Tools: []string{}, BuiltinTools: []string{},
		Enabled: c.Enabled, Schedule: c.Schedule, Timeout: settings.DurationText(c.Timeout), Folder: c.WorkFolder,
		Permissions: a.Permissions(x),
	}
	row.EachRun, row.CatchUpWindow = eachRunOf(c)
	if rd.ConfigErr == nil {
		if rd.TrustErr != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s: %v\n", x.Name(), rd.TrustErr)
		} else {
			row.Trusted, row.Untrusted = rd.Untrusted == "", rd.Untrusted
		}
	}
	if c.Schedule != "" {
		row.Staleness = settings.DurationText(c.Staleness)
		row.ScheduleText = schedule.Text(c.Schedule)
	}
	if c.Enabled {
		if n, err := occurrence.Next(c.Schedule, now); err == nil {
			row.Next = &n.At
		}
	}
	row.TurnOn = a.NeedsTurnOn(x)
	e := status.Entry(x.Name())
	row.LastRun, row.Health, row.Summary, row.Running = e.LastRun, e.Health, e.Summary, e.Running
	if c.StandsAlone {
		row.Gaps, row.CatchingUp = e.Gaps, e.CatchingUp
	}
	if r := x.Prompt(); r != nil {
		llmInfo(cmd, a, b, *r, &row)
	}
	if p := x.Program(); p != nil {
		row.Program = programInfo(a, *p)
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
	c, err := a.RoutineConfig(r)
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

func programInfo(a *engine.App, p programs.Program) *ProgramInfo {
	info := &ProgramInfo{Executable: p.Executable, Args: p.Args, Writes: p.Writes, Secrets: []ProgramSecret{}}
	if info.Args == nil {
		info.Args = []string{}
	}
	info.Checksum, _ = programs.Checksum(p.Executable)
	for _, s := range p.Secrets {
		_, stored, _ := signin.Stored(a.Plugins.Secrets, signin.Secret{Key: engine.SecretKey(p.Kind, p.Name, s.Name)})
		info.Secrets = append(info.Secrets, ProgramSecret{Name: s.Name, Env: s.Env, Stored: stored})
	}
	return info
}

func warnBroken(cmd *cobra.Command, broken []engine.Broken) {
	for _, b := range broken {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: skipping %v\n", b)
	}
}

func eachRunOf(c engine.RunConfig) (eachRun, window string) {
	if !c.StandsAlone {
		return settings.EachRunSupersedes, ""
	}
	return settings.EachRunStandsAlone, settings.DurationText(c.CatchUpWindow)
}

func eachRunText(eachRun, window string) string {
	if eachRun == settings.EachRunStandsAlone {
		return "stands on its own (gaps within " + window + ")"
	}
	return "replaces the last"
}
