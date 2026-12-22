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
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func printSetting(cmd *cobra.Command) func(engine.SettingChange, error) error {
	return func(c engine.SettingChange, err error) error {
		warnBroken(cmd, c.Broken)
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
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			if !slices.Contains(settingScopes, scope) {
				return fmt.Errorf("unknown --scope %q: %s", scope, strings.Join(settingScopes, ", "))
			}
			if hook != "" && cmd.Flags().Changed("scope") {
				return errors.New("--" + edge.ClockNoun + " already picks one " + edge.Noun + "'s settings: leave out --scope")
			}
			ask, of := a.ListSettings, scope
			if hook != "" {
				ask, of = a.ListSettingsOf, hook
			}
			found, err := ask(of)
			warnBroken(cmd, found.Broken)
			if err != nil {
				return err
			}
			all := found.States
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
		}),
	}
	list.Flags().StringVar(&scope, "scope", "all", "all, app (app-wide settings), "+edge.ClockNouns+" (each "+edge.ClockNoun+"'s), "+edge.EventNouns+" (each "+edge.EventNoun+"'s) or streams (each stream's)")
	list.Flags().StringVar(&hook, edge.ClockNoun, "", "only this "+edge.Noun+"'s settings")
	get := &cobra.Command{
		Use:         "get <key>",
		Annotations: readOnly(),
		Short:       "Print one setting's value",
		Args:        cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			return printSetting(cmd)(a.GetSetting(args[0]))
		}),
	}
	set := &cobra.Command{
		Use:     "set <key> <value>",
		Short:   "Change a setting (validated against its type and limits)",
		Example: "  " + product.Command + " settings set llm.backend claude-code\n  " + product.Command + " settings set " + edge.ClockNouns + ".standup.enabled false",
		Args:    cobra.ExactArgs(2),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			return printSetting(cmd)(a.ChangeSetting(args[0], args[1], false))
		}),
	}
	reset := &cobra.Command{
		Use:   "reset <key>",
		Short: "Remove an override so the default applies",
		Args:  cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			return printSetting(cmd)(a.ChangeSetting(args[0], "", true))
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
