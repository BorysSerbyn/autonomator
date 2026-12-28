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

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/words"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

func runNow(a *App, d automations.Definition, ev *occurrence.Observed, now time.Time) (occurrence.Actual, error) {
	if ev != nil {
		return sampled(a, d, *ev)
	}
	occ := occurrence.At(d.Name(), occurrence.Manual, now)
	_, err := eventsOf(d, occ)
	return occ, err
}

const notStartedReason = "not run: the daemon stopped, or the run was cancelled, before its turn"

type automationRun struct {
	g        *graph
	n        *automation
	def      *automationDefinition
	occ      occurrence.Actual
	ask      *runAsk
	dryRun   bool
	extra    string
	log      io.Writer
	queuedAt *time.Time
	admitted bool
	started  time.Time
	mu       sync.Mutex
	entry    history.Entry
	res      *RunResult
}

func (n *automation) carriesOut(ctx context.Context, j dispatch.Job) error {
	r := &automationRun{g: n.g, n: n, def: n.runnable(), occ: j.Why, ask: askedBy(j), log: logWriter{n.name}, queuedAt: j.QueuedAt}
	if r.occ.CatchesUp() {
		def, gap, still := n.toCatchUpOn(ctx, j)
		if !still {
			return ctx.Err()
		}
		occ, err := recall(n.g.app, def.Definition, gap)
		if err != nil {
			logf("%s: %s failed: %v", n.name, gap.Occurrence, err)
			now := time.Now()
			run := taskOutcome(now, now, err)
			run.Hook, run.Origin, run.Occurrence, run.For = n.name, occurrence.CatchUp, gap.Occurrence, &gap.At
			fileRun(n.g.app, history.Entry{Run: run})
			return nil
		}
		r.def, r.occ = def, occ
	}
	if cameByItself(j) {
		r.admitted, r.entry = true, n.automator.open(runstatus.Run{OccurrenceID: r.occ.ID(), QueuedAt: j.QueuedAt})
	}
	switch {
	case r.def == nil && r.admitted:
		err := n.notRunnable()
		recordRun(n.g.app, r.occ, runOutcome(r.entry.StartedAt, time.Now(), err))
		return err
	case r.def == nil:
		return notRun(n.g.app, j, n.notRunnable())
	}
	if ask := r.ask; ask != nil {
		r.dryRun, r.extra, r.log = ask.dryRun, ask.extra, ask.log
		var cancel context.CancelCauseFunc
		ctx, cancel = context.WithCancelCause(ctx)
		defer cancel(nil)
		defer context.AfterFunc(ask.ctx, func() { cancel(context.Cause(ask.ctx)) })()
	}
	name := n.name
	logf("%s: running %s", name, r.occ.ForText())
	err := r.run(ctx)
	switch {
	case errors.Is(err, ErrStopped):
		logf("%s: stopped", name)
	case errors.Is(err, errNextStart):
		logf("%s: %v", name, err)
	case err != nil:
		logf("%s: failed: %v", name, err)
	default:
		logf("%s: done [%s]", name, r.res.Line)
	}
	r.ask.answer(r.res, err)
	return err
}

func (n *automation) notRunnable() error {
	if !hasFile(n) {
		return fmt.Errorf("%s is no longer installed", n.name)
	}
	if p := n.wrongIn(n.definition.Load()); p != nil {
		return &said.Error{Text: p.What}
	}
	return fmt.Errorf("%s changed as its turn came: run it again", n.name)
}

