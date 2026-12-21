package views

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type legendGroup struct {
	runstatus.GraphKind
	word   string
	hidden bool
}

var (
	automationGroup = legendGroup{runstatus.GraphKind{Title: "Automation", Icon: edge.IconBolt}, "automation", false}
	internalGroup   = legendGroup{runstatus.GraphKind{Title: "Internal", Icon: edge.IconGear}, "internal", true}
	externalGroup   = legendGroup{runstatus.GraphKind{Title: "External", Icon: edge.IconPlug}, "external", false}
	remoteGroup     = legendGroup{runstatus.GraphKind{Title: "Remote", Icon: edge.IconServer}, "remote", false}
	kindlessGroup   = legendGroup{runstatus.GraphKind{Title: "Kindless", Icon: edge.IconCircle}, "kindless", true}
	legendGroups    = []legendGroup{automationGroup, internalGroup, externalGroup, remoteGroup, kindlessGroup}
)

type Hiding struct{ Hide, Show []string }

func (h Hiding) Check(detail runstatus.Detail) error {
	if detail != runstatus.DetailGraph && len(h.Hide)+len(h.Show) > 0 {
		return errors.New("--hide and --show go with --detail graph")
	}
	var words []string
	for _, g := range legendGroups {
		words = append(words, g.word)
	}
	for _, word := range slices.Concat(h.Hide, h.Show) {
		if !slices.Contains(words, word) {
			return fmt.Errorf("%q isn't a group the graph can hide: one of %s", word, strings.Join(words, ", "))
		}
		if slices.Contains(h.Hide, word) && slices.Contains(h.Show, word) {
			return fmt.Errorf("%q is both hidden and shown", word)
		}
	}
	return nil
}

func (h Hiding) hides(g legendGroup) bool {
	return slices.Contains(h.Hide, g.word) || g.hidden && !slices.Contains(h.Show, g.word)
}

func legendOf(nodes []runstatus.Node, h Hiding) ([]runstatus.LegendGroup, map[string]bool) {
	hidden := map[string]bool{}
	present := map[legendGroup]bool{}
	for _, n := range nodes[1:] {
		g := groupOf(n)
		present[g] = true
		hidden[n.Key] = h.hides(g)
	}
	legend := []runstatus.LegendGroup{}
	for _, g := range legendGroups {
		if present[g] {
			legend = append(legend, runstatus.LegendGroup{GraphKind: g.GraphKind, Word: g.word, Shown: !h.hides(g)})
		}
	}
	return legend, hidden
}

func showsHidden(head *runstatus.Node, nodes []runstatus.Node, hidden map[string]bool) {
	for _, n := range nodes {
		if hidden[n.Key] {
			head.Problems = append(head.Problems, n.Problems...)
		}
	}
	for _, p := range head.Problems {
		if p.Health == runstatus.HealthError || head.Health != runstatus.HealthError {
			head.Health = p.Health
		}
	}
}
