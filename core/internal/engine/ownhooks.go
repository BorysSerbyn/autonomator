package engine

import (
	"context"
	"iter"
	"reflect"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

type thing interface {
	looper.Thing
	statustree.Node
	joined(g *graph)
	tendedBy() *tending
	seesToItsNeeds() bool
	check() *looper.Hook
}

type tending struct {
	looper.Node
	g               *graph
	checker         *looper.Hook
	looks           []*look
	streams         []*heldStream
	fixes           map[*looper.Hook]said.Text
	stuckInItsWords *looper.Hook
	judged
}

type look struct {
	*looper.Hook
	local    bool
	outdated func() bool
}

func (l *look) outdatedWhile(so func() bool) { l.outdated = so }

func (l *look) isOutdated() bool { return l.outdated != nil && l.outdated() }

func (t *tending) joined(g *graph) { t.g = g }

func (t *tending) tendedBy() *tending { return t }

func (*tending) seesToItsNeeds() bool { return false }

func (t *tending) check() *looper.Hook { return t.checker }

func (t *tending) fixedBy(fix said.Text, h *looper.Hook) *looper.Hook {
	if t.fixes == nil {
		t.fixes = map[*looper.Hook]said.Text{}
	}
	t.fixes[h] = fix
	return h
}

func (t *tending) whatsWrong(goes looper.Goes) *problem.Problem {
	switch {
	case goes.StuckPast > 0 && goes.Hook == t.stuckInItsWords:
		return nil
	case goes.StuckPast > 0:
		return &problem.Problem{What: said.T("it's stuck: it began to " + goes.Name() + " more than " + settings.DurationText(goes.StuckPast) + " ago and hasn't finished"),
			Fix: said.T("if the computer is asking you for something, such as to unlock the Keychain or keyring, answer it; if not, ", restartTheDaemon()), Severity: problem.Error, PassesPause: true}
	case !goes.InForce || goes.Failed == "":
		return nil
	}
	is := &problem.Problem{What: said.T("can't " + goes.Name() + ": " + goes.Failed), Severity: problem.Attention, Quiet: true, PassesPause: true}
	if goes.Kind() == looper.AnActuator {
		is.Severity, is.Quiet, is.Fix = problem.Error, false, t.fixes[goes.Hook]
	}
	return is
}

func (t *tending) actuators() (each []*looper.Hook) {
	for h := range t.Hooks() {
		if h.Kind() == looper.AnActuator {
			each = append(each, h)
		}
	}
	return each
}

func lineTo[T statustree.Node](from thing) (to T) {
	for _, l := range from.tendedBy().Lines() {
		if is, ok := l.To.(T); ok {
			return is
		}
	}
	return to
}

func nodesBelow(n statustree.Node) (below []statustree.Node) {
	for _, l := range n.(thing).tendedBy().Lines() {
		below = append(below, l.To.(thing))
	}
	return below
}

func withAllBelow(n thing) iter.Seq[thing] {
	seen := map[thing]bool{}
	var visit func(n thing, yield func(thing) bool) bool
	visit = func(n thing, yield func(thing) bool) bool {
		if seen[n] {
			return true
		}
		if seen[n] = true; !yield(n) {
			return false
		}
		for _, l := range n.tendedBy().Lines() {
			if !visit(l.To.(thing), yield) {
				return false
			}
		}
		return true
	}
	return func(yield func(thing) bool) { visit(n, yield) }
}

func restartTheDaemon() said.Text {
	return said.T("restart the daemon: `", said.Cmd("login-items", "stop"), "`, then `", said.Cmd("login-items", "start"), "`")
}

type described struct {
	of    statustree.Node
	is    DependencyFacts
	needs []dependsOn
}

type dependsOn struct {
	*described
	off bool
}

func (d *described) Same(as *described) bool {
	return d == as || d.of == as.of && slices.Equal(d.needs, as.needs) && reflect.DeepEqual(d.is, as.is)
}

type judged struct {
	description *evaluating.Output[*described]
	verdict     *evaluating.Output[statustree.Verdict]
	status      *evaluating.Output[*statustree.Status]
}

func actedSince(at time.Time, of []thing) bool {
	return slices.ContainsFunc(of, func(n thing) bool {
		return slices.ContainsFunc(n.tendedBy().actuators(), func(h *looper.Hook) bool { return h.LastRan().After(at) })
	})
}

func (t *tending) anActuatorFailed() bool {
	return slices.ContainsFunc(t.actuators(), func(h *looper.Hook) bool { return h.Failed() != "" })
}

func taskOutcome(started, finished time.Time, err error) runstatus.Run {
	run := runstatus.Run{StartedAt: started, FinishedAt: &finished, Outcome: runstatus.OutcomeSuccess}
	if err != nil {
		run.Outcome = runstatus.OutcomeFailed
		run.Reason, run.ReasonSays = reasonOf(err)
	}
	return run
}

func reasonOf(err error) (reason string, says said.Text) {
	reason, says = said.FromErr(err)
	return words.Clip(reason, words.LineCap), says
}

func (g *graph) handsOver(j *dispatch.Job) looper.Job {
	if j == nil {
		return looper.Job{}
	}
	return looper.Do(func(ctx context.Context) error {
		g.disp.Take(ctx, *j)
		return nil
	})
}
