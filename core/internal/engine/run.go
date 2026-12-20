package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/words"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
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
	_ = a.graph.letThrough(ctx, nil, n, dispatch.Due{Occurrence: occ, Staleness: staleness, QueuedAt: o.QueuedAt, Run: ask})
	return ask.wait(context.Background())
}

type automationRun struct {
	g        *graph
	turns    turns
	n        *automation
	x        *Automation
	c        RunConfig
	d        dispatch.Due
	ask      *runAsk
	dryRun   bool
	extra    string
	log      io.Writer
	queuedAt *time.Time
	started  time.Time
	mu       sync.Mutex
	entry    history.Entry
	res      *RunResult
}

func (g *graph) letThrough(ctx context.Context, turns turns, n *automation, d dispatch.Due) error {
	ask := askedBy(d)
	act := n.action.Load()
	if act == nil {
		err := fmt.Errorf("%s can't run: its file doesn't load", n.name)
		ask.answer(nil, err)
		return err
	}
	r := &automationRun{g: g, turns: turns, n: n, x: act.x, c: act.c, d: d, ask: ask, log: logWriter{n.name}, queuedAt: d.QueuedAt}
	if ask != nil {
		r.dryRun, r.extra, r.log = ask.dryRun, ask.extra, ask.log
	}
	if ask == nil && !d.Occurrence.CatchesUp() {
		occ, e, ok := act.admit(ctx, g, d)
		if !ok {
			return nil
		}
		r.d.Occurrence, r.entry = occ, e
	}
	if ask != nil {
		var cancel context.CancelCauseFunc
		ctx, cancel = context.WithCancelCause(ctx)
		defer cancel(nil)
		defer context.AfterFunc(ask.ctx, func() { cancel(context.Cause(ask.ctx)) })()
		ask.begin()
	}
	name := n.name
	logf("%s: running %s", name, r.d.Occurrence.ForText())
	err := r.run(ctx)
	switch {
	case errors.Is(err, ErrStopped):
		logf("%s: stopped", name)
	case err != nil:
		logf("%s: failed: %v", name, err)
	default:
		logf("%s: done [%s]", name, r.res.Line)
	}
	ask.answer(r.res, err)
	return err
}

func (r *automationRun) run(ctx context.Context) error {
	called, occ := time.Now(), r.d.Occurrence
	if err := r.g.app.CheckRun(r.x, r.dryRun); err != nil {
		return r.refused(err)
	}
	r.entry.Folder, r.entry.Extra = r.c.WorkFolder, r.extra
	var action []edge
	if def := r.n.def.Load(); def != nil {
		action = def.action
	}
	c, err := claimFor(needsOf(action), r.x.Name(), !r.dryRun)
	if err != nil {
		return r.ended(ctx, called, err)
	}
	release, err := r.takeTurn(ctx, c, func(reason string) {
		if r.queuedAt == nil {
			r.queuedAt = &called
		}
		r.record(runstatus.Run{StartedAt: *r.queuedAt, Outcome: runstatus.OutcomeQueued, Reason: reason})
	})
	if err != nil && ctx.Err() != nil && !errors.Is(context.Cause(ctx), ErrStopped) {
		now := time.Now()
		r.finish(runstatus.Run{StartedAt: called, FinishedAt: &now, Outcome: runstatus.OutcomeMissed, Reason: notStartedReason})
		return errors.New("missed: " + notStartedReason)
	}
	if err != nil {
		return r.ended(ctx, called, err)
	}
	defer release()
	r.started = time.Now()
	started := r.started
	if staleAfter := occ.At().Add(r.d.Staleness); r.d.Staleness != dispatch.NeverStale && started.After(staleAfter) {
		reason := fmt.Sprintf("got its turn at %s, past its staleness (other runs took longer); not run", started.Format("15:04"))
		r.finish(runstatus.Run{StartedAt: started, FinishedAt: &started, Outcome: runstatus.OutcomeMissed, Reason: reason})
		return errors.New("missed: " + reason)
	}
	if !r.dryRun && r.c.UsesModel {
		if skip := r.g.overBudget(ctx, occ, r.log); skip != "" {
			r.finish(runstatus.Run{StartedAt: started, FinishedAt: &started, Outcome: runstatus.OutcomeSkipped, Reason: skip})
			return errors.New("skipped: " + skip)
		}
	}
	defer sysenv.KeepAwake()()
	deadline := started.Add(r.c.Timeout)
	r.record(runstatus.Run{StartedAt: started, Outcome: runstatus.OutcomeRunning, Deadline: &deadline})
	runCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	d := r.d
	d.Run = r
	err = r.n.hook.action()(runCtx, d, r.submit)
	if err != nil && ctx.Err() == nil && errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		err = fmt.Errorf("timed out after %s (%s): %w", settings.DurationText(r.c.Timeout), r.x.key("timeout"), err)
	}
	return r.ended(ctx, started, err)
}

