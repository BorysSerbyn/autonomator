package todo

import (
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

var kept = archive.Keep[Item]{While: func(i Item) bool { return i.Waits() || i.open() || i.Gap.CatchUp != nil }}

type List struct{ a *archive.Archive[Item] }

func Open(dir string) (List, error) {
	a, err := archive.Open(dir, kept)
	return List{a}, err
}

func InMemory() List { return List{archive.InMemory(kept)} }

func (l List) Tells(says func()) { l.a.Tells(says) }

func (l List) Empty() bool { return l.a.Empty() }

func (l List) those(are func(Item) bool) []Item {
	return slices.DeleteFunc(l.a.Kept(), func(i Item) bool { return !are(i) })
}

func (l List) Waiting() []Item { return l.those(Item.Waits) }

func (l List) Due() []Item { return l.those(Item.Due) }

func (l List) Unsettled() []Item { return l.those(func(i Item) bool { return i.Waits() || i.open() }) }

func (l List) All() ([]Item, error) { return l.a.From(time.Time{}) }

func (l List) NewestForEvents() (Item, bool) {
	return l.a.Newest(func(i Item) bool { return i.Waits() && i.Time == nil })
}

func (l List) Holds(o Item) bool {
	_, holds := l.a.Newest(func(i Item) bool { return (i.Waits() || i.open()) && i.HasAnyOf(o) })
	return holds
}

type Asked struct {
	id    string
	since int64
}

type AllAsked []Asked

func (was AllAsked) Same(is AllAsked) bool {
	return !slices.ContainsFunc(is, func(a Asked) bool { return !slices.Contains(was, a) })
}

func (i Item) Asked() Asked {
	if i.CatchesUp() {
		return Asked{i.id, i.Gap.CatchUp.StartedAt.UnixNano()}
	}
	return Asked{i.id, i.Since.UnixNano()}
}

func (l List) Find(asked Asked) (Item, bool) {
	return l.a.Newest(func(i Item) bool { return i.Due() && i.Asked() == asked })
}

func (l List) Asked() (all AllAsked) {
	for _, i := range l.Due() {
		all = append(all, i.Asked())
	}
	if c := l.CatchingUp(); c != nil && c.Left == 0 {
		all = append(all, Asked{since: c.StartedAt.UnixNano()})
	}
	return all
}

func (l List) Add(i Item) error {
	if i.IsOver() || l.Holds(i) {
		return nil
	}
	_, err := l.a.Append(i)
	return errors.Join(err, l.keepsTheLatestGaps())
}

func (l List) Adopt(i Item) error {
	_, err := l.a.Append(i)
	return err
}

func (l List) keepsTheLatestGaps() error {
	open := l.those(Item.open)
	var over []string
	for _, i := range open[:max(0, len(open)-runstatus.MaxGaps)] {
		over = append(over, i.id)
	}
	return l.a.Drop(over...)
}

func (l List) Grow(i Item, ev occurrence.Observed) error {
	i.Events = append(slices.Clone(i.Events), ev)
	i.Events = i.Events[max(0, len(i.Events)-occurrence.MaxBatch):]
	return l.a.Change(i)
}

func (l List) Passed(i Item, counts bool) error {
	if !counts {
		return l.a.Drop(i.id)
	}
	i.Gap = Missed(*i.Time, i.Since, occurrence.StoredClock).Gap
	return errors.Join(l.a.Change(i), l.keepsTheLatestGaps())
}

func (l List) Ran(i Item, e *history.Entry, counts bool) (is Item, err error) {
	done, left := i.split(e)
	done, stays := done.after(e, counts)
	switch {
	case left.IsOver() && (!stays || i.Waits() && l.hasGapOf(e.ID, done)):
		return left, l.a.Drop(i.id)
	case left.IsOver():
		return done, errors.Join(l.a.Change(done), l.keepsTheLatestGaps())
	case stays && !l.hasGapOf(e.ID, done):
		_, err = l.a.Append(done.FiledAs(""))
	}
	if err != nil {
		return i, err
	}
	return left, l.a.Change(left)
}

func (l List) hasGapOf(run string, of Item) bool {
	_, has := l.a.Newest(func(i Item) bool { return !i.Waits() && i.Gap.Run == run && i.HasAnyOf(of) })
	return has
}

func (l List) Gaps() []runstatus.Gap {
	shown := []runstatus.Gap{}
	for _, i := range l.those(Item.open) {
		shown = append(shown, i.Shown())
	}
	return shown
}

func GapsSince(shown []runstatus.Gap, from time.Time) []runstatus.Gap {
	return slices.DeleteFunc(slices.Clone(shown), func(g runstatus.Gap) bool { return g.Origin != occurrence.Backfill && g.At.Before(from) })
}

func (l List) eachGap(of []string, change func(*Gap)) error {
	var errs []error
	for _, i := range l.those(Item.open) {
		if slices.Contains(of, i.Key()) {
			gap := *i.Gap
			change(&gap)
			i.Gap = &gap
			errs = append(errs, l.a.Change(i))
		}
	}
	return errors.Join(errs...)
}

func (l List) Dismiss(occurrences []string, at time.Time) error {
	return l.eachGap(occurrences, func(g *Gap) { g.Closed, g.Dismissed = &at, true })
}

func (l List) CatchUp(occurrences []string, at time.Time) error {
	return l.eachGap(occurrences, func(g *Gap) { g.CatchUp = &CatchUp{StartedAt: at} })
}

func (l List) EndCatchUp() error {
	var errs []error
	for _, i := range l.a.Kept() {
		switch {
		case i.Waits() || i.Gap.CatchUp == nil:
		case !i.open() && !i.Gap.Dismissed:
			errs = append(errs, l.a.Drop(i.id))
		default:
			gap := *i.Gap
			gap.CatchUp = nil
			i.Gap = &gap
			errs = append(errs, l.a.Change(i))
		}
	}
	return errors.Join(errs...)
}

func (l List) CatchingUp() *runstatus.CatchingUp {
	var c *runstatus.CatchingUp
	for _, i := range l.a.Kept() {
		if i.Waits() || i.Gap.CatchUp == nil {
			continue
		}
		if c == nil {
			c = &runstatus.CatchingUp{StartedAt: i.Gap.CatchUp.StartedAt}
		}
		switch {
		case i.Gap.CatchUp.Ran && i.Gap.Closed != nil && !i.Gap.Dismissed:
			c.Done++
		case i.Gap.CatchUp.Ran:
			c.Failed++
		case i.open():
			c.Left++
		}
	}
	return c
}

func (l List) Stale(from time.Time) ([]string, error) {
	stays := map[string]bool{}
	for _, i := range l.a.Kept() {
		_, at := i.Filed()
		stays[i.id] = i.Waits() || i.Gap.CatchUp != nil || i.open() && (i.Gap.Origin == occurrence.Backfill || !at.Before(from))
	}
	listed, err := l.a.Listed()
	var stale []string
	for _, f := range listed {
		stay, held := stays[f.ID]
		if stay = stay || !held && !f.At.Before(from); !stay && !held {
			_, unread := l.a.Get(f.ID)
			stay = unread != nil
		}
		if !stay {
			stale = append(stale, f.ID)
		}
	}
	return stale, err
}

func (l List) Drop(ids ...string) error { return l.a.Drop(ids...) }

func (l List) DropAll() error { return l.a.DropAll() }
