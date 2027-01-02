package engine

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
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
	if on == nil || on.Until != nil {
		return false
	}
	if _, comes := on.Schedule.Latest(hook, before, at); !comes {
		return false
	}
	p.Listening = &formerListens{Schedule: on.Schedule, Since: occurrence.Earlier(on.Since, before)}
	p.UpTo = occurrence.Later(p.UpTo, at)
	return true
}

func (p *formerPlace) isOver() bool {
	return len(p.Missed) == 0 && (p.Listening == nil || p.Listening.Until == nil)
}

func eachIsOnSince(a *App, _ secrets.Store) error {
	var errs []error
	for _, key := range a.Layout.savedKeys() {
		name, is := strings.CutPrefix(key, automationKey)
		place := a.Layout.formerClock(name)
		if !is || place.isOver() && a.Layout.wasOnSince(name, place) == nil {
			continue
		}
		if a.graph != nil {
			return leftAsIs(errWaitsForStart)
		}
		if err := a.Layout.keepsWhatItsPlaceSaid(name, place); err != nil {
			errs = append(errs, leftAsIs(fmt.Errorf("where %s was on the clock: %w", name, err)))
		}
	}
	return errors.Join(errs...)
}

func (l Layout) formerClock(name string) (was formerPlace) {
	is, _ := atomicfile.ReadStates(l.StateOf(automationKey + name))
	was, _ = atomicfile.Load[formerPlace](is, "clock")
	return was
}

func (l Layout) keepsWhatItsPlaceSaid(name string, place formerPlace) error {
	if err := errors.Join(l.timesLetGoOf(name, place), l.arentRun(name, l.windowsMissed(name, place))); err != nil {
		return err
	}
	return editsState(l, name, "onSince", func(is *occurrence.OnSince) *occurrence.OnSince {
		was := l.wasOnSince(name, place)
		if was == nil || is != nil && !was.Since.Before(is.Since) {
			return is
		}
		return was
	})
}

func (l Layout) timesLetGoOf(name string, place formerPlace) error {
	on := place.Listening
	if on == nil || on.Until == nil {
		return nil
	}
	runs, err := history.Runs(l.History(), name, archive.Keep[history.Entry]{})
	if err != nil {
		logf("%s: its runs can't all be read: %v", name, err)
	}
	stands, most, ran := l.eachOfItsRunsCounts(name), 1, on.Since
	if stands {
		most = runstatus.MaxGaps
	}
	if err := runs.Since(on.Since, func(e *history.Entry) {
		if isATimesRun(*e) {
			ran = occurrence.Later(ran, *e.For)
		}
	}); err != nil {
		logf("%s: its runs can't all be read, for what it still has to run: %v", name, err)
	}
	why := "its schedule was edited"
	if !l.wasOn(name) || l.scheduleOf(name) == on.Schedule {
		why = "it was turned off"
	}
	for _, at := range on.Schedule.Newest(most, on.Since, *on.Until) {
		if !at.After(ran) {
			continue
		}
		if err := isNotRun(runs, stands, occurrence.At(name, occurrence.OnEvent, at), stoppedWaiting(nil, "not run: "+why+" while it waited for its turn")); err != nil {
			return err
		}
	}
	return nil
}

func (l Layout) windowsMissed(name string, place formerPlace) (evs []occurrence.Observed) {
	d, err := l.parsed(name)
	if err != nil || d.On == nil || d.Expect == nil {
		return nil
	}
	e, _ := d.Expect.Expectation("expect")
	for _, opened := range place.Missed {
		evs = append(evs, e.MissedEvent(d.On.Stream, opened))
	}
	return evs
}

func (l Layout) scheduleOf(name string) occurrence.Schedule {
	d, err := l.parsed(name)
	if err != nil {
		return ""
	}
	is, _ := atomicfile.ReadStates(l.StateOf(automationKey + name))
	chosen, _ := atomicfile.Load[map[string]string](is, "settings")
	vals, err := d.With(chosen)
	if err != nil {
		return ""
	}
	return occurrence.Schedule(vals.String(d.Key("schedule")))
}

func (l Layout) wasOnSince(name string, place formerPlace) *occurrence.OnSince {
	if !l.wasOn(name) {
		return nil
	}
	if on := place.Listening; on != nil {
		schedule, since := on.Schedule, on.Since
		if on.Until != nil {
			schedule, since = l.scheduleOf(name), *on.Until
		}
		if schedule == "" {
			return nil
		}
		return &occurrence.OnSince{ListensTo: occurrence.ListensTo{Schedule: schedule}, Since: since}
	}
	d, err := l.parsed(name)
	if err != nil || d.On == nil {
		return nil
	}
	on := occurrence.OnSince{ListensTo: occurrence.ListensTo{Stream: d.On.Stream, Type: d.On.Type}, Since: l.trustedAs(name).TrustedAt}
	if d.Expect == nil {
		return &on
	}
	on.Expect = occurrence.Schedule(d.Expect.Schedule)
	if place.Expected != nil {
		on.Since = *place.Expected
	}
	return &on
}