func (r *automationRun) run(ctx context.Context) error {
	occ := r.occ
	release, instead := r.turn(ctx, time.Now())
	switch {
	case r.waitsForNextStart(ctx):
		release()
		return errNextStart
	case instead != nil:
		return instead()
	}
	defer release()
	r.started = time.Now()
	started := r.started
	if _, stale := occ.Stale(started, r.def.Config.Staleness); stale && r.admitted {
		reason := fmt.Sprintf("got its turn at %s, past its staleness (other runs took longer); not run", started.Format("15:04"))
		r.finish(runstatus.Run{StartedAt: started, FinishedAt: &started, Outcome: runstatus.OutcomeMissed, Reason: reason})
		return errors.New("missed: " + reason)
	}
	if !r.dryRun && r.def.Config.UsesModel {
		if skip := r.g.overBudget(occ, r.log); skip != "" {
			r.finish(runstatus.Run{StartedAt: started, FinishedAt: &started, Outcome: runstatus.OutcomeSkipped, Reason: skip})
			return errors.New("skipped: " + skip)
		}
	}
	defer sysenv.KeepAwake()()
	deadline := started.Add(r.def.Config.Timeout)
	if err := r.record(runstatus.Run{StartedAt: started, Outcome: runstatus.OutcomeRunning, Deadline: &deadline}); err != nil {
		return r.refused(err)
	}
	runCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	err := carryOut(runCtx, r.g.app, r.context())
	if err != nil && ctx.Err() == nil && errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		err = fmt.Errorf("timed out after %s (%s): %w", settings.DurationText(r.def.Config.Timeout), r.def.Key("timeout"), err)
	}
	return r.ended(ctx, started, err)
}

func (r *automationRun) turn(ctx context.Context, called time.Time) (release func(), instead func() error) {
	none := func() {}
	refused := func(err error) (func(), func() error) { return none, func() error { return r.refused(err) } }
	for {
		if err := r.g.disp.OnceBuilt(ctx); err != nil {
			return none, func() error { return r.noTurn(ctx, called, err) }
		}
		if r.def = r.n.runnable(); r.def == nil {
			return refused(r.n.notRunnable())
		}
		if err := r.n.mayRun(r.def, r.dryRun); err != nil {
			return refused(err)
		}
		r.entry.Folder, r.entry.Extra = r.def.Config.WorkFolder, r.extra
		needed := actionDependencies(r.def.Definition)
		r.checksWhatStops(ctx, needed)
		if err := needsAre(r.n, needed, isChecked); err != nil {
			return refused(err)
		}
		if p := r.n.folderProblem(); p != nil {
			return refused(p.Err())
		}
		c, err := claimFor(needsOf(edgesTo(r.n, needed)), r.n, !r.dryRun)
		if err != nil {
			return none, func() error { return r.ended(ctx, called, err) }
		}
		release, err = r.g.takeTurn(ctx, c, func(reason string) {
			if r.queuedAt == nil {
				r.queuedAt = &called
			}
			_ = r.record(runstatus.Run{StartedAt: *r.queuedAt, Outcome: runstatus.OutcomeQueued, Reason: reason})
		})
		if err != nil {
			return none, func() error { return r.noTurn(ctx, called, err) }
		}
		if evaluating.Same(r.n.runnable(), r.def) {
			return release, nil
		}
		release()
	}
}

func (r *automationRun) checksWhatStops(ctx context.Context, needed Dependencies) {
	var checks, takers []Hook
	if r.n.folderUnchecked() || r.n.folderProblem() != nil {
		checks = append(checks, r.n.checker)
	}
	for _, n := range needsOf(edgesTo(r.n, needed)) {
		of, tended := n.to.(thing)
		stops := blocking(n.to) != nil
		if !tended || !stops && isChecked(n.to) {
			continue
		}
		if h := of.check(); h != nil {
			checks = append(checks, h)
		}
		if h := of.tendedBy().taker; stops && h != nil {
			takers = append(takers, h)
		}
	}
	if len(checks) > 0 {
		_ = errors.Join(r.g.run(ctx, checks...), r.g.run(ctx, takers...))
	}
}

func daemonStops(ctx context.Context) bool {
	return ctx.Err() != nil && !errors.Is(context.Cause(ctx), ErrStopped)
}

func (r *automationRun) waitsForNextStart(ctx context.Context) bool {
	return daemonStops(ctx) && !r.dryRun && (r.admitted || r.occ.CatchesUp())
}

