package history

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func ok[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func at(h int) time.Time { return t0.Add(time.Duration(h) * time.Hour) }

func meeting(id string, h int) occurrence.Observed {
	return occurrence.Observed{ID: id, Stream: "cal", Type: "started", At: at(h), Data: map[string]any{"title": id}}
}

func line(why occurrence.Actual, h int, outcome runstatus.Outcome) *Entry {
	run := runstatus.Run{ID: "x/" + archive.Stamp(at(h)), StartedAt: at(h), FinishedAt: new(at(h).Add(time.Minute)), Outcome: outcome, Origin: why.Stored(), Occurrence: why.Key(), For: new(why.At())}
	return &Entry{Run: run, Events: why.Observed(), StandsAlone: true}
}

func whichAreGaps(g Gaps) string {
	var out []string
	for _, gap := range g.Open() {
		var of []string
		for _, ev := range gap.Events {
			of = append(of, ev.ID)
		}
		if gap.Time != nil {
			of = append(of, gap.Time.Format("15"))
		}
		out = append(out, strings.Join(of, "+")+" "+string(gap.Last.Outcome))
	}
	return strings.Join(out, ", ")
}

func TestAGapIsWhatALineSaysDidntWorkAndNothingHasWorkedForSince(t *testing.T) {
	const failed, missed, worked = runstatus.OutcomeFailed, runstatus.OutcomeMissed, runstatus.OutcomeSuccess
	due := func(evs ...occurrence.Observed) occurrence.Actual {
		return occurrence.Of("x", occurrence.OnEvent, evs...)
	}
	again := func(evs ...occurrence.Observed) occurrence.Actual {
		return occurrence.Of("x", occurrence.CatchUp, evs...)
	}
	aTime := func(origin string, h int) occurrence.Actual { return occurrence.At("x", origin, at(h)) }
	one, two := meeting("1", 1), meeting("2", 2)
	onlyLatest := line(due(one), 1, failed)
	onlyLatest.StandsAlone = false
	running := line(due(one), 1, runstatus.OutcomeRunning)
	running.FinishedAt = nil
	for what, c := range map[string]struct {
		lines []*Entry
		want  string
	}{
		"a run that worked":                    {[]*Entry{line(due(one), 1, worked)}, ""},
		"one that failed":                      {[]*Entry{line(due(one), 1, failed)}, "1 failed"},
		"one that goes on":                     {[]*Entry{running}, ""},
		"one where only the latest counted":    {[]*Entry{onlyLatest}, ""},
		"a batch":                              {[]*Entry{line(due(one, two), 2, failed)}, "1+2 failed"},
		"a batch, part of which worked":        {[]*Entry{line(due(one, two), 2, failed), line(again(one), 3, worked)}, "2 failed"},
		"a batch, part of which failed again":  {[]*Entry{line(due(one, two), 2, failed), line(again(one), 3, runstatus.OutcomeStopped)}, "1 stopped, 2 failed"},
		"times that passed, the later first":   {[]*Entry{line(aTime(occurrence.OnEvent, 3), 3, missed), line(aTime(occurrence.OnEvent, 1), 1, missed)}, "10 missed, 12 missed"},
		"a time caught up on":                  {[]*Entry{line(aTime(occurrence.OnEvent, 1), 1, missed), line(aTime(occurrence.CatchUp, 1), 5, worked)}, ""},
		"a time backfilled, which failed":      {[]*Entry{line(aTime(occurrence.OnEvent, 1), 1, missed), line(aTime(occurrence.Backfill, 1), 5, failed)}, "10 failed"},
		"a run by hand at that time":           {[]*Entry{line(aTime(occurrence.OnEvent, 1), 1, missed), line(aTime(occurrence.Manual, 1), 5, worked)}, "10 missed"},
		"its event fired by hand":              {[]*Entry{line(due(one), 1, failed), line(occurrence.Of("x", occurrence.Manual, one), 5, worked)}, ""},
		"one by hand that failed":              {[]*Entry{line(occurrence.Of("x", occurrence.Manual, one), 5, failed)}, ""},
		"a retry that is filed before its gap": {[]*Entry{line(again(one), 1, worked), line(due(one), 3, failed)}, ""},
	} {
		var g Gaps
		for _, e := range c.lines {
			g = g.After(e)
		}
		if got := whichAreGaps(g); got != c.want {
			t.Errorf("%s: %q, want %q", what, got, c.want)
		}
	}
}

func TestOnlyTheNewestGapsCountAndThoseOfItsWindow(t *testing.T) {
	var g Gaps
	for i := range runstatus.MaxGaps + 2 {
		why := occurrence.At("x", occurrence.OnEvent, t0.Add(time.Duration(i)*time.Minute))
		e := line(why, 0, runstatus.OutcomeMissed)
		e.ID = "x/" + archive.Stamp(why.At())
		g = g.After(e)
	}
	open := g.Open()
	if len(open) != runstatus.MaxGaps || !open[0].At().Equal(t0.Add(2*time.Minute)) {
		t.Fatalf("%d open, the oldest %v", len(open), open[0].At())
	}
	stays := open[0].Key()
	g = g.Since(open[runstatus.MaxGaps-1].At(), func(gap Gap) bool { return gap.Key() == stays })
	if open = g.Open(); len(open) != 2 || open[0].Key() != stays {
		t.Fatalf("%d open since then", len(open))
	}
	if as := g.Since(open[1].At(), func(gap Gap) bool { return gap.Key() == stays }); !as.Same(g) {
		t.Error("it says it changed though nothing did")
	}
}

func TestALargeBatchKeepsItsEventsOnlyWhileItsAGap(t *testing.T) {
	big := meeting("big", 1)
	big.Data["notes"] = strings.Repeat("x", EventsCap)
	batch := occurrence.Of("x", occurrence.OnEvent, big, meeting("small", 2))
	runs := ok(archive.Open(t.TempDir(), archive.Keep[Entry]{}))(t)
	files := func(e *Entry) *Entry { return new(ok(runs.Append(*e))(t)) }
	count := func(e *Entry) int { return len(ok(Read(runs, e.ID))(t).Events) }

	worked := files(line(batch, 2, runstatus.OutcomeSuccess))
	failed := files(line(batch, 3, runstatus.OutcomeFailed))
	again := files(line(occurrence.Of("x", occurrence.CatchUp, batch.Observed()...), 4, runstatus.OutcomeFailed))
	if count(worked) != 1 || count(failed) != 2 || count(again) != 1 {
		t.Fatalf("kept %d of one that worked, %d of a gap and %d of its catch-up", count(worked), count(failed), count(again))
	}
	g := Gaps{}.After(failed).After(again)
	if left := g.TooLong(); len(left) != 0 {
		t.Fatalf("too long while it's a gap: %v", left)
	}
	g = g.After(line(occurrence.Of("x", occurrence.CatchUp, batch.Observed()...), 5, runstatus.OutcomeSuccess))
	if got := g.TooLong(); !slices.Equal(got, []string{failed.ID}) {
		t.Fatalf("once it worked, too long: %v", got)
	}
}

func TestALineIsFiledNoEarlierThanWhatItsForThoughTheClockWasSetBack(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	ahead := now.Add(2 * time.Hour)
	began := runstatus.Run{Hook: "sheet", StartedAt: now, Outcome: runstatus.OutcomeFailed}
	time := func(origin string) runstatus.Run {
		is := began
		is.Origin, is.Occurrence = origin, occurrence.Key(ahead)
		return is
	}
	runs := ok(archive.Open(t.TempDir(), archive.Keep[Entry]{}))(t)
	for what, e := range map[string]Entry{
		"a time":     {Run: time(occurrence.StoredClock)},
		"an event":   {Run: began, Events: []occurrence.Observed{{ID: "1", Stream: "cal", At: now, Heard: ahead}}},
		"a catch-up": {Run: time(occurrence.CatchUp), AskedAt: &ahead},
	} {
		id := ok(runs.Append(e))(t).ID
		found := false
		if err := runs.Since(ahead, func(e *Entry) { found = found || e.ID == id }); err != nil || !found {
			t.Errorf("%s, read since it came: found %v, %v", what, found, err)
		}
	}
}

func TestAGapThatWorkedStaysClosedWhicheverOfItsRunsIsFiledLast(t *testing.T) {
	at := time.Now().Truncate(time.Hour)
	first, second := at.Add(time.Minute), at.Add(-time.Hour)
	run := func(asked *time.Time, origin string, outcome runstatus.Outcome) Entry {
		return Entry{Run: runstatus.Run{ID: "sheet/x", Hook: "sheet", Origin: origin, Occurrence: occurrence.Key(at), StartedAt: at, FinishedAt: &at, Outcome: outcome}, AskedAt: asked, StandsAlone: true}
	}
	due, worked, failed := run(nil, occurrence.StoredClock, runstatus.OutcomeFailed), run(&second, occurrence.CatchUp, runstatus.OutcomeSuccess), run(&first, occurrence.CatchUp, runstatus.OutcomeFailed)
	for _, filed := range [][]Entry{{due, failed, worked}, {worked, due, failed}, {worked, failed, due}} {
		var gaps Gaps
		for _, e := range filed {
			gaps = gaps.After(&e)
		}
		tried := gaps.Retried(occurrence.Key(at))
		if _, ran := tried.As(second); len(gaps.Open()) != 0 || !tried.Worked() || !ran {
			t.Errorf("open: %+v, tried: %+v", gaps.Open(), tried)
		}
	}
}
