package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/words"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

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
	}, clock())
}
