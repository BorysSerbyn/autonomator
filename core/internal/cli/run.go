package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"

	"github.com/invopop/jsonschema"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func newRunCmd() *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use: "run <" + edge.ClockNoun + ">",
		Annotations: map[string]string{
			annReadOnlyWith: "dry-run",
			annNotReadOnly:  "running an " + edge.Noun + ", even a dry run, uses the model or runs its program, and takes a turn in the run queue",
		},
		Short: "Run an " + edge.Noun + " now (either kind), whatever its schedule and enabled flag",
		Long: "Runs an " + edge.Noun + " now; `" + edge.Tree + " backfill` runs one as of past days. A program runs its executable; on a dry " +
			"run, one that writes is passed --dry-run and one that doesn't runs as it is. It's told what the run is for in " +
			"$PA_TRIGGER and $PA_FOR, and runs only while trusted, dry runs included. An LLM " + edge.Noun + "'s dry run intercepts " +
			"its writes and needs no trust. One on a stream's events runs for an event: `" + edge.Tree + " fire` gives it one.",
		Example: "  " + product.Command + " run standup --dry-run   # everything except posting",
		Args:    cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			var out RunOutput
			if _, ok, err := remoteAnswer(cmd, a, args, commandKey(cmd), nil, &out); ok {
				if err != nil {
					return err
				}
				return showRun(cmd, out)
			}
			x, err := autos.find(a, args[0])
			if err != nil {
				return err
			}
			occ, err := a.RunNow(x, nil, time.Now())
			if err != nil {
				return err
			}
			res, err := a.Run(cmd.Context(), x, engine.RunOptions{DryRun: dryRun, Occurrence: occ, Log: cmd.ErrOrStderr()})
			if err != nil {
				return err
			}
			return showRun(cmd, RunOutput{Result: res.Agent, Program: res.Program})
		}),
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "intercept every side-effecting tool call (nothing is posted or written); a program that writes gets --dry-run")
	jsonFlag(cmd.Flags(), RunOutput{})
	return served(forwarded(lasting(cmd)), false)
}

func newStartCmd() *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "start <" + edge.ClockNoun + ">",
		Short: "Start an " + edge.Noun + "'s run (either kind) in the background, returning once run status shows it (frontends: run now)",
		Long: "Runs the " + edge.Noun + " as `run` does, detached, so it keeps going whatever started it. It returns once run " +
			"status shows the run (running, queued, or already ended), or its process ended, or 30 seconds passed; a dry run, " +
			"which run status doesn't show, returns at once. Follow it in run status and the run history; `stop` stops it.",
		Annotations: map[string]string{annNotReadOnly: "it runs an " + edge.Noun},
		Args:        cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			out, err := remoteOr(cmd, a, args, func() (StartOutput, error) {
				x, err := autos.find(a, args[0])
				if err != nil {
					return StartOutput{}, err
				}
				if err := a.CheckRun(x, dryRun); err != nil {
					return StartOutput{}, err
				}
				out := StartOutput{Hook: x.Name(), DryRun: dryRun, Log: a.Layout.StartLog()}
				start := func() (<-chan struct{}, error) {
					return startDetached(a, withDryRun([]string{"run", x.Name()}, dryRun))
				}
				if dryRun {
					_, err := start()
					return out, err
				}
				return out, a.Started(x.Name(), start)
			})
			if err != nil {
				return err
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), out)
			}
			fmt.Fprintln(cmd.OutOrStdout(), startedText(out))
			return nil
		}),
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "intercept every side-effecting tool call (nothing is posted or written); a program that writes gets --dry-run")
	jsonFlag(cmd.Flags(), StartOutput{})
	return served(forwarded(lasting(cmd)), false)
}

