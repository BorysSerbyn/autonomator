package cli

import (
	"fmt"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

type group struct{ section string }

var autos group

func (group) name() string { return edge.Tree }

func (g group) shows(section string) bool { return g.section == "" || section == g.section }

func (g group) find(a *engine.App, name string) (*engine.Automation, error) {
	x, err := a.Runnable(name)
	if err == nil && !g.shows(x.Section()) {
		return nil, fmt.Errorf("%s isn't in %s: it's in %s (`%s %s …`)", name, g.section, x.Section(), product.Command, edge.Tree)
	}
	return x, err
}

func (g group) all(a *engine.App) ([]*engine.Automation, []engine.Broken, error) {
	all, broken, err := a.Runnables()
	return slices.DeleteFunc(all, func(x *engine.Automation) bool { return !g.shows(x.Section()) }),
		slices.DeleteFunc(broken, func(b engine.Broken) bool { return !g.shows(b.Section()) }), err
}

const (
	formerStreams = "watchers"
	formerCheck   = "doctor"
)

var formerTools = map[string][]string{
	edge.ClockNouns: {"backfill", "backfill_dry_run", "catch_up", "catch_up_dry_run", "check", "create", "delete", "dismiss",
		"list", "logs", "pause", "report", "report_dry_run", "resume", "show", "update"},
	edge.EventNouns: {"catch_up", "catch_up_dry_run", "delete", "dismiss", "fire", "fire_dry_run", "list", "logs", "pause",
		"report", "report_dry_run", "resume", "show"},
	formerStreams: {"delete", "list", "pause", "resume", "show"},
}

var formerCommands = map[string][]string{formerCheck: {"status", "--check"}}

var formerExtra = map[string][]string{
	formerCheck:                         {"check"},
	toolName(edge.EventNouns, "list"):   {"kind"},
	toolName(edge.ClockNouns, "create"): {"from"},
	toolName(edge.ClockNouns, "update"): {"from"},
}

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
