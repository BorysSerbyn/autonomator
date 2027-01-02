package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const drawnEvery = 200 * time.Millisecond

func (g *graph) drawnFrom(facts func(is *pushedStatus)) func() (*pushedStatus, error) {
	return func() (is *pushedStatus, err error) {
		known := false
		is = &pushedStatus{}
		g.Between(func() {
			is.watched, is.at, known = g.theApp().watched.Last()
			facts(is)
		})
		if !known {
			is.watched, err = g.statusNow()
		}
		return is, err
	}
}

func asksFor(d runstatus.Detail) string {
	switch d {
	case runstatus.DetailEvaluators:
		return askEvaluators
	case runstatus.DetailAutomations:
		return askAtWork
	}
	return askWatch
}

func (g *graph) followedAt(d runstatus.Detail) *followed[*pushedStatus, StatusQuery, *encodedStatus] {
	switch d {
	case runstatus.DetailEvaluators:
		return g.evaluating
	case runstatus.DetailAutomations:
		return g.atWork
	}
	return g.watching
}

func (g *graph) showsWhoFollows(what ...string) func() looper.Job {
	return func() looper.Job {
		return looper.Do(func(context.Context) error {
			for _, each := range what {
				g.showsNext(each)
			}
			return nil
		})
	}
}
