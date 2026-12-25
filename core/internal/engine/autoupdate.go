package engine

import (
	"context"
	"slices"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/update"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

const (
	releaseReadTimeout = 2 * time.Minute
	releaseKept        = 10 * time.Minute
)

type releaseRead struct{ update.Reading }

func (c *releaseRead) apply(g *graph) (effect, error) {
	return ownChange[*appUpdate](c.taken).on(g.appUpdate())
}

func (c *releaseRead) taken(n *appUpdate) (bool, error) {
	is := c.Reading
	if was := n.release.Load(); is.Error != "" && was != nil {
		is.Latest, is.Downloadable = was.Latest, was.Downloadable
	}
	n.release.Store(&is)
	return true, nil
}

var readLatestRelease = func(ctx context.Context, a *App) (*releaseRead, error) {
	_, read, err := planUpdate(ctx, a.sourceDir)
	return read, err
}

func readRelease(ctx context.Context, a *App, _ dispatch.Due) (ownChange[*appUpdate], error) {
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

func decideUpdate(_ context.Context, a *App, d dispatch.Due) (ownChange[*appUpdate], error) {
	now := time.Now()
	_, plan := a.graph.updates(now)
	if plan.Waiting != "" {
		d.Again(updateWaitsEvery)
	}
	if plan.Install == "" {
		return nil, nil
	}
	return (&updateStarting{Tag: plan.Install, At: now}).taken, nil
}

type updateStarting struct {
	Tag string
	At  time.Time
}

func (c *updateStarting) apply(g *graph) (effect, error) {
	return ownChange[*appUpdate](c.taken).on(g.appUpdate())
}

func (c *updateStarting) taken(n *appUpdate) (bool, error) {
	n.start.Store(c)
	return true, nil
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

func (n *appUpdate) install(a *App) task {
	s := n.start.Load()
	if s == nil || s.Tag == "" {
		return task{}
	}
	t := task{request: s.Tag + " at " + s.At.Format(time.RFC3339Nano)}
	if n.starting(time.Now(), n.attempt.Load()) == s {
		t.do = func(context.Context) error {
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
		}
	}
	return t
}

type updateAsked struct{}

func (c *Client) UpdateStatus() (UpdateFacts, error) { return answered[UpdateFacts](c, &updateAsked{}) }

func (*updateAsked) answer(_ context.Context, g *graph) (any, error) {
	facts, _ := g.updates(time.Now())
	return facts, nil
}

const (
	updateReadEvery  = 30 * time.Second
	updateWaitsEvery = time.Minute
)

type appUpdate struct {
	leafOfTheApp
	elements
	start   atomic.Pointer[updateStarting]
	release atomic.Pointer[update.Reading]
	attempt atomic.Pointer[update.Attempt]
}

func (g *graph) appUpdate() *appUpdate { return known(g, &appUpdate{}) }

func (*appUpdate) Name() string             { return "installed app" }
func (n *appUpdate) Key() string            { return n.Name() }
func (*appUpdate) Target() runstatus.Target { return runstatus.Target{Action: "show-updates"} }

func (n *appUpdate) Verdict() statustree.Verdict {
	if a := n.attempt.Load(); a != nil {
		if tag, why, _ := a.Failed(time.Now()); tag != "" && update.Newer(product.Version, tag) {
			return statustree.Verdict{Problems: []problem.Problem{{What: said.T("the update to " + tag + " failed: " + why), Fix: said.T("try it again: `", said.Cmd("update"), "`"),
				Severity: problem.Attention, Quiet: true, Opens: runstatus.Target{Action: "show-updates"}}}}
		}
	}
	return statustree.Verdict{}
}

type updateEnded struct{}

func (*updateEnded) answer(ctx context.Context, g *graph) (any, error) {
	return nil, g.run(ctx, g.appUpdate().checker)
}

func readUpdate(_ context.Context, a *App, _ dispatch.Due) (ownChange[*appUpdate], error) {
	attempt, err := a.Layout.updateAttempt()
	if err != nil {
		return nil, err
	}
	return func(n *appUpdate) (bool, error) { return holds(&n.attempt, attempt), nil }, nil
}

func fileUpdateNotice(_ context.Context, a *App, _ dispatch.Due) (ownChange[*notifyTool], error) {
	attempt := a.graph.appUpdate().attempt.Load()
	if attempt == nil {
		return nil, nil
	}
	now := time.Now()
	state, p := attempt.At(now)
	if state != update.StateDone || !p.Detached || p.Tag != "v"+product.Version || now.Sub(*p.FinishedAt) > a.notificationRetention() {
		return nil, nil
	}
	news := updateNotice(p)
	since, err := a.graph.notifyTool().notices().From(*p.FinishedAt)
	if err != nil || slices.ContainsFunc(since, func(n reporters.Notice) bool { return n.Source == news.Source && n.Title == news.Title }) {
		return nil, err
	}
	return func(n *notifyTool) (bool, error) {
		_, err := n.file(news.notified().Notice)
		return err == nil, err
	}, nil
}

func updateNotice(p update.Progress) Notification {
	body := "Click to see what's new."
	if p.Automatic {
		body = "Installed automatically. " + body
	}
	return Notification{Notice: reporters.Notice{Notification: notifications.Notification{Source: notifications.SourceSystem, Title: product.Name + " updated to " + product.Version,
		Body: body, Target: runstatus.Target{Action: "show-updates"}}}}
}

const watchingTheUpdate = "watch the update"

func (g *graph) updates(now time.Time) (UpdateFacts, update.AutoPlan) {
	a := g.app
	out := UpdateFacts{Current: product.Version, Development: Development(), Setting: AutoUpdateSetting, AutomaticBlocked: autoBlocked()}
	out.Automatic = a.Settings().Bool(AutoUpdateSetting)
	n := g.appUpdate()
	r := n.release.Load()
	if r == nil {
		r = &update.Reading{}
	} else {
		out.CheckedAt, out.CheckError, out.Latest = &r.At, r.Error, r.Latest
	}
	out.UpdateAvailable = update.Newer(product.Version, out.Latest)
	attempt := n.attempt.Load()
	if attempt == nil {
		attempt = &update.Attempt{Log: a.Layout.UpdateLog()}
	}
	out.Progress = progressOf(*attempt, now)
	f := update.Facts{
		Now: now, Enabled: out.Automatic, Current: product.Version, Latest: r.Latest, Downloadable: r.Downloadable, Blocked: out.AutomaticBlocked,
		Installing: out.Progress.State == update.StateInstalling || n.starting(now, attempt) != nil, Busy: g.whatRuns(now), When: words.Soon,
	}
	f.Failed, _, f.FailedAt = attempt.Failed(now)
	plan := update.Decide(f)
	out.Waiting = plan.Waiting
	return out, plan
}

func (g *graph) whatRuns(now time.Time) string {
	for _, n := range installed[*automation](g) {
		if runningNow(n.hook.LastRun(), now) {
			return n.name + " is running"
		}
	}
	return ""
}
