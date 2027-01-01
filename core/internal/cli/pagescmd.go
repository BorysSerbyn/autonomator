package cli

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func newPagesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "pages",
		Short: "Pages this app can add to its window, each installed or uninstalled with all it works with",
	}
	cmd.AddCommand(newPagesListCmd(), newPagesReviewCmd(), newPagesInstallCmd(), newPagesUninstallCmd())
	return cmd
}

func optionalPages(cmd *cobra.Command, client *engine.Client) ([]views.OptionalPage, error) {
	facts, err := client.OptionalPages(cmd.Context())
	return views.OptionalPages(facts), err
}

func newPagesListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:         "list",
		Annotations: readOnly(),
		Short:       "List the pages that can be installed, and whether each is",
		Args:        cobra.NoArgs,
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, _ []string) error {
			pages, err := optionalPages(cmd, client)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if wantsJSON(cmd) {
				return writeJSON(out, pages)
			}
			if len(pages) == 0 {
				fmt.Fprintf(out, "%s has no pages to install.\n", product.Name)
				return nil
			}
			tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "PAGE\tINSTALLED\tDESCRIPTION")
			for _, p := range pages {
				installed := "no"
				if p.Installed {
					installed = "yes"
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\n", p.ID, installed, orDash(p.Description))
			}
			if err := tw.Flush(); err != nil {
				return err
			}
			for _, p := range pages {
				if p.Note != "" {
					fmt.Fprintf(out, "\n%s: %s\n", p.ID, p.Note)
				}
			}
			return nil
		}),
	}
	jsonFlag(cmd.Flags(), []views.OptionalPage{})
	return cmd
}

func newPagesReviewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "review <page>",
		Short: "Show what installing a page would install, trust and turn on; install nothing",
		Long: "Shows what the page is for, and what each " + edge.Noun + ", stream, app, plugin and dataset it works with runs or can reach: all that isn't there yet, " +
			"and what's there but isn't trusted. What a template builds is built, to show it. The install action in --json installs exactly this (--shown).",
		Args: cobra.ExactArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			v, _, err := reviewPage(cmd, client, args[0])
			if err != nil {
				return err
			}
			return emit(cmd, v, "\nNothing installed or trusted (this only reviews).")
		}),
	}
	jsonFlag(cmd.Flags(), views.PageReview{})
	return cmd
}

func reviewPage(cmd *cobra.Command, client *engine.Client, id string) (v views.PageReview, shown string, err error) {
	r, err := client.ReviewPage(cmd.Context(), id, cmd.ErrOrStderr())
	if err != nil {
		return v, "", err
	}
	v = views.ReviewOfPage(r, time.Now())
	if !wantsJSON(cmd) {
		showPageReview(cmd, v)
	}
	return v, r.Shown, nil
}

func showPageReview(cmd *cobra.Command, v views.PageReview) {
	w := cmd.OutOrStdout()
	fmt.Fprintln(w, strings.TrimSuffix(v.Title+": "+v.Description, ": "))
	if v.Note != "" {
		fmt.Fprintln(w, v.Note)
	}
	showTrusts(cmd, v.Review.Trusts)
	for _, row := range v.Review.Trusts {
		if row.Stream != nil && !slices.ContainsFunc(v.Review.Trusts, listensTo(row.Name)) {
			fmt.Fprintf(w, "\n%s is trusted with it.\n", row.Title)
			describeStream(cmd, *row.Stream)
		}
	}
	describeUnmet(w, *v.Review)
}

func listensTo(stream string) func(views.DependencyRow) bool {
	return func(row views.DependencyRow) bool {
		return row.Automation != nil && row.Automation.On != nil && row.Automation.On.Stream == stream
	}
}

