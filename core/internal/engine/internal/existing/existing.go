package existing

import (
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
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
	AnswersAnew(n statustree.Node) bool
}

type List struct {
	app Implying
	is  atomic.Pointer[held]
}

type held struct {
	byKey   map[string]statustree.Node
	answers map[string][]string
	ordered []statustree.Node
}

func Only(app Implying) *List {
	l := &List{app: app}
	l.is.Store(&held{byKey: map[string]statustree.Node{app.Key(): app}, ordered: []statustree.Node{app}})
	return l
}

func (l *List) At(key string) statustree.Node { return l.is.Load().byKey[key] }

func (l *List) All() []statustree.Node { return l.is.Load().ordered }

func (l *List) Match() bool {
	should, allMade := l.shouldExist(func(statustree.Node) bool { return false })
	return allMade && len(should) == len(l.All())
}

func (l *List) MakeMatch(made func(statustree.Node)) (did Change, moved bool) {
	should, _ := l.shouldExist(func(n statustree.Node) bool {
		made(n)
		moved = true
		return true
	})
	moved = moved || len(should) != len(l.All())
	was, is := l.is.Load(), &held{byKey: should, answers: map[string][]string{}}
	for _, key := range slices.Sorted(maps.Keys(should)) {
		is.ordered = append(is.ordered, should[key])
		is.answers[key] = answerOf(should[key])
	}
	l.is.Store(is)
	return Change{Added: is.beside(was), Dropped: was.beside(is)}, moved
}

type Answered struct{ Key, By string }

type Change struct{ Added, Dropped []Answered }

const named = 5

func (c Change) String() string {
	var parts []string
	for _, went := range []struct {
		how  string
		what []Answered
	}{{"added", c.Added}, {"dropped", c.Dropped}} {
		var each []string
		for _, a := range went.what[:min(named, len(went.what))] {
			each = append(each, a.Key+" ("+a.By+")")
		}
		if more := len(went.what) - len(each); more > 0 {
			each = append(each, strconv.Itoa(more)+" more")
		}
		if len(each) > 0 {
			parts = append(parts, went.how+" "+strings.Join(each, ", "))
		}
	}
	return strings.Join(parts, "; ")
}

func (h *held) beside(other *held) (only []Answered) {
	for _, n := range h.ordered {
		if key := n.Key(); other.byKey[key] == nil {
			only = append(only, Answered{key, h.answeredBy(key)})
		}
	}
	return only
}

func (h *held) answeredBy(key string) string {
	for _, n := range h.ordered {
		if by := n.Key(); by != key && slices.Contains(h.answers[by], key) {
			return by
		}
	}
	return key
}

func (l *List) AnswersAnew(n statustree.Node) bool {
	is := l.is.Load()
	return is.byKey[n.Key()] == n && !slices.Equal(is.answers[n.Key()], answerOf(n))
}

func answerOf(n statustree.Node) (keys []string) {
	if i, ok := n.(Implying); ok {
		for _, x := range i.Implies() {
			keys = append(keys, x.Key())
		}
		slices.Sort(keys)
	}
	return keys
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
