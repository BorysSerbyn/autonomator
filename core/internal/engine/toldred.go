package engine

import (
	"slices"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

const notifyingOfStatusChanges = "notify of status changes"

type statusNotifier struct {
	*Reporter
	links
	told atomic.Pointer[[]string]
}

type statusNotifierSaved struct {
	Told []string `json:"told,omitempty"`
}

func (r *statusNotifier) Below() []statustree.Node { return r.links.Below() }

func (r *statusNotifier) toldRed() []string {
	if t := r.told.Load(); t != nil {
		return *t
	}
	return nil
}

func (r *statusNotifier) tells(red, recovered string) {
	told := r.toldRed()
	switch {
	case red != "" && !slices.Contains(told, red):
		r.told.Store(new(append(slices.Clone(told), red)))
	case recovered != "":
		r.told.Store(new(slices.DeleteFunc(slices.Clone(told), func(k string) bool { return k == recovered })))
	}
}

func (r *statusNotifier) dropped(keys []string) {
	for {
		was := r.told.Load()
		if was == nil {
			return
		}
		told := slices.DeleteFunc(slices.Clone(*was), func(k string) bool { return slices.Contains(keys, k) })
		if len(told) == len(*was) || r.told.CompareAndSwap(was, &told) {
			return
		}
	}
}

func (r *statusNotifier) saved() any {
	if told := r.toldRed(); len(told) > 0 {
		return statusNotifierSaved{Told: told}
	}
	return nil
}

func (r *statusNotifier) restore(s atomicfile.States, key string) error {
	saved, err := atomicfile.Load[statusNotifierSaved](s, key)
	r.told.Store(&saved.Told)
	return err
}

func (g *graph) statusNotifier() *statusNotifier {
	n, _ := known(g, &statusNotifier{Reporter: &Reporter{component: component{hook: &Hook{Name: notifyingOfStatusChanges}}}})
	return n
}
