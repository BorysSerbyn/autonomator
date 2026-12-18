package engine

import (
	"errors"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/words"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

const NotifyLimit = 20

func (h *host) Notify(n pluginapi.Notice) (string, error) {
	run := h.run.Run
	note, err := h.a.addRunNotification(run.Hook, h.a.SectionOf(run.Hook), run.ID, n, time.Now)
	return note.ID, err
}

func (a *App) addRunNotification(name, section, runID string, n pluginapi.Notice, clock func() time.Time) (notifications.Notification, error) {
	if err := notifications.Valid(n.Title, n.Body, n.URL, n.Acknowledge); err != nil {
		return notifications.Notification{}, err
	}
	return a.notify(notifications.Notification{
		Source: notifications.SourceRun, Title: words.Clip(n.Title, words.LineCap), Body: words.Clip(n.Body, words.BodyCap), Urgent: n.Urgent, Acknowledge: n.Acknowledge,
		Target: runstatus.Target{URL: n.URL, Hook: name, Section: section, Run: runID},
	}, NotifyLimit, clock())
}

func (a *App) Acknowledge(ids []string, all bool, now time.Time) ([]notifications.Notification, error) {
	if len(ids) == 0 && !all {
		return nil, errors.New("name the notifications to acknowledge, or all of them")
	}
	f, err := a.Notifications()
	if err != nil {
		return nil, err
	}
	done, err := f.Acknowledge(ids, all, now)
	if err != nil || len(done) == 0 {
		return done, err
	}
	return done, a.change(&acknowledged{IDs: ids, All: all, At: now})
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
		var f *notifications.File
		if f, err = a.Notifications(); err == nil {
			n, err = f.Get(id)
		}
	}
	return ClickOutput{Notification: n.ID, Target: n.Readable().Target, Acknowledged: acked}, err
}
