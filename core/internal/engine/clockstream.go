package engine

import (
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type clockStream struct{ state atomic.Pointer[clock.State] }

func (g *graph) clock() *clockStream {
	n, _ := known(g, &clockStream{})
	return n
}

func (*clockStream) Name() string                { return theClock }
func (n *clockStream) Key() string               { return streamKey + n.Name() }
func (*clockStream) Below() []statustree.Node    { return nil }
func (*clockStream) Notifies() bool              { return false }
func (*clockStream) Verdict() statustree.Verdict { return statustree.Verdict{} }
func (*clockStream) belowTheApp()                {}

func (n *clockStream) ticked() clock.State {
	if st := n.state.Load(); st != nil {
		return *st
	}
	return clock.State{}
}

const schedulerGrace = 2 * time.Minute

func (n *clockStream) passedOver(name string, s occurrence.Schedule, now time.Time) (time.Time, bool) {
	ticked := n.ticked().Ticked
	if ticked == nil || s == "" {
		return time.Time{}, false
	}
	next, err := s.Next(name, *ticked)
	return next.At(), err == nil && now.Sub(next.At()) > schedulerGrace
}

func (n *clockStream) saved() any {
	if st := n.ticked(); st != (clock.State{}) {
		return st
	}
	return nil
}

func (n *clockStream) restore(s atomicfile.States, key string) error {
	st, err := atomicfile.Load[clock.State](s, key)
	n.state.Store(&st)
	return err
}
