//go:build unix

package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAStateFileThatCantBeSetAsideIsntWrittenOverUntilItCan(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "standup", "autonomator.schedule: \"0 9 * * *\"\n")
	const damaged = `{"trust": 5}`
	file := a.Layout.StateOf("automation:standup")
	writeFile(t, file, damaged)
	if err := os.Chmod(a.Layout.Data(), 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(a.Layout.Data(), 0o700) })
	restarted(a)
	setEnabled(t, a, "standup", false)
	for range 2 {
		if err := a.graph.saveState("automation:standup"); err == nil || !strings.Contains(err.Error(), "couldn't be set aside") {
			t.Fatalf("saving over what couldn't be read or kept: %v", err)
		}
	}
	if raw := string(ok(os.ReadFile(file))(t)); raw != damaged {
		t.Fatalf("written over: %s", raw)
	}
	if err := os.Chmod(a.Layout.Data(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := a.graph.saveState("automation:standup"); err != nil {
		t.Fatal(err)
	}
	kept, _ := filepath.Glob(filepath.Join(a.Layout.Data(), "*.unreadable-*.json"))
	restarted(a)
	if len(kept) != 1 || string(ok(os.ReadFile(kept[0]))(t)) != damaged || a.graph.automation("standup").enabled() {
		t.Fatalf("once it could be: kept %v, paused %v", kept, !a.graph.automation("standup").enabled())
	}
}
