package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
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

const notStartedReason = "not run: the daemon stopped, or the run was cancelled, before its turn"

type automationRun struct {
	g        *graph
	n        *automation
	ask      *runAsk
	occ      occurrence.Actual
	missed   bool
	gap      *gapToRun
	lost     occurrence.Actual
	dryRun   bool
	extra    string
	log      io.Writer
	called   time.Time
	queuedAt *time.Time
	prepared bool
	def      *automationDefinition
	needs    Dependencies
	on       attachment
	started  time.Time
	entry    history.Entry
	unfiled  *history.Entry
	res      *RunResult
	line     looper.Value[history.Entry]
}

func (n *automation) runFor(why occurrence.Actual, ask *runAsk) *automationRun {
	r := &automationRun{g: n.g, n: n, ask: ask, occ: why, log: logWriter{n.name}}
	_, r.entry.StandsAlone = n.standsAlone()
	if ask != nil {
		ask.taken = true
		r.dryRun, r.extra, r.log = ask.dryRun, ask.extra, ask.log
	}
	return r
}

func (n *automation) runForMissed(why occurrence.Actual) *automationRun {
	r := n.runFor(why, nil)
	r.missed = true
	return r
}

func (r *automationRun) byHand() bool { return r.occ.Origin() == occurrence.Manual }

func (r *automationRun) Does(ctx context.Context, starts looper.Starts) looper.Left {
	ctx = r.g.OnItsOwn(ctx)
	if ask := r.ask; ask != nil {
		var cancel context.CancelCauseFunc
		ctx, cancel = context.WithCancelCause(ctx)
		defer cancel(nil)
		defer context.AfterFunc(ask.ctx, func() { cancel(context.Cause(ask.ctx)) })()
	}
	err := r.run(ctx, starts)
	switch {
	case errors.Is(err, errNotDue):
	case errors.Is(err, ErrStopped):
		logf("%s: stopped", r.n.name)
	case err != nil && r.started.IsZero():
		logf("%s: didn't start: %v", r.n.name, err)
	case err != nil:
		logf("%s: failed: %v", r.n.name, err)
	default:
		logf("%s: done [%s]", r.n.name, r.res.Line)
	}
	if r.ask.answer(r.res, err); r.unfiled != nil {
		return looper.Left{ToDo: r.filesItsEnd}
	}
	return looper.Left{StillWaits: r.stillWaits()}
}

func (r *automationRun) run(ctx context.Context, starts looper.Starts) error {
	r.called = time.Now()
	release, err := r.begins(ctx, starts)
	if err != nil {
		return r.neverBegan(ctx, err)
	}
	defer release()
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
	return r.ended(ctx, r.started, err)
}

func (r *automationRun) begins(ctx context.Context, starts looper.Starts) (release func(), err error) {
	if r.n.isGone() {
		return nil, cantRunAnyMore{errNotInstalled(r.n.name)}
	}
	if goesOn := r.ask.onceLooked(ctx, r.waits) && (r.byHand() || untilFullyAwake(ctx, r.n.name, r.waits) && r.g.app.untilSettled(ctx, r.n.name, r.waits)); !goesOn {
		return nil, context.Cause(ctx)
	}
	for {
		release, err = r.prepares(ctx)
		if err == nil {
			err = starts(func(w looper.Write) error { return r.startsNow(ctx, w) })
		}
		if err == nil {
			return release, nil
		}
		if release != nil {
			release()
		}
		if !errors.Is(err, errPrepareAnew) {
			return nil, err
		}
	}
}

var errPrepareAnew = errors.New("what it was prepared for changed")

