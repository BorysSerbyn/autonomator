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

type kindCheck[T Node] struct {
	nodes func() []T
	check func(ctx context.Context, a *App, n T) error
	kept  func(n T) bool
	g     *graph
}

func (g *graph) gathering(l Layout, load func() error) *graph {
	checking := func(what string, d time.Duration, action Runner) *Hook { return every("check "+what, d, action) }
	top := g.top()
	watching := watchingInstallations(l)
	top.streams = []streams.Run{watching}
	app := func() []*appNode { return []*appNode{g.top()} }
	top.owned = []hookOwner{
		newGatherer(newHook(readingInstallations, Trigger{On: &hooks.On{Stream: watching.Stream.Name}, Trigger: occurrence.Trigger{Staleness: dispatch.NeverStale, Batch: true}}, task(func(context.Context, *App) error { return load() }), false)),
		newGatherer(checking("sign-ins", time.Minute, &kindCheck[*SignIn]{nodes: func() []*SignIn { return allKept[*SignIn](g) }, check: readSignIn, g: g})),
		newGatherer(every(checkingPermissions, time.Minute, task(func(context.Context, *App) error { g.checkPermissions(); return nil }))),
		newGatherer(checking("the apps streams need", time.Minute, &kindCheck[*ExternalApp]{nodes: func() []*ExternalApp { return allKept[*ExternalApp](g) }, check: readAppRunning, g: g})),
		newGatherer(checking("MCP servers", time.Minute, &kindCheck[*Plugin]{nodes: func() []*Plugin { return allKept[*Plugin](g) }, check: reachPlugin, kept: reachKept, g: g})),
		newGatherer(checking("the backend", time.Minute, &kindCheck[*appNode]{nodes: app, check: readBackend, g: g})),
		newGatherer(checking("the data folder", 5*time.Minute, &kindCheck[*appNode]{nodes: app, check: readDataFolder, g: g})),
		newGatherer(checking("plan usage", 5*time.Minute, &kindCheck[*appNode]{nodes: app, check: readUsage, g: g})),
		newGatherer(every(readingMCPConnection, 5*time.Minute, task(func(ctx context.Context, a *App) error { return g.mcpConnection().read(ctx, a) }))),
		newGatherer(checking("the SSH agent", 5*time.Minute, task(func(context.Context, *App) error { g.readSSHAgent(); return nil }))),
		newGatherer(every(readingLoginPath, time.Hour, task(readLoginPath))),
		newGatherer(newHook(readingRuns, Trigger{On: &hooks.On{Stream: readingInstallations}, Trigger: occurrence.Trigger{Staleness: dispatch.NeverStale, Batch: true}}, task(readRuns), false)),
		newGatherer(every(readingRelease, time.Hour, &kindCheck[*appNode]{nodes: app, check: readRelease, g: g})),
	}
	return g
}

func (gt *kindCheck[T]) Missed(*App, dispatch.Due, time.Duration) {}

func (gt *kindCheck[T]) Run(ctx context.Context, _ *App, d dispatch.Due, note func(runstatus.Run)) {
	started, a := time.Now(), gt.g.current()
	err := gt.gather(ctx, a, d.Occurrence.Origin() != occurrence.Manual)
	if now := gt.g.current(); now != a && ctx.Err() == nil {
		err = gt.gather(ctx, now, d.Occurrence.Origin() != occurrence.Manual)
	}
	note(runOutcome(started, time.Now(), nil, err))
}

func (gt *kindCheck[T]) gather(ctx context.Context, a *App, scheduled bool) error {
	nodes := slices.DeleteFunc(gt.nodes(), func(n T) bool { return scheduled && gt.kept != nil && gt.kept(n) })
	slices.SortFunc(nodes, func(m, n T) int { return strings.Compare(m.Name(), n.Name()) })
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
