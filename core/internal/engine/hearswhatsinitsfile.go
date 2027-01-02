package engine

import (
	"context"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

func (n *automation) hearsWhatsInItsFile(def *automationDefinition) []looper.FromOutside {
	on := []looper.FromOutside{onEventOf(whatsAskedFor, aRun)}
	if !def.runs() {
		return on
	}
	if c := def.Config; c.Schedule != "" {
		on = append(on, onSchedule(c.Schedule))
	}
	if def.On != nil {
		on = append(on, onEventOf(def.On.Stream, def.On.Type))
	}
	if def.Config.Expect.Set() {
		on = append(on, clockTicks.Any())
	}
	return on
}

func (n *automation) runsForWhatItHears(by looper.Fired) looper.Job {
	ev := by.Events[0]
	if ev.Stream == whatsAskedFor {
		return n.g.handsOver(n.jobFor(whatsAsked(observed(ev))))
	}
	if due := n.isDueFor(ev); !due.Empty() && n.listens() {
		return n.g.handsOver(n.jobFor(due, nil))
	}
	return looper.Job{}
}

func (n *automation) isDueFor(came looper.Event) (due occurrence.Actual) {
	def := n.runnable()
	t, ticked := came.Says.(occurrence.Tick)
	switch {
	case def == nil:
	case !ticked:
		if ev := observed(came); n.takes(ev) {
			return occurrence.Of(n.name, occurrence.OnEvent, ev)
		}
	case t.ComesBack():
	case def.Config.Schedule != "":
		if at, came := def.Config.Schedule.Within(n.name, t); came && at.At().After(n.sinceWhenOn()) {
			return at.Act(occurrence.OnEvent)
		}
	default:
		if missed, some := n.nothingCame(t.At); some && !slices.ContainsFunc(n.itsJobsAreFor(), missed.Is) {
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
	if !n.wasOnAt(ev.At) {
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
	ran, _ := n.ranBeforeWhatItsLogRemembers(ev)
	return !ran
}

func (g *graph) lacksAutomations() bool {
	return !g.dataFolder().looked(Hooks) && anyOf(all[*automation](g), func(n *automation) bool { return !n.TakenIn() })
}

func (g *graph) onceWhoHearsItIsKnown(ctx context.Context, stream string) error {
	if _, read := g.streamCalled(stream); !read.hasLog() {
		return nil
	}
	return g.Until(ctx, func() bool { return !g.lacksAutomations() })
}
