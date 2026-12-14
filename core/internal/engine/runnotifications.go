package engine

import (
	"errors"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

const NotifyLimit = 20

func (h *host) Notify(n pluginapi.Notice) (string, error) {
	run := h.run.Run
	note, err := addRunNotification(h.a.Layout, run.Hook, h.a.SectionOf(run.Hook), run.ID, n, time.Now)
	return note.ID, err
}

func addRunNotification(files Layout, name, section, runID string, n pluginapi.Notice, clock func() time.Time) (notifications.Notification, error) {
	if err := notifications.Valid(n.Title, n.Body, n.URL, n.Acknowledge); err != nil {
		return notifications.Notification{}, err
	}
	note, err := notifications.AddRun(files.Notifications(), notifications.Notification{
		Source: notifications.SourceRun, Title: n.Title, Body: n.Body, Urgent: n.Urgent, Acknowledge: n.Acknowledge,
		Target: runstatus.Target{URL: n.URL, Hook: name, Section: section, Run: runID},
	}, clock, notificationKeep(files), NotifyLimit)
	if err != nil || !note.Acknowledge {
		return note, err
	}
	return note, syncWaiting(files, clock())
}

func (a *App) Acknowledge(ids []string, all bool, now time.Time) ([]notifications.Notification, error) {
	if len(ids) == 0 && !all {
		return nil, errors.New("name the notifications to acknowledge, or all of them")
	}
	done, err := notifications.Acknowledge(a.Layout.Notifications(), ids, all, now)
	if err != nil {
		return nil, err
	}
	return done, syncWaiting(a.Layout, now)
}

type ClickOutput struct {
	Notification string `json:"notification"`
	runstatus.Target
	Acknowledged bool `json:"acknowledged,omitempty" desc:"Acknowledged is true when the click acknowledged it: it was waiting\nfor me to acknowledge it, and no longer is."`
}

func (a *App) Click(id string, now time.Time) (ClickOutput, error) {
	done, err := a.Acknowledge([]string{id}, false, now)
	if err != nil {
		return ClickOutput{Target: runstatus.Target{Action: "show-app"}}, err
	}
	n, acked := notifications.Notification{}, len(done) == 1
	if acked {
		n = done[0]
	} else {
		n, err = notifications.Get(a.Layout.Notifications(), id)
	}
	out := ClickOutput{Notification: n.ID, Target: n.Target, Acknowledged: acked}
	if out.Action == "" {
		out.Action = "show-app"
	}
	return out, err
}

func syncWaiting(files Layout, now time.Time) error {
	return runstatus.SetWaiting(files.RunStatus(), func() ([]runstatus.Waiting, error) {
		f, err := notifications.Load(files.Notifications())
		if err != nil {
			return nil, err
		}
		var out []runstatus.Waiting
		for _, n := range f.Waiting() {
			out = append(out, runstatus.Waiting{ID: n.ID, Title: n.Title})
		}
		return out, nil
	}, now)
}
