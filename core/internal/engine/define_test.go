//go:build unix

package engine

import (
	"context"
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
	if w, err := a.findStream("keys"); err != nil || len(w.Events) != 1 {
		t.Fatalf("an update isn't read back at once: %+v %v", w, err)
	}
	x, err := a.find(Streams, "keys")
	if err != nil {
		t.Fatal(err)
	}
	_, was, _ := a.files.Read(Streams.file(a, "keys"))
	writeFile(t, Streams.file(a, "keys"), "executable: ./watch\nmode: poll\n")
	staged, err := Streams.stage(a, x)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.change(&defined{x: x, staged: staged, was: was}); err == nil || !strings.Contains(err.Error(), "changed on disk") {
		t.Fatalf("a write over a file that changed since it was read: %v", err)
	}
	if raw, _ := os.ReadFile(Streams.file(a, "keys")); !strings.Contains(string(raw), "poll") {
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
	dir := filepath.Dir(Streams.file(a, "keys"))
	var evs []occurrence.Observed
	for _, path := range []string{filepath.Join(dir, "other"), filepath.Join(dir, "watch"), Streams.file(a, "keys")} {
		evs = append(evs, occurrence.Observed{Type: "file.changed", Data: map[string]any{"path": path}})
	}
	if ms, err := noticeFiles(context.Background(), a, dispatch.Due{Occurrence: occurrence.Of(noticingFiles, occurrence.OnEvent, evs...)}); err != nil || len(ms) != 0 {
		t.Fatalf("the app's own write came back as a change: %+v %v", ms, err)
	}
	writeExe(t, dir, "other", "false\n")
	if ms, _ := noticeFiles(context.Background(), a, dispatch.Due{Occurrence: occurrence.Of(noticingFiles, occurrence.OnEvent, evs[0])}); len(ms) != 1 {
		t.Fatal("a person's change to the copied executable went unnoticed")
	}
}
