package engine

import (
	"context"
	"errors"
	"io"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (c *Client) Acknowledge(ids []string, all bool) ([]notifications.Notification, error) {
	if len(ids) == 0 && !all {
		return nil, errors.New("name the notifications to acknowledge, or all of them")
	}
	return answered[[]notifications.Notification](c, &acknowledgeAct{IDs: ids, All: all})
}

type acknowledgeAct struct {
	IDs []string
	All bool
}

func (x *acknowledgeAct) act(_ context.Context, d *daemon, _ io.Writer) (any, error) {
	return d.live.acknowledge(x.IDs, x.All)
}

type ClickOutput struct {
	Notification string `json:"notification"`
	runstatus.Target
	Acknowledged bool `json:"acknowledged,omitempty" desc:"Acknowledged is true when the click acknowledged it: it was waiting\nfor me to acknowledge it, and no longer is."`
}

func (c *Client) Click(id string) (ClickOutput, error) {
	done, err := c.Acknowledge([]string{id}, false)
	if err != nil {
		return ClickOutput{Target: runstatus.Target{Action: "show-app"}}, err
	}
	n, acked := notifications.Notification{}, len(done) == 1
	if acked {
		n = done[0]
	} else {
		var standing notifications.Standing
		standing, err = c.notification(id)
		n = standing.Notification
	}
	return ClickOutput{Notification: n.ID, Target: n.Readable().Target, Acknowledged: acked}, err
}
