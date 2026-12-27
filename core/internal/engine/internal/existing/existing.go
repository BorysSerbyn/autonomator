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
	app   Implying
	is    atomic.Pointer[held]
	moved func(key string)
}

type held struct {
	byKey   map[string]statustree.Node
	answers map[string][]string
	ordered []statustree.Node
}

func Only(app Implying, moved func(key string)) *List {
	l := &List{app: app, moved: moved}
	l.is.Store(&held{byKey: map[string]statustree.Node{app.Key(): app}, ordered: []statustree.Node{app}})
	return l
}

func (l *List) At(key string) statustree.Node { return l.is.Load().byKey[key] }

func (l *List) All() []statustree.Node { return l.is.Load().ordered }

func (l *List) Match() bool {
	should, allMade := l.shouldExist(func(statustree.Node) bool { return false })
	return allMade && len(should) == len(l.All()) && !slices.ContainsFunc(l.All(), l.AnswersAnew)
}

func (l *List) MakeMatch(made func(statustree.Node)) (changed string) {
	should, _ := l.shouldExist(func(n statustree.Node) bool {
		made(n)
		return true
	})
	was, is := l.is.Load(), &held{byKey: should, answers: map[string][]string{}}
	for _, key := range slices.Sorted(maps.Keys(should)) {
		is.ordered = append(is.ordered, should[key])
		is.answers[key] = answerOf(should[key])
	}
	l.is.Store(is)
	went := false
	for _, key := range slices.Sorted(maps.Keys(both(was.byKey, should))) {
		if was.byKey[key] != should[key] {
			l.moved(key)
			went = true
		}
	}
	if went {
		l.moved(l.app.Key())
	}
	return saying(is.without(was), was.without(is))
}

func both(a, b map[string]statustree.Node) map[string]statustree.Node {
	all := maps.Clone(a)
	maps.Copy(all, b)
	return all
}

type answered struct{ key, by string }

const mostSaid = 5

func saying(added, dropped []answered) string {
	var parts []string
	for _, went := range []struct {
		how  string
		what []answered
	}{{"added", added}, {"dropped", dropped}} {
		var each []string
		for _, a := range went.what[:min(mostSaid, len(went.what))] {
			each = append(each, a.key+" ("+a.by+")")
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

func (h *held) without(other *held) (only []answered) {
	for _, n := range h.ordered {
		if key := n.Key(); other.byKey[key] == nil {
			only = append(only, answered{key, h.answeredBy(key)})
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

func answersWithItself(n Implying) bool {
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
		if i, ok := n.(Implying); ok && should[n.Key()] == nil && answersWithItself(i) && !follow(n) {
			return should, false
		}
	}
	return should, true
}
