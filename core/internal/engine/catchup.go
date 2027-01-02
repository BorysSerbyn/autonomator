package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type Backfill struct {
	From, To time.Time
	At       []time.Time
}

func ParseBackfill(from, to string, at []string, now time.Time) (Backfill, error) {
	var b Backfill
	for _, s := range at {
		t, ok := parseLocal(s)
		if !ok {
			return b, fmt.Errorf("--at %q: use YYYY-MM-DDTHH:MM", s)
		}
		b.At = append(b.At, t)
	}
	if from == "" && to != "" {
		return b, errors.New("--to needs --from")
	}
	if from != "" {
		var err error
		if b.From, err = time.ParseInLocation("2006-01-02", from, time.Local); err != nil {
			return b, fmt.Errorf("--from %q: use YYYY-MM-DD", from)
		}
		b.To = b.From
		if to != "" {
			if b.To, err = time.ParseInLocation("2006-01-02", to, time.Local); err != nil || b.To.Before(b.From) {
				return b, fmt.Errorf("--to %q: use YYYY-MM-DD, from --from on", to)
			}
		}
	}
	if b.From.IsZero() && len(b.At) == 0 {
		return b, errors.New("say which: --from (and --to), or --at")
	}
	if b.From.After(now) || slices.ContainsFunc(b.At, func(t time.Time) bool { return t.After(now) }) {
		return b, errors.New("a backfill can't be in the future")
	}
	return b, nil
}

type CatchUpPlan struct {
	Take     []runstatus.Gap
	Left     int
	Backfill []time.Time
	Warning  string
}

type catchUpPlanned struct {
	Name     string
	Backfill Backfill
	Check    bool
	Now      time.Time
}

func (c *Client) PlanCatchUp(name string, b Backfill, check bool, now time.Time) (CatchUpPlan, error) {
	return answered[CatchUpPlan](c, &catchUpPlanned{name, b, check, now})
}

func (q *catchUpPlanned) answer(ctx context.Context, g *graph) (any, error) {
	def, err := g.app.readAutomation(q.Name)
	if err != nil {
		return nil, err
	}
	c, configErr := def.Config, def.BadSetting
	var plan CatchUpPlan
	if plan.Backfill, err = backfillOccurrences(q.Name, q.Backfill, c, configErr, q.Now); err != nil {
		return nil, err
	}
	if q.Check {
		if err := g.mayCatchUp(def); err != nil {
			return nil, err
		}
	}
	listed, err := (&gapsAsked{Name: q.Name, Now: q.Now, Backfill: plan.Backfill}).answer(ctx, g)
	if err != nil {
		return nil, err
	}
	plan.Take = listed.([]runstatus.Gap)
	if len(plan.Take) > CatchUpMax {
		plan.Take, plan.Left = plan.Take[:CatchUpMax], len(plan.Take)-CatchUpMax
	}
	if q.Check && c.UsesModel {
		plan.Warning = g.automation(q.Name).overLimit()
	}
	return plan, nil
}

func backfillOccurrences(name string, b Backfill, c RunConfig, configErr error, now time.Time) ([]time.Time, error) {
	at := slices.Clone(b.At)
	if !b.From.IsZero() {
		if configErr != nil {
			return nil, configErr
		}
		if c.Schedule == "" || c.Schedule.Check() != nil {
			return nil, fmt.Errorf("%s has no schedule to take days of: give times with --at", name)
		}
		at = append(at, c.Schedule.Newest(runstatus.MaxGaps+1, b.From.Add(-time.Nanosecond), occurrence.Earlier(b.To.AddDate(0, 0, 1).Add(-time.Nanosecond), now))...)
	}
	if len(at) > runstatus.MaxGaps {
		return nil, fmt.Errorf("more than %d occurrences of %s: backfill fewer", runstatus.MaxGaps, name)
	}
	return at, nil
}

func (a *App) requestCatchUp(ctx context.Context, name string, backfill []time.Time) error {
	n, err := a.graph.automationNamed(name)
	if err != nil {
		return err
	}
	if n.catchesUp() {
		return errCatchingUp(name)
	}
	n.history().looksForItsGaps(ctx)
	opened, err := a.toBackfill(name, backfill)
	if err != nil {
		return err
	}
	var times []time.Time
	for _, gap := range opened {
		times = append(times, *gap.Time)
	}
	return a.graph.doesAndSaves(context.Background(), &catchUpRequested{Name: name, At: time.Now(), Backfill: times})
}

func (g *graph) mayCatchUp(def *automationDefinition) error {
	name := def.Name()
	n := g.automation(name)
	switch {
	case def.BadSetting != nil:
		return def.BadSetting
	case !def.Config.StandsAlone:
		return errSupersedes(name)
	case n.catchesUp():
		return errCatchingUp(name)
	}
	return n.mayRun(def, false)
}

const CatchUpMax = 20

