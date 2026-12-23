package streams

import (
	"errors"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

const (
	SeenFor = 7 * 24 * time.Hour
	MaxSeen = 5000
)

type logEntry struct {
	id     string
	Event  string    `json:"event,omitempty"`
	At     time.Time `json:"at"`
	Cursor string    `json:"cursor,omitempty"`
}

func (e logEntry) Filed() (string, time.Time) { return e.id, e.At }
func (e logEntry) FiledAs(id string) logEntry { e.id = id; return e }

var logKept = archive.Keep[logEntry]{Newest: MaxSeen}

type Log struct{ a *archive.Archive[logEntry] }

func OpenLog(dir string) (Log, error) {
	a, err := archive.Open(dir, logKept)
	return Log{a}, err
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

func (l Log) LastEventAt() *time.Time {
	if e := l.newest(); e.Event != "" {
		return &e.At
	}
	return nil
}

func (l Log) MoveTo(cursor string, at time.Time) error {
	e := l.newest()
	if l.a == nil || e.Cursor == cursor {
		return nil
	}
	if e.id == "" {
		_, err := l.a.Append(logEntry{At: at, Cursor: cursor})
		return err
	}
	e.Cursor = cursor
	return l.a.Change(e)
}

func (l Log) New(events []occurrence.Observed, now time.Time) ([]occurrence.Observed, error) {
	if l.a == nil {
		return events, nil
	}
	var fresh []occurrence.Observed
	var errs []error
	for _, e := range events {
		if l.has(e.ID, now) {
			continue
		}
		_, err := l.a.Append(logEntry{Event: e.ID, At: now, Cursor: l.Cursor()})
		errs = append(errs, err)
		fresh = append(fresh, e)
	}
	return fresh, errors.Join(errs...)
}

func (l Log) Stale(now time.Time) ([]string, error) {
	listed, err := l.a.Listed()
	newest := l.newest().id
	var ids []string
	for i, f := range listed {
		if f.ID != newest && (len(listed)-i > MaxSeen || now.Sub(f.At) > SeenFor) {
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
