package streams_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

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

func live(t *testing.T, is streams.Stream, stopped bool, prints string) (reads, logged []string) {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	err := is.Live(ctx, func(_ context.Context, _ string, w io.Writer) error {
		_, err := io.WriteString(w, prints)
		if stopped {
			stop()
		}
		return err
	}, "", func(r streams.Read) {
		var says []string
		for _, ev := range r.Events {
			says = append(says, ev.Stream+"/"+ev.ID)
		}
		if r.Cursor != nil {
			says = append(says, "up to "+*r.Cursor)
		}
		if !r.Failed.IsZero() {
			says = append(says, strings.SplitN(r.Failed.String(), ":", 2)[0])
		}
		reads = append(reads, strings.Join(says, " "))
	}, func(format string, args ...any) { logged = append(logged, fmt.Sprintf(format, args...)) })
	if err != nil {
		t.Fatal(err)
	}
	return reads, logged
}

func TestWhatALiveStreamPrintsIsReadTogetherUpToItsCursor(t *testing.T) {
	s1, s2, s3 := `{"id":"s1","type":"email.received"}`, `{"id":"s2","type":"email.received"}`, `{"id":"s3","type":"email.received"}`
	for what, c := range map[string]struct {
		prints  string
		stopped bool
		want    []string
	}{
		"together":                 {s1 + "\n" + `{"cursor":"c1"}` + "\n" + s2 + "\n" + s3 + "\n", false, []string{"mail/s1 up to c1", "mail/s2 mail/s3"}},
		"with what isn't an event": {s1 + "\njunk\n" + s2 + "\n", false, []string{"mail/s1", "skipped a line it printed", "mail/s2"}},
		"without its last newline": {s1 + "\n" + s2, false, []string{"mail/s1", "mail/s2"}},
		"stopped mid-line":         {s1 + "\n" + `{"id":"s2","ty`, true, []string{"mail/s1"}},
	} {
		if got, _ := live(t, streams.Stream{Name: "mail"}, c.stopped, c.prints); !slices.Equal(got, c.want) {
			t.Errorf("%s: read %q, want %q", what, got, c.want)
		}
	}
}

func TestUndeclaredEventsAreDropped(t *testing.T) {
	got, logged := live(t, streams.Stream{Name: "keys", Events: streams.Events{{Type: "key.end", Label: "End"}}}, false,
		`{"id":"1","type":"key.end"}`+"\n"+`{"id":"2","type":"key.pgup"}`+"\n"+`{"id":"3","type":"key.pgup"}`+"\n")
	if !slices.Equal(got, []string{"keys/1"}) || len(logged) != 1 || !strings.Contains(logged[0], "dropped its key.pgup events") {
		t.Fatalf("read %q, logged %q", got, logged)
	}
}
