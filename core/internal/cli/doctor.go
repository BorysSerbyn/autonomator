package cli

import (
	"errors"
	"fmt"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
)

func newDoctorCmd() *cobra.Command {
	var local bool
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Explain a red indicator: check the scheduler, enabled " + edge.ClockNouns + ", their plugins and last runs",
		Long: "Checks what can make the status red, without calling the model or any tool: the scheduler is " +
			"running; each enabled " + edge.ClockNoun + " loads, its settings resolve, its folder exists, it's trusted, its " +
			"servers connect (signed in) and offer its tools, its model's provider is set up (the local " +
			"server answers and has the model) or, for a program, its secrets are stored; and its last run didn't fail. " + edge.ClockTitles + " on events that are on " +
			"too: and their streams are there, trusted and working. Each problem comes " +
			"with what fixes it. Fails if there are any. Notifications waiting for me to acknowledge them " +
			"(health attention) are listed as warnings: they don't make it fail.",
		Annotations: readOnly(),
		Args:        cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			out := views.Doctor(a.Diagnose(cmd.Context(), time.Now(), local))
			if wantsJSON(cmd) {
				if err := writeJSON(cmd.OutOrStdout(), out); err != nil {
					return err
				}
			} else {
				if out.OK {
					fmt.Fprintln(cmd.OutOrStdout(), "No problems found.")
				}
				for _, f := range out.Findings {
					mark := "✗"
					if f.Warning {
						mark = "!"
					}
					fmt.Fprintf(cmd.OutOrStdout(), "%s %s (%s): %s\n", mark, f.Subject, f.Area, f.Text)
					if f.Fix != "" {
						fmt.Fprintf(cmd.OutOrStdout(), "    fix: %s\n", f.Fix)
					}
				}
			}
			switch n := out.Problems(); n {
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
