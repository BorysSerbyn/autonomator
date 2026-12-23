package engine

import (
	"errors"
	"maps"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type appStream struct {
	name string
	stateAndLog
}

func (n *appStream) joined(g *graph) {
	if _, ok := builtIn(n.name); ok {
		n.openLog(g.app.Layout, n.name)
	}
}

func (n *appStream) Name() string           { return n.name }
func (n *appStream) Key() string            { return streamKey + n.Name() }
func (*appStream) Below() []statustree.Node { return nil }
func (*appStream) Notifies() bool           { return false }
func (*appStream) leavesByItself()          {}
func (n *appStream) Verdict() statustree.Verdict {
	failing := n.state().Error
	if failing == "" {
		return statustree.Verdict{}
	}
	return statustree.Verdict{Problems: []problem.Problem{{What: said.T("can't " + doing(streams.Stream{Name: n.name}) + ": " + failing), Severity: problem.Error}}}
}

func (g *graph) stream(name string) streamNode {
	for _, s := range installed[*Stream](g) {
		if s.name == name {
			return s
		}
	}
	return keep(g, &appStream{name: name})
}

func (g *graph) streamRead(name string) streams.StreamState { return g.stream(name).state() }

func (g *graph) streamCursor(name string) string { return g.stream(name).log().Cursor() }

type streamReading struct {
	Name  string
	Read  streams.Read
	fresh []occurrence.Observed
}

func (c *streamReading) apply(g *graph) (effect, error) {
	n := g.stream(c.Name)
	was, log := n.state(), n.log()
	is, from := was, log.Cursor()
	var err error
	c.fresh, err = c.Read.To(&is, log)
	n.setState(is)
	switch {
	case was.Error != is.Error:
		return changed(n), err
	case same(was, is) && len(c.fresh) == 0 && from == log.Cursor():
		return effect{}, err
	}
	return bookkeeping(n), err
}

func (g *graph) streamLogs() map[string]streams.Log {
	out := map[string]streams.Log{}
	for _, n := range allKept[*appStream](g) {
		out[n.name] = n.log()
	}
	for _, s := range installed[*Stream](g) {
		out[s.name] = s.log()
	}
	maps.DeleteFunc(out, func(_ string, l streams.Log) bool { return l == streams.Log{} })
	return out
}

type streamEventsDropped struct {
	Stream string
	IDs    []string
}

func (c *streamEventsDropped) apply(g *graph) (effect, error) {
	return changed(), g.streamLogs()[c.Stream].Drop(c.IDs...)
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
	n := g.stream(c.Name)
	st := n.state()
	if st.Error == "" {
		return effect{}, errors.New("the stream " + c.Name + " has no error to dismiss")
	}
	st.Worked()
	n.setState(st)
	return changed(n), nil
}

func (a *App) DismissStreamError(name string) error { return a.change(&dismissedStreamError{name}) }
