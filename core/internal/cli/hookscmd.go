package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/former"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type HookInfo struct {
	Name          string                  `json:"name"`
	Remote        string                  `json:"remote,omitempty"`
	RemoteState   runstatus.RemoteState   `json:"remoteState,omitempty" jsonschema:"enum=connected,enum=unreachable,enum=incompatible"`
	Kind          string                  `json:"kind,omitempty" jsonschema:"enum=llm,enum=program" desc:"Kind is program for a program hook; absent for an LLM hook (llm)."`
	Path          string                  `json:"path" desc:"Path is its file: its prompt, or its program's description file (in\nthe app's copy)."`
	Description   string                  `json:"description,omitempty"`
	On            hooks.On                `json:"on" desc:"On is what it acts on: a stream's events, of one type (or every\ntype), with the type's label as its stream declares it."`
	Batch         bool                    `json:"batch,omitempty" desc:"Batch (an LLM hook's) gives one run every event that waited for it."`
	Enabled       bool                    `json:"enabled"`
	Staleness     string                  `json:"staleness"`
	Timeout       string                  `json:"timeout"`
	Rate          int                     `json:"rate" desc:"Rate is how many runs it may start in any hour."`
	EachRun       string                  `json:"eachRun,omitempty" jsonschema:"enum=supersedes-previous,enum=stands-alone" desc:"EachRun, CatchUpWindow and Gaps are as a routine's row has them."`
	CatchUpWindow string                  `json:"catchUpWindow,omitempty"`
	Gaps          int                     `json:"gaps,omitempty"`
	CatchingUp    *runstatus.CatchingUp   `json:"catchingUp,omitempty" desc:"CatchingUp is its catch-up while one runs, as run status has it."`
	Folder        string                  `json:"folder,omitempty" desc:"Folder is where its runs work (absent: a temporary folder)."`
	Trusted       bool                    `json:"trusted" desc:"Trusted is whether it may run for real (what it reaches and acts on\nis what I trusted); Untrusted says why not."`
	Untrusted     string                  `json:"untrusted,omitempty"`
	TurnOn        bool                    "json:\"turnOn,omitempty\" desc:\"TurnOn is true while turning it on (`hooks trust <hook> --yes\\n--resume`) has something to do: it's off, or it or its stream isn't\\ntrusted. Frontends offer Turn On… while it is.\""
	Problem       string                  `json:"problem,omitempty" desc:"Problem is why it can't run while it's on (its stream missing,\nuntrusted or failing, ...); empty when it can."`
	Servers       []string                `json:"servers,omitempty" desc:"Servers, Tools, BuiltinTools and Model are an LLM hook's, as an LLM\nroutine's: BuiltinTools are the agent CLI built-in tools its runs may use."`
	Tools         []string                `json:"tools,omitempty"`
	BuiltinTools  []string                `json:"builtinTools,omitempty"`
	Model         string                  `json:"model,omitempty"`
	Program       *ProgramInfo            `json:"program,omitempty" desc:"Program is a program hook's own: what runs and with what."`
	LastRun       *runstatus.Run          `json:"lastRun,omitempty" desc:"LastRun is its latest outcome from run status."`
	Health        runstatus.Health        `json:"health,omitempty" jsonschema:"enum=ok,enum=error,enum=attention,enum=none" desc:"Health and Summary are its own verdict and its state in a few words,\nas run status has them (a remote's, as its last status had them)."`
	Summary       string                  `json:"summary,omitempty"`
	Running       bool                    `json:"running,omitempty" desc:"Running is true while a run of it is going, as run status has it\n(never on a remote that isn't connected)."`
	Actions       []string                "json:\"actions,omitempty\" jsonschema:\"enum=run,enum=dry-run,enum=stop,enum=turn-on,enum=pause,enum=resume,enum=logs,enum=report,enum=fire,enum=fire-dry-run,enum=sign-in,enum=catch-up,enum=dismiss,enum=edit,enum=delete\" desc:\"Actions are what this core takes on it now (sign-in: `auth login <name> --kind hook`).\""
	Permissions   []engine.PermissionNeed `json:"permissions,omitempty" desc:"Permissions are what the OS must allow it before it can work: its\naction's (an LLM hook's plugins', a program hook's own) and its\nstream's, with what declares each and what the scheduler last found;\nabsent when none."`
}

