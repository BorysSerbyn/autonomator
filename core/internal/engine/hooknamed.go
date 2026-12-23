package engine

import (
	"fmt"
	"slices"
)

func (g *graph) hookNamed(name string) (*Hook, error) {
	if h := g.hook(name); h != nil {
		return h, nil
	}
	return nil, fmt.Errorf("nothing named %q is installed", name)
}

func (g *graph) hook(name string) *Hook {
	for _, h := range g.ownHooks() {
		if h.Name == name {
			return h
		}
	}
	if x := g.automation(name); x != nil {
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

func (g *graph) hookOwners() []hookOwner {
	out := allKept[hookOwner](g)
	for _, n := range allKept[bringsElements](g) {
		for _, e := range n.elements() {
			out = append(out, e)
		}
	}
	return out
}
