package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type hookOwner interface {
	statustree.Node
	ownHooks() []*Hook
}

type gatherer struct {
	hook     *Hook
	severity problem.Severity
}

func newGatherer(h *Hook) *gatherer { return &gatherer{hook: h, severity: problem.Attention} }

func (n *gatherer) Name() string                { return n.hook.Name }
func (n *gatherer) Key() string                 { return "gatherer:" + n.hook.Name }
func (*gatherer) Target() runstatus.Target      { return runstatus.Target{Action: "show-app"} }
func (*gatherer) Below() []statustree.Node      { return nil }
func (*gatherer) Notifies() bool                { return false }
func (n *gatherer) Problems() []problem.Problem { return failedRun(n.hook, n.severity) }
func (n *gatherer) unread() bool                { return n.hook.LastRun() == nil }
