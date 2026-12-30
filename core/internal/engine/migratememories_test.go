//go:build unix

package engine

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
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
	file("stuck", "- Its own\n")
	writeFile(t, a.Layout.in("memories", "deleted.md.lock"), "")
	writeFile(t, a.Layout.StateOf(Hooks.key("stuck")), "{")
	remembered := func(name string) []string { return a.graph.automation(name).remembered() }

	a = asIfBefore(t, a, memoriesOfEach)
	for name, want := range map[string][]string{
		"brief":  {"Weeks start on Monday", "Be brief", "The thread is in #eng", "Later than those"},
		"digest": {"Weeks start on Monday", "Be brief"},
		"backup": nil,
		"stuck":  {"Weeks start on Monday", "Be brief", "Its own"},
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
	if rest := string(ok(os.ReadFile(global))(t)); rest != "my own note\n" {
		t.Errorf("of mine that isn't a memory: %q", rest)
	}
	if left := a.Layout.leftUnconverted(); len(left) != 2 || !strings.Contains(left[0], "My notes") || !strings.Contains(left[1], "_global.md has lines") {
		t.Errorf("what couldn't be moved: %q", left)
	}

	ok(asked(a).RemoveMemory(memory.Of("digest", "Be brief").ID))(t)
	a = a.reloaded(t)
	if got := remembered("digest"); !slices.Equal(got, []string{"Weeks start on Monday"}) || len(a.Layout.leftUnconverted()) != 2 {
		t.Errorf("one I removed came back: %q", got)
	}
	for _, path := range []string{odd, global} {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.Layout.migrate(nil, a.graph); err != nil || exists(filepath.Dir(global)) || exists(a.Layout.MigrationLeft()) {
		t.Errorf("once I've deleted what's left: %v, %q", err, a.Layout.leftUnconverted())
	}
}

func TestMemoriesEveryPromptHadWaitForOne(t *testing.T) {
	a := testApp(t)
	writeFile(t, a.Layout.in("memories", "_global.md"), "- Be brief\n")
	a = asIfBefore(t, a, memoriesOfEach)
	if left := a.Layout.leftUnconverted(); len(left) != 1 || !strings.Contains(left[0], "_global.md") {
		t.Fatalf("%q", left)
	}
	writePrompt(t, a, "brief", "")
	a = a.reloaded(t)
	if got := a.graph.automation("brief").remembered(); !slices.Equal(got, []string{"Be brief"}) || exists(a.Layout.in("memories")) {
		t.Fatalf("%q", got)
	}
}

func TestAMemoryIsGivenToTheRunsThatStartAfterIt(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "brief", "")
	writePrompt(t, a, "digest", "")
	was := a.graph.automation("brief").definition.Load()
	m := ok(asked(a).AddMemory("brief", "Be brief"))(t)
	if len(was.Memories) != 0 || evaluating.Same(was, a.graph.automation("brief").definition.Load()) {
		t.Fatalf("a run going on has it too, or its row doesn't say it's on an earlier version: %q", was.Memories)
	}
	ok(asked(a).AddMemory("digest", "Be brief"))(t)
	ok(asked(a).EditMemory(m.ID, "Be long"))(t)
	a.graph.savedAtStop()
	a = a.reloaded(t)
	all := ok(asked(a).ListMemories(""))(t)
	if len(all) != 2 || all[0].Text != "Be long" || all[0].Hook != "brief" || all[1].Text != "Be brief" {
		t.Fatalf("%+v", all)
	}
}
