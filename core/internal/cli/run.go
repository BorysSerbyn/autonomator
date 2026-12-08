package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/invopop/jsonschema"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/agent"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

func newRunCmd() *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use: "run <routine>",
		Annotations: map[string]string{
			annReadOnlyWith: "dry-run",
			annNotReadOnly:  "running a routine, even a dry run, uses the model and takes a turn in the run queue",
		},
		Short: "Run a routine of either kind now (ignores its schedule and enabled flag)",
		Long: "Runs a routine now; `routines backfill` runs it as of past days. " +
			"A program runs its executable; on a dry run, one that writes is passed --dry-run and one that " +
			"doesn't runs as it is. It's told what the run is for in $PA_TRIGGER and $PA_FOR, and runs only " +
			"while trusted, dry runs included.",
		Example: "  " + product.Command + " run standup --dry-run   # everything except posting\n" +
			"  " + product.Command + " run standup",
		Args: cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			if dryRun {
				var out RunOutput
				if _, ok, err := remoteAnswer(cmd, a, args, "run", nil, &out); ok {
					if err != nil {
						return err
					}
					return showRun(cmd, out)
				}
			}
			var started StartOutput
			if _, ok, err := remoteAnswer(cmd, a, args, "start", nil, &started); ok {
				if err != nil {
					return err
				}
				return showRun(cmd, RunOutput{Started: &started})
			}
			x, err := a.Find(args[0])
			if err != nil {
				return err
			}
			res, err := a.Run(cmd.Context(), x, engine.RunOptions{
				DryRun: dryRun, Occurrence: occurrence.New(occurrence.Manual, time.Now()), Log: cmd.ErrOrStderr(),
			})
			if err != nil {
				return err
			}
			return showRun(cmd, RunOutput{Result: res.Agent, Kind: res.Kind.Written(), Program: res.Program})
		}),
	}
	forwarded(cmd)
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "intercept every side-effecting tool call (nothing is posted or written); a program that writes gets --dry-run")
	jsonFlag(cmd.Flags(), RunOutput{})
	return cmd
}

// RunOutput is `run --json`: how the run went. An LLM routine's is the
// agent's result, its fields at the top level as they've always been; a
// program's has kind program and its program section instead, and none of
// the agent's fields.
type RunOutput struct {
	*agent.Result
	// Kind is program for a program; absent for an LLM routine (llm).
	Kind string `json:"kind,omitempty" jsonschema:"enum=llm,enum=program"`
	// Program is a program's run: its exit code, summary and output.
	Program *programs.Execution `json:"program,omitempty"`
	Started *StartOutput        `json:"started,omitempty"`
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

// JSONSchemaExtend makes none of the agent's fields required: they're there
// only for an LLM routine's run.
func (RunOutput) JSONSchemaExtend(s *jsonschema.Schema) { s.Required = nil }
