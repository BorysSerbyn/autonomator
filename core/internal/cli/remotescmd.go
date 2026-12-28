package cli

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func newRemotesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "remotes",
		Short: "Other cores, reached over SSH, whose " + edge.Nouns + " show here",
		Long: "Other cores, reached over SSH, whose " + edge.Nouns + " show here. Each is a file of its own, remotes/<name>.yaml in the data " +
			"folder (`" + product.Command + " paths`):\n\n" +
			"  destination: me@homelab.local   # what ssh connects to: user@host, or a host from your SSH config\n" +
			"  command: ~/.local/bin/" + product.Command + "   # the app's command there (" + product.Command + ", unless set)\n" +
			"  description: The server in the cupboard\n\n" +
			"Only destination is needed. A file put there is a remote added, an edit is taken in, and a file deleted is a remote removed; " +
			"`remotes add` also tries it first.",
	}

	var command string
	var replace bool
	add := &cobra.Command{
		Use:   "add <name> <destination>",
		Short: "Add a remote: another core ssh can reach at destination (user@host, or a host from your SSH config)",
		Long: "Connects once before writing its file, remotes/<name>.yaml (`" + product.Command + " remotes --help` says what goes in one): it must answer as an app built on the same engine as " + product.Name + " (only " + product.Name + " itself when " +
			"remotes.other-apps is off), on a compatible version; another app needs --command <its command>. ssh runs as you, " +
			"with your SSH config, agent and known hosts, and never accepts a host key it doesn't know: connect with `ssh " +
			"<destination>` once yourself first. Prints the authorized_keys options that limit a key to these sessions.",
		Example: "  " + product.Command + " remotes add homelab me@homelab.local\n" +
			"  " + product.Command + " remotes add nas nas --command ~/.local/bin/" + product.Command,
		Args: cobra.ExactArgs(2),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			added, err := client.AddRemote(cmd.Context(), args[0], args[1], command, replace)
			if err != nil {
				return err
			}
			views.Remote(&added.Remote, time.Now())
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), added)
			}
			w := cmd.OutOrStdout()
			fmt.Fprintf(w, "Added %s (%s %s at %s).\n", added.Name, cmp.Or(added.App, product.Name), added.Version, added.Destination)
			fmt.Fprintln(w)
			fmt.Fprintf(w, "To limit the key this machine uses to these sessions, start its line in %s's ~/.ssh/authorized_keys with:\n  %s\n",
				added.Destination, added.AuthorizedKeys)
			return nil
		}),
	}
	add.Flags().StringVar(&command, "command", "", "the app's command on the remote, when it isn't on the PATH an SSH session gets (default "+product.Command+")")
	add.Flags().BoolVar(&replace, "replace", false, "replace the remote of that name")
	jsonFlag(add.Flags(), engine.RemoteAdded{})

	remove := &cobra.Command{
		Use:   "remove <name>",
		Short: "Remove a remote",
		Args:  cobra.ExactArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			done, err := client.Delete(engine.Remotes, args[0])
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), views.Say(done.Text))
			return nil
		}),
	}

	var watch bool
	list := &cobra.Command{
		Use:         "list",
		Annotations: readOnly(),
		Short:       "List the remotes, each as the daemon last saw it (unknown until it has)",
		Args:        cobra.NoArgs,
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, _ []string) error {
			if watch {
				ctx, say := eachOnALine(cmd.Context(), cmd.OutOrStdout())
				client.WatchRemotes(ctx, sayOrWhyNot(say, func(is engine.AsOf[[]runstatus.Remote]) []runstatus.Remote { return remoteViews(is.Is, is.Day) }))
				return nil
			}
			remotes, err := client.Remotes()
			if err != nil {
				return err
			}
			rows := remoteViews(remotes, time.Now())
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), rows)
			}
			printRemotes(cmd.OutOrStdout(), rows)
			return nil
		}),
	}
	watchFlag(list, &watch)
	jsonFlag(list.Flags(), []runstatus.Remote{})

	check := &cobra.Command{
		Use:         "check [<name>]",
		Annotations: readOnly(),
		Short:       "Connect to each remote (or the one named) now, and say how it answered",
		Args:        cobra.MaximumNArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			name := ""
			if len(args) == 1 {
				name = args[0]
			}
			out, err := client.CheckRemotes(cmd.Context(), name)
			out.Remotes = remoteViews(out.Remotes, time.Now())
			if err != nil {
				return err
			}
			if wantsJSON(cmd) {
				err = writeJSON(cmd.OutOrStdout(), out)
			} else {
				printRemotes(cmd.OutOrStdout(), out.Remotes)
			}
			if err != nil {
				return err
			}
			for _, r := range out.Remotes {
				if r.State != runstatus.RemoteConnected {
					return reported(errors.New("not every remote answered"))
				}
			}
			return nil
		}),
	}
	jsonFlag(check.Flags(), engine.RemotesCheck{})

	cmd.AddCommand(add, remove, list, check)
	return cmd
}

func remoteViews(rows []runstatus.Remote, now time.Time) []runstatus.Remote {
	for i := range rows {
		views.Remote(&rows[i], now)
	}
	return rows
}

func printRemotes(w io.Writer, rows []runstatus.Remote) {
	if len(rows) == 0 {
		fmt.Fprintf(w, "No remotes: `%s remotes add <name> <destination>` adds one.\n", product.Command)
		return
	}
	for _, r := range rows {
		fmt.Fprintf(w, "%-16s %-12s %s", r.Name, r.State, r.Destination)
		if r.Version != "" {
			fmt.Fprintf(w, " (%s)", strings.TrimSpace(r.App+" "+r.Version))
		}
		fmt.Fprintln(w)
		if r.Description != "" {
			fmt.Fprintf(w, "  %s\n", r.Description)
		}
		for _, p := range r.Problems {
			fmt.Fprintf(w, "  %s\n", p.Text)
			if p.Fix != "" {
				fmt.Fprintf(w, "    fix: %s\n", p.Fix)
			}
		}
	}
}
