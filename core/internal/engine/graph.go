package engine

import (
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type judgement struct {
	top     *appNode
	entries map[Node][]runstatus.Entry
	remotes map[Node]runstatus.Remote
}

func (g *graph) judgement(now time.Time) judgement {
	j := judgement{top: g.top(), entries: map[Node][]runstatus.Entry{}, remotes: map[Node]runstatus.Remote{}}
	var below []Node
	for _, rd := range g.assessed() {
		below = append(below, rd.node)
		j.entries[rd.node] = []runstatus.Entry{rd.entry(now)}
	}
	for _, n := range j.top.owned {
		below = append(below, n)
	}
	for _, name := range g.closedApps() {
		below = append(below, g.object(ExternalApp{name}))
	}
	for _, n := range installed[*remoteNode](g) {
		below = append(below, n)
		f := n.followed()
		j.remotes[n] = f.Remote
		if f.Status != nil {
			for _, e := range f.Status.Entries {
				j.entries[n] = append(j.entries[n], e.OnRemote(f.Name, f.State == runstatus.RemoteConnected))
			}
		}
	}
	j.top.below = below
	return j
}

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
	g.mu.Lock()
	defer g.mu.Unlock()
	if x, ok := g.kept[automationKey(name)].(*automation); ok && x.hook.defined() {
		return x.hook
	}
	return nil
}

func (g *graph) ownStreams() []streams.Run {
	out := slices.Clone(g.top().streams)
	for _, n := range installed[*remoteNode](g) {
		out = append(out, n.stream)
	}
	return out
}

func (g *graph) ownHooks() []*Hook {
	var out []*Hook
	for _, n := range g.top().owned {
		out = append(out, n.ownHook())
	}
	for _, n := range installed[*remoteNode](g) {
		out = append(out, n.hook)
	}
	return out
}
