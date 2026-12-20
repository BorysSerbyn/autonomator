package cli

import (
	"fmt"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

type group struct{ section string }

var autos group

func (group) name() string { return edge.Tree }

func (g group) shows(section string) bool { return g.section == "" || section == g.section }

func (g group) in(name, section string) error {
	if !g.shows(section) {
		return fmt.Errorf("%s isn't in %s: it's in %s (`%s %s …`)", name, g.section, section, product.Command, edge.Tree)
	}
	return nil
}

func (g group) check(a *engine.App, name string) error {
	if g.section == "" {
		return nil
	}
	vs, err := a.HookViews(name)
	if err != nil || len(vs) == 0 {
		return err
	}
	return g.in(name, vs[0].Section)
}

func (g group) shown(a *engine.App, name string) (engine.HookFacts, error) {
	f, err := a.ShownHook(name)
	if err != nil {
		return f, err
	}
	return f, g.in(name, f.Section)
}

func (g group) find(a *engine.App, name string) (engine.Installation, error) {
	x, err := a.Installation(engine.Hooks, name)
	if err != nil {
		return nil, err
	}
	return x, g.in(name, x.Section())
}

func (g group) all(a *engine.App) ([]string, []installation.Broken, error) {
	all, broken, err := a.Automations()
	return all, slices.DeleteFunc(broken, func(b installation.Broken) bool { return !g.shows(a.SectionOf(b.Name)) }), err
}

var formerTrees = []string{edge.ClockNouns, edge.EventNouns}

const (
	formerStreams = "watchers"
	formerCheck   = "doctor"
)

var formerTopics = map[string]string{edge.ClockNouns: edge.Tree, "streams": edge.EventNouns}
