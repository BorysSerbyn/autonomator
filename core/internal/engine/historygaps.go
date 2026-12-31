package engine

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
)

func (n *runHistory) itsGaps() history.Gaps {
	if is := n.gaps.Load(); is != nil {
		return *is
	}
	return history.Gaps{}
}

func (n *runHistory) knowsItsGaps() bool { return n.gapsFrom.Load() != nil }

func (n *runHistory) looksForItsGaps(ctx context.Context) {
	if n.looker != nil && !n.knowsItsGaps() {
		_ = n.g.run(ctx, n.looker)
	}
}

func (n *runHistory) lookedBackFrom(now time.Time) (from time.Time, looks bool) {
	of := n.g.automation(n.name)
	if of == nil {
		return from, false
	}
	c, alone := of.standsAlone()
	from = of.toldOfGaps().since(now.Add(-c.CatchUpWindow))
	return from, alone && (!n.knowsItsGaps() || from.Before(*n.gapsFrom.Load()))
}

func (n *runHistory) looksBackForGaps(context.Context, *App, tryAgain) (ownChange[*runHistory], error) {
	from, looks := n.lookedBackFrom(time.Now())
	if !looks {
		return nil, nil
	}
	var is history.Gaps
	read := map[string]bool{}
	reads := func(e *history.Entry) {
		if e.Ended() {
			is, read[e.ID] = is.After(e), true
		}
	}
	err := n.runs.Since(from, reads)
	return func(n *runHistory) error {
		filed, _ := n.runs.Listed()
		for _, f := range filed {
			if !f.At.Before(from) && !read[n.name+"/"+f.ID] {
				if e, err := n.runs.Get(f.ID); err == nil {
					reads(&e)
				}
			}
		}
		n.gaps.Store(&is)
		return n.gapsFrom.holds(from)
	}, err
}

func (n *runHistory) staysOpen(gap history.Gap) bool {
	of := n.g.automation(n.name)
	return of != nil && of.toldOfGaps().keepsOpen(gap)
}

func (n *runHistory) letsGoOfGaps(from time.Time) error {
	if !n.knowsItsGaps() {
		return nil
	}
	is := n.itsGaps().Since(from, n.staysOpen)
	var errs []error
	for _, id := range is.TooLong() {
		_, filed, _ := strings.Cut(id, "/")
		e, err := n.runs.Get(filed)
		if err == nil {
			err = n.runs.Change(e.Cut())
		}
		errs = append(errs, err)
	}
	n.gaps.Store(new(is.Cut()))
	return errors.Join(errs...)
}
