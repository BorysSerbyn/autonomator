package engine

import (
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type theirNode struct {
	key, name string
	given     statustree.Given
	says      said.Text
	own       []problem.Problem
	target    runstatus.Target
	below     []statustree.Node
}

func (n *theirNode) Key() string                     { return n.key }
func (n *theirNode) Name() string                    { return n.name }
func (n *theirNode) Below() []statustree.Node        { return n.below }
func (n *theirNode) Verdict() statustree.Verdict     { return statustree.Verdict{Problems: n.own} }
func (n *theirNode) Given() statustree.Given         { return n.given }
func (n *theirNode) Target() runstatus.Target        { return n.target }
func (*theirNode) Notifies() bool                    { return false }
func (n *theirNode) Says(*statustree.Tree) said.Text { return n.says }

type theirAutomation struct {
	*theirNode
	off bool
}

func (n *theirAutomation) Verdict() statustree.RunVerdict {
	return statustree.RunVerdict{Verdict: n.theirNode.Verdict(), Off: n.off, Idling: n.given.Status.Idling}
}

func theirTree(remote string, s *runstatus.Status, rows []runstatus.Entry) []statustree.Node {
	if s == nil || len(s.Nodes) == 0 {
		return nil
	}
	head := s.Nodes[0]
	reaching := slices.Concat(head.Problems, head.ProblemsBelow)
	sent := map[string]runstatus.Node{}
	for _, n := range s.Nodes[1:] {
		sent[n.Key] = n
	}
	built := map[string]statustree.Node{}
	var build func(keys []string) []statustree.Node
	build = func(keys []string) []statustree.Node {
		var out []statustree.Node
		for _, k := range keys {
			n, ok := sent[k]
			if b, done := built[k]; done || !ok {
				if b != nil {
					out = append(out, b)
				}
				continue
			}
			built[k] = nil
			t := &theirNode{key: theirKey(remote, n.Key), name: remote + ":" + n.Name, target: n.Target.OnRemote(remote),
				given: statustree.Given{Status: n.Status}, says: said.T(n.Summary), below: build(n.Below)}
			for _, why := range n.Problems {
				p := theirProblem(remote, why)
				t.own = append(t.own, p)
				if slices.Contains(reaching, why) {
					t.given.Passes = append(t.given.Passes, p)
				}
			}
			var b statustree.Node = t
			if n.Target.Action == "show-run" && n.Target.Hook == n.Name {
				off := n.Status.Health == runstatus.HealthNone
				if i := slices.IndexFunc(rows, func(e runstatus.Entry) bool { return e.Name == n.Name }); i >= 0 {
					off = !rows[i].Enabled
				}
				b = &theirAutomation{theirNode: t, off: off}
			}
			built[k] = b
			out = append(out, b)
		}
		return out
	}
	return build(head.Below)
}

func theirKey(remote, key string) string {
	if kind, name, ok := strings.Cut(key, ":"); ok {
		return kind + ":" + remote + ":" + name
	}
	return remote + ":" + key
}

func theirProblem(remote string, why runstatus.Reason) problem.Problem {
	why = runstatus.OnRemote(remote, why)
	p := problem.Problem{What: said.T(why.Text), Fix: said.T(why.Fix), Severity: problem.Attention, Opens: why.Target}
	if why.Health == runstatus.HealthError {
		p.Severity = problem.Error
	}
	return p
}
