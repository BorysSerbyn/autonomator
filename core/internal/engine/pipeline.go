package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

type pipeline struct {
	a         *App
	ctx       context.Context
	disp      *dispatch.Dispatcher
	runner    *streams.Runner
	wake      *waker
	mu        sync.Mutex
	listening map[string][]*automation
	given     map[string]bool
	inCatchUp map[string]bool
}

func newPipeline(ctx context.Context, a *App) *pipeline {
	p := &pipeline{a: a, ctx: ctx, wake: newWaker(), listening: map[string][]*automation{}, given: map[string]bool{}, inCatchUp: map[string]bool{}}
	p.runner = &streams.Runner{Awake: sysenv.FullyAwake, Slept: sysenv.Slept, Settle: WakeSettle, AwakePoll: awakePoll, MinBackoff: time.Second,
		Log: logf, Heard: p.heard, State: a.graph.streamRead, Change: func(stream string, r streams.Read) []occurrence.Observed {
			c := &streamReading{Name: stream, Read: r}
			if err := a.graph.loop.apply(c); err != nil {
				logf("stream %s: %v", stream, err)
			}
			return c.fresh
		}}
	p.disp = &dispatch.Dispatcher{Ctx: ctx, Run: p.run, Missed: p.missed, Queued: p.queued}
	return p
}

func (p *pipeline) tick(ctx context.Context, ps *pass) {
	g := p.a.graph
	clocked := slices.Clone(ps.clocked)
	for _, o := range g.hookOwners() {
		for _, h := range o.ownHooks() {
			if t := h.Trigger(); t.schedule() != "" {
				clocked = append(clocked, clock.Hook{Name: h.Name, Trigger: t.occurrences(deliveryTo(o)), On: true, Parallel: true})
			}
		}
	}
	for i, c := range clocked {
		clocked[i].Busy = p.disp.Busy(c.Name)
	}
	t := g.tick(clocked, ps.now)
	for _, m := range t.Missed {
		p.disp.Missed(m.Due, m.Late)
	}
	p.disp.SubmitAll(ctx, t.Due)
	p.catchUp(ctx)
}

func (p *pipeline) runNowAndWait(ctx context.Context, hooks ...*Hook) error {
	dues := make([]dispatch.Due, len(hooks))
	for i, h := range hooks {
		dues[i] = dispatch.Due{Occurrence: occurrence.At(h.Name, occurrence.Manual, time.Now()), Staleness: dispatch.NeverStale, Parallel: true, Batch: true}
	}
	return p.disp.Await(ctx, dues)
}

func (p *pipeline) askNowAndWait(ctx context.Context, h *Hook, names []string) error {
	asked := time.Now()
	evs := make([]occurrence.Observed, len(names))
	for i, name := range names {
		evs[i] = occurrence.Observed{ID: name, Type: askedCheck, At: asked}
	}
	return p.disp.Await(ctx, []dispatch.Due{{Occurrence: occurrence.Of(h.Name, occurrence.Manual, evs...), Staleness: dispatch.NeverStale, Parallel: true, Batch: true}})
}

func (p *pipeline) sync(ctx context.Context, a *App, ps *pass) {
	p.hold(ps)
	for _, name := range p.disp.Waiting() {
		if p.hook(name) == nil {
			p.drop(name, name+" is no longer installed")
		}
	}
	want, err := streamRuns(a, ps.listening)
	if err != nil {
		logf("streams: %v", err)
		return
	}
	own := p.a.graph.ownStreams()
	var names []string
	for _, r := range own {
		names = append(names, r.Stream.Name)
	}
	if err := p.a.graph.runningOnly(names); err != nil {
		logf("streams: %v", err)
	}
	p.runner.Sync(ctx, append(want, own...))
}

func (p *pipeline) hold(ps *pass) {
	p.mu.Lock()
	p.given, p.listening = ps.given, ps.listening
	p.mu.Unlock()
}

func (p *pipeline) hook(name string) *Hook { return p.a.graph.hook(name) }

func (p *pipeline) gives(name string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.given[name]
}

func streamRuns(a *App, listening map[string][]*automation) ([]streams.Run, error) {
	all, _, err := a.Streams()
	if err != nil {
		return nil, err
	}
	var want []streams.Run
	for _, found := range all {
		o, _ := known(a.graph, newStream(found.Name()))
		if len(listening[found.Name()]) == 0 || o.held() != "" || problem.Blocking(o.Problems()) != nil || len(statustree.Unmet(o.Below())) > 0 {
			continue
		}
		if r := o.review(); r.Trusted {
			b, _ := json.Marshal(r.Approval)
			want = append(want, streams.Run{Stream: found.Stream(a.openProgram(found)), Key: string(b) + found.Mode})
		}
	}
	return want, nil
}

func (p *pipeline) heard(ctx context.Context, stream string, evs []occurrence.Observed, now time.Time) {
	p.ownHeard(ctx, stream, evs)
	for _, ev := range evs {
		p.mu.Lock()
		targets := p.listening[stream]
		p.mu.Unlock()
		for _, n := range targets {
			r := n.act()
			if !r.hears(ev) {
				continue
			}
			if r.c.Expect.Set() {
				if err := p.a.graph.loop.apply(&heardExpected{Name: n.name, Expect: r.c.Expect, At: ev.At}); err != nil {
					logf("%s: couldn't keep that it heard %s: %v", n.name, ev.ID, err)
				}
			}
			if due, ok := r.offer(p.a.graph.app, ev, now); ok {
				p.disp.Submit(ctx, due)
			}
		}
	}
}

