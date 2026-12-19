package engine

import (
	"errors"
	"maps"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func (g *graph) streamRead(name string) streams.StreamState {
	if s := g.installedStream(name); s != nil {
		if st := s.read.Load(); st != nil {
			return *st
		}
		return streams.StreamState{}
	}
	return g.top().streamsRead()[name]
}

func (g *graph) installedStream(name string) *Stream {
	for _, s := range installed[*Stream](g) {
		if s.name == name {
			return s
		}
	}
	return nil
}

func (g *graph) changeStreamRead(name string, change func(*streams.StreamState)) (was, is streams.StreamState) {
	was = g.streamRead(name)
	is = was
	is.Seen = maps.Clone(was.Seen)
	change(&is)
	if s := g.installedStream(name); s != nil {
		s.read.Store(&is)
		return was, is
	}
	read := maps.Clone(g.top().streamsRead())
	if read == nil {
		read = map[string]streams.StreamState{}
	}
	read[name] = is
	g.top().streamStates.Store(&read)
	return was, is
}

type streamReading struct {
	Name     string
	change   func(*streams.StreamState)
	unfailed bool
}

func (c *streamReading) Apply(g *graph) error {
	was, is := g.changeStreamRead(c.Name, c.change)
	c.unfailed = was.Failing().String() == is.Failing().String()
	return nil
}

func (c *streamReading) bookkeeping() bool { return c.unfailed }

type streamsRun struct{ Names []string }

func (g *graph) runningOnly(names []string) error {
	for name := range g.top().streamsRead() {
		if !slices.Contains(names, name) {
			return g.apply(&streamsRun{Names: names})
		}
	}
	return nil
}

func (c *streamsRun) Apply(g *graph) error {
	read := maps.Clone(g.top().streamsRead())
	maps.DeleteFunc(read, func(name string, _ streams.StreamState) bool { return !slices.Contains(c.Names, name) })
	g.top().streamStates.Store(&read)
	return nil
}

func (*streamsRun) bookkeeping() bool { return true }

type dismissedStreamError struct{ Name string }

func (c *dismissedStreamError) Apply(g *graph) error {
	if g.streamRead(c.Name).Failing().IsZero() {
		return errors.New("the stream " + c.Name + " has no error to dismiss")
	}
	g.changeStreamRead(c.Name, (*streams.StreamState).Worked)
	return nil
}

func (a *App) DismissStreamError(name string) error { return a.change(&dismissedStreamError{name}) }
