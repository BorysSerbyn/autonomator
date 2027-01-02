package engine

import (
	"errors"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func (g *graph) streamCalled(name string) (of thing, read *stateAndLog) {
	if s, ok := g.keptIn(Streams, name).(*Stream); ok {
		return s, &s.stateAndLog
	}
	for n := range installed[thing](g) {
		for _, s := range n.tendedBy().streams {
			if s.Name == name {
				return n, &s.stateAndLog
			}
		}
	}
	return nil, &stateAndLog{}
}

func (g *graph) streamLog(name string) streams.Log {
	_, read := g.streamCalled(name)
	return read.log()
}

func (g *graph) readsFrom(name string) string {
	_, read := g.streamCalled(name)
	return read.readsFrom()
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
	return read.takes(w, g, c.Name, c.Read)
}

func (n *stateAndLog) takes(w state.Write, g *graph, stream string, r streams.Read) error {
	is := n.state()
	if was := is.Failing; !r.Failed.IsZero() && (was == nil || was.Error != r.Failed.String()) {
		logf("stream %s: %s", stream, r.Failed)
	}
	fresh, err := r.To(&is, n.log())
	if n.read.Store(w, &is); len(fresh) > 0 {
		g.state.HasNews(eventsOn(stream, fresh...))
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
