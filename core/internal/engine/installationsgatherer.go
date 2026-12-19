package engine

import (
	"context"
	"fmt"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"

	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

func (g *graph) reload() error {
	g.loading.Lock()
	defer g.loading.Unlock()
	d, err := g.app.definitions()
	g.config().read(err)
	if err != nil {
		return nil
	}
	err = g.installWith(d)
	g.defineAll()
	g.forgetUnreached(g.reached())
	return err
}

func (g *graph) reached() map[string]bool {
	out := map[string]bool{}
	var heads []edge
	for _, n := range installed[linked](g) {
		heads = append(heads, n.edges()...)
	}
	for _, n := range needsOf(heads) {
		out[statustree.Key(n.to)] = true
	}
	return out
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
