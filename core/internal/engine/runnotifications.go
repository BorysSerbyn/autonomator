package engine

import (
	"errors"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

func (h *host) Notify(n pluginapi.Notice) (string, error) {
	run := h.run.Run
	note, err := addRunNotification(h.a.Layout, run.Routine, h.a.isHookRun(run.Routine), run.ID, n, time.Now())
	return note.ID, err
}

func addRunNotification(files Layout, name string, hook bool, runID string, n pluginapi.Notice, now time.Time) (notifications.Notification, error) {
	note, err := addNotification(files, notifications.Notification{
		Kind: notifications.KindRun, Title: n.Title, Body: n.Body, URL: n.URL, Urgent: n.Urgent, Acknowledge: n.Acknowledge,
		Routine: name, Run: runID, Hook: hook,
	}, now)
	if err != nil || !note.Acknowledge {
		return note, err
	}
	return note, syncWaiting(files, now)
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

func (a *App) Open(id string, now time.Time) (notifications.Notification, bool, error) {
	done, err := a.Acknowledge([]string{id}, false, now)
	if err != nil {
		return notifications.Notification{}, false, err
	}
	if len(done) == 1 {
		return done[0], true, nil
	}
	n, err := notifications.Get(a.Layout.Notifications(), id)
	return n, false, err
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

func (a *App) isHookRun(name string) bool {
	s, ok := subjectNamed(a.Layout, name)
	return ok && s.hook
}
