package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

const (
	askRun           = "run"
	askStop          = "stop"
	askCatchUp       = "catch-up"
	askDismissStream = "dismiss-stream"
)

type RunAsked struct {
	Name   string               `json:"name"`
	DryRun bool                 `json:"dryRun,omitempty"`
	Event  *occurrence.Observed `json:"event,omitempty"`
	Detach bool                 `json:"detach,omitempty"`
}

func (a *App) RunByDaemon(ctx context.Context, q RunAsked, log io.Writer) (*RunResult, error) {
	var conn *serve.Conn
	err := a.whileStarting(ctx, func() error {
		c, err := a.Layout.DaemonSocket().Dial()
		if err != nil {
			return serve.ErrUnreachable
		}
		context.AfterFunc(ctx, func() { _ = c.Close() })
		conn = serve.NewConn(c, c, serve.MaxMessage)
		return nil
	})
	if err != nil {
		return nil, errDaemonDown
	}
	if err := conn.Send(serve.Request{ID: 1, Command: askRun, Args: map[string]any{"run": q}}); err != nil {
		return nil, errDaemonDown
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

type Stopped struct {
	Outcome runstatus.Outcome `json:"outcome"`
	Reason  string            `json:"reason,omitempty"`
}

func (a *App) Stop(ctx context.Context, name string) (Stopped, error) {
	var out Stopped
	raw, err := a.askFor(ctx, askStop, map[string]any{"name": name})
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	return out, err
}

func (a *App) DismissStreamError(ctx context.Context, name string) error {
	_, err := a.askFor(ctx, askDismissStream, map[string]any{"name": name})
	return err
}

func (a *App) StartCatchUp(ctx context.Context, name string, backfill []time.Time) error {
	_, err := a.askFor(ctx, askCatchUp, map[string]any{"name": name, "backfill": backfill})
	return err
}
