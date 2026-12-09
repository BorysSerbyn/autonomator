//go:build unix

package engine

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

const navKeys = "executable: ./watch\nmode: live\nevents:\n  key.home: Home key pressed\n  key.end: End key pressed\n"

func TestAHookPicksFromItsStreamsEvents(t *testing.T) {
	a := testApp(t)
	w := addStream(t, a, "nav-keys", navKeys, "sleep 60\n")
	addHook(t, a, "on-end", hooks.DescriptionFile, "executable: ./act\nwrites: false\non: {stream: nav-keys, type: key.end}\n", "true\n")
	addHook(t, a, "on-any", hooks.DescriptionFile, "executable: ./act\nwrites: false\non: {stream: nav-keys}\n", "true\n")

	on := a.LabeledOn(hooks.On{Stream: "nav-keys", Type: "key.end"})
	if on.Label != "End key pressed" || on.When() != "When End key pressed (from nav-keys)" {
		t.Fatalf("%+v %q", on, on.When())
	}
	if got := a.LabeledOn(hooks.On{Stream: "nav-keys"}).When(); got != "When any event (from nav-keys)" {
		t.Fatalf("every type: %q", got)
	}
	err := a.CheckOn(hooks.On{Stream: "nav-keys", Type: "key.pgup"})
	if err == nil || !strings.Contains(err.Error(), "key.home (Home key pressed), key.end (End key pressed)") {
		t.Fatalf("an undeclared type: %v", err)
	}
	if a.CheckOn(hooks.On{Stream: "nav-keys", Type: "key.end"}) != nil || a.CheckOn(hooks.On{Stream: "nowhere", Type: "x"}) != nil {
		t.Fatal("a declared type, or a missing stream, refused")
	}
	evs := StreamEvents(w, a.HooksOn()[w.Name])
	if len(evs) != 2 || evs[0].Type != "key.home" || !slices.Equal(evs[0].Hooks, []string{"on-any"}) ||
		evs[1].Label != "End key pressed" || !slices.Equal(evs[1].Hooks, []string{"on-any", "on-end"}) {
		t.Fatalf("%+v", evs)
	}
	if StreamHint(w) != "" {
		t.Fatal("a hint for a stream that declares its events")
	}

	x, _ := a.FindHook("on-end")
	if _, err := a.Fire(context.Background(), x, occurrence.Observed{ID: "1", Type: "key.pgup", At: time.Now()}, RunOptions{DryRun: true}); err == nil ||
		!strings.Contains(err.Error(), "doesn't print key.pgup events") {
		t.Fatalf("fired an undeclared type: %v", err)
	}

	src := t.TempDir()
	writeExe(t, src, "watch", "sleep 60\n")
	desc := filepath.Join(src, streams.DescriptionFile)
	if err := os.WriteFile(desc, []byte("executable: ./watch\nmode: live\nevents:\n  key.home: Home pressed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := streams.In(a.Layout.Streams()).Add("nav-keys", desc, true); err != nil {
		t.Fatal(err)
	}
	rd := a.Assess(x)
	if len(rd.Problems) == 0 || !strings.Contains(rd.Problems[0].Text, "it listens for key.end, which its stream nav-keys doesn't print") {
		t.Fatalf("problems %+v", rd.Problems)
	}
	review := a.HookStreamReview("nav-keys")
	if review.Trusted || !slices.Contains(review.Changes, "no longer declares key.end events (End key pressed)") ||
		!slices.Contains(review.Changes, `calls key.home "Home pressed", not "Home key pressed"`) {
		t.Fatalf("changes %v", review.Changes)
	}
}

func TestAStreamDeclaringNoEvents(t *testing.T) {
	a := testApp(t)
	w := addStream(t, a, "cal", "executable: ./watch\nmode: poll\ninterval: 5s\n", "true\n")
	addHook(t, a, "open-meet", hooks.DescriptionFile, recordingHook, "cat >> got.jsonl\n")
	if StreamHint(w) == "" || a.CheckOn(hooks.On{Stream: "cal", Type: "anything"}) != nil || len(StreamEvents(w, nil)) != 0 {
		t.Fatal("a stream declaring no events")
	}
	if on := a.LabeledOn(hooks.On{Stream: "cal", Type: "meeting.started"}); on.Label != "" || on.When() != "When a meeting.started event (from cal)" {
		t.Fatalf("%+v", on)
	}
	x, _ := a.FindHook("open-meet")
	if rd := a.Assess(x); len(rd.All()) != 0 {
		t.Fatalf("problems %+v", rd.All())
	}
	hear(listen(t, a), "cal", event("e1", "meeting.started", time.Now()))
	if got := gotEvents(a, "open-meet"); len(got) != 1 {
		t.Fatalf("got %v", got)
	}
}
