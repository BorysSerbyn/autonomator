package existing

import (
	"maps"
	"reflect"
	"slices"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

type Implying interface {
	statustree.Node
	Implies() []statustree.Node
}

type List struct{ is atomic.Pointer[held] }

type held struct {
	byKey   map[string]statustree.Node
	ordered []statustree.Node
}

func (l *List) held() *held {
	if is := l.is.Load(); is != nil {
		return is
	}
	return &held{}
}

func (l *List) At(key string) statustree.Node { return l.held().byKey[key] }

func (l *List) All() []statustree.Node { return l.held().ordered }

func (l *List) Matches(top Implying) bool {
	was := l.held()
	should, matches := was.shouldExist(top, func(statustree.Node) bool { return false })
	return matches && len(should) == len(was.byKey)
}

func (l *List) Match(top Implying, make func(statustree.Node)) (made, dropped []statustree.Node) {
	was := l.held()
	should, _ := was.shouldExist(top, func(n statustree.Node) bool {
		make(n)
		made = append(made, n)
		return true
	})
	for _, n := range was.ordered {
		if should[n.Key()] != n {
			dropped = append(dropped, n)
		}
	}
	if len(made)+len(dropped) == 0 {
		return nil, nil
	}
	is := &held{byKey: should}
	for _, key := range slices.Sorted(maps.Keys(should)) {
		is.ordered = append(is.ordered, should[key])
	}
	l.is.Store(is)
	return made, dropped
}

func AnswersWithItself(n statustree.Node) bool {
	i, ok := n.(Implying)
	return ok && slices.ContainsFunc(i.Implies(), func(x statustree.Node) bool { return x == n })
}

func (h *held) shouldExist(top Implying, make func(statustree.Node) bool) (should map[string]statustree.Node, all bool) {
	should = map[string]statustree.Node{}
	var follow func(n statustree.Node) bool
	follow = func(n statustree.Node) bool {
		key := n.Key()
		if should[key] != nil {
			return true
		}
		if is := h.byKey[key]; is != nil && reflect.TypeOf(is) == reflect.TypeOf(n) {
			n = is
		} else if n != top && !make(n) {
			return false
		}
		should[key] = n
		if i, ok := n.(Implying); ok {
			for _, x := range i.Implies() {
				if !follow(x) {
					return false
				}
			}
		}
		return true
	}
	if !follow(top) {
		return should, false
	}
	for _, n := range h.ordered {
		if AnswersWithItself(n) && !follow(n) {
			return should, false
		}
	}
	return should, true
}
