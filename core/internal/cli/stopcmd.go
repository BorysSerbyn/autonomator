package cli

import (
	"fmt"
	"strings"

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
	var all bool
	cmd := &cobra.Command{
		Use:   "stop <" + edge.ClockNoun + ">",
		Short: "Stop an " + edge.Noun + "'s run in progress, or the next one waiting for its turn, or its catch-up; it's recorded as stopped",
		Long: "Asks the daemon, which runs every run, to stop one: the run going ends, and it waits for that; if none is going, the next one that " +
			"waits for its turn is taken out of the queue. Name a run instead (`" + edge.ClockNoun + "/id`, as `runs` lists it) to stop that one, going or waiting, " +
			"and give --all for every one. A stopped run is recorded as stopped, not as a failure. A catch-up (`catch-up`) is stopped as a " +
			"whole: its run ends, and the gaps it didn't run stay gaps.",
		Args: cobra.ExactArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			out, err := remoteOr(cmd, client, args, func() (StopOutput, error) { return stop(cmd, client, args[0], all) })
			if err != nil {
				return err
			}
			return emit(cmd, out, fmt.Sprintf("%s: %s", out.Hook, out.Outcome))
		}),
	}
	cmd.Flags().BoolVar(&all, "all", false, "stop the run going and every one that waits for its turn")
	jsonFlag(cmd.Flags(), StopOutput{})
	return mcpTool(served(forwarded(cmd), false))
}

func stop(cmd *cobra.Command, client *engine.Client, name string, all bool) (StopOutput, error) {
	stopped, err := client.Stop(cmd.Context(), name, all)
	if err != nil {
		return StopOutput{}, err
	}
	hook, _, _ := strings.Cut(name, "/")
	return StopOutput{Hook: hook, Outcome: stopped.Outcome, Reason: stopped.Reason}, nil
}
