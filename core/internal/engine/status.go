package engine

import (
	"fmt"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type StatusQuery struct {
	Head   string           `json:"head,omitempty"`
	Detail runstatus.Detail `json:"detail,omitempty"`
	Check  bool             `json:"check,omitempty"`
}

func (v StatusQuery) normal() StatusQuery {
	if v.Detail == "" {
		v.Detail = runstatus.DetailProblems
	}
	return v
}

func (v StatusQuery) whole() bool {
	return v.Head == "" && v.normal().Detail == runstatus.DetailProblems
}

func (g *graph) status(now time.Time, v StatusQuery) (s *runstatus.Status, err error) {
	err = g.judged(now, func(j judgement) error {
		head := j.find(v.Head)
		if head == nil {
			return fmt.Errorf("nothing called %s is in the status", v.Head)
		}
		s = j.status(head)
		if v.Detail == runstatus.DetailAll {
			s.Nodes = j.nodes(head)
		}
		return nil
	})
	return s, err
}

func (g *graph) judged(now time.Time, use func(judgement) error) error {
	g.judging.Lock()
	defer g.judging.Unlock()
	return use(g.judgement(now))
}

func (j judgement) status(head Node) *runstatus.Status {
	s := statusSaying(problemsBelow(head))
	walk([]Node{head}, func(n Node) bool {
		s.Entries = append(s.Entries, j.entries[n]...)
		if r, ok := j.remotes[n]; ok {
			s.Remotes = append(s.Remotes, r)
		}
		return true
	})
	if head == Node(j.top) {
		s.PendingAcknowledgements = len(j.top.read().Waiting())
		for n := range j.remotes {
			if r, ok := n.(*remoteNode); ok {
				s.PendingAcknowledgements += len(r.notes().Waiting())
			}
		}
	}
	return s
}

func (j judgement) find(name string) Node {
	if name == "" {
		return j.top
	}
	var found Node
	walk([]Node{j.top}, func(n Node) bool {
		if found == nil && (n.Name() == name || n.Key() == name) {
			found = n
		}
		return found == nil
	})
	return found
}

func (j judgement) nodes(head Node) []runstatus.Node {
	var out []runstatus.Node
	settled := !slices.ContainsFunc(j.top.owned, hookOwner.unread)
	walk([]Node{head}, func(n Node) bool {
		h, _ := n.(held)
		node := runstatus.Node{Key: n.Key(), Name: n.Name(), Held: !settled || h != nil && h.held(), Notifies: notifies(n), Target: n.Target()}
		for _, p := range n.Problems() {
			p.On = n
			node.Problems = append(node.Problems, reasonOf(p))
		}
		node.Health = runstatus.HealthOf(node.Problems, true)
		for _, b := range blockedBelow(n.Below()) {
			node.Unmet = append(node.Unmet, b.Key())
		}
		for _, b := range n.Below() {
			node.Below = append(node.Below, b.Key())
		}
		out = append(out, node)
		return true
	})
	return out
}

func notifies(n Node) bool {
	switch n.(type) {
	case *appNode, *remoteNode, hookOwner:
		return false
	}
	return true
}

func statusSaying(problems []problem.Problem) *runstatus.Status {
	s := &runstatus.Status{Reasons: []runstatus.Reason{}, Open: runstatus.Target{Action: "show-app"}}
	for _, p := range problems {
		s.Reasons = append(s.Reasons, reasonOf(p))
		if p.Setup {
			s.Setup, s.Open.Action = s.Setup+1, "show-setup"
		}
	}
	return s
}
