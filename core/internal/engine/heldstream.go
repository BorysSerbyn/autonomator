package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type stateAndLog struct {
	read   state.Value[streams.StreamState]
	opened state.Value[streams.Log]
}

func (n *stateAndLog) state() streams.StreamState {
	if st := n.read.Load(); st != nil {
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

func (n *stateAndLog) opensLog(g *graph, of thing, stream string) {
	opened, err := streams.OpenLog(g.app.Layout.StreamLog(stream))
	if err != nil {
		logf("%s: its log can't all be read: %v", stream, err)
	}
	g.movesWith(opened, of, of.Key())
	n.opened.Starts(&opened)
}

func (n *stateAndLog) readsFrom() string { return n.state().ReadsFrom(n.log()) }

func (n *stateAndLog) failing() evaluating.Input[*streams.Failure] {
	return evaluating.Of1(&n.read, func(is *streams.StreamState) *streams.Failure {
		if is == nil {
			return nil
		}
		return is.Failing
	})
}

func (n *stateAndLog) ended(w state.Write) {
	is := n.state()
	n.read.Store(w, &streams.StreamState{Cursor: is.Cursor, IsRead: is.IsRead})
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
	state.NamedValue[toRun]
	stream string
}

func (s *streamGoal) Called() string { return "whether " + s.stream + " should run" }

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

func (s *heldStream) cant(failing *streams.Failure) *problem.Problem {
	if failing == nil {
		return nil
	}
	return &problem.Problem{What: said.T("can't " + s.doing + ": " + failing.Error), Fix: s.fix, Severity: problem.Error, Quiet: s.fix.IsZero()}
}
