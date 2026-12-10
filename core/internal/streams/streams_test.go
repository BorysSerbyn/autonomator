//go:build unix

package streams

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

func script(t *testing.T, desc, body string) Stream {
	t.Helper()
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "watch"), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(src, DescriptionFile)
	if err := os.WriteFile(path, []byte(desc), 0o600); err != nil {
		t.Fatal(err)
	}
	w, err := In(filepath.Join(t.TempDir(), "streams")).Add("cal", path, false)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func invocation(t *testing.T, w Stream) programs.Invocation {
	return programs.Invocation{Executable: w.Program.Executable, Dir: t.TempDir(), Env: programs.Environment(t.TempDir(), nil)}
}

func TestParse(t *testing.T) {
	for _, bad := range []string{
		"executable: ./w\n",
		"executable: ./w\nmode: often\n",
		"executable: ./w\nmode: poll\ninterval: 1s\n",
		"executable: ./w\nmode: live\ninterval: 1m\n",
		"executable: ./w\nmode: poll\nwrites: true\n",
		"mode: poll\n",
		"executable: ./w\nmode: poll\nname: other\n",
		"executable: ./w\nmode: poll\nsecrets: [{name: A}]\n",
		"executable: ./w\nmode: poll\npermissions: [keys]\n",
	} {
		if _, err := Parse("cal", bad); err == nil {
			t.Errorf("parsed %q", bad)
		}
	}
	w, err := Parse("cal", "executable: ./w\nmode: poll\ninterval: 10s\nsecrets: [{name: cal-token}]\n")
	if err != nil || w.Interval != 10*time.Second || w.Timeout != DefaultTimeout || w.Program.Secrets[0].Env != "CAL_TOKEN" || w.Program.Writes {
		t.Fatalf("%+v %v", w, err)
	}
	w, err = Parse("keys", "executable: ./w\nmode: live\npermissions: [input-monitoring]\n")
	if err != nil || len(w.Program.Permissions) != 1 || w.Program.Permissions[0] != "input-monitoring" {
		t.Fatalf("its permissions: %+v %v", w.Program.Permissions, err)
	}
	if w, err = Parse("keys", "executable: ./w\nmode: stream\n"); err != nil || w.Mode != ModeLive {
		t.Fatalf("stream, live's former name: %+v %v", w, err)
	}
}

func TestParseEvents(t *testing.T) {
	for _, bad := range []string{
		"events: {}\n",
		"events: [key.end]\n",
		"events: {key.end: }\n",
		"events: {\"key end\": End}\n",
		"events: {key.end: {label: End}}\n",
		"events:\n  key.end: End\n  key.end: Again\n",
		"events: {key.end: \"" + strings.Repeat("x", MaxLabel+1) + "\"}\n",
	} {
		if _, err := Parse("keys", "executable: ./w\nmode: live\n"+bad); err == nil {
			t.Errorf("parsed %q", bad)
		}
	}
	w, err := Parse("keys", "executable: ./w\nmode: live\nevents:\n  key.home: Home key pressed\n  key.end: End key pressed\n")
	if err != nil || !w.Declared() || strings.Join(w.Types(), ",") != "key.home,key.end" {
		t.Fatalf("%+v %v", w.Events, err)
	}
	if l, ok := w.Label("key.end"); !ok || l != "End key pressed" || w.Declares("key.pgup") || !w.Declares("key.home") {
		t.Fatalf("label %q %v", l, ok)
	}
	old, err := Parse("keys", "executable: ./w\nmode: live\n")
	if err != nil || old.Declared() || !old.Declares("anything") {
		t.Fatalf("a stream declaring nothing: %+v %v", old.Events, err)
	}
}

