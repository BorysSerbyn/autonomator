package engine

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

type formerPlace struct {
	Listening *formerListens `json:"listening,omitempty"`
	Expected  *time.Time     `json:"expected,omitempty"`
	Missed    []time.Time    `json:"missed,omitempty"`
	UpTo      time.Time      `json:"upTo,omitzero"`
}

type formerListens struct {
	Schedule occurrence.Schedule `json:"schedule"`
	Since    time.Time           `json:"since"`
	Until    *time.Time          `json:"until,omitempty"`
}

func (p *formerPlace) stillOwes(hook string, at time.Time) bool {
	on, before := p.Listening, at.Add(-time.Second)
	if on == nil {
		return false
	}
	if _, comes := on.Schedule.Latest(hook, before, at); !comes {
		return false
	}
	p.Listening = &formerListens{Schedule: on.Schedule, Since: occurrence.Earlier(on.Since, before)}
	p.UpTo = occurrence.Later(p.UpTo, at)
	return true
}

func (p *formerPlace) stillOwesThatNothingCame(missed occurrence.Observed) bool {
	from, _ := missed.Data["from"].(string)
	opened, err := time.Parse(time.RFC3339, from)
	if err != nil || missed.Type != occurrence.Missed {
		return false
	}
	if !slices.ContainsFunc(p.Missed, opened.Equal) {
		p.Missed = append(p.Missed, opened)
	}
	return true
}

func eachIsOnSince(a *App, _ secrets.Store) error {
	var errs []error
	for _, key := range a.Layout.savedKeys() {
		name, is := strings.CutPrefix(key, automationKey)
		if !is || a.Layout.wasOnSince(name, a.Layout.formerClock(name)) == nil {
			continue
		}
		if a.graph != nil {
			return leftAsIs(errWaitsForStart)
		}
		if err := a.Layout.isOnSince(name, a.Layout.formerClock(name)); err != nil {
			errs = append(errs, leftAsIs(fmt.Errorf("since when %s is on: %w", name, err)))
		}
	}
	return errors.Join(errs...)
}

func (l Layout) formerClock(name string) (was formerPlace) {
	is, _ := atomicfile.ReadStates(l.StateOf(automationKey + name))
	was, _ = atomicfile.Load[formerPlace](is, "clock")
	return was
}

func (l Layout) isOnSince(name string, place formerPlace) error {
	return editsState(l, name, "onSince", func(is *occurrence.OnSince) *occurrence.OnSince {
		was := l.wasOnSince(name, place)
		if was == nil || is != nil && !was.Since.Before(is.Since) {
			return is
		}
		return was
	})
}

func (l Layout) wasOnSince(name string, place formerPlace) *occurrence.OnSince {
	is, _ := atomicfile.ReadStates(l.StateOf(automationKey + name))
	if paused, _ := atomicfile.Load[*pause](is, "paused"); paused != nil {
		return nil
	}
	if on := place.Listening; on != nil {
		if on.Until != nil {
			return nil
		}
		return &occurrence.OnSince{ListensTo: occurrence.ListensTo{Schedule: on.Schedule}, Since: on.Since}
	}
	d, err := l.parsed(name)
	trusted := l.trustedAs(name)
	if err != nil || d.On == nil || trusted == nil {
		return nil
	}
	on := occurrence.OnSince{ListensTo: occurrence.ListensTo{Stream: d.On.Stream, Type: d.On.Type}, Since: trusted.TrustedAt}
	if d.Expect == nil {
		return &on
	}
	on.Expect = occurrence.Schedule(d.Expect.Schedule)
	if place.Expected != nil {
		on.Since = *place.Expected
	}
	for _, opened := range place.Missed {
		on.Since = occurrence.Earlier(on.Since, opened.Add(-time.Nanosecond))
	}
	return &on
}
