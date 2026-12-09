package occurrence

import "time"

func Key(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func EventKey(watcher, id string) string { return watcher + ":" + id }

const (
	Schedule = "schedule"
	Manual   = "manual"
	Backfill = "backfill"
	CatchUp  = "catch-up"
	Event    = "event"
)

type Occurrence struct {
	Trigger string         `json:"trigger"`
	ID      string         `json:"id"`
	At      time.Time      `json:"at"`
	Data    map[string]any `json:"data,omitempty"`
}

func New(kind string, t time.Time) Occurrence {
	return Occurrence{Trigger: kind, ID: kind + ":" + t.Format("2006-01-02T15:04:05"), At: t}
}

func (o Occurrence) CatchesUp() bool { return o.Trigger == CatchUp || o.Trigger == Backfill }

func Stale(at, now time.Time, staleness time.Duration) (time.Duration, bool) {
	late := now.Sub(at)
	return late, late > staleness
}

func (o Occurrence) Input() map[string]any {
	in := map[string]any{"kind": o.Trigger, "id": o.ID, "at": o.At.Format(time.RFC3339)}
	if len(o.Data) > 0 {
		in["data"] = o.Data
	}
	return in
}
