package engine

import (
	"context"
	"errors"
	"strconv"
	"sync/atomic"
)

var claimsMade atomic.Uint64

func newClaim(by string) *appsClaimed {
	return &appsClaimed{ID: by + "#" + strconv.FormatUint(claimsMade.Add(1), 10), By: by}
}

func claimFor(ns []need, by string, holds bool) (*appsClaimed, error) {
	if stops, p := whatStops(ns); p != nil {
		return nil, unmetError{*p, stops}
	}
	c := newClaim(by)
	for _, n := range ns {
		if holds || !n.off {
			n.to.claim(c, n.off)
		}
	}
	return c, nil
}

type turns func(ctx context.Context, c *appsClaimed, waiting func(reason string)) (release func(), err error)

func (r *automationRun) takeTurn(ctx context.Context, c *appsClaimed, waiting func(reason string)) (release func(), err error) {
	switch {
	case len(c.apps()) == 0:
		return func() {}, nil
	case r.turns == nil:
		return nil, errors.New("only the daemon opens and closes the apps a run needs")
	}
	return r.turns(ctx, c, waiting)
}

var ErrStopped = errors.New("stopped on request")
