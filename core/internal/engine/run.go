package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

func runNow(a *App, d automations.Definition, ev *occurrence.Observed, now time.Time) (occurrence.Actual, error) {
	if ev != nil {
		return sampled(a, d, *ev)
	}
	occ := occurrence.At(d.Name(), occurrence.Manual, now)
	_, err := eventsOf(d, occ)
	return occ, err
}

type automationRun struct {
	g      *graph
	n      *automation
	name   string
	ask    *runAsk
	missed bool
	gap    *gapToRun
	dryRun bool
	extra  string
	log    io.Writer

	called   time.Time
	def      *automationDefinition
	needs    Dependencies
	on       attachment
	recalled occurrence.Actual
	lost     occurrence.Actual

	started time.Time
	occ     occurrence.Actual
	entry   history.Entry
	ending  runstatus.Run
	res     *RunResult
}

func (n *automation) runFor(ask *runAsk) *automationRun {
	r := &automationRun{g: n.g, n: n, ask: ask, log: logWriter{n.name}}
	_, r.entry.StandsAlone = n.standsAlone()
	if ask != nil {
		r.dryRun, r.extra, r.log, r.entry.Extra = ask.dryRun, ask.extra, ask.log, ask.extra
	}
	return r
}

func (r *automationRun) goesWith() *automationDefinition { return r.def }

func (r *automationRun) byHand() bool { return r.ask != nil }

func (r *automationRun) isDue() bool { return r.gap == nil && !r.byHand() }

func (r *automationRun) Does(ctx context.Context, starts func() error) error {
	ctx, r.called, r.started = r.g.OnItsOwn(ctx), time.Now(), time.Time{}
	if r.n.isGone() {
		return errNotInstalled(r.n.name)
	}
	if !r.byHand() && (!untilFullyAwake(ctx, r.n.name) || !r.g.app.untilSettled(ctx, r.n.name)) {
		return context.Cause(ctx)
	}
	release, err := r.prepares(ctx)
	if release != nil {
		defer release()
	}
	if err == nil {
		err = starts()
	}
	if err == nil && r.started.IsZero() {
		err = errors.New("it can't be put on record")
	}
	if err != nil {
		return err
	}
	defer sysenv.KeepAwake()()
	logf("%s: running %s", r.n.name, r.occ.ForText())
	if over := r.n.overLimit(); over != "" && !r.dryRun && r.def.Config.UsesModel && r.occ.Origin() != occurrence.OnEvent {
		fmt.Fprintf(r.log, "warning: %s; running anyway, as you started it\n", over)
	}
	runCtx, cancel := context.WithDeadline(ctx, r.started.Add(r.def.Config.Timeout))
	defer cancel()
	err = carryOut(runCtx, r.g.app, r.context())
	if err != nil && ctx.Err() == nil && errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		err = fmt.Errorf("timed out after %s (%s): %w", settings.DurationText(r.def.Config.Timeout), r.def.Key("timeout"), err)
	}
	err = r.ends(context.Cause(ctx), r.started, err)
	if hit := r.entry.PlanLimit; r.dryRun && hit != nil {
		_ = r.g.apply(&hitInADryRun{hit.Windows(*r.ending.FinishedAt), r.entry.Backend})
	}
	return err
}

func (r *automationRun) prepares(ctx context.Context) (release func(), err error) {
	if r.def, err = nil, r.g.OnceBuilt(ctx); err != nil {
		return nil, err
	}
	if r.gap != nil {
		if gap, is := r.n.stillToRun(*r.gap); is {
			if r.recalled, r.lost, err = r.n.recall(gap); err != nil {
				return nil, notRecalled{err}
			}
		}
	}
	def := r.n.runnable()
	if def == nil {
		return nil, nil
	}
	r.def, r.needs, r.entry.Folder = def, r.n.actionNeeds(def), def.Config.WorkFolder
	claims := claimFor(needsOf(edgesTo(r.n, r.needs)), r.n, !r.dryRun)
	if release, err = r.g.takeTurn(ctx, claims, r.waitsFor); err != nil {
		if ctx.Err() != nil {
			err = context.Cause(ctx)
		}
		return release, err
	}
	if def.Prompt != nil {
		r.on, err = r.n.runsOn()
	}
	return release, err
}

func (r *automationRun) isPrepared() bool {
	return r.def != nil && evaluating.Same(r.def, r.n.runnable()) && slices.Equal(r.n.actionNeeds(r.def), r.needs)
}

func (r *automationRun) IsOver(why error) {
	err := why
	switch {
	case errors.Is(why, errNotDue):
	case errors.Is(why, ErrStopped):
		logf("%s: stopped", r.n.name)
	case why != nil && r.started.IsZero():
		logf("%s: didn't start: %v", r.n.name, why)
		if errors.Is(why, looper.ErrStops) {
			err = errors.New("missed: " + notStartedReason)
		}
	case why != nil:
		logf("%s: failed: %v", r.n.name, why)
	default:
		logf("%s: done [%s]", r.n.name, r.res.Line)
	}
	if r.byHand() {
		r.ask.started = !r.started.IsZero()
		r.ask.answer(r.res, err)
	}
}

