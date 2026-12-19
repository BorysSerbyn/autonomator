package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/words"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/gaps"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

type RunOptions struct {
	DryRun     bool
	Extra      string
	Occurrence occurrence.Actual
	QueuedAt   *time.Time
	StaleAfter time.Time
	Log        io.Writer
}

func (a *App) RunNow(x *Automation, ev *occurrence.Observed, now time.Time) (occurrence.Actual, error) {
	if ev != nil {
		return x.trigger.sample(a, x.Name(), *ev)
	}
	occ := occurrence.At(x.Name(), occurrence.Manual, now)
	_, err := x.trigger.events(occ)
	return occ, err
}

func (a *App) CheckRun(x *Automation, dryRun bool) error {
	if p := x.action.unusable(a); p != nil {
		return p.Err()
	}
	cfg, err := a.RunConfig(x)
	if err != nil || (dryRun && !cfg.DryRunsNeedTrust) {
		return nil
	}
	n, err := a.graph.automationNamed(x.Name())
	if err != nil {
		return err
	}
	why, err := n.reviewOf(approvalOf(a, x)).untrusted()
	switch {
	case err != nil:
		return err
	case why.IsZero():
		return nil
	case dryRun:
		return said.Errorf("%s isn't trusted to run, even as a dry run: %s", x.Name(), why)
	}
	return said.Errorf("%s isn't trusted to run for real: %s (a dry run needs no trust)", x.Name(), why)
}

const notStartedReason = "not run: the daemon stopped, or the run was cancelled, before its turn"

func (a *App) Run(ctx context.Context, x *Automation, o RunOptions) (*RunResult, error) {
	occ := o.Occurrence
	if occ.Origin() == "" {
		occ = occurrence.At(x.Name(), occurrence.Manual, time.Now())
	}
	staleness := dispatch.NeverStale
	if !o.StaleAfter.IsZero() {
		staleness = o.StaleAfter.Sub(occ.At())
	}
	n, err := a.graph.automationNamed(x.Name())
	if err != nil {
		return nil, err
	}
	ask := newRunAsk(ctx, o.DryRun, o.Extra, o.Log)
	n.hook.run(ctx, a, dispatch.Due{Occurrence: occ, Staleness: staleness, QueuedAt: o.QueuedAt, Asked: ask}, a.hookRan(x.Name(), occ))
	return ask.wait(context.Background())
}

func (a *App) hookRan(name string, occ occurrence.Actual) func(runstatus.Run) {
	return func(run runstatus.Run) { writeStatus(a, name, forOccurrence(run, occ)) }
}

