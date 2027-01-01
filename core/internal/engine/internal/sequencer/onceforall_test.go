package sequencer

import (
	"context"
	"testing"
	"time"
)

func TestEvaluatorsAndSensorsTakeAlongAllThatWaitsAndNoOtherHookDoes(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		for name, kind := range map[string]Kind{"builder": Builder, "sensor": Sensor, "evaluator": Evaluator, "unawaited": Unawaited, "controller": Controller, "actuator": Actuator, "automator": Automator, "reporter": Reporter} {
			r.hook(name, kind, time.Second, name+" hears")
			for _, what := range []string{"a", "b", "c"} {
				r.Takes(t.Context(), Event{Stream: name + " hears", Type: what})
				time.Sleep(time.Millisecond)
			}
			r.Going.Wait()
			if kind == Evaluator || kind == Sensor {
				r.wants(name, name+" a", name+" b+c")
			} else {
				r.wants(name, name+" a", name+" b", name+" c")
			}
		}
	})
}

func TestWhoeverWaitsForAnEventThatsTakenAlongIsTold(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		r.hook("h", Sensor, time.Second, stateChanges)
		r.says("first", "second")
		began := time.Now()
		if err := r.Heard(t.Context(), false, changed("third"))(t.Context()); err != nil || time.Since(began) != 2*time.Second {
			t.Errorf("told after %s: %v", time.Since(began), err)
		}
		r.wants("ran", "h first", "h second+third")
	})
}

func TestWhatANewHookFirstLooksAtIsNoCauseOfWhatItFinds(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		r.hook("settles", Controller, time.Millisecond, "first")
		r.Takes(t.Context(), Event{Stream: "first", Type: "begins"})
		var causes int
		looks := &hook{name: "looks", kind: Evaluator, runs: func(_ context.Context, by Fired) error { causes += len(by.Because); return nil }}
		r.hears(&looksAtFirst{looks}, stateChanges)
		r.says("it's subscribed", "one", "another")
		r.Going.Wait()
		if causes != 1 {
			t.Errorf("its first look has %d causes", causes)
		}
	})
}

type looksAtFirst struct{ *hook }

func (*looksAtFirst) Wants(ev Event, _ bool) (Event, bool) { return ev, true }

func TestASensorLooksAsItSubscribesToTheTimeAndAtNothingElse(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		var looked int
		looks := &looksAtFirst{&hook{name: "looks", kind: Sensor, runs: func(context.Context, Fired) error { looked++; return nil }}}
		for _, c := range []struct {
			to   []string
			want int
		}{{[]string{"outside"}, 0}, {[]string{"outside", itsTime}, 1}, {[]string{itsTime, "elsewhere"}, 1}, {[]string{"outside"}, 1}, {[]string{itsTime}, 2}} {
			topics := []Topic{}
			for _, from := range c.to {
				topics = append(topics, Topic{From: from})
			}
			if err := r.Subscribe(map[Hook][]Topic{looks: topics}); err != nil {
				t.Fatal(err)
			}
			r.says("whoever listens to it")
			r.Going.Wait()
			if looked != c.want {
				t.Errorf("once it listens to %q it has looked %d times, not %d", c.to, looked, c.want)
			}
		}
	})
}
