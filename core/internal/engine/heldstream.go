package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type stateAndLog struct {
	inMemory bool
	held     value[streams.StreamState]
	opened   value[streams.Log]
	ended    value[bool]
}

func (n *stateAndLog) state() streams.StreamState {
	if st := n.held.Load(); st != nil {
		return *st
	}
	return streams.StreamState{}
}

func (n *stateAndLog) log() streams.Log {
	if l := n.opened.Load(); l != nil {
		return *l
	}
	return streams.Log{}
}

func (n *stateAndLog) openLog(g *graph, of statustree.Node, stream string) {
	if n.opened.Load() != nil {
		return
	}
	opened := streams.InMemory()
	if !n.inMemory {
		var err error
		if opened, err = streams.OpenLog(g.app.Layout.StreamLog(stream)); err != nil {
			logf("%s: its log can't all be read: %v", stream, err)
		}
	}
	goes := partOf(of.Key(), howFarGoes(stream))
	g.movesWith(opened, goes, of.Key())
	g.movesAs(of, partOf(of.Key(), logOf(stream)), opened.Failing, goes)
	n.opened.Store(&opened)
}

func (n *stateAndLog) keepsItsLog() bool { return !n.inMemory && n.opened.Load() != nil }

func (n *stateAndLog) close() {
	n.held.Store(nil)
	if n.inMemory {
		n.opened.Store(nil)
	} else {
		n.ended.Store(new(true))
	}
}

type toRun struct {
	of, key any
	polled  bool
	by      *streams.Runner
}

func (r toRun) Same(as toRun) bool { return r.key == as.key && r.by == as.by }

func (r *toRun) isPolled() bool { return r != nil && r.by != nil && r.polled }

func (r *toRun) isLive() bool { return r.of != nil && !r.polled }

type streamGoal struct {
	namedValue[toRun]
	stream string
}

func (s *streamGoal) name() string { return "whether " + s.stream + " should run" }

type source struct {
	of    evaluating.Input[any]
	lines func(of any) streams.Lines
}

func reads[Of comparable](of evaluating.Input[Of], lines func(Of) streams.Lines) source {
	return source{evaluating.Of1(of, unlessNone[Of]), func(of any) streams.Lines { return lines(of.(Of)) }}
}

func unlessNone[Of comparable](of Of) any {
	if of == *new(Of) {
		return nil
	}
	return of
}

type heldStream struct {
	stateAndLog
	streams.Stream
	doing string
	from  source
	goal  streamGoal
	fix   said.Text
}

func (s *heldStream) opens(of any) streams.Stream {
	is := s.Stream
	is.Open = streams.Reading(s.from.lines(of))
	return is
}

func howFarGoes(stream string) string { return "how far " + logOf(stream) + " goes" }

func logOf(stream string) string { return "the log of " + stream }

func (s *heldStream) cant(failing *streams.Failure) *problem.Problem {
	if failing == nil {
		return nil
	}
	return &problem.Problem{What: said.T("can't " + s.doing + ": " + failing.Error), Fix: s.fix, Severity: problem.Error, Quiet: s.fix.IsZero()}
}