var errNextStart = errors.New("not run: the daemon stopped before its turn, and it runs at the next start")

func (r *automationRun) noTurn(ctx context.Context, called time.Time, err error) error {
	if !daemonStops(ctx) {
		return r.ended(ctx, called, err)
	}
	now := time.Now()
	r.finish(runstatus.Run{StartedAt: called, FinishedAt: &now, Outcome: runstatus.OutcomeMissed, Reason: notStartedReason})
	return errors.New("missed: " + notStartedReason)
}

func (r *automationRun) refused(err error) error {
	if r.entry.ID != "" || r.occ.CatchesUp() {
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
	e.Run, e.Events = forOccurrence(run, r.occ), r.occ.Observed()
	return e
}

func (r *automationRun) record(run runstatus.Run) error {
	defer r.ask.begin()
	if r.dryRun {
		return nil
	}
	c := &ranRun{Name: r.n.name, Entry: r.live(run)}
	if run.Outcome == runstatus.OutcomeRunning {
		c.with = r.def
	}
	err := r.g.writer.apply(c)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.entry.ID = cmp.Or(c.Entry.ID, r.entry.ID)
	return err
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
	var reauth *mcp.NeedsReauthError
	if errors.As(err, &reauth) {
		run.StoppedBy = r.g.refusedBy(ctx, reauth.Server)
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

func (r *automationRun) context() runContext {
	id := history.RunID(r.n.name, r.started) + "-dry-run"
	if !r.dryRun {
		id = r.entry.ID
	}
	return runContext{occ: r.occ, started: r.started, dryRun: r.dryRun, extra: r.extra, log: r.log, def: r.def, id: id, tell: r.tell,
		note: func(backend, sessionID string) error {
			return r.change(&runChanged{Backend: backend, SessionID: sessionID})
		},
		produced: func(res *RunResult) error { return r.change(&runChanged{Produced: res}) }}
}

func (r *automationRun) tell(n Notification) error {
	r.mu.Lock()
	n.Hook, n.Section, n.Run = r.n.name, r.def.Section(), cmp.Or(n.Run, r.entry.ID)
	r.mu.Unlock()
	if r.dryRun {
		return nil
	}
	return r.g.writer.apply(n)
}

func (r *automationRun) change(c *runChanged) error {
	r.mu.Lock()
	c.Hook, c.ID = r.n.name, r.entry.ID
	r.entry.Backend, r.entry.SessionID = cmp.Or(c.Backend, r.entry.Backend), cmp.Or(c.SessionID, r.entry.SessionID)
	if res := c.Produced; res != nil {
		r.res = res
		r.entry.Inputs, r.entry.Result, r.entry.Program = res.Inputs, res.Agent, res.Program
	}
	r.mu.Unlock()
	if r.dryRun {
		return nil
	}
	return r.g.writer.apply(c)
}

type runChanged struct {
	Hook, ID           string
	Backend, SessionID string
	Produced           *RunResult
}

func (c *runChanged) apply(g *graph) error {
	n := g.automation(c.Hook)
	if n == nil {
		return errForgotten(c.Hook)
	}
	_, stamp, _ := strings.Cut(c.ID, "/")
	e, err := n.automator.runs.Get(stamp)
	if errors.Is(err, archive.ErrNone) {
		return nil
	}
	if err != nil {
		n.filed(err)
		return nil
	}
	e.Backend, e.SessionID = cmp.Or(c.Backend, e.Backend), cmp.Or(c.SessionID, e.SessionID)
	if res := c.Produced; res != nil {
		e.Inputs, e.Result, e.Program = res.Inputs, res.Agent, res.Program
	}
	_, err = n.automator.file(e)
	n.filed(err)
	return nil
}

func forOccurrence(run runstatus.Run, o occurrence.Actual) runstatus.Run {
	run.Hook, run.Origin, run.OccurrenceID, run.Occurrence = o.Hook(), o.Stored(), o.ID(), o.Key()
	if at := o.At(); !at.IsZero() {
		run.For = &at
	}
	return run
}

func notRun(a *App, j dispatch.Job, why error) error {
	ask := askedBy(j)
	ask.answer(nil, why)
	switch {
	case a.graph.automation(j.Hook()) == nil:
	case j.QueuedAt != nil && ask.shows(j.Why):
		recordTurn(a, j, stoppedWaiting(j.QueuedAt, why.Error()))
	case j.Kept != "":
		a.graph.passesOver(j)
	}
	return why
}

func recordRun(a *App, occ occurrence.Actual, run runstatus.Run) {
	recordTurn(a, dispatch.Job{Why: occ}, run)
}

func recordTurn(a *App, j dispatch.Job, run runstatus.Run) {
	if a.graph.automation(j.Hook()) != nil {
		files(a, &ranEnded{Entry: entryFor(j.Why, run), Of: j})
	}
}

func entryFor(occ occurrence.Actual, run runstatus.Run) history.Entry {
	return history.Entry{Run: forOccurrence(run, occ), Events: occ.Observed()}
}

func fileRun(a *App, e history.Entry) {
	ended := &ranEnded{Entry: e}
	if r := e.Result; r != nil {
		ended.Entry.Unpriced = r.Unpriced()
	}
	ended.Spend = spentOn(e)
	files(a, ended)
}

func files(a *App, ended *ranEnded) {
	if err := a.graph.writer.apply(ended); err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not record run status:", err)
	}
}

func runOutcome(started, finished time.Time, runErr error) runstatus.Run {
	run := taskOutcome(started, finished, runErr)
	var unmet unmetError
	switch {
	case errors.As(runErr, &unmet):
		run.Outcome, run.StoppedBy = cmp.Or(verdictNow(unmet.stoppedBy).Outcome, runstatus.OutcomeFailed), unmet.stoppedBy.Key()
	case errors.Is(runErr, mcp.ErrNeedsReauth):
		run.Outcome = runstatus.OutcomeNeedsReauth
	}
	return run
}

func (g *graph) overBudget(occ occurrence.Actual, log io.Writer) string {
	over := g.backend().overBudget()
	if over == "" {
		return ""
	}
	if occ.Origin() == occurrence.OnEvent {
		return over
	}
	if log != nil {
		fmt.Fprintf(log, "warning: %s; running anyway, as you started it\n", over)
	}
	return ""
}

type ranEnded struct {
	Entry history.Entry
	Of    dispatch.Job
	Spend *spend
}

func (c *ranEnded) apply(g *graph) error {
	if c.Spend != nil {
		g.backend().spend(*c.Spend)
	}
	n := g.automation(c.Entry.Hook)
	if n == nil {
		return errForgotten(c.Entry.Hook)
	}
	if c.Of.Kept != "" {
		c.Entry = entryFor(n.waitsFor(c.Of), c.Entry.Run)
	}
	filed, err := n.file(c.Entry)
	c.Entry = filed
	n.finished(c.Entry.ID)
	n.filed(err)
	return n.caughtUp()
}

func errForgotten(name string) error { return fmt.Errorf("%s was deleted while it ran", name) }

type ranRun struct {
	Name  string
	Entry history.Entry
	with  *automationDefinition
}

func (c *ranRun) apply(g *graph) error {
	n := g.automation(c.Name)
	if n == nil || c.with != nil && !g.theApp().shouldExist(n) {
		return fmt.Errorf("nothing named %q is installed", c.Name)
	}
	filed, err := n.file(c.Entry)
	c.Entry = filed
	n.filed(err)
	if c.with != nil && err != nil && c.Entry.Origin == occurrence.OnEvent {
		return fmt.Errorf("not run, as it can't be put on record that it began: %w", err)
	}
	if c.with != nil {
		n.started(c.Entry.ID, c.with)
	}
	return nil
}
