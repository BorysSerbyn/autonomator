package cli

import (
	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
)

type group struct{}

var autos group

func (group) name() string { return edge.Tree }

func (group) find(a *engine.App, name string) (*engine.Hook, error) { return a.Runnable(name) }

func (group) all(a *engine.App) ([]*engine.Hook, []engine.Broken, error) { return a.Runnables() }

var formerTrees = []string{edge.ClockNouns, edge.EventNouns}

const formerStreams = "watchers"

var formerTools = map[string][]string{
	edge.ClockNouns: {"backfill", "backfill_dry_run", "catch_up", "catch_up_dry_run", "check", "create", "delete", "dismiss",
		"list", "logs", "pause", "report", "report_dry_run", "resume", "show", "update"},
	edge.EventNouns: {"catch_up", "catch_up_dry_run", "delete", "dismiss", "fire", "fire_dry_run", "list", "logs", "pause",
		"report", "report_dry_run", "resume", "show"},
	formerStreams: {"delete", "list", "pause", "resume", "show"},
}

var formerExtra = map[string][]string{toolName(edge.EventNouns, "list"): {"kind"}}

var formerArgs = map[string][2]string{
	edge.ClockNouns: {edge.Noun, edge.ClockNoun},
	edge.EventNouns: {edge.Noun, edge.EventNoun},
	formerStreams:   {"stream", "watcher"},
}

func formerTree(former string) string {
	if former == formerStreams {
		return "streams"
	}
	return edge.Tree
}

var formerTopics = map[string]string{edge.ClockNouns: edge.Tree, "streams": edge.EventNouns}
