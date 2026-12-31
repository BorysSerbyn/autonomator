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
	reads  []streams.Read
	logged []string
	held   sync.Mutex
	states map[string]streams.StreamState
	logs   map[string]streams.Log
	dir    string
}

func (h *heard) state(name string) streams.StreamState {
	h.held.Lock()
	defer h.held.Unlock()
	return h.states[name]
}

func (h *heard) change(name string, r streams.Read) []occurrence.Observed {
	h.held.Lock()
	defer h.held.Unlock()
	h.reads = append(h.reads, r)
	st := h.states[name]
	fresh, _ := r.To(&st, h.log(name), streams.NoOne)
	h.states[name] = st
	return fresh
}

func (h *heard) streamLog(name string) streams.Log {
	h.held.Lock()
	defer h.held.Unlock()
	return h.log(name)
}

func (h *heard) log(name string) streams.Log {
	if _, ok := h.logs[name]; !ok {
		h.logs[name], _ = streams.OpenLog(filepath.Join(h.dir, name))
	}
	return h.logs[name]
}

func (h *heard) Events() []string { h.mu.Lock(); defer h.mu.Unlock(); return slices.Clone(h.events) }
func (h *heard) Logged() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return strings.Join(h.logged, "\n")
}

func testRunner(t *testing.T) (*streams.Runner, *heard) {
	t.Helper()
	h := &heard{states: map[string]streams.StreamState{}, logs: map[string]streams.Log{}, dir: t.TempDir()}
	r := &streams.Runner{Under: t.Context(), Ended: func(string) {}, State: h.state, StreamLog: h.streamLog, Change: h.change, Awake: func() bool { return true },
		Slept: func(time.Time) bool { return false }, AwakePoll: time.Millisecond, MinBackoff: time.Millisecond,
		Log: func(format string, args ...any) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.logged = append(h.logged, fmt.Sprintf(format, args...))
		},
		Heard: func(w string, evs []occurrence.Observed) {
			h.mu.Lock()
			defer h.mu.Unlock()
			for _, ev := range evs {
				h.events = append(h.events, w+"/"+ev.ID)
			}
		}}
	t.Cleanup(r.Stop)
	return r, h
}