func (r *automationRun) refused(err error) error {
	if r.entry.ID != "" || r.d.Occurrence.CatchesUp() {
		now := time.Now()
		r.finish(taskOutcome(now, now, err))
	}
	return err
}

func (r *automationRun) live(run runstatus.Run) history.Entry {
	r.mu.Lock()
	defer r.mu.Unlock()
	run.SessionID, run.Folder, run.QueuedAt, run.Backend, run.Extra = r.entry.SessionID, r.entry.Folder, r.queuedAt, r.entry.Backend, r.entry.Extra
	run.ID = cmp.Or(run.ID, r.entry.ID)
	e := r.entry
	e.Run, e.Events = forOccurrence(run, r.d.Occurrence), r.d.Occurrence.Observed()
	return e
}

func (r *automationRun) record(run runstatus.Run) {
	if r.dryRun {
		return
	}
	c := &ranRun{Name: r.x.Name(), Entry: r.live(run)}
	if err := r.g.loop.apply(c); err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not record run status:", err)
	}
	r.mu.Lock()
	r.entry.ID = c.Entry.ID
	r.mu.Unlock()
}

func (r *automationRun) finish(run runstatus.Run) {
	if !r.dryRun {
		fileRun(r.g.app, r.live(run))
	}
}

func (r *automationRun) ended(ctx context.Context, started time.Time, err error) error {
	run := runOutcome(started, time.Now(), err)
	switch {
	case errors.Is(context.Cause(ctx), ErrStopped):
		err = ErrStopped
		run.Outcome, run.Reason = runstatus.OutcomeStopped, said.T("stopped on request (", said.Cmd("stop"), ")").String()
	case errors.Is(err, context.Canceled), err != nil && ctx.Err() != nil:
		run.Reason = "interrupted before it finished (the daemon stopped, or the run was cancelled)"
	case err == nil && r.res != nil:
		run.Reason = words.Clip(r.res.Note, words.LineCap)
	}
	r.finish(run)
	if r.res == nil {
		r.res = &RunResult{}
	}
	if !r.dryRun {
		r.res.ID = r.entry.ID
	}
	return err
}

func (r *automationRun) context(submit func(Changes) error) runContext {
	id := history.RunID(r.x.Name(), r.started) + "-dry-run"
	if !r.dryRun {
		id = r.entry.ID
	}
	return runContext{occ: r.d.Occurrence, started: r.started, dryRun: r.dryRun, extra: r.extra, log: r.log, cfg: r.c, x: r.x, id: id, trustCommand: TrustCommand(r.x),
		submit: submit}
}

func (r *automationRun) submit(c Changes) error {
	r.mu.Lock()
	id := r.entry.ID
	r.mu.Unlock()
	for _, m := range c.Mutations {
		rc, ok := m.(*runChanged)
		if !ok {
			return fmt.Errorf("%w: it may change only its own run's entry", errBrokeItsFlow)
		}
		rc.Hook, rc.ID = r.x.Name(), id
		r.changed(rc)
	}
	for i := range c.Notifications {
		t := &c.Notifications[i].Target
		t.Hook, t.Section, t.Run = r.x.Name(), r.x.Section(), cmp.Or(t.Run, id)
	}
	if r.dryRun {
		return nil
	}
	return r.g.loop.take(c)
}

func (r *automationRun) changed(c *runChanged) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.entry.Backend, r.entry.SessionID = cmp.Or(c.Backend, r.entry.Backend), cmp.Or(c.SessionID, r.entry.SessionID)
	if res := c.Produced; res != nil {
		r.res = res
		r.entry.Inputs, r.entry.Result, r.entry.Program = res.Inputs, res.Agent, res.Program
	}
}

type runChanged struct {
	Hook, ID           string
	Backend, SessionID string
	Produced           *RunResult
}

func (c *runChanged) apply(g *graph) error {
	n, err := g.automationNamed(c.Hook)
	if err != nil {
		return err
	}
	_, stamp, _ := strings.Cut(c.ID, "/")
	e, err := n.hook.runs.Get(stamp)
	if err != nil {
		return err
	}
	e.Backend, e.SessionID = cmp.Or(c.Backend, e.Backend), cmp.Or(c.SessionID, e.SessionID)
	if res := c.Produced; res != nil {
		e.Inputs, e.Result, e.Program = res.Inputs, res.Agent, res.Program
	}
	_, err = n.hook.file(e)
	g.dataFolder().filed(c.Hook, err)
	return nil
}