func (d *HookDetail) UnmarshalJSON(b []byte) error {
	type plain HookDetail
	return former.Unmarshal(b, (*plain)(d))
}

type HookDetail struct {
	HookInfo
	Source  string          `json:"source" desc:"Source is its file as written."`
	Stream  *StreamInfo     `json:"stream,omitempty" desc:"Stream is the stream it listens to (absent when there's none by\nthat name)."`
	GapList []runstatus.Gap `json:"gapList,omitempty" desc:"GapList are its gaps, as a routine's detail has them."`
}

type HookChange struct {
	Hook    string `json:"hook"`
	Kind    string `json:"kind,omitempty" jsonschema:"enum=llm,enum=program" desc:"Kind is program for a program hook; absent for an LLM hook (llm)."`
	Path    string `json:"path"`
	Enabled *bool  `json:"enabled,omitempty" desc:"Enabled is whether it runs on its events after the change (added\nhooks start off; absent for deletes)."`
}

func (r HookInfo) rowState() rowState {
	return rowState{hookRow, r.Enabled, r.Trusted, r.TurnOn, r.Program != nil && len(r.Program.Secrets) > 0, r.Gaps > 0, r.CatchingUp != nil}
}

func newHooksCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "hooks",
		Short: "Hooks: prompts or programs run when a stream prints an event, instead of on a schedule",
		Long: "A hook acts on a stream's events (`" + product.Command + " streams`): its action is a prompt (an LLM hook) or a " +
			"program. Hooks aren't routines: they have no schedule and never show among them. How to write one: `" +
			product.Command + " guide hooks`.",
	}
	cmd.AddCommand(newHooksListCmd(), newHooksShowCmd(), newHooksAddCmd(false), newHooksAddCmd(true), newHooksDeleteCmd(),
		newHooksTrustCmd(), newPauseCmd(hookGroup, false), newPauseCmd(hookGroup, true), newHooksFireCmd(), newLogsCmd(hookGroup), newReportCmd(hookGroup), newCatchUpCmd(hookGroup), newDismissCmd(hookGroup))
	return cmd
}

func newHooksListCmd() *cobra.Command {
	var scope listScope
	cmd := &cobra.Command{
		Use:         "list",
		Short:       "List hooks: what each acts on, whether it's on, and its last run",
		Annotations: readOnly(),
		Args:        cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			rows, err := scoped(cmd, a, scope, "hooks", func() ([]HookInfo, error) {
				all, broken, err := a.Hooks()
				if err != nil {
					return nil, err
				}
				warnBroken(cmd, broken)
				status, _ := runstatus.Load(a.Layout.RunStatus())
				rows := make([]HookInfo, 0, len(all))
				for _, x := range all {
					rows = append(rows, hookInfo(cmd, a, status, x))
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
				fmt.Fprintf(out, "No hooks. Add one with `%s hooks add <name> --from <file>` (`%s guide hooks`).\n", product.Command, product.Command)
				return nil
			}
			table := [][]string{{"NAME", "KIND", "ENABLED", "RUNS", "LAST RUN"}}
			for _, h := range rows {
				table = append(table, []string{rowName(h.Name, h.RemoteState), kindCell(h.Kind), fmt.Sprint(h.Enabled), h.On.When(), lastRunCell(h.LastRun)})
			}
			return writeTable(out, table)
		}),
	}
	jsonFlag(cmd.Flags(), []HookInfo{})
	scope.flags(cmd)
	return cmd
}