func (r *automationRun) prepares(ctx context.Context) (release func(), err error) {
	r.prepared = false
	if err := r.g.OnceBuilt(ctx); err != nil {
		return nil, err
	}
	n := r.n
	switch {
	case r.gap != nil:
		gap, is := n.stillToRun(*r.gap)
		if !is {
			return nil, nil
		}
		if r.occ, r.lost, err = n.recall(gap); err != nil {
			return nil, notRecalled{err}
		}
	case r.isDue():
		goes, _ := r.whatGoes(time.Now())
		if goes.Empty() {
			return nil, nil
		}
		r.occ = goes
	}
	if r.def, err = r.mayRunAs(); err != nil {
		return nil, err
	}
	if n.history().cantBeSaved() {
		if err := n.canBeRecorded(); err != nil {
			return nil, err
		}
	}
	if err := r.canStart(ctx); err != nil {
		return nil, err
	}
	r.entry.Folder, r.entry.Extra, r.needs = r.def.Config.WorkFolder, r.extra, n.actionNeeds(r.def)
	needs := claimFor(needsOf(edgesTo(n, r.needs)), n, !r.dryRun)
	if len(needs.apps()) > 0 {
		r.waits()
	}
	if release, err = r.g.takeTurn(ctx, needs, r.waitsFor); err != nil {
		return nil, appsNotAsNeeded{err}
	}
	if r.def.Prompt != nil {
		r.on, err = n.runsOn()
	}
	r.prepared = err == nil
	return release, err
}

func (n *automation) canBeRecorded() error {
	if err := n.g.apply(&changeOf[*runHistory]{n.history(), func(w looper.Write, n *runHistory) error { return n.triesToSave(w) }}); err != nil {
		return notRecorded{err}
	}
	return nil
}

func (r *automationRun) mayRunAs() (def *automationDefinition, err error) {
	if def = r.n.runnable(); def == nil {
		return nil, cantRunAnyMore{r.n.notRunnable()}
	}
	return def, r.n.mayRun(def, r.dryRun)
}

func (r *automationRun) isPrepared() bool {
	def, err := r.mayRunAs()
	return r.prepared && err == nil && evaluating.Same(r.def, def) && slices.Equal(r.n.actionNeeds(def), r.needs) && len(r.n.assess().keepsItFromRunning()) == 0
}

func (r *automationRun) goesWith() *automationDefinition { return r.def }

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

func (r *automationRun) startsNow(ctx context.Context, w looper.Write) error {
	n := r.n
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	switch {
	case r.gap != nil:
		if _, is := n.stillToRun(*r.gap); !is || n.runnable() == nil {
			r.shownNoMore(w)
			return errNotDue
		}
	case r.isDue():
		if err := r.takesWhatsDue(w, time.Now()); err != nil {
			return err
		}
	}
	switch {
	case !r.isPrepared():
		return errPrepareAnew
	case !r.g.ShouldExist(n):
		return cantRunAnyMore{errNotInstalled(n.name)}
	}
	if err := r.saysWhatWasLost(w); err != nil {
		return err
	}
	if r.started = time.Now(); r.dryRun {
		r.shownNoMore(w)
	} else {
		line, err := r.files(w, r.live(r.running()))
		if err != nil {
			r.started = time.Time{}
			return notRecorded{err}
		}
		r.nowShows(w, &line)
	}
	r.ask.begin()
	return nil
}

func (r *automationRun) saysWhatWasLost(w looper.Write) error {
	if r.lost.Empty() {
		return nil
	}
	is := notRun(r.lost, droppedRun(nil, fmt.Sprintf("not run: %d events of its batch weren't kept", r.lost.Len())))
	is.line.AskedAt = &r.gap.asked
	if err := r.n.history().turnsAway(w, is); err != nil {
		return notRecorded{err}
	}
	r.lost = occurrence.Actual{}
	return nil
}

func (r *automationRun) files(w looper.Write, e history.Entry) (line history.Entry, err error) {
	line, err = r.n.history().files(w, e)
	r.entry.ID = line.ID
	return line, err
}