func errCatchingUp(name string) error {
	return said.Errorf("%s is catching up already (`%s` ends it)", name, said.Cmd("stop", name))
}

type catchUpRequested struct {
	Name     string
	At       time.Time
	Backfill []time.Time
}

func (c *catchUpRequested) savedIn() string { return automationKey + c.Name }

func (c *catchUpRequested) asks(g *graph) ([]*askedChange, error) {
	n, err := g.automationNamed(c.Name)
	return asksOf(n, err, c.begins)
}

func (c *catchUpRequested) begins(w looper.Write, n *automation) error {
	if n.catchesUp() {
		return errCatchingUp(c.Name)
	}
	told := n.toldOfGaps().backfilling(c.Backfill, c.At)
	if open := n.openGapsAs(told, c.At); len(open) > 0 {
		told.CatchUp = &askedCatchUp{Asked: c.At, Since: occurrence.Earlier(c.At, open[0].At())}
		for _, gap := range open[:min(len(open), CatchUpMax)] {
			told.CatchUp.Of = append(told.CatchUp.Of, gap.Key())
		}
	}
	return n.told.Holds(w, told)
}

type catchUpEnded struct {
	Name    string
	Stopped bool
}

func (c *catchUpEnded) savedIn() string { return automationKey + c.Name }

func (c *catchUpEnded) asks(g *graph) ([]*askedChange, error) {
	n, err := g.automationNamed(c.Name)
	return asksOf(n, err, func(w looper.Write, n *automation) error { return n.endsCatchUp(w, c.Stopped) })
}

type gapToRun struct {
	openGap
	asked time.Time
}

func (g openGap) occurrence(hook string) occurrence.Actual {
	origin := occurrence.CatchUp
	if g.backfilled {
		origin = occurrence.Backfill
	}
	if g.Time != nil {
		return occurrence.At(hook, origin, g.At())
	}
	return occurrence.Of(hook, origin, g.Events...)
}

func (n *automation) stillToRun(gap gapToRun) (as openGap, is bool) {
	told := n.toldOfGaps()
	if told.CatchUp == nil || !told.CatchUp.Asked.Equal(gap.asked) {
		return as, false
	}
	left := n.toCatchUpOn()
	i := slices.IndexFunc(left, func(open openGap) bool { return open.Key() == gap.Key() })
	if i < 0 {
		return as, false
	}
	return left[i], true
}

var errNotKept = errors.New("its event wasn't kept")

func (n *automation) recall(gap openGap) (whole, lost occurrence.Actual, err error) {
	why := gap.occurrence(n.name)
	if gap.Time != nil {
		return why, lost, nil
	}
	first, err := history.Read(n.history().runs(), gap.First)
	if err != nil {
		return why, lost, err
	}
	kept := gap.Kept(first)
	if len(kept) == 0 {
		return why, lost, fmt.Errorf("%s: %w", why.Key(), errNotKept)
	}
	gone := slices.DeleteFunc(slices.Clone(gap.Events), func(ev occurrence.Observed) bool { return slices.ContainsFunc(kept, ev.Is) })
	return occurrence.Of(n.name, why.Origin(), kept...), occurrence.Of(n.name, why.Origin(), gone...), nil
}

var howCatchUpsWent = looper.ChangeOf(looper.PartOf(theAppsKey, "how catch-ups went"))

const isNewsFor = 24 * time.Hour

func (n *notifyTool) saysHowCatchUpsWent(looper.Turn) (looper.Change[*notifyTool], error) {
	var news []reporters.Notice
	for of := range all[*automation](n.g) {
		is := of.caughtUp.Load()
		if is == nil || time.Since(is.at) > isNewsFor {
			continue
		}
		notice := of.catchUpNotice(*is).notified().Notice
		if !slices.ContainsFunc(n.notices().Kept(), func(was reporters.Notice) bool {
			return was.Title == notice.Title && !was.At.Before(occurrence.Earlier(is.StartedAt, is.at))
		}) {
			news = append(news, notice)
		}
	}
	if len(news) == 0 {
		return nil, nil
	}
	return func(w looper.Write, n *notifyTool) error { return n.files(w, news) }, nil
}

func (n *automation) catchUpNotice(c caughtUp) Notification {
	took := c.Done + c.Failed + c.Left
	title := fmt.Sprintf("Caught up %d of %d", c.Done, took)
	if c.stopped {
		title = fmt.Sprintf("Stopped: caught up %d of %d, %d not run", c.Done, took, c.Left)
	}
	if c.Failed > 0 {
		title += fmt.Sprintf("; %d failed", c.Failed)
	}
	return Notification{Notice: reporters.Notice{Notification: notifications.Notification{Source: notifications.SourceSystem, Title: n.name + ": " + title,
		Body: runstatus.GapCount(len(n.openGaps(time.Now()))) + " gaps left.", Target: runstatus.Target{Hook: n.name, Section: n.section(), Gaps: true}}}}
}
