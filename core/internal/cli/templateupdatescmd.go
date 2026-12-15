package cli

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/store"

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
		Long: "Lists each " + edge.Noun + ", stream and app installed from a template whose content changed since " +
			"(a newer app shipped another): its installed and new versions (a template's version is for reading; " +
			"its content tells whether it changed), what changed, and whether I edited my copy (edited: yes, no, or " +
			"unknown for one installed before installs were recorded). blocked says why one can't be overridden; " +
			"with, the stream overridden with the " + edge.EventNoun + " listening to it. A change I chose not to take (`templates skip`) is listed " +
			"only with --all. The app offers these in a window after it updates.",
		Args: cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			ups, err := a.TemplateUpdates(all)
			if err != nil {
				return err
			}
			warnTemplates(cmd)
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), ups)
			}
			out := cmd.OutOrStdout()
			if len(ups) == 0 {
				fmt.Fprintln(out, "Everything installed from a template is up to date with it.")
				return nil
			}
			tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "NAME\tKIND\tTEMPLATE\tINSTALLED\tNEW\tEDITED\tNOTE")
			for _, u := range ups {
				var note []string
				if u.Skipped {
					note = append(note, "not taken")
				}
				if u.Blocked != "" {
					note = append(note, u.Blocked)
				}
				if len(u.With) > 0 {
					note = append(note, "with "+strings.Join(u.With, ", "))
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
	jsonFlag(cmd.Flags(), []engine.TemplateUpdate{})
	return cmd
}

func restOffered(a *engine.App, names []string) ([]string, error) {
	ups, err := a.TemplateUpdates(false)
	if err != nil {
		return nil, err
	}
	taken := map[string]bool{}
	for _, u := range ups {
		if slices.Contains(names, u.Name) {
			taken[u.Name] = true
			for _, w := range u.With {
				taken[w] = true
			}
		}
	}
	var rest []string
	for _, u := range ups {
		if !taken[u.Name] && u.Blocked == "" {
			rest = append(rest, u.Name)
		}
	}
	return rest, nil
}

func pickUpdates(a *engine.App, names []string, all bool) ([]string, error) {
	switch {
	case all && len(names) > 0:
		return nil, errors.New("name some, or --all, not both")
	case !all && len(names) == 0:
		return nil, errors.New("name what to override, or --all")
	case len(names) > 0:
		return names, nil
	}
	ups, err := a.TemplateUpdates(false)
	if err != nil {
		return nil, err
	}
	for _, u := range ups {
		if u.Blocked == "" {
			names = append(names, u.Name)
		}
	}
	return names, nil
}

func newTemplatesOverrideCmd() *cobra.Command {
	var all, skipRest bool
	cmd := &cobra.Command{
		Use:   "override [<name>...]",
		Short: "Replace what I installed from a template with its new version (`templates outdated` lists them)",
		Long: "Replaces each named " + edge.Noun + ", stream or app with its template's new version, filled in with " +
			"my parameter values (a new parameter takes its default), built again when it ships as source. Its name, " +
			"settings (on or off, schedule, parameter values) and memories are kept; my edits to it are not. One I " +
			"trusted stays trusted (choosing it is trusting the new version); one I hadn't stays untrusted. A " + edge.EventNoun + "'s " +
			"stream whose template changed too is overridden with it, first. --all overrides every one offered " +
			"(not those I chose not to take, nor blocked ones). --skip-rest then leaves every other one offered as it is, " +
			"as `templates skip` does, once all of those named were overridden.",
		Args: cobra.ArbitraryArgs,
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			names, err := pickUpdates(a, args, all)
			if err != nil {
				return err
			}
			if len(names) == 0 {
				return emit(cmd, OverrideOutput{Overridden: []engine.Overridden{}}, "Nothing to override.")
			}
			var rest []string
			if skipRest {
				if rest, err = restOffered(a, names); err != nil {
					return err
				}
			}
			done, err := a.OverrideFromTemplates(cmd.Context(), store.Writers(), names, cmd.ErrOrStderr())
			out := OverrideOutput{Overridden: done}
			if out.Overridden == nil {
				out.Overridden = []engine.Overridden{}
			}
			var text strings.Builder
			for _, o := range done {
				fmt.Fprintf(&text, "Overrode the %s %s", o.Kind, o.Name)
				if o.Version != "" {
					fmt.Fprintf(&text, " with version %s", o.Version)
				}
				if o.Trusted {
					text.WriteString(", still trusted.\n")
				} else {
					text.WriteString(", not trusted.\n")
				}
			}
			if err == nil && len(rest) > 0 {
				if err = a.SkipTemplateUpdates(rest); err == nil {
					out.Skipped = rest
					fmt.Fprintf(&text, "Left as they are: %s.\n", strings.Join(rest, ", "))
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
	return notATool(cmd, "overriding replaces my "+edge.Nouns+"' and streams' files (and code) and keeps their trust: it's mine, in the app's window or a terminal")
}

func newTemplatesSkipCmd() *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:   "skip [<name>...]",
		Short: "Leave what I installed from a template as it is: its template's change isn't offered again, a later one is",
		Args:  cobra.ArbitraryArgs,
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			names := args
			if all {
				if len(args) > 0 {
					return errors.New("name some, or --all, not both")
				}
				ups, err := a.TemplateUpdates(false)
				if err != nil {
					return err
				}
				for _, u := range ups {
					names = append(names, u.Name)
				}
			} else if len(names) == 0 {
				return errors.New("name what to leave as it is, or --all")
			}
			if err := a.SkipTemplateUpdates(names); err != nil {
				return err
			}
			if len(names) == 0 {
				return emit(cmd, SkipOutput{Skipped: []string{}}, "Nothing offered.")
			}
			return emit(cmd, SkipOutput{Skipped: names}, "Left as they are: "+strings.Join(names, ", ")+".")
		}),
	}
	cmd.Flags().BoolVar(&all, "all", false, "every one offered")
	jsonFlag(cmd.Flags(), SkipOutput{})
	return cmd
}
