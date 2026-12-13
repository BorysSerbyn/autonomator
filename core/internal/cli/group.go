package cli

import (
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/vocabulary"
)

type group struct{}

var autos group

func (group) name() string { return vocabulary.Tree }

func (group) find(a *engine.App, name string) (*engine.Hook, error) { return a.Runnable(name) }

func (group) all(a *engine.App) ([]*engine.Hook, []engine.Broken, error) { return a.Runnables() }

var formerTrees = []string{vocabulary.ClockNouns, vocabulary.EventNouns}

const formerStreams = "watchers"

var formerTools = map[string][]string{
	vocabulary.ClockNouns: {"backfill", "backfill_dry_run", "catch_up", "catch_up_dry_run", "check", "create", "delete", "dismiss",
		"list", "logs", "pause", "report", "report_dry_run", "resume", "show", "update"},
	vocabulary.EventNouns: {"catch_up", "catch_up_dry_run", "delete", "dismiss", "fire", "fire_dry_run", "list", "logs", "pause",
		"report", "report_dry_run", "resume", "show"},
	formerStreams: {"delete", "list", "pause", "resume", "show"},
}

var formerExtra = map[string][]string{toolName(vocabulary.EventNouns, "list"): {"kind"}}

var formerArgs = map[string][2]string{
	vocabulary.ClockNouns: {vocabulary.Noun, vocabulary.ClockNoun},
	vocabulary.EventNouns: {vocabulary.Noun, vocabulary.EventNoun},
	formerStreams:         {"stream", "watcher"},
}

func formerTree(former string) string {
	if former == formerStreams {
		return "streams"
	}
	return vocabulary.Tree
}

var formerTopics = map[string]string{vocabulary.ClockNouns: vocabulary.Tree, "streams": vocabulary.EventNouns}
