//go:build unix

package streams_test

import (
	"errors"
	"os"
	"path/filepath"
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

func heardBy(names ...string) streams.WhoTakes {
	return func(occurrence.Observed) ([]string, bool) { return names, true }
}

func waiting(t *testing.T, log streams.Log) []occurrence.Observed {
	t.Helper()
	evs, err := log.Waiting()
	if err != nil {
		t.Fatal(err)
	}
	return evs
}

func endAll(t *testing.T, log streams.Log, names ...string) {
	t.Helper()
	for _, ev := range waiting(t, log) {
		if err := log.HasLinesOf(ev.ID, names...); err != nil {
			t.Fatal(err)
		}
	}
}

func TestEachEventIsNewOnceForAWeekAcrossARestart(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	log, err := streams.OpenLog(dir)
	if err != nil {
		t.Fatal(err)
	}
	if fresh, err := log.New([]occurrence.Observed{{ID: "1"}, {ID: "2"}, {ID: "1"}}, "", now, heardBy("acts")); err != nil || len(fresh) != 2 || !fresh[1].Heard.Equal(now) {
		t.Fatalf("fresh %+v %v", fresh, err)
	}
	if log, err = streams.OpenLog(dir); err != nil {
		t.Fatal(err)
	}
	if fresh, _ := log.New([]occurrence.Observed{{ID: "2"}, {ID: "3"}}, "", now, heardBy("acts")); len(fresh) != 1 || fresh[0].ID != "3" {
		t.Fatalf("after a restart: %+v", fresh)
	}
	later := now.Add(streams.SeenFor + time.Hour)
	if stale, err := log.Stale(later); err != nil || len(stale) != 0 || len(waiting(t, log)) != 3 {
		t.Fatalf("what still waits is kept: %v stale, %v wait, %v", stale, waiting(t, log), err)
	}
	endAll(t, log, "acts")
	stale, err := log.Stale(later)
	if err != nil || len(stale) != 2 {
		t.Fatalf("a week on, all but the newest are stale: %v %v", stale, err)
	}
	if fresh, _ := log.New([]occurrence.Observed{{ID: "1"}}, "", later, heardBy("acts")); len(fresh) != 1 {
		t.Fatalf("an ID seen over a week ago is new again: %+v", fresh)
	}
	if err := log.Drop(stale...); err != nil {
		t.Fatal(err)
	}
	if files, _ := os.ReadDir(dir); len(files) != 2 {
		t.Fatalf("what's dropped leaves the archive: %v", files)
	}
}

func TestAnEventIsKeptUntilItsOverForAllWhoTookIt(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	reopened := func() streams.Log {
		t.Helper()
		log, err := streams.OpenLog(dir)
		if err != nil {
			t.Fatal(err)
		}
		return log
	}
	link := map[string]any{"link": "x"}
	if _, err := reopened().New([]occurrence.Observed{{ID: "1", Type: "started", Data: link}}, "", now, heardBy("notes", "greets")); err != nil {
		t.Fatal(err)
	}
	isFor := func(log streams.Log, event, name string) bool {
		is, _ := log.IsFor(event, name)
		return is
	}
	log := reopened()
	if err := errors.Join(log.HasLinesOf("1", "notes"), log.MoveTo("further", now), log.Failed("it broke", now)); err != nil {
		t.Fatal(err)
	}
	if left := waiting(t, reopened()); len(left) != 1 || left[0].Data["link"] != "x" || !isFor(log, "1", "greets") || isFor(log, "1", "notes") {
		t.Fatalf("while one still waits for it: %+v", left)
	}
	if err := log.HasLinesOf("1", "greets"); err != nil || len(waiting(t, reopened())) != 0 {
		t.Fatalf("once it's over for both: %+v %v", waiting(t, reopened()), err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatalf("its log holds %v %v", files, err)
	}
	if raw, err := os.ReadFile(filepath.Join(dir, files[0].Name())); err != nil || strings.Contains(string(raw), "greets") || strings.Contains(string(raw), "link") {
		t.Fatalf("what's settled is still in its log: %s %v", raw, err)
	}
	older := `{"event":"2","at":"` + now.Add(time.Minute).Format(time.RFC3339Nano) + `","handsOn":{"id":"2","type":"started","at":"2026-12-01T09:00:00Z","stream":"cal","data":{"link":"y"}}}`
	if err := os.WriteFile(filepath.Join(dir, archive.Stamp(now.Add(time.Minute))+".json"), []byte(older), 0o600); err != nil {
		t.Fatal(err)
	}
	if left := waiting(t, reopened()); len(left) != 1 || left[0].ID != "2" || left[0].Data["link"] != "y" || isFor(reopened(), "2", "greets") {
		t.Fatalf("logged by an older version, it waits for no one yet: %+v", left)
	}
	heldFor := func(event string, more bool, names ...string) {
		t.Helper()
		log := reopened()
		left := waiting(t, log)
		if len(left) != 1 || left[0].Data["link"] != "y" || log.MoreMayHear(event) != more {
			t.Fatalf("held: %+v, and more may hear it: %v", left, log.MoreMayHear(event))
		}
		for _, name := range names {
			if !isFor(log, event, name) {
				t.Fatalf("it doesn't wait for %s", name)
			}
		}
	}
	log = reopened()
	if err := errors.Join(log.HasLinesOf("2", "notes"), log.WaitsAlsoFor(waiting(t, log)[0], "sorts"), log.HasLinesOf("2", "sorts")); err != nil {
		t.Fatal(err)
	}
	heldFor("2", true, "sorts")
	if err := reopened().WaitsForThese("2", []string{"greets"}); err != nil {
		t.Fatal(err)
	}
	heldFor("2", false, "sorts", "greets")
	if err := reopened().HasLinesOf("2", "greets", "sorts"); err != nil || len(waiting(t, reopened())) != 0 {
		t.Fatalf("once each has its line: %+v %v", waiting(t, reopened()), err)
	}
}

func TestAStreamIsReadFromWhereItWasHoweverLongItsBeenQuiet(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	month := now.AddDate(0, 1, 0)
	reads := func(cursor string, lastEventAt *time.Time, files int) {
		t.Helper()
		log, err := streams.OpenLog(dir)
		if err != nil {
			t.Fatal(err)
		}
		stale, err := log.Stale(month)
		if err := errors.Join(err, log.Drop(stale...)); err != nil {
			t.Fatal(err)
		}
		kept, _ := os.ReadDir(dir)
		last := log.LastEventAt()
		if log.Cursor() != cursor || (last == nil) != (lastEventAt == nil) || last != nil && !last.Equal(*lastEventAt) || len(kept) != files {
			t.Fatalf("reads from %q, last event %v, %d files; want %q, %v, %d", log.Cursor(), last, len(kept), cursor, lastEventAt, files)
		}
	}
	read := func(at time.Time, cursor string, ids ...string) {
		t.Helper()
		log, err := streams.OpenLog(dir)
		if err != nil {
			t.Fatal(err)
		}
		r := streams.Read{At: at, Polled: true, Worked: true, Cursor: &cursor}
		for _, id := range ids {
			r.Events = append(r.Events, occurrence.Observed{ID: id})
		}
		if _, err := r.To(&streams.StreamState{}, log, heardBy("acts")); err != nil {
			t.Fatal(err)
		}
		endAll(t, log, "acts")
	}
	read(now, "")
	reads("", nil, 0)
	read(now, "from now")
	read(now, "a bit later")
	reads("a bit later", nil, 1)
	event := now.Add(time.Minute)
	read(event, "after 2", "1", "2")
	reads("after 2", &event, 1)
	read(event.Add(time.Hour), "nothing new since")
	reads("nothing new since", &event, 1)
}

func TestWhatAStreamIsFailingOfIsInItsLogUntilItWorks(t *testing.T) {
	dir, now := t.TempDir(), time.Now().UTC()
	var log streams.Log
	read := func(r streams.Read) {
		t.Helper()
		var err error
		if log, err = streams.OpenLog(dir); err != nil {
			t.Fatal(err)
		}
		if _, err := r.To(&streams.StreamState{}, log, heardBy("acts")); err != nil {
			t.Fatal(err)
		}
		if log, err = streams.OpenLog(dir); err != nil {
			t.Fatal(err)
		}
	}
	failed := func(after time.Duration, why string) streams.Read {
		return streams.Read{At: now.Add(after), Failed: said.T(why)}
	}
	fails := func(why string, since time.Time) {
		t.Helper()
		if f := log.Failing(); f == nil || f.Error != why || !f.Since.Equal(since) {
			t.Fatalf("failing of %+v, want %q since %v", f, why, since)
		}
	}
	file := func() os.FileInfo {
		t.Helper()
		files, err := os.ReadDir(dir)
		if err != nil || len(files) != 1 {
			t.Fatalf("its log holds %v %v", files, err)
		}
		info, err := files[0].Info()
		if err != nil {
			t.Fatal(err)
		}
		return info
	}

	read(failed(0, "no network"))
	fails("no network", now)
	written := file()
	read(failed(time.Minute, "no network"))
	if !os.SameFile(written, file()) {
		t.Fatal("failing of the same again is written again")
	}
	read(failed(2*time.Minute, "no sign-in"))
	fails("no sign-in", now)
	file()

	cursor := "c"
	read(streams.Read{At: now.Add(3 * time.Minute), Polled: true, Worked: true, Cursor: &cursor})
	if log.Failing() != nil || log.Cursor() != "c" {
		t.Fatalf("a poll that worked leaves it failing of %+v, read to %q", log.Failing(), log.Cursor())
	}
	read(failed(4*time.Minute, "it stopped"))
	fails("it stopped", now.Add(4*time.Minute))
	if log.Cursor() != "c" || log.LastEventAt() != nil {
		t.Fatalf("a failure moved it to %q, last event %v", log.Cursor(), log.LastEventAt())
	}
	file()
	read(streams.Read{At: now.Add(-time.Hour), Events: []occurrence.Observed{{ID: "1"}}})
	if log.Failing() != nil {
		t.Fatalf("an event, even one after the clock was set back, leaves it failing of %+v", log.Failing())
	}
}

func TestAnEventWithALineOfSomeIsWrittenAgainOnlyOnceAllHaveOne(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	log, err := streams.OpenLog(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := log.New([]occurrence.Observed{{ID: "1", Type: "started", Data: map[string]any{"link": "x"}}}, "", now, heardBy("notes", "greets")); err != nil {
		t.Fatal(err)
	}
	onDisk := func() string {
		t.Helper()
		files, err := os.ReadDir(dir)
		if err != nil || len(files) != 1 {
			t.Fatalf("its log holds %v %v", files, err)
		}
		raw, err := os.ReadFile(filepath.Join(dir, files[0].Name()))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	was := onDisk()
	if err := log.HasLinesOf("1", "notes"); err != nil || onDisk() != was || log.WaitsFor("notes") || !log.WaitsFor("greets") {
		t.Fatalf("with a line of one of two: %s %v", onDisk(), err)
	}
	if _, needs := log.NeedsLinesOf("notes"); !needs {
		t.Fatal("the line may go though only it says the event is over")
	}
	if err := log.MoveTo("further", now); err != nil || log.WaitsFor("notes") {
		t.Fatalf("it waits for notes again once the stream moved on: %v", err)
	}
	if err := log.HasLinesOf("1", "greets"); err != nil || strings.Contains(onDisk(), "link") {
		t.Fatalf("with a line of both: %s %v", onDisk(), err)
	}
	if _, needs := log.NeedsLinesOf("notes"); needs {
		t.Fatal("it still needs a line though it's over")
	}
}

func TestWhatWaitsCanBeReadWhileItEnds(t *testing.T) {
	log, err := streams.OpenLog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for i := range 50 {
		id := strconv.Itoa(i)
		ev := occurrence.Observed{ID: id, At: time.Now(), Data: map[string]any{"link": "x"}}
		if err := log.WaitsAlsoFor(ev, "notes"); err != nil {
			t.Fatal(err)
		}
		over := make(chan error)
		go func() { over <- log.HasLinesOf(id, "notes") }()
		_, err := log.Waiting()
		_, whole := log.Whole(ev)
		if err := errors.Join(err, whole, <-over); err != nil {
			t.Fatal(err)
		}
	}
}
