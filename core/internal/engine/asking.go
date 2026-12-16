package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

const (
	askStatus  = "status"
	askChanged = "changed"
	askDoctor  = "doctor"
)

var (
	changedWait = 10 * time.Second
	watchRetry  = time.Second
)

type socketPath string

func (p socketPath) Dial() (io.ReadWriteCloser, error) { return net.Dial("unix", string(p)) }

func (a *App) Status(ctx context.Context) (*runstatus.Status, error) { return a.ask(ctx, askStatus) }

func (a *App) Changed() error {
	ctx, cancel := context.WithTimeout(context.Background(), changedWait)
	defer cancel()
	_, err := a.ask(ctx, askChanged)
	return err
}

func (a *App) WatchStatus(ctx context.Context, each func(*runstatus.Status)) {
	var last []byte
	show := func(s *runstatus.Status) {
		if b, err := json.Marshal(s); err == nil && !bytes.Equal(b, last) {
			last = b
			each(s)
		}
	}
	l := serve.NewLink(socketPath(a.Layout.DaemonSocket()), nil, func(st remote.LinkState) {
		if st.State != serve.Connected {
			show(schedulerDown())
		}
	}, func(m remote.Message) {
		if m.Type == "status" && m.Status != nil {
			show(m.Status)
		}
	})
	l.MinBackoff, l.MaxBackoff = watchRetry, watchRetry
	l.Run(ctx)
}

func (a *App) ask(ctx context.Context, command string) (*runstatus.Status, error) {
	c, err := serve.Dial[runstatus.Status, notifications.Notification](ctx, socketPath(a.Layout.DaemonSocket()), nil)
	if errors.Is(err, serve.ErrUnreachable) {
		return schedulerDown(), nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = c.Close() }()
	res, err := c.Do(ctx, command, nil)
	if errors.Is(err, serve.ErrUnreachable) {
		return schedulerDown(), nil
	}
	if err != nil {
		return nil, err
	}
	if err := res.Err(); err != nil {
		return nil, err
	}
	var s runstatus.Status
	return &s, json.Unmarshal(res.Output, &s)
}

func schedulerDown() *runstatus.Status {
	return runstatus.Settled(statusSaying([]problem.Problem{{What: said.T("the scheduler isn't running, or stopped responding"),
		Fix: said.T(said.Cmd("login-items", "start")), Severity: problem.Error, Opens: runstatus.Target{Action: "show-app"}}}))
}
