package mainlooplayout

import "math"

var (
	wordsGo      = window{0, 0.12}
	wordsCome    = window{0.82, 0.98}
	corners      = window{0, 0.4}
	cornersPhone = window{0, 0.5}
	row          = window{0.01, 0.46}
	farCorners   = window{0.03, 0.66}
	farAcross    = window{0, 0.7}
	farAlong     = window{0.42, 1}
	farOutwards  = window{0, 0.62}
	rowStandsUp  = window{0.2, 0.44}
	arrowsHold   = window{0, 0.66}
	widens       = window{0.58, 0.8}
	waistForms   = window{0.62, 0.74}
	middleGoes   = window{0.74, 0.8}
	tucksUnder   = window{0, 0.24}
	lightComes   = window{0.76, 1}
	tintsGo      = window{0, 0.26}
	squeeze      = window{0.45, 0.62}
	rests        = window{0.692, 0.8}
)

const (
	springsPast = 0.06
	comeAfter   = 0.02
	noRoom      = 13.0
	arrowFades  = 0.08
	straightens = 0.16
	measured    = 150
	edgeKept    = 2
)

var springDamping = -math.Log(springsPast) / math.Hypot(math.Pi, math.Log(springsPast))

func sprung(p float64) float64 {
	t := max(0, (p-squeeze.from)/(squeeze.to-squeeze.from)) * math.Pi
	k := springDamping / math.Sqrt(1-springDamping*springDamping)
	return 1 - math.Exp(-k*t)*(math.Cos(t)+k*math.Sin(t))*(1-rests.eased(p))
}

func squeezed(from, to, p float64) float64 {
	s := sprung(p)
	past := max(0, s-1) / springsPast
	most := math.Copysign(to*springsPast, to-from)
	return between(from, to, s) + (most-(to-from)*springsPast)*past*past
}

type turning struct {
	room
	rings, hourglass *view
	touches          map[*carried][]float64
	swings           map[*role]float64
}

func newTurning(in room) *turning {
	t := &turning{room: in, rings: asRings(in), hourglass: asHourglass(in), touches: map[*carried][]float64{}, swings: map[*role]float64{}}
	t.swingInside()
	for i := range measured + 1 {
		p := float64(i) / measured
		parts := t.partsAt(p)
		for _, c := range arrows {
			path := t.pathAt(c, parts, p, 1)
			along := path[3].minus(path[0])
			if along.dot(parts[c.to].at.minus(parts[c.from].at)) <= 0 || along.length() < noRoom {
				t.touches[c] = append(t.touches[c], p)
			}
		}
	}
	return t
}

func (t *turning) swingInside() {
	swung := func(p, all float64) map[*role]moving {
		for _, of := range roles {
			t.swings[of] = all
		}
		return t.partsAt(p)
	}
	least := map[*role]float64{}
	for i := range measured + 1 {
		p := float64(i) / measured
		still, whole, height := swung(p, 0), swung(p, 1), between(t.rings.height, t.hourglass.height, t.grown(p))
		for _, of := range roles {
			room, by := still[of].at.y, still[of].at.y-whole[of].at.y
			if by < 0 {
				room, by = height-room, -by
			}
			if room -= still[of].height/2 + edgeKept; by > room {
				least[of] = max(least[of], 1-max(0, room)/by)
			}
		}
	}
	for _, of := range roles {
		t.swings[of] = 1 - least[of]
	}
}

func (t *turning) clear(c *carried, p, reach float64) float64 {
	far := 1.0
	for _, at := range t.touches[c] {
		far = min(far, math.Abs(p-at)/reach)
	}
	return eased(far)
}

func (t *turning) grown(p float64) float64 {
	if t.phone() {
		return cornersPhone.eased(p)
	}
	return corners.eased(p)
}

func (t *turning) centreAt(p float64) spot {
	return t.rings.centre().towards(t.hourglass.centre(), t.grown(p))
}

type moving struct {
	part
	turned float64
}

