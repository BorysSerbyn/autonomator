package cli

import (
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

// RemotesCheckOutput is `remotes check --json`: each remote as it answered now.
type RemotesCheckOutput struct {
	Remotes      []engine.RemoteInfo `json:"remotes"`
	AgentProblem string              `json:"agentProblem,omitempty"`
}

func newRemotesCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "remotes", Short: "Other cores, reached over SSH, whose routines and hooks show here"}

	var command string
	add := &cobra.Command{
		Use:   "add <name> <destination>",
		Short: "Add a remote: another core ssh can reach at destination (user@host, or a host from your SSH config)",
		Long: "Connects once before saving: it must answer as " + product.Name + " on a compatible version. ssh runs as you, " +
			"with your SSH config, agent and known hosts, and never accepts a host key it doesn't know: connect with `ssh " +
			"<destination>` once yourself first. Prints the authorized_keys options that limit a key to these sessions.",
		Example: "  " + product.Command + " remotes add homelab me@homelab.local\n" +
			"  " + product.Command + " remotes add nas nas --command ~/.local/bin/" + product.Command,
		Args: cobra.ExactArgs(2),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			added, err := a.AddRemote(cmd.Context(), args[0], args[1], command)
			if err != nil {
				return err
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), added)
			}
			w := cmd.OutOrStdout()
			fmt.Fprintf(w, "Added %s (%s %s at %s).\n\n", added.Name, product.Name, added.Version, added.Destination)
			fmt.Fprintf(w, "To limit the key this machine uses to these sessions, start its line in %s's ~/.ssh/authorized_keys with:\n  %s\n",
				added.Destination, added.AuthorizedKeys)
			return nil
		}),
	}
	add.Flags().StringVar(&command, "command", "", "the app's command on the remote, when it isn't on the PATH an SSH session gets (default "+product.Command+")")
	jsonFlag(add.Flags(), engine.RemoteAdded{})

	remove := &cobra.Command{
		Use:   "remove <name>",
		Short: "Remove a remote, and what was kept of it here",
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
		Short:       "List the remotes, each as the scheduler last saw it (unknown until it has)",
		Args:        cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			rows := a.Remotes()
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), rows)
			}
			printRemotes(cmd.OutOrStdout(), rows)
			return nil
		}),
	}
	jsonFlag(list.Flags(), []engine.RemoteInfo{})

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
			rows, err := a.CheckRemotes(cmd.Context(), name)
			if err != nil {
				return err
			}
			out := RemotesCheckOutput{Remotes: rows, AgentProblem: remote.AgentProblem()}
			if wantsJSON(cmd) {
				err = writeJSON(cmd.OutOrStdout(), out)
			} else {
				printRemotes(cmd.OutOrStdout(), rows)
				if out.AgentProblem != "" {
					fmt.Fprintln(cmd.OutOrStdout(), "Note:", out.AgentProblem)
				}
			}
			if err != nil {
				return err
			}
			for _, r := range rows {
				if r.State != string(runstatus.RemoteConnected) {
					return reported(errors.New("not every remote answered"))
				}
			}
			return nil
		}),
	}
	jsonFlag(check.Flags(), RemotesCheckOutput{})

	cmd.AddCommand(add, remove, list, check)
	return cmd
}

func printRemotes(w io.Writer, rows []engine.RemoteInfo) {
	if len(rows) == 0 {
		fmt.Fprintf(w, "No remotes: `%s remotes add <name> <destination>` adds one.\n", product.Command)
		return
	}
	for _, r := range rows {
		fmt.Fprintf(w, "%-16s %-12s %s", r.Name, r.State, r.Destination)
		if r.Version != "" {
			fmt.Fprintf(w, " (%s)", r.Version)
		}
		fmt.Fprintln(w)
		if r.Problem != "" {
			fmt.Fprintf(w, "  %s\n", r.Problem)
		}
	}
}
