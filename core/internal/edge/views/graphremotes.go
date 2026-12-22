package views

import (
	"math"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func insideRemote(n runstatus.Node) bool {
	return n.Target.Remote != "" && !isOfKind(n.Key, remotePrefix) && !isOfKind(n.Key, automationPrefix)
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
