package engine

import "fmt"

func (g *graph) hookNamed(name string) (*Hook, error) {
	if h := g.hook(name); h != nil {
		return h, nil
	}
	return nil, fmt.Errorf("nothing named %q is installed", name)
}

func (g *graph) hook(name string) *Hook {
	if h := g.ownHook(name); h != nil {
		return h
	}
	if x := g.automation(name); x != nil {
		return x.hook
	}
	return nil
}

func (g *graph) ownHook(name string) *Hook {
	for _, n := range g.exists.All() {
		if n, ok := n.(ownsHooks); ok {
			if h := n.ownHook(name); h != nil {
				return h
			}
		}
	}
	return nil
}

func (g *graph) ownHooks() []*Hook {
	var out []*Hook
	for _, n := range all[ownsHooks](g) {
		out = append(out, n.ownHooks()...)
	}
	return out
}
