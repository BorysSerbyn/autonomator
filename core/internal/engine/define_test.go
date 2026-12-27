//go:build unix

package engine

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAWriteIsSeenAtOnceAndRefusedIfTheFileChangedSinceItWasRead(t *testing.T) {
	a := testApp(t)
	src := t.TempDir()
	writeExe(t, src, "watch", "true\n")
	desc := filepath.Join(src, "stream.yaml")
	writeFile(t, desc, "executable: ./watch\nmode: live\n")
	if _, err := ownOf(a).Add(context.Background(), Streams, "keys", desc, false); err != nil {
		t.Fatal(err)
	}
	writeFile(t, desc, "executable: ./watch\nmode: live\nevents: {key.end: End key pressed}\n")
	if _, err := ownOf(a).Add(context.Background(), Streams, "keys", desc, true); err != nil {
		t.Fatal(err)
	}
	if w, err := a.FindStream("keys"); err != nil || len(w.Events) != 1 {
		t.Fatalf("an update isn't read back at once: %+v %v", w, err)
	}
	x, err := a.find(Streams, "keys")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, Streams.file(a.Layout, "keys"), "executable: ./watch\nmode: poll\n")
	staged, err := x.stage(a.Layout)
	if err != nil {
		t.Fatal(err)
	}
	over := &fileWritten{
		unless: func(g *graph) error { return g.asItWas(Streams, "keys", true) },
		write:  func() error { return x.write(a.Layout, staged) },
		taken:  func(*graph) error { return nil },
	}
	if err := a.writesFile(t.Context(), over); err == nil || !strings.Contains(err.Error(), "changed on disk") {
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
	if _, err := ownOf(a).Add(context.Background(), Streams, "keys", desc, false); err != nil {
		t.Fatal(err)
	}
	writeFile(t, desc, "executable: ./other\nmode: live\n")
	if _, err := ownOf(a).Add(context.Background(), Streams, "keys", desc, true); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(Streams.file(a.Layout, "keys"))
	var changed []string
	a.graph.writer.onEachChange(func(keys []string, _ bool) func(context.Context) error {
		changed = append(changed, keys...)
		return nil
	}, nil)
	if err := a.graph.settle(t.Context()); err != nil || len(changed) != 0 {
		t.Fatalf("the app's own write came back as a change: %q %v", changed, err)
	}
	writeExe(t, dir, "other", "false\n")
	if err := a.graph.settle(t.Context()); err != nil || !slices.Contains(changed, "stream:keys") {
		t.Fatal("a person's change to the copied executable went unnoticed")
	}
}
