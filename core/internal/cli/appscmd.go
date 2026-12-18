package cli

import (
	"cmp"
	"errors"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/store"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

type ExternalAppOpenOutput struct {
	App string `json:"app" desc:"App is the app now running: it was, or its start script opened it (else the command fails)."`
}

func newAppsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "apps",
		Short: "Apps: software outside " + product.Command + " that its " + edge.Nouns + " and streams depend on",
		Long: "An app is described by its app.yaml: the scripts that say whether it's running, open it and quit it. It's added from " +
			"that file, and its scripts run only once trusted. How to write one: `" + product.Command + " guide apps`.",
	}
	cmd.AddCommand(newAppsListCmd(), newAppsShowCmd(), newAppsAddCmd(false), newAppsAddCmd(true), newAppsDeleteCmd(), newAppsTrustCmd(), newAppsOpenCmd())
	return cmd
}

func newAppsListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:         "list",
		Short:       "List apps: whether each is running, and trust",
		Annotations: readOnly(),
		Args:        cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			ds, broken, err := a.ExternalApps()
			if err != nil {
				return err
			}
			warnBroken(cmd, broken)
			names := make([]string, len(ds))
			for i, d := range ds {
				names[i] = d.Name
			}
			facts, err := a.AppViews(names)
			if err != nil {
				return err
			}
			rows := views.Apps(facts)
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), rows)
			}
			out := cmd.OutOrStdout()
			if len(rows) == 0 {
				fmt.Fprintf(out, "No apps. Add one with `%s apps add <name> --from <folder>/%s` (`%s guide apps`).\n",
					product.Command, store.AppFile, product.Command)
				return nil
			}
			tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "NAME\tRUNNING\tTRUSTED\tNEEDED BY\tHELD BY")
			for _, d := range rows {
				fmt.Fprintf(tw, "%s\t%s\t%v\t%s\t%s\n", d.Name, runningCell(d), d.Trusted, cmp.Or(dependentsText(d.Dependents), "-"),
					cmp.Or(strings.Join(d.HeldBy, ", "), "-"))
			}
			return tw.Flush()
		}),
	}
	jsonFlag(cmd.Flags(), []views.AppView{})
	return cmd
}

func newAppsShowCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:         "show <app>",
		Short:       "Show an app: its app.yaml, whether it's running, and trust",
		Annotations: readOnly(),
		Args:        cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			d, err := a.FindExternalApp(args[0])
			if err != nil {
				return err
			}
			facts, err := a.AppViews([]string{d.Name})
			if err != nil {
				return err
			}
			out := views.App(facts[0])
			out.Source = d.Source
			text := fmt.Sprintf("%s (%s)\n  running   %s\n  trusted   %v\n  used by   %s\n", out.Name, out.Path, out.RunningText,
				out.Trusted, cmp.Or(dependentsText(out.Dependents), "-"))
			if len(out.HeldBy) > 0 {
				text += "  held by   " + strings.Join(out.HeldBy, ", ") + "\n"
			}
			if out.Untrusted != "" {
				text += "  untrusted " + out.Untrusted + "\n"
			}
			if out.ReopenFailed != "" {
				text += "  problem   " + out.ReopenFailed + "\n"
			}
			if out.ReopenFix != "" {
				text += "  fix       " + out.ReopenFix + "\n"
			}
			return emit(cmd, out, text+"\n"+strings.TrimRight(out.Source, "\n"))
		}),
	}
	jsonFlag(cmd.Flags(), views.AppView{})
	return cmd
}

func newAppsAddCmd(update bool) *cobra.Command {
	var from string
	use, short := "add <app>", "Add an app from its app.yaml (its scripts beside it); its scripts run once trusted"
	if update {
		use, short = "update <app>", "Replace an app's copy from its app.yaml; a changed one needs trusting again"
	}
	cmd := &cobra.Command{
		Use:   use,
		Short: short,
		Long: "--from is the app's description file, app.yaml: it and the running, start and stop scripts it names are copied into the " +
			"app's apps folder, and those copies are what run, only once trusted (`" + product.Command +
			" apps trust <app>`). Only you add an app, from a terminal.",
		Example: "  " + product.Command + " apps add photos --from ./photos/app.yaml",
		Args:    cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			name := args[0]
			if from == "" || from == "-" {
				return errors.New("an app is added from its description file's path (--from <path>/" + store.AppFile + "), in a terminal")
			}
			path, err := a.AddExternalApp(store.Writers(), name, from, update)
			if err != nil {
				return err
			}
			out := Change{Name: name, Path: path}
			if !update {
				return emit(cmd, out, fmt.Sprintf("Added the app %s (%s), not trusted: trust it with %s apps trust %s",
					name, path, product.Command, name))
			}
			text := fmt.Sprintf("Updated the app %s (%s).", name, path)
			if v, err := a.AppView(name); err == nil && !v.Untrusted.IsZero() {
				text += " It isn't trusted: " + views.Say(v.Untrusted)
			}
			return emit(cmd, out, text)
		}),
	}
	cmd.Flags().StringVar(&from, "from", "", "the app's description file, with its scripts beside it")
	hideFromMCP(cmd, "from")
	jsonFlag(cmd.Flags(), Change{})
	return notATool(cmd, "adding or changing an app is mine: its scripts run code, added from its file's path in a terminal")
}

func newAppsDeleteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <app>",
		Short: "Delete an app: its copy and trust",
		Args:  cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			d, err := a.Delete(store.Writers(), engine.Apps, args[0])
			if err != nil {
				return err
			}
			return emit(cmd, Change{Name: args[0], Path: d.Path}, views.Say(d.Text))
		}),
	}
	jsonFlag(cmd.Flags(), Change{})
	return cmd
}

func newAppsTrustCmd() *cobra.Command {
	var yes, check bool
	cmd := &cobra.Command{
		Use:   "trust <app>",
		Short: "Review an app's scripts, and trust them to run",
		Long: "Shows its running, start and stop scripts (their checksums) and what changed since you last " +
			"trusted it, then asks. Another script or a changed app.yaml takes the trust away.",
		Args: cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			x, err := a.Installation(engine.Apps, args[0])
			if err != nil {
				return err
			}
			r, err := a.ReviewTrust(x)
			if err != nil {
				return err
			}
			view := func() (any, error) {
				v, err := a.AppView(x.Name())
				return views.App(v), err
			}
			return trustFlow(cmd, a, x, r, trusting{yes: yes, check: check, what: "'s scripts to run", view: view,
				describe: func() error {
					v, err := a.AppView(x.Name())
					if err == nil && !wantsJSON(cmd) {
						describeExternalApp(cmd, views.App(v))
					}
					return err
				}})
		}),
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "don't ask (after reviewing it)")
	cmd.Flags().BoolVar(&check, "check", false, "only show what it runs and what changed; trust nothing")
	cmd.MarkFlagsMutuallyExclusive("check", "yes")
	cmd.Annotations = map[string]string{annReadOnlyWith: "check"}
	jsonFlag(cmd.Flags(), views.AppView{})
	return notATool(cmd, "trusting an app is my decision, after reviewing the scripts it runs")
}

func newAppsOpenCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "open <app>",
		Short: "Open an app with its start script, unless it's running, and wait for it",
		Long: "The daemon keeps the apps that " + edge.Nouns + " and streams that are on need open (apps.keep-open), and a " +
			"run opens the apps it needs first; this opens one now. Its start script runs only once it's trusted.",
		Args: cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			if err := a.OpenExternalApp(cmd.Context(), args[0]); err != nil {
				return err
			}
			return emit(cmd, ExternalAppOpenOutput{App: args[0]}, args[0]+" is running.")
		}),
	}
	jsonFlag(cmd.Flags(), ExternalAppOpenOutput{})
	return cmd
}

func describeExternalApp(cmd *cobra.Command, out views.AppView) {
	w := cmd.OutOrStdout()
	fmt.Fprintf(w, "Trusting %s lets these run:\n", out.Name)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, s := range []struct {
		what   string
		script *views.ExternalAppScript
	}{{"running", out.RunningScript}, {"start", out.Start}, {"stop", out.Stop}} {
		fmt.Fprintf(tw, "  %s\t%s\n  sha-256\t%s\n", s.what, s.script.Path, s.script.Checksum)
	}
	_ = tw.Flush()
	if len(out.Changes) > 0 {
		fmt.Fprintf(w, "\nSince you last trusted it, it %s.\n", strings.Join(out.Changes, "; "))
	}
}

func dependentsText(rows []views.DependentRow) string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Name
		if r.Off {
			out[i] += " (holds it closed)"
		}
	}
	return strings.Join(out, ", ")
}

func runningCell(d views.AppView) string {
	switch {
	case !d.Trusted:
		return "unknown until trusted"
	case d.RunningError != "":
		return "unknown (" + d.RunningError + ")"
	}
	return fmt.Sprint(d.Running)
}
