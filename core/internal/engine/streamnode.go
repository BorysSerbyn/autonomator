package engine

import (
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type streamNode interface {
	statustree.Node
	state() streams.StreamState
	reading() *atomic.Pointer[streams.StreamState]
	log() streams.Log
}

type stateAndLog struct {
	held   atomic.Pointer[streams.StreamState]
	opened atomic.Pointer[streams.Log]
}

func (n *stateAndLog) state() streams.StreamState {
	if st := n.held.Load(); st != nil {
		return *st
	}
	return streams.StreamState{}
}

func (n *stateAndLog) reading() *atomic.Pointer[streams.StreamState] { return &n.held }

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
	opened, err := streams.OpenLog(l.StreamLog(stream))
	if err != nil {
		logf("%s: its log can't all be read: %v", stream, err)
	}
	n.opened.Store(&opened)
}
