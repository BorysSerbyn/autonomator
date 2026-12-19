package engine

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
	for _, n := range g.top().gatherers {
		out = append(out, n.hook)
	}
	for _, n := range allKept[hookOwner](g) {
		out = append(out, n.ownHooks()...)
	}
	return out
}