func (r *automationRun) whatGoes(now time.Time) (goes occurrence.Actual, lines []*turnedAway) {
	n, def := r.n, r.n.whileOn()
	due := n.stillOwed(r.occ)
	if due.Empty() || def == nil {
		return goes, nil
	}
	due, unread := n.whatItsLinesLeave(n.withItsBatch(due))
	if due.Empty() {
		return goes, nil
	}
	fresh, old := due.Split(now, def.Config.Staleness)
	if fresh.Empty() {
		fresh, old = due, fresh
	}
	takes, tooMany := fresh.Latest(occurrence.MaxBatch)
	instead, waits := r.whyNot(def, takes, unread)
	if waits {
		return goes, nil
	}
	lines = n.passesOver(n.timesUpTo(due))
	if !old.Empty() {
		lines = append(lines, notRun(old, droppedRun(nil, "not run: it went stale waiting for its turn")))
	}
	if !tooMany.Empty() {
		lines = append(lines, notRun(tooMany, oneTooMany(occurrence.MaxBatch, "events")))
	}
	if instead != nil {
		return goes, append(lines, instead)
	}
	return takes, lines
}

func (r *automationRun) takesWhatsDue(w looper.Write, now time.Time) error {
	goes, lines := r.whatGoes(now)
	if err := r.n.turnsAwayAndPauses(w, lines...); err != nil {
		return notRecorded{err}
	}
	if goes.Empty() {
		r.shownNoMore(w)
		return errNotDue
	}
	r.occ = goes
	return nil
}

func (n *automation) isOneTooMany(w looper.Write, what occurrence.Actual) error {
	def := n.runnable()
	if def == nil || n.stillOwed(what).Empty() {
		return nil
	}
	is := notRun(what, oneTooMany(MostWait, "runs")).counts()
	if attempts := n.history().attempts(time.Now()) + 1; isFarPast(def.Config.Rate, attempts) && n.enabled() {
		is.paused = &pause{PastRate: new(dueTooOften(def.Config.Rate, attempts, ""))}
	}
	return n.turnsAwayAndPauses(w, is)
}

func (n *automation) isDropped(w looper.Write, what occurrence.Actual, why error) error {
	if what = n.stillOwed(what); what.Empty() {
		return nil
	}
	run := stoppedWaiting(nil, why.Error())
	if errors.Is(why, errTooManyHeldUp) {
		run = droppedRun(nil, why.Error())
	}
	return n.turnsAwayAndPauses(w, notRun(what, run))
}

var (
	errFull          = fmt.Errorf("not run: %d runs of it are waiting already", MostWait)
	errGaveWay       = errors.New("a newer run of it goes in its place")
	errTooManyHeldUp = fmt.Errorf("not run: %d events of it were waiting already", mostHeldUp)
)

func inItsWords(dropped error) error {
	switch {
	case errors.Is(dropped, looper.ErrFull):
		return errFull
	case errors.Is(dropped, looper.ErrGaveWay):
		return errGaveWay
	case errors.Is(dropped, looper.ErrTooManyHeldUp):
		return errTooManyHeldUp
	}
	return dropped
}

func daemonStops(ctx context.Context) bool {
	return ctx.Err() != nil && !errors.Is(context.Cause(ctx), ErrStopped)
}

var (
	errStopsFirst = errors.New("not run: the daemon stopped before its turn")
	errNotDue     = errors.New("nothing it has to run may run now")
)

type (
	appsNotAsNeeded struct{ error }
	cantRunAnyMore  struct{ error }
	notRecalled     struct{ error }
	notRecorded     struct{ error }
)

func (is notRecorded) Error() string {
	return "its run history can't be saved: " + innermost(is.error)
}

func (r *automationRun) neverBegan(ctx context.Context, err error) error {
	var apps appsNotAsNeeded
	var gone cantRunAnyMore
	var forgotten notRecalled
	var unsaved notRecorded
	switch {
	case errors.Is(err, errNotDue), r.n.isGone():
		return err
	case errors.As(err, &unsaved) && r.byHand():
		r.applies(&runForgotten{r})
		return err
	case errors.As(err, &unsaved):
		logf("%s: waits until its run history can be saved: %s", r.n.name, r.occ.ForText())
		r.applies(&runForgotten{r})
		return errNotDue
	case daemonStops(ctx) && !r.byHand():
		r.applies(&runForgotten{r})
		return errStopsFirst
	case daemonStops(ctx):
		now := time.Now()
		r.finish(runstatus.Run{StartedAt: r.called, FinishedAt: &now, Outcome: runstatus.OutcomeMissed, Reason: notStartedReason})
		return errors.New("missed: " + notStartedReason)
	case ctx.Err() != nil && r.NothingLeft():
		r.applies(&runForgotten{r})
		return ErrStopped
	case errors.As(err, &apps):
		return r.ended(ctx, r.called, apps.error)
	case ctx.Err() != nil:
		return r.ended(ctx, r.called, err)
	case errors.As(err, &forgotten):
		r.finish(droppedRun(r.queuedAt, "not run: "+err.Error()))
		return err
	case errors.As(err, &gone) && r.byHand() && r.queuedAt != nil:
		r.finish(stoppedWaiting(r.queuedAt, err.Error()))
		return err
	case !r.dryRun:
		var wont wontStart
		errors.As(err, &wont)
		if failed := r.g.apply(&notStarted{r, wont.because}); failed != nil {
			logf("%s: %v", r.n.name, failed)
		}
	}
	return err
}

