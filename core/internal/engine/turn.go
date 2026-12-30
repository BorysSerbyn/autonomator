package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func (n *automation) canStart(ctx context.Context, def *automationDefinition, needed Dependencies) error {
	if n.assess().Err() != nil || n.folderUnchecked() || needsAre(n, needed, isChecked) != nil || !n.knowsItsModel() {
		n.goesThroughItsLoops(ctx)
	}
	is := statusNow(n)
	red := statustree.DeepestRed(is.Below...)
	switch folder, unread := n.folderProblem(), needsAre(n, needed, isChecked); {
	case ctx.Err() != nil:
		return ctx.Err()
	case folder != nil:
		return refusal{folder.Err()}
	case n.folderUnchecked():
		return refusal{fmt.Errorf("its folder %s %s", n.folder(), noAnswer)}
	case red != nil:
		return unmetError{*red.Red(), red.Of}
	case unread != nil:
		return refusal{unread}
	}
	for _, cant := range problem.Errors(automationAndItsNeeds{n.name, def, inACircle(n.name, n.circles.Load())}.cantAct(statustree.Offered(is.Below))) {
		return cant.Err()
	}
	return nil
}

func (n *automation) goesThroughItsLoops(ctx context.Context) {
	var checks, sensors, controllers, actuators []Hook
	add := func(to *[]Hook, hooks ...Hook) {
		for _, h := range hooks {
			if h != nil && h.inForce() && !slices.Contains(checks, h) {
				*to = append(*to, h)
			}
		}
	}
	for of := range withAllBelow(n) {
		add(&checks, of.check())
		add(&sensors, of.tendedBy().sensors...)
		add(&controllers, of.tendedBy().controllers...)
		add(&actuators, of.tendedBy().actuators...)
	}
	for _, hooks := range [][]Hook{checks, sensors, controllers, actuators} {
		_ = n.g.run(ctx, hooks...)
	}
}

func claimFor(ns []need, by statustree.Node, holds bool) *appsClaimed {
	c := &appsClaimed{by: by}
	for _, n := range ns {
		if e, is := n.to.(*ExternalApp); is && !n.off {
			c.use = append(c.use, e)
		} else if is && holds {
			c.hold = append(c.hold, e)
		}
	}
	return c
}

var ErrStopped = errors.New("stopped on request")

var stoppedWhileWaiting = said.T("stopped on request (", said.Cmd("stop"), ") while waiting for its turn").String()
