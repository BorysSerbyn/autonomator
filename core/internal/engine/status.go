package engine

import (
	"fmt"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type StatusQuery struct {
	Head   string           `json:"head,omitempty"`
	Detail runstatus.Detail `json:"detail,omitempty"`
	Check  bool             `json:"check,omitempty"`
	Own    bool             `json:"own,omitempty"`
}

func (v StatusQuery) normal() StatusQuery {
	if v.Detail == "" {
		v.Detail = runstatus.DetailProblems
	}
	return v
}

func (v StatusQuery) whole() bool {
	return v.Head == "" && v.normal().Detail == runstatus.DetailProblems && !v.Own
}

func (g *graph) status(now time.Time, v StatusQuery) (s *runstatus.Status, err error) {
	err = g.judged(now, v.Own, func(t statustree.Tree) error {
		if s = t.Status(v.Head, v.Detail); s == nil {
			return fmt.Errorf("nothing called %s is in the status", v.Head)
		}
		return nil
	})
	return s, err
}

func (g *graph) judged(now time.Time, own bool, use func(statustree.Tree) error) error {
	g.judging.Lock()
	defer g.judging.Unlock()
	return use(g.tree(now, own))
}

func (g *graph) tree(now time.Time, own bool) statustree.Tree {
	top := g.top()
	t := statustree.Tree{Top: top, Entries: map[statustree.Node][]runstatus.Entry{}, Remotes: map[statustree.Node]runstatus.Remote{},
		Waiting: len(top.read().Waiting()), Gathering: slices.ContainsFunc(top.owned, hookOwner.unread)}
	var below []statustree.Node
	for _, rd := range g.assessed() {
		below = append(below, rd.node)
		t.Entries[rd.node] = []runstatus.Entry{rd.entry(now)}
	}
	for _, n := range top.owned {
		below = append(below, n)
	}
	for _, e := range g.closedApps() {
		below = append(below, e)
	}
	remotes := installed[*remoteNode](g)
	if own {
		remotes = nil
	}
	for _, n := range remotes {
		below = append(below, n)
		f := n.followed()
		t.Remotes[n] = f.Remote
		if f.Status != nil {
			for _, e := range f.Status.Entries {
				t.Entries[n] = append(t.Entries[n], e.OnRemote(f.Name, f.State == runstatus.RemoteConnected))
			}
		}
	}
	top.below = below
	return t
}
