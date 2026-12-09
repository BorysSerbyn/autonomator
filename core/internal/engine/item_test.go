//go:build unix

package engine_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
)

// Deleting takes an item's file, settings and trust; a routine's memories
// go with it.
func TestDelete(t *testing.T) {
	a, _ := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	if _, err := a.Memories().Add("standup", "a note"); err != nil {
		t.Fatal(err)
	}
	x, err := a.Find("standup")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetEnabled(x, false); err != nil {
		t.Fatal(err)
	}
	d, err := a.Delete(engine.GroupRoutines, "standup")
	if err != nil || d.Store.Kind != engine.KindLLM || d.Text != "Deleted standup ("+d.Path+") and its settings." {
		t.Fatalf("%+v %v", d, err)
	}
	if _, err := os.Stat(d.Path); !os.IsNotExist(err) {
		t.Fatalf("its file: %v", err)
	}
	if ms, _ := a.Memories().List("standup"); len(ms) != 0 {
		t.Fatalf("its memories: %+v", ms)
	}
	if cfg, _ := os.ReadFile(a.Layout.Config()); strings.Contains(string(cfg), "standup") {
		t.Fatalf("its settings stayed: %s", cfg)
	}
	if _, err := a.Delete(engine.GroupRoutines, "standup"); err == nil {
		t.Fatal("deleted twice")
	}
}

// A name in both the programs and the routines folder (files made by
// hand) is the program's: taking the name says so, and deleting it deletes
// the program, leaving the LLM routine and its memories.
func TestAProgramComesBeforeARoutine(t *testing.T) {
	a, _ := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	enginetest.AddProgram(t, a, "backup", "executable: ./prog\nwrites: false\n", "true\n", true)
	routine := filepath.Join(a.Layout.Routines(), "backup.prompt")
	if err := os.WriteFile(routine, []byte("Go.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Memories().Add("backup", "a note"); err != nil {
		t.Fatal(err)
	}
	if why := a.NameTaken("backup"); why != `a program named "backup" already exists` {
		t.Fatalf("taken: %q", why)
	}
	d, err := a.Delete(engine.GroupRoutines, "backup")
	if err != nil || d.Store.Kind != engine.KindProgram || !strings.HasPrefix(d.Text, "Deleted the program backup") {
		t.Fatalf("%+v %v", d, err)
	}
	if _, err := os.Stat(routine); err != nil {
		t.Fatalf("the LLM routine: %v", err)
	}
	if ms, _ := a.Memories().List("backup"); len(ms) != 1 {
		t.Fatalf("its memories: %+v", ms)
	}
	if x, err := a.Find("backup"); err != nil || x.Kind() != engine.KindLLM {
		t.Fatalf("the routine left: %v %v", x, err)
	}
}
