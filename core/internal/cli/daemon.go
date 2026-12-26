package cli

import (
	"os"
	"os/signal"
	"syscall"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
)

func newDaemonCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "daemon",
		Short: "Run " + edge.ClockNouns + " on their schedules and " + edge.EventNouns + " on streams' events (what starts at login)",
		Long: "Runs in the foreground and checks every 30s for due " + edge.ClockNouns + ". The config file and " + edge.Noun + " " +
			"files are read again within seconds of changing, so changes apply without a restart. Only one daemon runs at a time.",
		Args: cobra.NoArgs,
		RunE: given(daemonsApp, func(cmd *cobra.Command, a *engine.App, _ []string) error {
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return a.Daemon(ctx, servingMCP(cmd.Root(), exe, a.Layout.Config()))
		}),
	}
}

func daemonsApp(l engine.Layout) *engine.App { return engine.NewApp(l, secretStore(l.Config())) }
