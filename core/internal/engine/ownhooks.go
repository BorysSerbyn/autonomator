package engine

import "github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"

type ownsHooks interface {
	statustree.Node
	ownHooks() []*Hook
	ownHook(name string) *Hook
}

var (
	sensing     = Flow{In: In{Outside: true, State: true}, Out: Out{State: Direct}}
	controlling = Flow{In: In{State: true}, Out: Out{State: Direct}}
	actuating   = Flow{In: In{State: true}, Out: Out{Outside: Direct}}
	reporting   = Flow{In: In{Status: true}, Out: Out{Outside: Indirect, State: Indirect}}
)
