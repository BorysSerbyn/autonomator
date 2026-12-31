//go:build unix

package engine

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/providers"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func TestEachPromptFromBeforeStaysOnItsProviderThenListsTheOthers(t *testing.T) {
	const others = ", anthropic, apple, ollama, desk"
	for name, tc := range map[string]struct {
		on, front, effort string
		lists             string
	}{
		"on Claude Code":                       {on: "claude-code", front: "model: opus\nautonomator.effort: high\n", lists: "claude-code model=opus effort=high, codex" + others},
		"its effort was mine":                  {on: "codex", front: "autonomator.effort: high\n", effort: "low", lists: "codex effort=low, claude-code" + others},
		"the server's own model came first":    {on: "desk", front: "model: opus\n", lists: "desk, claude-code, codex, anthropic, apple, ollama"},
		"named for the server's protocol":      {on: "desk", front: "model: openai/org/small\n", lists: "desk model=org/small, claude-code, codex, anthropic, apple, ollama"},
		"on Anthropic's, which had no model":   {on: "anthropic", front: "model: anthropic/claude-haiku-5-5\n", lists: "anthropic model=claude-haiku-5-5, claude-code, codex, apple, ollama, desk"},
		"it worked with only some":             {on: "claude-code", front: "model: opus\nautonomator.backends: [claude-code, codex]\n", lists: "claude-code model=opus, codex"},
		"it listed them already":               {on: "claude-code", front: "autonomator.llmProviders: [codex]\n"},
		"nothing was chosen, nor asked for":    {lists: "claude-code, codex" + others},
		"the default effort says nothing more": {on: "codex", front: "autonomator.effort: default\n", lists: "codex, claude-code" + others},
	} {
		t.Run(name, func(t *testing.T) {
			a := emptyApp(t)
			if tc.on != "" {
				writeFile(t, a.Layout.Config(), "settings:\n    llm.backend: "+tc.on+"\n    history.retention-days: 7\n")
			}
			worked(t, providers.Write(a.Layout.Providers(), "desk", map[string]string{"url": "http://localhost:1234/v1", "model": "qwen3:8b"}))
			worked(t, providers.Write(a.Layout.Providers(), "anthropic", map[string]string{"url": "https://api.anthropic.com"}))
			src := "---\n" + tc.front + "autonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo."
			writeFile(t, promptPath(a.Layout, "brief", src), src)
			had := map[string]string{"timeout": "5m"}
			if tc.effort != "" {
				had["effort"] = tc.effort
			}
			worked(t, atomicfile.WriteJSON(a.Layout.StateOf(Hooks.key("brief")), map[string]any{"settings": had}))
			a = asIfBefore(t, a, eachPromptListsItsProviders)
			set := a.graph.automation("brief").chosen()
			if set[settings.LLMProvidersField] != tc.lists || set["timeout"] != "5m" || len(set) > 2 {
				t.Errorf("its settings: %q", set)
			}
			if tc.on != "" && strings.Contains(mustRead(t, a.Layout.Config()), "llm.backend") {
				t.Errorf("the config: %s", mustRead(t, a.Layout.Config()))
			}
			if left := a.Layout.leftUnconverted(); len(left) > 0 {
				t.Errorf("left: %q", left)
			}
		})
	}
}

func TestAPromptThatDoesntLoadKeepsWhatItRanOnUntilItDoes(t *testing.T) {
	a := emptyApp(t)
	writeFile(t, a.Layout.Config(), "settings:\n    llm.backend: codex\n")
	broken, mended := "---\nmodel: [\n---\nGo.", "---\nmodel: gpt-6-luna\n---\nGo."
	writeFile(t, promptPath(a.Layout, "brief", broken), broken)
	a = asIfBefore(t, a, eachPromptListsItsProviders)
	if left := a.Layout.leftUnconverted(); len(left) != 1 || !strings.Contains(left[0], "the providers of brief") || !strings.Contains(mustRead(t, a.Layout.Config()), "codex") {
		t.Fatalf("left: %q", left)
	}
	writeFile(t, promptPath(a.Layout, "brief", mended), mended)
	a = a.reloaded(t)
	if set := a.graph.automation("brief").chosen(); !strings.Contains(set[settings.LLMProvidersField], "codex model=gpt-6-luna") || len(a.Layout.leftUnconverted()) > 0 {
		t.Fatalf("mended: %q, left %q", set, a.Layout.leftUnconverted())
	}
}

func TestTheUpgradeWaitsForTheAutomationsFolderAndGoesOnByItself(t *testing.T) {
	for how, away := range awayFor {
		t.Run(how, func(t *testing.T) {
			a := testApp(t)
			addOnEvents(t, a, "brief", "brief.prompt", "---\nautonomator.llmProviders: [codex]\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n", "")
			a.graph.savedAtStop()
			writeFile(t, Hooks.file(a.Layout, "brief"), "---\nmodel: opus\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n")
			writeFile(t, a.Layout.Migrated(), "62")
			back := away(t, a)
			b := NewApp(a.Layout, a.Plugins.Secrets)
			ended := make(chan error, 1)
			go func() { ended <- b.Daemon(t.Context(), nil) }()
			waitUntil(t, "the data folder red", func() bool {
				s, err := NewClient(a.Layout).Status(t.Context(), StatusQuery{Detail: runstatus.DetailAll})
				return err == nil && strings.Contains(string(ok(json.Marshal(s))(t)), "can't be converted: converting what an earlier version left: the folder ") || err == nil && strings.Contains(string(ok(json.Marshal(s))(t)), "permission denied")
			})
			if upTo := migratedUpTo(a.Layout); upTo == len(migrations) {
				t.Fatal("the upgrade counts as done")
			}
			back()
			select {
			case err := <-ended:
				if !errors.Is(err, errConvertsNow) {
					t.Fatal(err)
				}
			case <-time.After(20 * time.Second):
				t.Fatal("it doesn't go on")
			}
			c := a.reloaded(t)
			if set := c.graph.automation("brief").chosen(); migratedUpTo(c.Layout) != len(migrations) || !strings.HasPrefix(set[settings.LLMProvidersField], "claude-code") {
				t.Fatalf("converted up to %d: %q", migratedUpTo(c.Layout), set)
			}
		})
	}
}

func TestPromptsThatWereAwayInAnEmptyFolderAtTheUpgradeAreConvertedOnceTheyAreBack(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "brief", "brief.prompt", "---\nautonomator.llmProviders: [codex]\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n", "")
	a.graph.savedAtStop()
	writeFile(t, Hooks.file(a.Layout, "brief"), "---\nmodel: opus\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n")
	back := awayFor["missing"](t, a)
	must(t, os.MkdirAll(a.Layout.Automations(), 0o700))
	b := asIfBefore(t, a, eachPromptListsItsProviders)
	if left := b.Layout.leftUnconverted(); len(left) != 1 || !strings.Contains(left[0], a.Layout.Automations()+" is empty") {
		t.Fatalf("while it's empty, what's left: %q", left)
	}
	b.graph.savedAtStop()
	must(t, os.Remove(a.Layout.Automations()))
	back()
	c := a.reloaded(t)
	if set := c.graph.automation("brief").chosen(); !strings.HasPrefix(set[settings.LLMProvidersField], "claude-code") || len(c.Layout.leftUnconverted()) > 0 {
		t.Fatalf("once they're back: %q, left %q", set, c.Layout.leftUnconverted())
	}
}
