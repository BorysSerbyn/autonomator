package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

var watchPoll = 250 * time.Millisecond

func newStatusCmd() *cobra.Command {
	var watch bool
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show the app's status: health, why, and each " + edge.ClockNoun + "'s last and next run",
		Long: "The run status the scheduler keeps: health (error: something's wrong; attention: nothing is, but " +
			"something waits for me to acknowledge it; ok; none: no " + edge.ClockNouns + " on) with the reasons, whether a " + edge.ClockNoun + " " +
			"is running, and each " + edge.ClockNoun + "'s last and next run. Past validUntil the scheduler isn't responding. " +
			"--watch prints it again, one JSON line each time it changes, until stopped (frontends follow it so).",
		Annotations: readOnly(),
		Args:        cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			if watch {
				return watchStatus(cmd.Context(), a.Layout.RunStatus(), cmd.OutOrStdout())
			}
			s, err := a.RunStatus()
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

func watchStatus(ctx context.Context, path string, w io.Writer) error {
	var last os.FileInfo
	first := true
	t := time.NewTicker(watchPoll)
	defer t.Stop()
	for {
		info, err := os.Stat(path)
		if err != nil {
			info = nil
		}
		changed := first || (info == nil) != (last == nil) ||
			info != nil && (!info.ModTime().Equal(last.ModTime()) || info.Size() != last.Size())
		if changed {
			s, err := runstatus.Load(path)
			if err == nil {
				b, err := json.Marshal(views.Status(s))
				if err != nil {
					return err
				}
				if _, err := w.Write(append(b, '\n')); err != nil {
					return nil
				}
				first, last = false, info
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}

func printStatus(w io.Writer, s *runstatus.Status) {
	if s.Summary != "" {
		fmt.Fprintf(w, "%s: %s\n", s.Health, s.Summary)
	} else {
		fmt.Fprintln(w, s.Health)
	}
	if !s.SchedulerAlive(time.Now()) {
		fmt.Fprintf(w, "The scheduler isn't responding (no recent heartbeat): `%s login-items start` starts it, `%s doctor` says more.\n",
			product.Command, product.Command)
	}
	if s.Problem != "" {
		fmt.Fprintln(w, "Problem:", s.Problem)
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
