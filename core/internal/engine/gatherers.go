package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func (g *graph) gatheringHooks() []*Hook {
	var out []*Hook
	for _, n := range installed[*gatherer](g) {
		out = append(out, n.hook)
	}
	return out
}

func (g *graph) holdGatherers() {
	for _, n := range allKept[*gatherer](g) {
		g.hold(n)
	}
}

const (
	readingInstallations = "read the installations"
	readingRuns          = "read the runs"
	readingStreams       = "read the streams"
	readingClock         = "read the clock"
	readingLoginPath     = "read the login shell's PATH"
	readingWakes         = "read the wakes"
	checkingPermissions  = "check permissions"
	checkingSignIns      = "check sign-ins"
	checkingMCPServers   = "check MCP servers"
	offeringTools        = "read the tools servers offer"
	checkingBackend      = "check the backend"
	checkingDataFolder   = "check the data folder"
)

type kindCheck[T statustree.Node] struct {
	nodes func() []T
	check func(ctx context.Context, a *App, n T) error
	kept  func(n T) bool
}

const askedCheck = "check.asked"

func (g *graph) gathering(l Layout, load func() error, changes func() <-chan struct{}) *graph {
	checking := func(what string, d time.Duration, action Runner) *Hook { return every("check "+what, d, action) }
	top := g.top()
	watching, updateWatch, wakes, requests := watchingInstallations(l), watchingUpdate(l), watchingWakes(), ownStream(followingRequests, g.followRequests(changes))
	top.streams = []streams.Run{watching, updateWatch, wakes, requests}
	for _, n := range []*gatherer{
		{appsOwn: appsOwn{newHook(readingInstallations, onStream(watching.Stream.Name), task(func(context.Context, *App) error { return load() }), false)}, severity: problem.Error},
		newGatherer(newHook(readingWakes, onStream(wakes.Stream.Name), wakeHeard{}, false)),
		newGatherer(every(checkingSignIns, time.Minute, &kindCheck[*SignIn]{nodes: func() []*SignIn { return allKept[*SignIn](g) }, check: readSignIn})),
		newGatherer(newHook(checkingPermissions, onStreamAndEvery(requests.Stream.Name, time.Minute), task(checkPermissions), false)),
		newGatherer(every(checkingApps, appsEvery, &kindCheck[*ExternalApp]{nodes: func() []*ExternalApp { return allKept[*ExternalApp](g) }, check: readApp})),
		newGatherer(newHook(offeringTools, onStream(checkingMCPServers), task(readOfferedTools), false)),
		newGatherer(every(checkingMCPServers, time.Minute, &kindCheck[*Plugin]{nodes: func() []*Plugin { return allKept[*Plugin](g) }, check: reachPlugin, kept: reachKept})),
		newGatherer(every(readingStreams, clock.TickInterval, task(readStreams))),
		newGatherer(every(readingClock, clock.TickInterval, task(readClock))),
		newGatherer(every(checkingBackend, time.Minute, task(readBackend))),
		newGatherer(every(checkingDataFolder, 5*time.Minute, task(readDataFolder))),
		newGatherer(every(checkingUsage, 5*time.Minute, task(readUsage))),
		newGatherer(every(readingMCPConnection, 5*time.Minute, task(func(ctx context.Context, a *App) error { return g.mcpConnection().read(ctx, a) }))),
		newGatherer(checking("the SSH agent", 5*time.Minute, task(func(context.Context, *App) error { g.readSSHAgent(); return nil }))),
		newGatherer(every(readingLoginPath, time.Hour, task(readLoginPath))),
		newGatherer(newHook(readingRuns, onStream(readingInstallations), task(readRuns), false)),
		newGatherer(every(readingRelease, time.Hour, task(readRelease))),
		newGatherer(newHook(readingUpdate, onStreamAndEvery(updateWatch.Stream.Name, updateReadEvery), task(readUpdate), false)),
	} {
		g.hold(n)
	}
	return g
}

func readStreams(_ context.Context, a *App) error {
	g, states := a.graph, a.StreamStates()
	for _, s := range installed[*Stream](g) {
		var failing *said.Text
		if st := states[s.name]; st != nil && a.streamHeld(s) == "" {
			f := st.Failing()
			failing = &f
		}
		s.failing.Store(failing)
	}
	own := map[string]said.Text{}
	for _, r := range g.ownStreams() {
		if st := states[r.Stream.Name]; st != nil && !st.Failing().IsZero() {
			own[doing(r.Stream)] = st.Failing()
		}
	}
	g.top().failing.Store(&own)
	if r := g.streams.Load(); r != nil {
		g.top().saving(savingStreams, r.Unsaved())
	}
	return nil
}

func (gt *kindCheck[T]) Missed(*App, dispatch.Due, time.Duration) {}

func (gt *kindCheck[T]) Run(ctx context.Context, a *App, d dispatch.Due, note func(runstatus.Run)) {
	started := time.Now()
	err := gt.gather(ctx, a, d.Occurrence.Origin() != occurrence.Manual, asked(d.Occurrence))
	note(runOutcome(started, time.Now(), nil, err))
}

func asked(occ occurrence.Actual) []string {
	evs := occ.Observed()
	if len(evs) == 0 || len(evs) != occ.Len() {
		return nil
	}
	names := make([]string, len(evs))
	for i, ev := range evs {
		names[i] = ev.ID
	}
	return names
}

func (gt *kindCheck[T]) gather(ctx context.Context, a *App, scheduled bool, only []string) error {
	nodes := slices.DeleteFunc(gt.nodes(), func(n T) bool {
		return scheduled && gt.kept != nil && gt.kept(n) || only != nil && !slices.Contains(only, n.Name())
	})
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

func readApp(ctx context.Context, a *App, o *ExternalApp) error {
	var running *bool
	d, err := a.FindExternalApp(o.name)
	if err == nil && (a.keptOpen(o) || o.streamsNeed()) && len(a.heldBy(o.name)) == 0 && a.appScriptsTrusted(d) == nil {
		r, err := a.running.Check(ctx, d)
		if err != nil {
			return err
		}
		running = &r
	}
	return a.change(&appRead{Name: o.name, Running: running})
}
