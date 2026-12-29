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
	word string
}

var (
	automationGroup = legendGroup{runstatus.GraphKind{Title: "Automation", Icon: edge.IconBolt}, "automation"}
	internalGroup   = legendGroup{runstatus.GraphKind{Title: "Internal", Icon: edge.IconGear}, "internal"}
	sharedGroup     = legendGroup{runstatus.GraphKind{Title: "Shared", Icon: edge.IconGraph}, "shared"}
	remoteGroup     = legendGroup{runstatus.GraphKind{Title: "Remote", Icon: edge.IconServer}, "remote"}
	legendGroups    = []legendGroup{automationGroup, internalGroup, sharedGroup, remoteGroup}
)

var hiddenAtFirst = map[runstatus.Detail][]legendGroup{
	runstatus.DetailGraph:      {internalGroup, sharedGroup},
	runstatus.DetailLoops:      {automationGroup, remoteGroup},
	runstatus.DetailEvaluators: {internalGroup, sharedGroup},
}

type HowDrawn struct {
	Hide, Show []string
	Tall       bool
	Followed   runstatus.FollowedAsked
}

func (h HowDrawn) InRoom() bool { return h.Followed.Width != 0 || h.Followed.Height != 0 }

func (h HowDrawn) open() string {
	if len(h.Followed.Open) > 0 {
		return h.Followed.Open[0]
	}
	return ""
}

func (h HowDrawn) Check(detail runstatus.Detail) error {
	if !detail.Drawn() && len(h.Hide)+len(h.Show) > 0 {
		return errors.New("--hide and --show go with --detail graph, loops or evaluators")
	}
	if detail != runstatus.DetailEvaluators && (len(h.Followed.Open) > 0 || h.Tall || h.InRoom()) {
		return errors.New("--graph, --open, --change, --width, --height and --tall go with --detail evaluators")
	}
	if h.InRoom() {
		return CheckFollowed(h.Followed)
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

func (h HowDrawn) of(detail runstatus.Detail) hiddenGroups {
	hidden := hiddenGroups{}
	for _, g := range legendGroups {
		hidden[g] = slices.Contains(h.Hide, g.word) || slices.Contains(hiddenAtFirst[detail], g) && !slices.Contains(h.Show, g.word)
	}
	return hidden
}

type hiddenGroups map[legendGroup]bool

func (h hiddenGroups) hidden(nodes []runstatus.Node, groups map[string]legendGroup) map[string]bool {
	hidden := map[string]bool{}
	for _, n := range nodes[1:] {
		g, grouped := groups[n.Key]
		hidden[n.Key] = !grouped || h[g] || n.Target.Remote != "" && h[remoteGroup]
	}
	return hidden
}

func (h hiddenGroups) legend(groups map[string]legendGroup) []runstatus.LegendGroup {
	present := map[string]bool{}
	for _, g := range groups {
		present[g.word] = true
	}
	legend := []runstatus.LegendGroup{}
	for _, g := range legendGroups {
		if present[g.word] {
			legend = append(legend, runstatus.LegendGroup{GraphKind: g.GraphKind, Word: g.word, Shown: !h[g]})
		}
	}
	return legend
}
