package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

var watchRetry = time.Second

func (c *Client) Status(ctx context.Context, v StatusQuery) (*StatusFacts, error) {
	return c.ask(ctx, askStatus, argsFor(v))
}

func (c *Client) WatchStatus(ctx context.Context, v StatusQuery, each func(*StatusFacts)) error {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	v.Follow = true
	follow(ctx, c, asksFor(v.Detail), v, aHangingDaemonIsDown, func(why error) {
		if errors.Is(why, errDaemonDown) {
			each(daemonDown())
		} else {
			stop(why)
		}
	}, each)
	if why := context.Cause(ctx); !errors.Is(why, context.Canceled) {
		return why
	}
	return nil
}

func (c *Client) WatchOwnNotifications(ctx context.Context, each func(*notifications.File)) {
	follow(ctx, c, askNotifications, notifications.Which{Whose: runstatus.Whose{Own: true}}, silentUntilThereAreNews, func(error) {}, each)
}

func (c *Client) WatchLastChange(ctx context.Context, each func(moved time.Time)) {
	follow(ctx, c, askLastChange, struct{}{}, silentUntilThereAreNews, func(error) {}, func(moved *time.Time) { each(*moved) })
}

const (
	aHangingDaemonIsDown    = 45 * time.Second
	silentUntilThereAreNews = time.Duration(math.MaxInt64)
)

func follow[Q, Part any](ctx context.Context, c *Client, what string, which Q, silence time.Duration, none func(why error), each func(*Part)) {
	l := serve.NewLink(c.daemon, nil, func(st serve.LinkState[Part, any]) {
		if st.State != serve.Connected {
			none(errDaemonDown)
			return
		}
		go func() {
			if res, err := st.Client.Do(ctx, what, argsFor(which)); err == nil && res.Err() != nil {
				none(res.Err())
			}
		}()
	}, func(m serve.Message[Part, any]) {
		switch {
		case m.Type != "status":
		case m.Response != nil:
			none(m.Response.Err())
		case m.Status != nil:
			each(m.Status)
		}
	})
	l.Silence, l.MinBackoff, l.MaxBackoff = silence, watchRetry, watchRetry
	l.Run(ctx)
}

func followAll[T any](ctx context.Context, c *Client, what string, each func(T, error)) {
	follow(ctx, c, what, struct{}{}, silentUntilThereAreNews, func(why error) {
		var none T
		each(none, why)
	}, func(is *T) { each(*is, nil) })
}

func (c *Client) ask(ctx context.Context, command string, args map[string]any) (*StatusFacts, error) {
	out, err := c.askFor(ctx, command, args, io.Discard)
	if errors.Is(err, errDaemonDown) {
		return daemonDown(), nil
	}
	if err != nil {
		return nil, err
	}
	var s StatusFacts
	return &s, json.Unmarshal(out, &s)
}

func daemonDown() *StatusFacts {
	why := []runstatus.Reason{problem.Problem{What: said.T("the daemon isn't running, or stopped responding"), Fix: said.T(said.Cmd("login-items", "start")),
		Severity: problem.Error, Opens: runstatus.Target{Action: "show-app"}}.Reason()}
	return &StatusFacts{Status: runstatus.Status{SchemaVersion: runstatus.SchemaVersion, Nodes: []runstatus.Node{{Key: "core",
		Status: runstatus.NodeStatus{Health: runstatus.HealthError, Idling: true}, Problems: why, Target: runstatus.Target{Action: "show-app"}}}}}
}
