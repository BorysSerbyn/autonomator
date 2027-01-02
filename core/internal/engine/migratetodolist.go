package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

type formerWait struct {
	id     string
	Since  time.Time             `json:"since"`
	Time   *time.Time            `json:"time"`
	Events []occurrence.Observed `json:"events"`
}

func (w formerWait) Filed() (string, time.Time)   { return w.id, w.Since }
func (w formerWait) FiledAs(id string) formerWait { w.id = id; return w }

func whatWaitedIsAList(a *App, _ secrets.Store) error {
	if err := a.Layout.sees(Hooks); err != nil {
		return err
	}
	l := a.Layout
	names, errs := l.eachHookIn(l.formerWaits(""))
	for _, name := range names {
		if err := l.itsWaitsAreAList(name); err != nil {
			errs = append(errs, leftAsIs(fmt.Errorf("what %s still has to run: %w", name, err)))
		}
	}
	_ = os.Remove(l.formerWaits(""))
	return errors.Join(errs...)
}

func (l Layout) eachHookIn(folders ...string) (names []string, errs []error) {
	names, err := Hooks.names(l)
	errs = []error{err}
	for _, path := range glob(filepath.Dir(l.formerPlacePath("")), "*.json") {
		names = append(names, strings.TrimSuffix(filepath.Base(path), ".json"))
	}
	for _, folder := range folders {
		of, err := history.Hooks(folder)
		names, errs = append(names, of...), append(errs, err)
	}
	slices.Sort(names)
	return slices.Compact(names), errs
}

type formerList struct{ *archive.Archive[formerItem] }

func (l Layout) formerList(name string) (formerList, error) {
	a, err := archive.Open(l.formerToDo(name), archive.Keep[formerItem]{While: func(formerItem) bool { return true }})
	return formerList{a}, err
}

func (l formerList) holds(what history.WhatFor) bool {
	return slices.ContainsFunc(l.Kept(), func(i formerItem) bool { return i.HasAnyOf(what) })
}

func (l formerList) adds(i formerItem) error {
	if i.IsOver() || l.holds(i.WhatFor) {
		return nil
	}
	_, err := l.Append(i)
	return err
}

func (l Layout) formerToDo(name string) string { return l.in("to-do", name) }

func (l Layout) formerWaits(name string) string { return l.in("waiting", name) }

func (l Layout) itsWaitsAreAList(name string) error {
	items, _ := l.formerList(name)
	runs, err := history.Runs(l.History(), name, archive.Keep[history.Entry]{While: func(e history.Entry) bool { return !e.Ended() }})
	if err != nil {
		logf("%s: its runs can't all be read: %v", name, err)
	}
	waits := convertsEach(l.formerWaits(name), func(w formerWait) error {
		return items.adds(formerItem{Since: w.Since, WhatFor: history.WhatFor{Time: w.Time, Events: w.Events}})
	})
	return errors.Join(waits, itsOpenRuns(runs, items))
}

func convertsEach[E archive.Entry[E]](folder string, convert func(E) error) error {
	former, unread := archive.Open(folder, archive.Keep[E]{While: func(E) bool { return true }})
	errs := []error{unread}
	for _, e := range former.Kept() {
		err := convert(e)
		if id, _ := e.Filed(); err == nil {
			err = former.Drop(id)
		}
		errs = append(errs, err)
	}
	_ = os.Remove(folder)
	return errors.Join(errs...)
}

func itsOpenRuns(runs *archive.Archive[history.Entry], items formerList) error {
	var errs []error
	for _, e := range runs.Kept() {
		if e.Ended() || e.Origin == occurrence.Manual {
			continue
		}
		i := formerItem{Since: e.StartedAt}
		of, some := e.WhatFor()
		if i.WhatFor = of; occurrence.CatchesUp(e.Origin) {
			i.WhatFor, some = history.WhatFor{}, true
		}
		i.Events = slices.DeleteFunc(slices.Clone(i.Events), func(ev occurrence.Observed) bool {
			return items.holds(history.WhatFor{Events: []occurrence.Observed{ev}})
		})
		err := items.adds(i)
		if id, _ := e.Filed(); err == nil && some && !e.Began() {
			err = runs.Drop(id)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}
