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
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func (g *graph) sensorHooks() []*Hook {
	var out []*Hook
	for _, n := range installed[*Sensor](g) {
		out = append(out, n.hook)
	}
	return out
}

func (g *graph) holdComponents(definitions) {
	for _, n := range g.components {
		g.hold(n)
	}
}

const (
	readingLoginPath    = "read the login shell's PATH"
	readingWakes        = "read the wakes"
	checkingPermissions = "check permissions"
	checkingAsked       = "check a permission asked for"
	checkingSignIns     = "check sign-ins"
	checkingMCPServers  = "check MCP servers"
	checkingBackend     = "check the backend"
	recheckingBackend   = "check the backend as the files change"
	checkingDataFolder  = "check the data folder"
	pruningHistory      = "prune history"
)

type kindCheck[T statustree.Node] struct {
	nodes func() []T
	check func(ctx context.Context, a *App, n T, scheduled bool) (Mutation, error)
}

const askedCheck = "check.asked"

func (g *graph) sensing(l Layout, changes func() <-chan struct{}) *graph {
	watching, updateWatch, wakes, requests := watchingInstallations(l), watchingUpdate(l), watchingWakes(), ownStream(followingRequests, g.followRequests(changes))
	g.ownRuns = []streams.Run{watching, updateWatch, wakes, requests}
	signIns := &kindCheck[*SignIn]{nodes: func() []*SignIn { return allKept[*SignIn](g) }, check: readSignIn}
	apps := &kindCheck[*ExternalApp]{nodes: func() []*ExternalApp { return allKept[*ExternalApp](g) }, check: readApp}
	servers := &kindCheck[*Plugin]{nodes: func() []*Plugin { return allKept[*Plugin](g) }, check: reachPlugin}
	g.components = []statustree.Node{
		g.sensor(noticingFiles, onStream(watching.Stream.Name), noticeFiles),
		g.sensor(matchingInstalls, onStream(watching.Stream.Name), matchInstalls),
		g.holder(),
		g.sensor(readingWakes, onStream(wakes.Stream.Name), readWakes),
		g.sensor(checkingSignIns, every(time.Minute), signIns.sense),
		g.sensor(checkingPermissions, every(time.Minute), checkPermissions),
		g.sensor(checkingAsked, onStream(requests.Stream.Name), checkPermissions),
		g.sensor(checkingApps, every(appsEvery), apps.sense),
		g.sensor(checkingMCPServers, every(time.Minute), func(ctx context.Context, a *App, d dispatch.Due) ([]Mutation, error) {
			ms, err := servers.sense(ctx, a, d)
			return append(ms, &toolsOffered{}), err
		}),
		g.sensor(checkingBackend, every(time.Minute), readBackend),
		g.sensor(recheckingBackend, changeTo(&appNode{}), readBackend),
		g.sensor(checkingDataFolder, every(5*time.Minute), readDataFolder),
		g.sensor(checkingUsage, every(clock.TickInterval), readUsage),
		g.sensor(readingMCPEndpoint, every(clock.TickInterval), readMCPEndpoint),
		g.sensor(readingLoginPath, every(time.Hour), readLoginPath),
		g.sensor(readingRelease, every(time.Hour), readRelease),
		g.sensor(readingUpdate, onStream(updateWatch.Stream.Name), readUpdate),
		g.sensor(rereadingUpdate, every(updateReadEvery), readUpdate),
		g.controller(pruningHistory, every(time.Hour), func(ctx context.Context, d dispatch.Due, submit func(Changes) error) error {
			ms, err := pruneHistory(ctx, g.app, d)
			return errors.Join(err, submit(Changes{Mutations: ms}))
		}),
		g.sensor(readingPings, every(time.Second), readPings),
	}
	g.holdComponents(definitions{})
	return g
}

func (gt *kindCheck[T]) sense(ctx context.Context, a *App, d dispatch.Due) ([]Mutation, error) {
	scheduled, only := d.Occurrence.Origin() != occurrence.Manual, asked(d.Occurrence)
	nodes := slices.DeleteFunc(gt.nodes(), func(n T) bool { return only != nil && !slices.Contains(only, n.Name()) })
	slices.SortFunc(nodes, func(m, n T) int { return strings.Compare(m.Name(), n.Name()) })
	found, couldnt := make([]Mutation, len(nodes)), make([]string, len(nodes))
	var wg sync.WaitGroup
	for i, n := range nodes {
		wg.Go(func() {
			var err error
			if found[i], err = gt.check(ctx, a, n, scheduled); err != nil {
				couldnt[i] = strings.TrimPrefix(n.Name()+": ", ": ") + err.Error()
			}
		})
	}
	wg.Wait()
	found = slices.DeleteFunc(found, func(m Mutation) bool { return m == nil })
	if couldnt = slices.DeleteFunc(couldnt, func(s string) bool { return s == "" }); len(couldnt) > 0 {
		return found, errors.New(strings.Join(couldnt, "; "))
	}
	return found, nil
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

func readApp(ctx context.Context, a *App, o *ExternalApp, scheduled bool) (Mutation, error) {
	var running *bool
	d, err := a.FindExternalApp(o.name)
	if err == nil && (!scheduled || o.watched(a)) && a.appScriptsTrusted(d) == nil {
		r, err := o.checks.Check(ctx, d)
		if err != nil {
			return nil, err
		}
		running = &r
	}
	return &appRead{Name: o.name, Running: running}, nil
}

func readDataFolder(_ context.Context, a *App, _ dispatch.Due) ([]Mutation, error) {
	n := a.graph.dataFolder()
	return []Mutation{foundOn(n, &n.reading, folderReading{migration: a.MigrationProblem(), leftAsIs: a.Layout.LeftAsIs(), setAside: a.Layout.setAsideKept(), secrets: a.SecretsProblems()})}, nil
}
