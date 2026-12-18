package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reactors"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

const EventsFlag = "events"

func watchingTheStatus(l Layout) streams.Run {
	return ownStream(l, "watch the status", "--config", l.Config(), "status", "--watch", "--detail", string(runstatus.DetailAll), "--"+EventsFlag)
}

func (a *App) PrintStatusEvents(ctx context.Context, w io.Writer, q StatusQuery) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	events := streams.NewEmitter(w)
	var failed error
	err := a.WatchStatus(ctx, q, func(s *runstatus.Status) {
		if failed == nil {
			if failed = events.Emit("status", s); failed != nil {
				stop()
			}
		}
	})
	return errors.Join(failed, err)
}

func (g *graph) reacting() *graph {
	top := g.top()
	top.streams = append(top.streams, watchingTheStatus(g.current().Layout))
	for _, r := range installed[*reactor](g) {
		top.owned = append(top.owned, r)
	}
	return g
}

const FailureNotificationsSetting = "runs.failure-notifications"

func (g *graph) holdReactors() {
	heard := watchingTheStatus(g.current().Layout)
	g.hold(newReactor("log status changes", heard, reactors.Logging))
	notifying := g.hold(newReactor("notify of status changes", heard, reactors.Notifying)).(*reactor)
	var shown []edge
	if vals, err := g.current().Settings(); err == nil && vals.Bool(FailureNotificationsSetting) {
		shown = append(shown, edge{to: g.permission("notifications")})
	}
	notifying.link(shown)
}

func reactorKey(name string) string { return "reactor:" + name }

type reactor struct {
	ownedHook
	links
	react  reactors.Reactor
	memory atomic.Pointer[reactors.Memory]
}

func (n *reactor) Below() []statustree.Node { return n.links.Below() }

func newReactor(name string, heard streams.Run, react reactors.Reactor) *reactor {
	n := &reactor{react: react}
	n.hook = newHook(name, Trigger{On: &hooks.On{Stream: heard.Stream.Name}, Newest: true, Trigger: occurrence.Trigger{Staleness: dispatch.NeverStale, Batch: true}}, reacting{n}, false)
	return n
}

func (n *reactor) Key() string { return reactorKey(n.hook.Name) }

func (n *reactor) remembered() reactors.Memory {
	if m := n.memory.Load(); m != nil {
		return *m
	}
	return nil
}

func (n *reactor) saved() any { return n.remembered() }

func (n *reactor) restore(s atomicfile.States, key string) error {
	m := reactors.Memory{}
	var err error
	if _, ok := s[key]; ok {
		m, err = atomicfile.Load[reactors.Memory](s, key)
	}
	n.memory.Store(&m)
	return err
}

type reacting struct{ n *reactor }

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
	if vals, err := o.a.Settings(); err == nil && !vals.Bool(FailureNotificationsSetting) {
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
	for _, r := range installed[*reactor](g) {
		if r.hook.Name == c.Name {
			r.memory.Store(&c.Memory)
			return nil
		}
	}
	return errors.New("no reactor " + c.Name)
}
