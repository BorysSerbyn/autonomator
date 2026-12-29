package cli

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

type SkipOutput struct {
	Skipped []string `json:"skipped"`
}

type OverrideOutput struct {
	Overridden []engine.Overridden `json:"overridden"`
	Skipped    []string            `json:"skipped,omitempty" desc:"Skipped are those left as they are, with --skip-rest."`
}

func newTemplatesOutdatedCmd() *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:         "outdated",
		Annotations: readOnly(),
		Short:       "List what I installed from a template that has changed since (--all: changes I didn't take too)",
		Long: "Lists each " + edge.Noun + ", stream, app, plugin and dataset installed from a template whose content changed since " +
			"(a newer app shipped another): its installed and new versions (a template's version is for reading; " +
			"its content tells whether it changed), what changed, and whether I edited my copy (edited: yes, no, or " +
			"unknown for one installed before installs were recorded). blocked says why one can't be overridden; " +
			"with, what's overridden with it: everything it brings whose template changed too. Where a plugin and a dataset have one name, " +
			"its id tells them apart (plugin:cogsworth), for `templates override` and `templates skip` too. A change I chose not to take (`templates skip`) is listed " +
			"only with --all. The app offers these in a window after it updates.",
		Args: cobra.NoArgs,
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, _ []string) error {
			ups, err := client.TemplateUpdates(cmd.Context(), all)
			if err != nil {
				return err
			}
			warnTemplates(cmd)
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), views.TemplateUpdates(ups))
			}
			out := cmd.OutOrStdout()
			if len(ups) == 0 {
				fmt.Fprintln(out, "Everything installed from a template is up to date with it.")
				return nil
			}
			tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "NAME\tKIND\tTEMPLATE\tINSTALLED\tNEW\tEDITED\tNOTE")
			for _, u := range views.TemplateUpdates(ups) {
				var note []string
				if u.Skipped {
					note = append(note, "not taken")
				}
				if u.Blocked != "" {
					note = append(note, u.Blocked)
				}
				if u.WithText != "" {
					note = append(note, u.WithText)
				}
				if u.Changes != "" {
					note = append(note, oneLine(u.Changes, 60))
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", u.Name, u.Kind, u.Template, orDash(u.InstalledVersion),
					orDash(u.Version), u.Edited, orDash(strings.Join(note, "; ")))
			}
			_ = tw.Flush()
			fmt.Fprintln(out, "\nOverride: "+product.Command+" templates override <name>... (or --all); leave as they are: "+
				product.Command+" templates skip <name>... (or --all)")
			return nil
		}),
	}
	cmd.Flags().BoolVar(&all, "all", false, "include changes I chose not to take")
	jsonFlag(cmd.Flags(), []views.TemplateUpdate{})
	return cmd
}

func restOffered(cmd *cobra.Command, client *engine.Client, names []string) ([]string, error) {
	ups, err := client.TemplateUpdates(cmd.Context(), false)
	if err != nil {
		return nil, err
	}
	taken := map[string]bool{}
	for _, u := range ups {
		if slices.Contains(names, u.Name) || slices.Contains(names, u.ID) {
			taken[u.ID] = true
			for _, w := range u.With {
				taken[w] = true
			}
		}
	}
	var rest []string
	for _, u := range ups {
		if !taken[u.ID] && u.Blocked == "" {
			rest = append(rest, u.ID)
		}
	}
	return rest, nil
}

func pickUpdates(cmd *cobra.Command, client *engine.Client, names []string, all bool) ([]string, error) {
	switch {
	case all && len(names) > 0:
		return nil, errors.New("name some, or --all, not both")
	case !all && len(names) == 0:
		return nil, errors.New("name what to override, or --all")
	case len(names) > 0:
		return names, nil
	}
	ups, err := client.TemplateUpdates(cmd.Context(), false)
	if err != nil {
		return nil, err
	}
	for _, u := range ups {
		if u.Blocked == "" {
			names = append(names, u.ID)
		}
	}
	return names, nil
}

