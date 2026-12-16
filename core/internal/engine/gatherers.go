package engine

import (
	"context"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type gatherer struct {
	name  string
	every time.Duration
	kind  string
	ask   func(a *App) error
	g     *graph

	mu      sync.Mutex
	couldnt atomic.Pointer[map[string]error]
}

func (gt *gatherer) Name() string             { return gt.name }
func (gt *gatherer) Target() runstatus.Target { return runstatus.Target{Action: "show-app"} }
func (gt *gatherer) Below() []Node            { return nil }

func (gt *gatherer) Problems() []problem.Problem {
	couldnt := gt.couldnt.Load()
	if couldnt == nil {
		return nil
	}
	var out []problem.Problem
	for _, name := range slices.Sorted(maps.Keys(*couldnt)) {
		what := "can't check the " + gt.name + ": "
		if name != "" {
			what = "can't check " + name + ": "
		}
		out = append(out, problem.Problem{What: said.T(what + (*couldnt)[name].Error()), Severity: problem.Attention})
	}
	return out
}

func (gt *gatherer) Gather(ctx context.Context, a *App) {
	objs := gt.g.of(gt.kind)
	couldnt := map[string]error{}
	if gt.ask != nil {
		if err := gt.ask(a); err != nil {
			couldnt[""] = err
			gt.note(func(m map[string]error) { clear(m); maps.Copy(m, couldnt) })
			return
		}
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, o := range objs {
		wg.Go(func() {
			if err := o.gather(ctx, a); err != nil {
				mu.Lock()
				couldnt[o.Name()] = err
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	gt.note(func(m map[string]error) { clear(m); maps.Copy(m, couldnt) })
}

func (gt *gatherer) check(ctx context.Context, a *App, o object) {
	err := o.gather(ctx, a)
	gt.note(func(m map[string]error) {
		delete(m, o.Name())
		if err != nil {
			m[o.Name()] = err
		}
	})
}

func (gt *gatherer) note(change func(m map[string]error)) {
	gt.mu.Lock()
	defer gt.mu.Unlock()
	m := map[string]error{}
	if was := gt.couldnt.Load(); was != nil {
		maps.Copy(m, *was)
	}
	change(m)
	gt.couldnt.Store(&m)
}

func (gt *gatherer) clockName() string { return "gather " + gt.name }

func (gt *gatherer) trigger() occurrence.Trigger {
	return occurrence.Trigger{Schedule: occurrence.Schedule("@every " + gt.every.String()), Staleness: gt.every, Batch: true}
}
