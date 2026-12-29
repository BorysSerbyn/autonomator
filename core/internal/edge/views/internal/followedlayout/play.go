package followedlayout

import (
	"cmp"
	"maps"
	"math"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const (
	perPoint                 = 1.2
	shortestWay, longestWay  = 220.0, 850.0
	toWorkOut, toWorkOutMany = 150.0, 60.0
	undrawn                  = 110.0
	fromWithin               = 20.0
	beforeTheFirst           = 120.0
	afterTheLast             = 420.0
	fillsFor, linesFadeFor   = 700.0, 600.0
)

var pace = runstatus.FollowedPace{Slides: 460, Settles: 380, Steps: 190, Passes: 1500, Rings: 500, Turns: 420, Glows: 700, Waiting: 3}

type light struct {
	from, to float64
	brings   []*Evaluator
}

type played struct {
	*layout
	change *Change
	lights map[*line]*light
	first  map[*Evaluator]float64
	done   map[*Evaluator]float64
	ends   map[string]float64
	came   map[string]float64
}

func (l *layout) played(c *Change) *played {
	p := &played{layout: l, change: c, lights: map[*line]*light{}, first: map[*Evaluator]float64{}, done: map[*Evaluator]float64{}, ends: map[string]float64{}, came: map[string]float64{}}
	ran := p.inTurn()
	for _, e := range ran {
		p.runs(e)
	}
	for _, end := range l.Ends {
		p.reaches(end, ran)
	}
	for _, is := range l.lines {
		if is.after && p.done[is.brings[0]] > 0 && c.worksOut(is.brings[0]) {
			p.light(is, p.done[is.brings[0]], is.brings[0])
		}
	}
	for _, is := range l.lines {
		if is.Dashed && c.Because != "" {
			p.causes(is)
		}
	}
	return p
}

func (p *played) causes(is *line) {
	arrives := 0.0
	for word, reached := range p.ends {
		if p.layout.ends[word] == is.To {
			arrives = reached
		}
	}
	p.lights[is] = &light{from: arrives - takes(is), to: arrives}
}

func takes(is *line) float64 { return min(longestWay, max(shortestWay, is.length*perPoint)) }

func (p *played) inTurn() []*Evaluator {
	var ran []*Evaluator
	for _, e := range p.Each {
		if _, did := p.change.Ran[e.Name]; did {
			ran = append(ran, e)
		}
	}
	slices.SortStableFunc(ran, func(a, b *Evaluator) int { return cmp.Compare(a.Step, b.Step) })
	return ran
}

func (p *played) light(is *line, leaves float64, brings *Evaluator) (arrives float64) {
	arrives = leaves + takes(is)
	was := p.lights[is]
	if was == nil {
		was = &light{from: leaves, to: arrives}
		p.lights[is] = was
	} else if leaves < was.from {
		was.from, was.to = leaves, arrives
	}
	if brings != nil {
		was.brings = append(was.brings, brings)
	}
	return arrives
}

func (p *played) lineBetween(from, to *mark) *line {
	if from == nil || to == nil {
		return nil
	}
	return p.between[[2]string{from.Key, to.Key}]
}

func (p *played) runs(e *Evaluator) {
	at, first, last := p.holds[e], math.Inf(1), 0.0
	arrives := func(when float64) { first, last = min(first, when), max(last, when) }
	comes := func(from *mark, leaves float64, brings *Evaluator) {
		switch way := p.lineBetween(from, at); {
		case way != nil:
			arrives(p.light(way, leaves, brings))
		case from == nil || at == nil:
			arrives(leaves + undrawn)
		default:
			arrives(leaves + fromWithin)
		}
	}
	for _, piece := range e.State {
		if slices.Contains(p.change.Of, piece) {
			comes(p.source(piece, e), 0, nil)
		}
	}
	for _, heard := range e.Hears {
		if done, ran := p.done[heard]; ran && p.change.worksOut(heard) {
			comes(p.holds[heard], done, heard)
		}
	}
	if math.IsInf(first, 1) {
		first = 0
	}
	p.first[e], p.done[e] = first, last+timeToWorkOut(at)
}

func timeToWorkOut(at *mark) float64 {
	switch {
	case at == nil:
		return 40
	case at.Kind == status:
		return 0
	case at.many:
		return toWorkOutMany
	}
	return toWorkOut
}

func (p *played) reaches(end End, ran []*Evaluator) {
	reached, came := p.change.Through[end.Word]
	if !came {
		return
	}
	if !reached {
		for _, e := range ran {
			if end.Led[e.Name] {
				p.came[end.Word] = max(p.came[end.Word], p.done[e])
			}
		}
		return
	}
	leaves := p.done[end.Shows]
	if _, showed := p.done[end.Shows]; !showed {
		leaves = p.done[end.Reached]
	}
	last := leaves
	for _, is := range p.lines {
		if from := p.holds[end.Shows]; !is.after && from != nil && is.From == from.Key && (is.To == p.layout.ends[end.Word] || p.isFor(is)) {
			last = max(last, p.light(is, leaves, end.Shows))
		}
	}
	p.ends[end.Word], p.came[end.Word] = last, last
}

func (p *played) isFor(is *line) bool {
	return slices.ContainsFunc(is.forOnly, p.change.worksOut) || slices.ContainsFunc(is.forPieces, func(piece string) bool { return slices.Contains(p.change.Of, piece) })
}

func (p *played) lit() (state []string) {
	for _, m := range p.marks {
		if len(m.pieces) > 0 && m.Kind != box && slices.ContainsFunc(m.pieces, func(piece string) bool { return slices.Contains(p.change.Of, piece) }) {
			state = append(state, m.Key)
		}
	}
	return state
}

func carriesHealth(e *Evaluator) bool {
	return e.Part == engine.TheStatus || e.Part == engine.WithTheRemotes || e.Part == engine.ShowsTheWatch
}

type fill struct {
	key      string
	from, to float64
	new      bool
}

func (p *played) fills() (fills []fill) {
	for _, m := range p.marks {
		if m.Kind != evaluator && m.Kind != endOfAll || len(m.evaluators) == 0 {
			continue
		}
		is := fill{key: m.Key, from: math.Inf(1)}
		for _, e := range m.evaluators {
			if done, ran := p.done[e]; ran {
				is.from, is.to, is.new = min(is.from, p.first[e]), max(is.to, done), is.new || p.change.worksOut(e)
			}
		}
		if !math.IsInf(is.from, 1) && (m.Kind == evaluator || !is.new) {
			fills = append(fills, is)
		}
	}
	return fills
}

func (p *played) arrivals() map[string]float64 {
	at := map[string]float64{}
	for _, m := range p.marks {
		if m.Kind == status || m.Kind == app {
			for _, e := range m.evaluators {
				if done, ran := p.done[e]; ran {
					at[m.Key] = max(at[m.Key], done)
				}
			}
		}
	}
	for word, reached := range p.ends {
		if key := p.layout.ends[word]; key != "" {
			at[key] = reached
			if word == engine.EndStatus && p.named[theCircle] != nil {
				at[theCircle] = reached
			}
		}
	}
	for is, light := range p.lights {
		if m := p.named[is.To]; m != nil && (m.Kind == told || m.Kind == reached) {
			at[m.Key] = light.to
		}
	}
	for _, m := range p.marks {
		if m.with != nil {
			if when, came := at[m.with.Key]; came {
				at[m.Key] = when
			}
		}
	}
	return at
}

func (p *played) play() runstatus.FollowedPlay {
	state, fills, arrivals := p.lit(), p.fills(), p.arrivals()
	starts, last := math.Inf(1), 0.0
	seen := func(from, to float64) { starts, last = min(starts, from), max(last, to) }
	if len(state) > 0 {
		seen(0, 0)
	}
	for _, light := range p.lights {
		seen(light.from, light.to)
	}
	for _, f := range fills {
		seen(f.from, f.to)
	}
	for _, when := range arrivals {
		seen(when, when)
	}
	if math.IsInf(starts, 1) {
		starts = 0
		for _, when := range p.came {
			last = max(last, when)
		}
	}
	starts = max(min(0, starts), starts-beforeTheFirst)
	when := func(t float64) int { return int(math.Round(max(0, min(t, last)-starts))) }
	is := runstatus.FollowedPlay{Took: when(last) + afterTheLast, State: state, Begins: when(0)}
	turns, steps := map[int]bool{0: true, is.Begins: true}, map[int]bool{0: true, is.Begins: true}
	for at, way := range p.lines {
		lit := p.lights[way]
		if lit == nil {
			continue
		}
		drawn := runstatus.FollowedLight{Line: at, From: when(lit.from), To: when(lit.to)}
		for _, e := range lit.brings {
			if carriesHealth(e) {
				drawn.Health = worse(drawn.Health, cmp.Or(p.change.Ran[e.Name].Health, runstatus.HealthNone))
			}
		}
		if p.change.Quiet {
			drawn.Fades = drawn.To + linesFadeFor
		} else if way.Unseen {
			drawn.Fades = drawn.To
		}
		turns[drawn.To], steps[drawn.From], steps[drawn.To] = true, true, true
		is.Lights = append(is.Lights, drawn)
	}
	for _, f := range fills {
		drawn := runstatus.FollowedFill{Mark: f.key, From: when(f.from), To: when(f.to), New: f.new}
		if p.change.Quiet {
			drawn.Fades = drawn.To + fillsFor
		}
		turns[drawn.From], turns[drawn.To], steps[drawn.To] = true, true, true
		is.Fills = append(is.Fills, drawn)
	}
	for _, key := range slices.Sorted(maps.Keys(arrivals)) {
		at := when(arrivals[key])
		turns[at] = true
		is.Reach = append(is.Reach, runstatus.FollowedArrival{Key: key, At: at})
	}
	is.Graphs = cameInto(p.change, func(word string) int {
		turns[when(p.came[word])] = true
		return when(p.came[word])
	})
	is.Turns, is.Steps = slices.Sorted(maps.Keys(turns)), slices.Sorted(maps.Keys(steps))
	for _, all := range [][]int{is.Turns, is.Steps} {
		is.Took = max(is.Took, all[len(all)-1])
	}
	return is
}

func worse(a, b runstatus.Health) runstatus.Health {
	if slices.Index(healthsByWorst, b) > slices.Index(healthsByWorst, a) {
		return b
	}
	return a
}

func cameInto(c *Change, at func(word string) int) (into []runstatus.FollowedArrival) {
	if c.Quiet {
		return nil
	}
	for _, g := range graphs[1:] {
		if reached, came := c.Through[g.word]; came {
			into = append(into, runstatus.FollowedArrival{Key: g.word, At: at(g.word), Same: !reached})
		}
	}
	return into
}
