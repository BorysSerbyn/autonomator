package engine

import (
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type stateAndLog struct {
	subscribedTo
	inMemory bool
	held     atomic.Pointer[streams.StreamState]
	opened   atomic.Pointer[streams.Log]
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

func (n *stateAndLog) openLog(l Layout, stream string) {
	if n.opened.Load() != nil {
		return
	}
	if n.inMemory {
		n.opened.Store(new(streams.InMemory()))
		return
	}
	opened, err := streams.OpenLog(l.StreamLog(stream))
	if err != nil {
		logf("%s: its log can't all be read: %v", stream, err)
	}
	n.opened.Store(&opened)
}

func (n *stateAndLog) close() {
	n.held.Store(nil)
	n.opened.Store(nil)
}

type source func() (lines streams.Lines, key string, needed bool)

type heldStream struct {
	stateAndLog
	streams.Stream
	doing string
	from  source
}

func (s *heldStream) needed() (streams.Run, bool) {
	lines, key, needed := s.from()
	run := streams.Run{Stream: s.Stream, Key: key}
	run.Stream.Open = streams.Reading(lines)
	return run, needed
}

func (s *heldStream) failure() *problem.Problem {
	failing := s.log().Failing()
	if failing == nil {
		return nil
	}
	return &problem.Problem{What: said.T("can't " + s.doing + ": " + failing.Error), Severity: problem.Error, Quiet: true}
}
