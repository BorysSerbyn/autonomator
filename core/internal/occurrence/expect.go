package occurrence

import "time"

const Missed = "missed"

type Expectation struct {
	Schedule Schedule
	Grace    time.Duration
}

func (e Expectation) Set() bool { return e.Schedule != "" }

func (e Expectation) Closed(hook string, since, back, now time.Time) (opened time.Time, ok bool) {
	if now.Before(back.Add(e.Grace)) && since.Before(back.Add(-e.Grace)) {
		since = back.Add(-e.Grace)
	}
	latest, ok := e.Schedule.Latest(hook, since, now.Add(-e.Grace))
	return latest.At(), ok
}

func (e Expectation) Opens(hook string, after, by time.Time) bool {
	_, ok := e.Schedule.Latest(hook, after, by)
	return ok
}

func (e Expectation) MissedEvent(stream string, opened, now time.Time) Observed {
	return Observed{ID: Missed + ":" + Key(opened), Type: Missed, At: now, Stream: stream, Data: map[string]any{
		"from": opened.Format(time.RFC3339), "until": opened.Add(e.Grace).Format(time.RFC3339)}}
}

func (e Observed) windowMissed() (opened time.Time, ok bool) {
	from, _ := e.Data["from"].(string)
	opened, err := time.Parse(time.RFC3339, from)
	return opened.Local(), err == nil && e.Type == Missed && e.ID == Missed+":"+Key(opened)
}
