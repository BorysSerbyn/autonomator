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

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

func NewRoot(plugins []pluginapi.Plugin) *cobra.Command {
	root := &cobra.Command{
		Use:           product.Command,
		Short:         edge.Titles + ", each an LLM prompt or a program, run on a schedule, by hand or on a stream's events",
		Version:       product.Version,
		SilenceUsage:  true,
		SilenceErrors: false,
	}
	root.PersistentFlags().String("config", "", "config file (default: per-user config dir)")
	root.PersistentPreRun = func(cmd *cobra.Command, _ []string) { adoptLoginPath(cmd) }
	root.PersistentPostRun = func(cmd *cobra.Command, _ []string) { refreshStatus(cmd) }
	root.AddCommand(newAutomationsCmds()...)
	root.AddCommand(newVersionCmd(), newAuthCmd(), newSettingsCmd(), newMCPCmd(), newRunCmd(), newDaemonCmd(), newPathsCmd(), newUpdateCmd(), newRunsCmd(), newTemplatesCmd(), newPluginsCmd(), newStartCmd(), newStopCmd(), newScheduleCmd(), newUsageCmd(), newSetupCmd(), newNotificationsCmd(), newStatusCmd(), newServeCmd(), newEventsCmd(), newRemotesCmd(), newDoctorCmd(), newMemoryCmd(), newLoginItemsCmd(), newUninstallCmd(), newGuideCmd(), newStreamsCmd(), newAppsCmd(), newPermissionsCmd())
	root.InitDefaultHelpCmd()
	root.InitDefaultCompletionCmd()
	for name, why := range map[string]string{"help": "tool descriptions carry the help", "completion": "shell completion scripts"} {
		if c, _, err := root.Find([]string{name}); err == nil {
			notATool(c, why)
		}
	}
	root.SetContext(withPlugins(context.Background(), plugins))
	refuseRemoteNames(root)
	worded(root)
	return root
}

func worded(c *cobra.Command) {
	if run := c.RunE; run != nil {
		c.RunE = func(cmd *cobra.Command, args []string) error { return views.Worded(run(cmd, args)) }
	}
	if pre := c.PreRunE; pre != nil {
		c.PreRunE = func(cmd *cobra.Command, args []string) error { return views.Worded(pre(cmd, args)) }
	}
	if pre := c.PersistentPreRunE; pre != nil {
		c.PersistentPreRunE = func(cmd *cobra.Command, args []string) error { return views.Worded(pre(cmd, args)) }
	}
	for _, sub := range c.Commands() {
		worded(sub)
	}
}

func Main(plugins []pluginapi.Plugin) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	root := NewRoot(plugins)
	root.SetContext(withPlugins(ctx, plugins))
	return execute(root)
}

func execute(root *cobra.Command) error {
	help := root.HelpFunc()
	root.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		if !unknownSubcommand(cmd) {
			help(cmd, args)
		}
	})
	cmd, err := root.ExecuteC()
	if err == nil && unknownSubcommand(cmd) {
		err = fmt.Errorf("unknown command %q for %q", cmd.Flags().Arg(0), cmd.CommandPath())
		cmd.PrintErrln(cmd.ErrPrefix(), err.Error())
	}
	if err != nil && wantsJSON(cmd) && !errors.As(err, new(reportedError)) {
		_ = writeJSON(cmd.OutOrStdout(), ErrorOutput{Error: err.Error()})
	}
	return err
}

func unknownSubcommand(cmd *cobra.Command) bool { return !cmd.Runnable() && cmd.Flags().NArg() > 0 }

type ErrorOutput struct {
	Error string `json:"error"`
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
	if err := engine.AdoptLoginPath(path, !interactive); err != nil && interactive {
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
	a := used(cmd).take()
	if a == nil || !ranReadOnly(cmd) {
		var err error
		if a, err = loadApp(cmd); err != nil {
			return
		}
		a.OnePass()
	}
	if !ranReadOnly(cmd) {
		_ = a.Changed(time.Now())
		return
	}
	_ = a.WriteStatus(time.Now())
}
