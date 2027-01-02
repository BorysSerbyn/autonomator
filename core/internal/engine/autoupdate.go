package engine

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/update"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/outside"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/watch"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

const (
	releaseReadTimeout = 2 * time.Minute
	releaseKept        = 10 * time.Minute
)

type releaseRead struct{ update.Reading }

func (c *releaseRead) apply(w state.Write, g *graph) error { return c.taken(w, g.appUpdate()) }

func (c *releaseRead) taken(w state.Write, n *appUpdate) error {
	is := c.Reading
	if was := n.release.Load(); is.Error != "" && was != nil {
		is.Latest, is.Downloadable = was.Latest, was.Downloadable
	}
	n.release.Store(w, &is)
	return nil
}

var readLatestRelease = func(ctx context.Context, a *App) (*releaseRead, error) {
	_, read, err := planUpdate(ctx, a.sourceDir)
	return read, err
}

func readRelease(ctx context.Context, a *App, _ sequencer.Fired) (ownChange[*appUpdate], error) {
	if product.ReleaseRepo == "" {
		return nil, nil
	}
	if r := a.graph.appUpdate().release.Load(); r != nil && time.Since(r.At) < releaseKept {
		return nil, r.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, releaseReadTimeout)
	defer cancel()
	read, err := readLatestRelease(ctx, a)
	if read == nil {
		return nil, err
	}
	return read.taken, err
}

const startLapses = 5 * time.Minute

func decideUpdate(_ context.Context, a *App, again tryAgain) (ownChange[*appUpdate], error) {
	now := time.Now()
	n := a.graph.appUpdate()
	is := evaluating.Now(n.stands)
	plan := is.plan
	if plan.Waiting != "" {
		again(updateWaitsEvery)
	}
	if plan.Install == "" || n.starting(now, is.tried) != nil {
		return nil, nil
	}
	return (&updateStarting{Tag: plan.Install, At: now}).taken, nil
}

type updateStarting struct {
	Tag string
	At  time.Time
}

func (c *updateStarting) apply(w state.Write, g *graph) error { return c.taken(w, g.appUpdate()) }

func (c *updateStarting) taken(w state.Write, n *appUpdate) error {
	n.start.Store(w, c)
	return nil
}

func (n *appUpdate) starting(now time.Time, a *update.Attempt) *updateStarting {
	s := n.start.Load()
	if s == nil || now.Before(s.At) || now.Sub(s.At) >= startLapses || a != nil && s.recordedIn(*a) {
		return nil
	}
	return s
}

func (c *updateStarting) recordedIn(a update.Attempt) bool {
	return a.Recorded && !a.Progress.StartedAt.Before(c.At)
}

func (n *appUpdate) install(a *App) toOutside {
	s := n.start.Load()
	if s == nil || s.Tag == "" {
		return toOutside{}
	}
	asked := s.Tag + " at " + s.At.Format(time.RFC3339Nano)
	if n.starting(time.Now(), n.attempt.Load()) != s {
		return toOutside{request: asked}
	}
	return doing(func(context.Context) error {
		logf("update: installing %s automatically (this is %s)", s.Tag, product.Version)
		err := a.Layout.startUpdate(s.Tag, true)
		if err == nil {
			return nil
		}
		logf("update: %s couldn't start: %v", s.Tag, err)
		if tried, unread := a.Layout.updateAttempt(); unread == nil && s.recordedIn(tried) {
			return nil
		}
		return err
	}).onceFor(asked)
}

type updateAsked struct{}

func (c *Client) UpdateStatus() (UpdateFacts, error) { return answered[UpdateFacts](c, &updateAsked{}) }

func (*updateAsked) answer(_ context.Context, g *graph) (any, error) {
	return outputNow(g, g.appUpdate().stands)
}

var backAfterAnUpdate = time.Minute

func (c *Client) WatchUpdateStatus(ctx context.Context, each func(UpdateFacts, error)) {
	type told struct {
		is   UpdateFacts
		none error
	}
	heard := make(chan told)
	go func() {
		defer close(heard)
		followAll(ctx, c, askUpdates, func(is UpdateFacts, none error) {
			select {
			case heard <- told{is, none}:
			case <-ctx.Done():
			}
		})
	}()
	var last told
	var gone <-chan time.Time
	for {
		select {
		case now, follows := <-heard:
			if !follows {
				return
			}
			if errors.Is(now.none, errDaemonDown) && last.is.Progress.State == update.StateInstalling {
				last, gone = now, time.After(backAfterAnUpdate)
				continue
			}
			last, gone = now, nil
		case <-gone:
		}
		each(last.is, last.none)
	}
}

const (
	updateWaitsEvery = time.Minute
)

type appUpdate struct {
	leafOfTheApp
	tending
	start   state.Value[updateStarting]
	release state.Value[update.Reading]
	attempt state.Value[update.Attempt]
	blocked state.Value[string]
	stands  *evaluating.Output[*updatesStand]
}

func (g *graph) appUpdate() *appUpdate { return known(g, &appUpdate{}) }

func (*appUpdate) Name() string             { return "installed app" }
func (n *appUpdate) Key() string            { return n.Name() }
func (*appUpdate) Target() runstatus.Target { return runstatus.Target{Action: "show-updates"} }

