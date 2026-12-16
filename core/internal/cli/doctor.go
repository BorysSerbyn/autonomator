package cli

import (
	"errors"
	"fmt"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func newDoctorCmd() *cobra.Command {
	var local bool
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Explain a red or yellow indicator: every problem the status has, with what fixes it",
		Long: "Lists every problem in the status, each once, on the thing that's broken, with what fixes it: the " +
			"scheduler, the backend, the data folder, sign-ins, permissions, plugins and their servers, streams, apps, " +
			"each " + edge.Noun + " that's on (its trust, its settings, its last run, gaps) and the remotes, as the scheduler " +
			"finds them after checking everything again; without the scheduler, only that it isn't running. Fails if any is an error; attention ones (a notification " +
			"waiting for me to acknowledge it, gaps to catch up) are listed as warnings and don't make it fail.",
		Annotations: readOnly(),
		Args:        cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			s, err := a.Diagnose(cmd.Context(), local)
			if err != nil {
				return err
			}
			out := views.Doctor(s)
			if wantsJSON(cmd) {
				if err := writeJSON(cmd.OutOrStdout(), out); err != nil {
					return err
				}
			} else {
				if out.OK {
					fmt.Fprintln(cmd.OutOrStdout(), "No problems found.")
				}
				for _, p := range out.Problems {
					mark := "✗"
					if p.Health != runstatus.HealthError {
						mark = "!"
					}
					fmt.Fprintf(cmd.OutOrStdout(), "%s %s\n", mark, p.Text)
					if p.Detail != "" {
						fmt.Fprintf(cmd.OutOrStdout(), "    fix: %s\n", p.Detail)
					}
				}
			}
			switch n := out.Errors(); n {
			case 0:
			case 1:
				return reported(errors.New("1 problem"))
			default:
				return reported(fmt.Errorf("%d problems", n))
			}
			return nil
		}),
	}
	jsonFlag(cmd.Flags(), views.DoctorOutput{})
	cmd.Flags().BoolVar(&local, "local", false, "check this core only, not its remotes")
	hideFromMCP(cmd, "local")
	return served(cmd, false)
}
