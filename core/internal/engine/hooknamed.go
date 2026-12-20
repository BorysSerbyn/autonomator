package engine

import (
	"encoding/json"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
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
	if x, ok := known(g, &automation{name: name}); ok && x.hook.defined() {
		return x.hook
	}
	return nil
}

func (g *graph) ownHooks() []*Hook {
	var out []*Hook
	for _, n := range allKept[hookOwner](g) {
		out = append(out, n.ownHooks()...)
	}
	return out
}

func (g *graph) ownerOf(h *Hook) hookOwner {
	for _, n := range allKept[hookOwner](g) {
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
	return out
}

func (g *graph) hooksNamed() map[string]*Hook {
	out := map[string]*Hook{}
	for _, h := range g.allHooks() {
		out[h.Name] = h
	}
	return out
}

func (g *graph) mark(name string, m clock.Marks) error { return g.markOn(g.hook(name), name, m) }

func (g *graph) markOn(h *Hook, name string, m clock.Marks) error {
	if h != nil {
		h.marks.Store(&m)
	}
	return g.edit(hookKey(name), func(json.RawMessage) (json.RawMessage, error) { return json.Marshal(m) })
}
