package engine

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
)

type waitingNotices struct{ held state.Value[[]string] }

type keepsWaitingNotices interface {
	statustree.Node
	waitingNotices() *waitingNotices
}

func (n *waitingNotices) ids() []string {
	if ids := n.held.Load(); ids != nil {
		return *ids
	}
	return nil
}

func (n *waitingNotices) add(w state.Write, id string) {
	n.held.Store(w, new(append(slices.Clone(n.ids()), id)))
}

func (n *waitingNotices) acknowledge(w state.Write, ids []string, all bool) (done []string) {
	waiting := n.ids()
	left := slices.DeleteFunc(slices.Clone(waiting), func(id string) bool { return all || slices.Contains(ids, id) })
	if len(left) == len(waiting) {
		return nil
	}
	for _, id := range waiting {
		if !slices.Contains(left, id) {
			done = append(done, id)
		}
	}
	n.held.Store(w, &left)
	return done
}
