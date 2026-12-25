package cli

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func newRemotesCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "remotes", Short: "Other cores, reached over SSH, whose " + edge.Nouns + " show here"}

	var command string
	var replace bool
	add := &cobra.Command{
		Use:   "add <name> <destination>",
		Short: "Add a remote: another core ssh can reach at destination (user@host, or a host from your SSH config)",
		Long: "Connects once before saving: it must answer as an app built on the same engine as " + product.Name + " (only " + product.Name + " itself when " +
			"remotes.other-apps is off), on a compatible version; another app needs --command <its command>. ssh runs as you, " +
			"with your SSH config, agent and known hosts, and never accepts a host key it doesn't know: connect with `ssh " +
			"<destination>` once yourself first. Prints the authorized_keys options that limit a key to these sessions.",
		Example: "  " + product.Command + " remotes add homelab me@homelab.local\n" +
			"  " + product.Command + " remotes add nas nas --command ~/.local/bin/" + product.Command,
		Args: cobra.ExactArgs(2),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			added, err := a.AddRemote(cmd.Context(), args[0], args[1], command, replace)
			if err != nil {
				return err
			}
			views.Remote(&added.Remote)
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), added)
			}
			w := cmd.OutOrStdout()
			fmt.Fprintf(w, "Added %s (%s %s at %s).\n", added.Name, cmp.Or(added.App, product.Name), added.Version, added.Destination)
			if added.Problem != "" {
				fmt.Fprintf(w, "Note: %s.\n", added.Problem)
			}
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
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			if err := a.RemoveRemote(args[0]); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Removed %s.\n", args[0])
			return nil
		}),
	}

	list := &cobra.Command{
		Use:         "list",
		Annotations: readOnly(),
		Short:       "List the remotes, each as the daemon last saw it (unknown until it has)",
		Args:        cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			remotes, err := a.Remotes()
			if err != nil {
				return err
			}
			rows := remoteViews(remotes)
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), rows)
			}
			printRemotes(cmd.OutOrStdout(), rows)
			return nil
		}),
	}
	jsonFlag(list.Flags(), []runstatus.Remote{})

	check := &cobra.Command{
		Use:         "check [<name>]",
		Annotations: readOnly(),
		Short:       "Connect to each remote (or the one named) now, and say how it answered",
		Args:        cobra.MaximumNArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			name := ""
			if len(args) == 1 {
				name = args[0]
			}
			out, err := a.CheckRemotes(cmd.Context(), name)
			out.Remotes = remoteViews(out.Remotes)
			if err != nil {
				return err
			}
			if wantsJSON(cmd) {
				err = writeJSON(cmd.OutOrStdout(), out)
			} else {
				followed, _ := a.Remotes()
				printChecked(cmd.OutOrStdout(), out.Remotes, remoteViews(followed))
			}
			if err != nil {
				return err
			}
			for _, r := range out.Remotes {
				if r.State != runstatus.RemoteConnected || r.Problem != "" {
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

func remoteViews(rows []runstatus.Remote) []runstatus.Remote {
	for i := range rows {
		views.Remote(&rows[i])
	}
	return rows
}

func printChecked(w io.Writer, checked, followed []runstatus.Remote) {
	if len(checked) == 0 {
		printRemotes(w, checked)
	}
	for _, r := range checked {
		printRemotes(w, []runstatus.Remote{r})
		i := slices.IndexFunc(followed, func(f runstatus.Remote) bool { return f.Name == r.Name })
		if i < 0 {
			continue
		}
		fmt.Fprintf(w, "  the daemon's connection: %s\n", followed[i].StateText)
		if p := followed[i].Problem; p != "" && p != r.Problem {
			fmt.Fprintf(w, "    %s\n", p)
		}
	}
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
		if r.Problem != "" {
			fmt.Fprintf(w, "  %s\n", r.Problem)
		}
	}
}
