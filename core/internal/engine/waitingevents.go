package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/waits"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (n *automation) getsInLine(j dispatch.Job) (inLine dispatch.Job, itself bool, err error) {
	evs := j.Why.Observed()
	if n.waits.Holds(evs[0]) {
		return j, false, nil
	}
	last, waiting := n.waits.NewestForEvents()
	if def := n.runnable(); waiting && def != nil && def.Config.Batch && !n.hadItsTurn(last) {
		last.Events = append(slices.Clone(last.Events), evs...)
		return j, false, n.waits.Keep(last)
	}
	r, err := n.waits.Add(evs[0], time.Now())
	j.Kept = r.ID()
	return j, true, err
}

func (n *automation) hadItsTurn(r waits.Run) bool {
	if n.hasUnwritten(func(u *unwrittenRun) bool { return u.Occurrence == r.Key() && (u.Counted || u.Ended()) }) {
		return true
	}
	_, due, _ := n.stillDue(r)
	return !due
}

func (n *automation) timeGetsInLine(at time.Time) (waits.Run, error) {
	passed := n.noted(entryFor(occurrence.At(n.name, occurrence.OnEvent, at), runstatus.Run{}))
	r, err := n.waits.AddTime(at, time.Now())
	return r, errors.Join(passed, err)
}

type replacedByLater struct{ j dispatch.Job }

func (c *replacedByLater) apply(g *graph) error {
	n, err := g.automationNamed(c.j.Hook())
	if err != nil {
		return err
	}
	if n.listener().Keeps > 0 {
		err = n.passes([]time.Time{c.j.Why.At()})
	}
	n.filed(errors.Join(err, n.waits.Over(c.j.Why.Key())))
	return nil
}

func (g *graph) handsOn(ctx context.Context, stream string, evs []occurrence.Observed) (inLine []dispatch.Job) {
	c := &handedOn{stream: stream, evs: evs, given: g.givenOnceBuilt(ctx, stream, evs)}
	jobs := slices.Concat(c.given...)
	if _, read := g.streamCalled(stream); !read.keepsItsLog() && !slices.ContainsFunc(jobs, g.isForAnEvent) && !slices.ContainsFunc(jobs, g.isATime) {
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
		case g.isATime(j):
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

func (g *graph) isATime(j dispatch.Job) bool {
	return j.Why.IsATime() && g.automation(j.Hook()) != nil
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

func (g *graph) streamsToHandOn() (takeUp func(context.Context)) {
	if err := g.writer.apply(ownLogsOpened{}); err != nil {
		logf("the logs of the app's own streams can't be read: %v", err)
	}
	toHandOn := map[string][]occurrence.Observed{}
	for _, name := range g.loggedStreams() {
		if evs := g.streamLog(name).ToHandOn(); len(evs) > 0 {
			toHandOn[name] = evs
		}
	}
	return func(ctx context.Context) {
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

func (n *automation) changes(to func(n *automation) error) {
	if err := n.g.writer.apply(&changeOf[*automation]{n, func(n *automation) error { n.filed(to(n)); return nil }}); err != nil {
		logf("%s: %v", n.name, err)
	}
}
