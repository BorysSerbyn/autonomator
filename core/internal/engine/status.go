package engine

import (
	"bytes"
	"fmt"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const HeartbeatTTL = 2 * occurrence.TickEvery

func (n *appNode) judgesTheWhole(g *graph) {
	n.verdict = g.evaluator(n, "verdict", evaluating.Of2(g.hooksGoing(n), g.whatExists(), n.judged))
	n.status = g.evaluator(n, "status", evaluating.Of2(n.verdict, statusesAlong(&n.lines, butRemotes), n.statusOver))
	n.whole = g.evaluator(n, "status with the remotes", evaluating.Of3(n.status, statusesAlong(&n.lines, onlyRemotes), &n.started, n.withRemotes))
	n.shown = g.evaluator(n, "what's shown of the status", evaluating.Of2(n.whole, &n.heardAll, greyUntilHeard))
	n.watched = g.evaluator(n, "what the watch shows", evaluating.Of2(n.shown, g.theTime(), lastingFrom))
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

func (n *appNode) statusOver(is statustree.Verdict, below []*statustree.Status) *statustree.Status {
	return statustree.StatusOf(n, is, below)
}

func (n *appNode) withRemotes(own *statustree.Status, remotes []*statustree.Status, started *bool) *wholeStatus {
	return whole(statustree.StatusOf(n, own.Verdict, slices.Concat(own.Below, remotes)), own, started == nil)
}

func greyUntilHeard(is *wholeStatus, heardAll *bool) *wholeStatus {
	if is.grey || heardAll != nil {
		return is
	}
	return whole(is.all.Status, is.own.Status, true)
}

func lastingFrom(is *wholeStatus, ticked time.Time) watched {
	return watched{is, ticked.Add(HeartbeatTTL)}
}

func (g *graph) statusNow() (is watched, err error) {
	defer func() {
		if failed := recover(); failed != nil {
			err = fmt.Errorf("the status can't be worked out: %v", failed)
		}
	}()
	g.writer.betweenChanges(func() {
		is = evaluating.Now(evaluating.Of2(g.theApp().whole, g.theTime(), lastingFrom))
	})
	return is, nil
}

func (g *graph) hasHeardAll() {
	_ = g.writer.apply(&changeOf[*appNode]{g.theApp(), func(n *appNode) error { return n.heardAll.holds(true) }})
}

func changes(each func(*runstatus.Status)) func(*runstatus.Status) {
	var last *runstatus.Status
	until := func(s *runstatus.Status) time.Time {
		if s.ValidUntil == nil {
			return time.Time{}
		}
		return *s.ValidUntil
	}
	return func(s *runstatus.Status) {
		if last != nil && s.UpdatedAt.Equal(last.UpdatedAt) && until(s).Equal(until(last)) {
			return
		}
		last = s
		each(s)
	}
}

func (g *graph) statusAsked(v StatusQuery) (*encodedStatus, error) {
	is, err := g.statusNow()
	if err != nil {
		return nil, err
	}
	part, err := is.partFor(v)
	if err != nil {
		return nil, err
	}
	part.UpdatedAt = time.Now()
	if last, _ := g.watching.shown(); last != nil && v.Head == "" && bytes.Equal(last.whole.all.drawn().nodes(), is.whole.all.drawn().nodes()) {
		part.UpdatedAt = last.at
	}
	return part, nil
}
