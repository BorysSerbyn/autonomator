package engine

import (
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type streamMemory struct {
	read atomic.Pointer[streams.StreamState]
	seen atomic.Pointer[streams.Seen]
}

type readStream interface {
	statustree.Node
	memory() *streamMemory
}

func (m *streamMemory) memory() *streamMemory { return m }

func (m *streamMemory) reading() streams.StreamState {
	if st := m.read.Load(); st != nil {
		return *st
	}
	return streams.StreamState{}
}

func (m *streamMemory) seenEvents() streams.Seen {
	if s := m.seen.Load(); s != nil {
		return *s
	}
	return streams.Seen{}
}

func (m *streamMemory) openSeen(l Layout, stream string) {
	if m.seen.Load() != nil {
		return
	}
	opened, err := streams.OpenSeen(l.Seen(stream))
	if err != nil {
		logf("%s: the events it has seen can't all be read: %v", stream, err)
	}
	m.seen.Store(&opened)
}
