package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

const (
	askStatus     = "status"
	askChanged    = "changed"
	askApply      = "apply"
	askQuestion   = "question"
	askPermission = "permission"
	askWatch      = "watch"
)

var watchRetry = time.Second

func (a *App) Status(ctx context.Context, v StatusQuery) (*runstatus.Status, error) {
	return a.ask(ctx, askStatus, v.args())
}

func (v StatusQuery) args() map[string]any {
	return map[string]any{"head": v.Head, "detail": string(v.normal().Detail), "check": v.Check}
}

func (a *App) Changed() error {
	ctx, cancel := context.WithTimeout(context.Background(), answerWait)
	defer cancel()
	_, err := a.ask(ctx, askChanged, nil)
	return err
}

func (a *App) WatchStatus(ctx context.Context, v StatusQuery, each func(*runstatus.Status)) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var last []byte
	show := func(s *runstatus.Status) {
		if b, err := json.Marshal(s); err == nil && !bytes.Equal(b, last) {
			last = b
			each(s)
		}
	}
	var refused atomic.Pointer[error]
	l := serve.NewLink(a.Layout.DaemonSocket(), nil, func(st remote.LinkState) {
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
	}, func(m remote.Message) {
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

func (a *App) ask(ctx context.Context, command string, args map[string]any) (*runstatus.Status, error) {
	out, err := a.askFor(ctx, command, args)
	if errors.Is(err, errDaemonDown) {
		return daemonDown(), nil
	}
	if err != nil {
		return nil, err
	}
	var s runstatus.Status
	return &s, json.Unmarshal(out, &s)
}

var errDaemonDown error = &said.Error{Text: said.T("the daemon isn't running, or stopped responding: start it with `", said.Cmd("login-items", "start"), "`")}

var errDaemonBusy error = &said.Error{Text: said.T("the daemon is running but didn't answer in time: it may still be starting, so try again in a moment")}

var startingWait = 10 * time.Second

func (a *App) dial(ctx context.Context) (c *serve.Client[runstatus.Status, notifications.Notification], err error) {
	err = a.whileStarting(ctx, func() error {
		c, err = serve.Dial[runstatus.Status, notifications.Notification](ctx, a.Layout.DaemonSocket(), nil)
		return err
	})
	return c, err
}

func (a *App) whileStarting(ctx context.Context, dial func() error) error {
	until := time.Now().Add(startingWait)
	for {
		err := dial()
		if !errors.Is(err, serve.ErrUnreachable) || time.Now().After(until) || !filelock.Held(a.Layout.DaemonLock()) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func (a *App) askFor(ctx context.Context, command string, args map[string]any) (json.RawMessage, error) {
	c, err := a.dial(ctx)
	if errors.Is(err, serve.ErrUnreachable) {
		return nil, errDaemonDown
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = c.Close() }()
	res, err := c.Do(ctx, command, args)
	if errors.Is(err, serve.ErrUnreachable) {
		return nil, errDaemonDown
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return nil, errDaemonBusy
	}
	if err != nil {
		return nil, err
	}
	return res.Output, res.Err()
}

func (a *App) sendChange(c StateChange) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), answerWait)
	defer cancel()
	_, err = a.askFor(ctx, askApply, map[string]any{"kind": kindOf(c), "change": json.RawMessage(raw)})
	return err
}

func (a *App) sendQuestion(ctx context.Context, kind string, q question) (json.RawMessage, error) {
	raw, err := json.Marshal(q)
	if err != nil {
		return nil, err
	}
	return a.askFor(ctx, askQuestion, map[string]any{"kind": kind, "question": json.RawMessage(raw)})
}

func daemonDown() *runstatus.Status {
	return runstatus.Settled(statusSaying([]problem.Problem{{What: said.T("the daemon isn't running, or stopped responding"),
		Fix: said.T(said.Cmd("login-items", "start")), Severity: problem.Error, Opens: runstatus.Target{Action: "show-app"}}}))
}

func (a *App) RequestPermission(ctx context.Context, name string) (PermissionRequestFacts, error) {
	raw, err := a.askFor(ctx, askPermission, map[string]any{"name": name})
	if err != nil {
		return PermissionRequestFacts{}, err
	}
	var out PermissionRequestFacts
	return out, json.Unmarshal(raw, &out)
}