func hookInfo(cmd *cobra.Command, a *engine.App, status *runstatus.Status, x *engine.Hook) HookInfo {
	f := factsOf(cmd, a, status, x)
	c := f.rd.Config
	row := HookInfo{Name: x.Name(), Kind: x.Kind().Written(), Path: x.Path(), Description: x.Description(), Permissions: f.permissions,
		Trusted: f.trusted, Untrusted: f.untrusted, TurnOn: f.turnOn, Program: f.program,
		LastRun: f.entry.LastRun, Health: f.entry.Health, Summary: f.entry.Summary, Running: f.entry.Running}
	if ap, _ := a.Approval(x); ap.Trigger != nil {
		row.On, row.Batch = *onOf(a, ap.Trigger), ap.Trigger.Batch
	}
	if f.rd.ConfigErr != nil {
		row.Problem = f.rd.ConfigErr.Error()
	} else {
		row.Enabled, row.Rate, row.Folder = c.Enabled, c.Rate, c.WorkFolder
		row.Staleness, row.Timeout = settings.DurationText(c.Staleness), settings.DurationText(c.Timeout)
		row.EachRun, row.CatchUpWindow = eachRunOf(c)
		var why []string
		for _, p := range f.rd.Problems {
			why = append(why, p.Text)
		}
		row.Problem = strings.Join(why, "; ")
	}
	if r := x.Prompt(); r != nil {
		row.Servers, row.Tools, row.Model = r.Servers, r.Tools, r.Model
		if rc, err := a.LLMConfig(*r); err == nil {
			row.BuiltinTools = rc.BuiltinTools
		}
	}
	if row.EachRun == settings.EachRunStandsAlone {
		row.Gaps, row.CatchingUp = f.entry.Gaps, f.entry.CatchingUp
	}
	row.Actions = origin{}.actions(row.rowState())
	return row
}

func newHooksShowCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:         "show <hook>",
		Short:       "Show a hook: its file, what it acts on, its stream, its settings and last run",
		Annotations: readOnly(),
		Args:        cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			d, err := remoteOr(cmd, a, args, func() (HookDetail, error) {
				x, err := a.FindHook(args[0])
				if err != nil {
					return HookDetail{}, err
				}
				status, _ := runstatus.Load(a.Layout.RunStatus())
				d := HookDetail{HookInfo: hookInfo(cmd, a, status, x), Source: x.Source(), GapList: gapList(cmd, a, x)}
				if w, err := a.FindStream(d.On.Stream); err == nil {
					info := streamInfo(a, w)
					d.Stream = &info
				}
				return d, nil
			})
			if err != nil {
				return err
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), d)
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "%s (%s)\n  runs      %s\n  enabled   %v\n  trusted   %v\n", d.Name, d.Path, d.On.When(), d.Enabled, d.Trusted)
			if d.Untrusted != "" {
				fmt.Fprintf(out, "            %s\n", d.Untrusted)
			}
			fmt.Fprintf(out, "  staleness %s\n  timeout   %s\n  rate      %d an hour\n  each run  %s\n", d.Staleness, d.Timeout, d.Rate,
				eachRunText(d.EachRun, d.CatchUpWindow))
			if d.Problem != "" {
				fmt.Fprintf(out, "  problem   %s\n", d.Problem)
			}
			if l := d.LastRun; l != nil {
				fmt.Fprintf(out, "  last run  %s\n", lastRunCell(l))
			}
			printGaps(out, d.GapList)
			fmt.Fprintf(out, "\n%s", d.Source)
			return nil
		}),
	}
	jsonFlag(cmd.Flags(), HookDetail{})
	return forwarded(cmd)
}

