package engine

import (
	"errors"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func (g *graph) streamCalled(name string) (of thing, read *stateAndLog) {
	if s, ok := g.at(Streams, name).(*Stream); ok {
		return s, &s.stateAndLog
	}
	for _, n := range installed[thing](g) {
		for _, s := range n.tendedBy().streams {
			if s.Name == name {
				return n, &s.stateAndLog
			}
		}
	}
	return nil, &stateAndLog{}
}

func (g *graph) logKeptOf(name string) streams.Log {
	of, read := g.streamCalled(name)
	if of == nil {
		s, _ := g.keptIn(Streams, name).(*Stream)
		if s == nil {
			return streams.Log{}
		}
		of, read = s, &s.stateAndLog
	}
	return read.keptLog(g, of, name)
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
	to    []trigger
	fresh []occurrence.Observed
	jobs  []dispatch.Job
}

func (c *streamReading) apply(g *graph) error {
	of, read := g.streamCalled(c.Name)
	if of == nil {
		return nil
	}
	read.openLog(g, of, c.Name)
	is := read.state()
	var err error
	c.fresh, err = c.Read.To(&is, read.log(), c.givesJobs(g, !read.inMemory))
	read.held.Store(&is)
	return err
}

func (c *streamReading) givesJobs(g *graph, logged bool) (waitsFor func(ev occurrence.Observed) []string) {
	return func(ev occurrence.Observed) (who []string) {
		for _, j := range given(c.to, ev) {
			if n := g.automation(j.Hook()); n != nil && logged {
				takes, asItsOwn := n.takesOn(ev, c.Read.At)
				if !takes {
					continue
				}
				if j.TakenOn = asItsOwn; j.TakenOn {
					who = append(who, n.name)
				}
			}
			c.jobs = append(c.jobs, j)
		}
		return who
	}
}

type streamEnded struct{ name string }

func (c *streamEnded) apply(g *graph) error {
	if of, read := g.streamCalled(c.name); of != nil && !isInstalledStream(of) {
		read.close()
	}
	return nil
}

func isInstalledStream(of thing) bool { _, is := of.(*Stream); return is }

type dismissedStreamError struct{ Name string }

func (c *dismissedStreamError) apply(g *graph) error {
	_, read := g.streamCalled(c.Name)
	if read.log().Failing() == nil {
		return errors.New("the stream " + c.Name + " has no error to dismiss")
	}
	return read.log().Worked(time.Now())
}

func (c *Client) DismissStreamError(name string) error { return c.asks(&dismissedStreamError{name}) }
