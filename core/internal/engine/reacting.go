package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reactors"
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
	for _, r := range g.reactors() {
		top.owned = append(top.owned, r)
	}
	return g
}

var statusReactors = map[string]reactors.Reactor{"notify of status changes": reactors.Notifying, "log status changes": reactors.Logging}

func (g *graph) holdReactors() {
	heard := watchingTheStatus(g.current().Layout)
	for name, react := range statusReactors {
		g.hold(reactorKey(name), func() Node { return newReactor(name, heard, react) })
	}
}

func (g *graph) reactors() []*reactor {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []*reactor
	for key, n := range g.kept {
		if r, ok := n.(*reactor); ok && g.installed[key] {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b *reactor) int { return strings.Compare(a.key(), b.key()) })
	return out
}

func reactorKey(name string) string { return "reactor:" + name }

type reactor struct {
	ownedHook
	react  reactors.Reactor
	memory atomic.Pointer[reactors.Memory]
}

func newReactor(name string, heard streams.Run, react reactors.Reactor) *reactor {
	n := &reactor{react: react}
	n.hook = newHook(name, Trigger{On: &hooks.On{Stream: heard.Stream.Name}, Trigger: occurrence.Trigger{Staleness: dispatch.NeverStale, Batch: true}}, reacting{n}, false)
	return n
}

func (n *reactor) key() string { return reactorKey(n.hook.Name) }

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

func (r reacting) Run(_ context.Context, a *App, d dispatch.Due, _ func(runstatus.Run)) *runstatus.Run {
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
		failed = append(failed, a.own(func(*graph) error {
			r.n.memory.Store(&m)
			return nil
		}))
	}
	return new(runOutcome(started, time.Now(), nil, errors.Join(failed...)))
}

func (reacting) Missed(*App, dispatch.Due, time.Duration) {}

type outward struct{ a *App }

func (o outward) Notify(n notifications.Notification) bool {
	if vals, err := o.a.Settings(); err == nil && !vals.Bool("runs.failure-notifications") {
		return false
	}
	err := o.a.own(func(g *graph) error {
		return g.notes().change(func(f *notifications.File) error {
			return f.Add(notifications.New(n, time.Now()), notificationKeep(o.a.Layout), 0)
		})
	})
	if err != nil {
		logf("notify %s: %v", n.Title, err)
	}
	return err == nil
}

func (outward) Log(line string) { logf("%s", line) }
