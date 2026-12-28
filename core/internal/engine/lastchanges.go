package engine

import (
	"context"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const (
	theLastChanges  = "the last changes"
	howManyAreKept  = 20
	aChangeOnItsWay = "a change on its way through the evaluators"
)

type lastChanges struct {
	followedValue[pointers[*evaluatedChange]]
}

func (*lastChanges) name() string { return theLastChanges }

type evaluatedChange struct {
	began, ended time.Time
	of           []string
	ran          []ran
	told         []string
	quiet        bool
}

type ran struct {
	evaluator string
	moved     bool
	health    runstatus.Health
}

func (n *appNode) keepsTheLastChanges(context.Context, *App, tryAgain) (ownChange[*appNode], error) {
	var through []*evaluatedChange
	n.g.writer.betweenChanges(func() { through = n.g.onTheirWay.leave(n.g.disp, n.watched.Name()) })
	if len(through) == 0 {
		return nil, nil
	}
	return func(n *appNode) error {
		kept := slices.Clone(n.lastChanges.Load().each())
		for _, c := range through {
			if last := len(kept) - 1; last >= 0 && kept[last].quiet {
				kept = kept[:last]
			}
			kept = append(kept, c)
		}
		return n.lastChanges.holds(slices.Clone(kept[max(0, len(kept)-howManyAreKept):]))
	}, nil
}

type changesOnTheirWay struct{ each []*evaluatedChange }

func (cs *changesOnTheirWay) enter(pieces []string, by *dispatch.Dispatcher) {
	if len(cs.each) == 0 || by.AtRest(dispatch.Showing) {
		cs.each = append(cs.each, &evaluatedChange{began: time.Now()})
	}
	is := cs.each[len(cs.each)-1]
	for _, piece := range pieces {
		if !slices.Contains(is.of, piece) {
			is.of = append(is.of, piece)
		}
	}
}

func (cs *changesOnTheirWay) leave(by *dispatch.Dispatcher, watch string) []*evaluatedChange {
	through := len(cs.each)
	if through > 0 && !by.AtRest(dispatch.Showing) {
		through--
	}
	left := cs.each[:through]
	cs.each = slices.Clone(cs.each[through:])
	for _, c := range left {
		c.quiet = !slices.ContainsFunc(c.ran, func(r ran) bool { return r.moved && r.evaluator != watch })
	}
	return left
}

func (cs *changesOnTheirWay) set(r ran) {
	if len(cs.each) == 0 {
		return
	}
	is := cs.each[len(cs.each)-1]
	is.ended = time.Now()
	if at := slices.IndexFunc(is.ran, func(was ran) bool { return was.evaluator == r.evaluator }); at < 0 {
		is.ran = append(is.ran, r)
	} else {
		r.moved = r.moved || is.ran[at].moved
		is.ran[at] = r
	}
}

func (cs *changesOnTheirWay) reached(reporter string, at time.Time) {
	for _, c := range slices.Backward(cs.each) {
		if !c.began.After(at) {
			if !slices.Contains(c.told, reporter) {
				c.told = append(c.told, reporter)
			}
			return
		}
	}
}

func (c *evaluatedChange) facts() ChangeFacts {
	is := ChangeFacts{Began: c.began, Took: max(0, c.ended.Sub(c.began)), State: c.of, Told: c.told, Quiet: c.quiet}
	for _, r := range c.ran {
		is.Ran = append(is.Ran, RanFacts{Evaluator: r.evaluator, New: r.moved, Health: r.health})
	}
	return is
}
