package looplayout

import (
	"math"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func tenth(v float64) float64 { return math.Round(v*10) / 10 }

func InTenths(x, y float64) runstatus.Point { return runstatus.Point{X: tenth(x), Y: tenth(y)} }

func between(a, b runstatus.Point, share float64) runstatus.Point {
	return runstatus.Point{X: a.X + share*(b.X-a.X), Y: a.Y + share*(b.Y-a.Y)}
}

func distance(a, b runstatus.Point) float64 { return math.Hypot(b.X-a.X, b.Y-a.Y) }

func straightTo(p runstatus.Point) runstatus.LinePoint {
	return runstatus.LinePoint{Point: InTenths(p.X, p.Y)}
}

func curvedTo(p, leaving, arriving runstatus.Point) runstatus.LinePoint {
	return runstatus.LinePoint{Point: InTenths(p.X, p.Y), Bend: []runstatus.Point{InTenths(leaving.X, leaving.Y), InTenths(arriving.X, arriving.Y)}}
}

func upright(x, from, to float64) []runstatus.LinePoint {
	return []runstatus.LinePoint{straightTo(runstatus.Point{X: x, Y: from}), straightTo(runstatus.Point{X: x, Y: to})}
}

func curved(from, leaving, arriving, to runstatus.Point) []runstatus.LinePoint {
	return []runstatus.LinePoint{straightTo(from), curvedTo(to, leaving, arriving)}
}

func rounded(bends []runstatus.Point) []runstatus.LinePoint {
	last := len(bends) - 1
	route := []runstatus.LinePoint{straightTo(bends[0])}
	for i := 1; i < last; i++ {
		from, bend, to := bends[i-1], bends[i], bends[i+1]
		reach := min(frameRadius, distance(from, bend)/2, distance(bend, to)/2)
		if reach == 0 {
			continue
		}
		in, out := between(bend, from, reach/distance(from, bend)), between(bend, to, reach/distance(bend, to))
		if start := straightTo(in); start.Point != route[len(route)-1].Point {
			route = append(route, start)
		}
		route = append(route, curvedTo(out, between(in, bend, 2.0/3), between(out, bend, 2.0/3)))
	}
	return append(route, straightTo(bends[last]))
}
