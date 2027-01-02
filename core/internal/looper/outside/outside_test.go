package outside_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/outside"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
)

func runs(t *testing.T, awake func(context.Context) bool, open func(nth int) (outside.Source, error), lasts time.Duration) (went []string) {
	t.Helper()
	var one sync.Mutex
	synctest.Test(t, func(t *testing.T) {
		r := &outside.Runner{Under: t.Context(), UntilAwake: awake, MinBackoff: time.Second, Log: func(string, ...any) {}, Went: func(_ string, how outside.Went) {
			one.Lock()
			defer one.Unlock()
			switch {
			case how.Failed != nil:
				went = append(went, how.Failed.Error())
			case how.Started:
				went = append(went, "started")
			case how.Worked:
				went = append(went, "worked")
			default:
				went = append(went, "is up")
			}
		}}
		times := 0
		r.Start(outside.Run{Stream: "the weather", Open: func() (outside.Source, error) { times++; return open(times) }})
		time.Sleep(lasts)
		r.Stop()
	})
	return went
}

func always(context.Context) bool { return true }

func TestAStreamIsStartedAgainWheneverItEndsAndSaysHowItWent(t *testing.T) {
	ends := func(after time.Duration, why error) func(int) (outside.Source, error) {
		return func(int) (outside.Source, error) {
			return func(ctx context.Context, _ func(sequencer.Event)) error {
				select {
				case <-ctx.Done():
				case <-time.After(after):
				}
				return why
			}, nil
		}
	}
	for what, c := range map[string]struct {
		open  func(nth int) (outside.Source, error)
		lasts time.Duration
		want  []string
	}{
		"goes on":     {ends(time.Hour, nil), 2 * time.Minute, []string{"started", "is up"}},
		"ends":        {ends(time.Second, nil), 4 * time.Second, []string{"started", "it stopped: it ended", "started", "it stopped: it ended"}},
		"ends late":   {ends(time.Hour, errors.New("no network")), time.Hour + 2*time.Second, []string{"started", "is up", "worked", "started"}},
		"can't start": {ends(0, outside.NeverStarted(errors.New("no port"))), time.Second / 2, []string{"started", "no port"}},
		"can't open":  {func(int) (outside.Source, error) { return nil, errors.New("untrusted") }, time.Second / 2, []string{"untrusted"}},
	} {
		if got := runs(t, always, c.open, c.lasts); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", what, got, c.want)
		}
	}
}

func TestAStreamWaitsUntilTheComputerIsAwake(t *testing.T) {
	opened := 0
	runs(t, func(ctx context.Context) bool { <-ctx.Done(); return false }, func(int) (outside.Source, error) { opened++; return nil, nil }, time.Hour)
	if opened != 0 {
		t.Errorf("opened %d times while asleep", opened)
	}
}

func TestAStreamIsReadAsWhatItTells(t *testing.T) {
	const (
		warmth outside.Stream[int]    = "warmth"
		doors  outside.Stream[string] = "doors"
	)
	var by sequencer.Fired
	tell := func(ev sequencer.Event) { by.Events = append(by.Events, ev) }
	each := errors.Join(
		warmth.From(func(_ context.Context, tell func(int)) error { tell(19); tell(20); return nil })(t.Context(), tell),
		doors.From(func(_ context.Context, tell func(string)) error { tell("open"); return nil })(t.Context(), tell),
		outside.Stream[int]("another").From(func(_ context.Context, tell func(int)) error { tell(3); return nil })(t.Context(), tell))
	if got := warmth.In(by); each != nil || !slices.Equal(got, []int{19, 20}) {
		t.Errorf("it told %v, %v", got, each)
	}
}