func appUpdateJudged(a *update.Attempt, now time.Time, hooks hooksGo) (v statustree.Verdict) {
	if a != nil {
		if tag, why, _ := a.Failed(now); tag != "" && update.Newer(product.Version, tag) {
			v.Problems = []problem.Problem{{What: said.T("the update to " + tag + " failed: " + why), Fix: said.T("try it again: `", said.Cmd("update"), "`"),
				Severity: problem.Attention, Quiet: true, Opens: runstatus.Target{Action: "show-updates"}}}
		}
	}
	return hooks.shownIn(v)
}

func readUpdate(_ context.Context, a *App, _ sequencer.Fired) (ownChange[*appUpdate], error) {
	blocked := autoBlocked()
	attempt, err := a.Layout.updateAttempt()
	return func(w state.Write, n *appUpdate) error {
		if err == nil {
			_ = n.attempt.Holds(w, attempt)
		}
		return n.blocked.Holds(w, blocked)
	}, err
}

func fileUpdateNotice(_ context.Context, a *App, _ tryAgain) (ownChange[*notifyTool], error) {
	attempt := a.graph.appUpdate().attempt.Load()
	if attempt == nil {
		return nil, nil
	}
	now := time.Now()
	is, p := attempt.At(now)
	if is != update.StateDone || !p.Detached || p.Tag != "v"+product.Version || now.Sub(*p.FinishedAt) > a.notificationRetention() {
		return nil, nil
	}
	news := updateNotice(p)
	since, err := a.graph.notifyTool().notices().From(*p.FinishedAt)
	if err != nil || slices.ContainsFunc(since, func(n reporters.Notice) bool { return n.Source == news.Source && n.Title == news.Title }) {
		return nil, err
	}
	return func(w state.Write, n *notifyTool) error {
		_, err := n.file(w, news.notified().Notice)
		return err
	}, nil
}

func updateNotice(p update.Progress) Notification {
	body := ""
	if p.Automatic {
		body = "Installed automatically."
	}
	return Notification{Notice: reporters.Notice{Notification: notifications.Notification{Source: notifications.SourceSystem, Title: product.Name + " updated to " + product.Version,
		Body: body, Target: runstatus.Target{Action: "show-updates"}}}}
}

const watchingTheUpdate outside.Stream[watch.Changed] = "watch the update"

type updatesStand struct {
	UpdateFacts
	tried *update.Attempt
	plan  update.AutoPlan
}

func (n *appUpdate) saysWhereItStands(g *graph) {
	automatic := evaluating.Of1(g.settings(), func(set settings.Values) bool { return set.Bool(AutoUpdateSetting) })
	tried := evaluating.Of2(&n.attempt, evaluating.Fixed(&update.Attempt{Log: g.app.Layout.UpdateLog()}), func(read, none *update.Attempt) *update.Attempt { return cmp.Or(read, none) })
	n.stands = g.evaluator(n, "where updates stand", evaluating.Of6(automatic, &n.blocked, &n.release, tried, g.whatRuns(), g.theTime(), whereUpdatesStand))
	g.letsFollow(askUpdates, n, n.stands, func(is *updatesStand, _ struct{}) (*UpdateFacts, error) { return &is.UpdateFacts, nil })
}

func whereUpdatesStand(automatic bool, blocked *string, read *update.Reading, tried *update.Attempt, runs string, now time.Time) *updatesStand {
	is := &updatesStand{tried: tried, UpdateFacts: UpdateFacts{Current: product.Version, Development: Development(), Setting: AutoUpdateSetting, Automatic: automatic}}
	if blocked != nil {
		is.AutomaticBlocked = *blocked
	}
	if read != nil {
		is.CheckedAt, is.CheckError, is.Latest = &read.At, read.Error, read.Latest
	}
	is.UpdateAvailable = update.Newer(product.Version, is.Latest)
	is.Progress = progressOf(*tried, now)
	f := update.Facts{
		Now: now, Enabled: automatic && blocked != nil, Current: product.Version, Latest: is.Latest, Downloadable: read != nil && read.Downloadable, Blocked: is.AutomaticBlocked,
		Installing: is.Progress.State == update.StateInstalling, Busy: runs, When: words.Soon,
	}
	f.Failed, _, f.FailedAt = tried.Failed(now)
	is.plan = update.Decide(f)
	is.Waiting = is.plan.Waiting
	return is
}

func (g *graph) whatRuns() evaluating.Input[string] {
	running := alongWhatExists(g, func(x *automation) evaluating.Input[string] {
		return evaluating.Of1(x.runsGo, func(runs runsGo) string {
			if runs.running {
				return x.name + " is running"
			}
			return ""
		})
	})
	return evaluating.Of2(running, evaluating.State(state.PartOf(theAppsKey, theJobs), g.whatWaitsToRun), func(running []string, waits string) string {
		return cmp.Or(cmp.Or(running...), waits)
	})
}

func (g *graph) whatWaitsToRun() (waits string) {
	for n := range all[*automation](g) {
		if n.hasNow(func(e *history.Entry) bool { return e.Outcome == runstatus.OutcomeRunning }) {
			return ""
		}
		if g.disp.Busy(n.name) {
			waits = n.name + " waits for its turn to run"
		}
	}
	return waits
}
