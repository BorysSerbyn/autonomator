package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func newStatusCmd() *cobra.Command {
	var watch bool
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show the app's status: health, why, and each " + edge.Noun + "'s last and next run",
		Long: "The run status the scheduler keeps: health (error: something's wrong; attention: nothing is, but " +
			"something waits for me to acknowledge it; ok; none: no " + edge.Nouns + " on) with the reasons, whether an " + edge.Noun + " " +
			"is running, and each " + edge.Noun + "'s last and next run. Past validUntil the scheduler isn't responding. " +
			"--watch prints it again, one JSON line each time it changes, until stopped (frontends follow it so).",
		Annotations: readOnly(),
		Args:        cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			if watch {
				watchStatus(cmd.Context(), a, cmd.OutOrStdout())
				return nil
			}
			s, err := a.Status(cmd.Context())
			if err != nil {
				return err
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), views.Status(s))
			}
			printStatus(cmd.OutOrStdout(), views.Status(s))
			return nil
		}),
	}
	cmd.Flags().BoolVar(&watch, "watch", false, "print it again, as one JSON line, each time it changes (until stopped)")
	hideFromMCP(cmd, "watch")
	jsonFlag(cmd.Flags(), runstatus.Status{})
	return served(cmd, true)
}

func watchStatus(ctx context.Context, a *engine.App, w io.Writer) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	a.WatchStatus(ctx, func(s *runstatus.Status) {
		b, err := json.Marshal(views.Status(s))
		if err == nil {
			_, err = w.Write(append(b, '\n'))
		}
		if err != nil {
			stop()
		}
	})
}

func printStatus(w io.Writer, s *runstatus.Status) {
	if s.Summary != "" {
		fmt.Fprintf(w, "%s: %s\n", s.Health, s.Summary)
	} else {
		fmt.Fprintln(w, s.Health)
	}
	for _, r := range s.Reasons {
		fmt.Fprintln(w, "-", r.Text)
	}
	for _, r := range s.Entries {
		if c := r.CatchingUp; c != nil {
			fmt.Fprintf(w, "%s: catching up, %d done, %d failed, %d to go\n", r.Name, c.Done, c.Failed, c.Left)
		}
	}
}