func newTemplatesOverrideCmd() *cobra.Command {
	var all, skipRest bool
	cmd := &cobra.Command{
		Use:   "override [<name>...]",
		Short: "Replace what I installed from a template with its new version (`templates outdated` lists them)",
		Long: "Replaces each named " + edge.Noun + ", stream, app, plugin or dataset with its template's new version, filled in with " +
			"my parameter values (a new parameter takes its default), built again when it ships as source. Its name, " +
			"settings (on or off, schedule, parameter values) and memories are kept; my edits to it are not. One I " +
			"trusted stays trusted (choosing it is trusting the new version); one I hadn't stays untrusted. What it " +
			"brings whose template changed too is overridden with it, first, and what its new version needs that isn't there is installed, " +
			"untrusted. A trusted plugin's new version is tried first, as `plugins add` does; a dataset's files are never deleted, and a " +
			"trusted dataset with a new version converts them, while what uses it waits. --all overrides every one offered " +
			"(not those I chose not to take, nor blocked ones). --skip-rest then leaves every other one offered as it is, " +
			"as `templates skip` does, once all of those named were overridden.",
		Args: cobra.ArbitraryArgs,
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			names, err := pickUpdates(cmd, client, args, all)
			if err != nil {
				return err
			}
			if len(names) == 0 {
				return emit(cmd, OverrideOutput{Overridden: []engine.Overridden{}}, "Nothing to override.")
			}
			var rest []string
			if skipRest {
				if rest, err = restOffered(cmd, client, names); err != nil {
					return err
				}
			}
			done, err := client.OverrideFromTemplates(cmd.Context(), names, cmd.ErrOrStderr())
			out := OverrideOutput{Overridden: done}
			if out.Overridden == nil {
				out.Overridden = []engine.Overridden{}
			}
			var text strings.Builder
			for _, o := range done {
				did := "Overrode"
				if o.Added {
					did = "Installed"
				}
				fmt.Fprintf(&text, "%s the %s %s", did, o.Kind, o.Name)
				if o.Version != "" {
					fmt.Fprintf(&text, " with version %s", o.Version)
				}
				switch {
				case o.Trusted:
					text.WriteString(", still trusted.\n")
				case o.Added:
					text.WriteString(", which it needs now, not trusted.\n")
				default:
					text.WriteString(", not trusted.\n")
				}
			}
			if err == nil && len(rest) > 0 {
				if out.Skipped, err = client.SkipTemplateUpdates(rest); err == nil {
					fmt.Fprintf(&text, "Left as they are: %s.\n", views.Installs(rest))
				}
			}
			if err != nil {
				if len(done) > 0 {
					fmt.Fprint(cmd.OutOrStdout(), text.String())
				}
				return err
			}
			return emit(cmd, out, strings.TrimSuffix(text.String(), "\n"))
		}),
	}
	cmd.Flags().BoolVar(&all, "all", false, "override every one offered")
	cmd.Flags().BoolVar(&skipRest, "skip-rest", false, "leave every other one offered as it is (as `templates skip`)")
	jsonFlag(cmd.Flags(), OverrideOutput{})
	return cmd
}

func newTemplatesSkipCmd() *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:   "skip [<name>...]",
		Short: "Leave what I installed from a template as it is: its template's change isn't offered again, a later one is",
		Args:  cobra.ArbitraryArgs,
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			names := args
			if all {
				if len(args) > 0 {
					return errors.New("name some, or --all, not both")
				}
				ups, err := client.TemplateUpdates(cmd.Context(), false)
				if err != nil {
					return err
				}
				for _, u := range ups {
					names = append(names, u.ID)
				}
			} else if len(names) == 0 {
				return errors.New("name what to leave as it is, or --all")
			}
			skipped, err := client.SkipTemplateUpdates(names)
			if err != nil {
				return err
			}
			if len(skipped) == 0 {
				return emit(cmd, SkipOutput{Skipped: skipped}, "Nothing offered.")
			}
			return emit(cmd, SkipOutput{Skipped: skipped}, "Left as they are: "+views.Installs(skipped)+".")
		}),
	}
	cmd.Flags().BoolVar(&all, "all", false, "every one offered")
	jsonFlag(cmd.Flags(), SkipOutput{})
	return cmd
}
