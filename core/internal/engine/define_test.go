//go:build unix

package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

func TestAWriteIsSeenAtOnceAndRefusedIfTheFileChangedSinceItWasRead(t *testing.T) {
	a := testApp(t)
	src := t.TempDir()
	writeExe(t, src, "watch", "true\n")
	desc := filepath.Join(src, "stream.yaml")
	writeFile(t, desc, "executable: ./watch\nmode: live\n")
	if _, err := a.Add(context.Background(), Streams, "keys", desc, false); err != nil {
		t.Fatal(err)
	}
	writeFile(t, desc, "executable: ./watch\nmode: live\nevents: {key.end: End key pressed}\n")
	if _, err := a.Add(context.Background(), Streams, "keys", desc, true); err != nil {
		t.Fatal(err)
	}
	if w, err := a.FindStream("keys"); err != nil || len(w.Events) != 1 {
		t.Fatalf("an update isn't read back at once: %+v %v", w, err)
	}
	x, err := a.find(Streams, "keys")
	if err != nil {
		t.Fatal(err)
	}
	was := asRead(a.graph.at(Streams, "keys"))
	writeFile(t, Streams.file(a.Layout, "keys"), "executable: ./watch\nmode: poll\n")
	staged, err := Streams.stage(a.Layout, x)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.change(&defined{x: x, staged: staged, was: was}); err == nil || !strings.Contains(err.Error(), "changed on disk") {
		t.Fatalf("a write over a file that changed since it was read: %v", err)
	}
	if raw, _ := os.ReadFile(Streams.file(a.Layout, "keys")); !strings.Contains(string(raw), "poll") {
		t.Fatalf("the person's change was overwritten:\n%s", raw)
	}
}

func TestTheAppsOwnWriteOfAProgramsFolderIsntNoticedAsAChange(t *testing.T) {
	a := testApp(t)
	src := t.TempDir()
	writeExe(t, src, "watch", "true\n")
	writeExe(t, src, "other", "true\n")
	desc := filepath.Join(src, "stream.yaml")
	writeFile(t, desc, "executable: ./watch\nmode: live\n")
	if _, err := a.Add(context.Background(), Streams, "keys", desc, false); err != nil {
		t.Fatal(err)
	}
	writeFile(t, desc, "executable: ./other\nmode: live\n")
	if _, err := a.Add(context.Background(), Streams, "keys", desc, true); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(Streams.file(a.Layout, "keys"))
	var evs []occurrence.Observed
	for _, path := range []string{filepath.Join(dir, "other"), filepath.Join(dir, "watch"), Streams.file(a.Layout, "keys")} {
		evs = append(evs, occurrence.Observed{Type: "files.changed", Data: map[string]any{"paths": []any{path}}})
	}
	noticed := func(evs ...occurrence.Observed) []Mutation {
		t.Helper()
		return ok(noticeFiles(context.Background(), a, dispatch.Due{Occurrence: occurrence.Of("notice", occurrence.OnEvent, evs...)}))(t)
	}
	if ms := noticed(evs...); len(ms) != 0 {
		t.Fatalf("the app's own write came back as a change: %+v", ms)
	}
	writeExe(t, dir, "other", "false\n")
	was := a.graph.at(Streams, "keys").defined()
	if err := errors.Join(a.graph.loop.apply(noticed(evs[0])...), ranNamed(a, "take in the file of stream keys")); err != nil {
		t.Fatal(err)
	}
	if same(a.graph.at(Streams, "keys").defined(), was) {
		t.Fatal("a person's change to the copied executable went unnoticed")
	}
}
