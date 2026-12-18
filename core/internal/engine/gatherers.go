package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func newGatherer(h *Hook) *ownedHook { return &ownedHook{hook: h, gathers: true} }

func (top *appNode) gatheringHooks() []*Hook {
	var out []*Hook
	for _, n := range top.owned {
		if g, ok := n.(*ownedHook); ok && g.gathers {
			out = append(out, g.hook)
		}
	}
	return out
}

const (
	readingInstallations = "read the installations"
	readingRuns          = "read the runs"
	readingLoginPath     = "read the login shell's PATH"
	checkingPermissions  = "check permissions"
)

type kindCheck struct {
	nodes func() []Node
	check func(ctx context.Context, a *App, n Node) error
	kept  func(n Node) bool
	g     *graph
}

func (g *graph) gathering(l Layout, load func() error) *graph {
	checking := func(what string, d time.Duration, action Runner) *Hook { return every("check "+what, d, action) }
	top := g.top()
	watching := watchingInstallations(l)
	top.streams = []streams.Run{watching}
	kind := func(k string) func() []Node { return func() []Node { return g.of(k) } }
	app := func() []Node { return []Node{g.top()} }
	top.owned = []hookOwner{
		newGatherer(newHook(readingInstallations, Trigger{On: &hooks.On{Stream: watching.Stream.Name}, Trigger: occurrence.Trigger{Staleness: dispatch.NeverStale, Batch: true}}, task(func(context.Context, *App) error { return load() }), false)),
		newGatherer(checking("sign-ins", time.Minute, &kindCheck{nodes: kind(SignIn{}.called()), check: readSignIn, g: g})),
		newGatherer(every(checkingPermissions, time.Minute, task(func(context.Context, *App) error { g.checkPermissions(); return nil }))),
		newGatherer(checking("the apps streams need", time.Minute, &kindCheck{nodes: kind(ExternalApp{}.called()), check: readAppRunning, g: g})),
		newGatherer(checking("MCP servers", time.Minute, &kindCheck{nodes: kind(Plugin{}.called()), check: reachPlugin, kept: reachKept, g: g})),
		newGatherer(checking("the backend", time.Minute, &kindCheck{nodes: app, check: readBackend, g: g})),
		newGatherer(checking("the data folder", 5*time.Minute, &kindCheck{nodes: app, check: readDataFolder, g: g})),
		newGatherer(checking("plan usage", 5*time.Minute, &kindCheck{nodes: app, check: readUsage, g: g})),
		newGatherer(every(readingMCPConnection, 5*time.Minute, task(func(ctx context.Context, a *App) error { return g.mcpConnection().read(ctx, a) }))),
		newGatherer(checking("the SSH agent", 5*time.Minute, task(func(context.Context, *App) error { g.readSSHAgent(); return nil }))),
		newGatherer(every(readingLoginPath, time.Hour, task(readLoginPath))),
		newGatherer(newHook(readingRuns, Trigger{On: &hooks.On{Stream: readingInstallations}, Trigger: occurrence.Trigger{Staleness: dispatch.NeverStale, Batch: true}}, task(readRuns), false)),
		newGatherer(every(readingRelease, time.Hour, &kindCheck{nodes: app, check: readRelease, g: g})),
	}
	return g
}

func (gt *kindCheck) Missed(*App, dispatch.Due, time.Duration) {}

func (gt *kindCheck) Run(ctx context.Context, _ *App, d dispatch.Due, note func(runstatus.Run)) {
	started, a := time.Now(), gt.g.current()
	err := gt.gather(ctx, a, d.Occurrence.Origin() != occurrence.Manual)
	if now := gt.g.current(); now != a && ctx.Err() == nil {
		err = gt.gather(ctx, now, d.Occurrence.Origin() != occurrence.Manual)
	}
	note(runOutcome(started, time.Now(), nil, err))
}

func (gt *kindCheck) gather(ctx context.Context, a *App, scheduled bool) error {
	nodes := slices.DeleteFunc(gt.nodes(), func(n Node) bool { return scheduled && gt.kept != nil && gt.kept(n) })
	slices.SortFunc(nodes, func(m, n Node) int { return strings.Compare(m.Name(), n.Name()) })
	couldnt := make([]string, len(nodes))
	var wg sync.WaitGroup
	for i, n := range nodes {
		wg.Go(func() {
			if err := gt.check(ctx, a, n); err != nil {
				couldnt[i] = strings.TrimPrefix(n.Name()+": ", ": ") + err.Error()
			}
		})
	}
	wg.Wait()
	if couldnt = slices.DeleteFunc(couldnt, func(s string) bool { return s == "" }); len(couldnt) > 0 {
		return errors.New(strings.Join(couldnt, "; "))
	}
	return nil
}