func (t *turning) partsAt(p float64) map[*role]moving {
	centre, parts := t.centreAt(p), map[*role]moving{}
	from, to := t.rings.parts[sequencer], t.hourglass.parts[sequencer]
	stands := window{squeeze.from, between(squeeze.from, squeeze.to, 0.8)}.eased(p)
	middle := part{role: sequencer, at: centre, width: squeezed(from.width, to.width, p), height: squeezed(from.height, to.height, p)}
	parts[sequencer] = moving{middle, stands}
	gap := between(24, t.hourglass.gapBeside(sequencer, hooks), smooth(window{squeeze.from, rests.to}.share(p)))
	for _, of := range roles {
		if of == sequencer {
			continue
		}
		from, to := t.rings.parts[of], t.hourglass.parts[of]
		turned := corners.eased(p)
		if of.middle {
			turned = rowStandsUp.eased(p)
		}
		is := part{role: of, width: between(from.width, to.width, turned), height: between(from.height, to.height, turned)}
		start, end := from.at.minus(t.rings.centre()), to.at.minus(t.hourglass.centre())
		if of.middle {
			end.x = math.Copysign(middle.width/2+gap+is.width/2, end.x)
		}
		at, swing := t.onItsWay(of, start, end, p)
		is.at = centre.plus(at).plus(spot{0, swing * t.swings[of]})
		parts[of] = moving{is, turned}
	}
	return parts
}

func smooth(t float64) float64 { return t * t * (3 - 2*t) }

func (v *view) gapBeside(a, b *role) float64 {
	return math.Abs(v.parts[b].at.x-v.parts[a].at.x) - (v.parts[a].width+v.parts[b].width)/2
}

func (t *turning) onItsWay(of *role, from, to spot, p float64) (at spot, swing float64) {
	switch {
	case t.phone():
		return t.roundItsRow(of, from, to, p)
	case of.middle:
		return roundTheSequencer(from, to, row.eased(p)), 0
	case of == writer || of == outside:
		far := farCorners.share(p)
		out := math.Sin(math.Pi * farOutwards.share(far))
		return spot{
			between(from.x, to.x, farAcross.eased(far)),
			between(from.y, to.y, farAlong.eased(far)),
		}, math.Copysign(math.Abs(to.y)*0.45*out*out, from.y)
	}
	return from.towards(to, corners.eased(p)), 0
}

func (t *turning) roundItsRow(of *role, from, to spot, p float64) (at spot, swing float64) {
	along, lift := cornersPhone.eased(p), 32.0
	aside := math.Sin(math.Pi * along)
	if of.middle {
		along = row.eased(p)
		aside = math.Sin(math.Pi * along)
		lift = 66 * (2 - aside)
	}
	if from.x > to.x {
		lift = -lift
	}
	return spot{between(from.x, to.x, (1-math.Cos(math.Pi*along))/2), between(from.y, to.y, along)}, lift * aside
}

func roundTheSequencer(from, to spot, along float64) spot {
	turn := math.Mod(to.angle()-from.angle(), 2*math.Pi)
	if turn > 0 {
		turn -= 2 * math.Pi
	}
	return pointing(from.angle()+turn*along, between(from.length(), to.length(), along))
}

type sitting struct{ aside, out float64 }

func (v *view) sits(c *carried, end int) sitting {
	on, other, at := v.parts[c.ends()[end]], v.parts[c.ends()[1-end]], v.arrows[c].path[3*end]
	angle := at.minus(on.at).angle()
	return sitting{halfTurn(angle - other.at.minus(on.at).angle()), at.minus(on.at).length() - on.rim(angle)}
}

func (v *view) leans(c *carried) [2]spot {
	path := v.arrows[c].path
	along := path[3].minus(path[0])
	far := along.dot(along)
	var is [2]spot
	for i := range is {
		at := path[1+i].minus(path[0])
		is[i] = spot{at.dot(along) / far, (at.y*along.x - at.x*along.y) / far}
	}
	return is
}

func (t *turning) pathAt(c *carried, parts map[*role]moving, p, bend float64) curve {
	hold := arrowsHold.eased(p)
	var ends [2]spot
	for i, of := range c.ends() {
		on, other := parts[of], parts[c.ends()[1-i]]
		from, to := t.rings.sits(c, i), t.hourglass.sits(c, i)
		angle := other.at.minus(on.at).angle() + between(from.aside, to.aside, hold)*bend
		ends[i] = on.at.plus(pointing(angle, on.rim(angle)+between(from.out, to.out, hold)))
	}
	along := ends[1].minus(ends[0])
	from, to := t.rings.leans(c), t.hourglass.leans(c)
	path := curve{0: ends[0], 3: ends[1]}
	for i := range from {
		lean := from[i].towards(to[i], hold)
		lean.y *= bend
		path[1+i] = ends[0].plus(spot{along.x*lean.x - along.y*lean.y, along.y*lean.x + along.x*lean.y})
	}
	return path
}

func (t *turning) heldAt(c *carried, parts map[*role]moving, p float64, end int) spot {
	of := c.ends()[end]
	from := t.rings.arrows[c].under[end].minus(t.rings.parts[of].at)
	to := t.hourglass.arrows[c].under[end].minus(t.hourglass.parts[of].at)
	return parts[of].at.plus(from.towards(to, arrowsHold.eased(p)))
}
