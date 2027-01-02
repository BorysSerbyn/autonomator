package engine

import (
	"errors"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/outside"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func (g *graph) streamCalled(name string) (of thing, read *stateAndLog) {
	if s, ok := g.keptIn(Streams, name).(*Stream); ok {
		return s, &s.stateAndLog
	}
	for n := range installed[thing](g) {
		for _, s := range n.tendedBy().streams {
			if s.name == name {
				return n, &s.stateAndLog
			}
		}
	}
	return nil, &stateAndLog{}
}

func (g *graph) streamLog(name string) streams.ReadOnlyLog {
	_, read := g.streamCalled(name)
	return read.log()
}

func (g *graph) writes(stream string, c Mutation) {
	if err := g.writer.apply(c); err != nil {
		logf("stream %s: %v", stream, err)
	}
}

func (g *graph) hasRead(stream string, r streams.Read) { g.writes(stream, &streamReading{stream, r}) }

func (g *graph) streamWent(stream string, how outside.Went) {
	g.hasRead(stream, streams.Read{At: how.At, Started: how.Started, Worked: how.Worked, Failed: said.TextOf(how.Failed)})
}

func (g *graph) isTold(ev sequencer.Event) {
	if r, is := ev.Says.(streams.Read); is {
		g.hasRead(ev.Stream, r)
		return
	}
	g.writes(ev.Stream, toldByTheApp{ev})
}

type toldByTheApp []sequencer.Event

func (evs toldByTheApp) apply(w state.Write, g *graph) error {
	if of, read := g.streamCalled(evs[0].Stream); of != nil {
		read.isUp(w)
		w.Tells(evs...)
	}
	return nil
}

type streamReading struct {
	Name string
	Read streams.Read
}

func (c *streamReading) apply(w state.Write, g *graph) error {
	of, read := g.streamCalled(c.Name)
	if of == nil {
		return nil
	}
	return read.takes(w, c.Name, c.Read)
}

func (n *stateAndLog) takes(w state.Write, stream string, r streams.Read) error {
	is := n.state()
	if was := is.Failing; !r.Failed.IsZero() && (was == nil || was.Error != r.Failed.String()) {
		logf("stream %s: %s", stream, r.Failed)
	}
	var fresh []occurrence.Observed
	err := n.logged.Change(w, func(l streams.Log) (err error) { fresh, err = r.To(&is, l); return err })
	if n.read.Store(w, &is); len(fresh) > 0 {
		w.Tells(eventsOn(stream, fresh...)...)
	}
	return err
}

type streamEnded struct{ name string }

func (c *streamEnded) apply(w state.Write, g *graph) error {
	of, read := g.streamCalled(c.name)
	if _, installed := of.(*Stream); of != nil && !installed {
		read.ended(w)
	}
	return nil
}

type dismissedStreamError struct{ Name string }

func (c *dismissedStreamError) apply(w state.Write, g *graph) error {
	_, read := g.streamCalled(c.Name)
	is := read.state()
	if is.Failing == nil {
		return errors.New("the stream " + c.Name + " has no error to dismiss")
	}
	is.Failing = nil
	read.read.Store(w, &is)
	return nil
}

func (c *Client) DismissStreamError(name string) error { return c.asks(&dismissedStreamError{name}) }
