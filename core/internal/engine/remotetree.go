package engine

import (
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type theirNode struct{ key, name string }

func (n *theirNode) Key() string  { return n.key }
func (n *theirNode) Name() string { return n.name }

func theirTree(remote string, s *runstatus.Status) []*statustree.Status {
	head := s.Nodes[0]
	reaching := slices.Concat(head.Problems, head.ProblemsBelow)
	sent := map[string]runstatus.Node{}
	for _, n := range s.Nodes[1:] {
		sent[n.Key] = n
	}
	built := map[string]*statustree.Status{}
	var build func(keys []string) []*statustree.Status
	build = func(keys []string) []*statustree.Status {
		var out []*statustree.Status
		for _, k := range keys {
			n, ok := sent[k]
			if b, done := built[k]; done || !ok {
				if b != nil {
					out = append(out, b)
				}
				continue
			}
			built[k] = nil
			v := statustree.Verdict{Target: n.Target.OnRemote(remote), Says: said.T(n.Summary), Elsewhere: &statustree.Judgement{Status: n.Status}}
			for _, why := range n.Problems {
				p := theirProblem(remote, why)
				v.Problems = append(v.Problems, p)
				if slices.Contains(reaching, why) {
					v.Elsewhere.Passes = append(v.Elsewhere.Passes, p)
				}
			}
			built[k] = statustree.StatusOf(&theirNode{theirKey(remote, n.Key), remote + ":" + n.Name}, v, build(n.Below))
			out = append(out, built[k])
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
	p := problem.Problem{What: said.T(why.Text), Fix: said.T(why.Fix), Severity: problem.Attention, Quiet: true, Opens: why.Target}
	if why.Health == runstatus.HealthError {
		p.Severity = problem.Error
	}
	return p
}

func (g *graph) isARemotes(key string) bool {
	_, name, _ := strings.Cut(key, ":")
	remote, _, qualified := strings.Cut(name, ":")
	return qualified && g.has(remoteKey+remote)
}
