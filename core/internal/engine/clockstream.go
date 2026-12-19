package engine

import (
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type clockStream struct{ state atomic.Pointer[clock.State] }

func (g *graph) clock() *clockStream {
	n, _ := known(g, &clockStream{})
	return n
}

func (*clockStream) Name() string                { return "the clock" }
func (*clockStream) Kind() runstatus.Kind        { return runstatus.KindStream }
func (*clockStream) Target() runstatus.Target    { return runstatus.Target{Action: "show-app"} }
func (*clockStream) Below() []statustree.Node    { return nil }
func (*clockStream) Notifies() bool              { return false }
func (*clockStream) Problems() []problem.Problem { return nil }
func (*clockStream) belowTheApp()                {}

func (n *clockStream) ticked() clock.State {
	if st := n.state.Load(); st != nil {
		return *st
	}
	return clock.State{}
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
