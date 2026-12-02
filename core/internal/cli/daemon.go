package cli

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
)

func newDaemonCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "daemon",
		Short: "Run routines on their schedules (started at login by the scheduler LaunchAgent)",
		Long: "Runs in the foreground and checks every 30s for due routines. Config, settings and routine " +
			"files are re-read on every check, so changes apply without a restart. Only one daemon runs at a time.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			// The data folder of an install made under the app's former name
			// that the installer couldn't move (on Windows, a file in it was
			// still open) is moved before the scheduler opens anything in it.
			if path, _ := cmd.Flags().GetString("config"); path == "" {
				if s := engine.MigrateData(); s.Did != "" {
					fmt.Fprintln(cmd.ErrOrStderr(), "migrate:", s.Did)
				}
			}
			return withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
				ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
				defer stop()
				ctx, done := daemonContext(ctx, a)
				defer done()
				return a.Daemon(ctx)
			})(cmd, args)
		},
	}
}
