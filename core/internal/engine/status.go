package engine

import (
	"fmt"
	"reflect"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

const HeartbeatTTL = 2 * occurrence.TickEvery

func (n *appNode) judgesTheWhole(g *graph) {
	g.judges(n, evaluating.Of2(g.hooksGoing(n), g.whatExists(), n.judged), butRemotes)
	n.whole = g.evaluator(n, "status with the remotes", evaluating.Of4(n.status, statusesAlong(&n.lines, onlyRemotes), &n.started, &n.heardAll, n.withRemotes))
	n.watched = g.evaluator(n, "what the watch shows", n.shownOf(g))
}

func onlyRemotes(l line) bool {
	_, is := l.to.(*remoteNode)
	return is
}

func butRemotes(l line) bool { return !onlyRemotes(l) }

func (g *graph) whatExists() evaluating.Input[[]statustree.Node] {
	return evaluating.State(partOf((&appNode{}).Key(), whatExists), func() []statustree.Node { return g.exists.All() })
}

func (n *appNode) judged(hooks hooksGo, exists []statustree.Node) statustree.Verdict {
	v := judgesNothing(hooks)
	v.Elements = slices.Clone(v.Elements)
	for i := range v.Elements {
		if v.Elements[i].Name != n.decider.Name() {
			continue
		}
		var heard []string
		for _, x := range exists {
			if _, implies := x.(implying); implies && x != statustree.Node(n) {
				heard = append(heard, x.Key())
			}
		}
		v.Elements[i].WokenBy.Answers = slices.Concat(v.Elements[i].WokenBy.Answers, heard)
	}
	return v
}

func (n *appNode) withRemotes(own *statustree.Status, remotes []*statustree.Status, started, heardAll *bool) *wholeStatus {
	return whole(statustree.StatusOf(n, own.Verdict, slices.Concat(own.Below, remotes)), own, started == nil || heardAll == nil)
}

func (n *appNode) shownOf(g *graph) evaluating.Function[watched] {
	return evaluating.Of3(n.whole, g.theTime(), g.devMode(), func(is *wholeStatus, ticked time.Time, devMode bool) watched {
		return watched{is, ticked.Add(HeartbeatTTL), devMode}
	})
}

const devModeSetting = "app.dev-mode"

func (g *graph) devMode() evaluating.Input[bool] {
	return evaluating.State(partOf((&configFile{}).Key(), "content"), func() bool { return g.app.Settings().Bool(devModeSetting) })
}

func (g *graph) statusNow() (is watched, err error) {
	defer func() {
		if failed := recover(); failed != nil {
			err = fmt.Errorf("the status can't be worked out: %v", failed)
		}
	}()
	g.writer.betweenChanges(func() {
		is = evaluating.Now(g.theApp().shownOf(g))
	})
	return is, nil
}

func (g *graph) hasHeardAll() {
	if g.theApp().heardAll.Load() != nil {
		return
	}
	_ = g.writer.apply(&changeOf[*appNode]{g.theApp(), func(n *appNode) error { return n.heardAll.holds(true) }})
}

func changes(each func(*StatusFacts)) func(*StatusFacts) {
	var last *StatusFacts
	return func(s *StatusFacts) {
		if !reflect.DeepEqual(s, last) {
			last = s
			each(s)
		}
	}
}

func (g *graph) statusAsked(v StatusQuery) (*encodedStatus, error) {
	is, err := g.statusNow()
	if err != nil {
		return nil, err
	}
	return g.partOf(is, v)
}
