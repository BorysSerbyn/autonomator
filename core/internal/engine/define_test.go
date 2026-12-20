//go:build unix

package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAWriteIsSeenAtOnceAndRefusedIfTheFileChangedSinceItWasRead(t *testing.T) {
	a := testApp(t)
	src := t.TempDir()
	writeExe(t, src, "watch", "true\n")
	desc := filepath.Join(src, "stream.yaml")
	writeFile(t, desc, "executable: ./watch\nmode: live\n")
	if _, err := a.AddStream(context.Background(), "keys", desc, false); err != nil {
		t.Fatal(err)
	}
	writeFile(t, desc, "executable: ./watch\nmode: live\nevents: {key.end: End key pressed}\n")
	if w, err := a.AddStream(context.Background(), "keys", desc, true); err != nil || len(w.Events) != 1 {
		t.Fatalf("an update isn't read back at once: %+v %v", w, err)
	}
	x, err := a.Installation(Streams, "keys")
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
