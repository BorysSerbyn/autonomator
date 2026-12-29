package gaps

import (
	"fmt"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

var t0 = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func hour(h int) time.Time { return t0.Add(time.Duration(h) * time.Hour) }

func ran(at time.Time, origin string, outcome runstatus.Outcome) runstatus.Run {
	end := at.Add(time.Minute)
	return runstatus.Run{ID: fmt.Sprint(at.Unix(), origin), Occurrence: occurrence.Key(at), For: &at, StartedAt: at, FinishedAt: &end, Origin: origin, Outcome: outcome}
}

func shown(l Log) string {
	var out string
	for _, g := range l.Shown() {
		out += fmt.Sprintf("%s %s %s|", g.At.Format("15"), g.Outcome, g.Reason)
	}
	return out
}

func TestWhatOpensAGapAndWhatClosesIt(t *testing.T) {
	l := InMemory()
	for _, err := range []error{
		l.Opened(Missed(hour(0), occurrence.StoredClock)),
		l.Opened(Missed(hour(0), occurrence.StoredClock)),
		l.Ended(ran(hour(1), occurrence.StoredClock, runstatus.OutcomeSuccess)),
		l.Ended(ran(hour(2), occurrence.StoredClock, runstatus.OutcomeFailed)),
		l.Ended(ran(hour(3), occurrence.Manual, runstatus.OutcomeFailed)),
		l.Ended(ran(hour(4), occurrence.CatchUp, runstatus.OutcomeFailed)),
		l.Opened(Missed(hour(5), occurrence.Backfill)),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := shown(l); got != "09 missed not run|11 failed |14  not run yet|" {
		t.Fatalf("opened: %s", got)
	}
	if err := l.Ended(ran(hour(0), occurrence.CatchUp, runstatus.OutcomeSuccess)); err != nil {
		t.Fatal(err)
	}
	if err := l.Dismiss([]string{occurrence.Key(hour(2)), occurrence.Key(hour(7))}, hour(8)); err != nil {
		t.Fatal(err)
	}
	if got := shown(l); got != "14  not run yet|" {
		t.Fatalf("closed by a success and a dismissal: %s", got)
	}
	if err := l.Ended(ran(hour(2), occurrence.CatchUp, runstatus.OutcomeFailed)); err != nil || shown(l) != "14  not run yet|" {
		t.Fatalf("a catch-up's run of a closed gap reopens it: %s %v", shown(l), err)
	}
}

func TestOnlySoManyAreOpen(t *testing.T) {
	l := InMemory()
	for i := range runstatus.MaxGaps + 2 {
		if err := l.Opened(Missed(t0.Add(time.Duration(i)*time.Minute), occurrence.StoredClock)); err != nil {
			t.Fatal(err)
		}
	}
	open := l.Shown()
	if len(open) != runstatus.MaxGaps || !open[0].At.Equal(t0.Add(2*time.Minute)) {
		t.Fatalf("%d open, the oldest %v", len(open), open[0].At)
	}
}

func TestACatchUpsProgressIsOnTheGapsItTook(t *testing.T) {
	l := InMemory()
	for h := range 3 {
		if err := l.Opened(Missed(hour(h), occurrence.StoredClock)); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.Take([]string{occurrence.Key(hour(0)), occurrence.Key(hour(1))}, hour(5)); err != nil {
		t.Fatal(err)
	}
	if c := l.CatchingUp(); c == nil || c.Left != 2 || !c.StartedAt.Equal(hour(5)) || len(l.Taken()) != 2 {
		t.Fatalf("taken: %+v", c)
	}
	worked, failed := ran(hour(0), occurrence.CatchUp, runstatus.OutcomeSuccess), ran(hour(1), occurrence.CatchUp, runstatus.OutcomeFailed)
	worked.StartedAt, failed.StartedAt = hour(5), hour(6)
	for _, err := range []error{l.Ended(worked), l.Ended(failed)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if c := l.CatchingUp(); c.Done != 1 || c.Failed != 1 || c.Left != 0 || len(l.Taken()) != 0 {
		t.Fatalf("ran: %+v", c)
	}
	if stale, err := l.Stale(hour(10)); err != nil || len(stale) != 1 {
		t.Fatalf("only the gap it didn't take ages out while it catches up: %v %v", stale, err)
	}
	if err := l.EndCatchUp(); err != nil || l.CatchingUp() != nil || len(l.Kept()) != 2 {
		t.Fatalf("caught up: %+v %v", l.Kept(), err)
	}
}
