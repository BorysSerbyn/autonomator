package engine

import (
	"errors"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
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

func (g *graph) streamRead(name string) streams.StreamState {
	_, read := g.streamCalled(name)
	return read.state()
}

func (g *graph) streamLog(name string) streams.Log {
	_, read := g.streamCalled(name)
	return read.log()
}

func (g *graph) withTheirContent(evs []occurrence.Observed) (whole, lost []occurrence.Observed, why error) {
	for _, ev := range evs {
		if ev.Data != nil {
			whole = append(whole, ev)
		} else if is, err := g.streamLog(ev.Stream).Whole(ev); err == nil {
			whole = append(whole, is)
		} else {
			lost, why = append(lost, ev), err
		}
	}
	return whole, lost, why
}

func (g *graph) eachLog(do func(stream string, log streams.Log)) {
	for n := range all[thing](g) {
		if s, is := n.(*Stream); is {
			do(s.name, s.log())
		}
		for _, s := range n.tendedBy().streams {
			if !s.inMemory {
				do(s.Name, s.log())
			}
		}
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
