package evaluatorlayout

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/routes"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/tenths"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const (
	tickBusX   = stateX + 11
	bendRadius = 7.0
)

func (l *layout) buses() map[string]float64 {
	groupOf, heardElsewhere := map[string]string{}, map[string]bool{}
	for _, g := range l.Groups {
		for _, t := range g.Each {
			if groupOf[t.Key] = t.Key; g.Closed {
				groupOf[t.Key] = foldOf(g.Word)
			}
		}
	}
	for _, g := range l.Groups {
		for _, t := range g.Each {
			for _, e := range t.Evaluators {
				for _, heard := range e.Hears {
					if heard.Place == Status && groupOf[heard.Of] != groupOf[t.Key] {
						heardElsewhere[groupOf[heard.Of]] = true
					}
				}
			}
		}
	}
	buses := map[string]float64{}
	for _, g := range l.Groups {
		for _, t := range g.Each {
			if from := groupOf[t.Key]; heardElsewhere[from] && buses[from] == 0 && (g.Closed || t.Rank != NeededBesides) {
				buses[from] = nextX + busGap + float64(len(buses))*busPitch
			}
		}
	}
	return buses
}

func (l *layout) lines(buses map[string]float64) {
	joined := map[runstatus.Point]bool{}
	joint := func(x, y float64) {
		if at := tenths.Point(x, y); !joined[at] {
			joined[at], l.Joints = true, append(l.Joints, at)
		}
	}
	for _, e := range l.evaluators {
		to := l.marks[l.markOf(e.Key)]
		if l.stacked[e.Key] {
			l.toTheApp(e, to, joint)
			continue
		}
		fold := l.folded[e.Of]
		for _, p := range e.State {
			from := l.marks[l.listedAs(e, p)]
			switch {
			case fold != "":
				from = l.marks[barOf(foldOf(fold))]
			case !l.open[e.Of]:
				from = l.marks[barOf(e.Of)]
			}
			if p.Key != l.Clock.Tick {
				l.line(e, p.Key, from, to, across(from, to), runstatus.Flow{Faint: !l.open[e.Of] || e.Place == Status, Unseen: !l.open[e.Of] && e.Place == Status})
				continue
			}
			tick := l.marks[p.Key]
			upTo := func(turn runstatus.Point) []runstatus.LinePoint {
				return bent(5, rightOf(tick), runstatus.Point{X: tickBusX, Y: tick.Y}, runstatus.Point{X: tickBusX, Y: from.Y}, turn)
			}
			if l.open[e.Of] {
				l.line(e, p.Key, tick, from, upTo(rightOf(from)), runstatus.Flow{Faint: true})
				l.line(e, p.Key, from, to, across(from, to), runstatus.Flow{Faint: true})
				continue
			}
			turn := runstatus.Point{X: tickBusX + busGap, Y: from.Y}
			l.line(e, p.Key, tick, to, append(upTo(turn), curve(turn, leftOf(to))[1]), runstatus.Flow{Faint: true})
			joint(tickBusX, from.Y)
		}
		for _, heard := range e.Hears {
			from := l.marks[l.markOf(heard.Key)]
			switch {
			case heard.Place != Status:
				l.line(e, heard.Key, from, to, across(from, to), runstatus.Flow{Unseen: fold != ""})
			case fold != "" && fold == l.folded[heard.Of]:
				l.line(e, heard.Key, from, to, curve(runstatus.Point{X: from.X, Y: from.Y}, runstatus.Point{X: to.X, Y: to.Y}), runstatus.Flow{Unseen: true})
			default:
				bus, ofItsOwn := buses[heard.Of]
				if group := l.folded[heard.Of]; group != "" {
					bus, ofItsOwn = buses[foldOf(group)]
				}
				if !ofItsOwn {
					bus = besideX
				}
				l.line(e, heard.Key, from, to, bent(min(5, l.sizes.row/3), rightOf(from), runstatus.Point{X: bus, Y: from.Y}, runstatus.Point{X: bus, Y: to.Y}, leftOf(to)), runstatus.Flow{})
				joint(bus, to.Y)
			}
		}
	}
	for _, g := range l.Groups {
		if g.Closed {
			fold, first := l.marks[foldOf(g.Word)], l.marks[g.Each[0].Key]
			end := runstatus.Point{X: first.X - 6, Y: fold.Y}
			l.Lines = append(l.Lines, runstatus.Flow{From: fold.Key, Points: []runstatus.LinePoint{routes.StraightTo(rightOf(fold)), routes.StraightTo(end)}})
		}
	}
	disc := l.marks[l.App.Key]
	shows := l.marks[l.App.Shows.Key]
	l.join(l.App.Key, l.App.Shows.Key, shows, disc, routes.Upright(shows.X, shows.Y-shows.Height/2, disc.Y+disc.Height/2), runstatus.Flow{})
	for _, end := range l.App.Ends {
		from, to := l.marks[end.Hears.Key], l.marks[end.Key]
		l.join(end.Key, end.Hears.Key, from, to, across(from, to), runstatus.Flow{})
	}
	for _, f := range l.Lines {
		l.lengths = append(l.lengths, routes.Length(f.Points))
	}
}

