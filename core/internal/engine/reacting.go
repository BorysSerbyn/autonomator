package engine

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reactors"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

const watchingTheStatus = "watch the status"

func (g *graph) reacting(statuses streams.Lines) *graph {
	top := g.top()
	top.streams = append(top.streams, ownStream(watchingTheStatus, statuses))
	return g
}

func newReactor(name, hears string, action Runner) *Hook {
	t := onStream(hears)
	t.Newest = true
	return newHook(name, t, action, false)
}

const failureNotificationsSetting = "runs.failure-notifications"

func (g *graph) holdReactors() {
	g.hold(newStatusReactor("log status changes", reactors.Logging))
	notifying := g.hold(newStatusReactor("notify of status changes", reactors.Notifying)).(*statusReactor)
	var shown []edge
	if vals, err := g.current().Settings(); err == nil && vals.Bool(failureNotificationsSetting) {
		shown = append(shown, edge{to: g.permission("notifications")})
	}
	notifying.link(shown)
}

func reactorKey(name string) string { return "reactor:" + name }

type statusReactor struct {
	hook *Hook
	links
	react  reactors.Reactor
	memory atomic.Pointer[reactors.Memory]
}

func newStatusReactor(name string, react reactors.Reactor) *statusReactor {
	n := &statusReactor{react: react}
	n.hook = newReactor(name, watchingTheStatus, reacting{n})
	return n
}

func (n *statusReactor) Name() string                { return n.hook.Name }
func (n *statusReactor) Key() string                 { return reactorKey(n.hook.Name) }
func (*statusReactor) Target() runstatus.Target      { return runstatus.Target{Action: "show-app"} }
func (*statusReactor) Notifies() bool                { return false }
func (n *statusReactor) Problems() []problem.Problem { return failedRun(n.hook, problem.Attention) }
func (n *statusReactor) ownHooks() []*Hook           { return []*Hook{n.hook} }

func (n *statusReactor) remembered() reactors.Memory {
	if m := n.memory.Load(); m != nil {
		return *m
	}
	return nil
}

func (n *statusReactor) saved() any { return n.remembered() }

func (n *statusReactor) restore(s atomicfile.States, key string) error {
	m := reactors.Memory{}
	var err error
	if _, ok := s[key]; ok {
		m, err = atomicfile.Load[reactors.Memory](s, key)
	}
	n.memory.Store(&m)
	return err
}

type reacting struct{ n *statusReactor }

func (r reacting) Run(_ context.Context, a *App, d dispatch.Due, note func(runstatus.Run)) {
	started := time.Now()
	var failed []error
	was := r.n.remembered()
	m := was
	for _, ev := range d.Occurrence.Observed() {
		var heard runstatus.Status
		raw, err := json.Marshal(ev.Data)
		if err == nil {
			err = json.Unmarshal(raw, &heard)
		}
		if err != nil {
			failed = append(failed, err)
			continue
		}
		m = r.n.react(m, &heard, outward{a})
	}
	if !reflect.DeepEqual(m, was) {
		failed = append(failed, a.change(&remembered{Name: r.n.hook.Name, Memory: m}))
	}
	note(runOutcome(started, time.Now(), nil, errors.Join(failed...)))
}

func (reacting) Missed(*App, dispatch.Due, time.Duration) {}

type outward struct{ a *App }

func (o outward) Notify(n notifications.Notification) bool {
	if vals, err := o.a.Settings(); err == nil && !vals.Bool(failureNotificationsSetting) {
		return false
	}
	if _, err := o.a.notify(n, time.Now()); err != nil {
		logf("notify %s: %v", n.Title, err)
		return false
	}
	return true
}

func (outward) Log(line string) { logf("%s", line) }

type remembered struct {
	Name   string
	Memory reactors.Memory
}

func (c *remembered) Apply(g *graph) error {
	for _, r := range installed[*statusReactor](g) {
		if r.hook.Name == c.Name {
			r.memory.Store(&c.Memory)
			return nil
		}
	}
	return errors.New("no reactor " + c.Name)
}
