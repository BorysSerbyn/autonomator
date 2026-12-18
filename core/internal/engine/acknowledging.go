package engine

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (a *App) Acknowledge(ids []string, all bool, now time.Time) ([]notifications.Notification, error) {
	if len(ids) == 0 && !all {
		return nil, errors.New("name the notifications to acknowledge, or all of them")
	}
	return answered[[]notifications.Notification](a, &acknowledgeAct{IDs: ids, All: all, At: now})
}

type acknowledgeAct struct {
	IDs []string
	All bool
	At  time.Time
}

func (x *acknowledgeAct) act(_ context.Context, d *daemon, _ io.Writer) (any, error) {
	return d.live.acknowledge(x.IDs, x.All, x.At)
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
