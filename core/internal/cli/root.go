package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

func NewRoot(plugins []pluginapi.Plugin) *cobra.Command {
	root := &cobra.Command{
		Use:           product.Command,
		Short:         "Routines on a schedule and hooks on events, each an LLM prompt or a program",
		Version:       product.Version,
		SilenceUsage:  true,
		SilenceErrors: false,
	}
	root.PersistentFlags().String("config", "", "config file (default: per-user config dir)")
	root.PersistentPreRun = func(cmd *cobra.Command, _ []string) { adoptLoginPath(cmd) }
	root.PersistentPostRun = func(cmd *cobra.Command, _ []string) { refreshStatus(cmd) }
	root.AddCommand(newVersionCmd(), newAuthCmd(), newSettingsCmd(), newMCPCmd(), newRunCmd(), newDaemonCmd(), newRoutinesCmd(), newPathsCmd(), newUpdateCmd(), newRunsCmd(), newTemplatesCmd(), newPluginsCmd(), newStartCmd(), newStopCmd(), newScheduleCmd(), newUsageCmd(), newSetupCmd(), newNotificationsCmd(), newStatusCmd(), newServeCmd(), newRemotesCmd(), newDoctorCmd(), newMemoryCmd(), newLoginItemsCmd(), newUninstallCmd(), newGuideCmd(), newHooksCmd(), newStreamsCmd(), formerStreamsCmd(), newPermissionsCmd())
	root.SetContext(withPlugins(context.Background(), plugins))
	refuseRemoteNames(root)
	return root
}

func Main(plugins []pluginapi.Plugin) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	root := NewRoot(plugins)
	root.SetContext(withPlugins(ctx, plugins))
	return execute(root)
}

func execute(root *cobra.Command) error {
	cmd, err := root.ExecuteC()
	if err != nil && wantsJSON(cmd) && !errors.As(err, new(reportedError)) {
		_ = writeJSON(cmd.OutOrStdout(), ErrorOutput{Error: err.Error()})
	}
	return err
}

type ErrorOutput struct {
	Error string `json:"error"`
}

type reportedError struct{ error }

func (e reportedError) Unwrap() error { return e.error }

func reported(err error) error { return reportedError{err} }

func wantsJSON(cmd *cobra.Command) bool {
	if cmd == nil {
		return false
	}
	on, err := cmd.Flags().GetBool("json")
	return err == nil && on
}

var useLoginPath = true

func adoptLoginPath(cmd *cobra.Command) {
	if !useLoginPath || cmd.Name() == "daemon" {
		return
	}
	path, err := configPath(cmd)
	if err != nil {
		return
	}
	interactive := isTerminal(os.Stdin)
	if err := sysenv.UseSavedLoginShellPath(engine.LayoutOf(path).LoginPath(), !interactive); err != nil && interactive {
		fmt.Fprintln(os.Stderr, "warning: login shell PATH:", err)
	}
}

func refreshStatus(cmd *cobra.Command) {
	path := strings.TrimPrefix(cmd.CommandPath(), cmd.Root().Name()+" ")
	if isReadOnly(cmd) && path != "usage" {
		return
	}
	if path == "usage statusline" {
		return
	}
	cfg, err := configPath(cmd)
	if err != nil {
		return
	}
	if _, err := os.Stat(filepath.Dir(cfg)); err != nil {
		return
	}
	a, err := loadApp(cmd)
	if err != nil {
		return
	}
	if !ranReadOnly(cmd) {
		_ = a.Changed(time.Now())
	}
	left, err := a.SetupLeft()
	if err != nil {
		return
	}
	_ = runstatus.SetSetup(a.Layout.RunStatus(), left, time.Now())
}
