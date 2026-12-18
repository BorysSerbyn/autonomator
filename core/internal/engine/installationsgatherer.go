package engine

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/serve"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type installationsReader struct{ ownedHook }

func (n *installationsReader) Problems() []problem.Problem {
	out := n.ownedHook.Problems()
	for i := range out {
		out[i].Severity = problem.Error
	}
	return out
}

func (g *graph) reload() error {
	_, err := g.loadAgain()
	return err
}

func (g *graph) loadAgain() (*App, error) {
	g.loading.Lock()
	defer g.loading.Unlock()
	was := g.current()
	a, err := Load(was.Layout.Config(), was.builtin, was.Plugins.Secrets)
	if err != nil {
		return nil, err
	}
	a.readSettings()
	a.graph = g
	g.on.Store(a)
	err = g.install()
	g.defineAll()
	g.forgetUnreached(g.reached())
	return a, err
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
	return nil, fmt.Errorf("nothing named %q is installed", name)
}

func (g *graph) installation(name string) (owner, Installation, error) {
	o, err := g.owner(name)
	if err != nil {
		return nil, nil, err
	}
	switch l := o.own().listed.Load(); {
	case l == nil:
		return nil, nil, fmt.Errorf("%s isn't loaded yet", name)
	case l.broken != nil:
		return nil, nil, *l.broken
	default:
		return o, l.x, nil
	}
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

func (g *graph) changed(ctx context.Context) error {
	g.judging.Lock()
	told := g.told
	g.judging.Unlock()
	if told == nil {
		return g.reload()
	}
	return told(ctx)
}
