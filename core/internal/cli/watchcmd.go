package cli

import (
	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/watch"
)

func newWatchCmd() *cobra.Command {
	return notATool(lasting(&cobra.Command{
		Use:         engine.WatchCommand + " <path>...",
		Short:       "Print an event each time a file under the paths is added, changed or removed (the scheduler's own stream)",
		Hidden:      true,
		Annotations: readOnly(),
		Args:        cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return watch.Print(cmd.Context(), cmd.OutOrStdout(), args, watch.Every)
		},
	}), "the scheduler runs it as a stream of its own")
}