func (r *automationRun) NothingLeft() bool {
	if r.gap != nil {
		_, is := r.n.stillToRun(*r.gap)
		return !is
	}
	return r.isDue() && r.n.stillOwed(r.occ).Empty()
}

func (r *automationRun) MayBegin() bool {
	return !r.isDue() || r.occ.IsATime() || r.n.mayRunByItself()
}

func (r *automationRun) IsFor(why occurrence.Actual) { r.occ = why }

func (r *automationRun) HeldUp() itsWork { return r.n.runForMissed(r.occ) }

func (r *automationRun) stillWaits() bool {
	return r.isDue() && r.started.IsZero() && !r.occ.IsATime() && !r.n.isGone() && !r.n.stillOwed(r.occ).Empty()
}

func (r *automationRun) isDue() bool { return r.gap == nil && !r.byHand() }

func (r *automationRun) Queued(w looper.Write, since time.Time) {
	logf("%s: queued behind another run %s", r.n.name, r.occ.ForText())
	r.ask.begin()
	r.queuedAt = &since
	if r.gap != nil || r.NothingLeft() {
		return
	}
	r.shows(w, runstatus.Run{StartedAt: since, Outcome: runstatus.OutcomeQueued})
}

func (r *automationRun) waits() {
	if r.queuedAt == nil {
		r.showsItWaits("")
	}
}

func (r *automationRun) waitsFor(app string) {
	r.showsItWaits(app)
	r.ask.begin()
}

func (r *automationRun) showsItWaits(why string) {
	r.queuedAt = cmp.Or(r.queuedAt, &r.called)
	r.applies(&runShown{r, runstatus.Run{StartedAt: *r.queuedAt, Outcome: runstatus.OutcomeQueued, Reason: why}})
}

func (r *automationRun) Dropped(w looper.Write, why error) {
	why = inItsWords(why)
	var err error
	switch {
	case !r.isDue() || r.occ.IsATime():
	case errors.Is(why, errFull):
		err = r.n.isOneTooMany(w, r.occ)
	default:
		err = r.n.isDropped(w, r.occ, why)
	}
	if err != nil {
		logf("%s: %v", r.n.name, err)
	}
	if r.byHand() && r.queuedAt != nil && !r.dryRun {
		if _, err := r.n.history().files(w, r.live(stoppedWaiting(r.queuedAt, why.Error()))); err != nil {
			logf("%s: %v", r.n.name, err)
		}
	}
	r.shownNoMore(w)
	r.ask.answer(nil, why)
}

func (r *automationRun) live(run runstatus.Run) history.Entry {
	run.SessionID, run.Folder, run.QueuedAt, run.Backend, run.Extra = r.entry.SessionID, r.entry.Folder, r.queuedAt, r.entry.Backend, r.entry.Extra
	run.ID = cmp.Or(run.ID, r.entry.ID)
	e := r.entry
	e.Run, e.Events, e.EventsNotKept, e.EventsNamed = forOccurrence(run, r.occ), r.occ.Observed(), 0, nil
	e.Counted = r.occ.Origin() == occurrence.OnEvent && run.Outcome != runstatus.OutcomeQueued
	return e
}

