package cli

import (
	"cmp"
	"errors"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type ExternalAppInfo struct {
	Name        string   `json:"name"`
	Path        string   `json:"path" desc:"Path is its app.yaml in the app's folders."`
	Description string   `json:"description,omitempty"`
	Process     string   `json:"process" desc:"Process is the name of its process, as the OS lists it: how it's known to be running."`
	Start       string   `json:"start" desc:"Start and Stop are the app's copies of the scripts that open and quit it."`
	Stop        string   `json:"stop"`
	Running     bool     `json:"running"`
	Trusted     bool     `json:"trusted"`
	Untrusted   string   `json:"untrusted,omitempty"`
	NeededBy    []string `json:"neededBy" desc:"NeededBy are the routines, hooks and streams that need it running; it can't be deleted while one does."`
	HeldBy      []string `json:"heldBy,omitempty" desc:"HeldBy are the runs holding it closed now, by routine or hook: it isn't opened until they're done."`
}

type ExternalAppOpenOutput struct {
	App string `json:"app" desc:"App is the app now running: it was, or its start script opened it (else the command fails)."`
}

type ExternalAppDetail struct {
	ExternalAppInfo
	Source string `json:"source" desc:"Source is its app.yaml as written."`
}

type ExternalAppChange struct {
	App  string `json:"app"`
	Path string `json:"path"`
}

type ExternalAppScript struct {
	Path     string `json:"path"`
	Checksum string `json:"checksum" desc:"Checksum is its SHA-256 (trust is keyed to it)."`
}

type ExternalAppTrustOutput struct {
	App     string            `json:"app"`
	Process string            `json:"process"`
	Start   ExternalAppScript `json:"start"`
	Stop    ExternalAppScript `json:"stop"`
	Changes []string          `json:"changes" desc:"Changes since it was last trusted (empty for a first trust)."`
	Trusted bool              `json:"trusted"`
}

func newAppsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "apps",
		Short: "Apps: software outside " + product.Command + " that its routines, hooks and streams depend on",
		Long: "An app is described by its app.yaml: its process, and the scripts that open and quit it. It's added from " +
			"that file, and its scripts run only once trusted. How to write one: `" + product.Command + " guide apps`.",
	}
	cmd.AddCommand(newAppsListCmd(), newAppsShowCmd(), newAppsAddCmd(false), newAppsAddCmd(true), newAppsDeleteCmd(), newAppsTrustCmd(), newAppsOpenCmd())
	return cmd
}

func externalAppInfo(d apps.ExternalApp, v engine.ExternalAppView) ExternalAppInfo {
	return ExternalAppInfo{Name: d.Name, Path: d.Path, Description: d.Description, Process: d.Process, Start: d.Start, Stop: d.Stop,
		Running: v.Running, Trusted: v.Trusted, Untrusted: v.Untrusted, NeededBy: v.NeededBy, HeldBy: v.HeldBy}
}

func newAppsListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:         "list",
		Short:       "List apps: their process, whether it's running, and trust",
		Annotations: readOnly(),
		Args:        cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			ds, broken, err := a.ExternalApps()
			if err != nil {
				return err
			}
			warnBroken(cmd, broken)
			rows := []ExternalAppInfo{}
			for i, v := range a.ExternalAppViews(ds) {
				rows = append(rows, externalAppInfo(ds[i], v))
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), rows)
			}
			out := cmd.OutOrStdout()
			if len(rows) == 0 {
				fmt.Fprintf(out, "No apps. Add one with `%s apps add <name> --from <folder>/%s` (`%s guide apps`).\n",
					product.Command, apps.DescriptionFile, product.Command)
				return nil
			}
			tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "NAME\tPROCESS\tRUNNING\tTRUSTED\tNEEDED BY\tHELD BY")
			for _, d := range rows {
				fmt.Fprintf(tw, "%s\t%s\t%v\t%v\t%s\t%s\n", d.Name, d.Process, d.Running, d.Trusted, cmp.Or(strings.Join(d.NeededBy, ", "), "-"),
					cmp.Or(strings.Join(d.HeldBy, ", "), "-"))
			}
			return tw.Flush()
		}),
	}
	jsonFlag(cmd.Flags(), []ExternalAppInfo{})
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
			out := ExternalAppDetail{ExternalAppInfo: externalAppInfo(d, a.ExternalAppViews([]apps.ExternalApp{d})[0]), Source: d.Source}
			text := fmt.Sprintf("%s (%s)\n  process   %s\n  running   %v\n  trusted   %v\n  needed by %s\n", out.Name, out.Path, out.Process, out.Running,
				out.Trusted, cmp.Or(strings.Join(out.NeededBy, ", "), "-"))
			if len(out.HeldBy) > 0 {
				text += "  held by   " + strings.Join(out.HeldBy, ", ") + "\n"
			}
			if out.Untrusted != "" {
				text += "  untrusted " + out.Untrusted + "\n"
			}
			return emit(cmd, out, text+"\n"+strings.TrimRight(out.Source, "\n"))
		}),
	}
	jsonFlag(cmd.Flags(), ExternalAppDetail{})
	return cmd
}

