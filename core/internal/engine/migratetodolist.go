package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/todo"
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
	l := a.Layout
	names, errs := l.eachHookIn(l.formerWaits(""))
	for _, name := range names {
		if err := l.itsWaitsAreAList(name); err != nil {
			errs = append(errs, leftAsIs(fmt.Errorf("what %s still has to run: %w", name, err)))
		}
	}
	_ = os.Remove(l.formerWaits(""))
	for _, key := range l.savedKeys() {
		if err := l.itsPlaceIsItsLists(key); err != nil {
			errs = append(errs, leftAsIs(fmt.Errorf("the place of %s on the clock: %w", calledByKey(key), err)))
		}
	}
	return errors.Join(errs...)
}

func (l Layout) eachHookIn(folders ...string) (names []string, errs []error) {
	names, err := Hooks.names(l)
	errs = []error{err}
	for _, folder := range folders {
		of, err := history.Hooks(folder)
		names, errs = append(names, of...), append(errs, err)
	}
	slices.Sort(names)
	return slices.Compact(names), errs
}

func (l Layout) formerWaits(name string) string { return l.in("waiting", name) }

func (l Layout) itsWaitsAreAList(name string) error {
	items, _ := todo.Open(l.ToDo(name))
	runs, err := history.Runs(l.History(), name, archive.Keep[history.Entry]{While: func(e history.Entry) bool { return !e.Ended() }})
	if err != nil {
		logf("%s: its runs can't all be read: %v", name, err)
	}
	waits := convertsEach(l.formerWaits(name), func(w formerWait) error {
		return items.Add(todo.Item{Since: w.Since, WhatFor: history.WhatFor{Time: w.Time, Events: w.Events}})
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

func itsOpenRuns(runs *archive.Archive[history.Entry], items todo.List) error {
	var errs []error
	for _, e := range runs.Kept() {
		if e.Ended() || e.Origin == occurrence.Manual {
			continue
		}
		i := todo.Item{Since: e.StartedAt}
		of, some := e.WhatFor()
		if i.WhatFor = of; occurrence.CatchesUp(e.Origin) {
			i.WhatFor, some = history.WhatFor{}, true
		}
		i.Events = slices.DeleteFunc(slices.Clone(i.Events), func(ev occurrence.Observed) bool { return items.Holds(todo.ForEvent(ev, ev.At)) })
		err := items.Add(i)
		if id, _ := e.Filed(); err == nil && some && !e.Began() {
			err = runs.Drop(id)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (l Layout) itsPlaceIsItsLists(key string) error {
	name, is := strings.CutPrefix(key, automationKey)
	if !is {
		return nil
	}
	raw, err := os.ReadFile(l.StateOf(key))
	var was atomicfile.States
	if err != nil || json.Unmarshal(raw, &was) != nil || was["clock"] == nil {
		return err
	}
	to := l.StateOf(toDoKey + name)
	if _, err := os.Stat(to); errors.Is(err, fs.ErrNotExist) {
		if err := atomicfile.WriteJSON(to, atomicfile.States{"clock": was["clock"]}); err != nil {
			return err
		}
	}
	delete(was, "clock")
	return atomicfile.WriteJSON(l.StateOf(key), was)
}
