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

type seenEvent struct {
	id     string
	Event  string    `json:"event,omitempty"`
	At     time.Time `json:"at"`
	Cursor string    `json:"cursor,omitempty"`
}

func (e seenEvent) Filed() (string, time.Time)  { return e.id, e.At }
func (e seenEvent) FiledAs(id string) seenEvent { e.id = id; return e }

var seenKept = archive.Keep[seenEvent]{Newest: MaxSeen}

type Seen struct{ a *archive.Archive[seenEvent] }

func OpenSeen(dir string) (Seen, error) {
	a, err := archive.Open(dir, seenKept)
	return Seen{a}, err
}

func (s Seen) has(id string, now time.Time) bool {
	_, ok := s.a.Newest(func(e seenEvent) bool { return e.Event == id && now.Sub(e.At) <= SeenFor })
	return ok
}

func (s Seen) newest() seenEvent {
	if s.a == nil {
		return seenEvent{}
	}
	e, _ := s.a.Newest(func(seenEvent) bool { return true })
	return e
}

func (s Seen) Cursor() string { return s.newest().Cursor }

func (s Seen) LastEventAt() *time.Time {
	if e := s.newest(); e.Event != "" {
		return &e.At
	}
	return nil
}

func (s Seen) MoveTo(cursor string, at time.Time) error {
	e := s.newest()
	if s.a == nil || e.Cursor == cursor {
		return nil
	}
	if e.id == "" {
		_, err := s.a.Append(seenEvent{At: at, Cursor: cursor})
		return err
	}
	e.Cursor = cursor
	return s.a.Change(e)
}

func (s Seen) New(events []occurrence.Observed, now time.Time) ([]occurrence.Observed, error) {
	if s.a == nil {
		return events, nil
	}
	var fresh []occurrence.Observed
	var errs []error
	for _, e := range events {
		if s.has(e.ID, now) {
			continue
		}
		_, err := s.a.Append(seenEvent{Event: e.ID, At: now, Cursor: s.Cursor()})
		errs = append(errs, err)
		fresh = append(fresh, e)
	}
	return fresh, errors.Join(errs...)
}

func (s Seen) Stale(now time.Time) ([]string, error) {
	listed, err := s.a.Listed()
	newest := s.newest().id
	var ids []string
	for i, f := range listed {
		if f.ID != newest && (len(listed)-i > MaxSeen || now.Sub(f.At) > SeenFor) {
			ids = append(ids, f.ID)
		}
	}
	return ids, err
}

func (s Seen) Drop(ids ...string) error {
	if s.a == nil {
		return nil
	}
	return s.a.Drop(ids...)
}

func (s Seen) DropAll() error {
	if s.a == nil {
		return nil
	}
	return s.a.DropAll()
}
