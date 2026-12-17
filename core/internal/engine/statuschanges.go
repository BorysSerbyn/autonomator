package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func healthOf(n Node) runstatus.Health {
	health := runstatus.HealthOK
	if a, ok := n.(*automation); ok {
		s := a.state.Load()
		health, _ = s.ran.Calm(s.at)
	}
	for _, p := range n.Problems() {
		if p.Severity == problem.Error {
			return runstatus.HealthError
		}
		if health != runstatus.HealthError {
			health = runstatus.HealthAttention
		}
	}
	return health
}

func keyOf(n Node) (key string, notified bool) {
	switch n := n.(type) {
	case *automation, brokenHook:
		return "automation:" + n.Name(), true
	case object:
		return n.definition().called() + ":" + n.Name(), true
	case *appNode:
		return "core", false
	case *remoteNode:
		return "remote:" + n.Name(), false
	case hookOwner:
		return n.key(), false
	}
	return n.Name(), false
}

func nodeKey(n Node) string {
	key, _ := keyOf(n)
	return key
}

func walk(top Node, visit func(Node)) {
	seen := map[Node]bool{}
	var down func(n Node)
	down = func(n Node) {
		if seen[n] {
			return
		}
		seen[n] = true
		visit(n)
		for _, b := range n.Below() {
			down(b)
		}
	}
	down(top)
}
