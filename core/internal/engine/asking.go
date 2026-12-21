package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

var watchRetry = time.Second

func (a *App) Status(ctx context.Context, v StatusQuery) (*runstatus.Status, error) {
	return a.ask(ctx, askStatus, v.args())
}

func (v StatusQuery) args() map[string]any {
	return map[string]any{"head": v.Head, "detail": string(v.normal().Detail), "check": v.Check, "own": v.Own}
}

func (a *App) Changed() error {
	a.files.DropAll()
	ctx, cancel := context.WithTimeout(context.Background(), answerWait)
	defer cancel()
	_, err := a.askFor(ctx, askChanged, nil, io.Discard)
	if errors.Is(err, errDaemonDown) {
		return nil
	}
	return err
}

func (a *App) WatchStatus(ctx context.Context, v StatusQuery, each func(*runstatus.Status)) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	show := changes(func(s *runstatus.Status) error { each(s); return nil })
	var refused atomic.Pointer[error]
	l := serve.NewLink(a.Layout.DaemonSocket(), nil, func(st remote.LinkState) {
		if st.State != serve.Connected {
			_ = show(daemonDown())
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
			_ = show(m.Status)
		}
	})
	l.MinBackoff, l.MaxBackoff = watchRetry, watchRetry
	l.Run(ctx)
	if err := refused.Load(); err != nil {
		return *err
	}
	return nil
}

func (a *App) WatchJudgements(ctx context.Context, each func()) error {
	var one sync.Mutex
	each = func(each func()) func() {
		return func() {
			one.Lock()
			defer one.Unlock()
			each()
		}
	}(each)
	l := serve.NewLink(a.Layout.DaemonSocket(), nil, func(st remote.LinkState) {
		if st.State == serve.Connected {
			go func() {
				if res, err := st.Client.Do(ctx, askJudged, nil); err == nil && res.Err() == nil {
					each()
				}
			}()
		}
	}, func(m remote.Message) {
		if m.Type == "ping" {
			each()
		}
	})
	l.MinBackoff, l.MaxBackoff = watchRetry, watchRetry
	l.Run(ctx)
	return nil
}

func (a *App) ask(ctx context.Context, command string, args map[string]any) (*runstatus.Status, error) {
	out, err := a.askFor(ctx, command, args, io.Discard)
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
		Status: runstatus.NodeStatus{Health: statustree.Health(why, false), Idling: true}, Problems: why, Target: runstatus.Target{Action: "show-app"}}}}
}
