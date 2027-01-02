package engine

import (
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

const HeartbeatTTL = 2 * occurrence.TickEvery

func (n *appNode) judgesTheWhole(g *graph) {
	g.judges(n, evaluating.Of3(g.hooksGoing(n), g.WhatExists(), n.ItsLines(), n.judged), butRemotes)
	n.whole = looper.Evaluator(n, WithTheRemotes, evaluating.Of3(n.status, statusesAlong(n.ItsLines(), onlyRemotes), n.grey(), n.withRemotes))
	n.watched = looper.Evaluator(n, ShowsTheWatch, evaluating.Of4(n.whole, g.theTime(), g.devMode(), g.pagesShown(), lastingFrom))
	g.ends = append(g.ends, end{word: EndStatus, shows: n.watched, reached: n.whole})
}

func (n *appNode) grey() evaluating.Input[bool] {
	return evaluating.Of2(n.HasStarted(), &n.heardAll, func(started bool, heardAll *bool) bool { return !started || heardAll == nil })
}

func onlyRemotes(l looper.Line) bool {
	_, is := l.To.(*remoteNode)
	return is
}

func butRemotes(l looper.Line) bool { return !onlyRemotes(l) }

func (n *appNode) judged(hooks hooksGo, exists []looper.Thing, lines looper.Lines) statustree.Verdict {
	v := judgesNothing(hooks)
	v.Combines = appAndItsProviders{howMany[*providerNode](lines)}
	v.Elements = slices.Clone(v.Elements)
	for i := range v.Elements {
		if v.Elements[i].Name != looper.KeepsWhatShouldExist {
			continue
		}
		var heard []string
		for _, x := range exists {
			if _, implies := x.(looper.Implying); implies && x != looper.Thing(n) {
				heard = append(heard, x.Key())
			}
		}
		v.Elements[i].WokenBy.Answers = slices.Concat(v.Elements[i].WokenBy.Answers, heard)
	}
	return v
}

func (n *appNode) withRemotes(own *statustree.Status, remotes []*statustree.Status, grey bool) *wholeStatus {
	if len(remotes) == 0 {
		return whole(own, own, grey)
	}
	combined := own.Verdict
	combined.Combines = nil
	return whole(statustree.StatusOf(n, combined, slices.Concat(own.Below, remotes)), own, grey)
}

func lastingFrom(is *wholeStatus, ticked time.Time, devMode bool, pages []product.Page) watched {
	return watched{is, ticked.Add(HeartbeatTTL), devMode, pages}
}

const devModeSetting = "app.dev-mode"

func (g *graph) devMode() evaluating.Input[bool] {
	return evaluating.Of1(g.settings(), func(set settings.Values) bool { return set.Bool(devModeSetting) })
}

func (g *graph) pagesShown() evaluating.Input[[]product.Page] {
	return evaluating.State(looper.PartOf(configKey, itsContent), func() []product.Page {
		installed, err := g.config().read().installedPages()
		if err != nil {
			return nil
		}
		return product.PagesShown(installed)
	})
}

func (g *graph) statusNow() (watched, error) {
	return g.Now(g.theApp().watched)
}

func (n *appNode) stillHears() bool {
	return evaluating.Now(n.HasStarted()) && n.heardAll.Load() == nil
}

func (g *graph) hasHeardAll() {
	if g.theApp().heardAll.Load() != nil {
		return
	}
	_ = g.apply(&changeOf[*appNode]{g.theApp(), func(w looper.Write, n *appNode) error { return n.heardAll.Holds(w, true) }})
}

func (g *graph) lastWatched() (*pushedStatus, bool) {
	n := g.theApp()
	is, _, known := n.watched.Last()
	if !known {
		return nil, false
	}
	_, at, _ := n.whole.Last()
	return &pushedStatus{watched: is, at: at}, true
}

func (g *graph) watchedNow() (*pushedStatus, error) {
	is, err := g.statusNow()
	return &pushedStatus{watched: is}, err
}
