package engine

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/mainloop"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

func (g *graph) handsOnWhatCame(ctx context.Context, stream string, evs []occurrence.Observed) {
	if _, read := g.streamCalled(stream); !read.keepsItsLog() {
		g.heard(ctx, stream, evs...)
		return
	}
	toWhoever := make([]streams.ToHandOn, len(evs))
	for i, ev := range evs {
		toWhoever[i].Observed = ev
	}
	g.handsOn(ctx, stream, toWhoever)
}

func (g *graph) handsOn(ctx context.Context, stream string, evs []streams.ToHandOn) {
	each, to := map[string][]mainloop.Given{}, g.listeningOnceBuilt(ctx, stream)
	for _, ev := range evs {
		for _, one := range given(to, ev.Observed) {
			if name := whose(one); ev.IsFor(name) {
				each[name] = append(each[name], one)
			}
		}
	}
	ended := map[string]func(context.Context) error{}
	for _, name := range slices.Sorted(maps.Keys(each)) {
		ended[name] = g.loop.Gives(ctx, each[name]...)
	}
	var errs []error
	done := &handedOn{stream: stream, evs: evs, exceptTo: map[string][]string{}}
	for _, name := range slices.Sorted(maps.Keys(each)) {
		if err := ended[name](ctx); err != nil {
			errs = append(errs, err)
			for _, one := range each[name] {
				id := one.Observed[0].ID
				done.exceptTo[id] = append(done.exceptTo[id], name)
			}
		}
	}
	left := done.left()
	if ctx.Err() == nil {
		if err := g.writer.apply(done); err != nil {
			errs, left = append(errs, err), evs
		}
	}
	if err := errors.Join(errs...); err != nil {
		logf("stream %s: its events are handed on again in a minute, or at the next start: %v", stream, err)
		go g.handsOnAgain(ctx, stream, left)
	}
}

func (g *graph) handsOnAgain(ctx context.Context, stream string, evs []streams.ToHandOn) {
	now := time.Now()
	for i := range evs {
		evs[i].Heard = cmp.Or(evs[i].Heard, now)
	}
	if sysenv.Wait(ctx, fileAgain) {
		g.handsOn(ctx, stream, evs)
	}
}

type handedOn struct {
	stream   string
	evs      []streams.ToHandOn
	exceptTo map[string][]string
}

func (c *handedOn) left() (evs []streams.ToHandOn) {
	for _, ev := range c.evs {
		if to := c.exceptTo[ev.ID]; len(to) > 0 {
			evs = append(evs, streams.ToHandOn{Observed: ev.Observed, HeardBy: to})
		}
	}
	return evs
}

func (c *handedOn) apply(g *graph) error {
	_, read := g.streamCalled(c.stream)
	var errs []error
	for _, ev := range c.evs {
		errs = append(errs, read.log().HandedOn(ev.ID, c.exceptTo[ev.ID]...))
	}
	return errors.Join(errs...)
}

type ownLogsOpened struct{}

func (ownLogsOpened) apply(g *graph) error {
	for n := range all[thing](g) {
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
	toHandOn := map[string][]streams.ToHandOn{}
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
	for n := range all[thing](g) {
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
