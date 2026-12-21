package engine

import (
	"context"
	"reflect"
	"strings"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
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

const decidingUpdate = "decide when to update"

func decideUpdate(_ context.Context, a *App, d dispatch.Due) ([]Mutation, error) {
	_, plan, err := a.graph.updates(time.Now())
	if plan.Waiting != "" {
		d.Again(updateWaitsEvery)
	}
	if plan.Install == "" {
		return nil, err
	}
	return []Mutation{&updateRequested{Tag: plan.Install, At: time.Now()}}, err
}

type updateRequest struct {
	kindless
	made atomic.Pointer[updateRequested]
}

func (*updateRequest) Name() string                { return "update request" }
func (r *updateRequest) Key() string               { return r.Name() }
func (*updateRequest) Problems() []problem.Problem { return nil }

type updateRequested struct {
	Tag string
	At  time.Time
}

func (c *updateRequested) apply(g *graph) (effect, error) {
	r := &g.appUpdate().request
	r.made.Store(c)
	return changed(r), nil
}

func (n *appUpdate) requested() string {
	r, a := n.request.made.Load(), n.attempt.Load()
	if r == nil || a != nil && a.Recorded && !a.Progress.StartedAt.Before(r.At) {
		return ""
	}
	return r.Tag
}

func (n *appUpdate) install(a *App, d dispatch.Due) error {
	tag := n.requested()
	if tag == "" {
		return nil
	}
	logf("update: installing %s automatically (this is %s)", tag, product.Version)
	err := a.StartDetachedUpdate(tag, true)
	if err != nil {
		d.Again(updateWaitsEvery)
	}
	return err
}

type updateAsked struct{}

func (a *App) UpdateStatus() (UpdateFacts, error) { return answered[UpdateFacts](a, &updateAsked{}) }

func (*updateAsked) answer(_ context.Context, g *graph) (any, error) {
	facts, _, err := g.updates(time.Now())
	return facts, err
}

const (
	readingUpdate    = "read the update"
	rereadingUpdate  = "read the update again"
	updateReadEvery  = 30 * time.Second
	updateWaitsEvery = time.Minute
)

type appUpdate struct {
	kindless
	request   updateRequest
	installer *Actuator
	release   atomic.Pointer[update.Reading]
	attempt   atomic.Pointer[update.Attempt]
	took      atomic.Pointer[time.Time]
	updated   atomic.Pointer[runstatus.Updated]
}

func (n *appUpdate) Updated() *runstatus.Updated { return n.updated.Load() }

func (n *appUpdate) installedSince(p update.Progress) bool {
	took := n.took.Load()
	return p.Installed() && p.Detached && (took == nil || !took.Equal(*p.FinishedAt))
}

func (n *appUpdate) saved() any {
	if took := n.took.Load(); took != nil {
		return took
	}
	return nil
}

func (n *appUpdate) restore(s atomicfile.States, key string) error {
	took, err := atomicfile.Load[*time.Time](s, key)
	n.took.Store(took)
	return err
}

func (g *graph) appUpdate() *appUpdate {
	n, _ := known(g, &appUpdate{})
	return n
}

func (n *appUpdate) bring(g *graph) {
	n.installer = g.actuator("install updates", changeTo(&n.request), said.Text{}, func(_ context.Context, d dispatch.Due) error { return n.install(g.app, d) })
}

func (n *appUpdate) components() []hookOwner  { return []hookOwner{n.installer} }
func (n *appUpdate) Below() []statustree.Node { return brought(n.installer) }

func (*appUpdate) Name() string             { return "installed app" }
func (n *appUpdate) Key() string            { return n.Name() }
func (*appUpdate) Target() runstatus.Target { return runstatus.Target{Action: "show-updates"} }

func (n *appUpdate) Problems() []problem.Problem {
	if a := n.attempt.Load(); a != nil {
		if tag, why, _ := a.Failed(time.Now()); tag != "" && update.Newer(product.Version, tag) {
			return []problem.Problem{{What: said.T("the update to " + tag + " failed: " + why), Fix: said.T("try it again: `", said.Cmd("update"), "`"),
				Severity: problem.Attention, Opens: runstatus.Target{Action: "show-updates"}}}
		}
	}
	return nil
}

func readUpdate(_ context.Context, a *App, _ dispatch.Due) ([]Mutation, error) {
	attempt, err := a.readAttempt()
	if err != nil {
		return nil, err
	}
	return []Mutation{&updateRead{Attempt: attempt}}, nil
}

type updateRead struct{ Attempt update.Attempt }

func (c *updateRead) apply(g *graph) (effect, error) {
	n, p := g.appUpdate(), c.Attempt.Progress
	installed := n.installedSince(p)
	if installed {
		n.took.Store(p.FinishedAt)
		n.updated.Store(&runstatus.Updated{Tag: p.Tag, At: *p.FinishedAt, Automatic: p.Automatic, Text: product.Name + " updated to " + strings.TrimPrefix(p.Tag, "v")})
	}
	if was := n.attempt.Swap(&c.Attempt); was != nil && reflect.DeepEqual(*was, c.Attempt) && !installed {
		return effect{}, nil
	}
	return changed(n), nil
}

func watchingUpdate(l Layout) streams.Run {
	return ownStream("watch the update", watching(l.UpdateProgress()))
}

func (g *graph) updates(now time.Time) (UpdateFacts, update.AutoPlan, error) {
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
		Installing: out.Progress.State == update.StateInstalling || n.requested() != "", Busy: running(g.runs(), now), When: words.Soon,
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
