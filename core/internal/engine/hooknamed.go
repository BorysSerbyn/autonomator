package engine

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

func (g *graph) hookNamed(name string) (*Hook, error) {
	if h := g.hook(name); h != nil {
		return h, nil
	}
	x, err := g.automationNamed(name)
	if err != nil {
		return nil, err
	}
	return x.hook, nil
}

func (g *graph) hook(name string) *Hook {
	for _, h := range g.ownHooks() {
		if h.Name == name {
			return h
		}
	}
	if x, ok := known(g, &automation{Installed: Installed{store: Hooks, name: name}}); ok && x.hook.defined() {
		return x.hook
	}
	return nil
}

func (g *graph) ownHooks() []*Hook {
	var out []*Hook
	for _, n := range g.hookOwners() {
		out = append(out, n.ownHooks()...)
	}
	return out
}

func (g *graph) ownerOf(h *Hook) hookOwner {
	for _, n := range g.hookOwners() {
		if slices.Contains(n.ownHooks(), h) {
			return n
		}
	}
	return nil
}

func hooksOf(n statustree.Node) []*Hook {
	var out []*Hook
	if x, ok := n.(*automation); ok {
		out = append(out, x.hook)
	}
	if o, ok := n.(hookOwner); ok {
		out = append(out, o.ownHooks()...)
	}
	return out
}

func (g *graph) allHooks() []*Hook {
	var out []*Hook
	for _, n := range allKept[statustree.Node](g) {
		out = append(out, hooksOf(n)...)
	}
	for _, n := range allKept[bringsComponents](g) {
		for _, c := range n.components() {
			out = append(out, c.ownHooks()...)
		}
	}
	return out
}

func (g *graph) hooksNamed() map[string]*Hook {
	out := map[string]*Hook{}
	for _, h := range g.allHooks() {
		out[h.Name] = h
	}
	return out
}

func (g *graph) hookOwners() []hookOwner {
	out := allKept[hookOwner](g)
	for _, n := range allKept[bringsComponents](g) {
		out = append(out, n.components()...)
	}
	return out
}
