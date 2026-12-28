package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

var watchRetry = time.Second

func (c *Client) Status(ctx context.Context, v StatusQuery) (*runstatus.Status, error) {
	return c.ask(ctx, askStatus, argsFor(v))
}

func (c *Client) WatchStatus(ctx context.Context, v StatusQuery, each func(*runstatus.Status)) error {
	show := changes(each)
	return follow(ctx, c, askWatch, v, aHangingDaemonIsDown, whenDown(func() { show(daemonDown()) }), show)
}

func (c *Client) OwnNotifications(ctx context.Context) <-chan *notifications.File {
	each := make(chan *notifications.File)
	go func() {
		_ = follow(ctx, c, askNotifications, notifications.Which{Own: true}, silentUntilThereAreNews, func(bool) {}, func(f *notifications.File) {
			select {
			case each <- f:
			case <-ctx.Done():
			}
		})
	}()
	return each
}

func (c *Client) WatchJudgements(ctx context.Context, each func()) {
	_ = hearFrom(ctx, c, askJudgements, nil, aHangingDaemonIsDown, whenDown(each), func(m serve.Message[any, any]) {
		if m.Type == "ping" {
			each()
		}
	})
}

const (
	aHangingDaemonIsDown    = 45 * time.Second
	silentUntilThereAreNews = time.Duration(math.MaxInt64)
)

func whenDown(do func()) func(connected bool) {
	return func(connected bool) {
		if !connected {
			do()
		}
	}
}

func follow[Q, Part any](ctx context.Context, c *Client, what string, which Q, silence time.Duration, moved func(connected bool), each func(*Part)) error {
	return hearFrom(ctx, c, what, argsFor(which), silence, moved, func(m serve.Message[Part, any]) {
		if m.Type == "status" && m.Status != nil {
			each(m.Status)
		}
	})
}

func hearFrom[Part any](ctx context.Context, c *Client, asked string, args map[string]any, silence time.Duration, moved func(connected bool), hears func(serve.Message[Part, any])) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var refused atomic.Pointer[error]
	l := serve.NewLink(c.daemon, nil, func(st serve.LinkState[Part, any]) {
		connected := st.State == serve.Connected
		moved(connected)
		if !connected {
			return
		}
		go func() {
			if res, err := st.Client.Do(ctx, asked, args); err == nil && res.Err() != nil {
				err = res.Err()
				refused.Store(&err)
				stop()
			}
		}()
	}, hears)
	l.Silence, l.MinBackoff, l.MaxBackoff = silence, watchRetry, watchRetry
	l.Run(ctx)
	if err := refused.Load(); err != nil {
		return *err
	}
	return nil
}

func (c *Client) ask(ctx context.Context, command string, args map[string]any) (*runstatus.Status, error) {
	out, err := c.askFor(ctx, command, args, io.Discard)
	if errors.Is(err, errDaemonDown) {
		return daemonDown(), nil
	}
	if err != nil {
		return nil, err
	}
	var s runstatus.Status
	return &s, json.Unmarshal(out, &s)
}

func daemonDown() *runstatus.Status {
	why := []runstatus.Reason{problem.Problem{What: said.T("the daemon isn't running, or stopped responding"), Fix: said.T(said.Cmd("login-items", "start")),
		Severity: problem.Error, Opens: runstatus.Target{Action: "show-app"}}.Reason()}
	return &runstatus.Status{SchemaVersion: runstatus.SchemaVersion, Nodes: []runstatus.Node{{Key: "core",
		Status: runstatus.NodeStatus{Health: runstatus.HealthError, Idling: true}, Problems: why, Target: runstatus.Target{Action: "show-app"}}}}
}
