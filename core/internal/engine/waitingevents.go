package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func stillOpen(run runstatus.Run) bool {
	return run.Outcome == runstatus.OutcomeRunning || run.Outcome == runstatus.OutcomeQueued
}

func hasYetToBegin(run runstatus.Run) bool {
	return run.Outcome == runstatus.OutcomeQueued || run.Outcome == runstatus.OutcomeRunning && run.Deadline == nil
}

func (n *automation) waitsFor(j dispatch.Job) occurrence.Actual {
	if r, waits := n.waits.Get(j.Kept); waits {
		return r.For(n.name)
	}
	return j.Why
}

func (n *automation) keepsWaitingFor(j dispatch.Job, evs []occurrence.Observed) error {
	r, waits := n.waits.Get(j.Kept)
	if !waits {
		return nil
	}
	r.Events = evs
	return n.waits.Keep(r)
}

func (n *automation) getsInLine(j dispatch.Job) (inLine dispatch.Job, itself bool, err error) {
	evs := j.Why.Observed()
	if n.waits.Holds(evs[0]) {
		return j, false, nil
	}
	last, waits := n.waits.Newest()
	if def := n.runnable(); waits && def != nil && def.Config.Batch && !n.automator.letThrough(last.Key()) {
		last.Events = append(slices.Clone(last.Events), evs...)
		return j, false, n.waits.Keep(last)
	}
	r, err := n.waits.Add(evs[0], time.Now())
	j.Kept = r.ID()
	return j, true, err
}

func (k *keptRuns) letThrough(occurrence string) bool {
	e, open := k.runs.Newest(func(e history.Entry) bool { return e.FinishedAt == nil && e.Counted })
	return open && e.Occurrence == occurrence
}

func (g *graph) handsOn(ctx context.Context, stream string, evs []occurrence.Observed) (inLine []dispatch.Job) {
	c := &handedOn{stream: stream, evs: evs, given: g.givenOnceBuilt(ctx, stream, evs)}
	jobs := slices.Concat(c.given...)
	if _, read := g.streamCalled(stream); !read.keepsItsLog() && !slices.ContainsFunc(jobs, g.isForAnEvent) {
		return g.taken(jobs, time.Now())
	}
	if err := g.writer.apply(c); err != nil {
		logf("what waits for events of %s can't all be kept: %v", stream, err)
	}
	return c.jobs
}

type handedOn struct {
	stream string
	evs    []occurrence.Observed
	given  [][]dispatch.Job
	jobs   []dispatch.Job
}

func (c *handedOn) apply(g *graph) error {
	_, read := g.streamCalled(c.stream)
	var errs []error
	for i, ev := range c.evs {
		errs = append(errs, read.log().HandsOn(ev.ID, func(heardAt time.Time) error {
			jobs, err := g.linesUp(g.taken(c.given[i], heardAt))
			c.jobs = append(c.jobs, jobs...)
			return err
		}))
	}
	return errors.Join(errs...)
}

func (g *graph) taken(jobs []dispatch.Job, heardAt time.Time) []dispatch.Job {
	return slices.DeleteFunc(jobs, func(j dispatch.Job) bool {
		n := g.automation(j.Hook())
		return n != nil && cameByItself(j) && !n.takes(j, heardAt)
	})
}

func (g *graph) linesUp(jobs []dispatch.Job) (inLine []dispatch.Job, err error) {
	var errs []error
	for _, j := range jobs {
		itself := true
		if g.isForAnEvent(j) {
			var err error
			j, itself, err = g.automation(j.Hook()).getsInLine(j)
			errs = append(errs, err)
		}
		if itself {
			inLine = append(inLine, j)
		}
	}
	return inLine, errors.Join(errs...)
}

func (g *graph) isForAnEvent(j dispatch.Job) bool {
	return cameByItself(j) && len(j.Why.Observed()) > 0 && g.automation(j.Hook()) != nil
}

type ownLogsOpened struct{}

func (ownLogsOpened) apply(g *graph) error {
	for _, n := range all[thing](g) {
		for _, s := range n.tendedBy().streams {
			if !s.inMemory && s.opened.Load() == nil {
				s.openLog(g, n, s.Name)
				s.close()
			}
		}
	}
	return nil
}

func (g *graph) whatWaits() (takeUp func(context.Context)) {
	if err := g.writer.apply(ownLogsOpened{}); err != nil {
		logf("the logs of the app's own streams can't be read: %v", err)
	}
	var jobs []dispatch.Job
	for _, n := range all[*automation](g) {
		for _, r := range n.waits.Runs() {
			jobs = append(jobs, dispatch.Job{Why: r.For(n.name), Kept: r.ID()})
		}
	}
	toHandOn := map[string][]occurrence.Observed{}
	for _, name := range g.loggedStreams() {
		if evs := g.streamLog(name).ToHandOn(); len(evs) > 0 {
			toHandOn[name] = evs
		}
	}
	return func(ctx context.Context) {
		for name, evs := range toHandOn {
			jobs = append(jobs, g.handsOn(ctx, name, evs)...)
		}
		g.disp.Take(jobs...)
	}
}

func (g *graph) loggedStreams() (names []string) {
	for _, n := range all[thing](g) {
		if s, is := n.(*Stream); is {
			names = append(names, s.name)
		}
		for _, s := range n.tendedBy().streams {
			if !s.inMemory {
				names = append(names, s.Name)
			}
		}
	}
	return names
}

func (n *automation) settlesWhatRan() {
	for _, r := range n.waits.Runs() {
		since, err := n.automator.runs.From(r.Earliest())
		if err != nil {
			logf("%s: what it ran for before the daemon started can't all be read: %v", n.name, err)
		}
		left := r
		for _, e := range since {
			switch {
			case e.Origin != occurrence.OnEvent || hasYetToBegin(e.Run):
			case e.Occurrence == r.Key():
				left = r.Without(r.Events)
			default:
				left = left.Without(e.Events)
			}
		}
		if len(left.Events) < len(r.Events) {
			n.changes(func(n *automation) error { return n.waits.Keep(left) })
		}
	}
}

func (n *automation) changes(to func(n *automation) error) {
	if err := n.g.writer.apply(&changeOf[*automation]{n, func(n *automation) error { n.filed(to(n)); return nil }}); err != nil {
		logf("%s: %v", n.name, err)
	}
}
