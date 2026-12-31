package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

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
	cmd.AddCommand(newPagesListCmd(), newPagesInstallCmd(), newPagesUninstallCmd())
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

func newPagesInstallCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "install [<page>]",
		Short: "Install a page: adds the templates it works with, and shows it in the window and the menu",
		Long: "Installs every template the page works with, with all that they need, each off and untrusted as `templates install` leaves it, " +
			"then shows the page. If one can't be installed, none is. What's there already is kept as it is, and stays when the page is uninstalled. " +
			"Run it again for what the page has come to work with since, or what you deleted. " +
			"With no page, in a terminal, it asks about each that isn't installed (the installer runs it on a first install).",
		Args: cobra.MaximumNArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			if len(args) == 0 {
				return offerPages(cmd, client)
			}
			done, err := client.InstallPage(cmd.Context(), args[0], cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			for _, k := range done.Kept {
				if k.Another {
					warn(cmd, said.T(views.NotItsOwn(k, args[0])))
				}
			}
			return emitPage(cmd, done, "Installed "+args[0]+".", "Added, off until you trust and turn them on", "There already, and kept as it was")
		}),
	}
	jsonFlag(cmd.Flags(), engine.PageChanged{})
	return cmd
}

func emitPage(cmd *cobra.Command, done engine.PageChanged, text, changed, kept string) error {
	var names []string
	for _, k := range done.Kept {
		names = append(names, k.Kind+" "+k.Name)
	}
	return emit(cmd, done, text+listed(changed, append(done.Added, done.Removed...))+listed(kept, names))
}

func listed(what string, names []string) string {
	if len(names) == 0 {
		return ""
	}
	return "\n" + what + ": " + strings.Join(names, ", ") + "."
}

func offerPages(cmd *cobra.Command, client *engine.Client) error {
	if !isTerminal(os.Stdin) {
		return errors.New("name the page to install: `" + product.Command + " pages list` lists them")
	}
	pages, err := optionalPages(cmd, client)
	if err != nil {
		return err
	}
	askAboutPages(newPrompt(cmd), pages, func(id string) { runSelf(cmd, "pages", "install", id) })
	return nil
}

func askAboutPages(p *prompt, pages []views.OptionalPage, install func(id string)) {
	for _, page := range pages {
		if page.Installed {
			continue
		}
		if page.Description != "" {
			fmt.Fprintf(p.out, "%s: %s\n", page.Title, page.Description)
		}
		if page.Note != "" {
			fmt.Fprintf(p.out, "%s: %s\n", page.Title, page.Note)
		}
		if page.CanInstall && p.Confirm("Do you want "+page.Title+"?", true) {
			install(page.ID)
		}
	}
}

func newPagesUninstallCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "uninstall <page>",
		Short: "Uninstall a page: removes what installing it added, and takes it out of the window and the menu",
		Long: "Removes what was added for the page, also what you changed since, with its settings, trust, secrets and memories, then hides the page. Run history and the files in " +
			"datasets are kept, so installing it again finds them. What you installed yourself stays, and so does what another page or anything else needs. " +
			"It refuses, and removes nothing, while an automation of your own relies on one of the page's, or one of them is running.",
		Args: cobra.ExactArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			done, err := client.UninstallPage(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return emitPage(cmd, done, "Uninstalled "+args[0]+".", "Removed", "Kept, as you installed it yourself or something else needs it")
		}),
	}
	jsonFlag(cmd.Flags(), engine.PageChanged{})
	return cmd
}
