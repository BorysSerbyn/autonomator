//go:build unix

package engine

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/memory"
)

func TestMemoriesMoveToTheAutomationsTheyreFor(t *testing.T) {
	a := testApp(t)
	for _, name := range []string{"brief", "digest", "stuck"} {
		writePrompt(t, a, name, "")
	}
	trustedProgram(t, a, "backup", "", "true\n")
	saveAlso(t, a, "brief", "memories", `["Later than those", "Weeks start on Monday"]`)
	file := func(name, text string) string {
		path := a.Layout.in("memories", name+".md")
		writeFile(t, path, text)
		return path
	}
	global := file("_global", "# Memories for all of them\n\nOne per line starting with \"- \". Edit here or with `autono memory`.\n\n- Weeks start on Monday\nmy own note\n-  Be  brief\n")
	file("brief", "- The thread is in #eng\n- Be brief\n")
	file("gone", "- For one whose file is gone\n")
	odd := file("My notes", "- A note\n")
	stuck := file("stuck", "- Its own\n")
	writeFile(t, a.Layout.StateOf(Hooks.key("stuck")), "{")
	remembered := func(name string) []string { return a.graph.automation(name).remembered() }

	a = asIfBefore(t, a, memoriesOfEach)
	for name, want := range map[string][]string{
		"brief":  {"Weeks start on Monday", "Be brief", "The thread is in #eng", "Later than those"},
		"digest": {"Weeks start on Monday", "Be brief"},
		"backup": nil,
	} {
		if got := remembered(name); !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	if got := a.graph.automation("digest").definition.Load().Memories.Render(); !strings.Contains(got, "- Be brief") {
		t.Errorf("a run is given %q", got)
	}
	if e := savedOf(t, a, Hooks, "gone"); !strings.Contains(string(e["memories"]), "For one whose file is gone") {
		t.Errorf("what one without a file had: %s", e["memories"])
	}
	left, _ := os.ReadFile(a.Layout.MigrationLeft())
	if exists(global) || !exists(odd) || !strings.Contains(string(left), "My notes") || !strings.Contains(string(left), "stuck.json") {
		t.Errorf("what couldn't be moved: %s", left)
	}

	if err := os.Remove(odd); err != nil {
		t.Fatal(err)
	}
	ok(a.RemoveMemory(memory.Of("digest", "Be brief").ID))(t)
	a = a.reloaded(t)
	if got := remembered("stuck"); !slices.Equal(got, []string{"Weeks start on Monday", "Be brief", "Its own"}) || exists(stuck) || exists(a.Layout.MigrationLeft()) {
		t.Errorf("once its unreadable state file is set aside: %q", got)
	}
	if got := remembered("digest"); !slices.Equal(got, []string{"Weeks start on Monday"}) {
		t.Errorf("one I removed came back: %q", got)
	}
}

func TestAMemoryIsGivenToTheRunsThatStartAfterIt(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "brief", "")
	writePrompt(t, a, "digest", "")
	was := a.graph.automation("brief").definition.Load()
	m := ok(a.AddMemory("brief", "Be brief"))(t)
	if len(was.Memories) != 0 || same(was, a.graph.automation("brief").definition.Load()) {
		t.Fatalf("a run going on has it too, or its row doesn't say it's on an earlier version: %q", was.Memories)
	}
	ok(a.AddMemory("digest", "Be brief"))(t)
	ok(a.EditMemory(m.ID, "Be long"))(t)
	if err := a.ReplaceMemories("brief", []string{"Be brief"}, nil); err == nil {
		t.Fatal("compacted over a change made meanwhile")
	}
	a.graph.savedAtStop()
	a = a.reloaded(t)
	all := ok(a.ListMemories(""))(t)
	if len(all) != 2 || all[0].Text != "Be long" || all[0].Hook != "brief" || all[1].Text != "Be brief" {
		t.Fatalf("%+v", all)
	}
}
