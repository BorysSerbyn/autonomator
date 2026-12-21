package engine

import (
	"errors"
	"slices"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type appStream struct {
	name string
	read atomic.Pointer[streams.StreamState]
}

func (n *appStream) Name() string           { return n.name }
func (n *appStream) Key() string            { return streamKey + n.Name() }
func (*appStream) Below() []statustree.Node { return nil }
func (*appStream) Notifies() bool           { return false }
func (n *appStream) Problems() []problem.Problem {
	return streamFailing(doing(streams.Stream{Name: n.name}), n.reading())
}

func streamFailing(doing string, st streams.StreamState) []problem.Problem {
	if failing := st.Failing(); !failing.IsZero() {
		return []problem.Problem{{What: said.T("can't "+doing+": ", failing), Severity: problem.Error}}
	}
	return nil
}

func (n *appStream) reading() streams.StreamState {
	if st := n.read.Load(); st != nil {
		return *st
	}
	return streams.StreamState{}
}

func (n *appStream) saved() any {
	if st := n.read.Load(); st != nil {
		return savedStream{Read: st}
	}
	return nil
}

func (n *appStream) restore(s atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedStream](s, key)
	n.read.Store(v.Read)
	return err
}

func (g *graph) streamRead(name string) streams.StreamState {
	if s := g.installedStream(name); s != nil {
		if st := s.read.Load(); st != nil {
			return *st
		}
		return streams.StreamState{}
	}
	return keep(g, &appStream{name: name}).reading()
}

func (g *graph) streamNode(name string) statustree.Node {
	if s := g.installedStream(name); s != nil {
		return s
	}
	return keep(g, &appStream{name: name})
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
	change(&is)
	if s := g.installedStream(name); s != nil {
		s.read.Store(&is)
	} else {
		keep(g, &appStream{name: name}).read.Store(&is)
	}
	return was, is
}

type streamReading struct {
	Name     string
	Read     streams.Read
	fresh    []occurrence.Observed
	unfailed bool
}

func (c *streamReading) apply(g *graph) error {
	var err error
	was, is := g.changeStreamRead(c.Name, func(s *streams.StreamState) { c.fresh, err = c.Read.To(s, g.seenBy(c.Name)) })
	c.unfailed = was.Failing().String() == is.Failing().String()
	return err
}

func (g *graph) seenBy(stream string) streams.Seen {
	if s := g.installedStream(stream); s != nil {
		return s.seenEvents()
	}
	return streams.SeenInMemory()
}

type seenDropped struct {
	Stream string
	IDs    []string
}

func (c *seenDropped) apply(g *graph) error { return g.seenBy(c.Stream).Drop(c.IDs...) }

func (c *streamReading) bookkeeping() bool { return c.unfailed }

func (c *streamReading) changed(g *graph) []statustree.Node {
	return []statustree.Node{g.streamNode(c.Name)}
}

type streamsRun struct {
	Names   []string
	stopped []statustree.Node
}

func (g *graph) runningOnly(names []string) error {
	for _, n := range allKept[*appStream](g) {
		if !slices.Contains(names, n.name) {
			return g.loop.apply(&streamsRun{Names: names})
		}
	}
	return nil
}

func (c *streamsRun) apply(g *graph) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	for key, n := range g.kept {
		if s, ok := n.(*appStream); ok && !slices.Contains(c.Names, s.name) {
			c.stopped = append(c.stopped, s)
			g.drop(key)
		}
	}
	return nil
}

func (*streamsRun) bookkeeping() bool { return true }

func (c *streamsRun) changed(*graph) []statustree.Node { return c.stopped }

type dismissedStreamError struct{ Name string }

func (c *dismissedStreamError) changed(g *graph) []statustree.Node {
	return []statustree.Node{g.streamNode(c.Name)}
}

func (c *dismissedStreamError) apply(g *graph) error {
	if g.streamRead(c.Name).Failing().IsZero() {
		return errors.New("the stream " + c.Name + " has no error to dismiss")
	}
	g.changeStreamRead(c.Name, (*streams.StreamState).Worked)
	return nil
}

func (a *App) DismissStreamError(name string) error { return a.change(&dismissedStreamError{name}) }
