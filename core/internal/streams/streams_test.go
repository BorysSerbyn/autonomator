//go:build unix

package streams_test

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func TestParse(t *testing.T) {
	for _, bad := range []string{
		"executable: ./w\n",
		"executable: ./w\nmode: poll\ninterval: 1s\n",
		"executable: ./w\nmode: poll\nwrites: true\n",
		"executable: ./w\nmode: poll\npermissions: [keys]\n",
	} {
		if _, err := streams.Parse("cal", "stream.yaml", bad); err == nil {
			t.Errorf("parsed %q", bad)
		}
	}
	w, err := streams.Parse("cal", "stream.yaml", "executable: ./w\nmode: poll\ninterval: 10s\nsecrets: [{name: cal-token}]\n")
	if err != nil || w.Interval != 10*time.Second || w.Timeout != streams.DefaultTimeout || w.Secrets[0].Env != "CAL_TOKEN" || w.Writes {
		t.Fatalf("%+v %v", w, err)
	}
	w, err = streams.Parse("keys", "stream.yaml", "executable: ./w\nmode: live\npermissions: [input-monitoring]\n")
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
		if _, err := streams.Parse("keys", "stream.yaml", "executable: ./w\nmode: live\n"+bad); err == nil {
			t.Errorf("parsed %q", bad)
		}
	}
	w, err := streams.Parse("keys", "stream.yaml", "executable: ./w\nmode: live\nevents:\n  key.home: Home key pressed\n  key.end: End key pressed\n")
	if err != nil || len(w.Events) == 0 || strings.Join(w.Events.Types(), ",") != "key.home,key.end" {
		t.Fatalf("%+v %v", w.Events, err)
	}
	if l, ok := w.Events.Label("key.end"); !ok || l != "End key pressed" || w.Events.Prints("key.pgup") || !w.Events.Prints("key.home") {
		t.Fatalf("label %q %v", l, ok)
	}
	old, err := streams.Parse("keys", "stream.yaml", "executable: ./w\nmode: live\n")
	if err != nil || len(old.Events) > 0 || !old.Events.Prints("anything") {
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

func TestEachEventIsNewOnceForAWeekAcrossARestart(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	log := reopened(t, dir)
	if fresh, err := log.New([]occurrence.Observed{{ID: "1"}, {ID: "2"}, {ID: "1"}}, "", now); err != nil || len(fresh) != 2 || !fresh[1].Heard.Equal(now) {
		t.Fatalf("fresh %+v %v", fresh, err)
	}
	log = reopened(t, dir)
	if fresh, _ := log.New([]occurrence.Observed{{ID: "2"}, {ID: "3"}}, "", now); len(fresh) != 1 || fresh[0].ID != "3" {
		t.Fatalf("after a restart: %+v", fresh)
	}
	later := now.Add(streams.SeenFor + time.Hour)
	stale, err := log.Stale(later, 0)
	if err != nil || len(stale) != 1 {
		t.Fatalf("a week on, all but the newest are stale: %v %v", stale, err)
	}
	if fresh, _ := log.New([]occurrence.Observed{{ID: "1"}}, "", later); len(fresh) != 1 {
		t.Fatalf("an ID seen over a week ago is new again: %+v", fresh)
	}
	if err := log.Drop(stale...); err != nil {
		t.Fatal(err)
	}
	if files, _ := os.ReadDir(dir); len(files) != 2 {
		t.Fatalf("what's dropped leaves the archive: %v", files)
	}
}

func TestWhatCameTogetherIsOneEntryThatsNeverWrittenAgain(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	evs := make([]occurrence.Observed, 3000)
	for i := range evs {
		evs[i] = occurrence.Observed{ID: strconv.Itoa(i), Type: "x", At: now, Data: map[string]any{"link": "secret"}}
	}
	if fresh, err := reopened(t, dir).New(evs, "c", now); err != nil || len(fresh) != 3000 || fresh[0].Data["link"] != "secret" {
		t.Fatalf("%d are new: %v", len(fresh), err)
	}
	is := onDisk(t, dir)
	if len(is) != 1 || strings.Contains(is[0], "secret") {
		t.Fatalf("its log holds %d files", len(is))
	}
	log := reopened(t, dir)
	if fresh, err := log.New(evs, "further", now.Add(time.Minute)); err != nil || len(fresh) != 0 || !slices.Equal(onDisk(t, dir), is) {
		t.Fatalf("read again, %d are new and the log is written again: %v", len(fresh), err)
	}
	evs[0].ID, evs[0].To = "one more", "greets"
	if fresh, err := log.New(evs, "further", now.Add(2*time.Minute)); err != nil || len(fresh) != 1 || log.Cursor() != "further" {
		t.Fatalf("%d are new: %v", len(fresh), err)
	}
	came := func(since time.Time, hook string) bool {
		return reopened(t, dir).Came(since, func(ev occurrence.Observed) bool { return ev.Reaches(hook) && ev.Type == "x" })
	}
	if !came(now, "anyone") || came(now.Add(time.Second), "greets") {
		t.Fatal("what came since isn't what its log says")
	}
}

func TestTheNewestEventsAreKeptUpToAsManyAsItRemembers(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	log := reopened(t, dir)
	for i, many := range []int{10, streams.MaxSeen - 1, 1} {
		evs := make([]occurrence.Observed, many)
		for j := range evs {
			evs[j].ID = strconv.Itoa(i) + "-" + strconv.Itoa(j)
		}
		if _, err := log.New(evs, "", now.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if stale, err := log.Stale(now.Add(time.Minute), 0); err != nil || len(stale) != 1 || stale[0] != archive.Stamp(now.Truncate(time.Second)) {
		t.Fatalf("stale: %v %v", stale, err)
	}
}

func TestAStreamIsReadFromWhereItWasHoweverLongItsBeenQuiet(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	reads := func(cursor string, lastEventAt *time.Time, files int) {
		t.Helper()
		log := reopened(t, dir)
		if last := log.LastEventAt(); log.Cursor() != cursor || (last == nil) != (lastEventAt == nil) || last != nil && !last.Equal(*lastEventAt) || len(onDisk(t, dir)) != files {
			t.Fatalf("reads from %q, last event %v, %d files; want %q, %v, %d", log.Cursor(), last, len(onDisk(t, dir)), cursor, lastEventAt, files)
		}
	}
	var state streams.StreamState
	read := func(at time.Time, cursor string, ids ...string) {
		t.Helper()
		log := reopened(t, dir)
		r := streams.Read{At: at, Polled: true, Worked: true, Cursor: &cursor}
		for _, id := range ids {
			r.Events = append(r.Events, occurrence.Observed{ID: id})
		}
		if _, err := r.To(&state, log); err != nil || state.ReadsFrom(log) != cursor {
			t.Fatalf("it's read from %q on: %v", state.ReadsFrom(log), err)
		}
	}
	read(now, "")
	reads("", nil, 0)
	read(now, "from now")
	reads("from now", nil, 1)
	read(now.Add(time.Hour), "a bit later")
	reads("from now", nil, 1)
	event := now.Add(2 * time.Hour)
	read(event, "after 2", "1", "2")
	reads("after 2", &event, 2)
	read(event.Add(23*time.Hour), "nothing new since")
	reads("after 2", &event, 2)
	read(event.Add(25*time.Hour), "nor since then")
	reads("nor since then", &event, 3)
}

func TestWhatAStreamIsFailingOfStaysUntilItWorks(t *testing.T) {
	dir, now := t.TempDir(), time.Now().UTC()
	var state streams.StreamState
	read := func(r streams.Read) {
		t.Helper()
		if _, err := r.To(&state, reopened(t, dir)); err != nil {
			t.Fatal(err)
		}
	}
	fails := func(why string, since time.Time) {
		t.Helper()
		if f := state.Failing; f == nil || f.Error != why || !f.Since.Equal(since) {
			t.Fatalf("failing of %+v, want %q since %v", f, why, since)
		}
	}
	read(streams.Read{At: now, Started: true})
	if state.IsRead {
		t.Fatal("that it was started says how it goes")
	}
	read(streams.Read{At: now, Failed: said.T("no network")})
	read(streams.Read{At: now.Add(time.Minute), Failed: said.T("no sign-in")})
	read(streams.Read{At: now.Add(time.Minute)})
	if fails("no sign-in", now); !state.IsRead || len(onDisk(t, dir)) != 0 {
		t.Fatalf("a failure is in its log: %v", onDisk(t, dir))
	}
	read(streams.Read{At: now.Add(3 * time.Minute), Polled: true, Worked: true})
	if state.Failing != nil {
		t.Fatalf("a poll that worked leaves it failing of %+v", state.Failing)
	}
	read(streams.Read{At: now.Add(4 * time.Minute), Failed: said.T("it stopped")})
	fails("it stopped", now.Add(4*time.Minute))
	read(streams.Read{At: now.Add(-time.Hour), Events: []occurrence.Observed{{ID: "1"}}})
	if state.Failing != nil {
		t.Fatalf("an event, even one after the clock was set back, leaves it failing of %+v", state.Failing)
	}
}

func reopened(t *testing.T, dir string) streams.Log {
	t.Helper()
	log, err := streams.OpenLog(dir)
	if err != nil {
		t.Fatal(err)
	}
	return log
}

func onDisk(t *testing.T, dir string) (each []string) {
	t.Helper()
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		raw, err := os.ReadFile(filepath.Join(dir, f.Name()))
		if err != nil {
			t.Fatal(err)
		}
		each = append(each, string(raw))
	}
	return each
}
