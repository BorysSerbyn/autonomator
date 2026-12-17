package engine

import (
	"fmt"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type StatusQuery struct {
	Head   string           `json:"head,omitempty"`
	Detail runstatus.Detail `json:"detail,omitempty"`
	Check  bool             `json:"check,omitempty"`
}

var appQuery = StatusQuery{Detail: runstatus.DetailProblems}

func (v StatusQuery) normal() StatusQuery {
	if v.Detail == "" {
		v.Detail = runstatus.DetailProblems
	}
	return v
}

func (v StatusQuery) whole() bool {
	return v.Head == "" && v.normal().Detail == runstatus.DetailProblems
}

func (g *graph) judge(was *runstatus.Status, now, validUntil time.Time) (s *runstatus.Status, err error) {
	err = g.judged(now, func(judged *runstatus.Status, _ *appNode) error {
		s = runstatus.Next(was, judged, now, validUntil)
		return nil
	})
	return s, err
}

func (g *graph) status(now time.Time, v StatusQuery) (*runstatus.Status, error) {
	g.judging.Lock()
	defer g.judging.Unlock()
	s, top, entries, err := g.statusOf(now)
	if err != nil || v.whole() {
		return s, err
	}
	head := top.find(v.Head)
	if head == nil {
		return nil, fmt.Errorf("nothing called %s is in the status", v.Head)
	}
	if head != Node(top) {
		s = g.statusBelow(head, entries)
	}
	if v.Detail == runstatus.DetailAll {
		s.Nodes = nodesOf(head, top)
	}
	return runstatus.Settled(s), nil
}

func (g *graph) judged(now time.Time, use func(*runstatus.Status, *appNode) error) error {
	g.judging.Lock()
	defer g.judging.Unlock()
	s, top, _, err := g.statusOf(now)
	if err != nil {
		return err
	}
	return use(s, top)
}

func (g *graph) statusOf(now time.Time) (*runstatus.Status, *appNode, []runstatus.Entry, error) {
	a := g.current()
	facts, err := a.RunFacts()
	if err != nil {
		return nil, nil, nil, err
	}
	waiting := waitingIn(g.top().own())
	top, entries, err := a.judgement(g, facts, waiting, now)
	if err != nil {
		return nil, nil, nil, err
	}
	s := statusSaying(top.problems())
	s.PendingAcknowledgements = len(waiting)
	s.Entries = slices.Clone(entries)
	for _, n := range g.remoteNodes() {
		withRemote(s, n)
	}
	s.Waiting = waiting[:min(len(waiting), runstatus.WaitingShown)]
	return s, top, entries, nil
}

func withRemote(s *runstatus.Status, n *remoteNode) {
	f := n.followed()
	s.Remotes = append(s.Remotes, f.Remote)
	if f.Status != nil {
		for _, e := range f.Status.Entries {
			s.Entries = append(s.Entries, e.OnRemote(f.Name, f.State == runstatus.RemoteConnected))
		}
	}
}

func (g *graph) statusBelow(head Node, entries []runstatus.Entry) *runstatus.Status {
	s := statusSaying(problemsBelow(head))
	walk(head, func(n Node) {
		switch n := n.(type) {
		case *automation, brokenHook:
			if i := slices.IndexFunc(entries, func(e runstatus.Entry) bool { return e.Name == n.Name() }); i >= 0 {
				s.Entries = append(s.Entries, entries[i])
			}
		case *remoteNode:
			withRemote(s, n)
		}
	})
	return s
}

func (top *appNode) find(name string) Node {
	if name == "" {
		return top
	}
	var found Node
	look := func(n Node) {
		if found == nil && (n.Name() == name || nodeKey(n) == name) {
			found = n
		}
	}
	walk(top, look)
	for _, n := range top.paused {
		look(n)
	}
	return found
}

func nodesOf(head Node, top *appNode) []runstatus.Node {
	var out []runstatus.Node
	settled := !slices.ContainsFunc(top.owned, hookOwner.unread)
	add := func(n Node) {
		h, _ := n.(held)
		key, notifies := keyOf(n)
		node := runstatus.Node{Key: key, Name: n.Name(), Health: healthOf(n), Held: !settled || h != nil && h.held(), Notifies: notifies,
			Unmet: unmetBelow(n), Target: n.Target()}
		for _, p := range n.Problems() {
			p.On = n
			node.Problems = append(node.Problems, reasonOf(p))
		}
		for _, b := range n.Below() {
			node.Below = append(node.Below, nodeKey(b))
		}
		out = append(out, node)
	}
	walk(head, add)
	if head == Node(top) {
		for _, n := range top.paused {
			add(n)
		}
	}
	return out
}

func unmetBelow(n Node) []string {
	var out []string
	seen := map[Node]bool{}
	var visit func(ns []Node)
	visit = func(ns []Node) {
		for _, b := range ns {
			if seen[b] {
				continue
			}
			seen[b] = true
			if problem.Blocking(b.Problems()) != nil {
				out = append(out, nodeKey(b))
				continue
			}
			visit(b.Below())
		}
	}
	visit(n.Below())
	return out
}
func (top *appNode) problems() []problem.Problem {
	out := problemsBelow(top)
	for _, n := range top.paused {
		if n.neverStarted() {
			for _, p := range n.Problems() {
				if p.Setup {
					p.On = n
					out = append(out, p)
				}
			}
		}
	}
	return out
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

func reasonOf(p problem.Problem) runstatus.Reason {
	target := p.Target()
	return runstatus.Reason{Target: target, Text: p.What.String(), Detail: p.Fix.String(),
		Health: runstatus.Health(p.Severity), Failed: target.Run != "" && !target.Gaps, Setup: p.Setup}
}

func waitingIn(f *notifications.File) []runstatus.Waiting {
	out := []runstatus.Waiting{}
	for _, n := range f.Waiting() {
		out = append(out, runstatus.Waiting{ID: n.ID, Title: n.Title})
	}
	return out
}
