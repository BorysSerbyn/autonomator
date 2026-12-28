package streams

import (
	"errors"
	"slices"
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
	Waits   *Waiting  `json:"waits,omitempty"`
}

type Waiting struct {
	Event occurrence.Observed `json:"event"`
	For   []string            `json:"for"`
	Heard time.Time           `json:"-"`
}

type Failure struct {
	Error string    `json:"error"`
	Since time.Time `json:"since"`
}

func (e logEntry) Filed() (string, time.Time) { return e.id, e.At }
func (e logEntry) FiledAs(id string) logEntry { e.id = id; return e }

func (e logEntry) waits() bool { return e.Waits != nil }

var logKept = archive.Keep[logEntry]{Newest: MaxSeen, While: logEntry.waits}

type Log struct{ a *archive.Archive[logEntry] }

func OpenLog(dir string) (Log, error) {
	a, err := archive.Open(dir, logKept)
	return Log{a}, err
}

func InMemory() Log { return Log{archive.InMemory(archive.Keep[logEntry]{Newest: 1})} }

func (l Log) Tells(says func()) { l.a.Tells(says) }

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
	return l.a.Change(is)
}

func (l Log) New(events []occurrence.Observed, cursor string, now time.Time, waitsFor func(occurrence.Observed) []string) ([]occurrence.Observed, error) {
	var fresh []occurrence.Observed
	for _, e := range events {
		if !l.has(e.ID, now) && !slices.ContainsFunc(fresh, func(f occurrence.Observed) bool { return f.ID == e.ID }) {
			fresh = append(fresh, e)
		}
	}
	var errs []error
	for i, e := range fresh {
		entry := logEntry{Event: e.ID, At: now, Cursor: l.Cursor()}
		if waitsFor != nil {
			if who := waitsFor(e); len(who) > 0 {
				entry.Waits = &Waiting{Event: e, For: who}
			}
		}
		if i == len(fresh)-1 {
			entry.Cursor = cursor
		}
		_, err := l.a.Append(entry)
		errs = append(errs, err)
	}
	return fresh, errors.Join(append(errs, l.MoveTo(cursor, now))...)
}

func (l Log) Waiting() (waiting []Waiting) {
	if l.a == nil {
		return nil
	}
	for _, e := range l.a.Kept() {
		if e.waits() {
			waiting = append(waiting, Waiting{Event: e.Waits.Event, For: e.Waits.For, Heard: e.At})
		}
	}
	return waiting
}

func (l Log) NoLongerWait(who string, events []occurrence.Observed) error {
	if l.a == nil {
		return nil
	}
	var errs []error
	for _, ev := range events {
		e, waits := l.a.Newest(func(e logEntry) bool { return e.Event == ev.ID && e.waits() && slices.Contains(e.Waits.For, who) })
		if !waits {
			continue
		}
		still := Waiting{Event: e.Waits.Event, For: slices.DeleteFunc(slices.Clone(e.Waits.For), func(name string) bool { return name == who })}
		if e.Waits = &still; len(still.For) == 0 {
			e.Waits = nil
		}
		errs = append(errs, l.a.Change(e))
	}
	return errors.Join(errs...)
}

func (l Log) Stale(now time.Time) ([]string, error) {
	listed, err := l.a.Listed()
	held := map[string]bool{l.newest().id: true}
	for _, e := range l.a.Kept() {
		held[e.id] = held[e.id] || e.waits()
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
	return l.a.DropAll()
}
