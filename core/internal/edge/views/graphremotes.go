package views

import (
	"math"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func withRemoteAutomations(s *runstatus.Status) []runstatus.Node {
	nodes := slices.Clone(s.Nodes)
	for i, n := range s.Nodes {
		if n.Kind != runstatus.KindRemote || slices.ContainsFunc(s.Remotes, func(r runstatus.Remote) bool { return r.Name == n.Name && r.Down() }) {
			continue
		}
		var automations []runstatus.Node
		for _, e := range s.Entries {
			if e.Remote == n.Name {
				automations = append(automations, runstatus.Node{Key: string(runstatus.KindAutomation) + ":" + e.Name,
					Kind: runstatus.KindAutomation, Name: e.Name, Health: e.Health, Problems: e.Problems, Target: e.Target})
			}
		}
		slices.SortFunc(automations, func(a, b runstatus.Node) int { return strings.Compare(a.Name, b.Name) })
		nodes[i].Below = slices.Clone(n.Below)
		for _, a := range automations {
			nodes[i].Below = append(nodes[i].Below, a.Key)
		}
		nodes = append(nodes, automations...)
	}
	return nodes
}

type hub struct {
	key           string
	around        []string
	reach, spread float64
}

func hubsOf(nodes []runstatus.Node, below map[string][]string) []hub {
	var hubs []hub
	for _, n := range nodes[1:] {
		if _, drawn := below[n.Key]; drawn && n.Kind == runstatus.KindRemote {
			hubs = append(hubs, newHub(n.Key, below[n.Key]))
		}
	}
	return hubs
}

func newHub(key string, around []string) hub {
	h := hub{key: key, around: around, reach: iconSize + layerSpacing, spread: iconSize + iconSpacing}
	if k := float64(len(around)); k > 0 {
		h.reach = max(h.reach, (iconSize+iconSpacing)/(2*math.Sin(math.Pi/(2*k))))
		h.spread += 2 * h.reach * math.Cos(math.Pi/(2*k))
	}
	return h
}

func apartFrom(hubs []hub) map[string]bool {
	apart := map[string]bool{}
	for _, h := range hubs {
		apart[h.key] = true
		for _, k := range h.around {
			apart[k] = true
		}
	}
	return apart
}

func spreads(hubs []hub) float64 {
	var total float64
	for _, h := range hubs {
		total += h.spread
	}
	return total
}

func (r rings) hubbed(hubs []hub, at map[string]runstatus.Point) {
	radius := iconSize + layerSpacing
	if len(r.radii) > 1 {
		radius += r.radii[1]
	}
	for _, h := range hubs {
		radius = max(radius, h.spread/2/math.Sin(min(math.Pi*h.spread/r.turn, math.Pi/2)))
	}
	x := r.hubsFrom
	for _, h := range hubs {
		angle := r.angle(x + h.spread/2)
		x += h.spread
		centre := polar(runstatus.Point{}, radius, angle)
		at[h.key] = centre
		for j, key := range h.around {
			at[key] = polar(centre, h.reach, angle-math.Pi/2+(float64(j)+0.5)*math.Pi/float64(len(h.around)))
		}
	}
}

func polar(from runstatus.Point, radius, angle float64) runstatus.Point {
	return runstatus.Point{X: from.X + radius*math.Cos(angle), Y: from.Y + radius*math.Sin(angle)}
}
