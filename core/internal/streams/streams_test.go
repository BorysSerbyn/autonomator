//go:build unix

package streams_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/store"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func TestParse(t *testing.T) {
	for _, bad := range []string{
		"executable: ./w\n",
		"executable: ./w\nmode: poll\ninterval: 1s\n",
		"executable: ./w\nmode: poll\nwrites: true\n",
		"executable: ./w\nmode: poll\npermissions: [keys]\n",
	} {
		if _, err := store.ParseStream("cal", "stream.yaml", bad); err == nil {
			t.Errorf("parsed %q", bad)
		}
	}
	w, err := store.ParseStream("cal", "stream.yaml", "executable: ./w\nmode: poll\ninterval: 10s\nsecrets: [{name: cal-token}]\n")
	if err != nil || w.Interval != 10*time.Second || w.Timeout != streams.DefaultTimeout || w.Secrets[0].Env != "CAL_TOKEN" || w.Writes {
		t.Fatalf("%+v %v", w, err)
	}
	w, err = store.ParseStream("keys", "stream.yaml", "executable: ./w\nmode: live\npermissions: [input-monitoring]\n")
	if err != nil || len(w.Dependencies) != 1 || w.Dependencies[0].Permission != "input-monitoring" {
		t.Fatalf("its permissions: %+v %v", w.Dependencies, err)
	}
}

func TestParseEvents(t *testing.T) {
	for _, bad := range []string{
		"events: {}\n",
		"events: {\"key end\": End}\n",
		"events: {key.end: \"" + strings.Repeat("x", streams.MaxLabel+1) + "\"}\n",
	} {
		if _, err := store.ParseStream("keys", "stream.yaml", "executable: ./w\nmode: live\n"+bad); err == nil {
			t.Errorf("parsed %q", bad)
		}
	}
	w, err := store.ParseStream("keys", "stream.yaml", "executable: ./w\nmode: live\nevents:\n  key.home: Home key pressed\n  key.end: End key pressed\n")
	if err != nil || len(w.Events) == 0 || strings.Join(w.Stream(nil).Types(), ",") != "key.home,key.end" {
		t.Fatalf("%+v %v", w.Events, err)
	}
	if l, ok := w.Stream(nil).Label("key.end"); !ok || l != "End key pressed" || w.Stream(nil).Prints("key.pgup") || !w.Stream(nil).Prints("key.home") {
		t.Fatalf("label %q %v", l, ok)
	}
	old, err := store.ParseStream("keys", "stream.yaml", "executable: ./w\nmode: live\n")
	if err != nil || len(old.Events) > 0 || !old.Stream(nil).Prints("anything") {
		t.Fatalf("a stream declaring nothing: %+v %v", old.Events, err)
	}
}

func TestParseLine(t *testing.T) {
	now := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	ev, c, err := streams.ParseLine([]byte(`{"id":"1","type":"meeting.started","at":"2026-11-20T09:30:00+01:00","data":{"link":"x"}}`), now)
	if err != nil || c != nil || ev.ID != "1" || ev.At.UTC().Hour() != 8 || ev.Data["link"] != "x" {
		t.Fatalf("%+v %v %v", ev, c, err)
	}
	if ev, _, _ := streams.ParseLine([]byte(`{"id":"2","type":"x"}`), now); !ev.At.Equal(now) {
		t.Fatalf("an event without at isn't now: %v", ev.At)
	}
	if _, c, err := streams.ParseLine([]byte(`{"cursor":"abc"}`), now); err != nil || *c != "abc" {
		t.Fatalf("cursor: %v %v", c, err)
	}
	if ev, c, err := streams.ParseLine([]byte("   "), now); ev != nil || c != nil || err != nil {
		t.Fatal("a blank line is something")
	}
	for _, bad := range []string{`{"type":"x"}`, `{"id":"1"}`, `{"id":"1","type":"has space"}`, `{"id":"1","type":"x","at":"today"}`,
		`{"id":"1","type":"x","extra":1}`, `{"cursor":"c","id":"1"}`, `not json`, "{\"id\":\"a\\nb\",\"type\":\"x\"}"} {
		if _, _, err := streams.ParseLine([]byte(bad), now); err == nil {
			t.Errorf("read %s", bad)
		}
	}
}

func TestStateAcrossRestarts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stream-state.json")
	now := time.Now()
	st, err := streams.LoadState(path)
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
	again, err := streams.LoadState(path)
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
	if fresh := ws.New(nil, now.Add(streams.SeenFor+time.Hour)); len(fresh) != 0 || len(ws.Seen) != 0 {
		t.Fatalf("old seen IDs kept: %v", ws.Seen)
	}
}
