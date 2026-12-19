package cli

import (
	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/watch"
)

func newWatchCmd() *cobra.Command {
	return lasting(&cobra.Command{
		Use:         engine.WatchCommand + " <path>...",
		Short:       "Print an event each time a file under the paths is added, changed or removed (the daemon's own stream)",
		Hidden:      true,
		Annotations: readOnly(),
		Args:        cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return watch.Print(cmd.Context(), cmd.OutOrStdout(), args, watch.Every)
		},
	})
}

func newWakesCmd() *cobra.Command {
	return lasting(&cobra.Command{
		Use:         engine.WakesCommand,
		Short:       "Print an event each time the computer wakes from sleep (the daemon's own stream)",
		Hidden:      true,
		Annotations: readOnly(),
		Args:        cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return engine.PrintWakes(cmd.Context(), cmd.OutOrStdout())
		},
	})
}

func newFollowCmd() *cobra.Command {
	var otherApps bool
	c := lasting(&cobra.Command{
		Use:         engine.FollowCommand + " <destination> <command>",
		Short:       "Print an event for each thing a remote publishes and each change in its session (the daemon's own stream)",
		Hidden:      true,
		Annotations: readOnly(),
		Args:        cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return engine.Follow(cmd.Context(), cmd.OutOrStdout(), args[0], args[1], otherApps)
		},
	})
	c.Flags().BoolVar(&otherApps, "other-apps", false, "Follow it when it runs another app built on the same engine")
	return c
}
