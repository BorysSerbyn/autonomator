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
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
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

func (n *automation) mayRun(def *automationDefinition, dryRun bool) error {
	if p := unusable(n.g.app, def.Definition); p != nil {
		return p.Err()
	}
	if def.BadSetting != nil || (dryRun && !def.Config.DryRunsNeedTrust) {
		return nil
	}
	why, err := n.reviewOf(def).untrusted()
	switch {
	case err != nil:
		return err
	case why.IsZero():
		return nil
	case dryRun:
		return said.Errorf("%s isn't trusted to run, even as a dry run: %s", n.name, why)
	}
	return said.Errorf("%s isn't trusted to run for real: %s (a dry run needs no trust)", n.name, why)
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
	started  time.Time
	mu       sync.Mutex
	entry    history.Entry
	res      *RunResult
}

func (r *automationRun) cameByItself() bool { return r.ask == nil && !r.occ.CatchesUp() }

func (n *automation) carriesOut(ctx context.Context, j dispatch.Job) error {
	r := &automationRun{g: n.g, n: n, def: n.runnable(), occ: whatFor(j), ask: askedBy(j), log: logWriter{n.name}, queuedAt: j.QueuedAt}
	if r.occ.CatchesUp() {
		var still bool
		if r.def, r.occ, still = n.toCatchUpOn(ctx, j); !still {
			return ctx.Err()
		}
	}
	if r.cameByItself() && !n.assess().mayComeDue() {
		logf("%s: not run %s: it's no longer given to the clock or a stream", n.name, r.occ.ForText())
		n.passesOver(r.occ)
		_ = notRun(n.g.app, j, fmt.Errorf("%s was no longer due to run once its turn came", n.name))
		return nil
	}
	if r.def == nil {
		return notRun(n.g.app, j, n.notRunnable())
	}
	if ask := r.ask; ask != nil {
		r.dryRun, r.extra, r.log = ask.dryRun, ask.extra, ask.log
		var cancel context.CancelCauseFunc
		ctx, cancel = context.WithCancelCause(ctx)
		defer cancel(nil)
		defer context.AfterFunc(ask.ctx, func() { cancel(context.Cause(ask.ctx)) })()
	}
	if r.cameByItself() {
		var admitted bool
		if r.occ, r.entry, admitted = n.admit(ctx, r.def, j); !admitted {
			return nil
		}
	}
	name := n.name
	logf("%s: running %s", name, r.occ.ForText())
	err := r.run(ctx)
	switch {
	case errors.Is(err, ErrStopped):
		logf("%s: stopped", name)
	case err != nil:
		logf("%s: failed: %v", name, err)
	default:
		logf("%s: done [%s]", name, r.res.Line)
	}
	r.ask.answer(r.res, err)
	return err
}

func (n *automation) notRunnable() error {
	if p := n.wrongIn(n.definition.Load()); p != nil {
		return &said.Error{Text: p.What}
	}
	return fmt.Errorf("%s changed as its turn came: run it again", n.name)
}

func (r *automationRun) run(ctx context.Context) error {
	called, occ := time.Now(), r.occ
	var release func()
	for {
		if err := r.n.mayRun(r.def, r.dryRun); err != nil {
			return r.refused(err)
		}
		r.entry.Folder, r.entry.Extra = r.def.Config.WorkFolder, r.extra
		needed := actionDependencies(r.def.Definition)
		r.checksWhatStops(ctx, needed)
		if err := r.g.needsAre(needed, statustree.Checked); err != nil {
			return r.refused(err)
		}
		if p := r.n.folderProblem(); p != nil {
			return r.refused(p.Err())
		}
		c, err := claimFor(needsOf(r.g.lookup(needed)), r.n.name, !r.dryRun)
		if err != nil {
			return r.ended(ctx, called, err)
		}
		release, err = r.g.takeTurn(ctx, c, func(reason string) {
			if r.queuedAt == nil {
				r.queuedAt = &called
			}
			r.record(runstatus.Run{StartedAt: *r.queuedAt, Outcome: runstatus.OutcomeQueued, Reason: reason})
		})
		if err != nil {
			return r.noTurn(ctx, called, err)
		}
		now := r.n.runnable()
		if same(now, r.def) {
			break
		}
		release()
		if now == nil {
			return r.refused(r.n.notRunnable())
		}
		r.def = now
	}
	defer release()
	r.started = time.Now()
	started := r.started
	if _, stale := occ.Stale(started, r.def.Config.Staleness); stale && r.cameByItself() {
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
	r.record(runstatus.Run{StartedAt: started, Outcome: runstatus.OutcomeRunning, Deadline: &deadline})
	runCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	err := carryOut(runCtx, r.g.app, r.context())
	if err != nil && ctx.Err() == nil && errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		err = fmt.Errorf("timed out after %s (%s): %w", settings.DurationText(r.def.Config.Timeout), r.def.Key("timeout"), err)
	}
	return r.ended(ctx, started, err)
}

