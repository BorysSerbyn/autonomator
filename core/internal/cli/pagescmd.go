package cli

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

type OptionalPage struct {
	product.Page
	Installed bool `json:"installed"`
}

func newPagesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "pages",
		Short: "Pages this app can add to its window, each installed or uninstalled with all it works with",
	}
	cmd.AddCommand(newPagesListCmd(), newPagesInstallCmd(), newPagesUninstallCmd())
	return cmd
}

func optionalPages(l engine.Layout) []OptionalPage {
	shown, out := engine.PagesShown(l), []OptionalPage{}
	for _, p := range product.Pages {
		if p.Optional() {
			out = append(out, OptionalPage{p, slices.ContainsFunc(shown, func(s product.Page) bool { return s.ID == p.ID })})
		}
	}
	return out
}

func newPagesListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:         "list",
		Annotations: readOnly(),
		Short:       "List the pages that can be installed, and whether each is",
		Args:        cobra.NoArgs,
		RunE: withLayout(func(cmd *cobra.Command, l engine.Layout, _ []string) error {
			pages, out := optionalPages(l), cmd.OutOrStdout()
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
			return tw.Flush()
		}),
	}
	jsonFlag(cmd.Flags(), []OptionalPage{})
	return cmd
}

func newPagesInstallCmd() *cobra.Command {
	install := withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
		done, err := client.InstallPage(cmd.Context(), args[0], cmd.ErrOrStderr())
		if err != nil {
			return err
		}
		return emitPage(cmd, done, "Installed "+args[0]+".", "Added, off until you trust and turn them on", "There already, and kept as it was")
	})
	cmd := &cobra.Command{
		Use:   "install [<page>]",
		Short: "Install a page: adds the templates it works with, and shows it in the window and the menu",
		Long: "Installs every template the page works with, with all that they need, each off and untrusted as `templates install` leaves it, " +
			"then shows the page. What's there already is kept as it is. If one can't be installed the page isn't shown; run it again to go on. " +
			"With no page, in a terminal, it asks about each that isn't installed (the installer runs it on a first install).",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return withLayout(offerPages)(cmd, args)
			}
			return install(cmd, args)
		},
	}
	jsonFlag(cmd.Flags(), engine.PageChanged{})
	return cmd
}

func emitPage(cmd *cobra.Command, done engine.PageChanged, text, changed, kept string) error {
	return emit(cmd, done, text+listed(changed, append(done.Added, done.Removed...))+listed(kept, done.Kept))
}

func listed(what string, names []string) string {
	if len(names) == 0 {
		return ""
	}
	return "\n" + what + ": " + strings.Join(names, ", ") + "."
}

func offerPages(cmd *cobra.Command, l engine.Layout, _ []string) error {
	if !isTerminal(os.Stdin) {
		return errors.New("name the page to install: `" + product.Command + " pages list` lists them")
	}
	askAboutPages(newPrompt(cmd), optionalPages(l), func(id string) { runSelf(cmd, "pages", "install", id) })
	return nil
}

func askAboutPages(p *prompt, pages []OptionalPage, install func(id string)) {
	for _, page := range pages {
		if page.Installed {
			continue
		}
		if page.Description != "" {
			fmt.Fprintf(p.out, "%s: %s\n", page.Title, page.Description)
		}
		if p.Confirm("Do you want "+page.Title+"?", true) {
			install(page.ID)
		}
	}
}

func newPagesUninstallCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "uninstall <page>",
		Short: "Uninstall a page: removes what its templates added, and takes it out of the window and the menu",
		Long: "Removes what the page's templates added, with its settings, trust, secrets and memories, then hides the page. Run history and the files in " +
			"datasets are kept, so installing it again finds them. What isn't from its templates is never touched, and a plugin, dataset, stream or app that something " +
			"else uses is kept. It refuses while an automation of your own relies on one of the page's.",
		Args: cobra.ExactArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			done, err := client.UninstallPage(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return emitPage(cmd, done, "Uninstalled "+args[0]+".", "Removed", "Kept, as something else uses it")
		}),
	}
	jsonFlag(cmd.Flags(), engine.PageChanged{})
	return cmd
}
