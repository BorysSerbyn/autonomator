package occurrence

import "time"

const Missed = "missed"

type Expectation struct {
	Schedule Schedule
	Grace    time.Duration
}

func (e Expectation) Set() bool { return e.Schedule != "" }

func (e Expectation) LooksBack() time.Duration { return e.Grace + 24*time.Hour }

func (e Expectation) Closed(hook string, since, back, now time.Time) (opened time.Time, ok bool) {
	now = now.Add(-inFlight)
	if now.Before(back.Add(e.Grace)) && since.Before(back.Add(-e.Grace)) {
		since = back.Add(-e.Grace)
	}
	latest, ok := e.Schedule.Latest(hook, since, now.Add(-e.Grace))
	return latest.At(), ok
}

func (e Expectation) MissedEvent(stream string, opened time.Time) Observed {
	at := opened.Add(e.Grace)
	return Observed{ID: Missed + ":" + Key(opened), Type: Missed, At: at, Heard: at.Add(inFlight), Stream: stream, Data: map[string]any{
		"from": opened.Format(time.RFC3339), "until": opened.Add(e.Grace).Format(time.RFC3339)}}
}
