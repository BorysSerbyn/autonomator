package mainlooplayout

import "math"

const (
	ringsApart  = 0.52
	tintedRings = 0.32
	labelAway   = 24.0
	ringsSpread = 13.0
)

type rings struct {
	*view
	room
	centre        spot
	radius, apart float64
	inner, outer  circle
}

func (r *rings) put(along, across float64) spot {
	if r.phone() {
		return r.centre.plus(spot{across, along})
	}
	return r.centre.plus(spot{along, -across})
}

func asRings(in room) *view {
	lean := byRoom(in, 0.74, 0.68)
	r := &rings{view: &view{parts: map[*role]part{}, arrows: map[*carried]arrow{}}, room: in}
	if in.phone() {
		r.radius = min(152, (in.width-36)/2, (in.width/2-70)/math.Sin(lean))
		r.apart = r.radius * ringsApart
		r.centre = spot{in.middle(), max(r.apart+r.radius+26, in.height/2)}
		r.view.height = max(in.height, r.centre.y+r.apart+r.radius+26)
	} else {
		r.radius = min(262, (in.width-196)/2/(ringsApart+math.Cos(lean)), max(172, (in.height-100)/2.05))
		r.apart = r.radius * ringsApart
		r.centre = spot{in.middle(), max(r.radius+34, in.height/2)}
		r.view.height = max(in.height, r.centre.y+r.radius+34)
	}
	r.inner, r.outer = circle{r.put(-r.apart, 0), r.radius}, circle{r.put(r.apart, 0), r.radius}
	side, up := r.apart+r.radius*math.Cos(lean), r.radius*math.Sin(lean)
	reach := math.Sqrt(r.radius*r.radius - r.apart*r.apart)
	for of, at := range map[*role]spot{
		streams: r.put(0, reach), sequencer: r.put(0, 0), hooks: r.put(0, -reach),
		writer: r.put(-side, -up), state: r.put(-side, up), dispatcher: r.put(side, -up), outside: r.put(side, up),
	} {
		r.view.put(in.inRings(of), at)
	}
	r.tint(r.inner, r.put(0, -reach), r.put(0, reach), toneWriter, toneState, -1)
	r.tint(r.outer, r.put(0, -reach), r.put(0, reach), toneDispatcher, toneOutside, 1)
	r.around()
	r.through()
	r.labels()
	r.sources(side)
	return r.view
}

func (r *rings) tint(of circle, from, to spot, tone, turns string, way float64) {
	const pieces = 4
	start, end := of.angles(to, from, way)
	path := []spot{of.at(start)}
	for i := range pieces {
		piece := of.arc(between(start, end, float64(i)/pieces), between(start, end, float64(i+1)/pieces))
		path = append(path, piece[1:]...)
	}
	r.tints = append(r.tints, tint{path: path, from: pale(tone), to: pale(turns), along: [2]spot{from, to}})
}

func (r *rings) around() {
	gap := byRoom(r.room, 6, 9)
	for _, c := range []*carried{mutations, writes, stateChanges} {
		r.goes(c, r.inner.arcBetween(r.parts[c.from], r.parts[c.to], 1, gap))
	}
	for _, c := range []*carried{jobs, acts, events} {
		r.goes(c, r.outer.arcBetween(r.parts[c.from], r.parts[c.to], -1, gap))
	}
}

func (v *view) goes(c *carried, path curve) {
	v.arrows[c] = arrow{path: path, under: [2]spot{path[0], path[3]}, along: [2]spot{path[0], path[3]}}
}

func (r *rings) through() {
	for _, c := range []*carried{toSequencer, toHooks} {
		from, to := r.parts[c.from], r.parts[c.to]
		if r.phone() {
			r.goes(c, straight(spot{from.at.x - from.width/2 - 6, from.at.y}, spot{to.at.x + to.width/2 + 6, to.at.y}))
		} else {
			r.goes(c, straight(spot{from.at.x, from.at.y + from.height/2 + 10}, spot{to.at.x, to.at.y - to.height/2 - 10}))
		}
	}
}

func (r *rings) middleOf(c *carried) spot { return r.arrows[c].path.at(0.5) }

func (r *rings) labels() {
	if !r.phone() {
		for _, c := range []*carried{mutations, stateChanges, jobs, events} {
			of, align := r.inner, 1.0
			if c == jobs || c == events {
				of, align = r.outer, 0
			}
			at := r.middleOf(c)
			away := at.minus(of.centre)
			r.label(c, at.plus(away.times(labelAway/away.length())), 12.5, align)
		}
		for _, c := range []*carried{toSequencer, toHooks} {
			r.pill(c, r.middleOf(c))
		}
		return
	}
	const size = 11.5
	r.label(mutations, r.middleOf(mutations).plus(spot{14, 48}), size, 0)
	r.label(stateChanges, r.middleOf(stateChanges).plus(spot{-14, 48}), size, 1)
	r.label(jobs, r.middleOf(jobs).plus(spot{14, -40}), size, 0)
	r.label(events, r.middleOf(events).plus(spot{-14, -40}), size, 1)
	for _, c := range []*carried{toSequencer, toHooks} {
		gap := r.parts[c.from].at.x - r.parts[c.from].width/2 - r.parts[c.to].at.x - r.parts[c.to].width/2
		r.label(c, r.middleOf(c).plus(spot{0, -15}), min(size, size*(gap-4)/bold.width(c.name, size)), 0.5)
	}
}

func (r *rings) sources(side float64) {
	columns, size, pitch := 1, 13.0, clamped(23, 28, (r.radius-190)/60)
	along := (r.parts[sequencer].width/2 + r.apart + r.radius - 14) / 2
	if r.phone() {
		columns, size, pitch = 2, 12, 21
		along = (side-r.parts[writer].height/2)/2 + 16
	}
	above, below := mutationSources.listed(columns, size, pitch, 8, 25, tonePaper), jobSources.listed(1, size, pitch, 8, 25, tonePaper)
	above.spread, below.spread = ringsSpread, ringsSpread
	r.list(above, r.put(-along, 0).plus(spot{0, 5 - above.tall()/2}))
	r.list(below, r.put(along, 0).plus(spot{0, 5 - below.tall()/2}))
}

func (l listed) tall() float64 { return 24 + float64(len(l.columns[0]))*l.pitch }
