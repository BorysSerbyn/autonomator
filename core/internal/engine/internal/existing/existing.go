package existing

import (
	"maps"
	"slices"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

type Things interface {
	At(key string) statustree.Node
	All() []statustree.Node
}

type List struct {
	is    atomic.Pointer[held]
	tells func(moved []string)
}

type held struct {
	byKey   map[string]statustree.Node
	ordered []statustree.Node
}

func Only(n statustree.Node) *List {
	l := &List{}
	l.is.Store(&held{map[string]statustree.Node{n.Key(): n}, []statustree.Node{n}})
	return l
}

func (l *List) At(key string) statustree.Node { return l.is.Load().byKey[key] }

func (l *List) All() []statustree.Node { return l.is.Load().ordered }

func (l *List) Tells(tells func(moved []string)) { l.tells = tells }

func (l *List) Becomes(byKey map[string]statustree.Node) (changed bool) {
	var moved []string
	was, is := l.is.Load(), &held{byKey: byKey}
	for _, key := range slices.Sorted(maps.Keys(byKey)) {
		is.ordered = append(is.ordered, byKey[key])
		if was.byKey[key] != byKey[key] {
			moved = append(moved, key)
		}
	}
	for _, n := range was.ordered {
		if byKey[n.Key()] == nil {
			moved = append(moved, n.Key())
		}
	}
	if len(moved) == 0 {
		return false
	}
	l.is.Store(is)
	if l.tells != nil {
		l.tells(moved)
	}
	return true
}
