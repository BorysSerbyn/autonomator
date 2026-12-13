package cli

import (
	"fmt"

	"github.com/BorysSerbyn/autonomator/core/internal/vocabulary"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
)

func newPauseCmd(g group, resume bool) *cobra.Command {
	use, short, verb := "pause <"+vocabulary.ClockNoun+">", "Turn a "+vocabulary.ClockNoun+" off: it no longer runs on its schedule or events (`run` still runs it)", "Paused"
	if resume {
		use, short, verb = "resume <"+vocabulary.ClockNoun+">", "Turn a paused "+vocabulary.ClockNoun+" on again", "Resumed"
	}
	var ifTrusted bool
	cmd := g.adapt(&cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			out, err := remoteOr(cmd, a, args, func() (Change, error) {
				x, err := g.find(a, args[0])
				if err != nil {
					return Change{}, err
				}
				if err := resumable(a, x, ifTrusted); err != nil {
					return Change{}, err
				}
				if err := a.SetEnabled(x, resume); err != nil {
					return Change{}, err
				}
				return Change{Name: x.Name(), Path: x.Path(), Enabled: &resume}, nil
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

func resumable(a *engine.App, x *engine.Hook, mustBeTrusted bool) error {
	if !mustBeTrusted {
		return nil
	}
	why, err := a.Untrusted(x)
	if err != nil || why == "" {
		return err
	}
	return fmt.Errorf("%s isn't trusted, so it can't be resumed from another core: trust it on its own core first", x.Name())
}
