package engine

import (
	"context"
	"errors"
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
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

const (
	releaseReadTimeout = 2 * time.Minute
	releaseKept        = 10 * time.Minute
)

const readingRelease = "read the latest release"

type releaseRead struct{ update.Reading }

func (c *releaseRead) apply(g *graph) (effect, error) {
	n := g.appUpdate()
	if was := n.release.Load(); c.Error != "" && was != nil {
		c.Latest, c.Downloadable = was.Latest, was.Downloadable
	}
	n.release.Store(&c.Reading)
	return changed(n), nil
}

var readLatestRelease = func(ctx context.Context, a *App) error {
	_, err := a.planUpdate(ctx)
	return err
}

func readRelease(ctx context.Context, a *App, _ dispatch.Due) ([]Mutation, error) {
	if r := a.graph.appUpdate().release.Load(); r != nil && time.Since(r.At) < releaseKept {
		return nil, r.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, releaseReadTimeout)
	defer cancel()
	return nil, readLatestRelease(ctx, a)
}

const (
	decidingUpdate = "decide when to update"
	startLapses    = 5 * time.Minute
)

func decideUpdate(_ context.Context, a *App, d dispatch.Due) ([]Mutation, error) {
	now := time.Now()
	_, plan := a.graph.updates(now)
	if plan.Waiting != "" {
		d.Again(updateWaitsEvery)
	}
	if plan.Install == "" {
		return nil, nil
	}
	return []Mutation{&updateStarting{Tag: plan.Install, At: now}}, nil
}

type updateStart struct {
	kindless
	made atomic.Pointer[updateStarting]
}

func (*updateStart) Name() string                { return "update start" }
func (s *updateStart) Key() string               { return s.Name() }
func (*updateStart) Verdict() statustree.Verdict { return statustree.Verdict{} }

type updateStarting struct {
	Tag string
	At  time.Time
}

func (c *updateStarting) apply(g *graph) (effect, error) {
	s := &g.appUpdate().start
	s.made.Store(c)
	return changed(s), nil
}

func (n *appUpdate) starting(now time.Time) *updateStarting {
	s, a := n.start.made.Load(), n.attempt.Load()
	if s == nil || now.Before(s.At) || now.Sub(s.At) >= startLapses || a != nil && a.Recorded && !a.Progress.StartedAt.Before(s.At) {
		return nil
	}
	return s
}

func (n *appUpdate) install(a *App, d dispatch.Due) error {
	s := n.starting(time.Now())
	if s == nil || s.Tag == "" {
		return nil
	}
	logf("update: installing %s automatically (this is %s)", s.Tag, product.Version)
	err := a.StartDetachedUpdate(s.Tag, true)
	if err != nil {
		d.Again(updateWaitsEvery)
	}
	return err
}

type updateAsked struct{}

func (a *App) UpdateStatus() (UpdateFacts, error) { return answered[UpdateFacts](a, &updateAsked{}) }

func (*updateAsked) answer(_ context.Context, g *graph) (any, error) {
	facts, _ := g.updates(time.Now())
	return facts, nil
}

const (
	readingUpdate    = "read the update"
	rereadingUpdate  = "read the update again"
	updateReadEvery  = 30 * time.Second
	updateWaitsEvery = time.Minute
)

type appUpdate struct {
	kindless
	start     updateStart
	installer *Actuator
	release   atomic.Pointer[update.Reading]
	attempt   atomic.Pointer[update.Attempt]
}

func (g *graph) appUpdate() *appUpdate {
	n, _ := known(g, &appUpdate{})
	return n
}

func (n *appUpdate) bring(g *graph) {
	n.installer = g.actuator("install updates", changeTo(&n.start), said.Text{}, func(_ context.Context, d dispatch.Due) error { return n.install(g.app, d) })
}

func (n *appUpdate) element() ControlLoopElement { return n.installer }
func (n *appUpdate) Below() []statustree.Node    { return brought(n.installer) }

func (*appUpdate) Name() string             { return "installed app" }
func (n *appUpdate) Key() string            { return n.Name() }
func (*appUpdate) Target() runstatus.Target { return runstatus.Target{Action: "show-updates"} }

func (n *appUpdate) Verdict() statustree.Verdict {
	if a := n.attempt.Load(); a != nil {
		if tag, why, _ := a.Failed(time.Now()); tag != "" && update.Newer(product.Version, tag) {
			return statustree.Verdict{Problems: []problem.Problem{{What: said.T("the update to " + tag + " failed: " + why), Fix: said.T("try it again: `", said.Cmd("update"), "`"),
				Severity: problem.Attention, Opens: runstatus.Target{Action: "show-updates"}}}}
		}
	}
	return statustree.Verdict{}
}

func readUpdate(_ context.Context, a *App, _ dispatch.Due) ([]Mutation, error) {
	attempt, err := a.readAttempt()
	if err != nil {
		return nil, err
	}
	return []Mutation{&attemptRead{attempt}}, nil
}

type attemptRead struct{ Attempt update.Attempt }

func (c *attemptRead) apply(g *graph) (effect, error) {
	n := g.appUpdate()
	did, err := foundOn(n, &n.attempt, c.Attempt).apply(g)
	now := time.Now()
	state, p := c.Attempt.At(now)
	if len(did.nodes) == 0 || state != update.StateDone || !p.Detached || p.Tag != "v"+product.Version || now.Sub(*p.FinishedAt) > g.app.notificationRetention() {
		return did, err
	}
	news := updateNotice(p)
	since, unread := g.notifyTool().notices().From(*p.FinishedAt)
	if slices.ContainsFunc(since, func(n reporters.Notice) bool { return n.Source == news.Source && n.Title == news.Title }) {
		return did, unread
	}
	told, untold := news.apply(g)
	return did.and(told), errors.Join(unread, untold)
}

func updateNotice(p update.Progress) Notification {
	body := "Click to see what's new."
	if p.Automatic {
		body = "Installed automatically. " + body
	}
	return Notification{Notice: reporters.Notice{Notification: notifications.Notification{Source: notifications.SourceSystem, Title: product.Name + " updated to " + product.Version,
		Body: body, Target: runstatus.Target{Action: "show-updates"}}}}
}

func watchingUpdate(l Layout) streams.Run {
	return ownStream("watch the update", watching(l.UpdateProgress()))
}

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
		Installing: out.Progress.State == update.StateInstalling || n.starting(now) != nil, Busy: running(g.runs(), now), When: words.Soon,
	}
	f.Failed, _, f.FailedAt = attempt.Failed(now)
	plan := update.Decide(f)
	out.Waiting = plan.Waiting
	return out, plan
}

func running(f *RunFacts, now time.Time) string {
	for name, r := range f.Hooks {
		if runningNow(r.LastRun, now) {
			return name + " is running"
		}
	}
	return ""
}
