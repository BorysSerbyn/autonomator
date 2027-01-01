package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

func (n *automation) hearsWhatsInItsFile(def *automationDefinition) []fromOutside {
	on := []fromOutside{{Stream: whatsAskedFor, Event: aRun}}
	if !def.runs() {
		return on
	}
	if c := def.Config; c.Schedule != "" {
		on = append(on, fromOutside{Stream: theClock, Event: string(c.Schedule)}.bringing(whileItTicks))
	}
	if def.On != nil {
		on = append(on, fromOutside{Stream: def.On.Stream, Event: def.On.Type, takes: n.takes})
	}
	if def.Config.Expect.Set() {
		on = append(on, onStream(theClock).bringing(func(ev occurrence.Observed) bool {
			_, came := n.nothingCame(ev)
			return came
		}))
	}
	return on
}

func whileItTicks(ev occurrence.Observed) bool {
	t, ticked := occurrence.TickOf(ev)
	return ticked && !t.ComesBack()
}

func (n *automation) nothingCame(ev occurrence.Observed) (missed occurrence.Observed, came bool) {
	t, _ := occurrence.TickOf(ev)
	if !whileItTicks(ev) {
		return missed, false
	}
	l := n.listener()
	for _, missed = range l.NothingCame(l.MovesOn(t, n.isAt())) {
		came = missed.Heard.After(t.Since)
	}
	return missed, came
}

func (n *automation) runsForWhatItHears(_ context.Context, _ *App, by sequencer.Fired) (toOutside, error) {
	ev := by.Observed[0]
	if ev.Stream == whatsAskedFor {
		return toOutside{job: n.jobFor(whatsAsked(ev))}, nil
	}
	if due := n.isDueFor(ev); !due.Empty() && n.listens() {
		return toOutside{job: n.jobFor(due, nil)}, nil
	}
	return toOutside{}, nil
}

func (n *automation) isDueFor(ev occurrence.Observed) (due occurrence.Actual) {
	def := n.runnable()
	t, ticked := occurrence.TickOf(ev)
	switch {
	case def == nil:
	case ev.Stream != theClock || !ticked:
		return n.stillOwed(occurrence.Of(n.name, occurrence.OnEvent, ev))
	case def.Config.Schedule != "":
		if at, came := def.Config.Schedule.Within(n.name, t); came {
			return at.Act(occurrence.OnEvent)
		}
	default:
		if missed, came := n.nothingCame(ev); came {
			return occurrence.Of(n.name, occurrence.OnEvent, missed)
		}
	}
	return due
}

func (n *automation) takes(ev occurrence.Observed) bool {
	def := n.whileOn()
	if def == nil {
		return false
	}
	heardAt := ev.Heard
	if heardAt.IsZero() {
		heardAt = time.Now()
	}
	what, c := occurrence.Of(n.name, occurrence.OnEvent, ev), def.Config
	if late, stale := what.Stale(heardAt, c.Staleness); stale && !c.StandsAlone {
		log, _ := what.MissedText(late)
		logf("%s: %s", n.name, log)
		return false
	}
	return true
}
