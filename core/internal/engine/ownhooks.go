package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

type hookOwner interface {
	statustree.Node
	Flow() Flow
	ownHooks() []*Hook
}

var (
	sensing     = Flow{In: In{Outside: true, State: true}, Out: Out{State: Direct}}
	controlling = Flow{In: In{State: true}, Out: Out{State: Direct}}
	actuating   = Flow{In: In{State: true}, Out: Out{Outside: Direct}}
	reporting   = Flow{In: In{Status: true}, Out: Out{Outside: Indirect, State: Indirect}}
)

type ownsAHook struct{ hook *Hook }

func (o ownsAHook) Name() string           { return o.hook.Name }
func (ownsAHook) Below() []statustree.Node { return nil }
func (ownsAHook) Notifies() bool           { return false }
func (o ownsAHook) Verdict() statustree.Verdict {
	return statustree.Verdict{Problems: failedRun(o.hook, o.hook.Name, problem.Attention)}
}
func (o ownsAHook) ownHooks() []*Hook { return []*Hook{o.hook} }
func (ownsAHook) belowTheApp()        {}
