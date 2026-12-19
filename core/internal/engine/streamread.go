package engine

import (
	"errors"
	"maps"
	"slices"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type appStream struct {
	name string
	read atomic.Pointer[streams.StreamState]
}

func (n *appStream) Name() string           { return n.name }
func (*appStream) Kind() runstatus.Kind     { return runstatus.KindStream }
func (*appStream) Target() runstatus.Target { return runstatus.Target{Action: "show-app"} }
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
	n, _ := known(g, &appStream{name: name})
	return n.reading()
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
	} else {
		keep(g, &appStream{name: name}).read.Store(&is)
	}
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
	for _, n := range allKept[*appStream](g) {
		if !slices.Contains(names, n.name) {
			return g.apply(&streamsRun{Names: names})
		}
	}
	return nil
}

func (c *streamsRun) Apply(g *graph) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	for key, n := range g.kept {
		if s, ok := n.(*appStream); ok && !slices.Contains(c.Names, s.name) {
			g.drop(key)
		}
	}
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