func (a *App) run(ctx context.Context, x *Automation, o RunOptions, note func(runstatus.Run)) (*RunResult, error) {
	called := time.Now()
	occ := o.Occurrence
	cfg, cfgErr := a.RunConfig(x)
	if err := a.CheckRun(x, o.DryRun); err != nil {
		return nil, err
	}
	r := &runRecord{a: a, x: x, occ: occ, dryRun: o.DryRun, queuedAt: o.QueuedAt, live: runstatus.Run{Folder: cfg.WorkFolder, Extra: o.Extra}, note: note}
	release, err := takeTurn(ctx, a, x, o.DryRun, func(reason string) {
		if r.queuedAt == nil {
			r.queuedAt = &called
		}
		r.record(runstatus.Run{StartedAt: *r.queuedAt, Outcome: runstatus.OutcomeQueued, Reason: reason})
	})
	if err != nil && ctx.Err() != nil && !errors.Is(context.Cause(ctx), ErrStopped) {
		now := time.Now()
		r.finish(runstatus.Run{StartedAt: called, FinishedAt: &now, Outcome: runstatus.OutcomeMissed, Reason: notStartedReason}, nil)
		return nil, errors.New("missed: " + notStartedReason)
	}
	if err != nil {
		return r.ended(ctx, called, nil, err)
	}
	defer release()
	started := time.Now()
	id := history.RunID(x.Name(), started) + "-dry-run"
	if !o.DryRun {
		if id, err = history.Reserve(a.Layout.History(), x.Name(), started); err != nil {
			return r.ended(ctx, started, nil, err)
		}
		r.live.ID = id
	}
	if !o.StaleAfter.IsZero() && started.After(o.StaleAfter) {
		reason := fmt.Sprintf("got its turn at %s, past its staleness (other runs took longer); not run", started.Format("15:04"))
		r.finish(runstatus.Run{StartedAt: started, FinishedAt: &started, Outcome: runstatus.OutcomeMissed, Reason: reason}, nil)
		return nil, errors.New("missed: " + reason)
	}
	if !o.DryRun && cfg.UsesModel {
		if skip, err := overBudget(ctx, a, occ, o.Log, started); err != nil {
			return r.ended(ctx, started, nil, err)
		} else if skip != "" {
			r.finish(runstatus.Run{StartedAt: started, FinishedAt: &started, Outcome: runstatus.OutcomeSkipped, Reason: skip}, nil)
			return nil, errors.New("skipped: " + skip)
		}
	}
	defer sysenv.KeepAwake()()
	r.record(runstatus.Run{StartedAt: started, Outcome: runstatus.OutcomeRunning})
	if cfgErr != nil {
		return r.ended(ctx, started, nil, cfgErr)
	}
	deadline := started.Add(cfg.Timeout)
	running := runstatus.Run{StartedAt: started, Outcome: runstatus.OutcomeRunning, Deadline: &deadline}
	r.record(running)
	runCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	res, err := carryOut(runCtx, a, x, runContext{
		occ: occ, started: started, dryRun: o.DryRun, extra: o.Extra, log: o.Log, cfg: cfg, id: id,
		note: func(change func(*runstatus.Run)) {
			change(&r.live)
			r.record(running)
		},
	})
	if err != nil && ctx.Err() == nil && errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		err = fmt.Errorf("timed out after %s (%s): %w", settings.DurationText(cfg.Timeout), x.key("timeout"), err)
	}
	return r.ended(ctx, started, res, err)
}

func carryOut(ctx context.Context, a *App, x *Automation, rc runContext) (*RunResult, error) {
	evs, err := x.trigger.events(rc.occ)
	if err != nil {
		return &RunResult{}, err
	}
	rc.events, rc.x, rc.trustCommand = evs, x, TrustCommand(x)
	return x.action.run(ctx, a, rc)
}

type runRecord struct {
	a        *App
	x        *Automation
	occ      occurrence.Actual
	dryRun   bool
	queuedAt *time.Time
	live     runstatus.Run
	note     func(runstatus.Run)
}

func (r *runRecord) withLive(run runstatus.Run) runstatus.Run {
	run.SessionID, run.Folder, run.QueuedAt, run.Backend, run.Extra = r.live.SessionID, r.live.Folder, r.queuedAt, r.live.Backend, r.live.Extra
	run.ID = cmp.Or(run.ID, r.live.ID)
	return run
}

func (r *runRecord) record(run runstatus.Run) {
	if !r.dryRun && !r.occ.CatchesUp() {
		r.note(r.withLive(run))
	}
}

func (r *runRecord) finish(run runstatus.Run, res *RunResult) {
	if !r.dryRun {
		archive(r.a, history.Entry{Run: forOccurrence(r.withLive(run), r.occ), Events: r.occ.Observed()}, res)
	}
}

func (r *runRecord) ended(ctx context.Context, started time.Time, res *RunResult, err error) (*RunResult, error) {
	run := runOutcome(started, time.Now(), res, err)
	switch {
	case errors.Is(context.Cause(ctx), ErrStopped):
		err = ErrStopped
		run.Outcome, run.Reason = runstatus.OutcomeStopped, said.T("stopped on request (", said.Cmd("stop"), ")").String()
	case errors.Is(err, context.Canceled), err != nil && ctx.Err() != nil:
		run.Reason = "interrupted before it finished (the daemon stopped, or the run was cancelled)"
	}
	r.finish(run, res)
	if res != nil && !r.dryRun {
		res.ID = r.live.ID
	}
	return res, err
}

func forOccurrence(run runstatus.Run, o occurrence.Actual) runstatus.Run {
	run.Hook, run.Origin, run.OccurrenceID, run.Occurrence = o.Hook(), o.Stored(), o.ID(), o.Key()
	if at := o.At(); !at.IsZero() {
		run.For = &at
	}
	return run
}

