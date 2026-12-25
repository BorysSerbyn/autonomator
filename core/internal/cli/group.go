package cli

import (
	"fmt"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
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

func (g group) check(client *engine.Client, name string) error {
	if g.section == "" {
		return nil
	}
	f, err := client.HookView(name)
	if err != nil {
		return err
	}
	return g.in(name, f.Section)
}

func (g group) shown(client *engine.Client, name string) (engine.HookFacts, error) {
	f, err := client.ShownHook(name)
	if err != nil {
		return f, err
	}
	return f, g.in(name, f.Section)
}

var formerTrees = []string{edge.ClockNouns, edge.EventNouns}

const (
	formerStreams = "watchers"
	formerCheck   = "doctor"
)

var formerTopics = map[string]string{edge.ClockNouns: edge.Tree, "streams": edge.EventNouns}
