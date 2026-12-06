package cli

import (
	"fmt"
	"os"
	"os/exec"
	"time"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
)

// StartOutput is `start --json`: a run started in the background.
type StartOutput struct {
	Routine string `json:"routine"`
	DryRun  bool   `json:"dryRun"`
	// Log is where the run's output goes; its outcome is in run status and
	// the run history, as for any run.
	Log string `json:"log"`
}

func newStartCmd() *cobra.Command {
	var dryRun bool
	var date string
	cmd := &cobra.Command{
		Use:   "start <routine>",
		Short: "Start a routine's run (either kind) in the background and return at once (frontends: run now)",
		Long: "Runs the routine as `run` does, detached, so it keeps going whatever started it. Follow it in run " +
			"status (running, queued) and the run history; `stop` stops it.",
		Annotations: map[string]string{annNotReadOnly: "it runs a routine"},
		Args:        cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			out, err := remoteOr(cmd, a, args, func() (StartOutput, error) {
				x, err := a.Find(args[0])
				if err != nil {
					return StartOutput{}, err
				}
				if err := a.CheckRun(x, dryRun); err != nil {
					return StartOutput{}, err
				}
				argv := withDryRun([]string{"run", x.Name()}, dryRun)
				if date != "" {
					cfg, err := a.RunConfig(x)
					if err != nil {
						return StartOutput{}, err
					}
					if _, err := engine.Backfill(date, cfg.Schedule, time.Now()); err != nil {
						return StartOutput{}, err
					}
					argv = append(argv, "--date="+date)
				}
				return StartOutput{Routine: x.Name(), DryRun: dryRun, Log: a.Layout.StartLog()}, startDetached(a, argv)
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
	cmd.Flags().StringVar(&date, "date", "", "run as of this day, YYYY-MM-DD (today or earlier): a backfill")
	jsonFlag(cmd.Flags(), StartOutput{})
	return forwarded(cmd)
}

func startedText(s StartOutput) string {
	kind := "Started"
	if s.DryRun {
		kind = "Started a dry run of"
	}
	if s.Log == "" {
		return fmt.Sprintf("%s %s in the background.", kind, s.Routine)
	}
	return fmt.Sprintf("%s %s in the background (log: %s).", kind, s.Routine, s.Log)
}

func withDryRun(args []string, dryRun bool) []string {
	if dryRun {
		return append(args, "--dry-run")
	}
	return args
}

func startDetached(a *engine.App, args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	logf, err := os.OpenFile(a.Layout.StartLog(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = logf.Close() }()
	cmd := exec.Command(exe, append([]string{"--config", a.Layout.Config()}, args...)...)
	cmd.Stdout, cmd.Stderr = logf, logf
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