func newFireCmd() *cobra.Command {
	var event, eventJSON string
	var dryRun, detach bool
	cmd := &cobra.Command{
		Use: "fire <" + edge.Noun + ">",
		Annotations: map[string]string{
			annReadOnlyWith: "dry-run",
			annNotReadOnly:  "firing an " + edge.Noun + " runs it, even a dry run (an LLM " + edge.Noun + " uses the model)",
		},
		Short: "Run an " + edge.Noun + " on a stream's events now for a sample event (a file or stdin), as its stream would: the way to try one out",
		Long: "One on a stream's events has no run now: it runs for an event. fire gives it one, as a line its stream would print (id, type, " +
			"and optionally at and data), whatever its staleness and rate, and runs it as `run` runs one on a schedule: --dry-run " +
			"intercepts an LLM " + edge.Noun + "'s writes, and passes --dry-run to a program that writes. A real run needs trust; a " +
			"program needs it for a dry run too. Its run is recorded with origin manual and the event.",
		Example: "  " + product.Command + " " + edge.Tree + " fire open-meet --event sample.json --dry-run\n" +
			"  echo '{\"id\":\"1\",\"type\":\"meeting.started\",\"data\":{\"link\":\"https://meet.google.com/abc\"}}' | " +
			product.Command + " " + edge.Tree + " fire open-meet --event -",
		Args: cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			raw, err := eventSource(cmd, event, eventJSON)
			if err != nil {
				return err
			}
			if raw == nil {
				return errors.New("give the sample event: --event <file> (- for stdin)")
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
			x, err := autos.find(a, args[0])
			if err != nil {
				return err
			}
			occ, err := a.RunNow(x, &ev, time.Now())
			if err != nil {
				return err
			}
			if detach {
				if err := a.CheckRun(x, dryRun); err != nil {
					return err
				}
				out.Started = &StartOutput{Hook: x.Name(), DryRun: dryRun, Log: a.Layout.StartLog()}
				if _, err := startDetached(a, withDryRun([]string{edge.Tree, "fire", x.Name(), "--event-json=" + string(raw)}, dryRun)); err != nil {
					return err
				}
				return showRun(cmd, out)
			}
			res, err := a.Run(cmd.Context(), x, engine.RunOptions{DryRun: dryRun, Occurrence: occ, Log: cmd.ErrOrStderr()})
			if err != nil {
				return err
			}
			return showRun(cmd, RunOutput{Result: res.Agent, Program: res.Program})
		}),
	}
	cmd.Flags().StringVar(&event, "event", "", "the sample event's file: a JSON object as its stream prints it (- for stdin)")
	cmd.Flags().StringVar(&eventJSON, "event-json", "", "the sample event itself, as JSON")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "intercept an LLM "+edge.Noun+"'s side-effecting tool calls; a program that writes gets --dry-run")
	cmd.Flags().BoolVar(&detach, "detach", false, "run it in the background and return once it has started")
	hideFromMCP(cmd, "event")
	hideFromMCP(cmd, "detach")
	_ = cmd.Flags().SetAnnotation("event-json", annViaStdin, []string{"event"})
	jsonFlag(cmd.Flags(), RunOutput{})
	return served(forwarded(lasting(cmd)), false)
}

type StartOutput struct {
	Hook   string `json:"routine"`
	DryRun bool   `json:"dryRun"`
	Log    string `json:"log" desc:"Log is where the run's output goes; its outcome is in run status and\nthe run history, as for any run."`
}

func (v *StartOutput) qualify(o origin) {
	o.of(&v.Hook)
	v.Log = ""
}

func startedText(s StartOutput) string {
	kind := "Started"
	if s.DryRun {
		kind = "Started a dry run of"
	}
	if s.Log == "" {
		return fmt.Sprintf("%s %s in the background.", kind, s.Hook)
	}
	return fmt.Sprintf("%s %s in the background (log: %s).", kind, s.Hook, s.Log)
}

func withDryRun(args []string, dryRun bool) []string {
	if dryRun {
		return append(args, "--dry-run")
	}
	return args
}

func startDetached(a *engine.App, args []string) (<-chan struct{}, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	logf, err := os.OpenFile(a.Layout.StartLog(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(exe, append([]string{"--config", a.Layout.Config()}, args...)...)
	cmd.Stdout, cmd.Stderr = logf, logf
	detach(cmd)
	err = cmd.Start()
	_ = logf.Close()
	if err != nil {
		return nil, err
	}
	ended := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(ended)
	}()
	return ended, nil
}

type RunOutput struct {
	*llm.Result
	Program *programs.Execution `json:"program,omitempty" desc:"Program is a program's run: its exit code, summary and output."`
	Started *StartOutput        `json:"started,omitempty"`
}

func (v *RunOutput) qualify(o origin) {
	if v.Started != nil {
		v.Started.qualify(o)
	}
}

func showRun(cmd *cobra.Command, out RunOutput) error {
	if wantsJSON(cmd) {
		return writeJSON(cmd.OutOrStdout(), out)
	}
	printResult(cmd, out)
	return nil
}

func printResult(cmd *cobra.Command, o RunOutput) {
	out := cmd.OutOrStdout()
	if s := o.Started; s != nil {
		fmt.Fprintln(out, startedText(*s))
		return
	}
	if p := o.Program; p != nil {
		if p.Summary != "" {
			fmt.Fprintf(out, "%s\n", p.Summary)
		}
		fmt.Fprintf(cmd.ErrOrStderr(), "[exit %d]\n", p.ExitCode)
		return
	}
	res := o.Result
	if res == nil {
		return
	}
	if res.DryRun {
		for _, w := range res.Writes {
			fmt.Fprintf(out, "\n--- DRY RUN: would call %s ---\n", w.Tool)
			for k, v := range w.Args {
				if s, ok := v.(string); ok && strings.Contains(s, "\n") {
					fmt.Fprintf(out, "%s:\n%s\n", k, s)
				} else {
					fmt.Fprintf(out, "%s: %v\n", k, v)
				}
			}
		}
	}
	fmt.Fprintf(out, "\n%s\n", strings.TrimSpace(res.Text))
	fmt.Fprintln(cmd.ErrOrStderr(), "\n["+res.Summary()+"]")
}

func (RunOutput) JSONSchemaExtend(s *jsonschema.Schema) { s.Required = nil }

func eventSource(cmd *cobra.Command, event, eventJSON string) ([]byte, error) {
	switch {
	case event != "" && eventJSON != "":
		return nil, errors.New("give the sample event once: --event <file> or --event-json <json>")
	case eventJSON != "":
		return []byte(eventJSON), nil
	case event == "-":
		return io.ReadAll(cmd.InOrStdin())
	case event != "":
		return os.ReadFile(event)
	}
	return nil, nil
}
