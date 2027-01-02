package streams

import (
	"cmp"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

const (
	SeenFor = 7 * 24 * time.Hour
	MaxSeen = 5000

	marksItsPlaceEvery = 24 * time.Hour
)

type gave struct {
	id     string
	At     time.Time `json:"at"`
	Events []event   `json:"events,omitempty"`
	Cursor string    `json:"cursor,omitempty"`
	former
}

type former struct {
	Event   string `json:"event,omitempty"`
	HandsOn event  `json:"handsOn,omitzero"`
}

type event struct {
	ID   string    `json:"id"`
	Type string    `json:"type,omitempty"`
	At   time.Time `json:"at,omitzero"`
	To   string    `json:"to,omitempty"`
}

func (g gave) Filed() (string, time.Time) { return g.id, g.At }

func (g gave) FiledAs(id string) gave {
	if g.Event != "" {
		g.HandsOn.ID = g.Event
		g.Events, g.Event, g.HandsOn = []event{g.HandsOn}, "", event{}
	}
	g.id = id
	return g
}

type Log struct{ a *archive.Archive[gave] }

type ReadOnlyLog interface {
	Cursor() string
	Since() time.Time
	LastEventAt() *time.Time
	Came(since time.Time, of func(occurrence.Observed) bool) bool
	Stale(now time.Time, keeps time.Duration) (ids []string, err error)
}

func OpenLog(dir string) (Log, error) {
	a, err := archive.Open(dir, archive.Keep[gave]{Newest: MaxSeen})
	return Log{a}, err
}

func (l Log) Tells(says func()) { l.a.Tells(says) }

func (l Log) newest(is func(gave) bool) gave {
	if l.a == nil {
		return gave{}
	}
	g, _ := l.a.Newest(is)
	return g
}

func (l Log) last() gave { return l.newest(func(gave) bool { return true }) }

func (l Log) Cursor() string { return l.last().Cursor }

func (l Log) Since() time.Time {
	var first time.Time
	if l.a != nil {
		l.a.EachKept(func(g *gave) {
			if first.IsZero() {
				first = g.At
			}
		})
	}
	return first
}

func (l Log) LastEventAt() *time.Time {
	if g := l.newest(func(g gave) bool { return len(g.Events) > 0 }); len(g.Events) > 0 {
		return &g.At
	}
	return nil
}

func (l Log) Came(since time.Time, of func(occurrence.Observed) bool) (came bool) {
	if l.a == nil {
		return false
	}
	l.a.EachKept(func(g *gave) {
		for _, e := range g.Events {
			at := cmp.Or(e.At, g.At)
			came = came || !at.Before(since) && of(occurrence.Observed{ID: e.ID, Type: e.Type, At: at, To: e.To})
		}
	})
	return came
}

func (l Log) New(events []occurrence.Observed, cursor string, now time.Time) (fresh []occurrence.Observed, err error) {
	now = occurrence.ByTheClock(now)
	is := gave{At: now, Cursor: cursor}
	for _, e := range l.without(events, now) {
		e.Heard = now
		fresh = append(fresh, e)
		is.Events = append(is.Events, event{e.ID, e.Type, e.At, e.To})
	}
	if l.a == nil || len(fresh) == 0 && !l.marksItsPlace(cursor, now) {
		return fresh, nil
	}
	_, err = l.a.Append(is)
	return fresh, err
}

func (l Log) marksItsPlace(cursor string, now time.Time) bool {
	last := l.last()
	return cursor != last.Cursor && (last.Cursor == "" || now.Sub(last.At) > marksItsPlaceEvery)
}

func (l Log) without(events []occurrence.Observed, now time.Time) []occurrence.Observed {
	seen := make(map[string]bool, len(events))
	for _, e := range events {
		seen[e.ID] = false
	}
	if l.a != nil && len(events) > 0 {
		l.a.EachKept(func(g *gave) {
			for _, e := range g.Events {
				if _, again := seen[e.ID]; again && now.Sub(g.At) <= SeenFor {
					seen[e.ID] = true
				}
			}
		})
	}
	return slices.DeleteFunc(slices.Clone(events), func(e occurrence.Observed) bool {
		was := seen[e.ID]
		seen[e.ID] = true
		return was
	})
}

func (l Log) Stale(now time.Time, keeps time.Duration) (ids []string, err error) {
	if l.a == nil {
		return nil, nil
	}
	gives, last := map[string]int{}, l.last().id
	l.a.EachKept(func(g *gave) { gives[g.id] = len(g.Events) })
	listed, err := l.a.Listed()
	newer := 0
	for _, f := range slices.Backward(listed) {
		if f.ID != last && (newer >= MaxSeen || now.Sub(f.At) > max(SeenFor, keeps)) {
			ids = append(ids, f.ID)
		}
		newer += max(1, gives[f.ID])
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
