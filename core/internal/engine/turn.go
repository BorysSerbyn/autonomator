package engine

import "errors"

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

var ErrStopped = errors.New("stopped on request")
