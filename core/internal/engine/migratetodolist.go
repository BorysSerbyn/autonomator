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
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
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

type formerGap struct {
	runstatus.Gap
	id        string
	Closed    *time.Time    `json:"closed"`
	Dismissed bool          `json:"dismissed"`
	CatchUp   *todo.CatchUp `json:"catchUp"`
}

func (g formerGap) Filed() (string, time.Time)  { return g.id, g.At }
func (g formerGap) FiledAs(id string) formerGap { g.id = id; return g }

func whatsLeftToRunIsAList(a *App, _ secrets.Store) error {
	l := a.Layout
	names, err := Hooks.names(l)
	errs := []error{err}
	for _, folder := range []string{l.formerWaits(""), l.formerGaps("")} {
		of, err := history.Hooks(folder)
		names, errs = append(names, of...), append(errs, err)
	}
	slices.Sort(names)
	for _, name := range slices.Compact(names) {
		if err := l.itsToDoList(name); err != nil {
			errs = append(errs, leftAsIs(fmt.Errorf("what %s still has to run: %w", name, err)))
		}
	}
	for _, folder := range []string{l.formerWaits(""), l.formerGaps("")} {
		_ = os.Remove(folder)
	}
	for _, key := range l.savedKeys() {
		if err := l.itsPlaceIsItsLists(key); err != nil {
			errs = append(errs, leftAsIs(fmt.Errorf("the place of %s on the clock: %w", calledByKey(key), err)))
		}
	}
	return errors.Join(errs...)
}

func (l Layout) formerWaits(name string) string { return l.in("waiting", name) }
func (l Layout) formerGaps(name string) string  { return l.in("gaps", name) }

func (l Layout) itsToDoList(name string) error {
	items, _ := todo.Open(l.ToDo(name))
	runs, err := history.Runs(l.History(), name, archive.Keep[history.Entry]{While: func(e history.Entry) bool { return !e.Ended() }})
	if err != nil {
		logf("%s: its runs can't all be read: %v", name, err)
	}
	return errors.Join(l.itsFormerWaits(name, items), itsOpenRuns(runs, items), l.itsFormerGaps(name, runs, items))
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

func (l Layout) itsFormerWaits(name string, items todo.List) error {
	return convertsEach(l.formerWaits(name), func(w formerWait) error {
		return items.Add(todo.Item{Since: w.Since, WhatFor: history.WhatFor{Time: w.Time, Events: w.Events}})
	})
}

func itsOpenRuns(runs *archive.Archive[history.Entry], items todo.List) error {
	var errs []error
	for _, e := range runs.Kept() {
		if e.Ended() || e.Origin == occurrence.Manual {
			continue
		}
		of, some := e.WhatFor()
		if occurrence.CatchesUp(e.Origin) {
			of, some = history.WhatFor{}, true
		}
		err := items.Add(todo.Item{Since: e.StartedAt, WhatFor: of}.Without(items.Waiting()))
		if id, _ := e.Filed(); err == nil && some && !e.Began() {
			err = runs.Drop(id)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (l Layout) itsFormerGaps(name string, runs *archive.Archive[history.Entry], items todo.List) error {
	had, err := items.All()
	return errors.Join(err, convertsEach(l.formerGaps(name), func(g formerGap) error {
		i := todo.Item{Since: g.At, Gap: &todo.Gap{Origin: g.Origin, Outcome: g.Outcome, Reason: g.Reason, ReasonSays: g.ReasonSays, Run: g.Run, Closed: g.Closed, Dismissed: g.Dismissed, CatchUp: g.CatchUp}}
		if g.Occurrence == occurrence.Key(g.At) {
			i.Time = &g.At
		} else {
			i.Events = whatItWasFor(g, runs)
		}
		converted := slices.ContainsFunc(had, func(is todo.Item) bool {
			return is.Gap != nil && is.Key() == i.Key() && (is.Gap.Closed == nil) == (g.Closed == nil)
		})
		if converted || g.Closed != nil && !g.Dismissed && g.CatchUp == nil || g.Closed == nil && i.Without(items.Waiting()).IsOver() {
			return nil
		}
		return items.Adopt(i)
	}))
}

func whatItWasFor(g formerGap, runs *archive.Archive[history.Entry]) []occurrence.Observed {
	if _, id, ran := strings.Cut(g.Run, "/"); ran {
		if e, err := runs.Get(id); err == nil && e.Occurrence == g.Occurrence && len(e.Events) > 0 {
			return todo.Named(e.Events)
		}
	}
	return history.NamedAs(g.Occurrence, g.At)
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
