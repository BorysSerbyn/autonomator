package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

var watchRetry = time.Second

func (c *Client) Status(ctx context.Context, v StatusQuery) (*StatusFacts, error) {
	return c.ask(ctx, askStatus, v.args())
}

func (v StatusQuery) args() map[string]any {
	return map[string]any{"head": v.Head, "detail": string(v.normal().Detail), "check": v.Check, "own": v.Own}
}

func (c *Client) WatchStatus(ctx context.Context, v StatusQuery, each func(*StatusFacts)) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	show := changes(each)
	var refused atomic.Pointer[error]
	l := serve.NewLink(c.daemon, nil, func(st serve.LinkState[StatusFacts, notifications.Standing]) {
		if st.State != serve.Connected {
			show(daemonDown())
			return
		}
		go func() {
			if res, err := st.Client.Do(ctx, askWatch, v.args()); err == nil && res.Err() != nil {
				err = res.Err()
				refused.Store(&err)
				stop()
			}
		}()
	}, func(m serve.Message[StatusFacts, notifications.Standing]) {
		if m.Type == "status" && m.Status != nil {
			show(m.Status)
		}
	})
	l.MinBackoff, l.MaxBackoff = watchRetry, watchRetry
	l.Run(ctx)
	if err := refused.Load(); err != nil {
		return *err
	}
	return nil
}

func (c *Client) WatchJudgements(ctx context.Context, each func()) {
	l := serve.NewLink(c.daemon, nil, func(st remote.LinkState) {
		if st.State != serve.Connected {
			each()
			return
		}
		go func() { _, _ = st.Client.Do(ctx, askJudgements, nil) }()
	}, func(m remote.Message) {
		if m.Type == "ping" {
			each()
		}
	})
	l.MinBackoff, l.MaxBackoff = watchRetry, watchRetry
	l.Run(ctx)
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
