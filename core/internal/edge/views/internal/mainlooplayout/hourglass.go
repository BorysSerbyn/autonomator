package mainlooplayout

const alongTheBend = 0.16

type hourglass struct {
	*view
	room
	centre       spot
	half         spot
	waist        float64
	turns        spot
	thick, clear float64
}

func (h *hourglass) put(x, y float64) spot { return h.centre.plus(spot{x, y}) }

func (h *hourglass) bends(x, y float64) spot {
	return h.put(x*between(h.turns.x, h.half.x, alongTheBend), y*between(h.turns.y, h.half.y, alongTheBend))
}

func asHourglass(in room) *view {
	h := &hourglass{view: &view{parts: map[*role]part{}, arrows: map[*carried]arrow{}, across: map[*carried][6]held{}}, room: in}
	is := map[*role]part{}
	for _, of := range roles {
		is[of] = in.inHourglass(of)
	}
	gap := 50.0
	if in.phone() {
		gap = byNarrow(in, 28, 34)
		h.half = spot{in.width/2 - max(is[outside].width, is[dispatcher].width)/2 - 6, clamped(218, 236, (in.height-560)/120)}
	} else {
		h.half = spot{min(290, in.width/2-is[outside].width/2-12), max(238, min(280, (in.height-100)/2))}
	}
	h.thick, h.clear = byRoom(in, 17, 30), byRoom(in, 6, 10)
	h.waist = is[sequencer].width/2 + gap
	h.turns = spot{h.waist + byRoom(in, 12, 22), byRoom(in, 5, 9)}
	reach := h.half.y + is[state].height/2 + 18
	h.centre = spot{in.middle(), max(reach, in.height/2)}
	h.view.height = max(in.height, h.centre.y+reach)
	for of, at := range map[*role]spot{
		state: {-h.half.x, -h.half.y}, writer: {h.half.x, -h.half.y}, outside: {-h.half.x, h.half.y}, dispatcher: {h.half.x, h.half.y},
		streams: {-h.waist - is[streams].width/2, 0}, sequencer: {}, hooks: {h.waist + is[hooks].width/2, 0},
	} {
		h.view.put(is[of], h.centre.plus(at))
	}
	h.light = circle{h.put(h.half.x*0.3, -h.half.y), byRoom(in, 25, 44)}
	h.sides()
	h.row()
	h.crossing()
	h.labels(gap)
	h.sources()
	return h.view
}

func (h *hourglass) onTheSlope(y float64) float64 {
	return between(h.turns.x, h.half.x, (y-h.turns.y)/(h.half.y-h.turns.y))
}

func (h *hourglass) near() float64 { return h.parts[streams].height/2 + h.clear }
func (h *hourglass) far() float64  { return h.half.y - h.parts[state].height/2 - h.clear }

func (h *hourglass) sides() {
	for _, c := range []*carried{writes, acts} {
		from, to := h.parts[c.from], h.parts[c.to]
		h.goes(c, straight(from.at.plus(spot{-from.width/2 - h.clear, 0}), to.at.plus(spot{to.width/2 + h.clear, 0})))
	}
	h.along(writes, h.put(0.55*h.half.x, -h.half.y), h.put(-0.2*h.half.x, -h.half.y))
	h.along(acts, h.put(h.half.x, h.half.y), h.put(-h.half.x, h.half.y))
	near, far := h.near(), h.far()
	slope := func(x, y, from, to float64) curve {
		return straight(h.put(x*h.onTheSlope(from), y*from), h.put(x*h.onTheSlope(to), y*to))
	}
	h.leans(stateChanges, slope(-1, -1, far, near), h.parts[state].at, h.bends(-1, -1))
	h.leans(events, slope(-1, 1, far, near), h.parts[outside].at, h.bends(-1, 1))
	h.leans(mutations, slope(1, -1, near, far), h.bends(1, -1), h.parts[writer].at)
	h.leans(jobs, slope(1, 1, near, far), h.bends(1, 1), h.parts[dispatcher].at)
}

func (h *hourglass) along(c *carried, from, to spot) {
	a := h.arrows[c]
	a.under, a.along = [2]spot{h.parts[c.from].at, h.parts[c.to].at}, [2]spot{from, to}
	h.arrows[c] = a
}

func (h *hourglass) leans(c *carried, path curve, from, to spot) {
	h.goes(c, path)
	a := h.arrows[c]
	a.under = [2]spot{from, to}
	h.arrows[c] = a
}

func (h *hourglass) row() {
	shy := byRoom(h.room, 5, 8)
	knot := h.parts[sequencer].width / 2
	h.leans(toSequencer, straight(h.put(shy-h.waist, 0), h.put(-knot-shy, 0)), h.parts[streams].at, h.centre)
	h.leans(toHooks, straight(h.put(knot+shy, 0), h.put(h.waist-shy, 0)), h.centre, h.parts[hooks].at)
}

func (h *hourglass) crossing() {
	const inside = 24
	for c, y := range map[*carried]float64{events: 1, stateChanges: -1} {
		for i, at := range [6]spot{
			h.bends(-1, y), h.put(-h.turns.x, y*h.turns.y), h.put(inside-h.turns.x, y*h.turns.y*0.8),
			h.put(h.turns.x-inside, -y*h.turns.y*0.8), h.put(h.turns.x, -y*h.turns.y), h.bends(1, -y),
		} {
			by := streams
			if i > 2 {
				by = hooks
			}
			path := h.across[c]
			path[i] = held{by, at.minus(h.parts[by].at)}
			h.across[c] = path
		}
	}
}

func (h *hourglass) labels(gap float64) {
	size := byRoom(h.room, 11.5, 12.5)
	down := between(h.near(), h.far(), byRoom(h.room, 0.5, 0.52))
	out := h.onTheSlope(down) + h.thick/2 + byRoom(h.room, 5, 9)
	if h.phone() {
		h.labelled(stateChanges, "state", h.put(-out, -down-7), size, 1)
		h.labelled(stateChanges, "changes", h.put(-out, -down+7), size, 1)
	} else {
		h.label(stateChanges, h.put(-out, -down), size, 1)
	}
	h.label(events, h.put(-out, down), size, 1)
	h.label(mutations, h.put(out, -down), min(size, size*(h.middle()-out-3)/bold.width(mutations.name, size)), 0)
	h.label(jobs, h.put(out, down), size, 0)
	for _, c := range []*carried{toSequencer, toHooks} {
		fits := 11.0
		if !h.phone() {
			fits = min(size, 12*(gap-3)/bold.width(c.name, 12))
		}
		h.label(c, h.arrows[c].path.at(0.5).plus(spot{0, byRoom(h.room, -36, -24)}), fits, 0.5)
	}
}

func (h *hourglass) sources() {
	above, below := mutationSources.listed(2, 13, 24, 10, 25, pale(toneWriter)), jobSources.listed(1, 13, 24, 10, 25, pale(toneDispatcher))
	if h.phone() {
		above, below = mutationSources.listed(1, 12, 20, 10, 21, pale(toneWriter)), jobSources.listed(1, 12, 20, 10, 21, pale(toneDispatcher))
	}
	top := h.half.y - h.thick/2 - byRoom(h.room, 24, 40)
	h.list(above, h.put(0, -top))
	h.list(below, h.put(0, top-below.height()-byRoom(h.room, 2, 0)))
}
