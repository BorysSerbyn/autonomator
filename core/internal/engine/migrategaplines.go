package engine

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

type formerCatchUp struct {
	StartedAt time.Time `json:"startedAt"`
	Ran       bool      `json:"ran"`
}

type formerItem struct {
	id    string
	Since time.Time `json:"since"`
	history.WhatFor
	Gap *formerItemGap `json:"gap"`
}

type formerItemGap struct {
	Origin     string            `json:"origin"`
	Outcome    runstatus.Outcome `json:"outcome"`
	Reason     string            `json:"reason"`
	ReasonSays said.Text         `json:"reasonSays"`
	Run        string            `json:"run"`
	Closed     *time.Time        `json:"closed"`
	Dismissed  bool              `json:"dismissed"`
	CatchUp    *formerCatchUp    `json:"catchUp"`
}

func (i formerItem) Filed() (string, time.Time) {
	if i.Gap != nil {
		return i.id, i.at()
	}
	return i.id, i.Since
}

func (i formerItem) FiledAs(id string) formerItem { i.id = id; return i }

func (i formerItem) from() time.Time {
	return occurrence.Earlier(i.Since, i.at()).Add(-theClockIsSetBackBy)
}

func (i formerItem) at() time.Time { return history.Gap{WhatFor: i.WhatFor}.At() }

type formerGap struct {
	runstatus.Gap
	id        string
	Closed    *time.Time     `json:"closed"`
	Dismissed bool           `json:"dismissed"`
	CatchUp   *formerCatchUp `json:"catchUp"`
}

func (g formerGap) Filed() (string, time.Time)  { return g.id, g.At }
func (g formerGap) FiledAs(id string) formerGap { g.id = id; return g }

func (g formerGap) asAnItem() formerItem {
	i := formerItem{Since: g.At, Gap: &formerItemGap{g.Origin, g.Outcome, g.Reason, g.ReasonSays, g.Run, g.Closed, g.Dismissed, g.CatchUp}}
	if g.Occurrence == occurrence.Key(g.At) {
		i.Time = &g.At
	} else {
		i.Events = history.NamedAs(g.Occurrence, g.At)
	}
	return i
}

func (l Layout) formerGaps(name string) string { return l.in("gaps", name) }

func theToDoListIsGone(a *App, _ secrets.Store) error {
	if err := a.Layout.sees(Hooks, Streams); err != nil {
		return err
	}
	l := a.Layout
	names, errs := l.eachHookIn(l.formerGaps(""), l.formerToDo(""))
	if a.graph != nil && len(names) > 0 {
		return leftAsIs(errWaitsForStart)
	}
	errs = append(errs, l.whatOfThemCantBeRead(names))
	for _, name := range names {
		if err := l.itsGapsAreLines(name); err != nil {
			errs = append(errs, leftAsIs(fmt.Errorf("the gaps of %s: %w", name, err)))
		}
		if err := l.whatWaitsIsWhereItCame(name); err != nil {
			errs = append(errs, leftAsIs(fmt.Errorf("what %s still has to run: %w", name, err)))
		}
	}
	for _, folder := range []string{l.formerGaps(""), l.formerToDo(""), filepath.Dir(l.formerPlacePath(""))} {
		_ = os.Remove(folder)
	}
	return errors.Join(errs...)
}

func (l Layout) whatOfThemCantBeRead(names []string) error {
	var files []string
	for _, name := range names {
		_, gaps := l.formerGapsOf(name)
		_, listed := l.formerList(name)
		for _, err := range slices.Concat(joined(gaps), joined(listed)) {
			files = append(files, err.Error())
		}
	}
	if len(files) == 0 {
		return nil
	}
	return leftAsIs(fmt.Errorf("what automations still have to run: %s. One that can't be mended can be moved out of its folder, and isn't run then", strings.Join(files, "; ")))
}

func (l Layout) formerGapsOf(name string) (*archive.Archive[formerGap], error) {
	return archive.Open(l.formerGaps(name), archive.Keep[formerGap]{While: func(formerGap) bool { return true }})
}

func (l Layout) itsGapsAreLines(name string) error {
	former, _ := l.formerGapsOf(name)
	listed, _ := l.formerList(name)
	var gaps []formerItem
	for _, g := range former.Kept() {
		gaps = append(gaps, g.asAnItem())
	}
	for _, i := range listed.Kept() {
		if i.Gap != nil {
			gaps = append(gaps, i)
		}
	}
	if len(gaps) == 0 {
		return nil
	}
	if err := errors.Join(l.haveLines(name, gaps), l.isTold(name, gaps)); err != nil {
		return err
	}
	var errs []error
	for _, g := range former.Kept() {
		errs = append(errs, former.Drop(g.id))
	}
	for _, i := range listed.Kept() {
		if i.Gap != nil {
			errs = append(errs, l.isConverted(name, i))
		}
	}
	_ = os.Remove(l.formerGaps(name))
	return errors.Join(errs...)
}

func (i formerItem) wasTriedIn(e *history.Entry) bool {
	c := i.Gap.CatchUp
	if c == nil || !occurrence.CatchesUp(e.Origin) || e.StartedAt.Before(c.StartedAt) {
		return false
	}
	ran, _ := i.RanIn(e)
	return !ran.IsOver()
}

