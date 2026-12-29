package engine

import (
	"errors"
	"fmt"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/gaps"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/waits"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func whatsStillToDoIsAnItem(a *App, _ secrets.Store) error {
	names, err := Hooks.names(a.Layout)
	errs := []error{err}
	for _, name := range names {
		if err := a.Layout.itsOpenRunsAreItems(name); err != nil {
			errs = append(errs, leftAsIs(fmt.Errorf("the runs of %s that aren't over: %w", name, err)))
		}
	}
	return errors.Join(errs...)
}

func (l Layout) itsOpenRunsAreItems(name string) error {
	runs, _ := history.Runs(l.History(), name, archive.Keep[history.Entry]{While: func(e history.Entry) bool { return !e.Ended() }})
	if len(runs.Kept()) == 0 {
		return nil
	}
	items, _ := waits.Open(l.Waiting(name))
	owed, _ := gaps.Open(l.Gaps(name))
	var errs []error
	for _, e := range runs.Kept() {
		is, err := isAnItem(items, e)
		is = is || occurrence.CatchesUp(e.Origin) && slices.ContainsFunc(owed.Taken(), func(g runstatus.Gap) bool { return g.Occurrence == e.Occurrence })
		if id, _ := e.Filed(); err == nil && is && !e.Began() {
			err = runs.Drop(id)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func isAnItem(items waits.Log, e history.Entry) (bool, error) {
	if isATimesRun(e) {
		_, err := items.AddTime(*e.For, e.StartedAt)
		return true, err
	}
	if e.Origin != occurrence.OnEvent {
		return false, nil
	}
	var errs []error
	for _, ev := range e.Events {
		if !items.Holds(ev) {
			_, err := items.Add(ev, e.StartedAt)
			errs = append(errs, err)
		}
	}
	return len(e.Events) > 0, errors.Join(errs...)
}