func newHooksAddCmd(update bool) *cobra.Command {
	var from string
	use, short := "add <hook>", "Add a hook from its file (a .prompt file, or a hook.yaml beside its executable); it starts off and untrusted"
	if update {
		use, short = "update <hook>", "Replace a hook's file (its settings are kept); a changed action or trigger takes its trust away"
	}
	cmd := &cobra.Command{
		Use:   use,
		Short: short,
		Long: "--from is the hook's file: a Dotprompt file (an LLM hook), or a hook.yaml naming the executable beside it " +
			"(a program hook), which is copied with it. A hook is added off and untrusted: review and turn it on with `" +
			product.Command + " hooks trust <hook> --resume` (which trusts its stream too). Only you add a hook, from a " +
			"terminal. How to write one: `" + product.Command + " guide hooks`.",
		Example: "  " + product.Command + " hooks add open-meet --from ./open-meet/hook.yaml\n" +
			"  " + product.Command + " hooks add triage --from ./triage.prompt",
		Args: cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			name := args[0]
			if from == "" || from == "-" {
				return errors.New("a hook is added from its file's path (--from <path>), in a terminal")
			}
			if err := checkHookTools(cmd, a, name, from); err != nil {
				return err
			}
			off := false
			out := HookChange{Hook: name}
			if !update {
				out.Enabled = &off
			}
			h, err := a.AddHook(name, from, update)
			if err != nil {
				return err
			}
			out.Path = h.Path
			if h.Program != nil {
				out.Kind = engine.KindProgram.Written()
			}
			if !update {
				return emit(cmd, out, fmt.Sprintf("Added the hook %s (%s), off and not trusted. It runs when %s.\n"+
					"Turn it on (trust it, and listen): %s hooks trust %s --resume", name, h.Path, a.LabeledOn(h.On).String(), product.Command, name))
			}
			text := fmt.Sprintf("Updated the hook %s (%s).", name, h.Path)
			if x, err := a.FindHook(name); err == nil {
				if why, err := a.Untrusted(x); err == nil && why != "" {
					text += " It isn't trusted: " + why
				}
			}
			return emit(cmd, out, text)
		}),
	}
	cmd.Flags().StringVar(&from, "from", "", "the hook's file: a .prompt file, or a hook.yaml with its executable beside it")
	hideFromMCP(cmd, "from")
	jsonFlag(cmd.Flags(), HookChange{})
	return cmd
}

func newHooksDeleteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <hook>",
		Short: "Delete a hook: its copy, settings, trust and secrets (its run history is kept)",
		Args:  cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			name := args[0]
			d, err := a.Delete(engine.GroupHooks, name)
			if err != nil {
				return err
			}
			return emit(cmd, HookChange{Hook: name, Path: d.Path}, d.Text)
		}),
	}
	jsonFlag(cmd.Flags(), HookChange{})
	return cmd
}

func newHooksTrustCmd() *cobra.Command {
	var yes, check, resume bool
	cmd := &cobra.Command{
		Use:   "trust <hook>",
		Short: "Review what a hook acts on and what it can reach, and trust it (--resume: and turn it on)",
		Long: "Shows what the hook acts on (its stream and event type), its action (an LLM hook's servers and tools, or a " +
			"program hook's executable), what its stream runs when it isn't trusted yet, and the sign-ins it still needs. An " +
			"LLM hook that can write is flagged: it acts on outside data. The same yes trusts its stream too, when it isn't " +
			"trusted. Another stream, event type or action takes the trust away until you trust it again. With --resume it " +
			"also turns the hook on.",
		Example: "  " + product.Command + " hooks trust open-meet --check --json   # review only\n" +
			"  " + product.Command + " hooks trust open-meet --yes --resume    # trust it and turn it on",
		Args: cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			x, err := a.FindHook(args[0])
			if err != nil {
				return err
			}
			return trustRunnable(cmd, a, x, yes, check, resume)
		}),
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "don't ask (after reviewing it)")
	cmd.Flags().BoolVar(&check, "check", false, "only show what it acts on and can reach, and what changed; trust nothing")
	cmd.Flags().BoolVar(&resume, "resume", false, "also turn it on, if it's off")
	cmd.MarkFlagsMutuallyExclusive("check", "yes")
	cmd.MarkFlagsMutuallyExclusive("check", "resume")
	cmd.Annotations = map[string]string{annReadOnlyWith: "check"}
	jsonFlag(cmd.Flags(), TrustOutput{})
	return cmd
}

