package engine

import (
	"fmt"
	"os"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/serve"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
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
	err = g.install()
	g.defineAll()
	g.forgetUnreached(g.reached())
	return err
}

func (g *graph) loadAgain() error {
	return g.reload(func() (*App, error) {
		a := g.current()
		b, err := Load(a.Layout.Config(), a.builtin, a.Plugins.Secrets)
		if err == nil {
			b.read()
		}
		return b, err
	})
}

func (g *graph) reached() map[string]bool {
	out := map[string]bool{}
	var heads []edge
	for _, n := range installed[linked](g) {
		heads = append(heads, n.edges()...)
	}
	for _, n := range needsOf(heads) {
		out[n.to.Key()] = true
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

func (g *graph) owner(name string) (owner, error) {
	if o := g.installedOwner(name); o != nil {
		return o, nil
	}
	_ = g.loadAgain()
	if o := g.installedOwner(name); o != nil {
		return o, nil
	}
	return nil, fmt.Errorf("nothing named %q is installed", name)
}

func (g *graph) trustRecord(name string) *trust.Record {
	if o := g.installedOwner(name); o != nil {
		return o.own().trusted.Load()
	}
	return nil
}

func (g *graph) installedOwner(name string) owner {
	for _, o := range installed[owner](g) {
		if o.Name() == name {
			return o
		}
	}
	return nil
}
