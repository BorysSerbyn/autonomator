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
	c := n.assess().Config
	return n.takesEvents(), c.StandsAlone || now.Sub(ev.At) <= c.Staleness
}

func (n *automation) takesEvents() bool {
	rd := n.assess()
	return rd.off() == "" && (rd.runs() || n.g.stillBuilds(n))
}

type handingOver struct {
	to   []trigger
	at   time.Time
	jobs []dispatch.Job
}

func (h *handingOver) waitsFor(g *graph) func(ev occurrence.Observed, logged bool) []string {
	return func(ev occurrence.Observed, logged bool) (who []string) {
		for _, j := range given(h.to, ev) {
			if n := g.automation(j.Hook()); n != nil && logged {
				takes, asItsOwn := n.takesOn(ev, h.at)
				if !takes {
					continue
				}
				if j.TakenOn = asItsOwn; j.TakenOn {
					who = append(who, n.name)
				}
			}
			h.jobs = append(h.jobs, j)
		}
		return who
	}
}

func hasYetToBegin(run runstatus.Run) bool {
	return run.Outcome == runstatus.OutcomeQueued || run.Outcome == runstatus.OutcomeRunning && run.Deadline == nil
}

func (g *graph) noLongerWait(e history.Entry) error {
	if e.Origin != occurrence.OnEvent {
		return nil
	}
	of := map[string][]occurrence.Observed{}
	for _, ev := range e.Events {
		of[ev.Stream] = append(of[ev.Stream], ev)
	}
	var errs []error
	for stream, events := range of {
		errs = append(errs, g.logKeptOf(stream).NoLongerWait(e.Hook, events))
	}
	return errors.Join(errs...)
}

type waitingRead struct{ waiting whatWaits }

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

func (g *graph) whatStillWaits() whatWaits {
	c := &waitingRead{}
	if err := g.writer.apply(c); err != nil {
		logf("the events that still wait can't be read: %v", err)
	}
	return c.waiting
}

type settledByHistory struct{ entry history.Entry }

func (c *settledByHistory) apply(g *graph) error { return g.noLongerWait(c.entry) }

func (g *graph) settlesWhatHistoryTells() {
	waiting, since := g.whatStillWaits(), map[string]time.Time{}
	for _, w := range waiting {
		for _, who := range w.For {
			from, has := since[who]
			for _, at := range []time.Time{w.Heard, w.Event.At} {
				if !has || at.Before(from) {
					from, has = at, true
				}
			}
			since[who] = from
		}
	}
	for who, from := range since {
		n := g.automation(who)
		if n == nil {
			continue
		}
		entries, err := n.automator.runs.From(from)
		if err != nil {
			logf("%s: what it ran for before the daemon started can't all be read: %v", who, err)
		}
		for _, e := range entries {
			if hasYetToBegin(e.Run) || !waiting.hasSomeOf(e) {
				continue
			}
			if err := g.writer.apply(&settledByHistory{e}); err != nil {
				logf("%s: can't note what %s ran for: %v", who, e.ID, err)
			}
		}
	}
}

func (g *graph) takesUpWhatStillWaits() {
	var jobs []dispatch.Job
	for _, w := range g.whatStillWaits() {
		for _, who := range w.For {
			jobs = append(jobs, dispatch.Job{Why: occurrence.Of(who, occurrence.OnEvent, w.Event), TakenOn: true})
		}
	}
	g.disp.Take(jobs...)
}

type whatWaits []streams.Waiting

func (w whatWaits) has(who string, ev occurrence.Observed) bool {
	return slices.ContainsFunc(w, func(w streams.Waiting) bool {
		return w.Event.Stream == ev.Stream && w.Event.ID == ev.ID && slices.Contains(w.For, who)
	})
}

func (w whatWaits) hasSomeOf(e history.Entry) bool {
	return e.Origin == occurrence.OnEvent && slices.ContainsFunc(e.Events, func(ev occurrence.Observed) bool { return w.has(e.Hook, ev) })
}

func (w whatWaits) hasAllOf(e history.Entry) bool {
	return w.hasSomeOf(e) && !slices.ContainsFunc(e.Events, func(ev occurrence.Observed) bool { return !w.has(e.Hook, ev) })
}