func newHooksFireCmd() *cobra.Command {
	var event, eventJSON string
	var dryRun, detach bool
	cmd := &cobra.Command{
		Use: "fire <hook>",
		Annotations: map[string]string{
			annReadOnlyWith: "dry-run",
			annNotReadOnly:  "firing a hook runs it, even a dry run (an LLM hook uses the model)",
		},
		Short: "Run a hook now for a sample event (a file or stdin), as its stream would: the way to try one out",
		Long: "A hook has no run now: it runs for an event. fire gives it one, as a line its stream would print (id, type, " +
			"and optionally at and data), whatever its staleness and rate, and runs it as `run` runs a routine: --dry-run " +
			"intercepts an LLM hook's writes, and passes --dry-run to a program hook that writes. A real run needs trust; a " +
			"program hook needs it for a dry run too. Its run is recorded with trigger manual and the event.",
		Example: "  " + product.Command + " hooks fire open-meet --event sample.json --dry-run\n" +
			"  echo '{\"id\":\"1\",\"type\":\"meeting.started\",\"data\":{\"link\":\"https://meet.google.com/abc\"}}' | " +
			product.Command + " hooks fire open-meet --event -",
		Args: cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			var raw []byte
			var err error
			switch {
			case (event == "") == (eventJSON == ""):
				return errors.New("give the sample event: --event <file> (- for stdin)")
			case eventJSON != "":
				raw = []byte(eventJSON)
			case event == "-":
				if raw, err = io.ReadAll(cmd.InOrStdin()); err != nil {
					return err
				}
			default:
				if raw, err = os.ReadFile(event); err != nil {
					return err
				}
			}
			ev, err := streams.ParseEvent(raw, time.Now())
			if err != nil {
				return err
			}
			var out RunOutput
			if _, ok, err := remoteAnswer(cmd, a, args, commandKey(cmd), map[string]any{toolName("event-json"): string(raw)}, &out); ok {
				if err != nil {
					return err
				}
				return showRun(cmd, out)
			}
			x, err := a.FindHook(args[0])
			if err != nil {
				return err
			}
			if detach {
				if err := a.CheckEvent(x, ev, dryRun); err != nil {
					return err
				}
				out.Started = &StartOutput{Routine: x.Name(), DryRun: dryRun, Log: a.Layout.StartLog()}
				if err := startDetached(a, withDryRun([]string{"hooks", "fire", x.Name(), "--event-json=" + string(raw)}, dryRun)); err != nil {
					return err
				}
			} else {
				res, err := a.RunEvent(cmd.Context(), x, ev, engine.RunOptions{DryRun: dryRun, Log: cmd.ErrOrStderr()})
				if err != nil {
					return err
				}
				out = RunOutput{Result: res.Agent, Kind: res.Kind.Written(), Program: res.Program}
			}
			return showRun(cmd, out)
		}),
	}
	cmd.Flags().StringVar(&event, "event", "", "the sample event's file: a JSON object as its stream prints it (- for stdin)")
	cmd.Flags().StringVar(&eventJSON, "event-json", "", "the sample event itself, as JSON")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "intercept an LLM hook's side-effecting tool calls; a program hook that writes gets --dry-run")
	cmd.Flags().BoolVar(&detach, "detach", false, "fire it in the background and return once it has started, as `start` runs a routine")
	hideFromMCP(cmd, "detach")
	hideFromMCP(cmd, "event")
	_ = cmd.Flags().SetAnnotation("event-json", annViaStdin, []string{"event"})
	jsonFlag(cmd.Flags(), RunOutput{})
	return forwarded(cmd)
}

func checkHookTools(cmd *cobra.Command, a *engine.App, name, from string) error {
	raw, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	parsed, err := hooks.Parse(name, from, string(raw))
	if err != nil || parsed.Prompt == nil {
		return err
	}
	return checkRoutineTools(cmd, a, *parsed.Prompt)
}