func TestUndeclaredEventsAreDropped(t *testing.T) {
	w := script(t, "executable: ./watch\nmode: poll\nevents: {key.end: End key pressed}\n", `
echo '{"id":"1","type":"key.end"}'
echo '{"id":"2","type":"key.pgup"}'
echo '{"id":"3","type":"key.pgup"}'
echo '{"cursor":"c"}'
`)
	var log strings.Builder
	inv := invocation(t, w)
	inv.Log = &log
	evs, cursor, err := Poll(context.Background(), w, inv, "")
	if err != nil || len(evs) != 1 || evs[0].ID != "1" || cursor != "c" {
		t.Fatalf("%+v %q %v", evs, cursor, err)
	}
	if strings.Count(log.String(), "dropped its key.pgup events") != 1 {
		t.Fatalf("its log: %q", log.String())
	}

	s := script(t, "executable: ./watch\nmode: live\nevents: {key.end: End key pressed}\n",
		"echo '{\"id\":\"1\",\"type\":\"key.pgup\"}'\necho '{\"id\":\"2\",\"type\":\"key.end\"}'\n")
	var got []string
	log.Reset()
	inv = invocation(t, s)
	inv.Log = &log
	_ = Live(context.Background(), s, inv, "", func(e occurrence.Observed) { got = append(got, e.ID) }, func(string) {})
	if strings.Join(got, ",") != "2" || !strings.Contains(log.String(), "dropped its key.pgup events") {
		t.Fatalf("a stream's: %v %q", got, log.String())
	}
}

func TestParseLine(t *testing.T) {
	now := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	ev, c, err := ParseLine([]byte(`{"id":"1","type":"meeting.started","at":"2026-11-20T09:30:00+01:00","data":{"link":"x"}}`), now)
	if err != nil || c != nil || ev.ID != "1" || ev.At.UTC().Hour() != 8 || ev.Data["link"] != "x" {
		t.Fatalf("%+v %v %v", ev, c, err)
	}
	if ev, _, _ := ParseLine([]byte(`{"id":"2","type":"x"}`), now); !ev.At.Equal(now) {
		t.Fatalf("an event without at isn't now: %v", ev.At)
	}
	if _, c, err := ParseLine([]byte(`{"cursor":"abc"}`), now); err != nil || *c != "abc" {
		t.Fatalf("cursor: %v %v", c, err)
	}
	if ev, c, err := ParseLine([]byte("   "), now); ev != nil || c != nil || err != nil {
		t.Fatal("a blank line is something")
	}
	for _, bad := range []string{`{"type":"x"}`, `{"id":"1"}`, `{"id":"1","type":"has space"}`, `{"id":"1","type":"x","at":"today"}`,
		`{"id":"1","type":"x","extra":1}`, `{"cursor":"c","id":"1"}`, `not json`, "{\"id\":\"a\\nb\",\"type\":\"x\"}"} {
		if _, _, err := ParseLine([]byte(bad), now); err == nil {
			t.Errorf("read %s", bad)
		}
	}
}

func TestPoll(t *testing.T) {
	w := script(t, "executable: ./watch\nmode: poll\n", `
echo "cursor was [$PA_CURSOR] for $PA_STREAM ($PA_WATCHER)" >&2
if [ "$PA_CURSOR" = "bad" ]; then echo '{"id":"x","type":"t"}'; exit 3; fi
echo '{"id":"e1","type":"meeting.started","data":{"title":"Standup"}}'
echo
echo '{"id":"e2","type":"meeting.started"}'
echo '{"cursor":"after-e2"}'
`)
	var log strings.Builder
	inv := invocation(t, w)
	inv.Log = &log
	evs, cursor, err := Poll(context.Background(), w, inv, "start")
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 2 || evs[0].ID != "e1" || evs[0].Stream != "cal" || evs[0].Data["title"] != "Standup" || cursor != "after-e2" {
		t.Fatalf("%+v %q", evs, cursor)
	}
	if !strings.Contains(log.String(), "cursor was [start] for cal (cal)") {
		t.Fatalf("its stderr: %q", log.String())
	}
	evs, cursor, err = Poll(context.Background(), w, invocation(t, w), "bad")
	if err == nil || len(evs) != 0 || cursor != "bad" {
		t.Fatalf("a failed poll: %v %+v %q", err, evs, cursor)
	}

	slow := script(t, "executable: ./watch\nmode: poll\ntimeout: 200ms\n", "sleep 5\n")
	if _, _, err := Poll(context.Background(), slow, invocation(t, slow), ""); err == nil || !strings.Contains(err.Error(), "took longer") {
		t.Fatalf("a slow poll: %v", err)
	}
	junk := script(t, "executable: ./watch\nmode: poll\n", "echo hello\n")
	if _, _, err := Poll(context.Background(), junk, invocation(t, junk), ""); err == nil || !strings.Contains(err.Error(), "line 1") {
		t.Fatalf("a poll printing junk: %v", err)
	}
}