func newPagesInstallCmd() *cobra.Command {
	var yes bool
	var shown string
	cmd := &cobra.Command{
		Use:   "install [<page>]",
		Short: "Install a page: review what it works with, then install, trust and turn on all of it with one yes",
		Long: "Shows what `pages review` shows, then asks. The yes adds every template the page works with, with all that they need, trusts exactly what was shown, turns it on, " +
			"and shows the page. If one can't be installed, none is. What's there already is kept as it is, and stays when the page is uninstalled: one that isn't trusted " +
			"is shown and trusted with the rest, and turned on unless you had paused it. " +
			"Run it again for what the page has come to work with since, or what you deleted. " +
			"With no page, in a terminal, it asks about each that isn't installed (the installer runs it on a first install).",
		Example: "  " + product.Command + " pages install work        # shows what it can do, and asks\n" +
			"  " + product.Command + " pages install work --yes  # after reviewing it with `pages review work`",
		Args: cobra.MaximumNArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			switch {
			case shown != "" && (!yes || len(args) == 0):
				return errors.New("--shown says which review the yes is to: give it with the page and --yes")
			case len(args) == 0:
				return offerPages(cmd, client)
			case shown != "":
				return installPage(cmd, client, args[0], shown)
			}
			return reviewAndInstallPage(cmd, client, args[0], yes)
		}),
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "don't ask (after reviewing what it can do)")
	cmd.Flags().StringVar(&shown, "shown", "", "with --yes: only if it's still what `pages review` showed, by the mark in its install action")
	jsonFlag(cmd.Flags(), engine.PageChanged{})
	return cmd
}

func reviewAndInstallPage(cmd *cobra.Command, client *engine.Client, id string, yes bool) error {
	v, shown, err := reviewPage(cmd, client, id)
	if err != nil {
		return err
	}
	if v.Actions.Has("install") {
		if err := confirmTrust(cmd, yes, "\nDo you want "+v.Title+"? Yes installs it, trusts what's listed above and turns it on"); err != nil {
			return errors.Join(err, client.DeclinePage(cmd.Context(), id))
		}
	}
	return installPage(cmd, client, id, shown)
}

func installPage(cmd *cobra.Command, client *engine.Client, id, shown string) error {
	done, err := client.InstallPage(cmd.Context(), id, shown, cmd.ErrOrStderr())
	if err != nil {
		return err
	}
	for _, k := range done.Kept {
		if k.Another {
			warn(cmd, said.T(views.NotItsOwn(k, id)))
		}
	}
	text := "Installed " + id + "." + listed("Added, trusted and turned on", done.Added) + listed("There already, now trusted and turned on", done.Trusted) +
		listed("There already, now trusted, still off as you paused it", done.Paused)
	for _, p := range done.Unmet {
		text += "\nBefore all of it runs, " + problemSaid(p)
	}
	return emit(cmd, done, text)
}

func listed(what string, names []string) string {
	if len(names) == 0 {
		return ""
	}
	return "\n" + what + ": " + strings.Join(names, ", ") + "."
}

func offerPages(cmd *cobra.Command, client *engine.Client) error {
	if !askable() {
		return errors.New("name the page to install: `" + product.Command + " pages list` lists them")
	}
	pages, err := optionalPages(cmd, client)
	if err != nil {
		return err
	}
	offerEachPage(cmd.OutOrStdout(), pages, func(id string) error { return reviewAndInstallPage(cmd, client, id, false) })
	return nil
}

func offerEachPage(out io.Writer, pages []views.OptionalPage, install func(id string) error) {
	for _, page := range pages {
		if page.Installed {
			continue
		}
		if !page.CanInstall {
			fmt.Fprintf(out, "%s: %s\n", page.Title, page.Note)
			continue
		}
		if err := install(page.ID); err != nil {
			fmt.Fprintln(out, err)
		}
	}
}

func newPagesUninstallCmd() *cobra.Command {
	var copies []string
	cmd := &cobra.Command{
		Use:   "uninstall <page>",
		Short: "Uninstall a page: removes what installing it added, and takes it out of the window and the menu",
		Long: "Removes what was added for the page, also what you changed since, with its settings, trust, secrets and memories, then hides the page. Run history and the files in " +
			"datasets are kept, so installing it again finds them. What you installed yourself stays, and so does what another page or anything else needs. " +
			"What was made from the templates the page is for making your own of goes too, once --copies names each: until then it refuses, and lists them. " +
			"It also refuses, and removes nothing, while an automation of your own relies on one of the page's, or one of them is running.",
		Args: cobra.ExactArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			done, err := client.UninstallPage(cmd.Context(), args[0], copies)
			if err != nil {
				return err
			}
			var kept []string
			for _, k := range done.Kept {
				kept = append(kept, k.Kind+" "+k.Name)
			}
			return emit(cmd, done, "Uninstalled "+args[0]+"."+listed("Removed", done.Removed)+listed("Kept, as you installed it yourself or something else needs it", kept))
		}),
	}
	cmd.Flags().StringSliceVar(&copies, "copies", nil, "what was made from its templates and goes with it, by name")
	jsonFlag(cmd.Flags(), engine.PageChanged{})
	return cmd
}
