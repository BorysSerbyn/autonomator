package cli

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
)

type RoutineCheck struct {
	Routine  string            `json:"routine"`
	OK       bool              `json:"ok"`
	Problem  string            `json:"problem,omitempty" desc:"Problem is why the routine wouldn't run (file, settings, servers or tools)."`
	Tools    []llm.CheckedTool `json:"tools,omitempty" desc:"Tools are an LLM routine's allowlisted tools and the server offering each."`
	Warnings []string          `json:"warnings,omitempty" desc:"Warnings don't keep it from running, but want fixing (an LLM routine\nwithout an outcome contract)."`
}

func newRoutinesShowCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:         "show <routine>",
		Short:       "Show a routine: its file, what sets it off, its effective settings and last run",
		Annotations: readOnly(),
		Args:        cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			d, err := remoteOr(cmd, a, args, func() (engine.RoutineView, error) {
				x, err := a.Runnable(args[0])
				if err != nil {
					return engine.RoutineView{}, err
				}
				status, err := a.RunStatus()
				if err != nil {
					fmt.Fprintf(cmd.ErrOrStderr(), "warning: can't read run status: %v\n", err)
				}
				d := routineView(cmd, a, status, x)
				d.Source, d.GapList = x.Source(), gapList(cmd, a, x)
				if on := x.On(); on != nil {
					if vs, err := a.StreamViews([]string{on.Stream}); err == nil {
						d.Stream = &vs[0]
					}
				}
				return d, nil
			})
			if err != nil {
				return err
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), d)
			}
			printRoutine(cmd.OutOrStdout(), d)
			return nil
		}),
	}
	jsonFlag(cmd.Flags(), engine.RoutineView{})
	return served(forwarded(cmd), true)
}

func printRoutine(out io.Writer, d engine.RoutineView) {
	fmt.Fprintf(out, "%s (%s)\n  runs      %s\n  enabled   %v\n  trusted   %v\n", d.Name, d.Path, cmp.Or(d.ScheduleText, runsWhen(d)), d.Enabled, d.Trusted)
	if d.Untrusted != "" {
		fmt.Fprintf(out, "            %s\n", d.Untrusted)
	}
	if d.Staleness != "" {
		fmt.Fprintf(out, "  staleness %s\n", d.Staleness)
	}
	fmt.Fprintf(out, "  timeout   %s\n", d.Timeout)
	if d.Rate > 0 {
		fmt.Fprintf(out, "  rate      %d an hour\n", d.Rate)
	}
	fmt.Fprintf(out, "  each run  %s\n", eachRunText(d.EachRun, d.CatchUpWindow))
	if d.Effort != "" {
		fmt.Fprintf(out, "  effort    %s\n", d.Effort)
	}
	if p := d.Program; p != nil {
		fmt.Fprintf(out, "  program   %s (writes: %v)\n", p.Executable, p.Writes)
	}
	if d.Problem != "" {
		fmt.Fprintf(out, "  problem   %s\n", d.Problem)
	}
	if l := d.LastRun; l != nil {
		fmt.Fprintf(out, "  last run  %s\n", lastRunCell(l))
	}
	printGaps(out, d.GapList)
	fmt.Fprintf(out, "\n%s", d.Source)
}

type sourceFlags struct{ from, source string }

func (f *sourceFlags) add(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.from, "from", "", "read the prompt from this file (- for stdin)")
	cmd.Flags().StringVar(&f.source, "source", "", "the prompt's text (frontmatter and prompt)")
	hideFromMCP(cmd, "from")
	_ = cmd.Flags().SetAnnotation("source", annViaStdin, []string{"from"})
}

func (f *sourceFlags) file() string {
	if f.from == "" || f.from == "-" {
		return routines.PromptFile
	}
	return f.from
}

func (f *sourceFlags) read(in io.Reader) (string, error) {
	switch {
	case (f.from == "") == (f.source == ""):
		return "", errors.New("give the prompt: source (the file's text), or --from <path> on a terminal")
	case f.source != "":
		return f.source, nil
	case f.from == "-":
		b, err := io.ReadAll(in)
		return string(b), err
	default:
		b, err := os.ReadFile(f.from)
		return string(b), err
	}
}

