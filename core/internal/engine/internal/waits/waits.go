package waits

import (
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type Run struct {
	id     string
	Since  time.Time             `json:"since"`
	Time   *time.Time            `json:"time,omitempty"`
	Events []occurrence.Observed `json:"events,omitempty"`
}

func (r Run) Filed() (string, time.Time) { return r.id, r.Since }
func (r Run) FiledAs(id string) Run      { r.id = id; return r }

func For(why occurrence.Actual, since time.Time) Run {
	if why.IsATime() {
		return Run{Since: since, Time: new(why.At())}
	}
	return Run{Since: since, Events: why.Observed()}
}

func (r Run) ID() string { return r.id }

func (r Run) For(hook string) occurrence.Actual {
	if r.Time != nil {
		return occurrence.At(hook, occurrence.OnEvent, *r.Time)
	}
	return occurrence.Of(hook, occurrence.OnEvent, r.Events...)
}

func (r Run) Key() string { return r.For("").Key() }

func (r Run) Earliest() time.Time { return occurrence.Earlier(r.Since, r.For("").Earliest()) }

func (r Run) holds(ev occurrence.Observed) bool {
	return slices.ContainsFunc(r.Events, func(is occurrence.Observed) bool { return is.Stream == ev.Stream && is.ID == ev.ID })
}

func (r Run) Full() bool { return len(r.Events) == occurrence.MaxBatch }

func (r Run) Without(done []occurrence.Observed) Run {
	if isDone := (Run{Events: done}).holds; slices.ContainsFunc(r.Events, isDone) {
		r.Events = slices.DeleteFunc(slices.Clone(r.Events), isDone)
	}
	return r
}

var kept = archive.Keep[Run]{While: func(Run) bool { return true }}

type Log struct{ a *archive.Archive[Run] }

func Open(dir string) (Log, error) {
	a, err := archive.Open(dir, kept)
	return Log{a}, err
}

func (l Log) Runs() []Run { return l.a.Kept() }

func (l Log) Get(id string) (Run, bool) {
	return l.a.Newest(func(r Run) bool { return r.id == id })
}

func (l Log) NewestForEvents() (Run, bool) {
	return l.a.Newest(func(r Run) bool { return r.Time == nil })
}

func (l Log) Holds(ev occurrence.Observed) bool {
	_, holds := l.a.Newest(func(r Run) bool { return r.holds(ev) })
	return holds
}

func (l Log) Add(ev occurrence.Observed, now time.Time) (Run, error) {
	return l.a.Append(Run{Since: now, Events: []occurrence.Observed{ev}})
}

func (l Log) AddTime(at, since time.Time) (Run, error) {
	r := Run{Since: since, Time: &at}
	if is, waits := l.a.Newest(func(is Run) bool { return is.Key() == r.Key() }); waits {
		return is, nil
	}
	return l.a.Append(r)
}

func (l Log) Keep(r Run) error {
	if len(r.Events) == 0 {
		return l.a.Drop(r.id)
	}
	r.Events = r.Events[max(0, len(r.Events)-occurrence.MaxBatch):]
	return l.a.Change(r)
}

func (l Log) Drop(r Run) error { return l.a.Drop(r.id) }

func (l Log) Over(key string) error {
	var errs []error
	for _, r := range l.a.Kept() {
		if r.Key() == key {
			errs = append(errs, l.a.Drop(r.id))
		}
	}
	return errors.Join(errs...)
}

func (l Log) DropAll() error { return l.a.DropAll() }
