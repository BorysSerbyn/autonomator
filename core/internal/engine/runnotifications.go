package engine

import (
	"errors"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/former"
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

func (c *ClickOutput) UnmarshalJSON(b []byte) error {
	type plain ClickOutput
	return former.Unmarshal(b, (*plain)(c))
}

type ClickOutput struct {
	Notification string `json:"notification"`
	Action       string `json:"action" jsonschema:"enum=open-url,enum=show-run,enum=show-stream,enum=show-updates,enum=show-setup,enum=show-app" desc:"Action is what to show: open-url (the notification has a link: open\nURL with the system's default handler), show-run (it's about a routine\nor hook: its window, on its run if there's one), show-stream (about a\nstream: its window), show-updates (about an update: the\napp's updates, its window's Updates), show-setup (about setup having\nsteps left: its window's Setup) or show-app (about the app itself: the\napp)."`
	URL          string `json:"url,omitempty" desc:"URL, for open-url: an http or https link."`
	Routine      string `json:"routine,omitempty" desc:"Routine and Run, for show-run."`
	Run          string `json:"run,omitempty"`
	Hook         bool   `json:"hook,omitempty" desc:"Hook is true when Routine names a hook: show the hook's window."`
	Gaps         bool   `json:"gaps,omitempty" desc:"Gaps is true, with show-run, when it's about its gaps (a catch-up's\nend): show its window on its gaps."`
	Stream       string `json:"stream,omitempty" desc:"Stream, for show-stream."`
	Acknowledged bool   `json:"acknowledged,omitempty" desc:"Acknowledged is true when the click acknowledged it: it was waiting\nfor me to acknowledge it, and no longer is."`
}

func (a *App) Click(id string, now time.Time) (ClickOutput, error) {
	n, acked, err := a.open(id, now)
	return click(n, acked), err
}

func click(n notifications.Notification, acked bool) ClickOutput {
	out := ClickOutput{Notification: n.ID, Action: "show-app", Acknowledged: acked}
	switch {
	case n.URL != "":
		out.Action, out.URL = "open-url", n.URL
	case n.Routine != "" || n.Run != "":
		out.Action, out.Routine, out.Run, out.Hook, out.Gaps = "show-run", n.Routine, n.Run, n.Hook, n.Gaps
	case n.Stream != "":
		out.Action, out.Stream = "show-stream", n.Stream
	case n.Update:
		out.Action = "show-updates"
	case n.Setup:
		out.Action = "show-setup"
	}
	return out
}

func (a *App) open(id string, now time.Time) (notifications.Notification, bool, error) {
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
