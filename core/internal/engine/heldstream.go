package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/outside"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type stateAndLog struct {
	read   state.Value[streams.StreamState]
	logged state.Stored[streams.ReadOnlyLog, streams.Log]
}

func (n *stateAndLog) state() streams.StreamState {
	if st := n.read.Load(); st != nil {
		return *st
	}
	return streams.StreamState{}
}

func (n *stateAndLog) hasLog() bool { return n.logged.Read() != nil }

func (n *stateAndLog) log() streams.ReadOnlyLog {
	if n.hasLog() {
		return n.logged.Read()
	}
	return streams.Log{}
}

func (n *stateAndLog) opensLog(g *graph, stream string) {
	opened, err := streams.OpenLog(g.app.Layout.StreamLog(stream))
	if err != nil {
		logf("%s: its log can't all be read: %v", stream, err)
	}
	n.logged.Starts(opened, opened)
	opened.Tells(n.logged.Moved)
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

func (n *stateAndLog) isUp(w state.Write) {
	if is := n.state(); !is.IsRead || is.Failing != nil {
		is.IsRead, is.Failing = true, nil
		n.read.Store(w, &is)
	}
}

func (n *stateAndLog) ended(w state.Write) {
	is := n.state()
	n.read.Store(w, &streams.StreamState{Cursor: is.Cursor, IsRead: is.IsRead})
}

type toRun struct {
	of, key any
	polled  bool
	by      *outside.Runner
}

func (r toRun) Same(as toRun) bool { return r.key == as.key && r.by == as.by }

func (r *toRun) isPolled() bool { return r != nil && r.by != nil && r.polled }

func (r *toRun) isLive() bool { return r.of != nil && !r.polled }

type streamGoal struct {
	state.NamedValue[toRun]
	stream string
}

func (s *streamGoal) Called() string { return "whether " + s.stream + " should run" }

type source[E any] struct {
	of    evaluating.Input[any]
	tells func(of any) outside.Bringing[E]
}

func reads[Of comparable, E any](of evaluating.Input[Of], tells func(Of) outside.Bringing[E]) source[E] {
	return source[E]{evaluating.Of1(of, unlessNone[Of]), func(of any) outside.Bringing[E] { return tells(of.(Of)) }}
}

func always[E any](tells outside.Bringing[E]) source[E] {
	return reads(evaluating.Fixed(true), func(bool) outside.Bringing[E] { return tells })
}

func unlessNone[Of comparable](of Of) any {
	if of == *new(Of) {
		return nil
	}
	return of
}

type opening func(of any) func() (outside.Source, error)

func (from source[E]) opens(stream outside.Stream[E]) opening {
	return func(of any) func() (outside.Source, error) {
		return func() (outside.Source, error) { return stream.From(from.tells(of)), nil }
	}
}

type heldStream struct {
	stateAndLog
	name, doing string
	from        evaluating.Input[any]
	opens       opening
	goal        streamGoal
	fix         said.Text
}

func (s *heldStream) cant(failing *streams.Failure) *problem.Problem {
	if failing == nil {
		return nil
	}
	return &problem.Problem{What: said.T("can't " + s.doing + ": " + failing.Error), Fix: s.fix, Severity: problem.Error, Quiet: s.fix.IsZero()}
}
