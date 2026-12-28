package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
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
	var watch bool
	var scope listScope
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List notifications, those waiting to be acknowledged first, then the rest, each newest first",
		Long: "Every one of the app's notifications, as the Notifications screen shows them: those waiting for me to " +
			"acknowledge them first, then the rest, each newest first (with --pending, the order to deliver them in: " +
			"oldest first). Each has a source: system (the app's own: an " + edge.Noun + " or stream that turned red or recovered; " +
			"a catch-up's end; an app not reopened; an update) or run (what an " + edge.Noun + " asked for in its run, through a plugin such " +
			"as notify_me, or a program's $PA_NOTIFY); and waiting, while it waits for `notifications ack`. A remote's are " +
			"those it sent this core since it was added, as it changed them (acknowledged, say), kept as this core keeps its own. --watch prints the list " +
			"again, one JSON line each time it changes, until stopped, and an error instead while the daemon is down (frontends follow it so).",
		Annotations: readOnly(),
		Args:        cobra.NoArgs,
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, _ []string) error {
			if filter.Waiting && filter.Acknowledged {
				return errors.New("--waiting and --acknowledged exclude each other")
			}
			if filter.Source != "" && filter.Source != notifications.SourceSystem && filter.Source != notifications.SourceRun {
				return fmt.Errorf("--source is %s or %s", notifications.SourceSystem, notifications.SourceRun)
			}
			if limit < 0 {
				return errors.New("--limit can't be negative")
			}
			from := notifications.Which{Own: scope.local, Remote: scope.remote}
			if watch {
				return watchNotifications(cmd.Context(), client, from, filter, limit, cmd.OutOrStdout())
			}
			list, err := client.ListNotifications(from, filter, limit)
			if err != nil {
				return err
			}
			list = withIcons(list)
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
				case n.Acknowledged():
					acked = "yes"
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", n.ID, n.At.Local().Format("Mon Jan 2 15:04"), n.Source, n.Title, delivered, acked)
			}
			return tw.Flush()
		}),
	}
	cmd.Flags().BoolVar(&filter.Pending, "pending", false, "only those not delivered yet and not acknowledged, oldest first")
	cmd.Flags().BoolVar(&filter.Waiting, "waiting", false, "only those waiting for me to acknowledge them")
	cmd.Flags().BoolVar(&filter.Acknowledged, "acknowledged", false, "only those I've acknowledged")
	cmd.Flags().StringVar(&filter.Source, "source", "", "only those of a source: system (the app's own) or run (what an "+edge.Noun+" asked for)")
	cmd.Flags().IntVar(&limit, "limit", 0, "at most this many, the first in the order listed (0: all)")
	cmd.Flags().BoolVar(&watch, "watch", false, "print it again, as one JSON line, each time it changes (until stopped)")
	hideFromTools(cmd, "watch")
	scope.flags(cmd)
	jsonFlag(cmd.Flags(), []notifications.ListedNotification{})
	return cmd
}

func watchNotifications(ctx context.Context, client *engine.Client, from notifications.Which, filter notifications.Filter, limit int, w io.Writer) error {
	return eachOnALine(ctx, w, func(ctx context.Context, print func(any)) error {
		return client.WatchListedNotifications(ctx, from, filter, limit, func(list []notifications.ListedNotification) { print(withIcons(list)) },
			func(err error) { print(ErrorOutput{Error: err.Error()}) })
	})
}

func withIcons(list []notifications.ListedNotification) []notifications.ListedNotification {
	shown := slices.Clone(list)
	for i := range shown {
		views.Listed(&shown[i])
	}
	return shown
}

type DeliveredOutput struct {
	Delivered []string `json:"delivered" desc:"Delivered are those this marked: the others were marked already."`
}

