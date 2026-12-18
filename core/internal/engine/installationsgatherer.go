package engine

import (
	"fmt"
	"os"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/serve"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

var alwaysHeld, definedOnLoad []func(g *graph)

var alwaysReached []func(a *App) Dependencies

func (g *graph) load(a *App) *graph {
	g.loading.Lock()
	defer g.loading.Unlock()
	if was := g.on.Swap(a); was != nil && was != a {
		was.forgetReading()
	}
	g.install()
	for _, define := range definedOnLoad {
		define(g)
	}
	g.refill()
	g.forgetUnreached(g.reached())
	return g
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
	for _, more := range alwaysReached {
		ds = append(ds, more(a)...)
	}
	out := map[string]bool{}
	for _, n := range ds.walk(a) {
		g.object(n.Dependency)
		out[objectKey(n.Dependency)] = true
	}
	return out
}

func (g *graph) install() {
	g.mu.Lock()
	g.installing = map[string]bool{}
	g.mu.Unlock()
	defer func() {
		g.mu.Lock()
		g.installed, g.installing = g.installing, nil
		g.mu.Unlock()
	}()
	for _, held := range alwaysHeld {
		held(g)
	}
	for _, s := range stores {
		all, broken, err := g.current().installed(s)
		if err != nil {
			logf("%s: %v", s.Name(), err)
		}
		for _, x := range all {
			s.holder(g, x.Name())
		}
		for _, b := range broken {
			s.holder(g, b.Name)
		}
	}
}

func (g *graph) owner(name string) (owner, error) {
	s := g.current().storeHaving(name)
	if s == nil {
		a := g.current()
		a.forgetReading()
		g.loading.Lock()
		g.install()
		g.loading.Unlock()
		s = a.storeHaving(name)
	}
	if s == nil {
		return nil, fmt.Errorf("nothing named %q is installed", name)
	}
	return s.holder(g, name), nil
}

func (g *graph) owners() []owner {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []owner
	for key, n := range g.kept {
		if o, ok := n.(owner); ok && g.installed[key] {
			out = append(out, o)
		}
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
