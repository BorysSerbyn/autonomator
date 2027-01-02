package engine

import (
	"os"
	"testing"
	"testing/synctest"
	"time"
)

func TestAStateFileIsWrittenAtOnceAfterATriggerThatChangedNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := testApp(t)
		writeUntrusted(t, a, "standup", "")
		if err := a.TrustNow("standup"); err != nil {
			t.Fatal(err)
		}
		h := hookNamed(a.graph, "keep the state file of automation standup")
		file := a.Layout.StateOf(automationKey + "standup")
		saved := func() bool {
			_ = a.graph.inside().Fires(t.Context(), h)(t.Context())
			synctest.Wait()
			_, err := os.Stat(file)
			return err == nil
		}
		if !saved() || !h.LastRan().IsZero() {
			t.Fatalf("it was as it should be, and yet a run was recorded: %+v", h.LastRan())
		}
		for _, at := range []struct {
			what string
			want bool
		}{{"just after a trigger that changed nothing", true}, {"just after it was written", false}} {
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
			if got := saved(); got != at.want {
				t.Fatalf("%s: written %v, not %v", at.what, got, at.want)
			}
		}
		time.Sleep(savingEvery)
		synctest.Wait()
		if _, err := os.Stat(file); err != nil {
			t.Fatalf("a second later: %v", err)
		}
	})
}
