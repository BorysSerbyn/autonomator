package routes

import (
	"math"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/tenths"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func Between(a, b runstatus.Point, share float64) runstatus.Point {
	return runstatus.Point{X: a.X + share*(b.X-a.X), Y: a.Y + share*(b.Y-a.Y)}
}

func Distance(a, b runstatus.Point) float64 { return math.Hypot(b.X-a.X, b.Y-a.Y) }

func StraightTo(p runstatus.Point) runstatus.LinePoint {
	return runstatus.LinePoint{Point: tenths.Point(p.X, p.Y)}
}

func CurvedTo(p, leaving, arriving runstatus.Point) runstatus.LinePoint {
	return runstatus.LinePoint{Point: tenths.Point(p.X, p.Y), Bend: []runstatus.Point{tenths.Point(leaving.X, leaving.Y), tenths.Point(arriving.X, arriving.Y)}}
}

func Upright(x, from, to float64) []runstatus.LinePoint {
	return []runstatus.LinePoint{StraightTo(runstatus.Point{X: x, Y: from}), StraightTo(runstatus.Point{X: x, Y: to})}
}

func Curved(from, leaving, arriving, to runstatus.Point) []runstatus.LinePoint {
	return []runstatus.LinePoint{StraightTo(from), CurvedTo(to, leaving, arriving)}
}

func Rounded(bends []runstatus.Point, radius float64) []runstatus.LinePoint {
	last := len(bends) - 1
	route := []runstatus.LinePoint{StraightTo(bends[0])}
	for i := 1; i < last; i++ {
		from, bend, to := bends[i-1], bends[i], bends[i+1]
		reach := min(radius, Distance(from, bend)/2, Distance(bend, to)/2)
		if reach == 0 {
			continue
		}
		in, out := Between(bend, from, reach/Distance(from, bend)), Between(bend, to, reach/Distance(bend, to))
		if start := StraightTo(in); start.Point != route[len(route)-1].Point {
			route = append(route, start)
		}
		route = append(route, CurvedTo(out, Between(in, bend, 2.0/3), Between(out, bend, 2.0/3)))
	}
	return append(route, StraightTo(bends[last]))
}

const lengthSteps = 14

func Length(route []runstatus.LinePoint) float64 {
	length, last := 0.0, route[0].Point
	for i, p := range route[1:] {
		from := route[i].Point
		if p.Bend == nil {
			length, last = length+Distance(from, p.Point), p.Point
			continue
		}
		for s := 1; s <= lengthSteps; s++ {
			share := float64(s) / lengthSteps
			a, b, c := Between(from, p.Bend[0], share), Between(p.Bend[0], p.Bend[1], share), Between(p.Bend[1], p.Point, share)
			next := Between(Between(a, b, share), Between(b, c, share), share)
			length, last = length+Distance(last, next), next
		}
	}
	return length
}

func Plain(points ...runstatus.Point) []runstatus.FollowedPoint {
	are := make([]runstatus.FollowedPoint, len(points))
	for i, p := range points {
		are[i].Point = p
	}
	return are
}

func Bent(turn float64, points ...runstatus.Point) []runstatus.FollowedPoint {
	are := Plain(points...)
	for i := 1; i < len(are)-1; i++ {
		are[i].Turn = turn
	}
	return are
}

func Curve(from, to runstatus.Point) []runstatus.FollowedPoint {
	middle := (from.X + to.X) / 2
	are := Plain(from, to)
	are[1].Bend = []runstatus.Point{{X: middle, Y: from.Y}, {X: middle, Y: to.Y}}
	return are
}
