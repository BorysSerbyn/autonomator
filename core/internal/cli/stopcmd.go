package cli

import (
	"fmt"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type StopOutput struct {
	Hook    string            `json:"routine"`
	Outcome runstatus.Outcome `json:"outcome"`
	Reason  string            `json:"reason,omitempty"`
}

func (v *StopOutput) qualify(o origin) {
	o.of(&v.Hook)
}

func newStopCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "stop <" + edge.ClockNoun + ">",
		Short: "Stop an " + edge.Noun + "'s run in progress (or waiting for its turn), or its catch-up; it's recorded as stopped",
		Long: "Asks the daemon, which runs every run, to stop it: its run going ends, what waits for its turn is dropped, " +
			"and it waits for the run to end. A stopped run is recorded as stopped, not as a failure. A catch-up (`catch-up`) is stopped as a " +
			"whole: its run ends, and the gaps it didn't run stay gaps.",
		Annotations: map[string]string{annNotReadOnly: "it stops runs"},
		Args:        cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			out, err := remoteOr(cmd, a, args, func() (StopOutput, error) { return stop(cmd, a, args[0]) })
			if err != nil {
				return err
			}
			return emit(cmd, out, fmt.Sprintf("%s: %s", out.Hook, out.Outcome))
		}),
	}
	jsonFlag(cmd.Flags(), StopOutput{})
	return served(forwarded(cmd), false)
}

func stop(cmd *cobra.Command, a *engine.App, name string) (StopOutput, error) {
	stopped, err := a.Stop(cmd.Context(), name)
	if err != nil {
		return StopOutput{}, err
	}
	return StopOutput{Hook: name, Outcome: stopped.Outcome, Reason: stopped.Reason}, nil
}
