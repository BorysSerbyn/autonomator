package cli

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
)

func newNotificationsCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "notifications", Short: "Notifications the core recorded for frontends to deliver"}
	cmd.AddCommand(newNotificationsListCmd(), newNotificationsDeliveredCmd(), newNotificationsOpenCmd(), newNotificationsAckCmd())
	return cmd
}

func newNotificationsListCmd() *cobra.Command {
	var filter notifications.Filter
	var limit int
	var scope listScope
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List notifications, those waiting to be acknowledged first, then the rest, each newest first",
		Long: "Every one of the app's notifications, as the Notifications screen shows them: those waiting for me to " +
			"acknowledge them first, then the rest, each newest first (with --pending, the order to deliver them in: " +
			"oldest first). Each has a source: system (the app's own: an " + edge.Noun + " or stream that turned red or recovered; " +
			"a catch-up's end; an app not reopened; an update; setup) or run (what an " + edge.Noun + " asked for in its run, through a plugin such " +
			"as notify_me, or a program's $PA_NOTIFY); and waiting, while it waits for `notifications ack`. A remote's are " +
			"those of its last snapshot (the newest and the oldest waiting); --remote with --before asks it for the next page.",
		Annotations: readOnly(),
		Args:        cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			if filter.Waiting && filter.Acknowledged {
				return errors.New("--waiting and --acknowledged exclude each other")
			}
			if filter.Source != "" && filter.Source != notifications.SourceSystem && filter.Source != notifications.SourceRun {
				return fmt.Errorf("--source is %s or %s", notifications.SourceSystem, notifications.SourceRun)
			}
			if limit < 0 {
				return errors.New("--limit can't be negative")
			}
			list, err := listNotifications(cmd, a, scope, filter, limit)
			if err != nil {
				return err
			}
			for i := range list {
				views.Listed(&list[i])
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), list)
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "ID\tAT\tSOURCE\tTITLE\tDELIVERED\tACKNOWLEDGED")
			for _, n := range list {
				delivered, acked := "no", ""
				if n.DeliveredAt != nil {
					delivered = "yes"
				}
				switch {
				case n.Waiting:
					acked = "waiting"
				case n.AcknowledgedAt != nil:
					acked = "yes"
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", n.ID, n.At.Local().Format("Mon Jan 2 15:04"), n.Source, n.Title, delivered, acked)
			}
			return tw.Flush()
		}),
	}
	cmd.Flags().BoolVar(&filter.Pending, "pending", false, "only those not delivered yet, oldest first")
	cmd.Flags().BoolVar(&filter.Waiting, "waiting", false, "only those waiting for me to acknowledge them")
	cmd.Flags().BoolVar(&filter.Acknowledged, "acknowledged", false, "only those I've acknowledged")
	cmd.Flags().StringVar(&filter.Source, "source", "", "only those of a source: system (the app's own) or run (what an "+edge.Noun+" asked for)")
	cmd.Flags().IntVar(&limit, "limit", 0, "at most this many, the first in the order listed (0: all)")
	cmd.Flags().StringVar(&filter.Before, "before", "", "the page after this notification (an ID), with --remote (asked of it now) or --local")
	scope.flags(cmd)
	jsonFlag(cmd.Flags(), []notifications.ListedNotification{})
	return served(cmd, false)
}

func listNotifications(cmd *cobra.Command, a *engine.App, scope listScope, filter notifications.Filter, limit int) ([]notifications.ListedNotification, error) {
	switch {
	case filter.Before == "" || scope.local:
		return a.ListNotifications(scope.sources(a), filter, limit)
	case scope.remote == "":
		return nil, errors.New("--before needs --remote (or --local)")
	}
	res, err := forward(cmd, a, scope.remote, "notifications list", nil, nil)
	if err != nil {
		return nil, err
	}
	list := []notifications.ListedNotification{}
	if err := json.Unmarshal(res.Output, &list); err != nil {
		return nil, fmt.Errorf("%s: %w", scope.remote, err)
	}
	return a.FromRemote(scope.remote, list), nil
}

func newNotificationsDeliveredCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "delivered <id>...",
		Short:       "Mark notifications delivered (frontends call this after showing them)",
		Annotations: map[string]string{annNotReadOnly: "only frontends deliver notifications"},
		Args:        cobra.MinimumNArgs(1),
		RunE: withApp(func(_ *cobra.Command, a *engine.App, args []string) error {
			return a.MarkDelivered(args, time.Now())
		}),
	}
}

func newNotificationsOpenCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "open <id>",
		Short: "Say what clicking a notification shows, and acknowledge it if it waits (frontends call this on a click)",
		Long: "Clicking one of the app's notifications opens what it's about: its link, when it has one, with the " +
			"system's default handler (open-url); else one about an " + edge.Noun + " shows its window, on the run it's " +
			"about if any (show-run; on its gaps, gaps, for a catch-up's end), one about a stream shows the stream's (show-stream), one about an update shows the app's updates (show-updates: Updates in the app's window), one about setup having steps left shows setup (show-setup: Setup " +
			"in the app's window), any other " +
			"about the app itself shows the app (show-app). " +
			"The frontend shows it; this opens nothing. One waiting for me to acknowledge it is acknowledged " +
			"(acknowledged), as `notifications ack` would: opening it is seeing it. Only a click calls this, never " +
			"dismissing one.",
		Args: cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			out, err := remoteOr(cmd, a, args, func() (engine.ClickOutput, error) { return a.Click(args[0], time.Now()) })
			if err != nil {
				return err
			}
			views.Aim(&out.Target)
			text := strings.TrimSpace(out.Action + " " + cmp.Or(out.Run, out.Hook, out.Stream, out.URL))
			if out.Acknowledged {
				text += " (acknowledged)"
			}
			return emit(cmd, out, text)
		}),
	}
	jsonFlag(cmd.Flags(), engine.ClickOutput{})
	return served(cmd, false)
}

type AckOutput struct {
	Acknowledged []notifications.Notification `json:"acknowledged"`
}

func (v *AckOutput) qualify(o origin) {
	for i := range v.Acknowledged {
		qualify(o, &v.Acknowledged[i])
	}
}

func newNotificationsAckCmd() *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:   "ack [<id>...]",
		Short: "Acknowledge notifications waiting for it",
		Long: "Acknowledges notifications waiting for me to acknowledge them (`notifications list --waiting`): " +
			"they stop waiting, and once none waits, health no longer counts them. One acknowledged already stays so.",
		Args: func(_ *cobra.Command, args []string) error {
			if all == (len(args) > 0) {
				return fmt.Errorf("name the notifications to acknowledge, or pass --all")
			}
			return nil
		},
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			done, failed := acknowledge(cmd, a, args, all)
			if failed != nil && len(done) == 0 {
				return failed
			}
			for i := range done {
				views.Note(&done[i])
			}
			titles := make([]string, len(done))
			for i, n := range done {
				titles[i] = n.Title
			}
			text := "Nothing was waiting."
			if len(done) > 0 {
				text = fmt.Sprintf("Acknowledged %d: %s", len(done), strings.Join(titles, "; "))
			}
			for i := range done {
				views.Aim(&done[i].Target)
			}
			if err := emit(cmd, AckOutput{Acknowledged: done}, text); err != nil {
				return err
			}
			return failed
		}),
	}
	cmd.Flags().BoolVar(&all, "all", false, "every notification waiting on this core (not its remotes')")
	jsonFlag(cmd.Flags(), AckOutput{})
	return served(cmd, false)
}

func acknowledge(cmd *cobra.Command, a *engine.App, ids []string, all bool) ([]notifications.Notification, error) {
	var mine []string
	theirs := map[string][]string{}
	for _, id := range ids {
		if r, n := remote.Split(id); r != "" {
			theirs[r] = append(theirs[r], n)
		} else {
			mine = append(mine, id)
		}
	}
	done := []notifications.Notification{}
	if len(mine) > 0 || all {
		var err error
		if done, err = a.Acknowledge(mine, all, time.Now()); err != nil {
			return nil, err
		}
	}
	for _, r := range slices.Sorted(maps.Keys(theirs)) {
		acked, err := acknowledgeOn(cmd, a, r, theirs[r])
		done = append(done, acked...)
		if err != nil {
			return done, err
		}
	}
	return done, nil
}

func acknowledgeOn(cmd *cobra.Command, a *engine.App, r string, ids []string) ([]notifications.Notification, error) {
	reqs := make([]map[string]any, len(ids))
	for i, id := range ids {
		req, err := requestArgs(cmd, r, "notifications ack", []string{id})
		if err != nil {
			return nil, err
		}
		reqs[i] = req
	}
	answers, err := a.OnRemoteEach(cmd.Context(), r, "notifications ack", reqs)
	var done []notifications.Notification
	for i, res := range answers {
		if why := res.Err(); why != nil {
			return done, failedOn(r, ids[i:i+1], why)
		}
		var out AckOutput
		if err := decodeAnswer(cmd, a, res, r, &out); err != nil {
			return done, err
		}
		done = append(done, out.Acknowledged...)
	}
	return done, err
}
