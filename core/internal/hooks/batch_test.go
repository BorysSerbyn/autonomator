package hooks

import (
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/watchers"
)

func TestSplitTakesOnlyTheStalePart(t *testing.T) {
	now := time.Now()
	old := watchers.Event{ID: "m1", Watcher: "cal", At: now.Add(-time.Hour)}
	fresh := watchers.Event{ID: "m2", Watcher: "cal", At: now}
	kept, stale := Split(Occurrence(occurrence.Event, old, fresh), time.Minute, now)
	if len(kept) != 1 || kept[0].ID != "m2" || len(stale) != 1 || stale[0].ID != "m1" {
		t.Fatalf("fresh %+v, stale %+v", kept, stale)
	}
}
