package engine

import (
	"errors"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func (g *graph) streamCalled(name string) (of thing, read *stateAndLog) {
	if s, ok := g.at(Streams, name).(*Stream); ok {
		return s, &s.stateAndLog
	}
	for _, n := range installed[thing](g) {
		for _, s := range n.streamsHeld() {
			if s.Name == name {
				return n, &s.stateAndLog
			}
		}
	}
	return nil, &stateAndLog{}
}

func (g *graph) streamRead(name string) streams.StreamState {
	_, read := g.streamCalled(name)
	return read.state()
}

func (g *graph) streamLog(name string) streams.Log {
	_, read := g.streamCalled(name)
	return read.log()
}

type streamReading struct {
	Name  string
	Read  streams.Read
	fresh []occurrence.Observed
}

func (c *streamReading) apply(g *graph) (effect, error) {
	of, read := g.streamCalled(c.Name)
	if of == nil {
		return effect{}, nil
	}
	read.openLog(g.app.Layout, c.Name)
	was, log := read.state(), read.log()
	is, from, failing := was, log.Cursor(), log.Failing()
	var err error
	c.fresh, err = c.Read.To(&is, log)
	read.held.Store(&is)
	switch {
	case failing != log.Failing():
		return changed(of), err
	case same(was, is) && len(c.fresh) == 0 && from == log.Cursor():
		return effect{}, err
	}
	return bookkeeping(of), err
}

type streamStopped struct {
	of     thing
	stream *heldStream
}

func (c *streamStopped) apply(*graph) (effect, error) {
	c.stream.close()
	return changed(c.of), nil
}

type streamEventsDropped struct {
	log streams.Log
	ids []string
}

func (c *streamEventsDropped) apply(*graph) (effect, error) {
	return changed(), c.log.Drop(c.ids...)
}

type dismissedStreamError struct{ Name string }

func (c *dismissedStreamError) apply(g *graph) (effect, error) {
	of, read := g.streamCalled(c.Name)
	if read.log().Failing() == nil {
		return effect{}, errors.New("the stream " + c.Name + " has no error to dismiss")
	}
	return changed(of), read.log().Worked(time.Now())
}

func (a *App) DismissStreamError(name string) error { return a.change(&dismissedStreamError{name}) }
