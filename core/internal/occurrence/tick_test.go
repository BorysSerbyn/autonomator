package occurrence

import (
	"testing"
	"time"
)

func TestATickIsReadBackAsItWasSaid(t *testing.T) {
	now := time.Now().Round(0)
	for _, tick := range []Tick{{At: now}, {Since: now.Add(-TickEvery), At: now}} {
		if got, ok := TickOf(Observed{Type: Ticked, Data: tick.Data()}); !ok || !got.At.Equal(tick.At) || !got.Since.Equal(tick.Since) {
			t.Fatalf("%+v came back %+v, %v", tick, got, ok)
		}
	}
}