func (r *automationRun) shows(w looper.Write, run runstatus.Run) {
	if r.dryRun {
		return
	}
	e := r.n.history().named(r.live(run))
	r.entry.ID = e.ID
	r.nowShows(w, &e)
}

func (r *automationRun) running() runstatus.Run {
	return runstatus.Run{StartedAt: r.started, Outcome: runstatus.OutcomeRunning, Deadline: new(r.started.Add(r.def.Config.Timeout))}
}

func (r *automationRun) shownNoMore(w looper.Write) {
	r.nowShows(w, nil)
}

func (r *automationRun) nowShows(w looper.Write, line *history.Entry) {
	was := r.line.Load()
	if r.line.Store(w, line); was != line {
		r.g.disp.Moved(r.n.Key())
	}
}

func (r *automationRun) shownAs() *history.Entry { return r.line.Load() }

func (r *automationRun) applies(m Mutation) {
	if r.n.isGone() {
		return
	}
	if err := r.g.apply(m); err != nil {
		logf("%s: %v", r.n.name, err)
	}
}

type runShown struct {
	*automationRun
	run runstatus.Run
}

func (r *runShown) apply(w looper.Write, _ *graph) error {
	r.shows(w, r.run)
	if r.run.Outcome != runstatus.OutcomeRunning {
		return nil
	}
	_, err := r.files(w, r.live(r.run))
	return err
}

type runForgotten struct{ *automationRun }

func (r *runForgotten) apply(w looper.Write, _ *graph) error {
	r.shownNoMore(w)
	return nil
}

type runEnds struct {
	*automationRun
	as history.Entry
}

func (r *runEnds) apply(w looper.Write, _ *graph) error {
	if r.n.isGone() {
		return errNotInstalled(r.n.name)
	}
	line, err := r.files(w, r.as)
	if r.shownNoMore(w); err != nil {
		r.nowShows(w, &line)
	}
	return err
}

func (r *automationRun) finish(run runstatus.Run) {
	if r.dryRun {
		if hit := r.entry.PlanLimit; hit != nil {
			_ = r.g.apply(&hitInADryRun{hit.Windows(*run.FinishedAt), r.entry.Backend})
		}
		return
	}
	as := r.live(run)
	recorded, err := r.g.applies(context.Background(), &runEnds{r, as})
	if err != nil {
		if !r.n.isGone() {
			as.ID = r.entry.ID
			r.unfiled = &as
		}
		fmt.Fprintln(os.Stderr, "warning: could not record run status:", err)
	}
	if r.ask != nil {
		r.ask.recorded = recorded
	}
}

func (r *automationRun) filesItsEnd(ctx context.Context) {
	_ = r.g.Until(ctx, func() bool {
		return r.n.isGone() || !r.n.history().cantBeSaved() && r.g.apply(&runEnds{r, *r.unfiled}) == nil
	})
}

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
		run.StoppedBy = r.g.signInOf(reauth.Server)
	}
	r.entry.PlanLimit = planLimitIn(err)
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
	return runContext{occ: r.occ, started: r.started, dryRun: r.dryRun, extra: r.extra, log: r.log, def: r.def, on: r.on, id: id, tell: r.tellsAs(r.entry.ID, r.def.Section()),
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
	was := r.entry
	r.entry.Backend, r.entry.SessionID = cmp.Or(backend, was.Backend), cmp.Or(sessionID, was.SessionID)
	if r.dryRun || r.entry.Backend == was.Backend && r.entry.SessionID == was.SessionID {
		return
	}
	r.applies(&runShown{r, r.running()})
}

func forOccurrence(run runstatus.Run, o occurrence.Actual) runstatus.Run {
	run.Hook, run.Origin, run.OccurrenceID, run.Occurrence = o.Hook(), o.Stored(), o.ID(), o.Key()
	if at := o.At(); !at.IsZero() {
		run.For = &at
	}
	return run
}

func runOutcome(started, finished time.Time, runErr error) runstatus.Run {
	run := taskOutcome(started, finished, runErr)
	if errors.Is(runErr, mcp.ErrNeedsReauth) {
		run.Outcome = runstatus.OutcomeNeedsReauth
	}
	return run
}
