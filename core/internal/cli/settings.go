package cli

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func openSettings(cmd *cobra.Command) (engine.SettingsFile, error) {
	path, err := configPath(cmd)
	if err != nil {
		return engine.SettingsFile{}, err
	}
	_ = engine.Migrate(path, secretStore(path))
	return engine.OpenSettings(path), nil
}

func warnSkipped(cmd *cobra.Command, skipped []installation.Broken) {
	for _, b := range skipped {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: skipping %v\n", views.Worded(b))
	}
}

func changeSetting(cmd *cobra.Command, change func(engine.SettingsFile) (settings.State, []installation.Broken, error)) error {
	f, err := openSettings(cmd)
	if err != nil {
		return err
	}
	s, skipped, err := change(f)
	warnSkipped(cmd, skipped)
	if err != nil {
		return err
	}
	return printState(cmd, s)
}

func settingChanged(cmd *cobra.Command) func(engine.SettingChange, error) error {
	return func(c engine.SettingChange, err error) error {
		for _, s := range c.Skipped {
			fmt.Fprintf(cmd.ErrOrStderr(), "warning: skipping %s\n", s)
		}
		if err != nil {
			return err
		}
		return printState(cmd, c.State)
	}
}

func newSettingsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "settings",
		Short: "Read and change settings (see contracts/settings.schema.json)",
	}
	var scope, hook string

	list := &cobra.Command{
		Use:         "list",
		Annotations: readOnly(),
		Short:       "List every setting with its value, default and description",
		Args:        cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !slices.Contains(settingScopes, scope) {
				return fmt.Errorf("unknown --scope %q: %s", scope, strings.Join(settingScopes, ", "))
			}
			if hook != "" && cmd.Flags().Changed("scope") {
				return errors.New("--" + edge.ClockNoun + " already picks one " + edge.Noun + "'s settings: leave out --scope")
			}
			f, err := openSettings(cmd)
			if err != nil {
				return err
			}
			all, skipped, err := f.List(scope)
			warnSkipped(cmd, skipped)
			if err != nil {
				return err
			}
			if hook != "" {
				a, err := loadApp(cmd)
				if err != nil {
					return err
				}
				x, err := a.Installation(engine.Hooks, hook)
				if err != nil {
					return err
				}
				own := x.Settings()
				all = slices.DeleteFunc(all, func(s settings.State) bool {
					return !slices.ContainsFunc(own, func(d settings.Setting) bool { return d.Key == s.Key })
				})
			}
			for i := range all {
				all[i].Description = views.Describe(all[i].Description)
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), all)
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "KEY\tVALUE\tDEFAULT\tDESCRIPTION")
			for _, s := range all {
				def := ""
				if !s.IsDefault {
					def = format(s.Default, s.Setting)
				}
				desc := s.Description
				if s.NotImplemented {
					desc = notImplemented + " " + desc
				}
				if s.Inactive != "" {
					desc = "[" + s.Inactive + "] " + desc
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", s.Key, format(s.Value, s.Setting), def, desc)
			}
			return tw.Flush()
		},
	}
	list.Flags().StringVar(&scope, "scope", "all", "all, app (app-wide settings), "+edge.ClockNouns+" (each "+edge.ClockNoun+"'s), "+edge.EventNouns+" (each "+edge.EventNoun+"'s) or streams (each stream's)")
	list.Flags().StringVar(&hook, edge.ClockNoun, "", "only this "+edge.Noun+"'s settings")
	get := &cobra.Command{
		Use:         "get <key>",
		Annotations: readOnly(),
		Short:       "Print one setting's value",
		Args:        cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return changeSetting(cmd, func(f engine.SettingsFile) (settings.State, []installation.Broken, error) { return f.Get(args[0]) })
		},
	}
	set := &cobra.Command{
		Use:     "set <key> <value>",
		Short:   "Change a setting (validated against its type and limits)",
		Example: "  " + product.Command + " settings set llm.backend claude-code\n  " + product.Command + " settings set " + edge.ClockNouns + ".standup.enabled false",
		Args:    cobra.ExactArgs(2),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			return settingChanged(cmd)(a.ChangeSetting(args[0], args[1], false))
		}),
	}
	reset := &cobra.Command{
		Use:   "reset <key>",
		Short: "Remove an override so the default applies",
		Args:  cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			return settingChanged(cmd)(a.ChangeSetting(args[0], "", true))
		}),
	}
	jsonFlag(cmd.PersistentFlags(), settings.State{})
	jsonFlag(list.Flags(), []settings.State{})
	cmd.AddCommand(list, get, set, reset)
	return cmd
}

const notImplemented = "[not implemented]"

func printState(cmd *cobra.Command, s settings.State) error {
	s.Description = views.Describe(s.Description)
	if s.NotImplemented {
		fmt.Fprintf(cmd.ErrOrStderr(), "note: %s is %s yet; it has no effect\n", s.Key, notImplemented)
	}
	return emit(cmd, s, s.Key+" = "+format(s.Value, s.Setting))
}

func format(v any, s settings.Setting) string {
	if v == nil {
		return "(not set)"
	}
	if s.Type == settings.TypePercent {
		return fmt.Sprintf("%g%%", v)
	}
	return fmt.Sprint(v)
}

var settingScopes = []string{"all", "app", automations.Scheduled.Section, automations.OnEvents.Section, engine.Streams.Name()}
