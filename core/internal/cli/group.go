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

func (g group) find(a *engine.App, name string) (*engine.Automation, error) {
	x, err := a.Runnable(name)
	if err == nil && !g.shows(x.Section()) {
		return nil, fmt.Errorf("%s isn't in %s: it's in %s (`%s %s …`)", name, g.section, x.Section(), product.Command, edge.Tree)
	}
	return x, err
}

func (g group) all(a *engine.App) ([]*engine.Automation, []installation.Broken, error) {
	all, broken, err := a.Runnables()
	return slices.DeleteFunc(all, func(x *engine.Automation) bool { return !g.shows(x.Section()) }),
		slices.DeleteFunc(broken, func(b installation.Broken) bool { return !g.shows(a.SectionOf(b.Name)) }), err
}

var formerTrees = []string{edge.ClockNouns, edge.EventNouns}

const (
	formerStreams = "watchers"
	formerCheck   = "doctor"
)

var formerTopics = map[string]string{edge.ClockNouns: edge.Tree, "streams": edge.EventNouns}
