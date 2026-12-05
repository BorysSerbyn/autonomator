package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
)

// newRoutinesPauseCmd is `routines pause|resume <routine>` (either kind):
// turns its schedule off or on (routines.<name>.enabled), so frontends never build the key.
func newRoutinesPauseCmd(resume bool) *cobra.Command {
	use, short, verb := "pause <routine>", "Stop a routine running on its schedule (run now still works)", "Paused"
	if resume {
		use, short, verb = "resume <routine>", "Let a paused routine run on its schedule again", "Resumed"
	}
	var ifTrusted bool
	cmd := &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			out, err := remoteOr(cmd, a, args, func() (RoutineChange, error) {
				x, err := a.FindAny(args[0]) // a hook's name too
				if err != nil {
					return RoutineChange{}, err
				}
				if err := resumable(a, x, resume && ifTrusted); err != nil {
					return RoutineChange{}, err
				}
				return setEnabled(cmd, x, resume)
			})
			if err != nil {
				return err
			}
			return emit(cmd, out, fmt.Sprintf("%s %s.", verb, out.Routine))
		}),
	}
	jsonFlag(cmd.Flags(), RoutineChange{})
	ifTrustedFlag(cmd, &ifTrusted)
	return forwarded(cmd)
}

// ifTrustedFlag is the hidden --if-trusted serve passes: from another core, only what's trusted here is resumed.
func ifTrustedFlag(cmd *cobra.Command, v *bool) {
	cmd.Flags().BoolVar(v, ifTrustedName, false, "refuse unless it's trusted")
	_ = cmd.Flags().MarkHidden(ifTrustedName)
	hideFromMCP(cmd, ifTrustedName)
}

const ifTrustedName = "if-trusted"

func resumable(a *engine.App, x engine.Runnable, mustBeTrusted bool) error {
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

// setEnabled pauses or resumes a routine of either kind, or a hook.
func setEnabled(cmd *cobra.Command, x engine.Runnable, on bool) (RoutineChange, error) {
	st, err := settingsStore(cmd)
	if err != nil {
		return RoutineChange{}, err
	}
	if _, err := st.Set(enabledKey(x), fmt.Sprint(on)); err != nil {
		return RoutineChange{}, err
	}
	_, hook := engine.AsHook(x)
	return RoutineChange{Routine: x.Name(), Kind: x.Kind().Written(), Path: x.Path(), Enabled: &on, Hook: hook}, nil
}
