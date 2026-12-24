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

type Things interface {
	At(key string) statustree.Node
	All() []statustree.Node
	Match() bool
}

type List struct {
	app Implying
	is  atomic.Pointer[held]
}

type held struct {
	byKey   map[string]statustree.Node
	ordered []statustree.Node
}

func Only(app Implying) *List {
	l := &List{app: app}
	l.is.Store(&held{map[string]statustree.Node{app.Key(): app}, []statustree.Node{app}})
	return l
}

func (l *List) At(key string) statustree.Node { return l.is.Load().byKey[key] }

func (l *List) All() []statustree.Node { return l.is.Load().ordered }

func (l *List) Match() bool {
	should, allMade := l.shouldExist(func(statustree.Node) bool { return false })
	return allMade && len(should) == len(l.All())
}

func (l *List) MakeMatch(made func(statustree.Node)) (moved bool) {
	should, _ := l.shouldExist(func(n statustree.Node) bool {
		made(n)
		moved = true
		return true
	})
	if !moved && len(should) == len(l.All()) {
		return false
	}
	is := &held{byKey: should}
	for _, key := range slices.Sorted(maps.Keys(should)) {
		is.ordered = append(is.ordered, should[key])
	}
	l.is.Store(is)
	return true
}

func AnswersWithItself(n Implying) bool {
	return slices.ContainsFunc(n.Implies(), func(x statustree.Node) bool { return x == statustree.Node(n) })
}

func (l *List) shouldExist(made func(statustree.Node) bool) (should map[string]statustree.Node, allMade bool) {
	should = map[string]statustree.Node{}
	var follow func(n statustree.Node) bool
	follow = func(n statustree.Node) bool {
		key := n.Key()
		if should[key] != nil {
			return true
		}
		if is := l.At(key); is != nil && reflect.TypeOf(is) == reflect.TypeOf(n) {
			n = is
		} else if !made(n) {
			return false
		}
		should[key] = n
		i, _ := n.(Implying)
		return i == nil || !slices.ContainsFunc(i.Implies(), func(x statustree.Node) bool { return !follow(x) })
	}
	if !follow(l.app) {
		return should, false
	}
	for _, n := range l.All() {
		if i, ok := n.(Implying); ok && should[n.Key()] == nil && AnswersWithItself(i) && !follow(n) {
			return should, false
		}
	}
	return should, true
}
