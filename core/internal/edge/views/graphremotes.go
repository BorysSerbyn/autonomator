package views

import (
	"math"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func withRemoteAutomations(s *runstatus.Status, hidden map[string]bool) []runstatus.Node {
	nodes := slices.Clone(s.Nodes)
	for i, n := range s.Nodes {
		if !isOfKind(n.Key, remotePrefix) || hidden[n.Key] || slices.ContainsFunc(s.Remotes, func(r runstatus.Remote) bool { return r.Name == n.Name && r.Down() }) {
			continue
		}
		var automations []runstatus.Node
		for _, e := range s.Entries {
			if e.Remote == n.Name && !slices.ContainsFunc(s.Nodes, func(m runstatus.Node) bool { return m.Key == automationPrefix+":"+e.Name }) {
				automations = append(automations, runstatus.Node{Key: automationPrefix + ":" + e.Name,
					Name: e.Name, Health: e.Health, Problems: e.Problems, Target: e.Target})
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

func hubsOf(nodes []runstatus.Node, below map[string][]string) ([]hub, map[string]bool) {
	var hubs []hub
	apart := map[string]bool{}
	for _, n := range nodes[1:] {
		if _, drawn := below[n.Key]; drawn && isOfKind(n.Key, remotePrefix) {
			hubs = append(hubs, newHub(n.Key, below[n.Key]))
			apart[n.Key] = true
			for _, k := range below[n.Key] {
				apart[k] = true
			}
		}
	}
	return hubs, apart
}

func newHub(key string, around []string) hub {
	h := hub{key: key, around: around, reach: iconSize + layerSpacing, spread: iconSize + iconSpacing}
	if k := float64(len(around)); k > 1 {
		h.reach = max(h.reach, (iconSize+iconSpacing)/(2*math.Sin(math.Pi/(k+1))))
		h.spread += 2 * h.reach
	}
	return h
}

func (r rings) hubbed(hubs []hub, at map[string]runstatus.Point) {
	radius := iconSize + layerSpacing
	if len(r.radii) > 1 {
		radius += r.radii[1]
	}
	for _, h := range hubs {
		radius = max(radius, h.spread/2/math.Sin(min(math.Pi*h.spread/r.turn, math.Pi/2)))
	}
	x := r.left - (iconSize+iconSpacing)/2
	for _, h := range slices.Backward(hubs) {
		x -= h.spread
		angle := r.angle(x + h.spread/2)
		centre := polar(runstatus.Point{}, radius, angle)
		at[h.key] = centre
		slot := 2 * math.Pi / float64(len(h.around)+1)
		for j, key := range h.around {
			at[key] = polar(centre, h.reach, angle+math.Pi+float64(j+1)*slot)
		}
	}
}

func polar(from runstatus.Point, radius, angle float64) runstatus.Point {
	return runstatus.Point{X: from.X + radius*math.Cos(angle), Y: from.Y + radius*math.Sin(angle)}
}
