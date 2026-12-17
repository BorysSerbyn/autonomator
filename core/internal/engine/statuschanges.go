package engine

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
