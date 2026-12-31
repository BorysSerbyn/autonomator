package engine

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func (l Layout) formerPlace(name string) string {
	return filepath.Join(l.State(), "to-do", name+".json")
}

func (l Layout) convertedToDo(name string) string { return l.in("to-do-converted", name) }

func (l Layout) isConverted(name string, i formerItem) error {
	return movesTo(l.convertedToDo(name), filepath.Join(l.formerToDo(name), i.id+".json"))
}

func movesTo(folder, path string) error {
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	return os.Rename(path, filepath.Join(folder, filepath.Base(path)))
}

type whatWaited struct {
	Layout
	name       string
	runs       *archive.Archive[history.Entry]
	place      occurrence.Place
	eachCounts bool
}

func (l Layout) whatWaitsIsWhereItCame(name string) error {
	items, unread := l.formerList(name)
	place, err := l.whereItWas(name)
	if err != nil {
		return err
	}
	runs, err := history.Runs(l.History(), name, archive.Keep[history.Entry]{})
	if err != nil {
		return err
	}
	was := whatWaited{l, name, runs, place, l.eachOfItsRunsCounts(name)}
	errs := []error{unread, was.countsWhatWasCutOff()}
	var done []formerItem
	for _, i := range slices.Backward(items.Kept()) {
		if i.Gap != nil {
			continue
		}
		if err := was.stillWaits(i); err != nil {
			errs = append(errs, err)
			continue
		}
		done = append(done, i)
	}
	if err := was.keepsItsPlace(); err != nil {
		return errors.Join(append(errs, err)...)
	}
	for _, i := range done {
		errs = append(errs, l.isConverted(name, i))
	}
	_ = os.Remove(l.formerToDo(name))
	return errors.Join(errs...)
}

func (w *whatWaited) countsWhatWasCutOff() error {
	if !w.eachCounts {
		return nil
	}
	var errs []error
	w.tellsUnread(w.runs.Since(time.Time{}, func(e *history.Entry) {
		if e.IsDue() && !e.Ended() && !e.StandsAlone {
			e.StandsAlone = true
			errs = append(errs, w.runs.Change(*e))
		}
	}))
	return errors.Join(errs...)
}

func (w *whatWaited) tellsUnread(err error) {
	if err != nil {
		logf("%s: its runs can't all be read, for what it still has to run: %v", w.name, err)
	}
}

func (l Layout) eachOfItsRunsCounts(name string) bool {
	d, err := l.parsed(name)
	if err != nil {
		return true
	}
	is, _ := atomicfile.ReadStates(l.StateOf(automationKey + name))
	chosen, _ := atomicfile.Load[map[string]string](is, "settings")
	vals, err := d.With(chosen)
	return err != nil || vals.String(d.Key("each-run")) == settings.EachRunStandsAlone
}

func (l Layout) whereItWas(name string) (place occurrence.Place, err error) {
	raw, err := os.ReadFile(l.formerPlace(name))
	if errors.Is(err, fs.ErrNotExist) {
		raw, err = os.ReadFile(l.StateOf(automationKey + name))
	}
	if errors.Is(err, fs.ErrNotExist) {
		return place, nil
	}
	var was struct {
		Clock occurrence.Place `json:"clock"`
	}
	if err == nil {
		err = json.Unmarshal(raw, &was)
	}
	return was.Clock, err
}

func (w *whatWaited) keepsItsPlace() error {
	if is := w.place.Kept(); is != nil {
		if err := editsState(w.Layout, w.name, "clock", func(occurrence.Place) occurrence.Place { return *is }); err != nil {
			return err
		}
	}
	if !exists(w.formerPlace(w.name)) {
		return nil
	}
	return movesTo(w.convertedToDo(w.name), w.formerPlace(w.name))
}

func (w *whatWaited) stillWaits(i formerItem) error {
	left, ranLater, err := w.whatHasNoLine(i)
	if err != nil || left.IsOver() {
		return err
	}
	if left.Time != nil {
		if !ranLater && w.place.StillOwes(w.name, *left.Time) {
			return nil
		}
		return w.isNotRun(occurrence.At(w.name, occurrence.OnEvent, left.Time.Local()), "not run")
	}
	for _, ev := range left.Events {
		if w.place.StillOwesThatNothingCame(ev) {
			continue
		}
		waits, err := w.waitsOnItsStream(w.name, ev, i.Since)
		if err == nil && !waits {
			err = w.isNotRun(occurrence.Of(w.name, occurrence.OnEvent, ev), "not run: its stream "+ev.Stream+" isn't installed")
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (w *whatWaited) whatHasNoLine(i formerItem) (left history.WhatFor, ranLater bool, err error) {
	left = i.WhatFor
	var errs []error
	w.tellsUnread(w.runs.Since(i.from(), func(e *history.Entry) {
		if !e.IsDue() {
			return
		}
		ranLater = ranLater || i.Time != nil && isATimesRun(*e) && e.For.After(*i.Time)
		ran, rest := left.RanIn(e)
		if ran.IsOver() {
			return
		}
		if left = rest; w.eachCounts && e.Ended() && e.Outcome != runstatus.OutcomeSuccess && !e.StandsAlone {
			e.StandsAlone = true
			errs = append(errs, w.runs.Change(*e))
		}
	}))
	return left, ranLater, errors.Join(errs...)
}

func (w *whatWaited) isNotRun(why occurrence.Actual, reason string) error {
	now := time.Now()
	run := runstatus.Run{StartedAt: why.At(), FinishedAt: &now, Outcome: runstatus.OutcomeMissed, Reason: reason}
	_, err := w.runs.Append(history.Entry{Run: forOccurrence(run, why), Events: why.Observed(), StandsAlone: w.eachCounts})
	return err
}

func (l Layout) waitsOnItsStream(name string, ev occurrence.Observed, since time.Time) (waits bool, err error) {
	if _, own := builtIn(ev.Stream); !own && !exists(Streams.file(l, ev.Stream)) || !exists(l.StreamLog(ev.Stream)) {
		return false, nil
	}
	log, _ := streams.OpenLog(l.StreamLog(ev.Stream))
	ev.Heard = since
	return true, log.WaitsAlsoFor(ev, name)
}
