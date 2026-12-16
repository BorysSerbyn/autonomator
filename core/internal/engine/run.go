package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

type RunOptions struct {
	DryRun     bool
	Occurrence occurrence.Actual
	QueuedAt   *time.Time
	StaleAfter time.Time
	Log        io.Writer
}

func (a *App) lastRun(name string) *runstatus.Run {
	f, _ := a.RunFacts()
	return f.Ran(name).LastRun
}

func (a *App) inProgressBy(name string, t time.Time) bool {
	run := a.lastRun(name)
	return run != nil && (run.Outcome == runstatus.OutcomeRunning || run.Outcome == runstatus.OutcomeQueued) && begunBy(run, t)
}

const StartShows = 30 * time.Second

func (a *App) Started(name string, start func() (ended <-chan struct{}, err error)) error {
	before := begun(a.lastRun(name))
	ended, err := start()
	if err != nil {
		return err
	}
	limit := time.After(StartShows)
	for begun(a.lastRun(name)).Equal(before) {
		select {
		case <-ended:
			return nil
		case <-limit:
			return nil
		case <-time.After(50 * time.Millisecond):
		}
	}
	return nil
}

func begun(run *runstatus.Run) time.Time {
	if run == nil {
		return time.Time{}
	}
	return *cmp.Or(run.QueuedAt, &run.StartedAt)
}

func begunBy(run *runstatus.Run, t time.Time) bool {
	return !cmp.Or(run.QueuedAt, &run.StartedAt).After(t)
}

func (a *App) RunNow(x *Hook, ev *occurrence.Observed, now time.Time) (occurrence.Actual, error) {
	if ev != nil {
		return x.trigger.sample(a, x.Name(), *ev)
	}
	occ := occurrence.At(x.Name(), occurrence.Manual, now)
	_, err := x.trigger.events(occ)
	return occ, err
}

