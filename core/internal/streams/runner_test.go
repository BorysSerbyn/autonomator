package streams_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type heard struct {
	mu     sync.Mutex
	events []string
	logged []string
}

func (h *heard) Events() []string { h.mu.Lock(); defer h.mu.Unlock(); return slices.Clone(h.events) }
func (h *heard) Logged() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return strings.Join(h.logged, "\n")
}

func testRunner(t *testing.T) (*streams.Runner, *heard) {
	t.Helper()
	h := &heard{}
	r := &streams.Runner{StatePath: filepath.Join(t.TempDir(), "stream-state.json"), Awake: func() bool { return true },
		Slept: func(time.Time) bool { return false }, AwakePoll: time.Millisecond, MinBackoff: time.Millisecond,
		Log: func(format string, args ...any) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.logged = append(h.logged, fmt.Sprintf(format, args...))
		},
		Heard: func(_ context.Context, w string, evs []occurrence.Observed, _ time.Time) {
			h.mu.Lock()
			defer h.mu.Unlock()
			for _, ev := range evs {
				h.events = append(h.events, w+"/"+ev.ID)
			}
		}}
	t.Cleanup(r.Stop)
	return r, h
}

func printing(lines ...string) streams.Lines {
	return func(ctx context.Context, _ string, w io.Writer) error {
		if _, err := io.WriteString(w, strings.Join(lines, "\n")+"\n"); err != nil {
			return err
		}
		<-ctx.Done()
		return nil
	}
}

func failing(r *streams.Runner, name string) string {
	if st := r.States()[name]; st != nil {
		return st.Failing().String()
	}
	return ""
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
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
	read := make(chan struct{}, 1)
	r.Sync(context.Background(), []streams.Run{{Stream: streams.Stream{Name: "cal", Mode: streams.ModePoll, Interval: time.Hour, Timeout: time.Second,
		Lines: func(context.Context, string, io.Writer) error {
			select {
			case read <- struct{}{}:
			default:
			}
			return errors.New("not read")
		}}}})
	<-checked
	<-checked
	select {
	case <-read:
		t.Fatal("polled in a maintenance wake")
	default:
	}
	awake.Store(true)
	<-read
}

func TestAPollIsReadWithItsCursor(t *testing.T) {
	r, h := testRunner(t)
	var mu sync.Mutex
	var given []string
	r.Sync(context.Background(), []streams.Run{{Stream: streams.Stream{Name: "cal", Mode: streams.ModePoll, Interval: 10 * time.Millisecond, Timeout: time.Second,
		Lines: func(_ context.Context, cursor string, w io.Writer) error {
			mu.Lock()
			given = append(given, cursor)
			mu.Unlock()
			_, err := io.WriteString(w, `{"id":"e1","type":"meeting.started","data":{"title":"Standup"}}`+"\n\n"+`{"id":"e2","type":"meeting.started"}`+"\n"+`{"cursor":"after-e2"}`+"\n")
			return err
		}}}})
	waitUntil(t, "a second poll", func() bool { mu.Lock(); defer mu.Unlock(); return len(given) >= 2 })
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(given[:2], []string{"", "after-e2"}) || !slices.Equal(h.Events(), []string{"cal/e1", "cal/e2"}) {
		t.Fatalf("given %q, heard %v", given, h.Events())
	}
}

func TestAPollThatFailsIsTheStreamsError(t *testing.T) {
	r, _ := testRunner(t)
	poll := func(name string, timeout time.Duration, lines streams.Lines) streams.Run {
		return streams.Run{Stream: streams.Stream{Name: name, Mode: streams.ModePoll, Interval: time.Hour, Timeout: timeout, Lines: lines}}
	}
	r.Sync(context.Background(), []streams.Run{
		poll("failed", time.Second, func(context.Context, string, io.Writer) error { return errors.New("exit status 3") }),
		poll("slow", 20*time.Millisecond, func(ctx context.Context, _ string, _ io.Writer) error { <-ctx.Done(); return ctx.Err() }),
		poll("junk", time.Second, func(_ context.Context, _ string, w io.Writer) error {
			_, err := io.WriteString(w, "hello\n")
			return err
		}),
	})
	for name, want := range map[string]string{"failed": "exit status 3", "slow": "took longer", "junk": "line 1"} {
		waitUntil(t, name+"'s error", func() bool { return strings.Contains(failing(r, name), want) })
	}
}