func (r *automationRun) checksWhatStops(ctx context.Context, needed Dependencies) {
	var checks, takers []Hook
	if r.n.folderUnchecked() || r.n.folderProblem() != nil {
		checks = append(checks, r.n.checker)
	}
	for _, n := range needsOf(r.g.lookup(needed)) {
		of, tended := n.to.(thing)
		stops := blocking(n.to) != nil
		if !tended || !stops && statustree.Checked(n.to) {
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

func (r *automationRun) noTurn(ctx context.Context, called time.Time, err error) error {
	if ctx.Err() == nil || errors.Is(context.Cause(ctx), ErrStopped) {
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

func (r *automationRun) record(run runstatus.Run) {
	defer r.ask.begin()
	if r.dryRun {
		return
	}
	c := &ranRun{Name: r.n.name, Entry: r.live(run)}
	if run.Outcome == runstatus.OutcomeRunning {
		c.with = r.def
	}
	if err := r.g.writer.apply(c); err != nil {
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

func (c *runChanged) apply(g *graph) (effect, error) {
	n := g.automation(c.Hook)
	if n == nil {
		return effect{}, errForgotten(c.Hook)
	}
	_, stamp, _ := strings.Cut(c.ID, "/")
	e, err := n.automator.runs.Get(stamp)
	if errors.Is(err, archive.ErrNone) {
		return effect{}, nil
	}
	if err != nil {
		return n.filed(err), nil
	}
	e.Backend, e.SessionID = cmp.Or(c.Backend, e.Backend), cmp.Or(c.SessionID, e.SessionID)
	if res := c.Produced; res != nil {
		e.Inputs, e.Result, e.Program = res.Inputs, res.Agent, res.Program
	}
	_, err = n.automator.file(e)
	return n.filed(err), nil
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
	if occ := whatFor(j); j.QueuedAt != nil && ask.shows(occ) {
		recordRun(a, occ, stoppedWaiting(j.QueuedAt, why.Error()))
	}
	return why
}

func recordRun(a *App, occ occurrence.Actual, run runstatus.Run) {
	if a.graph.automation(occ.Hook()) != nil {
		fileRun(a, entryFor(occ, run))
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
	if err := a.graph.writer.apply(ended); err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not record run status:", err)
	}
}

func runOutcome(started, finished time.Time, runErr error) runstatus.Run {
	run := taskOutcome(started, finished, runErr)
	var unmet unmetError
	switch {
	case errors.As(runErr, &unmet):
		run.Outcome, run.StoppedBy = cmp.Or(unmet.stoppedBy.outcome(), runstatus.OutcomeFailed), unmet.stoppedBy.Key()
	case errors.Is(runErr, mcp.ErrNeedsReauth):
		run.Outcome = runstatus.OutcomeNeedsReauth
	}
	return run
}

func writeStatus(a *App, name string, e history.Entry) {
	c := &ranRun{Name: name, Entry: e}
	if err := a.graph.writer.apply(c); err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not record run status:", err)
	}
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
	Spend *spend
}

func (c *ranEnded) apply(g *graph) (effect, error) {
	did := changed()
	if c.Spend != nil {
		did = g.backend().spend(*c.Spend)
	}
	n := g.automation(c.Entry.Hook)
	if n == nil {
		return did, errForgotten(c.Entry.Hook)
	}
	filed, noted, err := n.file(c.Entry)
	c.Entry = filed
	did = did.and(noted)
	n.finished(c.Entry.ID)
	if !hasFile(n) {
		did = did.and(changed(n))
	}
	did = did.and(n.filed(errors.Join(err, n.gapRan(c.Entry.Run))))
	ended, err := n.caughtUp()
	return did.and(ended), err
}

func errForgotten(name string) error { return fmt.Errorf("%s was deleted while it ran", name) }

type ranRun struct {
	Name  string
	Entry history.Entry
	with  *automationDefinition
}

func (c *ranRun) apply(g *graph) (effect, error) {
	n := g.automation(c.Name)
	if n == nil {
		return effect{}, fmt.Errorf("nothing named %q is installed", c.Name)
	}
	filed, did, err := n.file(c.Entry)
	c.Entry = filed
	did = did.and(n.filed(err))
	if c.with != nil {
		n.started(c.Entry.ID, c.with)
		return did.and(changed(n)), nil
	}
	return did, nil
}
