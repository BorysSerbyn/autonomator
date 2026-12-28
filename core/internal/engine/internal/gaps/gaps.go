package gaps

import (
	"cmp"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Entry struct {
	runstatus.Gap
	id        string
	Closed    *time.Time `json:"closed,omitempty"`
	Dismissed bool       `json:"dismissed,omitempty"`
	CatchUp   *CatchUp   `json:"catchUp,omitempty"`
}

type CatchUp struct {
	StartedAt time.Time `json:"startedAt"`
	Ran       bool      `json:"ran,omitempty"`
}

func (e Entry) Filed() (string, time.Time) { return e.id, e.At }
func (e Entry) FiledAs(id string) Entry    { e.id = id; return e }

func (e Entry) Open() bool { return e.Closed == nil }

func (e Entry) taken() bool { return e.CatchUp != nil && !e.CatchUp.Ran && e.Open() }

var kept = archive.Keep[Entry]{While: func(e Entry) bool { return e.Open() || e.CatchUp != nil }}

type Log struct{ a *archive.Archive[Entry] }

func Open(dir string) (Log, error) {
	a, err := archive.Open(dir, kept)
	return Log{a}, err
}

func (l Log) Tells(says func()) { l.a.Tells(says) }

func InMemory() Log { return Log{archive.InMemory(kept)} }

func Missed(at time.Time, origin string) Entry {
	g := runstatus.Gap{Occurrence: occurrence.Key(at), At: at, Origin: origin, Outcome: runstatus.OutcomeMissed, Reason: "not run"}
	if origin == occurrence.Backfill {
		g.Outcome, g.Reason = "", "not run yet"
	}
	g.Health = g.Outcome.Health()
	return Entry{Gap: g}
}

func (e Entry) Ran(run runstatus.Run) Entry {
	e.Outcome, e.Reason, e.ReasonSays, e.Run, e.Health = run.Outcome, run.Reason, run.ReasonSays, run.ID, run.Outcome.Health()
	return e
}

func (l Log) open(occurrence string) (Entry, bool) {
	return l.a.Newest(func(e Entry) bool { return e.Open() && e.Occurrence == occurrence })
}

func (l Log) Kept() []Entry { return l.a.Kept() }

func (l Log) All() ([]Entry, error) { return l.a.From(time.Time{}) }

func (l Log) Opened(e Entry) error {
	if _, open := l.open(e.Occurrence); open {
		return nil
	}
	_, err := l.a.Append(e)
	var open []string
	for _, e := range l.a.Kept() {
		if e.Open() {
			open = append(open, e.id)
		}
	}
	if over := len(open) - runstatus.MaxGaps; over > 0 {
		err = errors.Join(err, l.a.Drop(open[:over]...))
	}
	return err
}

func (l Log) Passed(at time.Time) error {
	missed := Missed(at, occurrence.StoredClock)
	since, err := l.a.From(at)
	if slices.ContainsFunc(since, func(e Entry) bool { return e.Occurrence == missed.Occurrence }) {
		return err
	}
	return errors.Join(err, l.Opened(missed))
}

func (l Log) ClosedBy(run runstatus.Run) (at time.Time, closed bool) {
	since, _ := l.a.From(*cmp.Or(run.For, &run.StartedAt))
	i := slices.IndexFunc(since, func(e Entry) bool { return !e.Open() && !e.Dismissed && e.Run == run.ID })
	if i < 0 {
		return at, false
	}
	return *since[i].Closed, true
}

func (l Log) Ended(run runstatus.Run) error {
	if run.Occurrence == "" {
		return nil
	}
	e, open := l.open(run.Occurrence)
	switch {
	case open:
	case run.Outcome == runstatus.OutcomeSuccess, run.Origin == occurrence.Manual, occurrence.CatchesUp(run.Origin):
		return nil
	default:
		e = Missed(*cmp.Or(run.For, &run.StartedAt), run.Origin)
		e.Occurrence = run.Occurrence
	}
	if e.CatchUp != nil && occurrence.CatchesUp(run.Origin) {
		e.CatchUp = &CatchUp{StartedAt: e.CatchUp.StartedAt, Ran: true}
	}
	if run.Outcome == runstatus.OutcomeSuccess {
		e.Closed, e.Run = cmp.Or(run.FinishedAt, &run.StartedAt), run.ID
		return l.a.Change(e)
	}
	if e = e.Ran(run); !open {
		return l.Opened(e)
	}
	return l.a.Change(e)
}

func (l Log) Dismiss(occurrences []string, at time.Time) error {
	var errs []error
	for _, occ := range occurrences {
		if e, open := l.open(occ); open {
			e.Closed, e.Dismissed = &at, true
			errs = append(errs, l.a.Change(e))
		}
	}
	return errors.Join(errs...)
}

func (l Log) Shown() []runstatus.Gap {
	shown := []runstatus.Gap{}
	for _, e := range l.a.Kept() {
		if e.Open() {
			shown = append(shown, e.Gap)
		}
	}
	return shown
}

func Since(shown []runstatus.Gap, from time.Time) []runstatus.Gap {
	return slices.DeleteFunc(slices.Clone(shown), func(g runstatus.Gap) bool { return g.Origin != occurrence.Backfill && g.At.Before(from) })
}

func (l Log) Take(occurrences []string, at time.Time) error {
	var errs []error
	for _, occ := range occurrences {
		if e, open := l.open(occ); open {
			e.CatchUp = &CatchUp{StartedAt: at}
			errs = append(errs, l.a.Change(e))
		}
	}
	return errors.Join(errs...)
}

func (l Log) Taken() []runstatus.Gap {
	var out []runstatus.Gap
	for _, e := range l.a.Kept() {
		if e.taken() {
			out = append(out, e.Gap)
		}
	}
	return out
}

func (l Log) EndCatchUp() error {
	var errs []error
	for _, e := range l.a.Kept() {
		if e.CatchUp != nil {
			e.CatchUp = nil
			errs = append(errs, l.a.Change(e))
		}
	}
	return errors.Join(errs...)
}

func (l Log) CatchingUp() *runstatus.CatchingUp {
	var c *runstatus.CatchingUp
	for _, e := range l.a.Kept() {
		if e.CatchUp == nil {
			continue
		}
		if c == nil {
			c = &runstatus.CatchingUp{StartedAt: e.CatchUp.StartedAt}
		}
		switch {
		case e.CatchUp.Ran && e.Closed != nil && !e.Dismissed:
			c.Done++
		case e.CatchUp.Ran:
			c.Failed++
		case e.Open():
			c.Left++
		}
	}
	return c
}

func (l Log) Stale(from time.Time) ([]string, error) {
	held := map[string]bool{}
	for _, e := range l.a.Kept() {
		held[e.id] = e.CatchUp != nil || e.Open() && e.Origin == occurrence.Backfill
	}
	listed, err := l.a.Listed()
	var out []string
	for _, f := range listed {
		if f.At.Before(from) && !held[f.ID] {
			out = append(out, f.ID)
		}
	}
	return out, err
}

func (l Log) Drop(ids ...string) error { return l.a.Drop(ids...) }

func (l Log) DropAll() error { return l.a.DropAll() }
