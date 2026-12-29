package engine

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

func (g *graph) handsOn(ctx context.Context, stream string, evs []occurrence.Observed) {
	jobs := slices.Concat(g.givenOnceBuilt(ctx, stream, evs)...)
	if _, read := g.streamCalled(stream); !read.keepsItsLog() {
		g.disp.Take(jobs...)
		return
	}
	err := g.disp.Awaiting(ctx, jobs...)(ctx)
	if err == nil {
		err = g.writer.apply(&handedOn{stream, evs})
	}
	if err != nil {
		logf("stream %s: its events are handed on again in a minute, or at the next start: %v", stream, err)
		go g.handsOnAgain(ctx, stream, evs)
	}
}

func (g *graph) handsOnAgain(ctx context.Context, stream string, evs []occurrence.Observed) {
	evs, now := slices.Clone(evs), time.Now()
	for i := range evs {
		evs[i].Heard = cmp.Or(evs[i].Heard, now)
	}
	if sysenv.Wait(ctx, fileAgain) {
		g.handsOn(ctx, stream, evs)
	}
}

type handedOn struct {
	stream string
	evs    []occurrence.Observed
}

func (c *handedOn) apply(g *graph) error {
	_, read := g.streamCalled(c.stream)
	var errs []error
	for _, ev := range c.evs {
		errs = append(errs, read.log().HandedOn(ev.ID))
	}
	return errors.Join(errs...)
}

type ownLogsOpened struct{}

func (ownLogsOpened) apply(g *graph) error {
	for _, n := range all[thing](g) {
		for _, s := range n.tendedBy().streams {
			if !s.inMemory && s.opened.Load() == nil {
				s.openLog(g, n, s.Name)
				s.close()
			}
		}
	}
	return nil
}

func (g *graph) streamsToHandOn() (takeUp func(context.Context)) {
	if err := g.writer.apply(ownLogsOpened{}); err != nil {
		logf("the logs of the app's own streams can't be read: %v", err)
	}
	toHandOn := map[string][]occurrence.Observed{}
	for _, name := range g.loggedStreams() {
		if evs := g.streamLog(name).ToHandOn(); len(evs) > 0 {
			toHandOn[name] = evs
		}
	}
	return func(ctx context.Context) {
		for name, evs := range toHandOn {
			g.handsOn(ctx, name, evs)
		}
	}
}

func (g *graph) loggedStreams() (names []string) {
	for _, n := range all[thing](g) {
		if s, is := n.(*Stream); is {
			names = append(names, s.name)
		}
		for _, s := range n.tendedBy().streams {
			if !s.inMemory {
				names = append(names, s.Name)
			}
		}
	}
	return names
}