func (a *App) CheckRun(x *Hook, dryRun bool) error {
	if p := x.action.unusable(a); p != nil {
		return p.Err()
	}
	cfg, err := a.RunConfig(x)
	if err != nil || (dryRun && !cfg.DryRunsNeedTrust) {
		return nil
	}
	why, err := a.Untrusted(x)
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

const notStartedReason = "not run: the scheduler stopped, or the run was cancelled, before its turn"

func (a *App) Run(ctx context.Context, x *Hook, o RunOptions) (*RunResult, error) {
	called := time.Now()
	occ := o.Occurrence
	if occ.Origin() == "" {
		occ = occurrence.At(x.Name(), occurrence.Manual, called)
	}
	cfg, cfgErr := a.RunConfig(x)
	if err := a.CheckRun(x, o.DryRun); err != nil {
		return nil, err
	}
	r := &runRecord{a: a, x: x, occ: occ, dryRun: o.DryRun, queuedAt: o.QueuedAt, live: runstatus.Run{Folder: cfg.WorkFolder}}
	if cfgErr == nil {
		r.cfg = &cfg
	}
	if !occ.CatchesUp() {
		since := called
		if o.QueuedAt != nil {
			since = *o.QueuedAt
		}
		var endWatch func()
		ctx, endWatch = watchStop(ctx, a.Layout.StopRequest(x.Name()), since)
		defer endWatch()
	}
	release, inherit, err := takeTurn(ctx, a, x, !cfg.Queued, o.DryRun, func(reason string) {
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
		return nil, r.ended(ctx, called, nil, err)
	}
	defer release()
	started := time.Now()
	id := history.RunID(x.Name(), started)
	if !o.DryRun {
		if id, err = history.Reserve(a.Layout.History(), x.Name(), started); err != nil {
			return nil, r.ended(ctx, started, nil, err)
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
			return nil, r.ended(ctx, started, nil, err)
		} else if skip != "" {
			r.finish(runstatus.Run{StartedAt: started, FinishedAt: &started, Outcome: runstatus.OutcomeSkipped, Reason: skip}, nil)
			return nil, errors.New("skipped: " + skip)
		}
	}
	defer sysenv.KeepAwake()()
	r.record(runstatus.Run{StartedAt: started, Outcome: runstatus.OutcomeRunning})
	if cfgErr != nil {
		return nil, r.ended(ctx, started, nil, cfgErr)
	}
	deadline := started.Add(cfg.Timeout)
	running := runstatus.Run{StartedAt: started, Outcome: runstatus.OutcomeRunning, Deadline: &deadline}
	r.record(running)
	runCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	res, err := carryOut(runCtx, a, x, runContext{
		occ: occ, started: started, dryRun: o.DryRun, log: o.Log, cfg: cfg, id: id, inherit: inherit,
		note: func(change func(*runstatus.Run)) {
			change(&r.live)
			r.record(running)
		},
	})
	if err != nil && ctx.Err() == nil && errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		err = fmt.Errorf("timed out after %s (%s): %w", settings.DurationText(cfg.Timeout), x.key("timeout"), err)
	}
	return res, r.ended(ctx, started, res, err)
}

func carryOut(ctx context.Context, a *App, x *Hook, rc runContext) (*RunResult, error) {
	evs, err := x.trigger.events(rc.occ)
	if err != nil {
		return &RunResult{}, err
	}
	rc.events, rc.x, rc.trustCommand = evs, x, TrustCommand(x)
	return x.action.run(ctx, a, rc)
}

type runRecord struct {
	a        *App
	x        *Hook
	occ      occurrence.Actual
	dryRun   bool
	queuedAt *time.Time
	live     runstatus.Run
	cfg      *RunConfig
}

func (r *runRecord) withLive(run runstatus.Run) runstatus.Run {
	run.SessionID, run.Folder, run.QueuedAt, run.Backend = r.live.SessionID, r.live.Folder, r.queuedAt, r.live.Backend
	run.ID = cmp.Or(run.ID, r.live.ID)
	return run
}

func (r *runRecord) record(run runstatus.Run) {
	if !r.dryRun && !r.occ.CatchesUp() {
		writeStatus(r.a, r.x.Name(), forOccurrence(r.withLive(run), r.occ))
	}
}

func (r *runRecord) finish(run runstatus.Run, res *RunResult) {
	if r.dryRun {
		return
	}
	saveRun(r.a, r.occ, r.withLive(run), res, !r.occ.CatchesUp())
	afterRecord(r.a, r.x.Name(), r.x, r.cfg)
}

func (r *runRecord) ended(ctx context.Context, started time.Time, res *RunResult, err error) error {
	run := runOutcome(started, time.Now(), res, err)
	switch {
	case errors.Is(context.Cause(ctx), ErrStopped):
		err = ErrStopped
		run.Outcome, run.Reason = runstatus.OutcomeStopped, said.T("stopped on request (", said.Cmd("stop"), ")").String()
	case errors.Is(err, context.Canceled), err != nil && ctx.Err() != nil:
		run.Reason = "interrupted before it finished (the scheduler stopped, or the run was cancelled)"
	}
	r.finish(run, res)
	return err
}

func forOccurrence(run runstatus.Run, o occurrence.Actual) runstatus.Run {
	run.Hook, run.Origin, run.OccurrenceID, run.Occurrence = o.Hook(), o.Stored(), o.ID(), o.Key()
	if at := o.At(); !at.IsZero() {
		run.For = &at
	}
	return run
}

func recordRun(a *App, x *Hook, occ occurrence.Actual, run runstatus.Run, res *RunResult) {
	if x == nil {
		var err error
		if x, err = a.Runnable(occ.Hook()); err != nil {
			return
		}
	}
	saveRun(a, occ, run, res, true)
	afterRecord(a, occ.Hook(), x, nil)
}

func saveRun(a *App, occ occurrence.Actual, run runstatus.Run, res *RunResult, status bool) {
	writeRun(a, forOccurrence(run, occ), occ.Observed(), res, status)
}

func writeRun(a *App, run runstatus.Run, events []occurrence.Observed, res *RunResult, status bool) {
	var err error
	if run.ID == "" {
		run.ID, err = history.Reserve(a.Layout.History(), run.Hook, run.StartedAt)
	}
	if status {
		writeStatus(a, run.Hook, run)
	}
	e := history.Entry{Run: run, Events: events}
	if res != nil {
		e.Inputs, e.Result, e.Program = res.Inputs, res.Agent, res.Program
	}
	if err == nil {
		err = history.Save(a.Layout.History(), e)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not save run history:", err)
	}
}

type afterRun func(a *App, x *Hook, cfg *RunConfig)

var afterRuns []afterRun

func afterRecord(a *App, name string, x *Hook, cfg *RunConfig) {
	if x == nil {
		x, _ = a.Runnable(name)
	}
	for _, observe := range afterRuns {
		observe(a, x, cfg)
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
	return run
}

func writeStatus(a *App, name string, run runstatus.Run) {
	if err := a.change(&ranRun{Name: name, Run: run}); err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not record run status:", err)
	}
}

func overBudget(ctx context.Context, a *App, occ occurrence.Actual, log io.Writer, now time.Time) (string, error) {
	r, err := a.Usage(ctx, now)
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

const runsKey = "runs:"

type ranRun struct {
	Name string
	Run  runstatus.Run
}

func (c *ranRun) Apply(a *App) error {
	return a.ran(c.Name, func(r *runstatus.Ran) { r.LastRun = &c.Run })
}

func (a *App) ran(name string, change func(*runstatus.Ran)) error {
	s, err := atomicfile.ReadStates(a.Layout.State())
	if err != nil {
		return err
	}
	r, err := atomicfile.Load[runstatus.Ran](s, runsKey+name)
	if err != nil {
		return err
	}
	change(&r)
	return atomicfile.Save(a.Layout.State(), map[string]runstatus.Ran{runsKey + name: r})
}

func (a *App) RunFacts() (*runstatus.Facts, error) {
	s, err := a.states()
	if err != nil {
		return nil, err
	}
	f := &runstatus.Facts{Hooks: map[string]runstatus.Ran{}}
	for _, key := range s.Keys(runsKey) {
		if f.Hooks[strings.TrimPrefix(key, runsKey)], err = atomicfile.Load[runstatus.Ran](s, key); err != nil {
			return nil, err
		}
	}
	return f, nil
}
