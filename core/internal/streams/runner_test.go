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
	"testing"
	"time"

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

func (h *heard) change(name string, r streams.Read) {
	h.held.Lock()
	defer h.held.Unlock()
	h.mu.Lock()
	defer h.mu.Unlock()
	h.reads = append(h.reads, r)
	st := h.states[name]
	fresh, _ := r.To(&st, h.log(name), streams.NoOne)
	h.states[name] = st
	for _, ev := range fresh {
		h.events = append(h.events, name+"/"+ev.ID)
	}
	if !r.Failed.IsZero() {
		h.logged = append(h.logged, r.Failed.String())
	}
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
	r := &streams.Runner{Under: t.Context(), Ended: func(string) {}, StreamLog: h.streamLog, Change: h.change, UntilAwake: func(context.Context) bool { return true }, MinBackoff: time.Millisecond,
		Log: func(format string, args ...any) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.logged = append(h.logged, fmt.Sprintf(format, args...))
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
	checked, awake := make(chan struct{}), make(chan struct{})
	r.UntilAwake = func(context.Context) bool {
		close(checked)
		<-awake
		return true
	}
	read := make(chan struct{}, 1)
	startAll(r, []streams.Run{{Stream: streams.Stream{Name: "cal", Mode: streams.ModeLive,
		Open: func() (streams.Lines, error) {
			select {
			case read <- struct{}{}:
			default:
			}
			return nil, errors.New("not opened")
		}}}})
	<-checked
	select {
	case <-read:
		t.Fatal("started in a maintenance wake")
	default:
	}
	r.UntilAwake = func(context.Context) bool { return true }
	close(awake)
	<-read
}

func TestAPollReadsWhatsNewSinceItsCursorOrSaysWhatFailed(t *testing.T) {
	poll := func(lines streams.Lines) streams.Read {
		cal := streams.Stream{Name: "cal", Mode: streams.ModePoll, Timeout: 20 * time.Millisecond, Open: streams.Reading(lines)}
		return cal.Poll(t.Context(), "after-e0", func(string, ...any) {})
	}
	is := poll(func(_ context.Context, cursor string, w io.Writer) error {
		_, err := fmt.Fprintf(w, `{"id":"since %s","type":"meeting.started","data":{"title":"Standup"}}`+"\n\n"+`{"id":"e2","type":"meeting.started"}`+"\n"+`{"cursor":"after-e2"}`+"\n", cursor)
		return err
	})
	if len(is.Events) != 2 || is.Events[0].ID != "since after-e0" || is.Events[1].Stream != "cal" || *is.Cursor != "after-e2" || !is.Worked {
		t.Fatalf("read %+v", is)
	}
	for want, lines := range map[string]streams.Lines{
		"exit status 3": func(context.Context, string, io.Writer) error { return errors.New("exit status 3") },
		"took longer":   func(ctx context.Context, _ string, _ io.Writer) error { <-ctx.Done(); return ctx.Err() },
		"line 1": func(_ context.Context, _ string, w io.Writer) error {
			_, err := io.WriteString(w, "hello\n")
			return err
		},
	} {
		if is := poll(lines); !strings.Contains(is.Failed.String(), want) || is.Cursor != nil || is.Worked {
			t.Errorf("%s: read %+v", want, is)
		}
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
