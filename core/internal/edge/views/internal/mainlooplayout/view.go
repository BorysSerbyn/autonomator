package mainlooplayout

import (
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type view struct {
	height float64
	parts  map[*role]part
	arrows map[*carried]arrow
	tints  []tint
	across map[*carried][6]held
	light  circle
	words  []runstatus.MainLoopShape
}

type arrow struct {
	path  curve
	under [2]spot
	along [2]spot
}

type tint struct {
	path     []spot
	from, to string
	along    [2]spot
}

type held struct {
	by *role
	at spot
}

func (v *view) put(p part, at spot) part {
	p.at = at
	v.parts[p.role] = p
	return p
}

func (v *view) centre() spot { return v.parts[sequencer].at }

func still(value float64) runstatus.Track { return runstatus.Track{hundredths(value)} }

func (v *view) text(text string, at spot, size, align float64, tone string) *runstatus.MainLoopText {
	is := &runstatus.MainLoopText{Text: text, X: still(at.x), Y: still(at.y), Size: still(size), Align: still(align), Tone: tone}
	v.words = append(v.words, runstatus.MainLoopShape{Text: is})
	return is
}

func (v *view) label(c *carried, at spot, size, align float64) {
	v.labelled(c, c.name, at, size, align)
}

func (v *view) labelled(c *carried, text string, at spot, size, align float64) {
	tone, _ := c.tones()
	v.text(text, at, size, align, tone).Bold = true
}

func (v *view) box(at spot, width, height, radius float64, tone, outline string) {
	v.words = append(v.words, runstatus.MainLoopShape{Box: &runstatus.MainLoopBox{X: still(at.x), Y: still(at.y), Width: still(width), Height: still(height), Radius: still(radius), Tone: tone, Outline: outline}})
}

const (
	pillWidth  = 56.0
	pillHeight = 22.0
)

func (v *view) pill(c *carried, at spot) {
	v.box(at, pillWidth, pillHeight, pillHeight/2, tonePage, toneMiddle)
	v.label(c, at, 12, 0.5)
}

const (
	sourceRadius = 10.0
	sourceIcon   = 12.0
)

type listed struct {
	sources
	columns          [][]source
	size, pitch, gap float64
	spread           float64
	first            float64
	behind           string
}

func (s sources) listed(columns int, size, pitch, gap, first float64, behind string) listed {
	l := listed{sources: s, size: size, spread: size, pitch: pitch, gap: gap, first: first, behind: behind}
	each := (len(s.each) + columns - 1) / columns
	for from := 0; from < len(s.each); from += each {
		l.columns = append(l.columns, s.each[from:min(from+each, len(s.each))])
	}
	return l
}

func (l listed) height() float64 { return l.first + float64(len(l.columns[0])-1)*l.pitch }

func (v *view) list(l listed, title spot) {
	wide := 0.0
	for _, s := range l.each {
		wide = max(wide, regular.width(s.name, l.spread))
	}
	wide += 28
	v.text(l.title, title, smallSize, 0.5, toneSecond)
	left := title.x - (wide*float64(len(l.columns))+l.gap*float64(len(l.columns)-1))/2
	for i, column := range l.columns {
		for k, s := range column {
			at := spot{left + float64(i)*(wide+l.gap) + 9, title.y + l.first + float64(k)*l.pitch}
			v.box(at, 2*sourceRadius, 2*sourceRadius, sourceRadius, l.behind, "")
			v.words = append(v.words, runstatus.MainLoopShape{Icon: &runstatus.MainLoopIcon{Name: s.icon, X: still(at.x), Y: still(at.y), Size: sourceIcon, Tone: l.tone}})
			v.text(s.name, at.plus(spot{18, 0}), l.size, 0, toneText)
		}
	}
}
