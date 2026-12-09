package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
)

var pauseShort = map[string][2]string{
	engine.GroupRoutines: {"Stop a routine running on its schedule (run now still works)", "Let a paused routine run on its schedule again"},
	engine.GroupHooks:    {"Turn a hook off: it no longer runs on its events", "Turn a paused hook on again"},
}

func newPauseCmd(g group, resume bool) *cobra.Command {
	if g.hook() {
		return pauseCmd(g, resume, func(x *engine.Hook, on bool) HookChange {
			return HookChange{Hook: x.Name(), Kind: x.Kind().Written(), Path: x.Path(), Enabled: &on}
		}, func(c HookChange) string { return c.Hook })
	}
	return pauseCmd(g, resume, func(x *engine.Hook, on bool) RoutineChange {
		return RoutineChange{Routine: x.Name(), Kind: x.Kind().Written(), Path: x.Path(), Enabled: &on, Hook: x.IsHook()}
	}, func(c RoutineChange) string { return c.Routine })
}

func pauseCmd[T any](g group, resume bool, change func(*engine.Hook, bool) T, name func(T) string) *cobra.Command {
	use, short, verb := "pause <"+g.noun+">", pauseShort[g.name][0], "Paused"
	if resume {
		use, short, verb = "resume <"+g.noun+">", pauseShort[g.name][1], "Resumed"
	}
	var ifTrusted bool
	cmd := &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			out, err := remoteOr(cmd, a, args, func() (T, error) {
				var none T
				x, err := g.lookup(a, args[0])
				if err != nil {
					return none, err
				}
				if err := resumable(a, x, ifTrusted); err != nil {
					return none, err
				}
				if err := a.SetEnabled(x, resume); err != nil {
					return none, err
				}
				return change(x, resume), nil
			})
			if err != nil {
				return err
			}
			return emit(cmd, out, fmt.Sprintf("%s %s.", verb, name(out)))
		}),
	}
	var zero T
	jsonFlag(cmd.Flags(), zero)
	if resume {
		ifTrustedFlag(cmd, &ifTrusted)
	}
	return forwarded(cmd)
}

func ifTrustedFlag(cmd *cobra.Command, v *bool) {
	cmd.Flags().BoolVar(v, ifTrustedName, false, "refuse unless it's trusted")
	_ = cmd.Flags().MarkHidden(ifTrustedName)
	hideFromMCP(cmd, ifTrustedName)
}

const ifTrustedName = "if-trusted"

func resumable(a *engine.App, x *engine.Hook, mustBeTrusted bool) error {
	if !mustBeTrusted {
		return nil
	}
	if err := a.InitTrust(); err != nil {
		return err
	}
	why, err := a.Untrusted(x)
	if err != nil || why == "" {
		return err
	}
	return fmt.Errorf("%s isn't trusted, so it can't be resumed from another core: trust it on its own core first", x.Name())
}