func (l *layout) toTheApp(e *Evaluator, to runstatus.Mark, joint func(x, y float64)) {
	lane := l.appX + 24
	if slices.ContainsFunc(e.Hears, func(heard *Evaluator) bool { return l.stacked[heard.Key] && heard.Place == Status }) {
		lane += 8
	}
	for _, p := range e.State {
		if p.Key == l.Clock.Tick {
			tick, x := l.marks[p.Key], l.appX+44
			l.line(e, p.Key, tick, to, bent(bendRadius, rightOf(tick), runstatus.Point{X: x, Y: tick.Y}, runstatus.Point{X: x, Y: to.Y}, leftOf(to)), runstatus.Flow{})
			continue
		}
		from := l.marks[p.Key+heardBy+e.Key]
		l.line(e, p.Key, from, to, routes.Upright(from.X, from.Y, to.Y+to.Height/2), runstatus.Flow{})
	}
	for _, heard := range e.Hears {
		from := l.marks[l.markOf(heard.Key)]
		if l.stacked[heard.Key] {
			l.line(e, heard.Key, from, to, routes.Upright(from.X, from.Y-from.Height/2, to.Y+to.Height/2), runstatus.Flow{})
			continue
		}
		l.line(e, heard.Key, from, to, bent(bendRadius, rightOf(from), runstatus.Point{X: lane, Y: from.Y}, runstatus.Point{X: lane, Y: to.Y}, leftOf(to)), runstatus.Flow{})
		if l.folded[heard.Of] == "" {
			joint(lane, from.Y)
		}
	}
}

func (l *Laid) markOf(key string) string {
	if of, ok := l.standsFor[key]; ok {
		return of
	}
	return key
}

func (l *layout) line(e *Evaluator, heard string, from, to runstatus.Mark, route []runstatus.LinePoint, f runstatus.Flow) {
	if from.Key != to.Key {
		l.join(e.Key, heard, from, to, route, f)
	}
}

func (l *layout) join(listener, heard string, from, to runstatus.Mark, route []runstatus.LinePoint, f runstatus.Flow) {
	between := [2]string{from.Key, to.Key}
	at, drawn := l.between[between]
	if !drawn {
		f.From, f.To, f.Points = from.Key, to.Key, route
		at = len(l.Lines)
		l.between[between], l.Lines = at, append(l.Lines, f)
	}
	way := [2]string{listener, heard}
	l.along[way] = append(l.along[way], at)
}

func right(m runstatus.Mark) float64 { return m.X + m.Width/2 }

func rightOf(m runstatus.Mark) runstatus.Point { return runstatus.Point{X: right(m), Y: m.Y} }

func leftOf(m runstatus.Mark) runstatus.Point {
	return runstatus.Point{X: m.X - m.Width/2, Y: m.Y}
}

func across(from, to runstatus.Mark) []runstatus.LinePoint { return curve(rightOf(from), leftOf(to)) }

func curve(from, to runstatus.Point) []runstatus.LinePoint {
	middle := (from.X + to.X) / 2
	return routes.Curved(from, runstatus.Point{X: middle, Y: from.Y}, runstatus.Point{X: middle, Y: to.Y}, to)
}

func bent(radius float64, bends ...runstatus.Point) []runstatus.LinePoint {
	return routes.Rounded(bends, radius)
}
