//go:build unix

package streams_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func testRunner(t *testing.T) (*streams.Runner, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var heard []string
	r := &streams.Runner{StatePath: filepath.Join(t.TempDir(), "stream-state.json"), Awake: func() bool { return true },
		Slept: func(time.Time) bool { return false }, AwakePoll: time.Millisecond, MinBackoff: time.Millisecond,
		Log: func(string, ...any) {},
		Heard: func(_ context.Context, w string, evs []occurrence.Observed, _ time.Time) {
			mu.Lock()
			defer mu.Unlock()
			for _, ev := range evs {
				heard = append(heard, w+"/"+ev.ID)
			}
		}}
	return r, func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(heard) }
}

func TestRunnerWaitsUntilFullyAwake(t *testing.T) {
	r, _ := testRunner(t)
	var awake atomic.Bool
	checked := make(chan struct{}, 1)
	r.Awake = func() bool {
		select {
		case checked <- struct{}{}:
		default:
		}
		return awake.Load()
	}
	invoked := make(chan struct{}, 1)
	r.Sync(context.Background(), []streams.Run{{Stream: streams.Stream{Name: "cal", Mode: streams.ModePoll, Interval: time.Hour}, Key: "1",
		Invoke: func() (programs.Invocation, error) {
			select {
			case invoked <- struct{}{}:
			default:
			}
			return programs.Invocation{}, errors.New("not run")
		}}})
	defer r.Stop()
	<-checked
	<-checked
	select {
	case <-invoked:
		t.Fatal("polled in a maintenance wake")
	default:
	}
	awake.Store(true)
	<-invoked
}

func TestRunnerHearsALiveStreamAndRecordsItsEnd(t *testing.T) {
	r, heard := testRunner(t)
	w := script(t, "executable: ./watch\nmode: live\n", "echo '{\"id\":\"s1\",\"type\":\"meeting.started\"}'\nexit 1\n")
	var told atomic.Int32
	r.FailuresChanged = func() { told.Add(1) }
	invoked := make(chan struct{}, 2)
	r.Sync(context.Background(), []streams.Run{{Stream: w, Key: "1", Invoke: func() (programs.Invocation, error) {
		select {
		case invoked <- struct{}{}:
		default:
		}
		return invocation(t, w), nil
	}}})
	<-invoked
	<-invoked
	r.Stop()
	st, err := streams.LoadState(r.StatePath)
	if err != nil || !strings.Contains(st.Streams[w.Name].Failing().String(), "it stopped") {
		t.Fatalf("state %+v %v", st.Streams[w.Name], err)
	}
	if got := heard(); !slices.Equal(got, []string{"cal/s1"}) {
		t.Fatalf("heard %v", got)
	}
	if told.Load() != 1 {
		t.Fatalf("told %d times that it started failing, for one failure", told.Load())
	}
}
