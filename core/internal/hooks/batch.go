package hooks

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/watchers"
)

const MaxBatch = 100

func Occurrence(trig string, evs ...watchers.Event) occurrence.Occurrence {
	if len(evs) > MaxBatch {
		evs = evs[len(evs)-MaxBatch:]
	}
	last := evs[len(evs)-1]
	at := last.At
	for _, e := range evs {
		if e.At.After(at) {
			at = e.At
		}
	}
	return occurrence.Occurrence{Trigger: trig, ID: trig + ":" + last.Watcher + ":" + last.ID, At: at,
		Data: map[string]any{"events": evs}}
}

func EventsOf(occ occurrence.Occurrence) []watchers.Event {
	evs, _ := occ.Data["events"].([]watchers.Event)
	return evs
}

func Merge(waiting, next occurrence.Occurrence) occurrence.Occurrence {
	return Occurrence(waiting.Trigger, append(EventsOf(waiting), EventsOf(next)...)...)
}

func Split(occ occurrence.Occurrence, staleness time.Duration, now time.Time) (fresh, stale []watchers.Event) {
	for _, e := range EventsOf(occ) {
		if _, old := occurrence.Stale(e.At, now, staleness); old {
			stale = append(stale, e)
		} else {
			fresh = append(fresh, e)
		}
	}
	return fresh, stale
}
