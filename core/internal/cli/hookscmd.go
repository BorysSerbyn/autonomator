package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func newHooksAddCmd() *cobra.Command {
	var from string
	cmd := &cobra.Command{
		Use:   "add <hook>",
		Short: "Add a hook from its file (a .prompt file, or a hook.yaml beside its executable); it starts off and untrusted",
		Long: "--from is the hook's file: a Dotprompt file (an LLM hook), or a hook.yaml naming the executable beside it " +
			"(a program hook), which is copied with it. A hook runs when its stream prints an event, where `routines create` " +
			"adds a routine that runs on its schedule. It's added off and untrusted: review and turn it on with `" +
			product.Command + " routines trust <hook> --resume` (which trusts its stream too). Only you add a hook, from a " +
			"terminal. How to write one: `" + product.Command + " guide hooks`.",
		Example: "  " + product.Command + " routines add open-meet --from ./open-meet/hook.yaml\n" +
			"  " + product.Command + " routines add triage --from ./triage.prompt",
		Args: cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			return addHook(cmd, a, args[0], from, false)
		}),
	}
	cmd.Flags().StringVar(&from, "from", "", "the hook's file: a .prompt file, or a hook.yaml with its executable beside it")
	hideFromMCP(cmd, "from")
	jsonFlag(cmd.Flags(), Change{})
	return cmd
}

func addHook(cmd *cobra.Command, a *engine.App, name, from string, update bool) error {
	if from == "" || from == "-" {
		return errors.New("a hook is added from its file's path (--from <path>), in a terminal")
	}
	warning, err := a.CheckHookTools(cmd.Context(), name, from)
	warn(cmd, warning)
	if err != nil {
		return err
	}
	h, err := a.AddHook(name, from, update)
	if err != nil {
		return err
	}
	out := Change{Name: name, Path: h.Path}
	if !update {
		off := false
		out.Enabled = &off
		return emit(cmd, out, fmt.Sprintf("Added the hook %s (%s), off and not trusted. It runs when %s.\n"+
			"Turn it on (trust it, and listen): %s routines trust %s --resume", name, h.Path, a.LabeledOn(h.On).String(), product.Command, name))
	}
	text := fmt.Sprintf("Updated the hook %s (%s).", name, h.Path)
	if x, err := a.Runnable(name); err == nil {
		if why, err := a.Untrusted(x); err == nil && why != "" {
			text += " It isn't trusted: " + why
		}
	}
	return emit(cmd, out, text)
}

func newFireCmd() *cobra.Command {
	var event, eventJSON string
	var dryRun, detach bool
	cmd := &cobra.Command{
		Use: "fire <routine>",
		Annotations: map[string]string{
			annReadOnlyWith: "dry-run",
			annNotReadOnly:  "firing a hook runs it, even a dry run (an LLM hook uses the model)",
		},
		Short: "Run a hook now for a sample event (a file or stdin), as its stream would: the way to try one out (a routine runs with `run`)",
		Long: "A hook has no run now: it runs for an event. fire gives it one, as a line its stream would print (id, type, " +
			"and optionally at and data), whatever its staleness and rate, and runs it as `run` runs a routine: --dry-run " +
			"intercepts an LLM hook's writes, and passes --dry-run to a program hook that writes. A real run needs trust; a " +
			"program hook needs it for a dry run too. Its run is recorded with trigger manual and the event.",
		Example: "  " + product.Command + " routines fire open-meet --event sample.json --dry-run\n" +
			"  echo '{\"id\":\"1\",\"type\":\"meeting.started\",\"data\":{\"link\":\"https://meet.google.com/abc\"}}' | " +
			product.Command + " routines fire open-meet --event -",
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
			x, err := a.Runnable(args[0])
			if err != nil {
				return err
			}
			if detach {
				if err := a.CheckEvent(x, ev, dryRun); err != nil {
					return err
				}
				out.Started = &StartOutput{Routine: x.Name(), DryRun: dryRun, Log: a.Layout.StartLog()}
				if err := startDetached(a, withDryRun([]string{engine.Routines.Name, "fire", x.Name(), "--event-json=" + string(raw)}, dryRun)); err != nil {
					return err
				}
			} else {
				res, err := a.RunEvent(cmd.Context(), x, ev, engine.RunOptions{DryRun: dryRun, Log: cmd.ErrOrStderr()})
				if err != nil {
					return err
				}
				out = RunOutput{Result: res.Agent, Program: res.Program}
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
