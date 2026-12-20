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
	id    string
	Event string    `json:"event"`
	At    time.Time `json:"at"`
}

func (e seenEvent) Filed() (string, time.Time)  { return e.id, e.At }
func (e seenEvent) FiledAs(id string) seenEvent { e.id = id; return e }

var seenKept = archive.Keep[seenEvent]{Newest: MaxSeen}

type Seen struct{ a *archive.Archive[seenEvent] }

func SeenInMemory() Seen { return Seen{archive.InMemory(seenKept)} }

func OpenSeen(dir string) (Seen, error) {
	a, err := archive.Open(dir, seenKept)
	return Seen{a}, err
}

func (s Seen) has(id string, now time.Time) bool {
	_, ok := s.a.Newest(func(e seenEvent) bool { return e.Event == id && now.Sub(e.At) <= SeenFor })
	return ok
}

func (s Seen) Remember(id string, at time.Time) error {
	_, err := s.a.Append(seenEvent{Event: id, At: at})
	return err
}

func (s Seen) New(events []occurrence.Observed, now time.Time) ([]occurrence.Observed, error) {
	var fresh []occurrence.Observed
	var errs []error
	for _, e := range events {
		if s.has(e.ID, now) {
			continue
		}
		errs = append(errs, s.Remember(e.ID, now))
		fresh = append(fresh, e)
	}
	return fresh, errors.Join(errs...)
}

func (s Seen) Stale(now time.Time) ([]string, error) {
	listed, err := s.a.Listed()
	var ids []string
	for i, f := range listed {
		if len(listed)-i > MaxSeen || now.Sub(f.At) > SeenFor {
			ids = append(ids, f.ID)
		}
	}
	return ids, err
}

func (s Seen) Drop(ids ...string) error { return s.a.Drop(ids...) }

func (s Seen) DropAll() error {
	ids, err := s.Stale(time.Now().Add(SeenFor + time.Hour))
	return errors.Join(err, s.Drop(ids...))
}