func newRoutinesCreateCmd() *cobra.Command {
	var src sourceFlags
	cmd := &cobra.Command{
		Use:   "create <routine>",
		Short: "Add a prompt routine from its text, validated first; it starts paused and untrusted",
		Long: "Adds an LLM prompt (a Dotprompt file: --from <file>.prompt, or its text as --source or on stdin) as the " +
			"routine's routine.prompt in its folder, after validating it like any routine, never over an existing one. It " +
			"runs on its schedule (autonomator.schedule) or by hand; one on a stream's events is yours to add, from its " +
			"file in a terminal (`routines add`), as is a program. It starts paused and untrusted: try it with `run " +
			"<routine> --dry-run`, then turn it on with `routines trust <routine> --resume`. How to write one: `" +
			product.Command + " guide routines`.",
		Example: "  " + product.Command + " routines create standup --from ./standup.prompt",
		Args:    cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			source, err := src.read(cmd.InOrStdin())
			if err != nil {
				return err
			}
			r, warning, err := a.CreateRoutine(cmd.Context(), args[0], src.file(), source, false)
			warn(cmd, warning)
			if err != nil {
				return err
			}
			return added(cmd, a, r.Name, r.Path)
		}),
	}
	src.add(cmd)
	jsonFlag(cmd.Flags(), Change{})
	return cmd
}

func newRoutinesAddCmd() *cobra.Command {
	var from string
	cmd := &cobra.Command{
		Use:   "add <routine>",
		Short: "Add a routine from its file: a prompt, or a program's routine.yaml beside its executable; it starts paused and untrusted",
		Long: "--from is the routine's file: a Dotprompt file (a prompt), or a routine.yaml naming the executable beside it " +
			"(a program), which is copied with it into the routine's folder; that copy is what runs, only once trusted, dry " +
			"runs included. Its file says what sets it off: a schedule, nothing (by hand), or a stream's events (on). It's " +
			"added paused and untrusted: review and turn it on with `" + product.Command + " routines trust <routine> " +
			"--resume` (which trusts what it depends on too). Only you add one this way, from a terminal. How to write one: `" +
			product.Command + " guide routines`.",
		Example: "  " + product.Command + " routines add open-meet --from ./open-meet/routine.yaml\n" +
			"  " + product.Command + " routines add triage --from ./triage.prompt",
		Args: cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			if from == "" || from == "-" {
				return errors.New("a routine is added from its file's path (--from <path>), in a terminal")
			}
			r, warning, err := a.AddRoutine(cmd.Context(), args[0], from, false)
			warn(cmd, warning)
			if err != nil {
				return err
			}
			return added(cmd, a, r.Name, r.Path)
		}),
	}
	cmd.Flags().StringVar(&from, "from", "", "the routine's file: a .prompt file, or a routine.yaml with its executable beside it")
	hideFromMCP(cmd, "from")
	jsonFlag(cmd.Flags(), Change{})
	return notATool(cmd, "adding a routine from its file is mine, in a terminal: a program or a routine on events runs code or acts on outside data")
}

func added(cmd *cobra.Command, a *engine.App, name, path string) error {
	off := false
	text := fmt.Sprintf("Added %s (%s), paused and not trusted.", name, path)
	if x, err := a.Runnable(name); err == nil {
		text += "\n" + x.Try(a) + "\nTurn it on (trust it, and what it depends on): " + product.Command + " routines trust " + name + " --resume"
	}
	return emit(cmd, Change{Name: name, Path: path, Enabled: &off}, text)
}

func warn(cmd *cobra.Command, warning string) {
	if warning != "" {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", warning)
	}
}