func (l Layout) haveLines(name string, gaps []formerItem) error {
	runs, err := history.Runs(l.History(), name, archive.Keep[history.Entry]{})
	if err != nil {
		return err
	}
	from := time.Now()
	for _, i := range gaps {
		from = occurrence.Earlier(from, i.from())
	}
	left := slices.Clone(gaps)
	var errs []error
	unread := runs.Since(from, func(e *history.Entry) {
		was, changed := *e, false
		for at := range left {
			i := &left[at]
			if gaps[at].wasTriedIn(e) {
				e.AskedAt, changed = &i.Gap.CatchUp.StartedAt, true
				continue
			}
			ran, rest := i.RanIn(e)
			switch {
			case ran.IsOver() || !e.Ended():
			case e.IsDue() && e.Outcome != runstatus.OutcomeSuccess:
				e.StandsAlone, changed = true, true
				getsBack(e, i.Events)
				i.WhatFor = rest
			}
		}
		if changed {
			e.Run = was.Run
			errs = append(errs, runs.Change(*e))
		}
	})
	if unread != nil {
		logf("%s: its runs can't all be read, for its gaps: %v", name, unread)
	}
	for _, i := range left {
		if i.IsOver() || i.Gap.Closed != nil || i.Gap.Origin == occurrence.Backfill {
			continue
		}
		errs = append(errs, l.setsAsideIfUnreadable(name, runs, i.Gap.Run))
		_, err := runs.Append(i.asALine(name))
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (i formerItem) asALine(name string) history.Entry {
	why := occurrence.Of(name, occurrence.OnEvent, i.Events...)
	if i.Time != nil {
		why = occurrence.At(name, occurrence.OnEvent, i.Time.Local())
	}
	began, ended := i.at(), time.Now()
	_, id, _ := strings.Cut(i.Gap.Run, "/")
	if at, err := archive.Stamped(id); err == nil {
		began, ended = at, at
	}
	run := runstatus.Run{ID: i.Gap.Run, StartedAt: began, FinishedAt: &ended, Outcome: cmp.Or(i.Gap.Outcome, runstatus.OutcomeMissed), Reason: i.Gap.Reason, ReasonSays: i.Gap.ReasonSays}
	line := history.Entry{Run: forOccurrence(run, why), StandsAlone: true}
	for _, ev := range i.Events {
		if ev.Data != nil || i.Gap.Run == "" {
			line.Events = append(line.Events, ev)
		} else {
			line.OnlyNames(ev)
		}
	}
	return line
}

func (l Layout) setsAsideIfUnreadable(name string, runs *archive.Archive[history.Entry], run string) error {
	_, id, _ := strings.Cut(run, "/")
	if _, err := runs.Get(id); err == nil || errors.Is(err, archive.ErrNone) {
		return nil
	}
	return movesTo(filepath.Join(l.convertedToDo(name), "unreadable"), filepath.Join(l.History(), name, id+".json"))
}

func getsBack(e *history.Entry, had []occurrence.Observed) {
	var back []occurrence.Observed
	for _, ev := range had {
		if ev.Data != nil && !slices.ContainsFunc(e.Events, ev.Is) {
			back = append(back, ev)
			e.EventsNamed = slices.DeleteFunc(e.EventsNamed, func(name string) bool { return name == ev.Key() })
		}
	}
	e.Events, e.EventsNotKept = append(back, e.Events...), max(0, e.EventsNotKept-len(back))
}

func (l Layout) isTold(name string, gaps []formerItem) error {
	var told toldOfGaps
	for _, i := range gaps {
		key := i.Key()
		switch {
		case i.Gap.Dismissed:
			told.Dismissed = append(told.Dismissed, key)
		case i.Gap.Origin == occurrence.Backfill && i.Time != nil && i.Gap.Closed == nil:
			told.Backfilled = append(told.Backfilled, backfilled{*i.Time, i.Since})
		}
		if c := i.Gap.CatchUp; c != nil && !i.Gap.Dismissed {
			if told.CatchUp == nil {
				told.CatchUp = &askedCatchUp{Asked: c.StartedAt, Since: c.StartedAt}
			}
			told.CatchUp.Since = occurrence.Earlier(told.CatchUp.Since, i.at())
			told.CatchUp.Of = append(told.CatchUp.Of, key)
		}
	}
	if told.empty() {
		return nil
	}
	return editsState(l, name, "gaps", func(before toldOfGaps) toldOfGaps { return before.with(told) })
}

func editsState[T any](l Layout, name, field string, now func(was T) T) error {
	path := l.StateOf(automationKey + name)
	is := atomicfile.States{}
	raw, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(raw, &is)
	}
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	was, err := atomicfile.Load[T](is, field)
	if err != nil {
		return err
	}
	next := now(was)
	if evaluating.Same(was, next) {
		return nil
	}
	if is[field], err = json.Marshal(next); err != nil {
		return err
	}
	return atomicfile.WriteJSON(path, is)
}

func (t toldOfGaps) with(more toldOfGaps) toldOfGaps {
	for _, key := range more.Dismissed {
		if !slices.Contains(t.Dismissed, key) {
			t.Dismissed = append(t.Dismissed, key)
		}
	}
	for _, b := range more.Backfilled {
		if !t.hasBackfilled(occurrence.Key(b.For)) {
			t.Backfilled = append(t.Backfilled, b)
		}
	}
	switch {
	case t.CatchUp == nil:
		t.CatchUp = more.CatchUp
	case more.CatchUp != nil:
		t.CatchUp.Since = occurrence.Earlier(t.CatchUp.Since, more.CatchUp.Since)
		for _, key := range more.CatchUp.Of {
			if !slices.Contains(t.CatchUp.Of, key) {
				t.CatchUp.Of = append(t.CatchUp.Of, key)
			}
		}
	}
	return t
}