func TestRunnerHearsALiveStreamAndRecordsItsEnd(t *testing.T) {
	r, h := testRunner(t)
	var told atomic.Int32
	r.FailuresChanged = func() { told.Add(1) }
	read := make(chan struct{}, 2)
	r.Sync(context.Background(), []streams.Run{{Stream: streams.Stream{Name: "cal", Mode: streams.ModeLive,
		Lines: func(_ context.Context, _ string, w io.Writer) error {
			select {
			case read <- struct{}{}:
			default:
			}
			_, _ = io.WriteString(w, `{"id":"s1","type":"meeting.started"}`+"\n")
			return errors.New("exit status 1")
		}}}})
	<-read
	<-read
	r.Stop()
	st, err := streams.LoadState(r.StatePath)
	if err != nil || !strings.Contains(st.Streams["cal"].Failing().String(), "it stopped: exit status 1") {
		t.Fatalf("state %+v %v", st.Streams["cal"], err)
	}
	if got := h.Events(); !slices.Equal(got, []string{"cal/s1"}) {
		t.Fatalf("heard %v", got)
	}
	if told.Load() != 1 {
		t.Fatalf("told %d times that it started failing, for one failure", told.Load())
	}
}

func TestALiveStreamSkipsWhatIsntAnEventAndKeepsItsCursor(t *testing.T) {
	r, h := testRunner(t)
	r.Sync(context.Background(), []streams.Run{{Stream: streams.Stream{Name: "mail", Mode: streams.ModeLive,
		Lines: printing(`{"id":"s1","type":"email.received"}`, "junk", `{"cursor":"c1"}`, `{"id":"s2","type":"email.received"}`)}}})
	waitUntil(t, "its events", func() bool { return len(h.Events()) == 2 })
	r.Stop()
	if !slices.Equal(h.Events(), []string{"mail/s1", "mail/s2"}) || r.States()["mail"].Cursor != "c1" || !strings.Contains(h.Logged(), "skipped a line it printed") {
		t.Fatalf("heard %v, state %+v, logged %q", h.Events(), r.States()["mail"], h.Logged())
	}
}

func TestUndeclaredEventsAreDropped(t *testing.T) {
	r, h := testRunner(t)
	r.Sync(context.Background(), []streams.Run{{Stream: streams.Stream{Name: "keys", Mode: streams.ModeLive, Types: []string{"key.end"},
		Lines: printing(`{"id":"1","type":"key.end"}`, `{"id":"2","type":"key.pgup"}`, `{"id":"3","type":"key.pgup"}`)}}})
	waitUntil(t, "its event", func() bool { return len(h.Events()) == 1 })
	r.Stop()
	if !slices.Equal(h.Events(), []string{"keys/1"}) || strings.Count(h.Logged(), "dropped its key.pgup events") != 1 {
		t.Fatalf("heard %v, logged %q", h.Events(), h.Logged())
	}
}

func TestAStreamThatPanicsFailsAlone(t *testing.T) {
	r, h := testRunner(t)
	r.Sync(context.Background(), []streams.Run{
		{Stream: streams.Stream{Name: "broken", Mode: streams.ModeLive, Lines: func(context.Context, string, io.Writer) error { panic("a bug") }}},
		{Stream: streams.Stream{Name: "cal", Mode: streams.ModeLive, Lines: printing(`{"id":"s1","type":"meeting.started"}`)}},
	})
	waitUntil(t, "the panic as its error", func() bool { return strings.Contains(failing(r, "broken"), "it panicked: a bug") })
	waitUntil(t, "the other stream's event", func() bool { return slices.Contains(h.Events(), "cal/s1") })
	if !strings.Contains(h.Logged(), "goroutine") {
		t.Fatalf("its stack isn't logged: %q", h.Logged())
	}
}
