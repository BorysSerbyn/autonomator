package engine

import (
	"errors"
	"maps"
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
	seen atomic.Pointer[streams.Seen]
}

func (n *appStream) joined(g *graph) {
	if _, ok := builtIn(n.name); ok {
		openSeen(g, n.name, &n.seen)
	}
}

func (n *appStream) Name() string           { return n.name }
func (n *appStream) Key() string            { return streamKey + n.Name() }
func (*appStream) Below() []statustree.Node { return nil }
func (*appStream) Notifies() bool           { return false }
func (n *appStream) Verdict() statustree.Verdict {
	return statustree.Verdict{Problems: streamFailing(doing(streams.Stream{Name: n.name}), n.reading())}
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
	if v := (savedStream{Read: n.reading().AcrossRestarts}); !v.isEmpty() {
		return v
	}
	return nil
}

func (n *appStream) restore(s atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedStream](s, key)
	n.read.Store(&streams.StreamState{AcrossRestarts: v.Read})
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
	Name  string
	Read  streams.Read
	fresh []occurrence.Observed
}

func (c *streamReading) apply(g *graph) (effect, error) {
	var err error
	was, is := g.changeStreamRead(c.Name, func(s *streams.StreamState) {
		if c.fresh, err = c.Read.To(s, g.seenBy(c.Name)); len(c.fresh) > 0 && g.installedStream(c.Name) != nil {
			s.LastEventAt = &c.Read.At
		}
	})
	n := g.streamNode(c.Name)
	if same(was, is) && len(c.fresh) == 0 {
		return effect{}, err
	}
	if was.Failing().String() == is.Failing().String() {
		return bookkeeping(n), err
	}
	return changed(n), err
}

func (g *graph) seenBy(stream string) streams.Seen {
	if s := g.installedStream(stream); s != nil {
		return s.seenEvents()
	}
	if n, ok := known(g, &appStream{name: stream}); ok {
		return seenIn(&n.seen)
	}
	return streams.Seen{}
}

func (g *graph) seenArchives() map[string]streams.Seen {
	out := map[string]streams.Seen{}
	for _, n := range allKept[*appStream](g) {
		out[n.name] = seenIn(&n.seen)
	}
	for _, s := range installed[*Stream](g) {
		out[s.name] = s.seenEvents()
	}
	maps.DeleteFunc(out, func(_ string, s streams.Seen) bool { return s == streams.Seen{} })
	return out
}

type seenDropped struct {
	Stream string
	IDs    []string
}

func (c *seenDropped) apply(g *graph) (effect, error) {
	return changed(), g.seenBy(c.Stream).Drop(c.IDs...)
}

type streamsRun struct{ Names []string }

func (g *graph) runningOnly(names []string) error {
	for _, n := range allKept[*appStream](g) {
		if !slices.Contains(names, n.name) {
			return g.loop.apply(&streamsRun{Names: names})
		}
	}
	return nil
}

func (c *streamsRun) apply(g *graph) (effect, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	did := bookkeeping()
	for key, n := range g.kept {
		if s, ok := n.(*appStream); ok && !slices.Contains(c.Names, s.name) {
			did.nodes = append(did.nodes, s)
			g.drop(key)
		}
	}
	return did, nil
}

type dismissedStreamError struct{ Name string }

func (c *dismissedStreamError) apply(g *graph) (effect, error) {
	if g.streamRead(c.Name).Failing().IsZero() {
		return effect{}, errors.New("the stream " + c.Name + " has no error to dismiss")
	}
	g.changeStreamRead(c.Name, (*streams.StreamState).Worked)
	return changed(g.streamNode(c.Name)), nil
}

func (a *App) DismissStreamError(name string) error { return a.change(&dismissedStreamError{name}) }
