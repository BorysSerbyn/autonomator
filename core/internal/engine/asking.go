package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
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
	ctx, cancel := context.WithTimeout(context.Background(), answerWait)
	defer cancel()
	if a.graph != nil {
		return a.graph.changed(ctx)
	}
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

type unreachedDaemon struct{}

func (unreachedDaemon) Name() string             { return "" }
func (unreachedDaemon) Key() string              { return appKey }
func (unreachedDaemon) Target() runstatus.Target { return runstatus.Target{Action: "show-app"} }
func (unreachedDaemon) Below() []statustree.Node { return nil }

func (unreachedDaemon) Problems() []problem.Problem {
	return []problem.Problem{{What: said.T("the daemon isn't running, or stopped responding"), Fix: said.T(said.Cmd("login-items", "start")), Severity: problem.Error}}
}

func daemonDown() *runstatus.Status {
	return statustree.Tree{Top: unreachedDaemon{}}.Status("", runstatus.DetailProblems)
}
