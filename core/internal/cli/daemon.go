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
	return lasting(&cobra.Command{
		Use:   "daemon",
		Short: "Run " + edge.ClockNouns + " on their schedules and " + edge.EventNouns + " on streams' events (what starts at login)",
		Long: "Runs in the foreground and checks every 30s for due " + edge.ClockNouns + ". Config, settings and " + edge.Noun + " " +
			"files are read again within seconds of changing, so changes apply without a restart. Only one daemon runs at a time.",
		Args: cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return a.Daemon(ctx, servingMCP(&autonomatorServer{root: cmd.Root(), exe: exe, configPath: a.Layout.Config()}))
		}),
	})
}
