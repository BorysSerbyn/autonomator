package engine

import (
	"context"
	"os"
	"strings"
	"sync"

	"github.com/BorysSerbyn/autonomator/core/serve"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func (g *graph) load(a *App) *graph {
	_ = g.reload(func() (*App, error) { return a, nil })
	return g
}

func (g *graph) reload(next func() (*App, error)) error {
	g.loading.Lock()
	defer g.loading.Unlock()
	a, err := next()
	if err != nil {
		return err
	}
	a.graph = g
	if was := g.on.Swap(a); was != nil && was != a {
		was.forgetReading()
	}
	g.install()
	g.defineAll()
	g.refill()
	g.forgetUnreached(g.reached())
	return nil
}

func (g *graph) reached() map[string]bool {
	a := g.current()
	var ds Dependencies
	for _, s := range stores {
		all, _, _ := a.installed(s)
		for _, x := range all {
			ds = append(ds, x.Dependencies(a)...)
		}
	}
	ds = append(ds, everySignIn(a)...)
	out := map[string]bool{}
	for _, n := range ds.needs(a) {
		g.object(n.Dependency)
		out[objectKey(n.Dependency)] = true
	}
	return out
}

const WatchCommand = "watch"

func watchingInstallations(l Layout) streams.Run {
	args := []string{WatchCommand, l.Config(), l.Plugins()}
	for _, s := range stores {
		args = append(args, s.folder(l))
	}
	return ownStream(l, "watch the installations", args...)
}

func ownStream(l Layout, name string, args ...string) streams.Run {
	exe, err := os.Executable()
	s := streams.Stream{Name: name, Mode: streams.ModeLive, Program: programs.Program{Executable: exe, Args: args}, LineCap: serve.MaxMessage}
	return streams.Run{Stream: s, Key: strings.Join(args, "\x00"), Invoke: func() (programs.Invocation, error) {
		return programs.Invocation{Executable: exe, Args: args, Dir: l.Data(), Env: os.Environ(), Log: logWriter{"stream " + name}}, err
	}}
}

var owned sync.Map

func (a *App) OwnState() {
	if a.graph != nil {
		return
	}
	if g, ok := owned.Load(a.Layout.Data()); ok {
		a.graph = g.(*graph)
		return
	}
	a.graph = graphFrom(a)
	a.graph.load(a)
	owned.Store(a.Layout.Data(), a.graph)
}

func readDataFolder(_ context.Context, a *App, n Node) error {
	n.(*appNode).folder.Store(&folderReading{migration: a.MigrationProblem(), leftAsIs: a.Layout.LeftAsIs(), secrets: a.SecretsProblems()})
	return nil
}