func newAppsAddCmd(update bool) *cobra.Command {
	var from string
	use, short := "add <app>", "Add an app from its app.yaml (its start and stop scripts beside it); its scripts run once trusted"
	if update {
		use, short = "update <app>", "Replace an app's copy from its app.yaml; a changed one needs trusting again"
	}
	cmd := &cobra.Command{
		Use:   use,
		Short: short,
		Long: "--from is the app's description file, app.yaml: it and the start and stop scripts it names are copied into the " +
			"app's apps folder, and those copies are what run, only once trusted (`" + product.Command +
			" apps trust <app>`). Only you add an app, from a terminal.",
		Example: "  " + product.Command + " apps add photos --from ./photos/app.yaml",
		Args:    cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			name := args[0]
			if from == "" || from == "-" {
				return errors.New("an app is added from its description file's path (--from <path>/" + apps.DescriptionFile + "), in a terminal")
			}
			d, err := a.AddExternalApp(name, from, update)
			if err != nil {
				return err
			}
			out := ExternalAppChange{App: name, Path: d.Path}
			if !update {
				return emit(cmd, out, fmt.Sprintf("Added the app %s (%s), not trusted: trust it with %s apps trust %s",
					name, d.Path, product.Command, name))
			}
			text := fmt.Sprintf("Updated the app %s (%s).", name, d.Path)
			if v := a.ExternalAppViews([]apps.ExternalApp{d})[0]; !v.Trusted {
				text += " It isn't trusted: " + v.Untrusted
			}
			return emit(cmd, out, text)
		}),
	}
	cmd.Flags().StringVar(&from, "from", "", "the app's description file, with its start and stop scripts beside it")
	hideFromMCP(cmd, "from")
	jsonFlag(cmd.Flags(), ExternalAppChange{})
	return cmd
}

func newAppsDeleteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <app>",
		Short: "Delete an app: its copy and trust",
		Args:  cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			d, err := a.Delete(engine.GroupApps, args[0])
			if err != nil {
				return err
			}
			return emit(cmd, ExternalAppChange{App: args[0], Path: d.Path}, d.Text)
		}),
	}
	jsonFlag(cmd.Flags(), ExternalAppChange{})
	return cmd
}

func newAppsTrustCmd() *cobra.Command {
	var yes, check bool
	cmd := &cobra.Command{
		Use:   "trust <app>",
		Short: "Review an app's process and scripts, and trust its scripts to run",
		Long: "Shows its process, the start and stop scripts that run (their checksums) and what changed since you last " +
			"trusted it, then asks. Another script, another process or a changed app.yaml takes the trust away.",
		Args: cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			out, review, err := appTrust(a, args[0])
			if err != nil {
				return err
			}
			if out.Trusted && !check {
				return emit(cmd, out, out.App+" is already trusted as it is now.")
			}
			if !wantsJSON(cmd) {
				describeExternalApp(cmd, out)
			}
			if check {
				return emit(cmd, out, "\nNothing trusted (--check only reviews).")
			}
			if err := confirmTrust(cmd, yes, "\nTrust "+out.App+"'s scripts to run?"); err != nil {
				return err
			}
			if err := a.TrustWith(map[string]trust.Approval{out.App: review.Approval}); err != nil {
				return err
			}
			out.Trusted = true
			return emit(cmd, out, "Trusted "+out.App+".")
		}),
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "don't ask (after reviewing it)")
	cmd.Flags().BoolVar(&check, "check", false, "only show what it runs and what changed; trust nothing")
	cmd.MarkFlagsMutuallyExclusive("check", "yes")
	cmd.Annotations = map[string]string{annReadOnlyWith: "check"}
	jsonFlag(cmd.Flags(), ExternalAppTrustOutput{})
	return cmd
}

func newAppsOpenCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "open <app>",
		Short: "Open an app with its start script, unless it's running, and wait for it",
		Long: "The scheduler keeps the apps that routines, hooks and streams that are on need open (apps.keep-open), and a " +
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

func appTrust(a *engine.App, name string) (ExternalAppTrustOutput, engine.Review, error) {
	d, err := a.FindExternalApp(name)
	if err != nil {
		return ExternalAppTrustOutput{}, engine.Review{}, err
	}
	review, err := a.Review(engine.ExternalAppInstallation(d))
	if err != nil {
		return ExternalAppTrustOutput{}, review, err
	}
	sums := review.Approval.ExternalApp
	return ExternalAppTrustOutput{App: d.Name, Process: d.Process, Start: ExternalAppScript{d.Start, sums.Start},
		Stop: ExternalAppScript{d.Stop, sums.Stop}, Changes: append([]string{}, review.Changes...), Trusted: review.Trusted}, review, nil
}

func describeExternalApp(cmd *cobra.Command, out ExternalAppTrustOutput) {
	w := cmd.OutOrStdout()
	fmt.Fprintf(w, "%s is the process %s; trusting it lets these run:\n", out.App, out.Process)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, s := range []struct {
		what   string
		script ExternalAppScript
	}{{"start", out.Start}, {"stop", out.Stop}} {
		fmt.Fprintf(tw, "  %s\t%s\n  sha-256\t%s\n", s.what, s.script.Path, s.script.Checksum)
	}
	_ = tw.Flush()
	if len(out.Changes) > 0 {
		fmt.Fprintf(w, "\nSince you last trusted it, it %s.\n", strings.Join(out.Changes, "; "))
	}
}