func newRoutinesUpdateCmd() *cobra.Command {
	var src sourceFlags
	cmd := &cobra.Command{
		Use:   "update <routine>",
		Short: "Replace a routine's file, validated first (its settings are kept)",
		Long: "Replaces the routine's file after validating it like any routine. Its settings are kept; changing what it " +
			"can reach, its program or what sets it off takes its trust away. A prompt on a schedule (or by hand) takes " +
			"its new text as --source or on stdin; anything else comes from its file's path (--from), in a terminal, as " +
			"`routines add` takes it: a program's executable is copied again. How to write one: `" + product.Command +
			" guide routines`.",
		Args: cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			name := args[0]
			var err error
			var warning, path string
			if src.from != "" && src.from != "-" {
				var r routines.Routine
				r, warning, err = a.AddRoutine(cmd.Context(), name, src.from, true)
				path = r.Path
			} else {
				var source string
				if source, err = src.read(cmd.InOrStdin()); err != nil {
					return err
				}
				var r routines.Routine
				r, warning, err = a.CreateRoutine(cmd.Context(), name, src.file(), source, true)
				path = r.Path
			}
			warn(cmd, warning)
			if err != nil {
				return err
			}
			out := Change{Name: name, Path: path}
			text := fmt.Sprintf("Updated %s (%s).", name, path)
			if x, err := a.Runnable(name); err == nil {
				if c, err := a.RunConfig(x); err == nil {
					out.Enabled = &c.Enabled
					text = fmt.Sprintf("Updated %s (%s); enabled: %v.", name, path, c.Enabled)
				}
				if why, err := a.Untrusted(x); err == nil && why != "" {
					text += " It isn't trusted: " + why
				}
			}
			return emit(cmd, out, text)
		}),
	}
	src.add(cmd)
	jsonFlag(cmd.Flags(), Change{})
	return cmd
}

func newRoutinesDeleteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <routine>",
		Short: "Delete a routine: its folder, settings, trust, secrets and memories (its run history and data folder are kept)",
		Args:  cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			d, err := a.Delete(engine.Routines, args[0])
			if err != nil {
				return err
			}
			return emit(cmd, Change{Name: args[0], Path: d.Path}, d.Text)
		}),
	}
	jsonFlag(cmd.Flags(), Change{})
	return cmd
}

func newRoutinesCheckCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "check [<routine>]",
		Short: "Check routines would run: file, settings, servers connect, allowlisted tools exist",
		Long: "Without calling the model or any tool: parses each routine file, resolves its settings (required " +
			"parameters set, folder exists), checks every server it uses is provided, connects to its servers and " +
			"confirms each allowlisted tool is offered by exactly one of them, as a run would, checks the servers " +
			"its plugins reach are signed in, and checks its model's provider is set up (a model on an OpenAI-compatible API: the server is asked for " +
			"its models). A program: its description file and settings, and its secrets stored. Without a routine, " +
			"it checks every routine. Fails if any routine has a problem.",
		Annotations: readOnly(),
		Args:        cobra.MaximumNArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			var rows []RoutineCheck
			add := func(x *engine.Routine) {
				row := RoutineCheck{Routine: x.Name()}
				rd := a.Assess(x)
				rd.Check(cmd.Context(), a, x)
				if rd.ConfigErr != nil || len(rd.Problems) > 0 {
					row.Problem = rd.All()[0].Text()
				} else {
					row.Tools = rd.Tools
				}
				row.OK = row.Problem == ""
				row.Warnings = rd.Warnings
				rows = append(rows, row)
			}
			if len(args) == 1 {
				x, err := a.Runnable(args[0])
				if err != nil {
					rows = append(rows, RoutineCheck{Routine: args[0], Problem: err.Error()})
				} else {
					add(x)
				}
			} else {
				all, broken, err := a.Runnables()
				if err != nil {
					return err
				}
				for _, b := range broken {
					rows = append(rows, RoutineCheck{Routine: b.Path, Problem: b.Err.Error()})
				}
				for _, x := range all {
					add(x)
				}
			}
			return reportChecks(cmd, rows, "routines", func(r RoutineCheck) (bool, string) {
				var warn string
				for _, w := range r.Warnings {
					warn += "\n      warning: " + w
				}
				if r.OK {
					return true, fmt.Sprintf("ok    %s (%d tools)%s", r.Routine, len(r.Tools), warn)
				}
				return false, fmt.Sprintf("FAIL  %s: %s%s", r.Routine, r.Problem, warn)
			})
		}),
	}
	jsonFlag(cmd.Flags(), []RoutineCheck{})
	return cmd
}