func (p *pipeline) ownHeard(ctx context.Context, stream string, evs []occurrence.Observed) {
	if stream != stateChanges {
		p.disp.SubmitAll(ctx, p.ownDues(stream, evs))
	}
}

func (p *pipeline) ownDues(stream string, evs []occurrence.Observed) []dispatch.Due {
	var dues []dispatch.Due
	for _, o := range p.a.graph.hookOwners() {
		for _, h := range o.ownHooks() {
			reaching := slices.DeleteFunc(slices.Clone(evs), func(ev occurrence.Observed) bool { return !ev.Reaches(h.Name) || !h.hears(stream, ev.Type) })
			if len(reaching) > 0 {
				d := deliveryTo(o)
				dues = append(dues, dispatch.Due{Occurrence: occurrence.Of(h.Name, occurrence.OnEvent, reaching...), Staleness: d.Staleness, Parallel: true, Batch: d.Batch, Newest: d.Newest})
			}
		}
	}
	return dues
}

func (p *pipeline) heardChanges(ctx context.Context, keys []string) (ran func(ctx context.Context) error) {
	if len(keys) == 0 {
		return nil
	}
	now := time.Now()
	evs := make([]occurrence.Observed, len(keys))
	for i, key := range keys {
		evs[i] = occurrence.Observed{ID: now.Format(time.RFC3339Nano) + " " + key, Type: key, At: now, Stream: stateChanges}
	}
	ended := p.disp.Awaiting(ctx, p.ownDues(stateChanges, evs))
	return func(ctx context.Context) error {
		if err := ended(ctx); ctx.Err() != nil {
			return err
		}
		return nil
	}
}

func (p *pipeline) run(ctx context.Context, d dispatch.Due) error {
	defer p.settled(d)
	name, g := d.Hook(), p.a.graph
	h := p.hook(name)
	owner := g.ownerOf(h)
	own := owner != nil
	switch {
	case h == nil:
		logf("%s: not run %s: it's no longer installed", name, d.Occurrence.ForText())
		err := fmt.Errorf("%s isn't installed", name)
		askedBy(d).answer(nil, err)
		return err
	case d.Run == nil && !d.Occurrence.CatchesUp() && !p.gives(name) && !own:
		logf("%s: not run %s: it's no longer given to the clock or a stream", name, d.Occurrence.ForText())
		return nil
	}
	if !own {
		n, err := g.automationNamed(name)
		if err != nil {
			askedBy(d).answer(nil, err)
			return err
		}
		return g.letThrough(ctx, p.takeTurn, n, d)
	}
	recorded, err := g.runOwn(ctx, owner, h, d)
	if recorded {
		p.wake.poke()
	}
	return err
}

func (p *pipeline) settled(d dispatch.Due) {
	if d.Run == nil && d.Occurrence.CatchesUp() {
		p.caughtUpOne(d.Hook())
	}
}

func (p *pipeline) missed(d dispatch.Due, late time.Duration) {
	defer p.settled(d)
	if ask := askedBy(d); ask != nil {
		ask.answer(nil, fmt.Errorf("not run: %d runs of %s are waiting already", dispatch.MaxPending, d.Hook()))
		return
	}
	if x, ok := known(p.a.graph, &automation{Installed: Installed{store: Hooks, name: d.Hook()}}); ok {
		if r := x.act(); r != nil {
			r.Missed(p.a.graph, d, late)
		}
	}
}

func (p *pipeline) queued(d dispatch.Due) {
	if d.QueuedAt == nil {
		return
	}
	logf("%s: queued behind another run %s", d.Hook(), d.Occurrence.ForText())
	ask := askedBy(d)
	ask.begin()
	if ask.shows(d.Occurrence) {
		writeStatus(p.a, d.Hook(), forOccurrence(runstatus.Run{StartedAt: *d.QueuedAt, QueuedAt: d.QueuedAt, Outcome: runstatus.OutcomeQueued}, d.Occurrence))
	}
}

func (p *pipeline) drop(name, why string) int {
	dropped := p.disp.Drop(name)
	for _, d := range dropped {
		p.settled(d)
		ask := askedBy(d)
		ask.answer(nil, errors.New(why))
		if d.QueuedAt != nil && ask.shows(d.Occurrence) {
			recordRun(p.a.graph.app, d.Occurrence, stoppedWaiting(d.QueuedAt, why))
		}
	}
	return len(dropped)
}

func (p *pipeline) ask(d automations.Definition, occ occurrence.Actual, ask *runAsk) {
	c, err := p.a.graph.app.runConfig(d)
	p.disp.Submit(p.ctx, dispatch.Due{Occurrence: occ, Staleness: dispatch.NeverStale, Parallel: err != nil || !c.Queued, Run: ask})
}

func (p *pipeline) stop() {
	p.runner.Stop()
	p.disp.Wait()
}
