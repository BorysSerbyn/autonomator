package engine

import (
	"cmp"
	"context"
	"errors"
	"strconv"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

var claimsMade atomic.Uint64

func newClaim(by string) *appsClaimed {
	return &appsClaimed{ID: by + "#" + strconv.FormatUint(claimsMade.Add(1), 10), By: by}
}

func claimFor(ns []need, by string, holds bool) (*appsClaimed, error) {
	if p := conflictIn(ns); p != nil {
		return nil, p.Err()
	}
	c := newClaim(by)
	for _, n := range ns {
		if p := blocking(n.to); p != nil {
			return nil, unmetError{*p, cmp.Or(n.to.outcome(), runstatus.OutcomeFailed)}
		}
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