func TestStream(t *testing.T) {
	w := script(t, "executable: ./watch\nmode: live\n", `
echo '{"id":"s1","type":"email.received"}'
echo 'junk'
echo '{"cursor":"c1"}'
printf '{"id":"s2","type":"email.received"}'
`)
	var mu sync.Mutex
	var got []string
	var cursor string
	var log strings.Builder
	inv := invocation(t, w)
	inv.Log = &log
	err := Live(context.Background(), w, inv, "", func(e occurrence.Observed) {
		mu.Lock()
		got = append(got, e.ID+"@"+e.Stream)
		mu.Unlock()
	}, func(c string) { cursor = c })
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, " ") != "s1@cal s2@cal" || cursor != "c1" || !strings.Contains(log.String(), "skipped a line") {
		t.Fatalf("%v %q %q", got, cursor, log.String())
	}

	long := script(t, "executable: ./watch\nmode: live\n", "echo '{\"id\":\"a\",\"type\":\"t\"}'\nexec sleep 30\n")
	ctx, cancel := context.WithCancel(context.Background())
	first := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- Live(ctx, long, invocation(t, long), "", func(occurrence.Observed) { close(first) }, func(string) {})
	}()
	select {
	case <-first:
	case <-time.After(5 * time.Second):
		t.Fatal("no event from a running stream")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("a stream stopped by ctx: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a stream didn't stop with ctx")
	}
}

func TestStateAcrossRestarts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stream-state.json")
	now := time.Now()
	st, err := LoadState(path)
	if err != nil {
		t.Fatal(err)
	}
	ws := st.Of("cal")
	ws.Cursor = "c9"
	if fresh := ws.New([]occurrence.Observed{{ID: "1"}, {ID: "2"}, {ID: "1"}}, now); len(fresh) != 2 {
		t.Fatalf("fresh %+v", fresh)
	}
	if err := st.Save(path); err != nil {
		t.Fatal(err)
	}
	again, err := LoadState(path)
	if err != nil {
		t.Fatal(err)
	}
	ws = again.Of("cal")
	if ws.Cursor != "c9" {
		t.Fatalf("cursor %q", ws.Cursor)
	}
	if fresh := ws.New([]occurrence.Observed{{ID: "2"}, {ID: "3"}}, now); len(fresh) != 1 || fresh[0].ID != "3" {
		t.Fatalf("after a restart: %+v", fresh)
	}
	if fresh := ws.New(nil, now.Add(SeenFor+time.Hour)); len(fresh) != 0 || len(ws.Seen) != 0 {
		t.Fatalf("old seen IDs kept: %v", ws.Seen)
	}
}

func TestStateReadableByVersionsBeforeStreams(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stream-state.json")
	st, err := LoadState(path)
	if err != nil {
		t.Fatal(err)
	}
	st.Of("cal").Cursor = "c9"
	if err := st.Save(path); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var before struct {
		Version  int `json:"version"`
		Watchers map[string]struct {
			Cursor string `json:"cursor"`
		} `json:"watchers"`
	}
	if err := json.Unmarshal(b, &before); err != nil || before.Version != 1 || before.Watchers["cal"].Cursor != "c9" {
		t.Fatalf("a version from before streams reads %+v (%v) from %s", before, err, b)
	}
	both := `{"version": 1, "streams": {"cal": {"cursor": "c9"}}, "watchers": {"cal": {"cursor": "c12"}}}`
	if err := os.WriteFile(path, []byte(both), 0o600); err != nil {
		t.Fatal(err)
	}
	if again, err := LoadState(path); err != nil || again.Of("cal").Cursor != "c9" {
		t.Fatalf("streams not preferred: %+v %v", again, err)
	}
}