func carryOut(ctx context.Context, a *App, d dispatch.Due, submit func(Changes) error) error {
	r, ok := d.Run.(*automationRun)
	if !ok {
		return fmt.Errorf("%s runs only when the daemon lets it through", d.Hook())
	}
	rc := r.context(submit)
	rc.note = func(backend, sessionID string) error {
		return submit(Changes{Mutations: []Mutation{&runChanged{Backend: backend, SessionID: sessionID}}})
	}
	evs, err := r.x.trigger.events(rc.occ)
	if err != nil {
		return err
	}
	rc.events = evs
	res, err := r.x.action.run(ctx, a, rc)
	if res != nil {
		err = errors.Join(err, submit(Changes{Mutations: []Mutation{&runChanged{Produced: res}}}))
	}
	return err
}

func forOccurrence(run runstatus.Run, o occurrence.Actual) runstatus.Run {
	run.Hook, run.Origin, run.OccurrenceID, run.Occurrence = o.Hook(), o.Stored(), o.ID(), o.Key()
	if at := o.At(); !at.IsZero() {
		run.For = &at
	}
	return run
}

func recordRun(a *App, occ occurrence.Actual, run runstatus.Run) {
	if _, err := a.graph.automationNamed(occ.Hook()); err == nil {
		fileRun(a, history.Entry{Run: forOccurrence(run, occ), Events: occ.Observed()})
	}
}

func (a *App) Archive(e history.Entry) { fileRun(a, e) }

func fileRun(a *App, e history.Entry) {
	ended := &ranEnded{Entry: e}
	if r := e.Result; r != nil {
		ended.Entry.Unpriced = r.Unpriced()
		if r.CostUSD > 0 {
			ended.Spend = &spend{Run: usage.Run{StartedAt: e.StartedAt, CostUSD: r.CostUSD}, Backend: cmp.Or(r.Backend, e.Backend)}
		}
	}
	if err := a.graph.loop.apply(ended); err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not record run status:", err)
	}
}

func runOutcome(started, finished time.Time, runErr error) runstatus.Run {
	run := taskOutcome(started, finished, runErr)
	var unmet unmetError
	switch {
	case errors.As(runErr, &unmet):
		run.Outcome = unmet.outcome
	case errors.Is(runErr, mcp.ErrNeedsReauth):
		run.Outcome = runstatus.OutcomeNeedsReauth
	}
	return run
}

func writeStatus(a *App, name string, run runstatus.Run) string {
	c := &ranRun{Name: name, Entry: history.Entry{Run: run}}
	if err := a.graph.loop.apply(c); err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not record run status:", err)
	}
	return c.Entry.ID
}

func (g *graph) overBudget(ctx context.Context, occ occurrence.Actual, log io.Writer) string {
	if ms, err := readUsage(ctx, g.app, dispatch.Due{Occurrence: occurrence.At(checkingUsage, occurrence.OnEvent, time.Now())}); err == nil {
		_ = g.loop.apply(ms...)
	}
	r := g.backend().usage.Load()
	if r == nil || !r.Value.Over {
		return ""
	}
	if occ.Origin() == occurrence.OnEvent {
		return r.Value.Reason
	}
	if log != nil {
		fmt.Fprintf(log, "warning: %s; running anyway, as you started it\n", r.Value.Reason)
	}
	return ""
}

type ranEnded struct {
	Entry history.Entry
	Spend *spend
}

func (c *ranEnded) apply(g *graph) error {
	var spent error
	if c.Spend != nil {
		_, spent = g.backend().spends().Append(*c.Spend)
	}
	n, err := g.automationNamed(c.Entry.Hook)
	if err != nil {
		return err
	}
	c.Entry, err = n.hook.file(c.Entry)
	g.dataFolder().filed(c.Entry.Hook, errors.Join(err, spent, n.gapRan(c.Entry.Run)))
	return nil
}

type ranRun struct {
	Name  string
	Entry history.Entry
}

func (c *ranRun) apply(g *graph) error {
	h, err := g.hookNamed(c.Name)
	if err != nil {
		return err
	}
	c.Entry, err = h.file(c.Entry)
	g.dataFolder().filed(c.Name, err)
	return nil
}

func (a *App) Ran(name string, run runstatus.Run) error {
	return a.change(&ranRun{Name: name, Entry: history.Entry{Run: run}})
}