func recordRun(a *App, occ occurrence.Actual, run runstatus.Run) {
	if _, err := a.Runnable(occ.Hook()); err == nil {
		archive(a, history.Entry{Run: forOccurrence(run, occ), Events: occ.Observed()}, nil)
	}
}

func archive(a *App, e history.Entry, res *RunResult) {
	var err error
	if e.ID == "" {
		e.ID, err = history.Reserve(a.Layout.History(), e.Hook, e.StartedAt)
	}
	run := e.Run
	if res != nil {
		e.Inputs, e.Result, e.Program = res.Inputs, res.Agent, res.Program
	}
	if err == nil {
		err = history.Save(a.Layout.History(), e)
	}
	ended := &ranEnded{Run: run}
	if err != nil {
		logf("%s: could not save run history: %v", run.Hook, err)
		ended.HistoryUnsaved = err.Error()
	}
	if r := e.Result; r != nil && r.CostUSD > 0 {
		ended.Spend = &spend{Run: usage.Run{StartedAt: run.StartedAt, CostUSD: r.CostUSD}, Backend: cmp.Or(r.Backend, run.Backend)}
	}
	if r := e.Result; r != nil {
		ended.Unpriced = r.Unpriced()
	}
	if err := a.change(ended); err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not record run status:", err)
	}
}

func runOutcome(started, finished time.Time, res *RunResult, runErr error) runstatus.Run {
	run := runstatus.Run{StartedAt: started, FinishedAt: &finished, Outcome: runstatus.OutcomeSuccess}
	var unmet unmetError
	switch {
	case errors.As(runErr, &unmet):
		run.Outcome = unmet.outcome
		run.Reason, run.ReasonSays = said.FromErr(runErr)
	case errors.Is(runErr, mcp.ErrNeedsReauth):
		run.Outcome = runstatus.OutcomeNeedsReauth
		run.Reason, run.ReasonSays = said.FromErr(runErr)
	case runErr != nil:
		run.Outcome = runstatus.OutcomeFailed
		run.Reason, run.ReasonSays = said.FromErr(runErr)
	case res != nil:
		run.Reason = res.Note
	}
	run.Reason = words.Clip(run.Reason, words.LineCap)
	return run
}

func writeStatus(a *App, name string, run runstatus.Run) {
	if err := a.change(&ranRun{Name: name, Run: run}); err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not record run status:", err)
	}
}

func overBudget(ctx context.Context, a *App, occ occurrence.Actual, log io.Writer, now time.Time) (string, error) {
	r, err := a.measuredUsage(ctx, now)
	if err != nil || !r.Over {
		return "", err
	}
	if occ.Origin() == occurrence.OnEvent {
		return r.Reason, nil
	}
	if log != nil {
		fmt.Fprintf(log, "warning: %s; running anyway, as you started it\n", r.Reason)
	}
	return "", nil
}

type ranEnded struct {
	Run            runstatus.Run
	Spend          *spend
	Unpriced       string
	HistoryUnsaved string
}

func (c *ranEnded) Apply(g *graph) error {
	g.runHistory().unsaved.Store(&c.HistoryUnsaved)
	if c.Spend != nil {
		g.top().spend(*c.Spend)
	}
	n, err := g.automationNamed(c.Run.Hook)
	if err != nil {
		return err
	}
	if c.Unpriced != "" || c.Spend != nil {
		n.unpriced.Store(&c.Unpriced)
	}
	if !occurrence.CatchesUp(c.Run.Origin) {
		n.hook.last.Store(&c.Run)
	}
	n.changeGaps(func(open *gaps.Open) { open.Ran(c.Run) })
	return nil
}

type ranRun struct {
	Name string
	Run  runstatus.Run
}

func (c *ranRun) Apply(g *graph) error {
	h, err := g.hookNamed(c.Name)
	if err == nil {
		h.last.Store(&c.Run)
	}
	return err
}

func (a *App) Ran(name string, run runstatus.Run) error {
	return a.change(&ranRun{Name: name, Run: run})
}

type task func(ctx context.Context, a *App) error

func (t task) Run(ctx context.Context, a *App, _ dispatch.Due, note func(runstatus.Run)) {
	started := time.Now()
	err := t(ctx, a)
	note(runOutcome(started, time.Now(), nil, err))
}

func (task) Missed(*App, dispatch.Due, time.Duration) {}