func (n *automation) isGone() bool { return n.g.automation(n.name) != n }

func (n *automation) notRunnable() error {
	if !hasFile(n) {
		return fmt.Errorf("%s is no longer installed", n.name)
	}
	if p := n.wrongIn(n.definition.Load()); p != nil {
		return &said.Error{Text: p.What}
	}
	return fmt.Errorf("%s changed as its turn came: run it again", n.name)
}

func (r *automationRun) waitsFor(app string) {
	_ = r.g.Write(context.Background(), func(w looper.Write) error {
		if j, is := r.n.jobNamed(r.name); is && j.Is.line != nil {
			line := *j.Is.line
			line.Reason, j.Is.line = app, &line
			r.g.queue.Says(w, r.name, j.Is)
		}
		return nil
	})
}

func (r *automationRun) live(run runstatus.Run, of occurrence.Actual) *history.Entry {
	run.SessionID, run.Folder, run.Backend, run.Extra = r.entry.SessionID, r.entry.Folder, r.entry.Backend, r.entry.Extra
	e := r.entry
	e.Run, e.Events = forOccurrence(run, of), of.Observed()
	return &e
}

func (r *automationRun) running(is itsRun) runstatus.Run {
	return runstatus.Run{ID: is.line.ID, QueuedAt: is.line.QueuedAt, StartedAt: is.started, Outcome: runstatus.OutcomeRunning, Deadline: new(is.started.Add(r.def.Config.Timeout))}
}

type notRecalled struct{ error }

func planLimitIn(err error) *usage.LimitHit {
	var limit *llm.PlanLimitError
	if !errors.As(err, &limit) {
		return nil
	}
	hit := &usage.LimitHit{Window: limit.Window}
	if !limit.ResetsAt.IsZero() {
		hit.ResetsAt = &limit.ResetsAt
	}
	return hit
}

func (r *automationRun) ends(cut error, started time.Time, err error) error {
	run := runOutcome(started, time.Now(), err)
	switch {
	case errors.Is(cut, ErrStopped), errors.Is(err, ErrStopped):
		err = ErrStopped
		run.Outcome, run.Reason = runstatus.OutcomeStopped, said.T("stopped on request (", said.Cmd("stop"), ")").String()
	case errors.Is(err, context.Canceled), errors.Is(err, looper.ErrStops), err != nil && cut != nil:
		run.Reason = "interrupted before it finished (the daemon stopped, or the run was cancelled)"
	case err == nil && r.res != nil:
		run.Reason = words.Clip(r.res.Note, words.LineCap)
	}
	var reauth *mcp.NeedsReauthError
	if errors.As(err, &reauth) {
		run.StoppedBy = r.g.signInOf(reauth.Server)
	}
	if r.ending, r.entry.PlanLimit = run, planLimitIn(err); r.res == nil {
		r.res = &RunResult{}
	}
	if !r.dryRun {
		r.res.ID = r.entry.ID
	}
	return err
}

func (r *automationRun) context() runContext {
	id := r.entry.ID
	return runContext{occ: r.occ, started: r.started, dryRun: r.dryRun, extra: r.extra, log: r.log, def: r.def, on: r.on, id: id, tell: r.tellsAs(id, r.def.Section()),
		note: r.runsAs, produced: func(res *RunResult) {
			r.res = res
			r.entry.Inputs, r.entry.Result, r.entry.Program = res.Inputs, res.Agent, res.Program
		}}
}

func (r *automationRun) tellsAs(id, section string) func(Notification) error {
	g, hook, dryRun := r.g, r.n.name, r.dryRun
	return func(n Notification) error {
		if dryRun {
			return nil
		}
		n.Hook, n.Section, n.Run = hook, section, cmp.Or(n.Run, id)
		return g.apply(n)
	}
}

func (r *automationRun) runsAs(backend, sessionID string) {
	was := r.entry.Run
	r.entry.Backend, r.entry.SessionID = cmp.Or(backend, was.Backend), cmp.Or(sessionID, was.SessionID)
	if r.dryRun || r.entry.Backend == was.Backend && r.entry.SessionID == was.SessionID {
		return
	}
	if err := r.g.apply(&runsAs{r, r.entry.Backend, r.entry.SessionID}); err != nil {
		logf("%s: %v", r.n.name, err)
	}
}

type runsAs struct {
	*automationRun
	backend, sessionID string
}

func (r *runsAs) apply(w looper.Write, g *graph) error {
	j, is := r.n.jobNamed(r.name)
	if !is || j.Is.line == nil {
		return nil
	}
	now, line := j.Is, *j.Is.line
	line.Backend, line.SessionID = r.backend, r.sessionID
	line, err := r.n.history().files(w, line)
	now.line = &line
	g.queue.Says(w, r.name, now)
	return err
}

func runOutcome(started, finished time.Time, runErr error) runstatus.Run {
	run := taskOutcome(started, finished, runErr)
	if errors.Is(runErr, mcp.ErrNeedsReauth) {
		run.Outcome = runstatus.OutcomeNeedsReauth
	}
	return run
}
