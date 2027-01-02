package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

func (n *automation) hearsWhatsInItsFile(def *automationDefinition) []looper.FromOutside {
	on := []looper.FromOutside{aRunOfIt}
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
	if asked := whatsAskedFor.In(by); len(asked) > 0 {
		return n.runsWhenAsked(asked[0].run)
	}
	if due, unread := n.isDueFor(by.Events[0]); !due.Empty() && n.listens() {
		return n.takesIn(due, false, unread)
	}
	return looper.Job{}
}

func (n *automation) runsWhenAsked(ask *runAsk) looper.Job {
	return n.g.queue.Job(func(w looper.Write) error {
		if r := n.runFor(ask); ask.ctx.Err() == nil {
			n.queues(w, r, ask.occ, n.holdsUp(r))
			ask.job = r.name
		}
		return nil
	})
}

func (n *automation) isDueFor(came looper.Event) (due occurrence.Actual, unread error) {
	def := n.runnable()
	t, ticked := came.Says.(occurrence.Tick)
	switch {
	case def == nil:
	case !ticked:
		ev := observed(came)
		if !n.takes(ev) {
			return due, nil
		}
		if ran, unread := n.ranBeforeWhatItsLogRemembers(ev); !ran {
			return occurrence.Of(n.name, occurrence.OnEvent, ev), unread
		}
	case t.ComesBack():
	case def.Config.Schedule != "":
		if at, came := def.Config.Schedule.Within(n.name, t); came && at.At().After(n.sinceWhenOn()) {
			return at.Act(occurrence.OnEvent), n.canReadItsRunsSince(at.At())
		}
	default:
		if missed, some := n.nothingCame(t.At); some {
			return occurrence.Of(n.name, occurrence.OnEvent, missed), nil
		}
	}
	return due, nil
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
	return true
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
