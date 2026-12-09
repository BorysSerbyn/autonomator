package hooks

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/watchers"
)

// MaxBatch is the most events one batch run gets: the latest ones.
const MaxBatch = 100

// Occurrence is a hook's run for events, fired by trig (occurrence.Event,
// or occurrence.Manual for a sample fired by hand): it's for the latest one's
// time, and identified by it.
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

// EventsOf are the events an occurrence carries (a hook's run's).
func EventsOf(occ occurrence.Occurrence) []watchers.Event {
	evs, _ := occ.Data["events"].([]watchers.Event)
	return evs
}

// Merge folds a later occurrence's events into one waiting (a hook that
// batches).
func Merge(waiting, next occurrence.Occurrence) occurrence.Occurrence {
	return Occurrence(waiting.Trigger, append(EventsOf(waiting), EventsOf(next)...)...)
}

// Split is occ's events no older than staleness at now (fresh), and the
// others.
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