func startAll(r *streams.Runner, runs []streams.Run) {
	for _, run := range runs {
		r.Start(run)
	}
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

func failing(h *heard, name string) string {
	if f := h.streamLog(name).Failing(); f != nil {
		return f.Error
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
	startAll(r, []streams.Run{{Stream: streams.Stream{Name: "cal", Mode: streams.ModePoll, Interval: time.Hour, Timeout: time.Second,
		Open: func() (streams.Lines, error) {
			select {
			case read <- struct{}{}:
			default:
			}
			return nil, errors.New("not opened")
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
	startAll(r, []streams.Run{{Stream: streams.Stream{Name: "cal", Mode: streams.ModePoll, Interval: 10 * time.Millisecond, Timeout: time.Second,
		Open: streams.Reading(func(_ context.Context, cursor string, w io.Writer) error {
			mu.Lock()
			given = append(given, cursor)
			mu.Unlock()
			_, err := io.WriteString(w, `{"id":"e1","type":"meeting.started","data":{"title":"Standup"}}`+"\n\n"+`{"id":"e2","type":"meeting.started"}`+"\n"+`{"cursor":"after-e2"}`+"\n")
			return err
		})}}})
	waitUntil(t, "a second poll", func() bool { mu.Lock(); defer mu.Unlock(); return len(given) >= 2 })
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(given[:2], []string{"", "after-e2"}) || !slices.Equal(h.Events(), []string{"cal/e1", "cal/e2"}) {
		t.Fatalf("given %q, heard %v", given, h.Events())
	}
}

func TestAPollThatFailsIsTheStreamsError(t *testing.T) {
	r, h := testRunner(t)
	poll := func(name string, timeout time.Duration, lines streams.Lines) streams.Run {
		return streams.Run{Stream: streams.Stream{Name: name, Mode: streams.ModePoll, Interval: time.Hour, Timeout: timeout, Open: streams.Reading(lines)}}
	}
	startAll(r, []streams.Run{
		poll("failed", time.Second, func(context.Context, string, io.Writer) error { return errors.New("exit status 3") }),
		poll("slow", 20*time.Millisecond, func(ctx context.Context, _ string, _ io.Writer) error { <-ctx.Done(); return ctx.Err() }),
		poll("junk", time.Second, func(_ context.Context, _ string, w io.Writer) error {
			_, err := io.WriteString(w, "hello\n")
			return err
		}),
	})
	for name, want := range map[string]string{"failed": "exit status 3", "slow": "took longer", "junk": "line 1"} {
		waitUntil(t, name+"'s error", func() bool { return strings.Contains(failing(h, name), want) })
	}
}

func TestRunnerHearsALiveStreamAndRecordsItsEnd(t *testing.T) {
	r, h := testRunner(t)
	read := make(chan struct{}, 2)
	startAll(r, []streams.Run{{Stream: streams.Stream{Name: "cal", Mode: streams.ModeLive,
		Open: streams.Reading(func(_ context.Context, _ string, w io.Writer) error {
			select {
			case read <- struct{}{}:
			default:
			}
			_, _ = io.WriteString(w, `{"id":"s1","type":"meeting.started"}`+"\n")
			return errors.New("exit status 1")
		})}}})
	<-read
	<-read
	r.Stop()
	if got := failing(h, "cal"); !strings.Contains(got, "it stopped: exit status 1") {
		t.Fatalf("it fails of %q", got)
	}
	if got := h.Events(); !slices.Equal(got, []string{"cal/s1"}) {
		t.Fatalf("heard %v", got)
	}
}

func TestALiveStreamSkipsWhatIsntAnEventAndKeepsItsCursor(t *testing.T) {
	r, h := testRunner(t)
	startAll(r, []streams.Run{{Stream: streams.Stream{Name: "mail", Mode: streams.ModeLive,
		Open: streams.Reading(printing(`{"id":"s1","type":"email.received"}`, "junk", `{"cursor":"c1"}`, `{"id":"s2","type":"email.received"}`))}}})
	waitUntil(t, "its events", func() bool { return len(h.Events()) == 2 })
	r.Stop()
	if !slices.Equal(h.Events(), []string{"mail/s1", "mail/s2"}) || h.streamLog("mail").Cursor() != "c1" || !strings.Contains(h.Logged(), "skipped a line it printed") {
		t.Fatalf("heard %v, reads from %q, logged %q", h.Events(), h.streamLog("mail").Cursor(), h.Logged())
	}
}

func TestALiveStreamStoppedMidLineIsntFailing(t *testing.T) {
	r, h := testRunner(t)
	startAll(r, []streams.Run{{Stream: streams.Stream{Name: "mail", Mode: streams.ModeLive,
		Open: streams.Reading(func(ctx context.Context, _ string, w io.Writer) error {
			_, _ = io.WriteString(w, `{"id":"s1","type":"email.received"}`+"\n"+`{"id":"s2","ty`)
			<-ctx.Done()
			return ctx.Err()
		})}}})
	waitUntil(t, "its event", func() bool { return len(h.Events()) == 1 })
	r.Stop()
	if got := failing(h, "mail"); got != "" {
		t.Fatalf("it fails of %q", got)
	}
}

func TestUndeclaredEventsAreDropped(t *testing.T) {
	r, h := testRunner(t)
	startAll(r, []streams.Run{{Stream: streams.Stream{Name: "keys", Mode: streams.ModeLive, Events: streams.Events{{Type: "key.end", Label: "End"}},
		Open: streams.Reading(printing(`{"id":"1","type":"key.end"}`, `{"id":"2","type":"key.pgup"}`, `{"id":"3","type":"key.pgup"}`))}}})
	waitUntil(t, "its event", func() bool { return len(h.Events()) == 1 })
	r.Stop()
	if !slices.Equal(h.Events(), []string{"keys/1"}) || strings.Count(h.Logged(), "dropped its key.pgup events") != 1 {
		t.Fatalf("heard %v, logged %q", h.Events(), h.Logged())
	}
}

func TestALiveStreamThatCantOpenNeverStarted(t *testing.T) {
	r, h := testRunner(t)
	startAll(r, []streams.Run{{Stream: streams.Stream{Name: "keys", Mode: streams.ModeLive,
		Open: func() (streams.Lines, error) { return nil, errors.New("its executable isn't the one you trusted") }}}})
	waitUntil(t, "its error", func() bool { return failing(h, "keys") != "" })
	r.Stop()
	if got, st := failing(h, "keys"), h.state("keys"); got != "its executable isn't the one you trusted" || st.StartedAt != nil {
		t.Fatalf("it fails of %q, %+v", got, st)
	}
}

func TestAnEventAndTheCursorPrintedWithItAreReadAsOne(t *testing.T) {
	r, h := testRunner(t)
	startAll(r, []streams.Run{{Stream: streams.Stream{Name: "mail", Mode: streams.ModeLive,
		Open: streams.Reading(printing(`{"id":"s1","type":"email.received"}`, `{"cursor":"c1"}`, `{"id":"s2","type":"email.received"}`, `{"id":"s3","type":"email.received"}`))}}})
	waitUntil(t, "its events", func() bool { return len(h.Events()) == 3 })
	r.Stop()
	var got []string
	for _, read := range h.reads {
		if len(read.Events) == 1 {
			got = append(got, fmt.Sprint(read.Events[0].ID, " ", read.Cursor != nil))
		}
	}
	if !slices.Equal(got, []string{"s1 true", "s2 false", "s3 false"}) || h.streamLog("mail").Cursor() != "c1" {
		t.Fatalf("read %q, to %q", got, h.streamLog("mail").Cursor())
	}
}
