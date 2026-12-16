package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

const askRun = "run"

type RunAsked struct {
	Name   string               `json:"name"`
	DryRun bool                 `json:"dryRun,omitempty"`
	Event  *occurrence.Observed `json:"event,omitempty"`
	Detach bool                 `json:"detach,omitempty"`
}

func (a *App) RunByDaemon(ctx context.Context, q RunAsked, log io.Writer) (*RunResult, error) {
	var conn *serve.Conn
	err := a.whileStarting(ctx, func() error {
		c, err := socketPath(a.Layout.DaemonSocket()).Dial()
		if err != nil {
			return serve.ErrUnreachable
		}
		context.AfterFunc(ctx, func() { _ = c.Close() })
		conn = serve.NewConn(c, c, serve.MaxMessage)
		return nil
	})
	if err != nil {
		return nil, errSchedulerDown
	}
	if err := conn.Send(serve.Request{ID: 1, Command: askRun, Args: map[string]any{"run": q}}); err != nil {
		return nil, errSchedulerDown
	}
	for {
		var m remote.Message
		if err := conn.Receive(&m); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, errors.New("the daemon stopped during the run")
		}
		switch {
		case m.Type == "log":
			_, _ = io.WriteString(log, m.Log)
		case m.Type == "response" && m.Response != nil:
			if err := m.Response.Err(); err != nil {
				return nil, err
			}
			res := &RunResult{}
			if len(m.Response.Output) > 0 {
				err = json.Unmarshal(m.Response.Output, res)
			}
			return res, err
		}
	}
}

type connLog struct{ conn *serve.Conn }

func (l connLog) Write(p []byte) (int, error) {
	if err := l.conn.Send(remote.Message{Type: "log", Log: string(p)}); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (q RunAsked) run(ctx, daemon context.Context, g *graph, log io.Writer) (*RunResult, error) {
	if _, err := g.owner(q.Name); err != nil {
		return nil, err
	}
	a := g.current()
	x, err := a.Runnable(q.Name)
	if err != nil {
		return nil, err
	}
	occ, err := a.RunNow(x, q.Event, time.Now())
	if err != nil {
		return nil, err
	}
	o := RunOptions{DryRun: q.DryRun, Occurrence: occ, Log: log}
	if !q.Detach {
		return a.Run(ctx, x, o)
	}
	if err := a.CheckRun(x, q.DryRun); err != nil {
		return nil, err
	}
	o.Log = logWriter{x.Name()}
	start := func() (<-chan struct{}, error) {
		ended := make(chan struct{})
		go func() { _, _ = a.Run(daemon, x, o); close(ended) }()
		return ended, nil
	}
	if q.DryRun {
		_, err := start()
		return nil, err
	}
	return nil, a.Started(x.Name(), start)
}
