package engine

import (
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func (n *automation) takesOn(ev occurrence.Observed, now time.Time) (takes, asItsOwn bool) {
	rd := n.assess()
	if rd.off() != "" || !rd.runs() && !n.g.stillBuilds(n) {
		return false, false
	}
	return true, rd.Config.StandsAlone || now.Sub(ev.At) <= rd.Config.Staleness
}

func hasYetToBegin(run runstatus.Run) bool {
	return run.Outcome == runstatus.OutcomeQueued || run.Outcome == runstatus.OutcomeRunning && run.Deadline == nil
}

func (g *graph) noLongerWait(who string, events []occurrence.Observed) error {
	of := map[string][]occurrence.Observed{}
	for _, ev := range events {
		of[ev.Stream] = append(of[ev.Stream], ev)
	}
	var errs []error
	for stream, events := range of {
		errs = append(errs, g.logKeptOf(stream).NoLongerWait(who, events))
	}
	return errors.Join(errs...)
}

type waitingRead struct{ waiting []streams.Waiting }

func (c *waitingRead) apply(g *graph) error {
	var read []string
	for _, n := range all[thing](g) {
		names := []string{}
		if s, is := n.(*Stream); is {
			names = append(names, s.name)
		}
		for _, s := range n.tendedBy().streams {
			names = append(names, s.Name)
		}
		for _, name := range names {
			if !slices.Contains(read, name) {
				read = append(read, name)
				c.waiting = append(c.waiting, g.logKeptOf(name).Waiting()...)
			}
		}
	}
	return nil
}

func (g *graph) whatStillWaits() []streams.Waiting {
	c := &waitingRead{}
	if err := g.writer.apply(c); err != nil {
		logf("the events that still wait can't be read: %v", err)
	}
	return c.waiting
}

func (g *graph) takesUpWhatStillWaits() {
	var jobs []dispatch.Job
	for _, w := range g.whatStillWaits() {
		for _, who := range w.For {
			why, n := occurrence.Of(who, occurrence.OnEvent, w.Event), g.automation(who)
			if n != nil && n.assess().off() == "" && !n.hears(w.Event.Stream, w.Event.Type) {
				recordMissed(g.app, why, droppedRun(nil, "not run: it stopped listening for it before its turn"))
				continue
			}
			jobs = append(jobs, dispatch.Job{Why: why, TakenOn: true})
		}
	}
	g.disp.Take(jobs...)
}

func stillWaits(e history.Entry, waiting []streams.Waiting) bool {
	return e.Origin == occurrence.OnEvent && len(e.Events) > 0 && !slices.ContainsFunc(e.Events, func(ev occurrence.Observed) bool {
		return !slices.ContainsFunc(waiting, func(w streams.Waiting) bool {
			return w.Event.Stream == ev.Stream && w.Event.ID == ev.ID && slices.Contains(w.For, e.Hook)
		})
	})
}
