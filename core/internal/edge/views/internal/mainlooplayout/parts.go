package mainlooplayout

import (
	"math"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
)

const (
	toneWriter     = "writer"
	toneState      = "state"
	toneDispatcher = "dispatcher"
	toneOutside    = "outside"
	toneMiddle     = "middle"
	tonePage       = "page"
	tonePaper      = "paper"
	toneLine       = "line"
	toneText       = "text"
	toneSecond     = "second"
	toneOnMiddle   = "onMiddle"
	toneSoft       = "onMiddleSoft"
)

func pale(tone string) string { return tone + "Pale" }
func veil(tone string) string { return tone + "Veil" }

type role struct {
	name, says string
	saysNarrow [2]string
	icon, tone string
	round      bool
	middle     bool
	filled     bool
}

var (
	streams    = &role{name: "Streams", says: "each its own events", saysNarrow: [2]string{"each its", "own events"}, icon: edge.IconWave, tone: toneMiddle, middle: true}
	sequencer  = &role{name: "Sequencer", says: "hands them on in order", saysNarrow: [2]string{"hands them", "on in order"}, icon: edge.IconSteps, tone: toneMiddle, middle: true}
	hooks      = &role{name: "Hooks", says: "each returns one thing", saysNarrow: [2]string{"each returns", "one thing"}, icon: edge.IconHook, tone: toneMiddle, middle: true, filled: true}
	writer     = &role{name: "Writer", says: "one at a time", icon: edge.IconPen, tone: toneWriter}
	state      = &role{name: "State", says: "all the app knows", icon: edge.IconLayers, tone: toneState, round: true}
	dispatcher = &role{name: "Dispatcher", says: "each in its turn", icon: edge.IconTurns, tone: toneDispatcher}
	outside    = &role{name: "The outside", says: "everything else", icon: edge.IconGlobe, tone: toneOutside, round: true}

	roles = []*role{outside, state, dispatcher, streams, hooks, sequencer, writer}
)

type carried struct {
	name     string
	from, to *role
}

func (c *carried) ends() [2]*role { return [2]*role{c.from, c.to} }

var (
	mutations    = &carried{"mutations", hooks, writer}
	writes       = &carried{"", writer, state}
	stateChanges = &carried{"state changes", state, streams}
	jobs         = &carried{"jobs", hooks, dispatcher}
	acts         = &carried{"", dispatcher, outside}
	events       = &carried{"events", outside, streams}
	toSequencer  = &carried{"events", streams, sequencer}
	toHooks      = &carried{"events", sequencer, hooks}

	arrows = []*carried{mutations, writes, stateChanges, jobs, acts, events, toSequencer, toHooks}
)

func (c *carried) tones() (from, to string) {
	switch c {
	case mutations, writes:
		return toneWriter, c.to.tone
	case jobs, acts:
		return toneDispatcher, c.to.tone
	}
	return c.from.tone, c.from.tone
}

type source struct{ icon, name string }

var (
	mutationSources = sources{"Mutations come from", toneWriter, []source{{edge.IconEye, "Sensors"}, {edge.IconSliders, "Controllers"}, {edge.IconPerson, "Commands"}, {edge.IconClock, "Runs"}, {edge.IconWave, "Streams"}}}
	jobSources      = sources{"Jobs come from", toneDispatcher, []source{{edge.IconBolt, "Automators"}, {edge.IconHand, "Actuators"}, {edge.IconBell, "Reporters"}}}
)

type sources struct {
	title, tone string
	each        []source
}

const (
	phoneBelow  = 640.0
	narrowBelow = 340.0
	nameSize    = 15.0
	smallSize   = 11.0
	corner      = 14.0
)

type room struct{ width, height float64 }

func (r room) phone() bool  { return r.width < phoneBelow }
func (r room) narrow() bool { return r.width < narrowBelow }
func (r room) middle() float64 {
	return r.width / 2
}

func byRoom(r room, phone, wide float64) float64 {
	if r.phone() {
		return phone
	}
	return wide
}

type part struct {
	*role
	at            spot
	width, height float64
	stacked       bool
	size          float64
}

func (p part) covers(at spot, gap float64) bool {
	return math.Abs(at.x-p.at.x) < p.width/2+gap && math.Abs(at.y-p.at.y) < p.height/2+gap
}

const rimRoundness = 4.0

func (p part) rim(angle float64) float64 {
	x, y := math.Abs(math.Cos(angle)/(p.width/2)), math.Abs(math.Sin(angle)/(p.height/2))
	return math.Pow(math.Pow(x, rimRoundness)+math.Pow(y, rimRoundness), -1/rimRoundness)
}

func (r room) inRings(of *role) part {
	if r.phone() {
		if of.middle {
			return r.stackedOnPhone(of, byNarrow(r, 14, 18))
		}
		return part{role: of, size: 14, height: 46, width: 54 + bold.width(of.name, 14)}
	}
	return part{role: of, size: nameSize, height: 62, width: 72 + max(bold.width(of.name, nameSize), regular.width(of.says, smallSize))}
}

func (r room) inHourglass(of *role) part {
	switch {
	case of.middle && !r.phone():
		return part{role: of, stacked: true, size: nameSize, height: 100, width: 98}
	case of.round && r.phone():
		return r.stackedOnPhone(of, 24)
	case of.middle:
		return r.stackedOnPhone(of, 12)
	case r.phone():
		return r.stackedOnPhone(of, byNarrow(r, 14, 18))
	}
	return r.inRings(of)
}

func byNarrow(r room, narrow, other float64) float64 {
	if r.narrow() {
		return narrow
	}
	return other
}

func (r room) stackedOnPhone(of *role, more float64) part {
	size := byNarrow(r, 12, 14)
	return part{role: of, stacked: true, size: size, height: 54, width: bold.width(of.name, size) + more}
}

type inside struct {
	icon, name spot
	nameAlign  float64
}

func (p part) inside(r room, width, height float64) inside {
	switch {
	case p.stacked && r.phone():
		return inside{icon: spot{0, -11}, name: spot{0, 13}, nameAlign: 0.5}
	case p.stacked:
		tall := height / p.height
		return inside{icon: spot{0, 26*tall - height/2}, name: spot{0, 55*tall - height/2}, nameAlign: 0.5}
	case r.phone():
		return inside{icon: spot{20 - width/2, 0}, name: spot{37 - width/2, 0}}
	}
	return inside{icon: spot{29 - width/2, 0}, name: spot{55 - width/2, -9}}
}
