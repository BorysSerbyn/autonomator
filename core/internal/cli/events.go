package cli

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

type appEvent struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	At   string `json:"at"`
	Data any    `json:"data"`
}

type healthChange struct {
	Health  runstatus.Health   `json:"health"`
	Reasons []runstatus.Reason `json:"reasons"`
}

func newEventsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "events",
		Short: "Print the app's notifications and health changes as a stream's events, as they come",
		Long: "Follows this core's `serve --read-only` stream and prints a stream's event lines: one `notification` " +
			"for each notification the first time it comes (its data the notification), and one `status` each time the " +
			"app's health changes from what it was when this started (its data the health and its reasons). Its cursor is " +
			"the time of the newest notification printed: with $" + streams.CursorEnv + " empty or not a time (a first start) " +
			"it prints the time it started and nothing from before; with one, the notifications the core kept from an hour " +
			"before it (those the stream has seen are dropped by its runner).",
		Annotations: readOnly(),
		Args:        cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			c, err := remote.Dial(cmd.Context(), serve.Command{Path: exe, Args: []string{"--config", a.Layout.Config(), "serve", "--read-only"}}, true)
			if err != nil {
				return err
			}
			stop := context.AfterFunc(cmd.Context(), func() { _ = c.Close() })
			defer stop()
			defer func() { _ = c.Close() }()
			err = printEvents(cmd.Context(), cmd.OutOrStdout(), c, os.Getenv(streams.CursorEnv), time.Now())
			if cmd.Context().Err() != nil {
				return nil
			}
			return err
		}),
	}
	return notATool(lasting(cmd), "a stream's events, for as long as it runs")
}

const cursorSlack = time.Hour

func printEvents(ctx context.Context, w io.Writer, c *remote.Client, cursor string, now time.Time) error {
	out := json.NewEncoder(w)
	var health runstatus.Health
	res, err := c.Do(ctx, "status", nil)
	if err == nil {
		err = res.Err()
	}
	var st runstatus.Status
	if err == nil {
		err = json.Unmarshal(res.Output, &st)
	}
	if err != nil {
		return err
	}
	health = st.Health
	after, err := time.Parse(time.RFC3339Nano, cursor)
	first := err != nil
	if first {
		after = now
		if err := out.Encode(map[string]string{"cursor": after.Format(time.RFC3339Nano)}); err != nil {
			return err
		}
	}
	newest := after
	printed := map[string]bool{}
	emit := func(n notifications.Notification, skipped bool) error {
		if printed[n.ID] {
			return nil
		}
		printed[n.ID] = true
		if skipped {
			return nil
		}
		if err := out.Encode(appEvent{ID: n.ID, Type: "notification", At: n.At.Format(time.RFC3339Nano), Data: n}); err != nil {
			return err
		}
		if !n.At.After(newest) {
			return nil
		}
		newest = n.At
		return out.Encode(map[string]string{"cursor": newest.Format(time.RFC3339Nano)})
	}
	for m := range c.Events() {
		switch {
		case m.Type == "replay":
			for _, n := range m.Replay {
				if err := emit(n, first || n.At.Before(after.Add(-cursorSlack))); err != nil {
					return err
				}
			}
		case m.Type == "notification" && m.Notification != nil:
			if err := emit(*m.Notification, false); err != nil {
				return err
			}
		case m.Type == "status" && m.Status != nil && m.Status.Health != health:
			health = m.Status.Health
			at := m.Status.UpdatedAt.Format(time.RFC3339Nano)
			if err := out.Encode(appEvent{ID: "status:" + at, Type: "status", At: at, Data: healthChange{Health: health, Reasons: m.Status.Reasons}}); err != nil {
				return err
			}
		}
	}
	return c.Err()
}
