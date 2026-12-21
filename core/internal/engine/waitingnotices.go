package engine

import (
	"slices"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

type waitingNotices struct{ held atomic.Pointer[[]string] }

type keepsWaitingNotices interface {
	statustree.Node
	waitingNotices() *waitingNotices
}

func (w *waitingNotices) ids() []string {
	if ids := w.held.Load(); ids != nil {
		return *ids
	}
	return nil
}

func (w *waitingNotices) add(id string) { w.held.Store(new(append(slices.Clone(w.ids()), id))) }

func (w *waitingNotices) acknowledge(ids []string, all bool) (done []string) {
	waiting := w.ids()
	left := slices.DeleteFunc(slices.Clone(waiting), func(id string) bool { return all || slices.Contains(ids, id) })
	if len(left) == len(waiting) {
		return nil
	}
	for _, id := range waiting {
		if !slices.Contains(left, id) {
			done = append(done, id)
		}
	}
	w.held.Store(&left)
	return done
}
