package streams

import (
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

const (
	SeenFor = 7 * 24 * time.Hour
	MaxSeen = 5000
)

type logEntry struct {
	id      string
	Event   string    `json:"event,omitempty"`
	At      time.Time `json:"at"`
	Cursor  string    `json:"cursor,omitempty"`
	Failing *Failure  `json:"failing,omitempty"`
	Waits   *waiting  `json:"handsOn,omitempty"`
}

type waiting struct {
	occurrence.Observed
	For       []string `json:"heardBy,omitempty"`
	MoreMay   bool     `json:"moreMayHear,omitempty"`
	lined     []string
	mayBeOver bool
}

func (w *waiting) isOver() bool { return !w.MoreMay && len(w.left()) == 0 }

func (w *waiting) left() []string {
	return slices.DeleteFunc(slices.Clone(w.For), func(name string) bool { return slices.Contains(w.lined, name) })
}

type Failure struct {
	Error string    `json:"error"`
	Since time.Time `json:"since"`
}

func (e logEntry) Filed() (string, time.Time) { return e.id, e.At }
func (e logEntry) FiledAs(id string) logEntry { e.id = id; return e }

func (e logEntry) observed() occurrence.Observed {
	ev := e.Waits.Observed
	ev.Heard = e.At
	return ev
}

func (e logEntry) waits() bool { return e.Waits != nil }

func (e logEntry) waitsFor(name string) bool {
	return e.waits() && slices.Contains(e.Waits.left(), name)
}

func inShort(e logEntry) logEntry {
	if e.waits() {
		ev := e.Waits.Observed
		ev.Data = nil
		e.Waits = &waiting{ev, e.Waits.For, e.Waits.MoreMay || len(e.Waits.For) == 0, e.Waits.lined, e.Waits.mayBeOver}
	}
	return e
}

var logKept = archive.Keep[logEntry]{Newest: MaxSeen, While: logEntry.waits, As: inShort}

type Log struct {
	a        *archive.Archive[logEntry]
	waiting  *whatWaits
	inMemory bool
}

func OpenLog(dir string) (Log, error) {
	a, err := archive.Open(dir, logKept)
	l := Log{a: a, waiting: &whatWaits{}}
	a.EachKept(func(e *logEntry) { l.waiting.now(*e) })
	return l, err
}

func InMemory() Log {
	return Log{a: archive.InMemory(archive.Keep[logEntry]{Newest: 1}), waiting: &whatWaits{}, inMemory: true}
}

type whatWaits struct {
	mu   sync.RWMutex
	each []logEntry
}

func (w *whatWaits) now(e logEntry) {
	w.mu.Lock()
	defer w.mu.Unlock()
	at := slices.IndexFunc(w.each, func(was logEntry) bool { return was.id == e.id })
	switch {
	case at < 0 && e.waits():
		w.each = append(w.each, inShort(e))
		w.each[len(w.each)-1].Waits.mayBeOver = true
	case at < 0:
	case e.waits():
		was := w.each[at].Waits
		w.each[at] = inShort(e)
		w.each[at].Waits.lined, w.each[at].Waits.mayBeOver = slices.Concat(e.Waits.lined, was.lined), was.mayBeOver || e.Waits.mayBeOver
	default:
		w.each = slices.Delete(w.each, at, at+1)
	}
}

func (w *whatWaits) of(event string) (e logEntry, waits bool) {
	if w == nil {
		return e, false
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	if i := slices.IndexFunc(w.each, func(e logEntry) bool { return e.Event == event }); i >= 0 {
		return w.each[i], true
	}
	return e, false
}

func (w *whatWaits) noMore() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.each = nil
}

func (w *whatWaits) all() []logEntry {
	if w == nil {
		return nil
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	return slices.Clone(w.each)
}

func (l Log) changes(e logEntry) error {
	err := l.a.Change(e)
	if err == nil {
		l.waiting.now(e)
	}
	return err
}

func (l Log) Tells(says func()) { l.a.Tells(says) }

func (l Log) TellsOfFailing(says func()) {
	was := l.Failing()
	l.Tells(func() {
		if is := l.Failing(); is != was {
			was = is
			says()
		}
	})
}

func (l Log) has(id string, now time.Time) bool {
	_, ok := l.a.Newest(func(e logEntry) bool { return e.Event == id && now.Sub(e.At) <= SeenFor })
	return ok
}

func (l Log) newest() logEntry {
	if l.a == nil {
		return logEntry{}
	}
	e, _ := l.a.Newest(func(logEntry) bool { return true })
	return e
}

func (l Log) Cursor() string { return l.newest().Cursor }

func (l Log) Failing() *Failure { return l.newest().Failing }

func (l Log) LastEventAt() *time.Time {
	if e := l.newest(); e.Event != "" {
		return &e.At
	}
	return nil
}

func (l Log) MoveTo(cursor string, at time.Time) error {
	return l.rewriteNewest(at, func(e *logEntry) { e.Cursor = cursor })
}

func (l Log) Failed(why string, at time.Time) error {
	return l.rewriteNewest(at, func(e *logEntry) {
		switch {
		case e.Failing == nil:
			e.Failing = &Failure{Error: why, Since: at}
		case e.Failing.Error != why:
			e.Failing = &Failure{Error: why, Since: e.Failing.Since}
		}
	})
}

func (l Log) Worked(at time.Time) error {
	return l.rewriteNewest(at, func(e *logEntry) { e.Failing = nil })
}

func (l Log) rewriteNewest(at time.Time, rewrite func(*logEntry)) error {
	was := l.newest()
	is := was
	rewrite(&is)
	switch {
	case l.a == nil || is == was:
		return nil
	case is.id == "":
		is.At = at
		_, err := l.a.Append(is)
		return err
	}
	whole, err := l.whole(is)
	if err != nil {
		return err
	}
	is.Waits = whole.Waits
	return l.changes(is)
}

func (l Log) whole(e logEntry) (logEntry, error) {
	if !e.waits() {
		return e, nil
	}
	return l.a.Get(e.id)
}

type WhoTakes func(occurrence.Observed) (names []string, known bool)

func NoOne(occurrence.Observed) (names []string, known bool) { return nil, true }

func (l Log) New(events []occurrence.Observed, cursor string, now time.Time, whoTakes WhoTakes) ([]occurrence.Observed, error) {
	if l.a == nil {
		return events, nil
	}
	now = occurrence.ByTheClock(now)
	var fresh []occurrence.Observed
	for _, e := range events {
		if !l.has(e.ID, now) && !slices.ContainsFunc(fresh, func(f occurrence.Observed) bool { return f.ID == e.ID }) {
			e.Heard = now
			fresh = append(fresh, e)
		}
	}
	var errs []error
	for i, e := range fresh {
		entry := logEntry{Event: e.ID, At: now, Cursor: l.Cursor()}
		if !l.inMemory {
			if names, known := whoTakes(e); len(names) > 0 || !known {
				entry.Waits = &waiting{Observed: e, For: names, MoreMay: !known}
			}
		}
		if i == len(fresh)-1 {
			entry.Cursor = cursor
		}
		entry, err := l.a.Append(entry)
		l.waiting.now(entry)
		errs = append(errs, err)
	}
	return fresh, errors.Join(append(errs, l.MoveTo(cursor, now))...)
}

func (l Log) Waiting() (evs []occurrence.Observed, err error) {
	var errs []error
	for _, e := range l.waiting.all() {
		whole, err := l.whole(e)
		if errs = append(errs, err); err != nil || !whole.waits() {
			continue
		}
		ev := whole.Waits.Observed
		ev.Heard = e.At
		evs = append(evs, ev)
	}
	return evs, errors.Join(errs...)
}

func (l Log) Whole(ev occurrence.Observed) (occurrence.Observed, error) {
	e, waits := l.waiting.of(ev.ID)
	if !waits {
		return ev, nil
	}
	whole, err := l.whole(e)
	if err != nil || !whole.waits() {
		return ev, err
	}
	is := whole.Waits.Observed
	is.Heard = e.At
	return is, nil
}

func (l Log) EachWaiting(do func(ev occurrence.Observed, whoFor []string)) {
	for _, e := range l.waiting.all() {
		do(e.observed(), e.Waits.left())
	}
}

func (l Log) WaitsFor(name string) bool {
	return slices.ContainsFunc(l.waiting.all(), func(e logEntry) bool { return e.waitsFor(name) })
}

func (l Log) NeedsLinesOf(name string) (since time.Time, needs bool) {
	each := l.waiting.all()
	if i := slices.IndexFunc(each, func(e logEntry) bool { return slices.Contains(e.Waits.For, name) }); i >= 0 {
		return each[i].At, true
	}
	return since, false
}

func (l Log) IsFor(event, name string) (is, logged bool) {
	if l.a == nil {
		return false, false
	}
	if e, waits := l.waiting.of(event); waits {
		return e.waitsFor(name), true
	}
	_, logged = l.a.Newest(func(e logEntry) bool { return e.Event == event })
	return false, logged
}

func (l Log) MayBeOver(event string) bool {
	e, waits := l.waiting.of(event)
	return waits && e.Waits.mayBeOver
}

func (l Log) SomeMayBeOver() bool {
	return slices.ContainsFunc(l.waiting.all(), func(e logEntry) bool { return e.Waits.mayBeOver })
}

func (l Log) EachMayBeOver(do func(ev occurrence.Observed, whoFor []string)) {
	for _, e := range l.waiting.all() {
		if e.Waits.mayBeOver {
			do(e.observed(), e.Waits.left())
		}
	}
}

func (l Log) NoneIsOver() {
	if w := l.waiting; w != nil {
		w.mu.Lock()
		defer w.mu.Unlock()
		for i := range w.each {
			is := *w.each[i].Waits
			is.mayBeOver = false
			w.each[i].Waits = &is
		}
	}
}

func (l Log) MoreMayHear(event string) bool {
	e, waits := l.waiting.of(event)
	return waits && e.Waits.MoreMay
}

func (l Log) WaitsForThese(event string, names []string) error {
	return l.changesWaiting(event, func(w *waiting) {
		w.For, w.MoreMay = union(w.For, names), false
	})
}

func (l Log) WaitsAlsoFor(ev occurrence.Observed, name string) error {
	if l.a == nil {
		return nil
	}
	if _, waits := l.waiting.of(ev.ID); waits {
		return l.changesWaiting(ev.ID, func(w *waiting) {
			w.For = union(w.For, []string{name})
		})
	}
	e, logged := l.a.Newest(func(e logEntry) bool { return e.Event == ev.ID })
	if e.Waits = (&waiting{Observed: ev, For: []string{name}}); logged {
		return l.changes(e)
	}
	e.Event, e.At = ev.ID, ev.Heard
	e, err := l.a.Append(e)
	l.waiting.now(e)
	return err
}

func union(names, more []string) []string {
	return slices.Concat(names, slices.DeleteFunc(slices.Clone(more), func(name string) bool { return slices.Contains(names, name) }))
}

func (l Log) HasLinesOf(event string, these ...string) error {
	e, waits := l.waiting.of(event)
	if !waits {
		return nil
	}
	is := *e.Waits
	is.lined = these
	e.Waits = &is
	l.waiting.now(e)
	if e, _ = l.waiting.of(event); e.Waits.isOver() {
		return l.isOver(e)
	}
	return nil
}

func (l Log) isOver(e logEntry) error {
	e.Waits = nil
	return l.changes(e)
}

func (l Log) changesWaiting(event string, change func(*waiting)) error {
	e, waits := l.waiting.of(event)
	if !waits {
		return nil
	}
	is := *e.Waits
	if change(&is); is.isOver() {
		return l.isOver(e)
	}
	whole, err := l.whole(e)
	if err != nil {
		return err
	}
	whole.Waits.For, whole.Waits.MoreMay, whole.Waits.mayBeOver = is.For, is.MoreMay, true
	return l.changes(whole)
}

func (l Log) Stale(now time.Time) ([]string, error) {
	listed, err := l.a.Listed()
	held := map[string]bool{l.newest().id: true}
	for _, e := range l.waiting.all() {
		held[e.id] = true
	}
	var ids []string
	for i, f := range listed {
		if !held[f.ID] && (len(listed)-i > MaxSeen || now.Sub(f.At) > SeenFor) {
			ids = append(ids, f.ID)
		}
	}
	return ids, err
}

func (l Log) Drop(ids ...string) error {
	if l.a == nil {
		return nil
	}
	return l.a.Drop(ids...)
}

func (l Log) DropAll() error {
	if l.a == nil {
		return nil
	}
	l.waiting.noMore()
	return l.a.DropAll()
}
