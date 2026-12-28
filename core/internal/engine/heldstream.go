package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type stateAndLog struct {
	subscribedTo
	inMemory bool
	held     ownValue[streams.StreamState]
	opened   ownValue[streams.Log]
	onDisk   ownValue[streams.Log]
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
	opened := n.keptLog(g, of, stream)
	if n.inMemory {
		opened = streams.InMemory()
		g.tellsHowFarItGoes(of, stream, opened)
	}
	n.opened.Store(&opened)
}

func (n *stateAndLog) keptLog(g *graph, of statustree.Node, stream string) streams.Log {
	if kept := n.onDisk.Load(); kept != nil {
		return *kept
	}
	if n.inMemory {
		return streams.Log{}
	}
	kept, err := streams.OpenLog(g.app.Layout.StreamLog(stream))
	if err != nil {
		logf("%s: its log can't all be read: %v", stream, err)
	}
	g.tellsHowFarItGoes(of, stream, kept)
	n.onDisk.Store(&kept)
	return kept
}

func (g *graph) tellsHowFarItGoes(of statustree.Node, stream string, log streams.Log) {
	g.tells(of, "how far "+logOf(stream)+" goes", log, itsOwn)
	g.tellsWhatMoved(of, logOf(stream), log, anyone, log.Failing)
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

func logOf(stream string) string { return "the log of " + stream }

func (s *heldStream) cant(failing *streams.Failure) *problem.Problem {
	if failing == nil {
		return nil
	}
	return &problem.Problem{What: said.T("can't " + s.doing + ": " + failing.Error), Severity: problem.Error, Quiet: true}
}
