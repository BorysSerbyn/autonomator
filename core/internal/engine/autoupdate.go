package engine

import (
	"cmp"
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/update"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

const (
	releaseReadTimeout = 2 * time.Minute
	releaseKept        = 10 * time.Minute
)

const readingRelease = "read the latest release"

type releaseRead struct{ update.Reading }

func (c *releaseRead) Apply(g *graph) error {
	top := g.top()
	if was := top.release.Load(); c.Error != "" && was != nil {
		c.Latest, c.Downloadable = was.Latest, was.Downloadable
	}
	top.release.Store(&c.Reading)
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
	n := a.graph.top()
	if r := n.release.Load(); r != nil && time.Since(r.At) < releaseKept {
		return r.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, releaseReadTimeout)
	defer cancel()
	return readLatestRelease(ctx, a)
}

func installUpdate(_ context.Context, a *App) error {
	_, plan, err := a.graph.updates(time.Now())
	if plan.Install == "" {
		return err
	}
	logf("update: installing %s automatically (this is %s)", plan.Install, product.Version)
	if err := a.StartDetachedUpdate(plan.Install, true); err != nil {
		a.recordUpdate("Couldn't update to "+plan.Install, err.Error()+"\n"+product.Name+" "+product.Version+" keeps working.")
		return err
	}
	return nil
}

type updateAsked struct{}

func (a *App) UpdateStatus() (UpdateFacts, error) { return answered[UpdateFacts](a, &updateAsked{}) }

func (*updateAsked) answer(_ context.Context, g *graph) (any, error) {
	facts, _, err := g.updates(time.Now())
	return facts, err
}

func (g *graph) updates(now time.Time) (UpdateFacts, update.AutoPlan, error) {
	a := g.current()
	out := UpdateFacts{Current: product.Version, Development: Development(), Setting: AutoUpdateSetting, AutomaticBlocked: autoBlocked()}
	if vals, err := a.Settings(); err == nil {
		out.Automatic = vals.Bool(AutoUpdateSetting)
	}
	r := g.top().release.Load()
	if r == nil {
		r = &update.Reading{}
	} else {
		out.CheckedAt, out.CheckError, out.Latest = &r.At, r.Error, r.Latest
	}
	out.UpdateAvailable = update.Newer(product.Version, out.Latest)
	var err error
	out.Progress, err = a.UpdateProgress(now)
	f := update.Facts{
		Now: now, Enabled: out.Automatic, Current: product.Version, Latest: r.Latest, Downloadable: r.Downloadable, Blocked: out.AutomaticBlocked,
		Installing: out.Progress.State == update.StateInstalling, Busy: running(g.runs(), now), When: words.Soon,
	}
	if p := out.Progress; p.State == update.StateFailed && p.StartedAt != nil {
		f.Failed, f.FailedAt = p.Tag, *cmp.Or(p.FinishedAt, p.StartedAt)
	}
	plan := update.Decide(f)
	out.Waiting = plan.Waiting
	return out, plan, err
}

func running(f *runstatus.Facts, now time.Time) string {
	for name, r := range f.Hooks {
		if run := r.LastRun; run != nil && run.Outcome == runstatus.OutcomeRunning && !runstatus.Stuck(*run, now) {
			return name + " is running"
		}
	}
	return ""
}
