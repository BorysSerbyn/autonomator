package engine

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/update"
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

func (c *releaseRead) changed(g *graph) []statustree.Node { return []statustree.Node{g.appUpdate()} }

func (c *releaseRead) Apply(g *graph) error {
	n := g.appUpdate()
	if was := n.release.Load(); c.Error != "" && was != nil {
		c.Latest, c.Downloadable = was.Latest, was.Downloadable
	}
	n.release.Store(&c.Reading)
	if h := g.hook(readingRelease); h != nil {
		h.last.Store(new(runOutcome(c.At, c.At, nil, c.Err())))
	}
	return nil
}

var readLatestRelease = func(ctx context.Context, a *App) error {
	_, err := a.planUpdate(ctx)
	return err
}

func readRelease(ctx context.Context, a *App) error {
	if r := a.graph.appUpdate().release.Load(); r != nil && time.Since(r.At) < releaseKept {
		return r.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, releaseReadTimeout)
	defer cancel()
	return readLatestRelease(ctx, a)
}

func installUpdate(_ context.Context, a *App) (bool, error) {
	_, plan, err := a.graph.updates(time.Now())
	if plan.Install == "" {
		return err != nil, err
	}
	logf("update: installing %s automatically (this is %s)", plan.Install, product.Version)
	if err := a.StartDetachedUpdate(plan.Install, true); err != nil {
		a.recordUpdate("Couldn't update to "+plan.Install, err.Error()+"\n"+product.Name+" "+product.Version+" keeps working.")
		return true, err
	}
	return true, nil
}

type updateAsked struct{}

func (a *App) UpdateStatus() (UpdateFacts, error) { return answered[UpdateFacts](a, &updateAsked{}) }

func (*updateAsked) answer(_ context.Context, g *graph) (any, error) {
	facts, _, err := g.updates(time.Now())
	return facts, err
}

const (
	readingUpdate   = "read the update"
	updateReadEvery = 30 * time.Second
)

type appUpdate struct {
	release  atomic.Pointer[update.Reading]
	attempt  atomic.Pointer[update.Attempt]
	installs *Hook
}

func newAppUpdate() *appUpdate {
	n := &appUpdate{}
	n.installs = newStateReactor("install updates", n, installUpdate)
	return n
}

func (g *graph) appUpdate() *appUpdate {
	n, _ := known(g, newAppUpdate())
	return n
}

func (*appUpdate) Name() string             { return "" }
func (*appUpdate) Kind() runstatus.Kind     { return runstatus.KindUpdate }
func (*appUpdate) Target() runstatus.Target { return runstatus.Target{Action: "show-updates"} }
func (*appUpdate) Below() []statustree.Node { return nil }
func (*appUpdate) Notifies() bool           { return false }
func (n *appUpdate) ownHooks() []*Hook      { return []*Hook{n.installs} }

func (n *appUpdate) Problems() []problem.Problem {
	if a := n.attempt.Load(); a != nil {
		if tag, why, _ := a.Failed(time.Now()); tag != "" && update.Newer(product.Version, tag) {
			return []problem.Problem{{What: said.T("the update to " + tag + " failed: " + why), Fix: said.T("try it again: `", said.Cmd("update"), "`"),
				Severity: problem.Attention, Opens: runstatus.Target{Action: "show-updates"}}}
		}
	}
	return failedRun(n.installs, problem.Attention)
}

func readUpdate(_ context.Context, a *App) error {
	attempt, err := a.readAttempt()
	if err != nil {
		return err
	}
	return a.change(&updateRead{Attempt: attempt})
}

type updateRead struct{ Attempt update.Attempt }

func (c *updateRead) Apply(g *graph) error {
	g.appUpdate().attempt.Store(&c.Attempt)
	return nil
}

func (c *updateRead) changed(g *graph) []statustree.Node { return []statustree.Node{g.appUpdate()} }

func watchingUpdate(l Layout) streams.Run {
	return ownStream("watch the update", watching(l.UpdateProgress()))
}

func (g *graph) updates(now time.Time) (UpdateFacts, update.AutoPlan, error) {
	a := g.current()
	out := UpdateFacts{Current: product.Version, Development: Development(), Setting: AutoUpdateSetting, AutomaticBlocked: autoBlocked()}
	if vals, err := a.Settings(); err == nil {
		out.Automatic = vals.Bool(AutoUpdateSetting)
	}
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
		Installing: out.Progress.State == update.StateInstalling, Busy: running(g.runs(), now), When: words.Soon,
	}
	f.Failed, _, f.FailedAt = attempt.Failed(now)
	plan := update.Decide(f)
	out.Waiting = plan.Waiting
	return out, plan, nil
}

func running(f *RunFacts, now time.Time) string {
	for name, r := range f.Hooks {
		if runningNow(r.LastRun, now) {
			return name + " is running"
		}
	}
	return ""
}
