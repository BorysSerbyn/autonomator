package engine

import (
	"maps"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type whichFailed struct{ namedValue[failedHooks] }

type failedHooks map[string]string

func (f *failedHooks) why(hook string) string {
	if f == nil {
		return ""
	}
	return (*f)[hook]
}

func (w *whichFailed) ran(hook, failed string) {
	was := w.Load()
	if was.why(hook) == failed {
		return
	}
	is := failedHooks{}
	if was != nil {
		maps.Copy(is, *was)
	}
	if is[hook] = failed; failed == "" {
		delete(is, hook)
	}
	w.Store(&is)
}

func (f *flow[In, Out]) whyFailed() string { return f.failures.Load().why(f.Name()) }

func (f *flow[In, Out]) failure(why string) *problem.Problem {
	is := &problem.Problem{What: said.T("can't " + f.Name() + ": " + why), Severity: problem.Attention, Quiet: true, PassesPause: true}
	if f.kind == sequencer.Actuator {
		is.Severity, is.Quiet, is.Fix = problem.Error, false, f.fix
	}
	return is
}

func (f *flow[In, Out]) record(asked string, failed error) {
	run := &ranOwn[In, Out]{hook: f, run: lastRun{time.Now(), asked}}
	if failed != nil {
		run.failed, _ = reasonOf(failed)
	}
	if err := f.g.writer.apply(run); err != nil {
		logf("%s: its run can't be recorded: %v", f.Name(), err)
	}
}

type ranOwn[In input, Out output] struct {
	hook   *flow[In, Out]
	run    lastRun
	failed string
}

func (c *ranOwn[In, Out]) apply(*graph) error {
	c.hook.last = c.run
	c.hook.failures.ran(c.hook.Name(), c.failed)
	return nil
}

func (t *tending) anActuatorFailed() bool {
	return slices.ContainsFunc(t.actuators, func(h Hook) bool { return h.(*Actuator).whyFailed() != "" })
}

func (f *flow[In, Out]) isNeededSince(at time.Time) bool {
	since := f.node.(thing).tendedBy().neededSince.Load()
	return since != nil && since.After(at)
}
