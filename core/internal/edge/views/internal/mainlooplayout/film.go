package mainlooplayout

import (
	"math"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const (
	moments = 121
	foot    = 50
)

func Draw(asked runstatus.FollowedAsked) *runstatus.MainLoop {
	in := room{float64(asked.Width), float64(asked.Height) - foot}
	t := newTurning(in)
	light := t.hourglass.light
	f := &film{turning: t, is: &runstatus.MainLoop{
		Asked:   asked,
		Foot:    foot,
		Views:   []runstatus.GraphKind{{Title: "Rings view", Icon: edge.IconRings}, {Title: "Hourglass view", Icon: edge.IconHourglass}},
		Says:    says,
		Light:   runstatus.MainLoopLight{X: hundredths(light.centre.x), Y: hundredths(light.centre.y), Radius: light.radius, Does: "Click to open Relies on"},
		Pace:    runstatus.MainLoopPace{Takes: 1500, Ramp: 600, Starts: 0.2, Smooths: 80, Longest: 50, Fades: 200, Pulses: 800, Dims: 0.7},
		Tones:   tones,
		Veil:    0.5,
		Outline: 1.2,
		Tip:     tip,
	}}
	for f.moment = range moments {
		f.take(float64(f.moment) / (moments - 1))
	}
	f.is.Shapes = slices.DeleteFunc(f.is.Shapes, func(s runstatus.MainLoopShape) bool { return len(s.Opacity) == 1 && s.Opacity[0] == 0 })
	return f.is
}

const says = "The main loop. Streams give their events to the sequencer, which hands them on in order to the hooks. " +
	"Mutations, which come from sensors, controllers, commands, runs and streams, go to the writer, which changes the state one at a time, and a state change is an event. " +
	"Jobs, which come from automators, actuators and reporters, go to the dispatcher, which gives each its turn to act on the outside, and what happens outside is an event too."

type film struct {
	*turning
	is                           *runstatus.MainLoop
	moment                       int
	tints, bands, arrows, shapes int
}

func next[Of any](all *[]Of, at *int) *Of {
	if *at == len(*all) {
		*all = append(*all, *new(Of))
	}
	*at++
	return &(*all)[*at-1]
}

func (f *film) keep(track *runstatus.Track, value float64) {
	value = hundredths(value)
	if len(*track) == 1 {
		if (*track)[0] == value {
			return
		}
		*track = slices.Repeat(*track, f.moment)
	}
	*track = append(*track, value)
}

func hundredths(v float64) float64 { return math.Round(v*100) / 100 }

func (f *film) take(p float64) {
	f.tints, f.bands, f.arrows, f.shapes = 0, 0, 0, 0
	f.keep(&f.is.Height, between(f.rings.height, f.hourglass.height, f.grown(p)))
	f.keep(&f.is.Light.Opacity, lightComes.share(p))
	for _, is := range f.rings.tints {
		f.line(next(&f.is.Tints, &f.tints), is.path, is.along, stroke{from: is.from, to: is.to, ends: 1, opacity: tintedRings * (1 - tintsGo.eased(p))})
	}
	parts := f.partsAt(p)
	paths := map[*carried]curve{}
	for _, c := range arrows {
		paths[c] = f.pathAt(c, parts, p, f.clear(c, p, straightens))
	}
	f.takeBands(p, parts, paths)
	for _, c := range arrows {
		path, both := paths[c], c == toSequencer || c == toHooks
		from, to := c.tones()
		f.line(next(&f.is.Arrows, &f.arrows), path[:], [2]spot{path[0], path[3]}, stroke{from: from, to: to, ends: 1, width: byRoom(f.room, 2.4, 3), both: both, opacity: f.clear(c, p, arrowFades)})
	}
	for _, of := range roles {
		f.takePart(parts[of])
	}
	f.takeWords(f.rings.words, func(float64) float64 { return 1 - wordsGo.eased(p) })
	f.takeWords(f.hourglass.words, func(share float64) float64 {
		after := share * comeAfter
		return window{wordsCome.from + after, wordsCome.to + after}.eased(p)
	})
}

type stroke struct {
	from, to     string
	starts, ends float64
	width        float64
	opacity      float64
	both         bool
}

func (f *film) line(l *runstatus.MainLoopLine, path []spot, along [2]spot, s stroke) {
	l.From, l.To, l.Both = s.from, s.to, s.both
	f.keepPath(&l.Path, path)
	f.keepPath(&l.Along, along[:])
	f.keep(&l.Starts, s.starts)
	f.keep(&l.Ends, s.ends)
	f.keep(&l.Opacity, s.opacity)
	if s.width > 0 {
		f.keep(&l.Width, s.width)
	}
}

func (f *film) keepPath(points *[]runstatus.MainLoopPoint, path []spot) {
	for i, at := range path {
		if i == len(*points) {
			*points = append(*points, runstatus.MainLoopPoint{})
		}
		f.keep(&(*points)[i].X, at.x)
		f.keep(&(*points)[i].Y, at.y)
	}
}

type crossing struct {
	into, out *carried
	from, to  string
	between   [2]*role
}

var crossings = []crossing{
	{events, mutations, toneOutside, toneWriter, [2]*role{outside, writer}},
	{stateChanges, jobs, toneState, toneDispatcher, [2]*role{state, dispatcher}},
}

func (f *film) takeBands(p float64, parts map[*role]moving, paths map[*carried]curve) {
	wide, tucked := widens.eased(p), tucksUnder.eased(p)
	width := between(byRoom(f.room, 11, 15), byRoom(f.room, 17, 30), wide)
	band := func(c *carried, along [2]spot, s stroke) {
		path := paths[c]
		var under [2]spot
		for i, end := range []spot{path[0], path[3]} {
			under[i] = end.towards(parts[c.ends()[i]].at.towards(f.heldAt(c, parts, p, i), wide), tucked)
		}
		whole := slices.Concat([]spot{under[0]}, straightTo(under[0], path[0]), path[1:], straightTo(path[3], under[1]))
		s.from, s.to, s.width = veil(s.from), veil(s.to), width
		f.line(next(&f.is.Bands, &f.bands), whole, along, s)
	}
	for _, c := range []*carried{writes, acts} {
		from, to := c.tones()
		rest := f.hourglass.arrows[c].along
		band(c, [2]spot{paths[c][0].towards(rest[0], wide), paths[c][3].towards(rest[1], wide)}, stroke{from: from, to: to, ends: 1, opacity: 1})
	}
	for _, c := range []*carried{toSequencer, toHooks} {
		band(c, [2]spot{paths[c][0], paths[c][3]}, stroke{from: toneMiddle, to: toneMiddle, ends: 1, opacity: 1 - middleGoes.share(p)})
	}
	for _, x := range crossings {
		along := [2]spot{parts[x.between[0]].at, parts[x.between[1]].at}
		band(x.into, along, stroke{from: x.from, to: x.to, ends: wide, opacity: 1})
		band(x.out, along, stroke{from: x.from, to: x.to, starts: 1 - wide, ends: 1, opacity: 1})
		var at [6]spot
		for i, by := range f.hourglass.across[x.into] {
			at[i] = parts[by.by].at.plus(by.at)
		}
		in, out := bent(at[0], at[1], at[2]), bent(at[3], at[4], at[5])
		f.line(next(&f.is.Bands, &f.bands), slices.Concat(in[:], straightTo(at[2], at[3]), out[1:]), along, stroke{from: veil(x.from), to: veil(x.to), ends: 1, width: width, opacity: waistForms.eased(p)})
	}
}

func straightTo(from, to spot) []spot {
	line := straight(from, to)
	return line[1:]
}

func (f *film) box(p part, tone, outline string, radius float64) {
	s := next(&f.is.Shapes, &f.shapes)
	if s.Box == nil {
		s.Box = &runstatus.MainLoopBox{Tone: tone, Outline: outline}
	}
	f.keep(&s.Box.X, p.at.x)
	f.keep(&s.Box.Y, p.at.y)
	f.keep(&s.Box.Width, p.width)
	f.keep(&s.Box.Height, p.height)
	f.keep(&s.Box.Radius, radius)
	f.keep(&s.Opacity, 1)
}

func (f *film) text(text, tone string, bold bool, at spot, size, align, opacity float64) {
	s := next(&f.is.Shapes, &f.shapes)
	if s.Text == nil {
		s.Text = &runstatus.MainLoopText{Text: text, Tone: tone, Bold: bold}
	}
	f.keep(&s.Text.X, at.x)
	f.keep(&s.Text.Y, at.y)
	f.keep(&s.Text.Size, size)
	f.keep(&s.Text.Align, align)
	f.keep(&s.Opacity, opacity)
}

var (
	iconRises  = window{0, 0.5}
	iconSlides = window{0.3, 1}
	wordsLeave = window{0, 0.06}
	wordsEnter = window{0.7, 1}
)

func (f *film) takePart(p moving) {
	tone, outline, radius, badge, ink, name, soft := tonePaper, toneLine, corner, pale(p.tone), p.tone, toneText, toneSecond
	if p.round {
		outline, radius, badge, ink = p.tone, p.height/2, p.tone, toneOnMiddle
	}
	if p.filled {
		tone, outline, badge, ink, name, soft = toneMiddle, toneMiddle, toneSoft, toneOnMiddle, toneOnMiddle, toneOnMiddle
	}
	f.box(p.part, tone, outline, radius)
	from, to := f.rings.parts[p.role], f.hourglass.parts[p.role]
	a, b := from.inside(f.room, p.width, p.height), to.inside(f.room, p.width, p.height)
	slides, rises := iconSlides.share(p.turned), iconRises.share(p.turned)
	inside := func(a, b spot) spot {
		return p.at.plus(spot{between(a.x, b.x, slides), between(a.y, b.y, rises)})
	}
	icon, badgeSize := inside(a.icon, b.icon), byRoom(f.room, 22, 32)
	f.box(part{at: icon, width: badgeSize, height: badgeSize}, badge, "", badgeSize/2)
	s := next(&f.is.Shapes, &f.shapes)
	if s.Icon == nil {
		s.Icon = &runstatus.MainLoopIcon{Name: p.icon, Size: byRoom(f.room, 13, 18), Tone: ink}
	}
	f.keep(&s.Icon.X, icon.x)
	f.keep(&s.Icon.Y, icon.y)
	f.keep(&s.Opacity, 1)
	size := between(from.size, to.size, p.turned)
	size *= min(1, (p.width-12)/bold.width(p.name, size))
	f.text(p.name, name, true, inside(a.name, b.name), size, between(a.nameAlign, b.nameAlign, slides), 1)
	if f.phone() {
		return
	}
	beside, below := 1.0, 0.0
	if to.stacked {
		beside, below = 1-wordsLeave.share(p.turned), wordsEnter.share(p.turned)
	}
	f.text(p.says, soft, false, p.at.plus(spot{55 - p.width/2, 10}), smallSize, 0, beside)
	if !to.stacked {
		return
	}
	tall := p.height / to.height
	for i, line := range p.saysNarrow {
		size := smallSize * min(1, (p.width-8)/regular.width(line, smallSize))
		f.text(line, soft, false, p.at.plus(spot{0, (71+float64(i)*14)*tall - p.height/2}), size, 0.5, below)
	}
}

func (f *film) takeWords(words []runstatus.MainLoopShape, opacity func(share float64) float64) {
	for i, word := range words {
		s := next(&f.is.Shapes, &f.shapes)
		s.Box, s.Icon, s.Text = word.Box, word.Icon, word.Text
		f.keep(&s.Opacity, opacity(float64(i)/float64(len(words))))
	}
}

var tip = runstatus.MainLoopTip{
	Corners: []runstatus.Point{{X: -6.5, Y: -5.2}, {X: 3.25, Y: 0}, {X: -6.5, Y: 5.2}, {X: -4.29, Y: 0}},
	Outline: 1.3,
}
