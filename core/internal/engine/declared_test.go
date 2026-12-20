//go:build unix

package engine

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/store"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

const navKeys = "executable: ./watch\nmode: live\nevents:\n  key.home: Home key pressed\n  key.end: End key pressed\n"

func TestARoutinePicksFromItsStreamsEvents(t *testing.T) {
	a := testApp(t)
	w := addStream(t, a, "nav-keys", navKeys, "sleep 60\n")
	addOnEvents(t, a, "on-end", "routine.yaml", "executable: ./act\nwrites: false\non: {stream: nav-keys, type: key.end}\n", "true\n")
	addOnEvents(t, a, "on-any", "routine.yaml", "executable: ./act\nwrites: false\non: {stream: nav-keys}\n", "true\n")

	err := a.CheckOn(automations.On{Stream: "nav-keys", Type: "key.pgup"})
	if err == nil || !strings.Contains(err.Error(), "key.home (Home key pressed), key.end (End key pressed)") {
		t.Fatalf("an undeclared type: %v", err)
	}
	if a.CheckOn(automations.On{Stream: "nav-keys", Type: "key.end"}) != nil || a.CheckOn(automations.On{Stream: "nowhere", Type: "x"}) != nil {
		t.Fatal("a declared type, or a missing stream, refused")
	}
	a.LoadInstallations()
	evs := ok(a.StreamView(w.Name()))(t).Events
	if len(evs) != 2 || evs[0].Type != "key.home" || !slices.Equal(evs[0].Hooks, []string{"on-any"}) ||
		evs[1].Label != "End key pressed" || !slices.Equal(evs[1].Hooks, []string{"on-any", "on-end"}) {
		t.Fatalf("%+v", evs)
	}

	x, _ := a.InstalledAutomation("on-end")
	if _, err := a.RunNow(x, &occurrence.Observed{ID: "1", Type: "key.pgup", At: time.Now()}, time.Now()); err == nil ||
		!strings.Contains(err.Error(), "doesn't print key.pgup events") {
		t.Fatalf("fired an undeclared type: %v", err)
	}

	src := t.TempDir()
	writeExe(t, src, "watch", "sleep 60\n")
	desc := filepath.Join(src, streams.File)
	if err := os.WriteFile(desc, []byte("executable: ./watch\nmode: live\nevents:\n  key.home: Home pressed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.StreamsIn(a.Layout.Streams()).Add("nav-keys", desc, true); err != nil {
		t.Fatal(err)
	}
	a.LoadInstallations()
	rd := a.Assess(x)
	if !slices.ContainsFunc(rd.Problems(), func(p problem.Problem) bool {
		return strings.Contains(p.What.String(), "it listens for key.end, which its stream nav-keys")
	}) {
		t.Fatalf("problems %+v", rd.Problems())
	}
	review := ok(a.StreamView("nav-keys"))(t)
	if review.Trusted || !slices.Contains(review.Changes, "no longer declares key.end events (End key pressed)") ||
		!slices.Contains(review.Changes, `calls key.home "Home pressed", not "Home key pressed"`) {
		t.Fatalf("changes %v", review.Changes)
	}
}