func newNotificationsDeliveredCmd() *cobra.Command {
	var undo bool
	cmd := &cobra.Command{
		Use:   "delivered <id>...",
		Short: "Mark notifications delivered, and say which weren't yet (frontends call this before showing them)",
		Long: "Marks notifications delivered, and gives those it marked. A frontend shows those alone, so of several frontends " +
			"that hear of one at the same time, only the first shows it. With --undo they're pending again: it's for one that couldn't be shown.",
		Args: cobra.MinimumNArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			at := new(time.Now())
			if undo {
				at = nil
			}
			marked, err := client.MarkDelivered(args, at)
			if err != nil {
				return err
			}
			return emit(cmd, DeliveredOutput{Delivered: marked}, strings.Join(marked, "\n"))
		}),
	}
	cmd.Flags().BoolVar(&undo, "undo", false, "mark them not delivered after all")
	jsonFlag(cmd.Flags(), DeliveredOutput{})
	return cmd
}

func newNotificationsOpenCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "open <id>",
		Short: "Say what clicking a notification shows, and acknowledge it if it waits (frontends call this on a click)",
		Long: "Clicking one of the app's notifications opens what it's about: its link, when it has one, with the " +
			"system's default handler (open-url); else one about an " + edge.Noun + " shows its window, on the run it's " +
			"about if any (show-run; on its gaps, gaps, for a catch-up's end), one about a stream shows the stream's (show-stream), one about an update shows the app's updates (show-updates: Updates in the app's window), any other " +
			"about the app itself shows the app (show-app). One from a remote about its app shows the remote among the remotes " +
			"(show-remotes). " +
			"The frontend shows it; this opens nothing. One waiting for me to acknowledge it is acknowledged " +
			"(acknowledged), as `notifications ack` would: opening it is seeing it. Only a click calls this, never " +
			"dismissing one.",
		Args: cobra.ExactArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			out, err := remoteOr(cmd, client, args, func() (engine.ClickOutput, error) { return client.Click(args[0]) })
			if err != nil {
				return err
			}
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
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			done, failed := acknowledge(cmd, client, args, all)
			if failed != nil && len(done) == 0 {
				return failed
			}
			titles := make([]string, len(done))
			for i, n := range done {
				titles[i] = n.Title
			}
			text := "Nothing was waiting."
			if len(done) > 0 {
				text = fmt.Sprintf("Acknowledged %d: %s", len(done), strings.Join(titles, "; "))
			}
			if err := emit(cmd, AckOutput{Acknowledged: done}, text); err != nil {
				return err
			}
			return failed
		}),
	}
	cmd.Flags().BoolVar(&all, "all", false, "every notification waiting: what `list --waiting` shows, its remotes' included")
	jsonFlag(cmd.Flags(), AckOutput{})
	return served(cmd, false)
}

func acknowledge(cmd *cobra.Command, client *engine.Client, ids []string, all bool) ([]notifications.Notification, error) {
	if all {
		waiting, err := client.ListNotifications(notifications.Which{}, notifications.Filter{Waiting: true}, 0)
		if err != nil {
			return nil, err
		}
		for _, n := range waiting {
			ids = append(ids, n.ID)
		}
	}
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
		if done, err = client.Acknowledge(mine, all); err != nil {
			return nil, err
		}
	}
	var failed []error
	for _, r := range slices.Sorted(maps.Keys(theirs)) {
		acked, err := acknowledgeOn(cmd, client, r, theirs[r])
		done = append(done, acked...)
		failed = append(failed, err)
	}
	return done, errors.Join(failed...)
}

func acknowledgeOn(cmd *cobra.Command, client *engine.Client, r string, ids []string) ([]notifications.Notification, error) {
	reqs := make([]map[string]any, len(ids))
	for i, id := range ids {
		req, err := requestArgs(cmd, r, "notifications ack", []string{id})
		if err != nil {
			return nil, err
		}
		delete(req, "all")
		reqs[i] = req
	}
	answers, err := client.OnRemoteEach(cmd.Context(), r, "notifications ack", reqs)
	failed := []error{err}
	var done []notifications.Notification
	for i, res := range answers {
		if why := res.Err(); why != nil {
			failed = append(failed, failedOn(r, ids[i:i+1], why))
			continue
		}
		var out AckOutput
		if err := decodeAnswer(cmd, client, res, r, &out); err != nil {
			failed = append(failed, err)
			continue
		}
		done = append(done, out.Acknowledged...)
	}
	return done, errors.Join(failed...)
}
