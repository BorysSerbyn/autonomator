//go:build unix

package watchers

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
)

func testRunner(t *testing.T) (*Runner, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var heard []string
	r := &Runner{StatePath: filepath.Join(t.TempDir(), "watcher-state.json"), Awake: func() bool { return true },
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

func TestRunnerHandle(t *testing.T) {
	r, heard := testRunner(t)
	ctx := context.Background()
	ev := func(id string) occurrence.Observed { return occurrence.Observed{ID: id, Type: "x", At: time.Now()} }
	cursor := "c1"
	r.handle(ctx, "cal", []occurrence.Observed{ev("1"), ev("2")}, &cursor, nil)
	r.handle(ctx, "cal", []occurrence.Observed{ev("2"), ev("3")}, nil, nil)
	if got := heard(); !slices.Equal(got, []string{"cal/1", "cal/2", "cal/3"}) {
		t.Fatalf("heard %v", got)
	}
	r.handle(ctx, "cal", nil, nil, errors.New("it broke"))
	st, err := LoadState(r.StatePath)
	if err != nil || st.Watchers["cal"].Cursor != "c1" || st.Watchers["cal"].Error != "it broke" || len(st.Watchers["cal"].Seen) != 3 {
		t.Fatalf("saved %+v %v", st.Watchers["cal"], err)
	}

	again, heardAgain := testRunner(t)
	again.StatePath = r.StatePath
	again.Load()
	again.handle(ctx, "cal", []occurrence.Observed{ev("1"), ev("4")}, nil, nil)
	if got := heardAgain(); !slices.Equal(got, []string{"cal/4"}) {
		t.Fatalf("after a restart: %v", got)
	}
	again.handle(ctx, "cal", nil, nil, errors.New("it broke"))
	again.ClearErrors([]string{"cal"})
	if st, _ := LoadState(r.StatePath); st.Watchers["cal"].Error != "" {
		t.Fatalf("not cleared: %q", st.Watchers["cal"].Error)
	}
}

func TestRunnerSync(t *testing.T) {
	r, _ := testRunner(t)
	r.Awake = func() bool { return false }
	var mu sync.Mutex
	var log []string
	r.Log = func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		log = append(log, format+" "+args[0].(string))
	}
	run := func(name, key string) Run {
		return Run{Watcher: Watcher{Name: name, Mode: ModeStream}, Key: key,
			Invoke: func() (programs.Invocation, error) { return programs.Invocation{}, errors.New("not run") }}
	}
	ctx := context.Background()
	r.Sync(ctx, []Run{run("a", "1"), run("b", "1")})
	r.Sync(ctx, []Run{run("a", "2")})
	r.Stop()
	mu.Lock()
	defer mu.Unlock()
	slices.Sort(log)
	want := []string{"watcher %s: starting (%s) a", "watcher %s: starting (%s) a", "watcher %s: starting (%s) b",
		"watcher %s: stopping a", "watcher %s: stopping b"}
	if !slices.Equal(log, want) {
		t.Fatalf("log %q", log)
	}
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
	r.Sync(context.Background(), []Run{{Watcher: Watcher{Name: "cal", Mode: ModePoll, Interval: time.Hour}, Key: "1",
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

func TestRunnerHearsAStreamAndRecordsItsEnd(t *testing.T) {
	r, heard := testRunner(t)
	w := script(t, "executable: ./watch\nmode: stream\n", "echo '{\"id\":\"s1\",\"type\":\"meeting.started\"}'\nexit 1\n")
	invoked := make(chan struct{}, 2)
	r.Sync(context.Background(), []Run{{Watcher: w, Key: "1", Invoke: func() (programs.Invocation, error) {
		select {
		case invoked <- struct{}{}:
		default:
		}
		return invocation(t, w), nil
	}}})
	<-invoked
	<-invoked
	r.Stop()
	st, err := LoadState(r.StatePath)
	if err != nil || !strings.Contains(st.Watchers[w.Name].Error, "its stream ended") {
		t.Fatalf("state %+v %v", st.Watchers[w.Name], err)
	}
	if got := heard(); !slices.Equal(got, []string{"cal/s1"}) {
		t.Fatalf("heard %v", got)
	}
}
