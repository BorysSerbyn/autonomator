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
			"app's health changes (its data the health and its reasons). With $" + streams.CursorEnv + " empty (a first " +
			"start) it prints a cursor and nothing from before; with one, every notification the core keeps, for the " +
			"stream's runner to drop those it has seen.",
		Annotations: readOnly(),
		Args:        cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			c, err := serve.Dial[runstatus.Status, notifications.Notification](cmd.Context(),
				serve.Command{Path: exe, Args: []string{"--config", a.Layout.Config(), "serve", "--read-only"}}, nil)
			if err != nil {
				return err
			}
			stop := context.AfterFunc(cmd.Context(), func() { _ = c.Close() })
			defer stop()
			defer func() { _ = c.Close() }()
			err = printEvents(cmd.OutOrStdout(), c, os.Getenv(streams.CursorEnv) != "")
			if cmd.Context().Err() != nil {
				return nil
			}
			return err
		}),
	}
	return notATool(lasting(cmd), "a stream's events, for as long as it runs")
}

func printEvents(w io.Writer, c *remote.Client, resuming bool) error {
	out := json.NewEncoder(w)
	if !resuming {
		if err := out.Encode(map[string]string{"cursor": "started"}); err != nil {
			return err
		}
	}
	printed := map[string]bool{}
	var health runstatus.Health
	for m := range c.Events() {
		var ev *appEvent
		switch {
		case m.Type == "notification" && m.Notification != nil:
			n := *m.Notification
			if !printed[n.ID] && (resuming || !m.Replayed) {
				ev = &appEvent{ID: n.ID, Type: "notification", At: n.At.Format(time.RFC3339), Data: n}
			}
			printed[n.ID] = true
		case m.Type == "status" && m.Status != nil && m.Status.Health != health:
			health = m.Status.Health
			at := m.Status.UpdatedAt.Format(time.RFC3339Nano)
			ev = &appEvent{ID: "status:" + at, Type: "status", At: at, Data: healthChange{Health: health, Reasons: m.Status.Reasons}}
		}
		if ev != nil {
			if err := out.Encode(ev); err != nil {
				return err
			}
		}
	}
	return c.Err()
}
