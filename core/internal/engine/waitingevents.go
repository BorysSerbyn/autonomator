package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/waits"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (n *automation) waitsFor(j dispatch.Job) occurrence.Actual {
	if r, waiting := n.waits.Get(j.Kept); waiting {
		return r.For(n.name)
	}
	return j.Why
}

func (n *automation) keepsWaitingFor(j dispatch.Job, evs []occurrence.Observed) error {
	r, waiting := n.waits.Get(j.Kept)
	if !waiting {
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
	last, waiting := n.waits.NewestForEvents()
	if def := n.runnable(); waiting && def != nil && def.Config.Batch && !n.automator.letThrough(last.Key()) {
		last.Events = append(slices.Clone(last.Events), evs...)
		return j, false, n.waits.Keep(last)
	}
	r, err := n.waits.Add(evs[0], time.Now())
	j.Kept = r.ID()
	return j, true, err
}

func (n *automation) timeGetsInLine(at time.Time) (waits.Run, error) {
	var errs []error
	for _, r := range n.waits.Runs() {
		if r.Time != nil && r.Time.Before(at) && n.automator.open(runstatus.Run{OccurrenceID: r.For(n.name).ID()}).ID == "" {
			errs = append(errs, n.timePasses(*r.Time), n.waits.Drop(r))
		}
	}
	r, err := n.waits.AddTime(at, time.Now())
	errs = append(errs, err, n.noted(entryFor(r.For(n.name), runstatus.Run{})))
	n.moveTo(n.place().PastItsRuns(n.resumes))
	return r, errors.Join(errs...)
}

func (n *automation) timePasses(at time.Time) error {
	if n.listener().Keeps == 0 {
		return nil
	}
	return n.passes([]time.Time{at})
}

func (k *keptRuns) letThrough(occurrence string) bool {
	e, open := k.runs.Newest(func(e history.Entry) bool { return e.FinishedAt == nil && e.Counted })
	return open && e.Occurrence == occurrence
}

func (g *graph) handsOn(ctx context.Context, stream string, evs []occurrence.Observed) (inLine []dispatch.Job) {
	c := &handedOn{stream: stream, evs: evs, given: g.givenOnceBuilt(ctx, stream, evs)}
	jobs := slices.Concat(c.given...)
	if _, read := g.streamCalled(stream); !read.keepsItsLog() && !slices.ContainsFunc(jobs, g.isForAnEvent) && !slices.ContainsFunc(jobs, g.isATimeThatWaits) {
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
		var err error
		switch {
		case g.isForAnEvent(j):
			j, itself, err = g.automation(j.Hook()).getsInLine(j)
		case g.isATimeThatWaits(j):
			var r waits.Run
			r, err = g.automation(j.Hook()).timeGetsInLine(j.Why.At())
			j.Kept = r.ID()
		}
		errs = append(errs, err)
		if itself {
			inLine = append(inLine, j)
		}
	}
	return inLine, errors.Join(errs...)
}

func (g *graph) isForAnEvent(j dispatch.Job) bool {
	return cameByItself(j) && len(j.Why.Observed()) > 0 && g.automation(j.Hook()) != nil
}

func (g *graph) isATimeThatWaits(j dispatch.Job) bool {
	return j.Why.IsATime() && g.automation(j.Hook()) != nil && g.disp.Busy(j.Hook())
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
			jobs = append(jobs, dispatch.Job{Why: r.For(n.name), Kept: r.ID(), QueuedAt: &r.Since})
		}
	}
	toHandOn := map[string][]occurrence.Observed{}
	for _, name := range g.loggedStreams() {
		if evs := g.streamLog(name).ToHandOn(); len(evs) > 0 {
			toHandOn[name] = evs
		}
	}
	return func(ctx context.Context) {
		g.disp.Take(jobs...)
		for name, evs := range toHandOn {
			g.disp.Take(g.handsOn(ctx, name, evs)...)
		}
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

func (n *automation) settlesWhatWaits() {
	for _, e := range n.automator.runs.Kept() {
		if e.Origin == occurrence.StoredClock && e.For != nil && hasYetToBegin(e.Run) {
			n.changes(func(n *automation) error { _, err := n.waits.AddTime(*e.For, e.StartedAt); return err })
		}
	}
	for _, r := range n.waits.Runs() {
		since, err := n.automator.runs.From(r.Earliest())
		if err != nil {
			logf("%s: what it ran for before the daemon started can't all be read: %v", n.name, err)
		}
		n.changes(func(n *automation) error { return n.settles(r, since) })
	}
}

func (n *automation) settles(r waits.Run, since []history.Entry) error {
	left, ran := r, false
	var inLine []string
	for _, e := range since {
		isIt := e.Occurrence == r.Key()
		switch id, _ := e.Filed(); {
		case e.Origin != occurrence.OnEvent && e.Origin != occurrence.StoredClock:
		case hasYetToBegin(e.Run):
			if isIt || r.Full() || len(r.Without(e.Events).Events) < len(r.Events) {
				inLine = append(inLine, id)
			}
		case isIt:
			ran = true
		default:
			left = left.Without(e.Events)
		}
	}
	err := n.dropRuns(inLine)
	if ran || r.Time == nil && len(left.Events) == 0 {
		return errors.Join(err, n.waits.Drop(r))
	}
	if len(left.Events) < len(r.Events) {
		err = errors.Join(err, n.waits.Keep(left))
	}
	return err
}

func (n *automation) changes(to func(n *automation) error) {
	if err := n.g.writer.apply(&changeOf[*automation]{n, func(n *automation) error { n.filed(to(n)); return nil }}); err != nil {
		logf("%s: %v", n.name, err)
	}
}
