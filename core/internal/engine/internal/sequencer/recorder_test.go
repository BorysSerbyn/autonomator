package sequencer

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/going"
)

const (
	stateChanges = "state changes"
	itsTime      = "it's time"
)

type hook struct {
	name      string
	kind      Kind
	atMost    time.Duration
	unawaited bool
	wants     func(ev Event, again bool) bool
	runs      func(ctx context.Context, by Fired) error
}

func anyHook(Hook) bool { return true }

func (h *hook) Name() string          { return h.name }
func (h *hook) Kind() Kind            { return h.kind }
func (h *hook) AtMost() time.Duration { return h.atMost }
func (h *hook) IsAwaited() bool       { return !h.unawaited }
func (h *hook) Feeds() (pipe string) {
	if h.kind == Evaluator {
		pipe = h.name
	}
	return pipe
}
func (h *hook) Wants(ev Event, again bool) (Event, bool) {
	return ev, ev.Type != JustSubscribed && (h.wants == nil || h.wants(ev, again))
}
func (h *hook) Fire(ctx context.Context, by Fired) error { return h.runs(ctx, by) }

type recorder struct {
	*Sequencer
	t   *testing.T
	of  sync.Mutex
	ran []string
}

func onAFakeClock(t *testing.T, test func(t *testing.T, r *recorder)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		r := &recorder{t: t, Sequencer: &Sequencer{
			Going:      &going.Count{},
			Changes:    stateChanges,
			Time:       itsTime,
			WhatsOver:  Event{Stream: stateChanges, Type: "a change is over"},
			Stands:     anyHook,
			StuckOrNot: func(string) {},
			Between:    func(do func()) { do() },
		}}
		test(t, r)
		r.Going.Wait()
	})
}

func (r *recorder) hook(name string, kind Kind, takes time.Duration, from ...string) *hook {
	h := &hook{name: name, kind: kind, wants: func(ev Event, _ bool) bool { return ev.Type != "a change is over" }}
	h.runs = func(_ context.Context, by Fired) error {
		time.Sleep(takes)
		r.did(name + " " + label(by.Observed))
		return nil
	}
	r.hears(h, from...)
	return h
}

func (r *recorder) hears(h Hook, from ...string) {
	r.t.Helper()
	topics := []Topic{}
	for _, name := range from {
		topics = append(topics, Topic{From: name})
	}
	if err := r.Subscribe(map[Hook][]Topic{h: topics}); err != nil {
		r.t.Fatal(err)
	}
	if h.Kind() != Evaluator {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.newcomers[h.Kind()] = nil
	}
}

func (r *recorder) did(what string) {
	r.of.Lock()
	defer r.of.Unlock()
	r.ran = append(r.ran, what)
}

func (r *recorder) got() []string {
	r.of.Lock()
	defer r.of.Unlock()
	is := r.ran
	r.ran = nil
	return is
}

func (r *recorder) wants(when string, want ...string) {
	r.t.Helper()
	if got := r.got(); !slices.Equal(got, want) {
		r.t.Errorf("%s: %q, want %q", when, got, want)
	}
}

func (r *recorder) says(what ...string) {
	for _, one := range what {
		r.Takes(r.t.Context(), changed(one))
	}
}

func changed(what string) Event { return Event{Stream: stateChanges, Type: what} }

func label(evs []Event) string {
	var types []string
	for _, ev := range evs {
		types = append(types, ev.Type)
	}
	return strings.Join(types, "+")
}
