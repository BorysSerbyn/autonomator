package looplayout

import (
	"math"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const curveStep = 5.0

func tenth(v float64) float64 { return math.Round(v*10) / 10 }

func point(x, y float64) runstatus.Point { return runstatus.Point{X: tenth(x), Y: tenth(y)} }

func between(a, b runstatus.Point, share float64) runstatus.Point {
	return runstatus.Point{X: a.X + share*(b.X-a.X), Y: a.Y + share*(b.Y-a.Y)}
}

func distance(a, b runstatus.Point) float64 { return math.Hypot(b.X-a.X, b.Y-a.Y) }

func straight(x, from, to float64) []runstatus.Point {
	return []runstatus.Point{point(x, from), point(x, to)}
}

func curved(from, leaving, arriving, to runstatus.Point) []runstatus.Point {
	steps := math.Ceil((distance(from, leaving) + distance(leaving, arriving) + distance(arriving, to)) / curveStep)
	curve := []runstatus.Point{point(from.X, from.Y)}
	for i := 1.0; i <= steps; i++ {
		share := i / steps
		a, b, c := between(from, leaving, share), between(leaving, arriving, share), between(arriving, to, share)
		p := between(between(a, b, share), between(b, c, share), share)
		curve = append(curve, point(p.X, p.Y))
	}
	return curve
}

func rounded(bends []runstatus.Point) []runstatus.Point {
	first, last := bends[0], bends[len(bends)-1]
	route := []runstatus.Point{point(first.X, first.Y)}
	for i := 1; i < len(bends)-1; i++ {
		from, bend, to := bends[i-1], bends[i], bends[i+1]
		reach := min(frameRadius, distance(from, bend)/2, distance(bend, to)/2)
		if reach == 0 {
			continue
		}
		in, out := between(bend, from, reach/distance(from, bend)), between(bend, to, reach/distance(bend, to))
		route = append(route, curved(in, between(in, bend, 2.0/3), between(out, bend, 2.0/3), out)...)
	}
	return append(route, point(last.X, last.Y))
}
