package cli

import (
	"fmt"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
)

func newPauseCmd(g group, resume bool) *cobra.Command {
	use, short, verb := "pause <"+edge.Noun+">", "Turn an "+edge.Noun+" off: it no longer runs on its own (`run` still runs it)", "Paused"
	if resume {
		use, short, verb = "resume <"+edge.Noun+">", "Turn a paused "+edge.Noun+" on again", "Resumed"
	}
	var ifTrusted bool
	cmd := (&cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.ExactArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			out, err := remoteOr(cmd, client, args, func() (Change, error) {
				if err := g.check(client, args[0]); err != nil {
					return Change{}, err
				}
				if err := resumable(client, args[0], ifTrusted); err != nil {
					return Change{}, err
				}
				path, err := client.SetEnabled(engine.Hooks, args[0], resume)
				return Change{Name: args[0], Path: path, Enabled: &resume}, err
			})
			if err != nil {
				return err
			}
			return emit(cmd, out, fmt.Sprintf("%s %s.", verb, out.Name))
		}),
	})
	jsonFlag(cmd.Flags(), Change{})
	if resume {
		ifTrustedFlag(cmd, &ifTrusted)
	}
	return served(forwarded(cmd), false)
}

func resumable(client *engine.Client, name string, mustBeTrusted bool) error {
	if !mustBeTrusted {
		return nil
	}
	why, err := client.Untrusted(engine.Hooks, name)
	if err != nil || why.IsZero() {
		return err
	}
	return fmt.Errorf("%s isn't trusted, so it can't be resumed from another core: trust it on its own core first", name)
}
